package gateway

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	contentcrypto "ai-access-gateway/internal/content"
	"ai-access-gateway/internal/domain"
)

func TestLoraAutoPlanEncryptionAndLimits(t *testing.T) {
	cipher, err := contentcrypto.NewCipher("lora-auto-plan-test-secret-at-least-32-characters")
	if err != nil {
		t.Fatal(err)
	}
	app := &App{contentCipher: cipher}
	if plan, err := app.makeLoraAutoVerificationPlan(1, "training-fixture-1", "fixture", nil); err != nil || plan != nil {
		t.Fatal(plan, err)
	}
	for _, limit := range []int{0, 2, 601} {
		if _, err := app.makeLoraAutoVerificationPlan(1, "training-fixture-1", "fixture", &loraAutoVerificationRequest{ImageLimit: limit}); err == nil {
			t.Fatalf("accepted limit %d", limit)
		}
	}
	plan, err := app.makeLoraAutoVerificationPlan(1, "training-fixture-1", "fixture", &loraAutoVerificationRequest{ImageLimit: 60})
	if err != nil || plan.ImageLimit != 60 || bytes.Contains(plan.PlanCipher, []byte("fixture")) {
		t.Fatal(plan, err)
	}
	plain, err := cipher.DecryptBytesWithAAD(plan.PlanCipher, []byte("lora-auto-plan:v1:1:training-fixture-1"))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(plain)
	if plan.PlanSHA256 != hex.EncodeToString(sum[:]) {
		t.Fatal("incorrect digest")
	}
	var decoded domain.LoraVerificationPlan
	if json.Unmarshal(plain, &decoded) != nil || len(decoded.Weights) != 1 || decoded.Weights[0] != "1" {
		t.Fatal("automatic plan must contain exactly one LoRA variant")
	}
	members, err := decoded.Members()
	if err != nil || len(members) != 2 || members[0].Weight != "0" || members[1].Weight != "1" {
		t.Fatal("automatic plan must contain a baseline and a LoRA variant")
	}
	if _, err := cipher.DecryptBytesWithAAD(plan.PlanCipher, []byte("lora-auto-plan:v1:2:training-fixture-1")); err == nil {
		t.Fatal("foreign owner decrypted plan")
	}
	custom, err := app.makeLoraAutoVerificationPlan(1, "training-fixture-1", "fixture", &loraAutoVerificationRequest{ImageLimit: 60, Prompt: "Portrait in a blue jacket", Seed: "123"})
	if err != nil {
		t.Fatal(err)
	}
	frozen, err := app.decodeSingleAutoVisionPlan(1, "training-fixture-1", custom.PlanCipher, custom.PlanSHA256)
	if err != nil || frozen.Cases[0].Seed != "123" || !strings.HasPrefix(frozen.Cases[0].Prompt, "fixture") || !strings.Contains(frozen.Cases[0].Prompt, "blue jacket") {
		t.Fatalf("custom case was not frozen: %+v %v", frozen, err)
	}
}

func TestLoraAutoPlanRequestRejectedBeforeTraining(t *testing.T) {
	app := &App{}
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"revision":1,"auto_verification":{"image_limit":60}}`))
	var input loraDatasetRequest
	if !readLoraDatasetJSON(response, request, &input) {
		t.Fatal(response.Body.String())
	}
	app.handleLoraDatasetTraining(response, request, domain.LoraDatasetRow{}, input.Revision, input.AutoVerification)
	if response.Code != http.StatusConflict || !bytes.Contains(response.Body.Bytes(), []byte("Автопроверка пока недоступна")) {
		t.Fatalf("unexpected response: %d %s", response.Code, response.Body.String())
	}
	ordinary := httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"revision":1,"auto_verification":null}`))
	input = loraDatasetRequest{}
	if !readLoraDatasetJSON(ordinary, request, &input) || input.AutoVerification != nil {
		t.Fatal("ordinary request changed")
	}
}

func TestLoraAutoVerificationDoesNotAcceptPartialDeployment(t *testing.T) {
	app := &App{cfg: Config{LoraAutoBatchWorkerEnabled: true}}
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/", nil)
	app.handleLoraDatasetTraining(response, request, domain.LoraDatasetRow{}, 0, &loraAutoVerificationRequest{ImageLimit: 60})
	if response.Code != http.StatusConflict || !bytes.Contains(response.Body.Bytes(), []byte("Автопроверка пока недоступна")) {
		t.Fatalf("partial deployment accepted auto verification: %d %s", response.Code, response.Body.String())
	}
}
