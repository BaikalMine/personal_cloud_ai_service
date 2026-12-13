package config

import (
	"strings"
	"testing"
)

func TestMiningGPUStartPermitOptInRequiresGuards(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://gateway:test@postgres:5432/gateway?sslmode=disable")
	t.Setenv("ADMIN_PASSWORD", "strong-admin-password")
	t.Setenv("SESSION_SECRET", "01234567890123456789012345678901")
	cfg, err := Load()
	if err != nil || cfg.MiningGPUStartPermitEnabled {
		t.Fatalf("default: enabled=%v err=%v", cfg.MiningGPUStartPermitEnabled, err)
	}
	t.Setenv("MINING_GPU_START_PERMIT_ENABLED", "true")
	if _, err = Load(); err == nil || !strings.Contains(err.Error(), "MINING_GPU_START_PERMIT_ENABLED") {
		t.Fatalf("missing fencing: %v", err)
	}
	t.Setenv("MINING_FENCED_COMMANDS", "true")
	if _, err = Load(); err == nil || !strings.Contains(err.Error(), "MINING_GPU_START_PERMIT_ENABLED") {
		t.Fatalf("missing GPU guards: %v", err)
	}
}
