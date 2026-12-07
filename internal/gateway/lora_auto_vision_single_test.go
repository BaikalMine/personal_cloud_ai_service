package gateway

import (
	"encoding/json"
	"errors"
	"testing"

	contentcrypto "ai-access-gateway/internal/content"
	"ai-access-gateway/internal/domain"
)

func TestSingleAutoVisionPlanIsAuthenticatedAndRejectsLegacy(t *testing.T) {
	cipher, err := contentcrypto.NewCipher("synthetic-single-auto-vision-secret")
	if err != nil {
		t.Fatal(err)
	}
	a := &App{contentCipher: cipher}
	seal := func(plan domain.LoraVerificationPlan) ([]byte, string) {
		plan, err := domain.NormalizeLoraVerificationPlan(plan)
		if err != nil {
			t.Fatal(err)
		}
		plain, err := json.Marshal(plan)
		if err != nil {
			t.Fatal(err)
		}
		enc, err := cipher.EncryptBytesWithAAD(plain, []byte("lora-auto-plan:v1:1:synthetic-training"))
		if err != nil {
			t.Fatal(err)
		}
		return enc, autoVisionHash(plain)
	}
	single := domain.LoraVerificationPlan{Version: 1, Cases: []domain.LoraVerificationCase{{Prompt: "synthetic", Seed: "42"}}, Weights: []string{"1.0"}}
	enc, digest := seal(single)
	if plan, err := a.decodeSingleAutoVisionPlan(1, "synthetic-training", enc, digest); err != nil || len(plan.Weights) != 1 || plan.Weights[0] != "1" {
		t.Fatal("valid plan rejected", err)
	}
	if _, err := a.decodeSingleAutoVisionPlan(2, "synthetic-training", enc, digest); err == nil {
		t.Fatal("foreign owner accepted")
	}
	if _, err := a.decodeSingleAutoVisionPlan(1, "synthetic-training", enc, autoVisionHash([]byte("wrong"))); err == nil {
		t.Fatal("changed hash accepted")
	}
	legacy := single
	legacy.Weights = []string{"0.5", "1"}
	enc, digest = seal(legacy)
	if _, err := a.decodeSingleAutoVisionPlan(1, "synthetic-training", enc, digest); !errors.Is(err, errAutoVisionLegacyPlan) {
		t.Fatal("multi-weight plan not rejected", err)
	}
	legacy = single
	legacy.Cases = append(append([]domain.LoraVerificationCase(nil), single.Cases...), domain.LoraVerificationCase{Prompt: "other", Seed: "43"})
	enc, digest = seal(legacy)
	if _, err := a.decodeSingleAutoVisionPlan(1, "synthetic-training", enc, digest); !errors.Is(err, errAutoVisionLegacyPlan) {
		t.Fatal("multi-case plan not rejected", err)
	}
}
