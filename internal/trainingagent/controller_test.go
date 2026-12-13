package trainingagent

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ai-access-gateway/internal/loratraining"
)

func TestRunCommandMirrorsTrainingLogs(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	job := &jobRecord{Status: loratraining.JobStatus{ID: "job"}}
	controller := &Controller{
		config:  Config{RootDir: root, PythonExe: exe, TunerDir: root},
		jobs:    map[string]*jobRecord{"job": job},
		console: make(chan string, 16),
	}
	if err := os.MkdirAll(controller.jobDir("job"), 0o750); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(controller.jobDir("job"), "training.log")
	t.Setenv("TEST_TRAINING_LOG_PROCESS", "1")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := controller.runCommand(ctx, "job", logPath, "preparing", "cache", 10, 20, "-test.run=^TestTrainingLogProcess$"); err != nil {
		t.Fatal(err)
	}
	output, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	close(controller.console)
	var console strings.Builder
	relayTrainingConsole(ctx, &console, controller.console)
	for _, line := range []string{"preparing 1/2", "warning from stderr", "final stdout without newline"} {
		if !strings.Contains(string(output), line) || !strings.Contains(console.String(), "[LoRA job] "+line+"\n") || !slices.Contains(job.Status.LogTail, line) {
			t.Fatalf("missing %q in training log, console, or status tail", line)
		}
	}
	if !strings.HasSuffix(console.String(), "[LoRA job] cache: Этап завершён.\n") {
		t.Fatalf("missing final phase in console: %s", console.String())
	}
}

func TestTrainingLogProcess(t *testing.T) {
	if os.Getenv("TEST_TRAINING_LOG_PROCESS") != "1" {
		return
	}
	_, _ = fmt.Fprint(os.Stdout, "preparing 1/2\rfinal stdout without newline")
	_, _ = fmt.Fprintln(os.Stderr, "warning from stderr")
	os.Exit(0)
}

func TestFullConsoleDoesNotBlockTraining(t *testing.T) {
	controller := &Controller{console: make(chan string, 1)}
	controller.consoleLine("job", "first")
	controller.consoleLine("job", "second")
	if line := <-controller.console; line != "[LoRA job] first" {
		t.Fatalf("console line = %q", line)
	}
}

func TestTrainingProgressIgnoresUnrelatedRatios(t *testing.T) {
	controller := &Controller{config: Config{RootDir: t.TempDir()}, jobs: map[string]*jobRecord{"job": {Spec: loratraining.JobSpec{MaxSteps: 1600}, Status: loratraining.JobStatus{Progress: 40}}}}
	controller.commandLine("job", "running", "training", 40, 94, "Loaded 1/1")
	controller.commandLine("job", "running", "training", 40, 94, "steps: 100%|###| 100/100 [00:01<00:00]")
	if got := controller.jobs["job"].Status.Progress; got != 40 {
		t.Fatalf("unrelated progress accepted: %d", got)
	}
	controller.commandLine("job", "running", "training", 40, 94, "steps: 50%|#####| 800/1600 [10:00<10:00]")
	if got := controller.jobs["job"].Status.Progress; got != 67 {
		t.Fatalf("training progress = %d", got)
	}
}

func TestTrainingArgsUseFamilySpecificMusubiScripts(t *testing.T) {
	t.Parallel()
	controller := &Controller{config: Config{TunerDir: `C:\musubi`}}
	spec := loratraining.JobSpec{NetworkDim: 32, NetworkAlpha: 32, MaxSteps: 800, LearningRate: 0.0001, Seed: 42, OutputName: "portrait_v1"}
	krea := controller.trainingArgs(ProfileConfig{Family: "krea2", VAE: "vae", FP8Base: true}, spec, "dit", "dataset", "output")
	flux := controller.trainingArgs(ProfileConfig{Family: "flux2-klein", VAE: "vae", TextEncoder: "qwen", ModelVersion: "klein-base-9b", FP8TextEncoder: true}, spec, "dit", "dataset", "output")
	if !containsSuffix(krea, "krea2_train_network.py") || !containsPair(krea, "--network_module", "networks.lora_krea2") || !slices.Contains(krea, "--fp8_scaled") {
		t.Fatalf("unexpected Krea2 command: %v", krea)
	}
	if !containsSuffix(flux, "flux_2_train_network.py") || !containsPair(flux, "--network_module", "networks.lora_flux_2") || !containsPair(flux, "--model_version", "klein-base-9b") || !slices.Contains(flux, "--fp8_text_encoder") {
		t.Fatalf("unexpected Flux.2 command: %v", flux)
	}
	for _, args := range [][]string{krea, flux} {
		if !containsPair(args, "--num_processes", "1") || !containsPair(args, "--num_machines", "1") || !containsPair(args, "--dynamo_backend", "no") || !containsPair(args, "--gradient_accumulation_steps", "1") || !containsPair(args, "--max_train_steps", "800") {
			t.Fatalf("unexpected training duration arguments: %v", args)
		}
	}
}

