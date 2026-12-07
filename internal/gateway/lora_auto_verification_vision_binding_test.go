package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	contentcrypto "ai-access-gateway/internal/content"
	"ai-access-gateway/internal/promptassistant"
)

func TestPrepareAutoVisionBinding(t *testing.T) {
	cipher, err := contentcrypto.NewCipher("synthetic-auto-vision-binding-secret")
	if err != nil {
		t.Fatal(err)
	}
	endpoint, _ := url.Parse("http://127.0.0.1:1")
	app := &App{contentCipher: cipher, promptAssistant: promptassistant.NewClient(endpoint, "fixture-model")}
	ref, output := syntheticAutoVisionPNG(t, 16), syntheticAutoVisionPNG(t, 32)
	concept := promptassistant.LoraVerificationConcept{Type: "style", Trigger: "fixture"}
	receipt := autoVisionSourceMetadata{Version: 1, Concept: concept, VerificationID: 7, TrainingPublicID: "fixture-training", BatchPublicID: "fixture-batch", ModelID:"fixture-model", WorkflowID:"fixture-workflow", Family:"krea2", SnapshotID: "fixture-snapshot", SnapshotSHA256: strings.Repeat("a", 64), GenerationJobID: "fixture-generation", MediaID: 3,
		References: []autoVisionImageIdentity{{AssetID: "fixture-asset", OriginalSHA256: strings.Repeat("b", 64), PreparedSHA256: autoVisionHash(ref)}},
		Output:     autoVisionImageIdentity{OriginalSHA256: strings.Repeat("c", 64), PreparedSHA256: autoVisionHash(output)}}
	plain, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := cipher.EncryptBytesWithAAD(plain, autoVisionMetadataAAD(1, 7))
	if err != nil {
		t.Fatal(err)
	}
	sources := autoVisionSources{Concept: concept, References: []promptassistant.AssessmentImage{{MIMEType: "image/png", Data: ref}}, Output: promptassistant.AssessmentImage{MIMEType: "image/png", Data: output}, MetadataCipher: enc}
	prepared, err := app.prepareAutoVisionBinding(1, 7, sources)
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.clear()
	metadata, err := cipher.DecryptBytesWithAAD(prepared.MetadataCipher, autoVisionInferenceAAD(1, 7))
	if err != nil {
		t.Fatal(err)
	}
	defer clear(metadata)
	var saved autoVisionInferenceMetadata
	if json.Unmarshal(metadata, &saved) != nil || saved.RequestSHA256 != autoVisionHash(prepared.Request.Body) || saved.Sources.References[0].PreparedSHA256 != autoVisionHash(ref) || bytes.Contains(metadata, ref) || bytes.Contains(metadata, []byte(base64.StdEncoding.EncodeToString(ref))) {
		t.Fatal("invalid or sensitive metadata")
	}
	if _, err := app.prepareAutoVisionBinding(2, 7, sources); err == nil {
		t.Fatal("wrong owner accepted")
	}
	sources.References[0].Data = append([]byte(nil), ref...)
	sources.References[0].Data[len(ref)-1] ^= 1
	if _, err := app.prepareAutoVisionBinding(1, 7, sources); err == nil {
		t.Fatal("modified image accepted")
	}
	sources.References[0].Data = ref
	sources.Concept.Trigger = "changed"
	if _, err := app.prepareAutoVisionBinding(1, 7, sources); err == nil {
		t.Fatal("modified concept accepted")
	}
}
