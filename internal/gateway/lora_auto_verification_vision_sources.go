package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"strings"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/promptassistant"
)

var errAutoVisionSource = errors.New("automatic verification source unavailable")

type autoVisionImageIdentity struct {
	AssetID        string `json:"asset_id,omitempty"`
	OriginalSHA256 string `json:"original_sha256"`
	PreparedSHA256 string `json:"prepared_sha256"`
}

type autoVisionSourceMetadata struct {
	Version          int                       `json:"version"`
	Concept          promptassistant.LoraVerificationConcept `json:"concept"`
	VerificationID   int64                     `json:"verification_id"`
	TrainingPublicID string                    `json:"training_public_id"`
	BatchPublicID    string                    `json:"batch_public_id"`
	ModelID          string                    `json:"model_id"`
	WorkflowID       string                    `json:"workflow_id"`
	Family           string                    `json:"family"`
	SnapshotID       string                    `json:"snapshot_id"`
	SnapshotSHA256   string                    `json:"snapshot_sha256"`
	GenerationJobID  string                    `json:"generation_job_id"`
	MediaID          int64                     `json:"media_id"`
	References       []autoVisionImageIdentity `json:"references"`
	Output           autoVisionImageIdentity   `json:"output"`
}

type autoVisionSources struct {
	Concept        promptassistant.LoraVerificationConcept
	References     []promptassistant.AssessmentImage
	Output         promptassistant.AssessmentImage
	MetadataCipher []byte
}

func (s *autoVisionSources) clear() {
	for i := range s.References {
		clear(s.References[i].Data)
	}
	clear(s.Output.Data)
	clear(s.MetadataCipher)
}

func autoVisionMetadataAAD(userID, verificationID int64) []byte {
	return []byte(fmt.Sprintf("gateway:lora-auto-vision-sources:v1:%d:%d", userID, verificationID))
}

func autoVisionHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// prepareAutoVisionSource verifies original bytes before any normalization.
// It takes ownership of original, including on failure.
func prepareAutoVisionSource(original []byte, mime, expected string) (promptassistant.AssessmentImage, autoVisionImageIdentity, error) {
	var identity autoVisionImageIdentity
	mime = strings.ToLower(strings.TrimSpace(mime))
	if len(original) == 0 || len(original) > maxLoraTrainingImageBytes || len(expected) != 64 || autoVisionHash(original) != expected || http.DetectContentType(original) != mime {
		clear(original)
		return promptassistant.AssessmentImage{}, identity, errAutoVisionSource
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(original))
	if err != nil || config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > 16_000_000 {
		clear(original)
		return promptassistant.AssessmentImage{}, identity, errAutoVisionSource
	}
	prepared, preparedMIME, transformed, err := prepareVisionReference(original, mime)
	if err != nil {
		clear(original)
		return promptassistant.AssessmentImage{}, identity, errAutoVisionSource
	}
	if transformed {
		clear(original)
	}
	if len(prepared) == 0 || len(prepared) > promptassistant.ReferenceAssessmentMaxImageBytes {
		clear(prepared)
		return promptassistant.AssessmentImage{}, identity, errAutoVisionSource
	}
	identity.OriginalSHA256, identity.PreparedSHA256 = expected, autoVisionHash(prepared)
	return promptassistant.AssessmentImage{MIMEType: preparedMIME, Data: prepared}, identity, nil
}

func autoVisionManifestAssets(manifest domain.LoraDatasetManifest, ids []string) error {
	if len(ids) < 1 || len(ids) > promptassistant.ReferenceAssessmentMaxReferences {
		return errAutoVisionSource
	}
	available := make(map[string]bool)
	hasHeldOut := hasLoraHeldOutReferences(manifest)
	for _, image := range manifest.Images {
		if hasHeldOut && image.ReferenceOnly || !hasHeldOut && image.InTraining() {
			available[image.AssetID] = true
		}
	}
	seen := make(map[string]bool)
	for _, id := range ids {
		if id == "" || !available[id] || seen[id] {
			return errAutoVisionSource
		}
		seen[id] = true
	}
	if hasHeldOut && len(seen) != len(available) {
		return errAutoVisionSource
	}
	return nil
}

