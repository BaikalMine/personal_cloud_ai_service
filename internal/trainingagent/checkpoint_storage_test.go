package trainingagent

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ai-access-gateway/internal/loratraining"
)

func writeCheckpoint(t *testing.T, output string, step, metadataStep int) {
	t.Helper()
	header := fmt.Sprintf(`{"__metadata__":{"ss_steps":"%d"}}`, metadataStep)
	data := make([]byte, 8+len(header)+4)
	binary.LittleEndian.PutUint64(data, uint64(len(header)))
	copy(data[8:], header)
	if err := os.WriteFile(filepath.Join(output, fmt.Sprintf("portrait-step%08d.safetensors", step)), data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestCheckpointScheduleBoundAndOptIn(t *testing.T) {
	c := &Controller{}
	for max := 100; max <= 5000; max++ {
		interval := checkpointInterval(max)
		if count := max / interval; count > 3 || max%interval == 0 {
			t.Fatalf("max %d interval %d count %d", max, interval, count)
		}
	}
	spec := loratraining.JobSpec{MaxSteps: 1600}
	if slices.Contains(c.trainingArgs(ProfileConfig{}, spec, "", "", ""), "--save_every_n_steps") {
		t.Fatal("checkpoints enabled by default")
	}
	spec.SaveCheckpoints = true
	if !containsPair(c.trainingArgs(ProfileConfig{}, spec, "", "", ""), "--save_every_n_steps", "401") {
		t.Fatal("missing checkpoint schedule")
	}
}

func TestCollectCheckpointsAndInventory(t *testing.T) {
	root := t.TempDir()
	jobDir := filepath.Join(root, "jobs", "job")
	output := filepath.Join(jobDir, "output")
	if err := os.MkdirAll(output, 0700); err != nil {
		t.Fatal(err)
	}
	spec := loratraining.JobSpec{SaveCheckpoints: true, MaxSteps: 1600, OutputName: "portrait"}
	for _, step := range []int{401, 802, 1203} {
		writeCheckpoint(t, output, step, step)
	}
	got, err := collectTrainingCheckpoints(context.Background(), jobDir, spec)
	if err != nil || len(got) != 3 {
		t.Fatalf("checkpoints: %+v, %v", got, err)
	}
	for i, cp := range got {
		if cp.Step != (i+1)*401 || len(cp.SHA256) != 64 || cp.Bytes == 0 {
			t.Fatalf("invalid inventory: %+v", cp)
		}
		if _, err := os.Stat(filepath.Join(jobDir, "data", "checkpoints", cp.Name)); err != nil {
			t.Fatal(err)
		}
	}
	c := &Controller{config: Config{RootDir: root}, jobs: map[string]*jobRecord{"job": {Spec: spec, Status: loratraining.JobStatus{ID: "job"}}}}
	if err := c.setCheckpointInventory("job", got, false); err != nil {
		t.Fatal(err)
	}
	c.cleanupWorkingFiles("job")
	if _, err := os.Stat(filepath.Join(jobDir, "data", "checkpoints", got[0].Name)); err != nil {
		t.Fatal(err)
	}
	status, _ := c.Status("job")
	status.Checkpoints[0].Step = 1
	status, _ = c.Status("job")
	if status.Checkpoints[0].Step != 401 {
		t.Fatal("status shares inventory slice")
	}
}

func TestCheckpointFailurePreservesOutputAndExistingData(t *testing.T) {
	root := t.TempDir()
	job := filepath.Join(root, "jobs", "job")
	output := filepath.Join(job, "output")
	if err := os.MkdirAll(output, 0700); err != nil {
		t.Fatal(err)
	}
	writeCheckpoint(t, output, 401, 400)
	spec := loratraining.JobSpec{SaveCheckpoints: true, MaxSteps: 1600, OutputName: "portrait"}
	if _, err := collectTrainingCheckpoints(context.Background(), job, spec); err == nil {
		t.Fatal("accepted wrong step")
	}
	c := &Controller{config: Config{RootDir: root}, jobs: map[string]*jobRecord{"job": {Spec: spec, Status: loratraining.JobStatus{ID: "job", CheckpointRecoveryRequired: true}}}}
	c.cleanupWorkingFiles("job")
	if _, err := os.Stat(filepath.Join(output, "portrait-step00000401.safetensors")); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(job, "data", "marker")
	if err := os.WriteFile(marker, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := collectTrainingCheckpoints(context.Background(), job, spec); err == nil {
		t.Fatal("accepted existing data directory")
	}
	if data, err := os.ReadFile(marker); err != nil || string(data) != "keep" {
		t.Fatal("existing data changed")
	}
}

func TestCheckpointInventorySurvivesReload(t *testing.T) {
	root := t.TempDir()
	job := filepath.Join(root, "jobs", "job")
	output := filepath.Join(job, "output")
	if err := os.MkdirAll(output, 0700); err != nil {
		t.Fatal(err)
	}
	writeCheckpoint(t, output, 401, 401)
	spec := loratraining.JobSpec{SaveCheckpoints: true, MaxSteps: 1600, OutputName: "portrait", GatewayJobID: "gateway"}
	checkpoints, err := collectTrainingCheckpoints(context.Background(), job, spec)
	if err != nil {
		t.Fatal(err)
	}
	c := &Controller{config: Config{RootDir: root}, jobs: map[string]*jobRecord{"job": {Spec: spec, Status: loratraining.JobStatus{ID: "job", State: "completed"}}}}
	if err := c.setCheckpointInventory("job", checkpoints, false); err != nil {
		t.Fatal(err)
	}
	c.cleanupWorkingFiles("job")
	reloaded := &Controller{config: c.config, jobs: make(map[string]*jobRecord), byGateway: make(map[string]string)}
	if err := reloaded.loadJobs(); err != nil {
		t.Fatal(err)
	}
	status, err := reloaded.Status("job")
	if err != nil || len(status.Checkpoints) != 1 || status.Checkpoints[0] != checkpoints[0] {
		t.Fatalf("reloaded status: %+v, %v", status, err)
	}
	if _, err := os.Stat(filepath.Join(job, "data", "checkpoints", checkpoints[0].Name)); err != nil {
		t.Fatal(err)
	}
}

func TestCheckpointJSONContract(t *testing.T) {
	spec, err := json.Marshal(loratraining.JobSpec{SaveCheckpoints: true})
	if err != nil {
		t.Fatal(err)
	}
	var specFields map[string]json.RawMessage
	if err := json.Unmarshal(spec, &specFields); err != nil || string(specFields["save_checkpoints"]) != "true" {
		t.Fatalf("spec: %s %v", spec, err)
	}
	status := loratraining.JobStatus{CheckpointRecoveryRequired: true, Checkpoints: []loratraining.TrainingCheckpoint{{Step: 401}}}
	encoded, err := json.Marshal(status)
	if err != nil {
		t.Fatal(err)
	}
	var fields struct {
		Recovery    bool                         `json:"checkpoint_recovery_required"`
		Checkpoints []map[string]json.RawMessage `json:"checkpoints"`
	}
	if err := json.Unmarshal(encoded, &fields); err != nil || !fields.Recovery || len(fields.Checkpoints) != 1 {
		t.Fatalf("status: %s %v", encoded, err)
	}
	for _, key := range []string{"step", "name", "bytes", "sha256"} {
		if _, ok := fields.Checkpoints[0][key]; !ok {
			t.Fatalf("missing %s: %s", key, encoded)
		}
	}
}
