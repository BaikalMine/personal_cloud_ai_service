package store

import (
	"strings"
	"testing"
)

func TestAutoVisionSetMultipleResults(t *testing.T) {
	hash := strings.Repeat("a", 64)
	spec := AutoVisionSetSpec{VerificationID: 1, UserID: 2, BatchPublicID: "batch-fixture", SnapshotID: "snapshot-fixture", SnapshotSHA256: hash,
		Assets: []AutoVerificationSourceAsset{{ID: "asset-fixture", SHA256: hash}},
		Items:  []AutoVisionItemSpec{{ID: "synthetic-item-0001", Position: 2, GenerationJobID: "synthetic-job-0001", MediaID: 1, MediaSHA256: hash}, {ID: "synthetic-item-0002", Position: 3, GenerationJobID: "synthetic-job-0002", MediaID: 2, MediaSHA256: hash}}}
	if !validAutoVisionSet(spec) {
		t.Fatal("valid multi-result set rejected")
	}
	bad := spec
	bad.Items = append([]AutoVisionItemSpec(nil), spec.Items...)
	bad.Items[1].ID = bad.Items[0].ID
	if validAutoVisionSet(bad) {
		t.Fatal("duplicate item identity accepted")
	}
	bad.Items[1] = spec.Items[1]
	bad.Items[1].MediaID = bad.Items[0].MediaID
	if validAutoVisionSet(bad) {
		t.Fatal("duplicate output accepted")
	}
	bad.Items[1] = spec.Items[1]
	bad.Items[1].Position = 1
	if validAutoVisionSet(bad) {
		t.Fatal("unordered positions accepted")
	}
	bad.Items[1] = spec.Items[1]
	bad.Items[1].MediaSHA256 = strings.Repeat("B", 64)
	if validAutoVisionSet(bad) {
		t.Fatal("invalid output hash accepted")
	}
	bad = spec
	bad.Assets = nil
	if validAutoVisionSet(bad) {
		t.Fatal("missing references accepted")
	}
}
