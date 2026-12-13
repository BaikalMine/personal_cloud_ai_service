package inference

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	contentcrypto "ai-access-gateway/internal/content"
	"ai-access-gateway/internal/store"
)

func TestAutoVisionReceiptBinding(t *testing.T) {
	cipher, err := contentcrypto.NewCipher("synthetic-receipt-test-secret")
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient(nil, cipher)
	hash := strings.Repeat("a", 64)
	source := store.AutoVerificationInferenceSource{TrainingID: "training", BatchID: "batch", ModelID: "model", WorkflowID: "workflow", Family: "krea2", SnapshotID: "snapshot", SnapshotSHA256: hash, GenerationJobID: "output", MediaID: 1, MediaSHA256: hash, Assets: []store.AutoVerificationSourceAsset{{ID: "asset", SHA256: hash}}}
	receipt := map[string]any{"version": 1, "request_sha256": hash, "request": map[string]any{"model": "fixture"}, "sources": map[string]any{"version": 1, "verification_id": int64(7), "training_public_id": "training", "batch_public_id": "batch", "model_id": "model", "workflow_id": "workflow", "family": "krea2", "snapshot_id": "snapshot", "snapshot_sha256": hash, "generation_job_id": "output", "media_id": int64(1), "references": []any{map[string]any{"asset_id": "asset", "original_sha256": hash}}, "output": map[string]any{"original_sha256": hash}}}
	plain, _ := json.Marshal(receipt)
	enc, err := cipher.EncryptBytesWithAAD(plain, []byte(fmt.Sprintf("gateway:lora-auto-vision-inference:v1:%d:%d", 2, 7)))
	if err != nil {
		t.Fatal(err)
	}
	if err = c.validateAutoVisionReceipt(enc, 2, 7, hash, "fixture", source); err != nil {
		t.Fatal(err)
	}
	if err = c.validateAutoVisionReceipt(enc, 3, 7, hash, "fixture", source); err == nil {
		t.Fatal("foreign owner accepted")
	}
	modified := append([]byte(nil), enc...)
	modified[len(modified)-1] ^= 1
	if err = c.validateAutoVisionReceipt(modified, 2, 7, hash, "fixture", source); err == nil {
		t.Fatal("tampered receipt accepted")
	}
	if err = c.validateAutoVisionReceipt(enc, 2, 7, strings.Repeat("b", 64), "fixture", source); err == nil {
		t.Fatal("changed request accepted")
	}
	changed := source
	changed.ModelID = "different-model"
	if err = c.validateAutoVisionReceipt(enc, 2, 7, hash, "fixture", changed); err == nil {
		t.Fatal("changed model accepted")
	}
	changed = source
	changed.WorkflowID = "different-workflow"
	if err = c.validateAutoVisionReceipt(enc, 2, 7, hash, "fixture", changed); err == nil {
		t.Fatal("changed workflow accepted")
	}
	changed = source
	changed.Family = "flux2-klein"
	if err = c.validateAutoVisionReceipt(enc, 2, 7, hash, "fixture", changed); err == nil {
		t.Fatal("changed family accepted")
	}
	source.Assets[0].ID = "foreign"
	if err = c.validateAutoVisionReceipt(enc, 2, 7, hash, "fixture", source); err == nil {
		t.Fatal("foreign asset accepted")
	}
}