func TestTrainingPythonEnvUsesWindowsLocaleWithUTF8Logs(t *testing.T) {
	for platform, want := range map[string]string{"windows": "PYTHONUTF8=0", "linux": "PYTHONUTF8=1"} {
		env := trainingPythonEnv(nil, platform)
		if !slices.Contains(env, want) || !slices.Contains(env, "PYTHONIOENCODING=utf-8") {
			t.Fatalf("%s environment: %v", platform, env)
		}
	}
}

func TestFindTrainingOutputRequiresExactFinalFile(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		finalFile  bool
		finalDir   bool
		checkpoint bool
		wantOK     bool
	}{
		{name: "final file", finalFile: true, wantOK: true},
		{name: "final file and checkpoint", finalFile: true, checkpoint: true, wantOK: true},
		{name: "checkpoint only", checkpoint: true},
		{name: "missing output"},
		{name: "directory instead of final file", finalDir: true, checkpoint: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			final := filepath.Join(dir, "portrait.safetensors")
			if tc.finalFile {
				if err := os.WriteFile(final, []byte("final"), 0o640); err != nil {
					t.Fatal(err)
				}
			}
			if tc.finalDir {
				if err := os.Mkdir(final, 0o750); err != nil {
					t.Fatal(err)
				}
			}
			if tc.checkpoint {
				if err := os.WriteFile(filepath.Join(dir, "portrait-000400.safetensors"), []byte("checkpoint"), 0o640); err != nil {
					t.Fatal(err)
				}
			}
			got, err := findTrainingOutput(dir, "portrait")
			if tc.wantOK {
				if err != nil || got != final {
					t.Fatalf("findTrainingOutput = %q, %v; want %q", got, err, final)
				}
			} else if err == nil || got != "" {
				t.Fatalf("findTrainingOutput = %q, %v; want empty path and error", got, err)
			}
		})
	}
}

func TestValidateSpecRejectsSeedOutsideNumPyRange(t *testing.T) {
	controller := &Controller{config: Config{Profiles: []ProfileConfig{{ID: "krea2-test", Family: "krea2", Name: "Krea", BaseModel: "krea.safetensors"}}}}
	spec := loratraining.JobSpec{
		GatewayJobID: "gateway-job-012345", ProfileID: "krea2-test", Owner: "tester", Name: "Portrait", OutputName: "portrait_v1",
		TriggerWord: "subject_token", ConceptType: "character", Resolution: 1024, MaxSteps: 800, NetworkDim: 32,
		NetworkAlpha: 32, LearningRate: 0.0001, Seed: loratraining.MaxNumpySeed + 1, SampleCount: 12,
	}
	if _, err := controller.validateSpec(spec); err == nil {
		t.Fatal("seed outside the NumPy range was accepted")
	}
}

func TestNormalizeLegacyTrainingSeed(t *testing.T) {
	if actual := normalizeTrainingSeed(1226991759110583725); actual != 136197549 {
		t.Fatalf("normalized seed = %d, want 136197549", actual)
	}
}

func TestDeleteTerminalJobRemovesArtifactAndJobFiles(t *testing.T) {
	root := t.TempDir()
	comfyRoot := t.TempDir()
	controller := &Controller{
		config: Config{RootDir: root, ComfyLoraDir: comfyRoot},
		jobs:   make(map[string]*jobRecord), byGateway: make(map[string]string),
	}
	id := "agent-job-012345"
	gatewayID := "gateway-job-012345"
	jobDir := filepath.Join(root, "jobs", id)
	artifactPath := filepath.Join(comfyRoot, "Trained", "Krea2", "owner", "portrait.safetensors")
	if err := os.MkdirAll(jobDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(artifactPath), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jobDir, "status.json"), []byte("{}"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(artifactPath, []byte("trained LoRA"), 0o640); err != nil {
		t.Fatal(err)
	}
	record := &jobRecord{
		Spec: loratraining.JobSpec{GatewayJobID: gatewayID}, ArtifactPath: artifactPath,
		Status: loratraining.JobStatus{ID: id, GatewayJobID: gatewayID, State: "completed", ArtifactName: "portrait.safetensors", FinishedAt: time.Now()},
	}
	controller.jobs[id] = record
	controller.byGateway[gatewayID] = id

	status, err := controller.Delete(id)
	if err != nil {
		t.Fatal(err)
	}
	if status.State != "completed" {
		t.Fatalf("deleted status = %q, want completed", status.State)
	}
	if _, err := os.Stat(artifactPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("artifact still exists or stat failed unexpectedly: %v", err)
	}
	if _, err := os.Stat(jobDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("job directory still exists or stat failed unexpectedly: %v", err)
	}
	if _, err := controller.Status(id); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted job remains in controller: %v", err)
	}
	if controller.byGateway[gatewayID] != "" {
		t.Fatal("deleted job remains in gateway index")
	}
}

