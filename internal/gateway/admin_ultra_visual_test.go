package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"ai-access-gateway/internal/config"
)

// Opt-in, isolated visual fixture: no database, GPU, miner or real user data.
func TestAdminUltraVisualFixture(t *testing.T) {
	if os.Getenv("ULTRA_VISUAL_FIXTURE") != "true" {
		t.Skip("visual fixture disabled")
	}
	var fallback bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 320, 420))
	for y := 0; y < 420; y++ {
		for x := 0; x < 320; x++ {
			img.Set(x, y, color.NRGBA{R: 40, G: uint8(80 + y/4), B: uint8(80 + x/4), A: 255})
		}
	}
	_ = png.Encode(&fallback, img)
	photo, err := os.ReadFile("../../artifacts/production-release-20261016-harness-ultra-r5/media/original.png")
	if err != nil {
		photo = fallback.Bytes()
	}
	jobs := []ultraHistoryJob{
		{ID: ultraTestID, State: "completed", Stage: "settled", Created: 1792150000, Updated: 1792150060, ElapsedSeconds: 60, Width: 768, Height: 1024, Mode: "text", Model: strings.Repeat("Krea2-long-name/", 12) + "kreaTurbo.safetensors", PromptExcerpt: "A green ceramic vase with a white flower on a charcoal table.", Request: json.RawMessage(`{"prompt":"A green ceramic vase with a white flower on a charcoal table.","negative_prompt":"blurry, text, watermark"}`), Parameters: json.RawMessage(`{"seed":42,"steps":10,"width":768,"height":1024,"cfg":2}`), Outputs: []ultraHistoryMedia{{Index: 0, Width: 1536, Height: 2048, Bytes: 2000000}}},
		{ID: "10000000-0000-4000-8000-000000000002", State: "failed", Stage: "settled", Mode: "references", Created: 1792140000, ElapsedSeconds: 22, Error: strings.Repeat("Executor error with a long diagnostic message. ", 10), PromptExcerpt: "An earlier test of reference editing."},
		{ID: "10000000-0000-4000-8000-000000000003", State: "cancelled", Stage: "settled", Mode: "text", Created: 1792130000, ElapsedSeconds: 1},
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/outputs/") {
			w.Header().Set("Content-Type", "image/png")
			http.ServeContent(w,r,"fixture.png",time.Time{},bytes.NewReader(photo))
			return
		}
		if r.URL.Query().Get("q") == "unavailable" {
			http.Error(w, "unavailable", 503)
			return
		}
		if r.URL.Path == "/v1/history" {
			items := jobs
			if r.URL.Query().Get("q") == "empty" {
				items = nil
			}
			if s := r.URL.Query().Get("state"); s != "" {
				items = nil
				for _, j := range jobs {
					if j.State == s {
						items = append(items, j)
					}
				}
			}
			json.NewEncoder(w).Encode(ultraHistoryList{Items: items, Counts: map[string]int{"total": len(items), "active": 0, "completed": 1, "failed": 1, "cancelled": 1}})
			return
		}
		for _, job := range jobs {
			if r.URL.Path == "/v1/history/"+job.ID {
				json.NewEncoder(w).Encode(job)
				return
			}
		}
		http.NotFound(w, r)
	}))
	defer upstream.Close()
	u, _ := url.Parse(upstream.URL)
	tpl, err := ParseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	a := &App{cfg: config.Config{Harness: config.HarnessConfig{UltraHistoryURL: u, UltraHistoryKey: "fixture-only-read-key"}}, tpl: tpl}
	stopped := make(chan struct{}, 1)
	mux := http.NewServeMux()
	mux.Handle("/static/", http.FileServer(http.FS(embeddedFS)))
	mux.HandleFunc("/stop", func(w http.ResponseWriter, r *http.Request) { stopped <- struct{}{}; w.WriteHeader(204) })
	mux.HandleFunc("/admin/harness-ultra", func(w http.ResponseWriter, r *http.Request) {
		a.handleAdminUltra(w, ultraAdminRequest(r.Method, r.URL.RequestURI(), "admin"))
	})
	mux.HandleFunc("/admin/harness-ultra/", func(w http.ResponseWriter, r *http.Request) {
		a.handleAdminUltra(w, ultraAdminRequest(r.Method, r.URL.RequestURI(), "admin"))
	})
	listener, err := net.Listen("tcp", "127.0.0.1:18098")
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go server.Serve(listener)
	t.Log("Ultra fixture ready at http://127.0.0.1:18098/admin/harness-ultra")
	select {
	case <-stopped:
	case <-time.After(5 * time.Minute):
		t.Error("fixture timed out")
	}
	_ = server.Shutdown(context.Background())
}
