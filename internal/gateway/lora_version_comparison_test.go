package gateway

import (
	"net/url"
	"testing"

	"ai-access-gateway/internal/domain"
)

func TestVersionComparisonKeepsGenerationConditionsFixed(t *testing.T) {
	plan := domain.LoraVersionComparisonPlan{Version: 1, Cases: []domain.LoraVersionComparisonCase{{Prompt: "portrait", Seed: "123"}}, VersionIDs: []string{"step400", "step800"}, Weight: "1"}
	base := url.Values{"model": {"base"}, "steps": {"25"}, "negative_prompt": {"artifact"}, "lora_1": {"unrelated.safetensors"}}
	result, err := buildLoraVersionComparisonValues(base, plan, map[string]string{"step400": "trained/a.safetensors", "step800": "trained/b.safetensors"})
	if err != nil || len(result) != 3 {
		t.Fatalf("candidates %d: %v", len(result), err)
	}
	for _, item := range result {
		if item.Values.Get("model") != "base" || item.Values.Get("steps") != "25" || item.Values.Get("negative_prompt") != "artifact" || item.Values.Get("positive_prompt") != "portrait" || item.Values.Get("seed") != "123" {
			t.Fatalf("conditions changed: %v", item.Values)
		}
	}
	if result[0].Values.Get("lora_1") != "" || result[1].Values.Get("lora_1") != "trained/a.safetensors" || result[2].Values.Get("lora_1") != "trained/b.safetensors" {
		t.Fatal("wrong variant reference")
	}
	if base.Get("lora_1") != "unrelated.safetensors" {
		t.Fatal("mutated input")
	}
	if _, err := buildLoraVersionComparisonValues(base, plan, map[string]string{"step400": "../outside.safetensors", "step800": "trained/b.safetensors"}); err == nil {
		t.Fatal("accepted unsafe reference")
	}
	if _, err := buildLoraVersionComparisonValues(base, plan, map[string]string{"step400": "trained/a.safetensors", "step800": "trained/A.safetensors"}); err == nil {
		t.Fatal("accepted duplicate version paths")
	}
}
