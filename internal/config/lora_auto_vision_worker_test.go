package config

import (
	"strings"
	"testing"
)

func TestAutoVisionWorkerRequiresExplicitGuardedOptIn(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://gateway:test@postgres:5432/gateway?sslmode=disable")
	t.Setenv("ADMIN_PASSWORD", "strong-admin-password")
	t.Setenv("SESSION_SECRET", "01234567890123456789012345678901")
	t.Setenv("LORA_AUTO_VISION_GPU_ENABLED", "false")
	t.Setenv("COMFY_GPU_GUARD_REQUIRED", "false")
	t.Setenv("OLLAMA_GPU_GUARD_REQUIRED", "false")
	t.Setenv("LORA_AUTO_VISION_WORKER_ENABLED", "")
	cfg, err := Load()
	if err != nil || cfg.LoraAutoVisionWorkerEnabled { t.Fatal("worker enabled by default", err) }
	t.Setenv("LORA_AUTO_VISION_WORKER_ENABLED", "true")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "LORA_AUTO_VISION_WORKER_ENABLED") { t.Fatal("unguarded worker accepted", err) }
	t.Setenv("LORA_AUTO_VISION_WORKER_ENABLED", "invalid")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "LORA_AUTO_VISION_WORKER_ENABLED") { t.Fatal("invalid flag accepted", err) }
	t.Setenv("LORA_AUTO_VISION_WORKER_ENABLED", "true")
	t.Setenv("LORA_AUTO_VISION_GPU_ENABLED", "true")
	t.Setenv("MINING_FENCED_COMMANDS", "true")
	t.Setenv("COMFY_GPU_GUARD_REQUIRED", "true")
	t.Setenv("OLLAMA_GPU_GUARD_REQUIRED", "true")
	t.Setenv("COMFY_GPU_GUARD_TOKEN", strings.Repeat("c", 32))
	t.Setenv("OLLAMA_GPU_GUARD_TOKEN", strings.Repeat("o", 32))
	t.Setenv("LORA_CAPTION_DURABLE_INFERENCE", "true")
	t.Setenv("PROMPT_ASSISTANT_DURABLE_JOBS", "true")
	cfg, err = Load()
	if err != nil || !cfg.LoraAutoVisionWorkerEnabled || !cfg.LoraAutoVisionGPUEnabled { t.Fatal("guarded opt-in rejected", err) }
}
