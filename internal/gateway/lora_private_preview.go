package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"ai-access-gateway/internal/store"
)

var errLoraPrivatePreviewSource = errors.New("private LoRA preview source unavailable")

func loraPrivateDescriptionAAD(userID int64, trainingID string) []byte {
	aad, _ := json.Marshal([]any{"lora-private-description-v1", userID, trainingID})
	return aad
}

func validPrivateLoraDescription(value string) bool {
	return utf8.ValidString(value) && !strings.ContainsRune(value, 0) && len(value) <= 12000
}

// This service has no HTTP route or worker. It only stores a private copy of a
// completed LoRA variant after proving and then transactionally rechecking it.
func (a *App) saveLoraPrivatePreview(ctx context.Context, userID int64, trainingID, modelID, batchID, generationID string, mediaID int64) (int64, bool, error) {
	return a.saveLoraPrivatePreviewWithAssessment(ctx, userID, trainingID, modelID, batchID, generationID, mediaID, nil)
}

func (a *App) saveLoraPrivatePreviewWithAssessment(ctx context.Context, userID int64, trainingID, modelID, batchID, generationID string, mediaID int64, assessment *store.LoraPrivatePreviewAssessment) (int64, bool, error) {
	if a == nil || a.store == nil || a.contentCipher == nil || userID <= 0 || mediaID <= 0 {
		return 0, false, errLoraPrivatePreviewSource
	}
	user, err := a.store.UserByID(ctx, userID)
	if err != nil {
		return 0, false, err
	}
	if user.Disabled || user.AccountExpiresAt.Valid && !user.AccountExpiresAt.Time.After(time.Now()) || !taskAccessScope(&user).Training || !user.CanUseService("quick_generation") {
		return 0, false, errLoraPrivatePreviewSource
	}
	job, err := a.store.LoraTrainingJobByPublicID(ctx, trainingID, userID, false)
	if err != nil {
		return 0, false, err
	}
	plan, err := a.store.AutoVerificationModelPlan(ctx, userID, trainingID, modelID)
	if err != nil {
		return 0, false, err
	}
	verification, err := a.store.LoraVerificationByBatch(ctx, userID, batchID)
	if err != nil {
		return 0, false, err
	}
	batch, err := a.store.GenerationBatchByPublicID(ctx, userID, batchID)
	if err != nil {
		return 0, false, err
	}
	if !autoResultHasBinding(job, plan, verification, batch) || plan.BatchID != batchID {
		return 0, false, errLoraPrivatePreviewSource
	}
	matched := false
	for _, member := range verification.Members {
		if member.JobID != nil && member.JobPublicID == generationID && member.State == "completed" && member.VariantIndex > 0 {
			matched = true
		}
	}
	if !matched {
		return 0, false, errLoraPrivatePreviewSource
	}
	source, err := a.loadGenerationOutputSource(ctx, userID, generationID, mediaID)
	if err != nil {
		return 0, false, err
	}
	if source.MediaType != "image" || source.SizeBytes <= 0 || source.SizeBytes > store.MaxLoraPrivatePreviewBytes || len(source.ContentHash) != 64 {
		return 0, false, errLoraPrivatePreviewSource
	}
	media, err := a.store.ContentMediaByIDForUser(ctx, mediaID, userID)
	if err != nil {
		return 0, false, err
	}
	if media.SizeBytes != source.SizeBytes || media.MIMEType != source.MIMEType || media.MediaType != "image" {
		return 0, false, errLoraPrivatePreviewSource
	}
	release, ok := a.mediaByteLimiter().tryAcquire(source.SizeBytes * 3)
	if !ok {
		return 0, false, errMediaMemoryBudget
	}
	defer release()
	plain, err := a.readContentMediaBytes(ctx, media, store.MaxLoraPrivatePreviewBytes)
	if err != nil {
		return 0, false, err
	}
	defer clear(plain)
	sum := sha256.Sum256(plain)
	if int64(len(plain)) != source.SizeBytes || hex.EncodeToString(sum[:]) != source.ContentHash || http.DetectContentType(plain) != source.MIMEType {
		return 0, false, errLoraPrivatePreviewSource
	}
	cipher, err := a.contentCipher.EncryptBytes(plain)
	if err != nil {
		return 0, false, err
	}
	empty, err := a.contentCipher.EncryptBytes(nil)
	if err != nil {
		return 0, false, err
	}
	return a.store.CreateLoraPrivatePreview(ctx, store.LoraPrivatePreviewInput{UserID: userID, TrainingID: trainingID, ModelID: modelID, BatchID: batchID, GenerationID: generationID, SourceMediaID: mediaID, SourceSHA256: source.ContentHash, SizeBytes: source.SizeBytes, MediaCipher: cipher, EmptyCipher: empty, Assessment: assessment})
}

func (a *App) saveLoraPrivateDescription(ctx context.Context, userID int64, trainingID string, revision int64, description string) (int64, error) {
	if a == nil || a.store == nil || a.contentCipher == nil || userID <= 0 {
		return 0, store.ErrAutoVerificationInvalid
	}
	if !validPrivateLoraDescription(description) {
		return 0, store.ErrAutoVerificationInvalid
	}
	cipher, err := a.contentCipher.EncryptBytesWithAAD([]byte(description), loraPrivateDescriptionAAD(userID, trainingID))
	if err != nil {
		return 0, err
	}
	return a.store.UpdateLoraPrivateDescription(ctx, userID, trainingID, revision, cipher)
}

type loraPrivatePreviewView struct {
	Data                     []byte
	MIMEType, Description    string
	Revision                 int64
	Sensitive, VisualPending bool
	MediaID                  int64
	SourceSHA256             string
	MediaCipherSHA256        string
}

// The caller must clear Data after use and enforce sensitive-content handling.
func (a *App) loadLoraPrivatePreview(ctx context.Context, userID int64, trainingID string) (loraPrivatePreviewView, error) {
	var out loraPrivatePreviewView
	if a == nil || a.store == nil || a.contentCipher == nil || userID <= 0 {
		return out, errLoraPrivatePreviewSource
	}
	p, err := a.store.LoraPrivatePreview(ctx, userID, trainingID)
	if err != nil {
		return out, err
	}
	if p.Media.SizeBytes <= 0 || p.Media.SizeBytes > store.MaxLoraPrivatePreviewBytes {
		return out, errLoraPrivatePreviewSource
	}
	data, err := a.contentCipher.DecryptBytes(p.Media.PayloadCipher)
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(data)
	if int64(len(data)) != p.Media.SizeBytes || hex.EncodeToString(sum[:]) != p.SourceSHA256 || http.DetectContentType(data) != p.Media.MIMEType {
		clear(data)
		return out, errLoraPrivatePreviewSource
	}
	if len(p.DescriptionCipher) > 0 {
		plain, err := a.contentCipher.DecryptBytesWithAAD(p.DescriptionCipher, loraPrivateDescriptionAAD(userID, trainingID))
		if err != nil {
			clear(data)
			return out, err
		}
		out.Description = string(plain)
		clear(plain)
		if !validPrivateLoraDescription(out.Description) {
			clear(data)
			return loraPrivatePreviewView{}, errLoraPrivatePreviewSource
		}
	}
	out.Data, out.MIMEType, out.Revision, out.Sensitive, out.VisualPending, out.MediaID, out.SourceSHA256 = data, p.Media.MIMEType, p.Revision, p.Sensitive, p.VisualPending, p.Media.ID, p.SourceSHA256
	out.MediaCipherSHA256 = autoHash(p.Media.PayloadCipher)
	return out, nil
}
