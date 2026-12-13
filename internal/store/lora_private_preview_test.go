package store

import (
	"strings"
	"testing"
)

func TestLoraPrivatePreviewInputLimits(t *testing.T) {
	p := LoraPrivatePreviewInput{UserID: 1, TrainingID: "training-fixture-01", ModelID: "model", BatchID: "batch-fixture-0001", GenerationID: "generation-fixture-01", SourceMediaID: 1, SourceSHA256: strings.Repeat("a", 64), SizeBytes: 1, MediaCipher: []byte("encrypted"), EmptyCipher: []byte("encrypted-empty")}
	if !validLoraPrivatePreviewInput(p) {
		t.Fatal("valid synthetic input rejected")
	}
	for _, bad := range []LoraPrivatePreviewInput{
		func() LoraPrivatePreviewInput { v := p; v.UserID = 0; return v }(),
		func() LoraPrivatePreviewInput { v := p; v.SourceSHA256 = "unverified"; return v }(),
		func() LoraPrivatePreviewInput { v := p; v.SizeBytes = MaxLoraPrivatePreviewBytes + 1; return v }(),
		func() LoraPrivatePreviewInput { v := p; v.MediaCipher = nil; return v }(),
	} {
		if validLoraPrivatePreviewInput(bad) {
			t.Fatal("invalid input accepted")
		}
	}
}
