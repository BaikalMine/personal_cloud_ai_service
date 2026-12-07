package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestFetchGenerationStatusReturnsSafeComfyFailure(t *testing.T) {
	const prompt = "abcdef0123456789"
	tests := []struct {
		name, event, eventPrompt, node, exception, code, text string
	}{
		{"interrupted", "execution_interrupted", prompt, "SamplerCustomAdvanced", "", "comfy_execution_interrupted", "ComfyUI прервал генерацию на этапе сэмплирования. Источник остановки не указан."},
		{"gpu_memory", "execution_error", prompt, "RTXVideoSuperResolution", "torch.OutOfMemoryError", "comfy_execution_failed", "Не хватило видеопамяти на этапе финального RTX-апскейла. Попробуйте уменьшить разрешение или отключить апскейл."},
		{"other_job", "execution_interrupted", "foreign-job", "SamplerCustomAdvanced", "", "comfy_execution_failed", "ComfyUI завершил генерацию с ошибкой. Откройте задачу, чтобы проверить её состояние."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/history/"+prompt {
					t.Errorf("unexpected history endpoint: %s", r.URL.Path)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{prompt: map[string]any{
					"outputs": map[string]any{"20": "not a valid output"},
					"status": map[string]any{"status_str": "error", "messages": []any{[]any{tc.event, map[string]string{
						"prompt_id": tc.eventPrompt, "node_type": tc.node, "exception_type": tc.exception,
						"exception_message": "private file path", "traceback": "private traceback",
					}}}},
				}})
			}))
			defer server.Close()
			upstream, _ := url.Parse(server.URL)
			app := &App{cfg: Config{ComfyUIUpstream: upstream}}
			status, err := app.fetchGenerationStatus(context.Background(), prompt, 17)
			if err != nil || status.State != "error" || status.ErrorCode != tc.code || status.Message != tc.text || len(status.Outputs) != 0 {
				t.Fatalf("status did not report the safe failure: %+v, %v", status, err)
			}
			encoded, _ := json.Marshal(status)
			if strings.Contains(string(encoded), "private") {
				t.Fatalf("raw diagnostic leaked: %s", encoded)
			}
		})
	}
}
