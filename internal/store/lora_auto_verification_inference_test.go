package store

import (
	"strings"
	"testing"

	"ai-access-gateway/internal/domain"
)

func TestAutoVerificationInferenceInputBounds(t *testing.T) {
	input := domain.GPUInference{ID: "work-id", LeaseToken: "lease", RequestHash: strings.Repeat("a", 64), RequestCipher: []byte("encrypted"), TimeoutMS: 1000}
	if !validAutoVerificationInference(input, 1, 2, []byte("metadata")) {
		t.Fatal("valid input rejected")
	}
	for _, bad := range []domain.GPUInference{
		{ID: "work-id", LeaseToken: "lease", RequestHash: strings.Repeat("a", 64), TimeoutMS: 1000},
		{ID: "work-id", LeaseToken: "lease", RequestHash: "invalid", RequestCipher: []byte("x"), TimeoutMS: 1000},
		{ID: "work-id", LeaseToken: "lease", RequestHash: strings.Repeat("a", 64), RequestCipher: []byte("x"), TimeoutMS: 999},
		{ID: "work-id", RequestHash: strings.Repeat("a", 64), RequestCipher: []byte("x"), TimeoutMS: 1000},
	} {
		if validAutoVerificationInference(bad, 1, 2, []byte("metadata")) {
			t.Fatal("invalid inference accepted")
		}
	}
	if validAutoVerificationInference(input, 0, 2, []byte("metadata")) || validAutoVerificationInference(input, 1, 0, []byte("metadata")) || validAutoVerificationInference(input, 1, 2, nil) || validAutoVerificationInference(input, 1, 2, make([]byte, 65537)) {
		t.Fatal("invalid binding accepted")
	}
	if AutoVerificationGPUKind.Valid() {
		t.Fatal("unfenced work kind must remain disabled")
	}
	if autoVerificationGPUKey(1) == autoVerificationGPUKey(2) {
		t.Fatal("work keys collide")
	}
}
