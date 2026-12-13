package inference

import (
	"encoding/json"
	"errors"
	"fmt"

	"ai-access-gateway/internal/store"
)

type autoVisionReceipt struct {
	Version       int    `json:"version"`
	RequestSHA256 string `json:"request_sha256"`
	Request       struct {
		Model string `json:"model"`
	} `json:"request"`
	Sources struct {
		Version         int    `json:"version"`
		VerificationID  int64  `json:"verification_id"`
		TrainingID      string `json:"training_public_id"`
		BatchID         string `json:"batch_public_id"`
		ModelID         string `json:"model_id"`
		WorkflowID      string `json:"workflow_id"`
		Family          string `json:"family"`
		SnapshotID      string `json:"snapshot_id"`
		SnapshotSHA256  string `json:"snapshot_sha256"`
		GenerationJobID string `json:"generation_job_id"`
		MediaID         int64  `json:"media_id"`
		References      []struct {
			AssetID        string `json:"asset_id"`
			OriginalSHA256 string `json:"original_sha256"`
		} `json:"references"`
		Output struct {
			OriginalSHA256 string `json:"original_sha256"`
		} `json:"output"`
	} `json:"sources"`
}

func (c *Client) validateAutoVisionReceipt(ciphertext []byte, userID, verificationID int64, requestHash, model string, source store.AutoVerificationInferenceSource) error {
	if userID <= 0 || verificationID <= 0 {
		return errors.New("invalid assessment receipt")
	}
	aad := []byte(fmt.Sprintf("gateway:lora-auto-vision-inference:v1:%d:%d", userID, verificationID))
	plain, err := c.cipher.DecryptBytesWithAAD(ciphertext, aad)
	if err != nil {
		return errors.New("invalid assessment receipt")
	}
	defer clear(plain)
	var r autoVisionReceipt
	if json.Unmarshal(plain, &r) != nil || r.Version != 1 || r.Sources.Version != 1 || r.Sources.VerificationID != verificationID || source.TrainingID == "" || source.BatchID == "" || source.ModelID == "" || source.WorkflowID == "" || source.Family == "" || r.Sources.TrainingID != source.TrainingID || r.Sources.BatchID != source.BatchID || r.Sources.ModelID != source.ModelID || r.Sources.WorkflowID != source.WorkflowID || r.Sources.Family != source.Family || r.RequestSHA256 != requestHash || r.Request.Model != model || r.Sources.SnapshotID != source.SnapshotID || r.Sources.SnapshotSHA256 != source.SnapshotSHA256 || r.Sources.GenerationJobID != source.GenerationJobID || r.Sources.MediaID != source.MediaID || r.Sources.Output.OriginalSHA256 != source.MediaSHA256 || len(r.Sources.References) != len(source.Assets) || len(source.Assets) == 0 {
		return errors.New("invalid assessment receipt")
	}
	for i, asset := range source.Assets {
		if r.Sources.References[i].AssetID != asset.ID || r.Sources.References[i].OriginalSHA256 != asset.SHA256 {
			return errors.New("invalid assessment receipt")
		}
	}
	return nil
}
