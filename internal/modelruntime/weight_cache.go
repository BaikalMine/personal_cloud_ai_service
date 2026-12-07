package modelruntime

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	harnessWeightTTL = 15 * time.Minute
	weightCacheLimit = int64(32 << 30)
	weightRAMReserve = uint64(24 << 30)
)

var (
	weightNamePart = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$")
	weightDigest   = regexp.MustCompile("^sha256:[0-9a-f]{64}$")
	errWeightCache = errors.New("model weights unavailable for RAM cache")
)

type weightLayer struct {
	MediaType string
	Digest    string
	Size      int64
}

func weightManifestPath(model string) (string, error) {
	parts := strings.Split(model, "/")
	tag := "latest"
	if n := len(parts) - 1; strings.Contains(parts[n], ":") {
		parts[n], tag, _ = strings.Cut(parts[n], ":")
	}
	switch len(parts) {
	case 1:
		parts = append([]string{"registry.ollama.ai", "library"}, parts...)
	case 2:
		parts = append([]string{"registry.ollama.ai"}, parts...)
	case 3:
	default:
		return "", errWeightCache
	}
	parts = append(parts, tag)
	for _, part := range parts {
		if !weightNamePart.MatchString(part) || strings.HasSuffix(part, ".") {
			return "", errWeightCache
		}
	}
	path := filepath.Join(append([]string{"manifests"}, parts...)...)
	if !filepath.IsLocal(path) {
		return "", errWeightCache
	}
	return path, nil
}

func readWeightLayers(root *os.Root, model string) ([]weightLayer, int64, error) {
	path, err := weightManifestPath(model)
	if err != nil {
		return nil, 0, err
	}
	file, err := root.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer file.Close()
	const manifestLimit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(file, manifestLimit+1))
	var manifest struct{ Layers []weightLayer }
	if err != nil || len(data) > manifestLimit || json.Unmarshal(data, &manifest) != nil {
		return nil, 0, errWeightCache
	}
	seen := make(map[string]int64)
	var total int64
	var modelFound bool
	var layers []weightLayer
	for _, layer := range manifest.Layers {
		switch layer.MediaType {
		case "application/vnd.ollama.image.model":
			modelFound = true
		case "application/vnd.ollama.image.projector", "application/vnd.ollama.image.adapter":
		default:
			continue
		}
		if !weightDigest.MatchString(layer.Digest) || layer.Size <= 0 {
			return nil, 0, errWeightCache
		}
		if size, exists := seen[layer.Digest]; exists {
			if size != layer.Size {
				return nil, 0, errWeightCache
			}
			continue
		}
		if layer.Size > weightCacheLimit-total {
			return nil, 0, errWeightCache
		}
		seen[layer.Digest] = layer.Size
		total += layer.Size
		layers = append(layers, layer)
	}
	if !modelFound {
		return nil, 0, errWeightCache
	}
	return layers, total, nil
}

type weightCache struct {
	mu        sync.Mutex
	model     string
	expires   time.Time
	ttl       time.Duration
	poll      time.Duration
	wake      chan struct{}
	stop      chan struct{}
	done      chan struct{}
	closeOnce sync.Once
}

func newWeightCache(ttl, poll time.Duration, prepare func(string, io.Closer, func() bool) (io.Closer, error), enoughMemory func() bool, report func(string)) *weightCache {
	c := &weightCache{ttl: ttl, poll: poll, wake: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{})}
	go c.run(prepare, enoughMemory, report)
	return c
}

func (c *weightCache) remember(model string) {
	if _, err := weightManifestPath(model); err != nil {
		return
	}
	c.mu.Lock()
	c.model, c.expires = model, time.Now().Add(c.ttl)
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *weightCache) close() {
	c.closeOnce.Do(func() { close(c.stop) })
	<-c.done
}

func (c *weightCache) current() (string, time.Duration) {
	select {
	case <-c.stop:
		return "", 0
	default:
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.model, time.Until(c.expires)
}

func (c *weightCache) run(prepare func(string, io.Closer, func() bool) (io.Closer, error), enoughMemory func() bool, report func(string)) {
	defer close(c.done)
	var entry io.Closer
	var cached string
	emit := func(event string) {
		if report != nil {
			report(event)
		}
	}
	release := func(event string) {
		if entry != nil {
			_ = entry.Close()
			emit(event)
		}
		entry, cached = nil, ""
	}
	defer release("closed")
	timer := time.NewTimer(c.poll)
	defer timer.Stop()
	for {
		requested := false
		select {
		case <-c.stop:
			return
		case <-c.wake:
			requested = true
		case <-timer.C:
		}
		model, left := c.current()
		if entry != nil {
			switch {
			case left <= 0:
				release("expired")
			case cached != model:
				release("replaced")
			case !enoughMemory():
				release("memory-pressure")
			}
		}
		if requested && model != "" && left > 0 && enoughMemory() {
			alive := func() bool {
				now, left := c.current()
				return now == model && left > 0
			}
			next, err := prepare(model, entry, alive)
			if err != nil || !alive() {
				if next != nil && next != entry {
					_ = next.Close()
				}
				release("discarded")
			} else {
				// The preparer can reuse an existing mapping if the digest set did not change.
				event := "renewed"
				if next != entry {
					release("replaced")
					event = "ready"
				}
				entry, cached = next, model
				if entry != nil {
					emit(event)
				}
			}
		}
		_, left = c.current()
		delay := c.poll
		if entry != nil && left > 0 && left < delay {
			delay = left
		}
		if entry != nil && left <= 0 {
			release("expired")
		}
		timer.Reset(delay)
	}
}
