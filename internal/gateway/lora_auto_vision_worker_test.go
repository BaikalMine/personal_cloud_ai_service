package gateway

import (
	"context"
	"errors"
	"testing"
)

func TestAutoVisionWorkerIsOptInAndWorkIdentityStable(t *testing.T) {
	var app *App
	if err := app.runAutoVisionWorker(context.Background(), func(error) {}); !errors.Is(err, errAutoVisionGPUDisabled) {
		t.Fatal("nil worker enabled", err)
	}
	app = &App{}
	if err := app.runAutoVisionWorker(context.Background(), func(error) {}); !errors.Is(err, errAutoVisionGPUDisabled) {
		t.Fatal("worker enabled by default", err)
	}
	if autoVisionWorkID(1, 2) != autoVisionWorkID(1, 2) || autoVisionWorkID(1, 2) == autoVisionWorkID(1, 3) || autoVisionWorkID(1, 2) == autoVisionWorkID(2, 2) {
		t.Fatal("work identities are unstable or collide")
	}
}

func TestAutoVisionBoundRequestsAreNeverResubmitted(t *testing.T) {
	for _, state := range []string{"queued", "running", "uncertain"} {
		ready, err := autoVisionBoundReady(state)
		if ready || !errors.Is(err, errAutoVisionPending) {
			t.Fatalf("state=%q ready=%v error=%v", state, ready, err)
		}
	}
	if ready, err := autoVisionBoundReady("completed"); err != nil || !ready {
		t.Fatal("completed result not ready", err)
	}
	for _, state := range []string{"stopped", "not_dispatched", "unknown"} {
		if ready, err := autoVisionBoundReady(state); ready || err == nil {
			t.Fatalf("state %q accepted", state)
		}
	}
}
