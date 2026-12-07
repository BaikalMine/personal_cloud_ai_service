package trainingagent

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"ai-access-gateway/internal/loratraining"
)

func TestArtifactInstallAfterLegacyHistory(t *testing.T) {
	root := t.TempDir()
	c := &Controller{config: Config{ComfyLoraDir: root}, jobs: map[string]*jobRecord{}}
	spec := loratraining.JobSpec{Owner: "alice", OutputName: "wolfgirl"}
	seed := func(id, family, state, name string) string {
		t.Helper()
		record := &jobRecord{Spec: spec, Status: loratraining.JobStatus{State: state, ArtifactName: name}}
		c.jobs[id] = record
		if name == "" {
			return ""
		}
		rel, err := loratraining.ArtifactRelativeName(spec.Owner, family, name)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(id), 0600); err != nil {
			t.Fatal(err)
		}
		record.ArtifactPath, record.Status.ArtifactBytes = file, int64(len(id))
		return file
	}
	old := seed("id4", "krea2", "completed", "wolfgirl.safetensors")
	seed("id5", "krea2", "cancelled", "")
	repeat := seed("id6", "krea2", "completed", "wolfgirl-public_id.safetensors")
	seed("flux", "flux2-klein", "completed", "wolfgirl.safetensors")
	identity, err := trainingFileIdentity(t.Context(), old)
	if err != nil {
		t.Fatal(err)
	}
	install := func() (string, error) {
		return c.installVersionedArtifact(t.Context(), spec, "krea2", old, identity)
	}
	type result struct {
		path string
		err  error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			path, err := install()
			results <- result{path, err}
		}()
	}
	got := map[string]bool{}
	for range 2 {
		r := <-results
		if r.err != nil {
			t.Fatal(r.err)
		}
		got[r.path] = true
	}
	for _, v := range []string{"v003", "v004"} {
		file := filepath.Join(filepath.Dir(old), "wolfgirl", v, "wolfgirl."+v+".safetensors")
		if !got[file] {
			t.Fatalf("missing %q in %v", file, got)
		}
		if data, err := os.ReadFile(file); err != nil || string(data) != "id4" {
			t.Fatalf("bad version: %q, %v", data, err)
		}
	}
	for file, want := range map[string]string{old: "id4", repeat: "id6"} {
		if data, err := os.ReadFile(file); err != nil || string(data) != want {
			t.Fatalf("legacy weights changed: %q, %v", data, err)
		}
	}
	identity.Bytes++
	if _, err := install(); err == nil {
		t.Fatal("published changed training output")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(old), "wolfgirl", "v005")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed copy consumed a version: %v", err)
	}
}

func TestArtifactInstallRefusesRedirectedSeries(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "Trained")); err != nil {
		t.Skipf("directory symlink unavailable: %v", err)
	}
	if dir, err := openArtifactSeries(root, filepath.Join("Trained", "Krea2")); err == nil {
		dir.Close()
		t.Fatal("followed redirected Trained directory")
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatal("modified symlink target", err)
	}
}