// loadAutoVisionSources does not dispatch or persist a job. The caller owns and
// must clear the returned image buffers and encrypted metadata. Recheck all
// identities, permission and cancellation at submission, claim and recovery.
func (a *App) loadAutoVisionSources(ctx context.Context, userID int64, trainingID, modelID, batchID, generationID string, mediaID int64, assetIDs []string) (out autoVisionSources, err error) {
	if a == nil || a.store == nil || a.contentCipher == nil || userID <= 0 || mediaID <= 0 {
		return out, errAutoVisionSource
	}
	defer func() {
		if err != nil {
			out.clear()
			out = autoVisionSources{}
		}
	}()
	user, err := a.store.UserByID(ctx, userID)
	if err != nil {
		return out, err
	}
	if user.Disabled || user.AccountExpiresAt.Valid && !user.AccountExpiresAt.Time.After(time.Now()) || (user.Role != "admin" && (!user.CanTrainImageLora || !user.CanUseQuickGeneration)) {
		return out, errAutoVisionSource
	}
	verification, err := a.store.AutoVerification(ctx, userID, trainingID, modelID)
	if err != nil {
		return out, err
	}
	if verification.State != "running" {
		return out, errAutoVisionSource
	}
	training, err := a.store.LoraTrainingJobByPublicID(ctx, trainingID, userID, false)
	if err != nil {
		return out, err
	}
	if training.ID != verification.TrainingJobID || training.State != domain.LoraTrainingCompleted || training.DatasetSnapshotID == "" || training.DatasetSnapshotHash == "" {
		return out, errAutoVisionSource
	}
	plan, err := a.store.AutoVerificationModelPlan(ctx, userID, trainingID, modelID)
	if err != nil {
		return out, err
	}
	if plan.State != "submitted" || plan.BatchID != batchID {
		return out, errAutoVisionSource
	}
	batch, err := a.store.LoraVerificationByBatch(ctx, userID, batchID)
	if err != nil {
		return out, err
	}
	if batch.TrainingJobID == nil || *batch.TrainingJobID != training.ID || batch.ModelID != modelID || batch.RequestSHA256 != plan.PlanSHA256 || batch.DatasetSnapshotID != training.DatasetSnapshotID || batch.DatasetSnapshotHash != training.DatasetSnapshotHash {
		return out, errAutoVisionSource
	}
	generationBatch, err := a.store.GenerationBatchByPublicID(ctx, userID, batchID)
	if err != nil || generationBatch.ID != batch.BatchID || generationBatch.WorkflowID == "" { return out, errAutoVisionSource }
	assessedPosition := -1
	for i, member := range batch.Members {
		if member.JobPublicID == generationID && member.JobID != nil && member.State == "completed" && member.VariantIndex > 0 {
			assessedPosition = i
			break
		}
	}
	if assessedPosition < 0 {
		return out, errAutoVisionSource
	}
	snapshot, err := a.store.LoraDatasetSnapshot(ctx, userID, training.DatasetSnapshotID)
	if err != nil {
		return out, err
	}
	if snapshot.Hash != training.DatasetSnapshotHash {
		return out, errAutoVisionSource
	}
	manifest, err := a.decodeLoraDatasetManifest(snapshot.ManifestCipher)
	if err != nil {
		return out, err
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		return out, err
	}
	manifestHash := autoVisionHash(manifestBytes)
	clear(manifestBytes)
	if manifestHash != snapshot.Hash || manifest.Settings.TriggerWord != training.TriggerWord || manifest.Settings.ConceptType != training.ConceptType || autoVisionManifestAssets(manifest, assetIDs) != nil {
		return out, errAutoVisionSource
	}
	release, acquired := a.mediaByteLimiter().tryAcquire(promptAssistantMemoryReservation)
	if !acquired {
		return out, errMediaMemoryBudget
	}
	defer release()
	out.Concept = promptassistant.LoraVerificationConcept{Type: training.ConceptType, Trigger: training.TriggerWord}
	if hasLoraHeldOutReferences(manifest) {
		frozen, err := a.store.AutoVerificationPlanSnapshot(ctx, userID, trainingID)
		if err != nil {
			return out, err
		}
		testPlan, err := a.decodeSingleAutoVisionPlan(userID, trainingID, frozen.PlanCipher, frozen.PlanSHA256)
		if err != nil {
			return out, err
		}
		members, err := testPlan.Members()
		if err != nil || assessedPosition >= len(members) || members[assessedPosition] != batch.Members[assessedPosition].LoraVerificationMemberSpec {
			return out, errAutoVisionSource
		}
		out.Concept.TestPrompt = testPlan.Cases[members[assessedPosition].CaseIndex].Prompt
	}
	metadata := autoVisionSourceMetadata{Version: 1, Concept: out.Concept, VerificationID: verification.ID, TrainingPublicID: trainingID, BatchPublicID: batchID, ModelID:modelID, WorkflowID:generationBatch.WorkflowID, Family:training.Family, SnapshotID: snapshot.ID, SnapshotSHA256: snapshot.Hash, GenerationJobID: generationID, MediaID: mediaID}
	var total int
	for _, id := range assetIDs {
		asset, e := a.store.LoraDatasetAsset(ctx, userID, id)
		if e != nil {
			return out, e
		}
		file, e := a.materializeLoraDatasetAsset(ctx, asset)
		if e != nil {
			return out, e
		}
		data, e := io.ReadAll(io.LimitReader(file, maxLoraTrainingImageBytes+1))
		closeErr := file.Close()
		if e != nil || closeErr != nil {
			clear(data)
			return out, errAutoVisionSource
		}
		img, identity, e := prepareAutoVisionSource(data, asset.MIMEType, asset.Hash)
		if e != nil {
			return out, e
		}
		identity.AssetID = id
		out.References = append(out.References, img)
		metadata.References = append(metadata.References, identity)
		total += len(img.Data)
		if total > promptassistant.ReferenceAssessmentMaxTotalBytes {
			return out, errAutoVisionSource
		}
	}
	source, err := a.loadGenerationOutputSource(ctx, userID, generationID, mediaID)
	if err != nil {
		return out, err
	}
	if source.MediaType != "image" || source.SizeBytes <= 0 || source.SizeBytes > maxLoraTrainingImageBytes || len(source.ContentHash) != 64 {
		return out, errAutoVisionSource
	}
	media, err := a.store.ContentMediaByIDForUser(ctx, mediaID, userID)
	if err != nil {
		return out, err
	}
	if media.SizeBytes != source.SizeBytes || media.MIMEType != source.MIMEType || media.MediaType != source.MediaType {
		return out, errAutoVisionSource
	}
	data, err := a.readContentMediaBytes(ctx, media, maxLoraTrainingImageBytes)
	if err != nil {
		return out, err
	}
	out.Output, metadata.Output, err = prepareAutoVisionSource(data, source.MIMEType, source.ContentHash)
	if err != nil {
		return out, err
	}
	if total+len(out.Output.Data) > promptassistant.ReferenceAssessmentMaxTotalBytes {
		return out, errAutoVisionSource
	}
	plain, err := json.Marshal(metadata)
	if err != nil {
		return out, err
	}
	defer clear(plain)
	out.MetadataCipher, err = a.contentCipher.EncryptBytesWithAAD(plain, autoVisionMetadataAAD(userID, verification.ID))
	return out, err
}
