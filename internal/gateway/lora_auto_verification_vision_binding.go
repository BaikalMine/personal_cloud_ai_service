package gateway

import (
	"encoding/json"
	"errors"
	"fmt"

	"ai-access-gateway/internal/promptassistant"
	"ai-access-gateway/internal/store"
)

// autoVisionPreparedBinding is a staging value, not a durable queue binding.
// Both buffers must be cleared after use; no dispatcher currently consumes it.
type autoVisionPreparedBinding struct {
	Request        promptassistant.PreparedLoraVerification
	MetadataCipher []byte
	Source store.AutoVerificationInferenceSource
}

func (b *autoVisionPreparedBinding) clear() {
	clear(b.Request.Body)
	clear(b.MetadataCipher)
}

type autoVisionInferenceMetadata struct {
	Version       int                                      `json:"version"`
	Sources       autoVisionSourceMetadata                 `json:"sources"`
	Request       promptassistant.PreparedLoraVerification `json:"request"`
	RequestSHA256 string                                   `json:"request_sha256"`
}

func autoVisionInferenceAAD(userID, verificationID int64) []byte {
	return []byte(fmt.Sprintf("gateway:lora-auto-vision-inference:v1:%d:%d", userID, verificationID))
}

// prepareAutoVisionBinding verifies the loader's encrypted source receipt and
// binds its processed images to the prepared request. It never dispatches work.
func (a *App) prepareAutoVisionBinding(userID, verificationID int64, sources autoVisionSources) (out autoVisionPreparedBinding, err error) {
	if a == nil || a.contentCipher == nil || a.promptAssistant == nil || userID <= 0 || verificationID <= 0 {
		return out, errAutoVisionSource
	}
	plain, err := a.contentCipher.DecryptBytesWithAAD(sources.MetadataCipher, autoVisionMetadataAAD(userID, verificationID))
	if err != nil {
		return out, errAutoVisionSource
	}
	defer clear(plain)
	var receipt autoVisionSourceMetadata
	if json.Unmarshal(plain, &receipt) != nil || receipt.Version != 1 || receipt.VerificationID != verificationID || receipt.Concept != sources.Concept || receipt.TrainingPublicID == "" || receipt.BatchPublicID == "" || receipt.ModelID == "" || receipt.WorkflowID == "" || receipt.Family == "" || receipt.SnapshotID == "" || len(receipt.SnapshotSHA256) != 64 || receipt.GenerationJobID == "" || receipt.MediaID <= 0 || len(receipt.References) != len(sources.References) || len(receipt.References) == 0 || len(receipt.References) > promptassistant.ReferenceAssessmentMaxReferences {
		return out, errAutoVisionSource
	}
	seen := make(map[string]bool)
	for i, identity := range receipt.References {
		if identity.AssetID == "" || seen[identity.AssetID] || len(identity.OriginalSHA256) != 64 || identity.PreparedSHA256 != autoVisionHash(sources.References[i].Data) {
			return out, errAutoVisionSource
		}
		seen[identity.AssetID] = true
	}
	if receipt.Output.AssetID != "" || len(receipt.Output.OriginalSHA256) != 64 || receipt.Output.PreparedSHA256 != autoVisionHash(sources.Output.Data) {
		return out, errAutoVisionSource
	}
	out.Source = store.AutoVerificationInferenceSource{TrainingID:receipt.TrainingPublicID, BatchID:receipt.BatchPublicID, ModelID:receipt.ModelID, WorkflowID:receipt.WorkflowID, Family:receipt.Family, SnapshotID: receipt.SnapshotID, SnapshotSHA256: receipt.SnapshotSHA256, GenerationJobID: receipt.GenerationJobID, MediaID: receipt.MediaID, MediaSHA256: receipt.Output.OriginalSHA256}
	for _, identity := range receipt.References { out.Source.Assets = append(out.Source.Assets, store.AutoVerificationSourceAsset{ID: identity.AssetID, SHA256: identity.OriginalSHA256}) }
	out.Request, err = a.promptAssistant.PrepareLoraVerification(sources.Concept, sources.References, sources.Output)
	if err != nil {
		return out, err
	}
	defer func() {
		if err != nil {
			out.clear()
			out = autoVisionPreparedBinding{}
		}
	}()
	metadata, err := json.Marshal(autoVisionInferenceMetadata{Version: 1, Sources: receipt, Request: out.Request, RequestSHA256: autoVisionHash(out.Request.Body)})
	if err != nil {
		return out, errors.New("invalid automatic verification metadata")
	}
	defer clear(metadata)
	out.MetadataCipher, err = a.contentCipher.EncryptBytesWithAAD(metadata, autoVisionInferenceAAD(userID, verificationID))
	return out, err
}
