package gateway

import (
	"strings"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
)

func TestSelectAutoVisionReferences(t *testing.T) {
	manifest := domain.LoraDatasetManifest{Images: []domain.LoraDatasetImage{{AssetID: "excluded", Excluded: true}, {AssetID: "a"}, {AssetID: "a"}, {AssetID: "b"}, {AssetID: "c"}, {AssetID: "d"}, {AssetID: "e"}}}
	ids, err := selectAutoVisionReferences(manifest)
	if err != nil || len(ids) != 4 || ids[0] != "a" || ids[1] != "b" || ids[3] != "d" {
		t.Fatalf("unexpected selection: %v %v", ids, err)
	}
	if _, err = selectAutoVisionReferences(domain.LoraDatasetManifest{Images: []domain.LoraDatasetImage{{AssetID: "excluded", Excluded: true}}}); err == nil {
		t.Fatal("empty reference set accepted")
	}
}

func TestHeldOutReferencesStayOutOfTrainingAndGenerationInput(t *testing.T) {
	manifest := domain.LoraDatasetManifest{Version: 1, Settings: domain.LoraDatasetSettings{GlobalCaption: "A portrait.", TriggerWord: "test_token"}}
	for _, id := range []string{"train-a", "train-b", "train-c", "train-d", "train-e"} {
		manifest.Images = append(manifest.Images, domain.LoraDatasetImage{ID: id, AssetID: id})
	}
	manifest.Images = append([]domain.LoraDatasetImage{{ID: "held-out", AssetID: "held-out", ReferenceOnly: true}}, manifest.Images...)
	images, captions, err := loraDatasetTrainingCaptions(manifest)
	if err != nil || len(images) != 5 || len(captions) != 5 || images[0].AssetID != "train-a" {
		t.Fatalf("training split incorrect: %v, %v", images, err)
	}
	input, err := selectLoraAutoReference(manifest)
	if err != nil || input.AssetID != "train-a" {
		t.Fatalf("generation input used held-out reference: %v, %v", input, err)
	}
	refs, err := selectAutoVisionReferences(manifest)
	if err != nil || len(refs) != 1 || refs[0] != "held-out" || autoVisionManifestAssets(manifest, refs) != nil {
		t.Fatalf("evaluation did not select the held-out reference: %v, %v", refs, err)
	}
	if autoVisionManifestAssets(manifest, []string{"train-a"}) == nil {
		t.Fatal("evaluation accepted a training frame in place of a held-out reference")
	}
}

func TestSelectAutoVisionVariants(t *testing.T) {
	now := time.Now()
	baseline, first, second := int64(1), int64(2), int64(3)
	batch := domain.GenerationBatch{TotalCount: 3, CompletedCount: 3}
	verification := domain.LoraVerification{Members: []domain.LoraVerificationMember{
		{LoraVerificationMemberSpec: domain.LoraVerificationMemberSpec{Position: 1, VariantIndex: 0, Weight: "0"}, JobID: &baseline, JobPublicID: "baseline", State: "completed"},
		{LoraVerificationMemberSpec: domain.LoraVerificationMemberSpec{Position: 2, VariantIndex: 1, Weight: "0.5"}, JobID: &first, JobPublicID: "first", State: "completed"},
		{LoraVerificationMemberSpec: domain.LoraVerificationMemberSpec{Position: 3, VariantIndex: 2, Weight: "1"}, JobID: &second, JobPublicID: "second", State: "completed"},
	}}
	hash := strings.Repeat("a", 64)
	outputs := map[string][]domain.GenerationOutputSource{
		"first":  {{MediaID: 11, MediaType: "image", SizeBytes: 100, ContentHash: hash, ExpiresAt: now.Add(time.Minute)}},
		"second": {{MediaID: 12, MediaType: "image", SizeBytes: 100, ContentHash: hash, ExpiresAt: now.Add(time.Minute)}},
	}
	items, err := selectAutoVisionVariants(batch, verification, outputs, now)
	if err != nil || len(items) != 2 || items[0].GenerationJobID != "first" || items[1].GenerationJobID != "second" {
		t.Fatalf("wrong variants: %+v %v", items, err)
	}
	badBatch := batch
	badBatch.CompletedCount = 2
	badBatch.ActiveCount = 1
	if _, err := selectAutoVisionVariants(badBatch, verification, outputs, now); err == nil {
		t.Fatal("unfinished batch accepted")
	}
	bad := verification
	bad.Members = append([]domain.LoraVerificationMember(nil), verification.Members...)
	bad.Members[1].State = "failed"
	if _, err := selectAutoVisionVariants(batch, bad, outputs, now); err == nil {
		t.Fatal("failed member accepted")
	}
	bad = verification
	bad.Members = append([]domain.LoraVerificationMember(nil), verification.Members...)
	bad.Members[1].Weight = "0.0"
	if _, err := selectAutoVisionVariants(batch, bad, outputs, now); err == nil {
		t.Fatal("zero-weight variant accepted")
	}
	bad = verification
	bad.Members = append([]domain.LoraVerificationMember(nil), verification.Members...)
	bad.Members[2].Seed = 99
	if _, err := selectAutoVisionVariants(batch, bad, outputs, now); err == nil {
		t.Fatal("variant from another seed accepted")
	}
	badOutputs := map[string][]domain.GenerationOutputSource{"first": outputs["first"], "second": {}}
	if _, err := selectAutoVisionVariants(batch, verification, badOutputs, now); err == nil {
		t.Fatal("missing output accepted")
	}
	badOutputs["second"] = append(outputs["second"], outputs["second"][0])
	if _, err := selectAutoVisionVariants(batch, verification, badOutputs, now); err == nil {
		t.Fatal("ambiguous output accepted")
	}
	badOutputs["second"] = []domain.GenerationOutputSource{{MediaID: 12, MediaType: "image", SizeBytes: 100, ContentHash: hash, ExpiresAt: now}}
	if _, err := selectAutoVisionVariants(batch, verification, badOutputs, now); err == nil {
		t.Fatal("expired output accepted")
	}
	badOutputs["second"] = outputs["first"]
	if _, err := selectAutoVisionVariants(batch, verification, badOutputs, now); err == nil {
		t.Fatal("shared output accepted")
	}
}
