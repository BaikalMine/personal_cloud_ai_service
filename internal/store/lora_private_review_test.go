package store

import "testing"

func TestPrivateApprovalSnapshotComparison(t *testing.T) {
	a := LoraPrivateReview{TrainingJobID: 1, UserID: 2, PreviewMediaID: 3, PreviewRevision: 4, VerificationID: 5, ResultRevision: 6, ResultSHA256: "hash", ResultCipher: []byte("cipher"), SourceMediaID: 7, InferenceWorkID: "work", GenerationID: "generation", SourceSHA256: "source"}
	b := a
	if !sameLoraPrivateReviewSnapshot(a, b) {
		t.Fatal("same snapshot rejected")
	}
	b.PreviewRevision++
	if sameLoraPrivateReviewSnapshot(a, b) {
		t.Fatal("stale preview accepted")
	}
	b = a
	b.UserID++
	if sameLoraPrivateReviewSnapshot(a, b) {
		t.Fatal("foreign owner accepted")
	}
	b = a
	b.ResultCipher = []byte("other")
	if sameLoraPrivateReviewSnapshot(a, b) {
		t.Fatal("changed result accepted")
	}
	b = a
	b.SourceMediaID++
	if sameLoraPrivateReviewSnapshot(a, b) {
		t.Fatal("different source accepted")
	}
}
