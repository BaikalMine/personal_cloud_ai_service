package gateway

import (
	"context"
	"errors"
	"testing"

	"ai-access-gateway/internal/store"
)

func TestAutoVisionMaintenanceRegistrationIsOptIn(t *testing.T) {
	a := &App{store: &store.Store{}}
	hasWorker := func() bool {
		for _, spec := range a.maintenanceWorkerSpecs() {
			if spec.Key == "lora_auto_vision" {
				return true
			}
		}
		return false
	}
	if hasWorker() {
		t.Fatal("vision worker registered by default")
	}
	a.cfg.LoraAutoVisionWorkerEnabled = true
	if !hasWorker() {
		t.Fatal("opt-in vision worker missing")
	}
	a.store = nil
	if _, err := a.refreshAutoVisionWorker(context.Background()); !errors.Is(err, errAutoVisionSchema) {
		t.Fatalf("missing schema did not fail closed: %v", err)
	}
}
