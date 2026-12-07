package inference

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"testing"
)

func TestAutoVerificationSourceImages(t *testing.T) {
	ref, output := []byte("synthetic reference"), []byte("synthetic output")
	hash := func(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }
	body := func(images []string) []byte {
		encoded, err := json.Marshal(map[string]any{"messages": []any{map[string]any{"role": "system"}, map[string]any{"role": "user", "images": images}}})
		if err != nil {
			t.Fatal(err)
		}
		return encoded
	}
	images := []string{base64.StdEncoding.EncodeToString(ref), base64.StdEncoding.EncodeToString(output)}
	if err := validateAutoVerificationSourceImages(body(images), []string{hash(ref)}, hash(output)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		refs   []string
		out    string
		images []string
	}{
		{[]string{hash(output)}, hash(ref), images},
		{[]string{hash(ref)}, hash(output), []string{images[1], images[0]}},
		{[]string{hash(ref)}, hash(output), []string{images[0], "invalid!"}},
		{nil, hash(output), images},
		{[]string{hash(ref)}, "", images},
	} {
		if err := validateAutoVerificationSourceImages(body(tc.images), tc.refs, tc.out); err == nil {
			t.Fatal("invalid source accepted")
		}
	}
}
