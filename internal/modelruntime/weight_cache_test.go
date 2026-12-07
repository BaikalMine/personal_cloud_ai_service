package modelruntime

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestWeightManifestPath(t *testing.T) {
	for model, want := range map[string][]string{
		"llama3":                                 {"manifests", "registry.ollama.ai", "library", "llama3", "latest"},
		"huihui_ai/Qwen3.8-abliterated:27b-q6_K": {"manifests", "registry.ollama.ai", "huihui_ai", "Qwen3.8-abliterated", "27b-q6_K"},
		"registry.ollama.ai/owner/model:q4":      {"manifests", "registry.ollama.ai", "owner", "model", "q4"},
	} {
		if got, err := weightManifestPath(model); err != nil || got != filepath.Join(want...) {
			t.Fatalf("%s: %q, %v", model, got, err)
		}
	}
	for _, model := range []string{"", "../model", "abc/../model", "model:..", "model:", "model:q4.", "C:/models/a", "a\\b", "a/b/c/d", "http://some/model"} {
		if got, err := weightManifestPath(model); err == nil {
			t.Fatalf("accepted %q as %q", model, got)
		}
	}
}

func TestWeightLayersFilterAndLimit(t *testing.T) {
	dir := t.TempDir()
	path, _ := weightManifestPath("fixture")
	path = filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	main := weightLayer{"application/vnd.ollama.image.model", "sha256:" + strings.Repeat("a", 64), 50}
	projector := weightLayer{"application/vnd.ollama.image.projector", "sha256:" + strings.Repeat("b", 64), 5}
	template := weightLayer{"application/vnd.ollama.image.template", "ignored", weightCacheLimit}
	write := func(layers ...weightLayer) {
		t.Helper()
		data, err := json.Marshal(map[string]any{"layers": layers})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(template, main, projector, main)
	if layers, total, err := readWeightLayers(root, "fixture"); err != nil || total != 55 || len(layers) != 2 {
		t.Fatalf("unexpected weights: %v %d %v", layers, total, err)
	}
	tooLarge := main
	tooLarge.Size = weightCacheLimit
	wrongSize := main
	wrongSize.Size++
	badDigest := main
	badDigest.Digest = "../../outside"
	for _, layers := range [][]weightLayer{{template, projector}, {tooLarge, projector}, {main, wrongSize}, {badDigest}} {
		write(layers...)
		if _, _, err := readWeightLayers(root, "fixture"); err == nil {
			t.Fatalf("accepted invalid weights: %v", layers)
		}
	}
}

type testWeightEntry struct {
	model   string
	onClose chan<- string
}

func (e *testWeightEntry) Close() error {
	e.onClose <- e.model
	return nil
}

func weightEvent(t *testing.T, events <-chan string, want string) {
	t.Helper()
	select {
	case got := <-events:
		if got != want {
			t.Fatalf("event %q, expected %q", got, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("missing %q", want)
	}
}

func TestWeightCacheRefreshSwitchExpireAndPressure(t *testing.T) {
	events := make(chan string, 16)
	var enough atomic.Bool
	enough.Store(true)
	cache := newWeightCache(120*time.Millisecond, 10*time.Millisecond, func(model string, current io.Closer, _ func() bool) (io.Closer, error) {
		events <- "prepare:" + model
		if current != nil {
			return current, nil
		}
		return &testWeightEntry{model: model, onClose: events}, nil
	}, enough.Load, nil)
	defer cache.close()
	cache.remember("first")
	weightEvent(t, events, "prepare:first")
	cache.remember("first")
	weightEvent(t, events, "prepare:first")
	cache.remember("second")
	weightEvent(t, events, "first")
	weightEvent(t, events, "prepare:second")
	weightEvent(t, events, "second")
	cache.remember("third")
	weightEvent(t, events, "prepare:third")
	enough.Store(false)
	weightEvent(t, events, "third")
}

func TestWeightCacheCloseCancelsPreparation(t *testing.T) {
	started := make(chan struct{})
	cache := newWeightCache(time.Minute, time.Minute, func(_ string, _ io.Closer, alive func() bool) (io.Closer, error) {
		close(started)
		for alive() {
			time.Sleep(time.Millisecond)
		}
		return nil, errWeightCache
	}, func() bool { return true }, nil)
	cache.remember("first")
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("cache worker did not begin")
	}
	cache.close()
}
