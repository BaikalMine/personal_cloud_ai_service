package inference

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/promptassistant"
	"ai-access-gateway/internal/store"
)

type autoVerificationMetadata struct {
	Request    promptassistant.PreparedLoraVerification `json:"request"`
	BodySHA256 string                                   `json:"body_sha256"`
}

// ErrInvalidAutoVerificationResult means the authenticated, durable response
// was read successfully but did not satisfy the assessment format.
var ErrInvalidAutoVerificationResult = errors.New("invalid automatic verification result")

func autoVerificationMetadataAAD(userID, verificationID int64) []byte {
	return []byte(fmt.Sprintf("lora-auto-verification/inference/v1/%d/%d", userID, verificationID))
}

// SubmitAutoVerification prepares an encrypted request and atomically records
// its binding. It is not called by any worker. Callers must persist and reuse
// the same metadata ciphertext on ambiguous commits; a new execution ID is not
// a retry. No executor may dispatch this kind until its source fences exist.
func (c *Client) SubmitAutoVerification(ctx context.Context, work domain.GPUWork, prepared promptassistant.PreparedLoraVerification, verificationID, userID, revision int64, metadataCipher, receiptCipher []byte, source store.AutoVerificationInferenceSource) (domain.GPUInference, error) {
	input, err := c.prepare(work, prepared.Body, prepared.Policy.Timeout)
	if err != nil {
		return domain.GPUInference{}, err
	}
	defer clear(input.RequestCipher)
	metadata, err := c.decodeAutoVerificationMetadata(metadataCipher, userID, verificationID)
	if err != nil || metadata.BodySHA256 != input.RequestHash || metadata.Request.Model != prepared.Model || metadata.Request.Policy.TimeoutMS != prepared.Policy.TimeoutMS || metadata.Request.CompareAxes != prepared.CompareAxes {
		return domain.GPUInference{}, fmt.Errorf("assessment metadata mismatch")
	}
	if err = c.validateAutoVisionReceipt(receiptCipher, userID, verificationID, input.RequestHash, prepared.Model, source); err != nil {
		return domain.GPUInference{}, err
	}
	return c.store.SubmitAutoVerificationGPUInference(ctx, input, verificationID, userID, revision, metadataCipher, receiptCipher, source)
}

// EncryptAutoVerificationMetadata contains no image body. Persist the returned
// ciphertext across submission retries, and clear plaintext request buffers.
func (c *Client) EncryptAutoVerificationMetadata(prepared promptassistant.PreparedLoraVerification, userID, verificationID int64) ([]byte, error) {
	if userID <= 0 || verificationID <= 0 || prepared.Model == "" || len(prepared.Body) == 0 {
		return nil, fmt.Errorf("invalid assessment metadata")
	}
	digest := sha256.Sum256(prepared.Body)
	plain, err := json.Marshal(autoVerificationMetadata{Request: prepared, BodySHA256: hex.EncodeToString(digest[:])})
	if err != nil {
		return nil, err
	}
	defer clear(plain)
	return c.cipher.EncryptBytesWithAAD(plain, autoVerificationMetadataAAD(userID, verificationID))
}

func (c *Client) decodeAutoVerificationMetadata(ciphertext []byte, userID, verificationID int64) (autoVerificationMetadata, error) {
	var metadata autoVerificationMetadata
	if userID <= 0 || verificationID <= 0 {
		return metadata, fmt.Errorf("invalid assessment metadata")
	}
	plain, err := c.cipher.DecryptBytesWithAAD(ciphertext, autoVerificationMetadataAAD(userID, verificationID))
	if err != nil {
		return metadata, err
	}
	defer clear(plain)
	if json.Unmarshal(plain, &metadata) != nil || metadata.Request.Model == "" || len(metadata.BodySHA256) != 64 {
		return autoVerificationMetadata{}, fmt.Errorf("invalid assessment metadata")
	}
	return metadata, nil
}

// RecoverAutoVerification only reads the already-bound request. It never
// submits or retries inference. The caller must durably persist the parsed
// assessment and keep an unconfirmed execution fenced until executor recovery.
func (c *Client) RecoverAutoVerification(ctx context.Context, userID, verificationID int64) (promptassistant.LoraVerificationAssessment, error) {
	result := promptassistant.LoraVerificationAssessment{Execution: promptassistant.ExecutionUnconfirmed}
	binding, err := c.store.AutoVerificationInference(ctx, userID, verificationID)
	if err != nil {
		return result, err
	}
	metadata, err := c.decodeAutoVerificationMetadata(binding.MetadataCipher, userID, verificationID)
	if err != nil {
		return result, err
	}
	job, err := c.store.GPUInference(ctx, binding.WorkID)
	if err != nil {
		return result, err
	}
	if job.RequestHash != metadata.BodySHA256 {
		return result, fmt.Errorf("assessment request mismatch")
	}
	if err = c.validateAutoVisionReceipt(binding.ReceiptCipher, userID, verificationID, job.RequestHash, metadata.Request.Model, binding.Source); err != nil {
		return result, err
	}
	saved, body, err := c.Wait(ctx, binding.WorkID, job.LeaseToken)
	if err != nil {
		if errors.Is(err, ErrNotDispatched) {
			result.Execution = promptassistant.ExecutionNotDispatched
		}
		if errors.Is(err, ErrStopped) {
			result.Execution = promptassistant.ExecutionStopped
		}
		return result, err
	}
	defer clear(body)
	current, err := c.store.AutoVerificationInference(ctx, userID, verificationID)
	if err != nil {
		return result, err
	}
	if current.WorkID != binding.WorkID {
		return result, fmt.Errorf("assessment binding changed")
	}
	assessment, err := promptassistant.ParseLoraVerificationResponse(metadata.Request, saved.ResponseStatus, body)
	if err != nil {
		return assessment, ErrInvalidAutoVerificationResult
	}
	return assessment, nil
}
