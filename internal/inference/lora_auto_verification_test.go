package inference

import (
	"bytes"
	"testing"

	contentcrypto "ai-access-gateway/internal/content"
	"ai-access-gateway/internal/promptassistant"
)

func TestAutoVerificationMetadataEncryptionAndBinding(t *testing.T) {
	cipher, err := contentcrypto.NewCipher("synthetic-auto-verification-test-secret")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(nil, cipher)
	prepared := promptassistant.PreparedLoraVerification{Model: "test-model", Body: []byte("synthetic-private-image-request")}
	encrypted, err := client.EncryptAutoVerificationMetadata(prepared, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := cipher.DecryptBytesWithAAD(encrypted, autoVerificationMetadataAAD(1, 2))
	if err != nil {
		t.Fatal(err)
	}
	defer clear(plain)
	if bytes.Contains(plain, prepared.Body) {
		t.Fatal("request body leaked into metadata")
	}
	metadata, err := client.decodeAutoVerificationMetadata(encrypted, 1, 2)
	if err != nil || metadata.Request.Model != prepared.Model || len(metadata.BodySHA256) != 64 {
		t.Fatalf("invalid metadata: %v", err)
	}
	for _, ids := range [][2]int64{{2, 2}, {1, 3}, {0, 2}} {
		if _, err := client.decodeAutoVerificationMetadata(encrypted, ids[0], ids[1]); err == nil {
			t.Fatal("metadata accepted for another identity")
		}
	}
	if _, err := client.EncryptAutoVerificationMetadata(promptassistant.PreparedLoraVerification{Model: "test"}, 1, 2); err == nil {
		t.Fatal("missing request accepted")
	}
}