func TestDeleteRejectsActiveJob(t *testing.T) {
	controller := &Controller{
		config:    Config{RootDir: t.TempDir(), ComfyLoraDir: t.TempDir()},
		jobs:      map[string]*jobRecord{"active-job": {Status: loratraining.JobStatus{ID: "active-job", State: "running"}}},
		byGateway: make(map[string]string),
	}
	if _, err := controller.Delete("active-job"); !errors.Is(err, ErrJobNotTerminal) {
		t.Fatalf("Delete(active) error = %v, want ErrJobNotTerminal", err)
	}
	if _, err := controller.Status("active-job"); err != nil {
		t.Fatalf("active job was removed: %v", err)
	}
}

func TestExpiredFailedJobCleanupKeepsRecentFailures(t *testing.T) {
	root := t.TempDir()
	controller := &Controller{
		config: Config{RootDir: root, ComfyLoraDir: t.TempDir()},
		jobs:   make(map[string]*jobRecord), byGateway: make(map[string]string),
	}
	now := time.Now()
	controller.jobs["expired"] = &jobRecord{Status: loratraining.JobStatus{ID: "expired", State: "failed", FinishedAt: now.Add(-25 * time.Hour)}}
	controller.jobs["recent"] = &jobRecord{Status: loratraining.JobStatus{ID: "recent", State: "failed", FinishedAt: now.Add(-23 * time.Hour)}}
	controller.deleteExpiredFailedJobs(now)
	if _, err := controller.Status("expired"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired failure remains: %v", err)
	}
	if _, err := controller.Status("recent"); err != nil {
		t.Fatalf("recent failure was removed: %v", err)
	}
}

func TestExtractDatasetRequiresPairedCaptionsAndRejectsTraversal(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	valid := filepath.Join(directory, "valid.zip")
	writeTestZip(t, valid, map[string]string{"images/0001.png": "png", "images/0001.txt": "trigger, portrait"})
	if err := extractDataset(valid, filepath.Join(directory, "valid"), 1, 1<<20); err != nil {
		t.Fatalf("valid dataset rejected: %v", err)
	}

	unsafe := filepath.Join(directory, "unsafe.zip")
	writeTestZip(t, unsafe, map[string]string{"../outside.png": "png", "images/0001.txt": "caption"})
	if err := extractDataset(unsafe, filepath.Join(directory, "unsafe"), 1, 1<<20); err == nil {
		t.Fatal("path traversal archive was accepted")
	}

	missingCaption := filepath.Join(directory, "missing-caption.zip")
	writeTestZip(t, missingCaption, map[string]string{"images/0001.png": "png"})
	if err := extractDataset(missingCaption, filepath.Join(directory, "missing-caption"), 1, 1<<20); err == nil {
		t.Fatal("image without caption was accepted")
	}
}

func TestTruncatePreservesUTF8(t *testing.T) {
	t.Parallel()
	result := truncate("  обучение завершено  ", 7)
	if result != "обучени" || strings.ToValidUTF8(result, "") != result {
		t.Fatalf("truncate returned %q", result)
	}
}

func writeTestZip(t *testing.T, filename string, entries map[string]string) {
	t.Helper()
	file, err := os.Create(filename)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for name, body := range entries {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func containsPair(values []string, key, wanted string) bool {
	for index := 0; index+1 < len(values); index++ {
		if values[index] == key && values[index+1] == wanted {
			return true
		}
	}
	return false
}

func containsSuffix(values []string, suffix string) bool {
	for _, value := range values {
		if strings.HasSuffix(value, suffix) {
			return true
		}
	}
	return false
}
