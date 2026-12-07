package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	contentcrypto "ai-access-gateway/internal/content"
	"ai-access-gateway/internal/domain"
)

const recordedLongPart = `{"index":0,"status":"generated","output_frames":360}`

func TestMiniMaxLongProgressParsesCommittedParts(t *testing.T) {
	for _, tc := range []struct {
		body string
		want *miniMaxLongProgress
	}{
		{`{"status":"sampling","length":720,"segments":[]}`, &miniMaxLongProgress{Stage: "sampling", Part: 1, Parts: 2}},
		{`{"status":"sampling","length":1080,"segments":[` + recordedLongPart + `]}`, &miniMaxLongProgress{Stage: "sampling", Part: 2, Parts: 3, CompletedParts: 1}},
		{`{"status":"decoding","length":720,"segments":[` + recordedLongPart + `,{"index":1,"status":"generated","output_frames":360}]}`, &miniMaxLongProgress{Stage: "assembly", Parts: 2, CompletedParts: 2}},
		{`{"status":"decoding","length":720,"segments":[` + recordedLongPart + `]}`, nil},
		{`{"status":"sampling","length":721,"segments":[]}`, nil},
		{`{"status":"sampling","length":720,"segments":[{"index":1,"status":"generated","output_frames":360}]}`, nil},
		{strings.Repeat(" ", maxMiniMaxLongManifestBytes+1), nil},
	} {
		got := parseMiniMaxLongProgress([]byte(tc.body))
		if (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
			t.Fatalf("unexpected progress: got %+v want %+v", got, tc.want)
		}
	}
}

func TestMiniMaxLongProgressReadsOnlyRunningEligibleJobManifest(t *testing.T) {
	const id = "0123456789abcdef01234567"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/comfy/view" || q.Get("subfolder") != "gateway-minimax-long/"+id || q.Get("filename") != "manifest.json" || q.Get("type") != "output" || r.Header.Get("Authorization") != "test-auth" {
			t.Errorf("unexpected progress request: %s %s", r.Method, r.URL)
			http.Error(w, "invalid", http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, `{"status":"sampling","length":720,"segments":[`+recordedLongPart+`],"prompt_file":"not public"}`)
	}))
	defer server.Close()
	upstream, _ := url.Parse(server.URL + "/comfy")
	cipher, err := contentcrypto.NewCipher("long-video-progress-test-key")
	if err != nil {
		t.Fatal(err)
	}
	payload, err := cipher.Encrypt(`{"version":1,"values":{"video_long_enabled":"true"}}`)
	if err != nil {
		t.Fatal(err)
	}
	a := &App{cfg: Config{ComfyUIUpstream: upstream, ComfyUIUpstreamAuthHeader: "test-auth"}, contentCipher: cipher}
	job := domain.GenerationJob{PublicID: id, PromptID: "prompt", TemplateID: "minimax-h3-video", WorkflowID: "minimax-h3-video", PayloadCipher: payload, State: domain.GenerationJobRunning}
	if got := a.generationMiniMaxLongProgress(context.Background(), job); got == nil || *got != (miniMaxLongProgress{Stage: "sampling", Part: 2, Parts: 2, CompletedParts: 1}) {
		t.Fatalf("failed to read the active job checkpoint: %+v", got)
	}
	job.State = domain.GenerationJobArchiving
	if got := a.generationMiniMaxLongProgress(context.Background(), job); got == nil || got.Stage != "saving" {
		t.Fatalf("archive stage missing after manifest cleanup: %+v", got)
	}
	job.State = domain.GenerationJobCompleted
	if a.generationMiniMaxLongProgress(context.Background(), job) != nil {
		t.Fatal("progress leaked into a completed job")
	}
	job.State, job.PublicID = domain.GenerationJobRunning, "../../do-not-read"
	if a.generationMiniMaxLongProgress(context.Background(), job) != nil {
		t.Fatal("untrusted path reached ComfyUI")
	}
}
