package trainingagent

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
)

func TestContinuationStagesExactWeightsAndNeverReplacesArtifact(t *testing.T) {
	for _, name := range []string{"source.safetensors", "source.v003.safetensors"} {
		t.Run(name, func(t *testing.T) { testContinuationWeights(t, name) })
	}
}

func testContinuationWeights(t *testing.T, name string) {
	root := t.TempDir()
	owner := "alice"
	relative, err := loratraining.ArtifactRelativeName(owner, "krea2", name)
	if err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(original), 0700); err != nil {
		t.Fatal(err)
	}
	sourceBytes := []byte("fixture weights")
	if err := os.WriteFile(original, sourceBytes, 0600); err != nil {
		t.Fatal(err)
	}
	identity, err := trainingFileIdentity(t.Context(), original)
	if err != nil {
		t.Fatal(err)
	}
	profile := domain.LoraExecutionProfile{ID: "fixture", Family: "krea2"}
	controller := &Controller{config: Config{ComfyLoraDir: root}, byGateway: map[string]string{"parent": "agent"},
		jobs: map[string]*jobRecord{"agent": {
			Spec: loratraining.JobSpec{Owner: owner},
			Status: loratraining.JobStatus{ID: "agent", State: "completed", ProfileID: profile.ID, ArtifactName: identity.Name, ArtifactBytes: identity.Bytes,
				Provenance: &domain.LoraTrainingProvenance{Profile: profile, Artifact: &identity}},
		}},
	}
	spec := loratraining.JobSpec{Owner: owner, ProfileID: profile.ID, Repeat: &domain.LoraTrainingRepeatConstraint{SourceJobID: "parent", InitialAdapter: &identity}}
	staged, err := controller.stageContinuationAdapter(t.Context(), spec, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(staged); err != nil || !bytes.Equal(data, sourceBytes) || staged == original {
		t.Fatalf("unexpected staged copy: %v", err)
	}
	dir, err := os.OpenRoot(filepath.Dir(original))
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := publishAdapter(t.Context(), dir, filepath.Base(original), staged, identity); err == nil {
		t.Fatal("overwrote source adapter")
	}
	if data, err := os.ReadFile(original); err != nil || !bytes.Equal(data, sourceBytes) {
		t.Fatalf("source changed: %v", err)
	}
	if err := publishAdapter(t.Context(), dir, "new.safetensors", staged, identity); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(original, bytes.Repeat([]byte{'x'}, len(sourceBytes)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := controller.stageContinuationAdapter(t.Context(), spec, t.TempDir()); err == nil {
		t.Fatal("accepted changed weights of the same size")
	}
	spec.Owner = "bob"
	if _, err := controller.stageContinuationAdapter(t.Context(), spec, t.TempDir()); err == nil {
		t.Fatal("accepted another owner's adapter")
	}
}
