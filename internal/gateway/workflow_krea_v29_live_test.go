package gateway

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"

	"ai-access-gateway/internal/config"
	"ai-access-gateway/internal/database"
	"ai-access-gateway/internal/loratraining"
	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/promptassistant"
	"ai-access-gateway/internal/store"
	"ai-access-gateway/internal/updates"
)

// Opt-in release probe: no public routes, migrations, recovery, or background workers.
// Real dispatches still use the shared admission lock and executor permit protocol.
func TestServeKreaV29CandidateBroker(t *testing.T) {
	if os.Getenv("KREA_V29_LIVE_BROKER") != "1" {
		t.Skip("explicit live release verification only")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := &App{
		cfg: cfg, store: store.New(db),
		mining: mining.NewClient(cfg.MiningAgentURL, cfg.MiningAgentToken),
		systemMonitor: mining.NewClient(cfg.SystemMonitorAgentURL, cfg.SystemMonitorAgentToken),
		loraTraining: loratraining.NewClient(cfg.LoraTrainingAgentURL, cfg.LoraTrainingAgentToken),
		updates: updates.NewClient(cfg.UpdateAgentURL, cfg.UpdateAgentToken),
		promptAssistant: promptassistant.NewClient(cfg.OllamaUpstream, cfg.PromptAssistantModel),
		comfyMemorySlots: make(chan struct{}, 1),
		comfyUploadSlots: make(chan struct{}, maxConcurrentComfyUploads),
		serviceLatencies: newServiceLatencyRegistry(),
		mediaOperations: newMediaOperationRegistry(),
		proxyCounts: map[string]int64{},
	}
	a.gpuCoordinator = &gpuCoordinator{app: a}
	mux := http.NewServeMux()
	mux.Handle(harnessUltraMount, a.harnessUltraBroker())
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	srv := newHTTPServer(":8099", mux)
	t.Log("private candidate broker ready on 8099")
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		t.Fatal(err)
	}
}
