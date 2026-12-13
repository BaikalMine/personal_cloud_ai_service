package trainingagent

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ai-access-gateway/internal/loratraining"
)

func checkpointBackupFixture(t *testing.T, state string) (Config, jobRecord) {
	t.Helper()
	config, record := backupFixture(t)
	record.Spec.SaveCheckpoints, record.Spec.MaxSteps, record.Spec.OutputName = true, 1600, "portrait"
	job := filepath.Join(config.RootDir, "jobs", record.Status.ID)
	output := filepath.Join(job, "output")
	if err := os.Mkdir(output, 0700); err != nil {
		t.Fatal(err)
	}
	for _, step := range []int{401, 802, 1203} {
		writeCheckpoint(t, output, step, step)
	}
	var err error
	record.Status.Checkpoints, err = collectTrainingCheckpoints(context.Background(), job, record.Spec)
	if err != nil {
		t.Fatal(err)
	}
	if state != "completed" {
		record.Status.State, record.ArtifactPath, record.Status.ArtifactName, record.Status.ArtifactBytes = state, "", "", 0
	}
	if err := (&Controller{config: config}).persist(&record); err != nil {
		t.Fatal(err)
	}
	return config, record
}

func TestCheckpointBackupRoundTripAndCorruption(t *testing.T) {
	for _, state := range []string{"completed", "failed", "cancelled"} {
		t.Run(state, func(t *testing.T) {
			config, record := checkpointBackupFixture(t, state)
			var buffer bytes.Buffer
			manifest, err := ExportTrainingBackup(context.Background(), config, &buffer, "database")
			if err != nil || manifest.Version != 3 {
				t.Fatalf("backup: %v %+v", err, manifest)
			}
			parent := t.TempDir()
			archive := filepath.Join(parent, "backup.zip")
			if err := os.WriteFile(archive, buffer.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			dest := filepath.Join(parent, "restore")
			if _, err := RestoreTrainingBackup(context.Background(), archive, dest); err != nil {
				t.Fatal(err)
			}
			controller := &Controller{config: Config{RootDir: dest}, jobs: make(map[string]*jobRecord), byGateway: make(map[string]string)}
			if err := controller.loadJobs(); err != nil {
				t.Fatal(err)
			}
			got, err := controller.InspectCheckpoints(context.Background(), record.Status.ID)
			if err != nil || len(got.Checkpoints) != 3 || got.Checkpoints[0].State != "verified" {
				t.Fatalf("inspection: %+v %v", got, err)
			}
			// Recompute the manifest checksum after corrupting the checkpoint: the
			// restored execution inventory must still reject the substituted bytes.
			zr, _ := zip.NewReader(bytes.NewReader(buffer.Bytes()), int64(buffer.Len()))
			var changed bytes.Buffer
			zw := zip.NewWriter(&changed)
			var target string
			var hash string
			for _, f := range zr.File {
				if f.Name == "manifest.json" {
					continue
				}
				r, _ := f.Open()
				data, _ := io.ReadAll(r)
				r.Close()
				if target == "" && strings.Contains(f.Name, "/data/checkpoints/") {
					target = f.Name
					data[len(data)-1] ^= 1
					sum := sha256.Sum256(data)
					hash = hex.EncodeToString(sum[:])
				}
				w, _ := zw.Create(f.Name)
				_, _ = w.Write(data)
			}
			for i := range manifest.Files {
				if manifest.Files[i].Path == target {
					manifest.Files[i].SHA256 = hash
				}
			}
			data, _ := json.Marshal(manifest)
			w, _ := zw.Create("manifest.json")
			_, _ = w.Write(data)
			_ = zw.Close()
			bad := filepath.Join(parent, "bad.zip")
			_ = os.WriteFile(bad, changed.Bytes(), 0600)
			badDest := filepath.Join(parent, "bad-restore")
			if _, err := RestoreTrainingBackup(context.Background(), bad, badDest); err == nil {
				t.Fatal("accepted inventory mismatch")
			}
			if _, err := os.Lstat(badDest); !os.IsNotExist(err) {
				t.Fatal("partial restore published")
			}
		})
	}
}

func TestCheckpointBackupRejectsMissingChangedPartialAndRecovery(t *testing.T) {
	for _, mode := range []string{"missing", "changed", "partial", "recovery"} {
		t.Run(mode, func(t *testing.T) {
			config, record := checkpointBackupFixture(t, "completed")
			dir := filepath.Join(config.RootDir, "jobs", record.Status.ID, "data", "checkpoints")
			switch mode {
			case "missing":
				_ = os.Remove(filepath.Join(dir, record.Status.Checkpoints[0].Name))
			case "changed":
				_ = os.WriteFile(filepath.Join(dir, record.Status.Checkpoints[0].Name), []byte("changed"), 0600)
			case "partial":
				_ = os.WriteFile(filepath.Join(dir, "unfinished.partial"), []byte("partial"), 0600)
			case "recovery":
				record.Status.CheckpointRecoveryRequired = true
				if err := (&Controller{config: config}).persist(&record); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := ExportTrainingBackup(context.Background(), config, io.Discard, "database"); err == nil {
				t.Fatal("unsafe backup accepted")
			}
		})
	}
}

func TestCheckpointInspectionHTTPAndRetention(t *testing.T) {
	config, record := checkpointBackupFixture(t, "failed")
	if err := os.MkdirAll(filepath.Join(config.RootDir, "models"), 0700); err != nil {
		t.Fatal(err)
	}
	record.Status.FinishedAt = time.Now().Add(-48 * time.Hour)
	c := &Controller{config: config, jobs: map[string]*jobRecord{record.Status.ID: &record}, byGateway: map[string]string{record.Spec.GatewayJobID: record.Status.ID}}
	c.deleteExpiredFailedJobs(time.Now())
	if c.record(record.Status.ID) == nil {
		t.Fatal("automatic cleanup deleted checkpoints")
	}
	targets, _, err := c.storageTargets()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, target := range targets {
		if target.item.Kind == "checkpoint_data" {
			found = true
			if target.item.ProtectedReason == "" || loratraining.RebuildableStorageKind(target.item.Kind) {
				t.Fatal("checkpoint data is cleanable")
			}
		}
	}
	if !found {
		t.Fatal("checkpoint data not inventoried")
	}
	dir := filepath.Join(config.RootDir, "jobs", record.Status.ID, "data", "checkpoints")
	_ = os.Remove(filepath.Join(dir, record.Status.Checkpoints[1].Name))
	_ = os.WriteFile(filepath.Join(dir, record.Status.Checkpoints[2].Name), []byte("tampered"), 0600)
	server, _ := NewServer(strings.Repeat("x", 32), c)
	request := httptest.NewRequest(http.MethodGet, "/v1/jobs/"+record.Status.ID+"/checkpoints", nil)
	unauthorized := httptest.NewRecorder()
	server.Handler().ServeHTTP(unauthorized, request)
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatal(unauthorized.Code)
	}
	request.Header.Set("Authorization", "Bearer "+strings.Repeat("x", 32))
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	var result loratraining.CheckpointsResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || response.Code != 200 || len(result.Checkpoints) != 3 {
		t.Fatalf("response %d %s %v", response.Code, response.Body, err)
	}
	for i, want := range []string{"verified", "missing", "changed"} {
		if result.Checkpoints[i].State != want {
			t.Fatalf("states: %+v", result)
		}
	}
	if strings.Contains(response.Body.String(), config.RootDir) {
		t.Fatal("leaked filesystem path")
	}
}

func TestCheckpointAccessBlocksDelete(t *testing.T) {
	config, record := checkpointBackupFixture(t, "completed")
	c := &Controller{config: config, jobs: map[string]*jobRecord{record.Status.ID: &record}, byGateway: map[string]string{record.Spec.GatewayJobID: record.Status.ID}}
	checkpointAccessMu.RLock()
	done := make(chan error, 1)
	go func() { _, err := c.Delete(record.Status.ID); done <- err }()
	select {
	case err := <-done:
		checkpointAccessMu.RUnlock()
		t.Fatalf("delete during access: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	checkpointAccessMu.RUnlock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("delete stayed blocked")
	}
}

type blockingBackupWriter struct {
	once    sync.Once
	started chan struct{}
	release chan struct{}
}

func (w *blockingBackupWriter) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.started); <-w.release })
	return len(p), nil
}

func TestCheckpointBackupBlocksConcurrentDelete(t *testing.T) {
	config, record := checkpointBackupFixture(t, "completed")
	c := &Controller{config: config, jobs: map[string]*jobRecord{record.Status.ID: &record}, byGateway: map[string]string{record.Spec.GatewayJobID: record.Status.ID}}
	writer := &blockingBackupWriter{started: make(chan struct{}), release: make(chan struct{})}
	backupDone := make(chan error, 1)
	go func() {
		_, err := ExportTrainingBackup(context.Background(), config, writer, "database")
		backupDone <- err
	}()
	select {
	case <-writer.started:
	case <-time.After(5 * time.Second):
		close(writer.release)
		t.Fatal("backup did not start")
	}
	deleted := make(chan error, 1)
	go func() { _, err := c.Delete(record.Status.ID); deleted <- err }()
	select {
	case err := <-deleted:
		close(writer.release)
		t.Fatalf("deleted during backup: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(writer.release)
	if err := <-backupDone; err != nil {
		t.Fatal(err)
	}
	if err := <-deleted; err != nil {
		t.Fatal(err)
	}
}
