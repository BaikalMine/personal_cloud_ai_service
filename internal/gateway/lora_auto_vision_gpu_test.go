package gateway

import (
	"context"
	"errors"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

func TestAutoVisionGPUAdmissionFailsClosedByDefault(t *testing.T) {
	for _, coordinator := range []*gpuCoordinator{nil, {}, {app: &App{}}} {
		if _, err := coordinator.admitAutoVision(context.Background(), 1, "synthetic-work", "synthetic-token", &User{}, time.Time{}); !errors.Is(err, errAutoVisionGPUDisabled) {
			t.Fatal("disabled admission accepted", err)
		}
	}
}

func TestAutoVisionAdmissionRequiresAllGuards(t *testing.T) {
	cfg := Config{LoraAutoVisionGPUEnabled: true, ComfyGPUGuardRequired: true, OllamaGPUGuardRequired: true, MiningFencedCommands: true}
	if !autoVisionAdmissionConfigured(cfg, &User{}) {
		t.Fatal("configured admission rejected")
	}
	for _, mutate := range []func(*Config){func(c *Config) { c.LoraAutoVisionGPUEnabled = false }, func(c *Config) { c.ComfyGPUGuardRequired = false }, func(c *Config) { c.OllamaGPUGuardRequired = false }, func(c *Config) { c.MiningFencedCommands = false }} {
		bad := cfg
		mutate(&bad)
		if autoVisionAdmissionConfigured(bad, &User{}) {
			t.Fatal("missing guard accepted")
		}
	}
	if autoVisionAdmissionConfigured(cfg, nil) || autoVisionAdmissionConfigured(cfg, &User{PauseMiningForQuickGeneration: true}) {
		t.Fatal("unsafe mining or owner accepted")
	}
}

func TestAutoVisionRecoveryRequiresEvidence(t *testing.T) {
	work := domain.GPUWork{ID: "work", State: domain.GPUWorkHeld, InferenceCompletion: ""}
	tests := []struct {
		name    string
		work    domain.GPUWork
		request *domain.GPUInference
		action  autoVisionRecoveryAction
		code    string
	}{
		{"no request", work, nil, autoVisionRecoveryHeartbeat, ""},
		{"queued", work, &domain.GPUInference{ID: "work", State: "queued"}, autoVisionRecoveryHeartbeat, ""},
		{"uncertain", work, &domain.GPUInference{ID: "work", State: "uncertain"}, autoVisionRecoveryHeartbeat, ""},
		{"completed held for review", withAutoCompletion(work, "executor_terminal", false), &domain.GPUInference{ID: "work", State: "completed", CompletionCode: "executor_terminal"}, autoVisionRecoveryHeartbeat, ""},
		{"completed cancelled", withAutoCompletion(work, "executor_terminal", true), &domain.GPUInference{ID: "work", State: "completed", CompletionCode: "executor_terminal"}, autoVisionRecoveryRelease, "executor_terminal"},
		{"not dispatched", withAutoCompletion(work, "request_not_dispatched", false), &domain.GPUInference{ID: "work", State: "not_dispatched", CompletionCode: "request_not_dispatched"}, autoVisionRecoveryRelease, "request_not_dispatched"},
		{"stopped owned", withAutoCompletion(work, "executor_stopped", false), &domain.GPUInference{ID: "work", State: "stopped", CompletionCode: "executor_stopped", ExecutorID: "owner"}, autoVisionRecoveryRelease, "executor_stopped"},
		{"stopped unowned", withAutoCompletion(work, "executor_stopped", false), &domain.GPUInference{ID: "work", State: "stopped", CompletionCode: "executor_stopped"}, autoVisionRecoveryHeartbeat, ""},
		{"foreign request", withAutoCompletion(work, "executor_terminal", false), &domain.GPUInference{ID: "other", State: "completed", CompletionCode: "executor_terminal"}, autoVisionRecoveryHeartbeat, ""},
		{"cancelled pending", withAutoCompletion(work, "", true), &domain.GPUInference{ID: "work", State: "running"}, autoVisionRecoveryHold, ""},
		{"uncertain work", domain.GPUWork{ID: "work", State: domain.GPUWorkUncertain}, nil, autoVisionRecoveryHold, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			action, code := classifyAutoVisionRecovery(tc.work, tc.request)
			if action != tc.action || code != tc.code {
				t.Fatalf("action=%v code=%q", action, code)
			}
		})
	}
}

func withAutoCompletion(work domain.GPUWork, code string, cancelled bool) domain.GPUWork {
	work.InferenceCompletion, work.CancellationRequested = code, cancelled
	return work
}

func TestAutoVisionPreDispatchFenceRequiresFullEvidence(t *testing.T) {
	work := domain.GPUWork{Kind: store.AutoVerificationGPUKind, State: domain.GPUWorkUncertain, Phase: "reserved", InferenceCompletion: "request_not_dispatched"}
	if !isAutoVisionPreDispatchFence(work) {
		t.Fatal("valid fence rejected")
	}
	for _, bad := range []domain.GPUWork{{Kind: store.AutoVerificationGPUKind, State: domain.GPUWorkUncertain, Phase: "dispatching", InferenceCompletion: "request_not_dispatched"}, {Kind: store.AutoVerificationGPUKind, State: domain.GPUWorkUncertain, Phase: "reserved", InferenceCompletion: "request_not_dispatched", ExternalID: "inference/sent"}, {Kind: store.AutoVerificationGPUKind, State: domain.GPUWorkHeld, Phase: "reserved", InferenceCompletion: "request_not_dispatched"}} {
		if isAutoVisionPreDispatchFence(bad) {
			t.Fatal("incomplete fence accepted")
		}
	}
}
