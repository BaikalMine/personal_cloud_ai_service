package trainingagent

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
)

func TestCheckpointFrameSurvivesWorkCleanupAndRequiresAgentToken(t *testing.T) {
	root := t.TempDir()
	_, cancel := context.WithCancel(t.Context())
	defer cancel()
	controller := &Controller{config: Config{RootDir: root}, jobs: map[string]*jobRecord{
		"job": {Status: loratraining.JobStatus{ID: "job", State: "running"}, cancel: cancel},
	}}
	output := filepath.Join(controller.jobDir("job"), "output")
	if err := os.MkdirAll(output, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(output, "frame_42.png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(file, image.NewGray(image.Rect(0, 0, 768, 768))), file.Close()); err != nil {
		t.Fatal(err)
	}
	if err := controller.saveComparisonFrame("job", 4, checkpointRender{Case: 1, Step: 26, Seed: "42", Image: path}); err != nil {
		t.Fatal(err)
	}
	if controller.jobs["job"].cancel == nil {
		t.Fatal("publishing a frame disabled job cancellation")
	}
	controller.cleanupWorkingFiles("job")
	status, err := controller.Status("job")
	if err != nil || status.ComparisonFrameTotal != 4 || len(status.ComparisonFrames) != 1 || len(status.LogTail) != 1 {
		t.Fatalf("unexpected persisted frame inventory: %+v, %v", status.ComparisonFrames, err)
	}
	token := strings.Repeat("t", 32)
	server, err := NewServer(token, controller)
	if err != nil {
		t.Fatal(err)
	}
	handler := server.Handler()
	for _, tc := range []struct {
		token, path string
		want        int
	}{
		{"", "/v1/jobs/job/comparison-frames/1/26", 401},
		{token, "/v1/jobs/other/comparison-frames/1/26", 404},
		{token, "/v1/jobs/job/comparison-frames/2/26", 404},
		{token, "/v1/jobs/job/comparison-frames/1/26", 200},
	} {
		r := httptest.NewRequest("GET", tc.path, nil)
		if tc.token != "" {
			r.Header.Set("Authorization", "Bearer "+tc.token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatalf("%s: got %d, want %d", tc.path, w.Code, tc.want)
		}
		if tc.want == 200 {
			if _, err := png.Decode(w.Body); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestCheckpointComparisonReferencesNeverEnterTrainingImages(t *testing.T) {
	work := t.TempDir()
	file, err := os.Create(filepath.Join(work, "fixture.zip"))
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	for _, name := range []string{"images/0001.png", "images/0001.txt", "comparison-references/1.png"} {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(archive.Close(), file.Close()); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(work, "dataset")
	if err := extractDataset(file.Name(), target, 1, 1<<20, true); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(filepath.Join(target, "images"))
	if err != nil || len(files) != 2 {
		t.Fatalf("unexpected training content: %v, %v", files, err)
	}
	refs := filepath.Join(target, "comparison-references")
	if err := os.Mkdir(refs, 0700); err != nil {
		t.Fatal(err)
	}
	if paths, err := extractCheckpointReferences(file.Name(), refs); err != nil || !slices.Equal(paths, []string{filepath.Join(refs, "1.png")}) {
		t.Fatalf("unexpected assessment content: %v, %v", paths, err)
	}
	if err := extractDataset(file.Name(), filepath.Join(work, "legacy"), 1, 1<<20); err == nil {
		t.Fatal("reference archive accepted with comparison disabled")
	}
}

func TestRenderKreaCheckpointComparisonUsesIdenticalCases(t *testing.T) {
	job := t.TempDir()
	output := filepath.Join(job, "output")
	if err := os.Mkdir(output, 0700); err != nil {
		t.Fatal(err)
	}
	spec := loratraining.JobSpec{SaveCheckpoints: true, MaxSteps: 100, OutputName: "portrait"}
	for _, step := range []int{26, 52, 78} {
		writeCheckpoint(t, output, step, step)
	}
	final := filepath.Join(output, "portrait.safetensors")
	if err := os.WriteFile(final, []byte("final weights"), 0600); err != nil {
		t.Fatal(err)
	}
	checkpoints, err := collectTrainingCheckpoints(t.Context(), job, spec)
	if err != nil {
		t.Fatal(err)
	}
	plan := domain.LoraVerificationPlan{Version: 1, Weights: []string{"1"}, Cases: []domain.LoraVerificationCase{
		{Prompt: "-- subject on a blue chair", Seed: "0"}, {Prompt: "-- subject on a blue chair", Seed: "42"},
		{Prompt: "subject under an umbrella", Seed: "0"}, {Prompt: "subject under an umbrella", Seed: "42"},
	}}
	call := 0
	runner := func(_ context.Context, args []string) error {
		item := plan.Cases[call/4]
		adapter := final
		if i := call % 4; i < len(checkpoints) {
			adapter = filepath.Join(job, "data", "checkpoints", checkpoints[i].Name)
		}
		if !containsPair(args, "--seed", item.Seed) || !containsPair(args, "--lora_weight", adapter) ||
			!containsPair(args, "--lora_multiplier", "1") || !slices.Equal(args[len(args)-2:], []string{"--", item.Prompt}) {
			t.Fatal("renderer did not preserve the case or use the expected adapter")
		}
		target := args[slices.Index(args, "--save_path")+1]
		img, err := os.Create(filepath.Join(target, "test_"+item.Seed+".png"))
		if err != nil {
			return err
		}
		call++
		return errors.Join(png.Encode(img, image.NewGray(image.Rect(0, 0, checkpointComparisonSize, checkpointComparisonSize))), img.Close())
	}
	profile := ProfileConfig{Family: "krea2"}
	result, err := renderKreaCheckpointComparison(t.Context(), Config{}, profile, job, "model", final, spec, plan, checkpoints, runner, nil, nil)
	if err != nil || len(result) != 16 || call != 16 {
		t.Fatalf("expected the full matrix: %d renders, %v", len(result), err)
	}
	for i, r := range result {
		if r.Case != i/4+1 || r.Final != (i%4 == 3) || len(r.SHA256) != 64 || r.Seed != plan.Cases[i/4].Seed {
			t.Fatalf("unexpected row %d: %+v", i, r)
		}
	}
	before, err := os.ReadDir(output)
	if err != nil {
		t.Fatal(err)
	}
	_, err = renderKreaCheckpointComparison(t.Context(), Config{}, profile, job, "model", final, spec, plan, checkpoints, func(_ context.Context, _ []string) error {
		return fmt.Errorf("test error")
	}, nil, nil)
	after, readErr := os.ReadDir(output)
	if err == nil || readErr != nil || len(after) != len(before) {
		t.Fatal("failed render published a partial comparison")
	}
	if _, err := renderKreaCheckpointComparison(t.Context(), Config{}, profile, job, "model", final, spec, plan, checkpoints[:2], runner, nil, nil); err == nil || call != 16 {
		t.Fatal("incomplete checkpoint inventory was rendered")
	}
}

func TestCheckpointAssessmentRequiresTwoIndependentObservations(t *testing.T) {
	renders := []checkpointRender{{Case: 1, Step: 26, Seed: "42"}, {Case: 1, Step: 100, Seed: "42", Final: true}}
	data := `[{"face_similarity":"close","prompt_adherence":"umbrella missing"},{"face_similarity":"different","prompt_adherence":"umbrella present"}]`
	result, err := decodeCheckpointAssessments(strings.NewReader(data), renders)
	if err != nil || len(result.Items) != 2 || result.Items[0].FaceSimilarity != "close" || result.Items[0].PromptAdherence != "umbrella missing" || !result.Items[1].Final {
		t.Fatalf("invalid split assessment: %+v %v", result, err)
	}
	for _, invalid := range []string{
		`[{"face_similarity":"close","prompt_adherence":"umbrella missing"}]`,
		strings.Replace(data, `"prompt_adherence"`, `"score"`, 1),
		strings.Replace(data, `"different"`, `""`, 1),
		data + ` {}`,
	} {
		if _, err := decodeCheckpointAssessments(strings.NewReader(invalid), renders); err == nil {
			t.Fatal("accepted an incomplete comparison")
		}
	}
}
