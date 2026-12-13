package store

import (
	"strings"
	"testing"
)

func TestAutoVerificationInferenceSourceValidation(t *testing.T) {
	hash := strings.Repeat("a", 64)
	source := AutoVerificationInferenceSource{SnapshotID: "snapshot", SnapshotSHA256: hash, GenerationJobID: "output", MediaID: 1, MediaSHA256: hash, Assets: []AutoVerificationSourceAsset{{ID: "asset", SHA256: hash}}}
	if !validAutoVerificationSource(source) {
		t.Fatal("valid source rejected")
	}
	bad := source
	bad.Assets = []AutoVerificationSourceAsset{{ID: "asset", SHA256: hash}, {ID: "asset", SHA256: hash}}
	if validAutoVerificationSource(bad) {
		t.Fatal("duplicate asset accepted")
	}
	bad = source
	bad.MediaSHA256 = strings.Repeat("A", 64)
	if validAutoVerificationSource(bad) {
		t.Fatal("noncanonical hash accepted")
	}
	bad = source
	bad.Assets = nil
	if validAutoVerificationSource(bad) {
		t.Fatal("missing references accepted")
	}
}
