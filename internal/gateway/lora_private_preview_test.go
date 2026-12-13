package gateway

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	contentcrypto "ai-access-gateway/internal/content"
	"ai-access-gateway/internal/store"
)

func TestPrivateLoraDescriptionEncryptionIsOwnerAndJobBound(t *testing.T) {
	cipher, err := contentcrypto.NewCipher("private-preview-synthetic-secret-at-least-32-bytes")
	if err != nil {
		t.Fatal(err)
	}
	plain := []byte("Synthetic description")
	encrypted, err := cipher.EncryptBytesWithAAD(plain, loraPrivateDescriptionAAD(1, "training-fixture-01"))
	if err != nil || bytes.Contains(encrypted, plain) {
		t.Fatal(err)
	}
	if _, err := cipher.DecryptBytesWithAAD(encrypted, loraPrivateDescriptionAAD(2, "training-fixture-01")); err == nil {
		t.Fatal("foreign owner decrypted description")
	}
	if _, err := cipher.DecryptBytesWithAAD(encrypted, loraPrivateDescriptionAAD(1, "training-fixture-02")); err == nil {
		t.Fatal("foreign training decrypted description")
	}
	if !validPrivateLoraDescription("") || !validPrivateLoraDescription("Synthetic") || validPrivateLoraDescription("a\x00b") || validPrivateLoraDescription(strings.Repeat("x", 12001)) {
		t.Fatal("description validation")
	}
}

func TestPrivatePreviewRequiresInitializedOwnerScopedService(t *testing.T) {
	var app *App
	if _, _, err := app.saveLoraPrivatePreview(context.Background(), 1, "training-fixture-01", "model", "batch-fixture-0001", "generation-fixture-01", 1); !errors.Is(err, errLoraPrivatePreviewSource) {
		t.Fatal(err)
	}
	if _, err := app.saveLoraPrivateDescription(context.Background(), 1, "training-fixture-01", 0, "fixture"); !errors.Is(err, store.ErrAutoVerificationInvalid) {
		t.Fatal(err)
	}
}
