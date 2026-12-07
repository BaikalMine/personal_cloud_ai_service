package gateway

import (
	"encoding/json"
	"testing"

	contentcrypto "ai-access-gateway/internal/content"
	"ai-access-gateway/internal/promptassistant"
	"ai-access-gateway/internal/store"
)

func TestAutoVisionFinalEncryptedScope(t *testing.T) {
	cipher, err := contentcrypto.NewCipher("synthetic-finalization-test-secret")
	if err != nil {
		t.Fatal(err)
	}
	app := &App{contentCipher: cipher}
	value := autoVisionFinalResult{Version: 1, Status: "needs_review", GenerationJobID: "synthetic-job", MediaID: 3, Assessment: promptassistant.LoraVerificationAssessment{Status: "needs_review", Description: "synthetic"}}
	plain, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := cipher.EncryptBytesWithAAD(plain, autoVisionFinalAAD(1, 2, "synthetic-work"))
	if err != nil {
		t.Fatal(err)
	}
	saved := store.AutoVerificationFinalization{VerificationID: 2, WorkID: "synthetic-work", ResultCipher: sealed, ResultSHA256: autoVisionHash(plain)}
	result, err := app.decodeAutoVisionFinal(1, 2, "synthetic-work", saved)
	if err != nil || result.Status != "needs_review" {
		t.Fatal("valid result rejected", err)
	}
	if _, err := app.decodeAutoVisionFinal(3, 2, "synthetic-work", saved); err == nil {
		t.Fatal("foreign owner accepted")
	}
	if _, err := app.decodeAutoVisionFinal(1, 2, "different-work", saved); err == nil {
		t.Fatal("foreign work accepted")
	}
	saved.ResultSHA256 = autoVisionHash([]byte("changed"))
	if _, err := app.decodeAutoVisionFinal(1, 2, "synthetic-work", saved); err == nil {
		t.Fatal("changed digest accepted")
	}
	value.Status = "approved"
	plain, err = json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	saved.ResultCipher, err = cipher.EncryptBytesWithAAD(plain, autoVisionFinalAAD(1, 2, "synthetic-work"))
	if err != nil {
		t.Fatal(err)
	}
	saved.ResultSHA256 = autoVisionHash(plain)
	if _, err := app.decodeAutoVisionFinal(1, 2, "synthetic-work", saved); err == nil {
		t.Fatal("approval accepted")
	}
}
