package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
)

func TestGenerationStageProgressRestoredFromComfyByPrompt(t *testing.T) {
	const id = "abcdef01-abc0-abc0-abc0-000000000000"
	key := strings.Repeat("k", 64)
	want := generationStageProgress{PromptID: id, Node: "14", Step: 2, Total: 25, MillisecondsPerStep: 17820, RemainingMilliseconds: 409000}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/comfy/queue":
			_, _ = w.Write([]byte(`{"queue_running":[],"queue_pending":[]}`))
		case "/comfy/ai-gateway/generation/progress":
			if r.Method != http.MethodGet || r.URL.Query().Get("prompt_id") != id || r.Header.Get(comfyGenerationProgressKey) != key ||
				r.Header.Get("Authorization") != "Basic fixture" {
				t.Errorf("progress request was not scoped to the job and internal credential")
			}
			_ = json.NewEncoder(w).Encode(want)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	base, _ := url.Parse(server.URL + "/comfy")
	app := &App{cfg: Config{ComfyUIUpstream: base, ComfyUIUpstreamAuthHeader: "Basic fixture", ComfyGenerationProgressToken: key}}
	job := domain.GenerationJob{PromptID: id, State: domain.GenerationJobRunning}
	for _, got := range []*generationStageProgress{
		app.generationStageProgress(context.Background(), job),
		app.generationJobResponse(context.Background(), job)["stage_progress"].(*generationStageProgress),
	} {
		if got == nil || *got != want {
			t.Fatalf("wrong restored stage snapshot: %+v", got)
		}
	}
}

func TestGenerationStageProgressNeverUsesUnrelatedOrInvalidEvidence(t *testing.T) {
	const id = "abcdef01-abc0-abc0-abc0-000000000000"
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"adapter not installed", "", http.StatusNotFound},
		{"nothing is executing", "null", http.StatusOK},
		{"unrelated prompt", `{"prompt_id":"aaaa","node":"14","step":2,"total":25}`, http.StatusOK},
		{"step exceeds total", `{"prompt_id":"` + id + `","node":"14","step":26,"total":25}`, http.StatusOK},
		{"ETA without a rate", `{"prompt_id":"` + id + `","node":"14","step":2,"total":25,"remaining_milliseconds":409000}`, http.StatusOK},
		{"nonfinite value", `{"prompt_id":"` + id + `","node":"14","step":2.5,"total":25}`, http.StatusOK},
		{"trailing payload", `{"prompt_id":"` + id + `","node":"14","step":2,"total":25}{}`, http.StatusOK},
		{"oversized payload", strings.Repeat(" ", 2050), http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			base, _ := url.Parse(server.URL)
			app := &App{cfg: Config{ComfyUIUpstream: base, ComfyGenerationProgressToken: strings.Repeat("k", 64)}}
			job := domain.GenerationJob{PromptID: id, State: domain.GenerationJobRunning}
			if got := app.generationStageProgress(context.Background(), job); got != nil {
				t.Fatalf("accepted invalid progress: %+v", got)
			}
		})
	}
}

func TestGenerationStageProgressSkipsQueuedCancelledAndCompletedJobs(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer server.Close()
	base, _ := url.Parse(server.URL)
	app := &App{cfg: Config{ComfyUIUpstream: base, ComfyGenerationProgressToken: strings.Repeat("k", 64)}}
	now := time.Now()
	for _, job := range []domain.GenerationJob{
		{PromptID: "aaaa", State: domain.GenerationJobQueued},
		{PromptID: "aaaa", State: domain.GenerationJobRunning, CancellationRequestedAt: &now},
		{PromptID: "aaaa", State: domain.GenerationJobCompleted},
	} {
		if got := app.generationStageProgress(context.Background(), job); got != nil || called {
			t.Fatalf("queried progress for an ineligible job: %+v", job)
		}
	}
}
