package gateway

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
	"ai-access-gateway/internal/store"
)

func loraDatasetTrainingForm(settings domain.LoraDatasetSettings) loraTrainingForm {
	return loraTrainingForm{ProfileID: settings.ProfileID, Name: settings.Name, OutputName: settings.OutputName,
		TriggerWord: settings.TriggerWord, ConceptType: settings.ConceptType, Preset: settings.Preset,
		Resolution: settings.Resolution, Caption: settings.GlobalCaption}
}

func loraDatasetTrainingCaptions(manifest domain.LoraDatasetManifest) ([]domain.LoraDatasetImage, []string, error) {
	images := make([]domain.LoraDatasetImage, 0, len(manifest.Images))
	values := make([]string, 0, len(manifest.Images))
	for _, item := range manifest.Images {
		if item.InTraining() {
			images = append(images, item)
			values = append(values, item.Caption)
		}
	}
	if len(images) < minLoraTrainingImages || len(images) > maxLoraTrainingImages {
		return nil, nil, datasetInputError("Включите от 5 до 100 изображений для обучения.")
	}
	captions, err := trainingCaptions(values, manifest.Settings.GlobalCaption, manifest.Settings.TriggerWord, len(images))
	if err != nil {
		return nil, nil, datasetInputError(err.Error())
	}
	return images, captions, nil
}

func (a *App) loraTrainingSnapshotSettings(ctx context.Context, job domain.LoraTrainingJob) (settings domain.LoraDatasetSettings, err error) {
	if job.DatasetSnapshotID == "" {
		return settings, nil
	}
	if job.UserID == nil || job.DatasetSnapshotHash == "" {
		return settings, errors.New("dataset snapshot binding is unavailable")
	}
	snapshot, err := a.store.LoraDatasetSnapshot(ctx, *job.UserID, job.DatasetSnapshotID)
	if err != nil {
		return settings, err
	}
	if snapshot.Hash != job.DatasetSnapshotHash {
		return settings, errors.New("dataset snapshot binding changed")
	}
	manifest, err := a.decodeLoraDatasetManifest(snapshot.ManifestCipher)
	if err != nil {
		return settings, err
	}
	encoded, err := json.Marshal(manifest)
	if err != nil {
		return settings, err
	}
	hash := sha256.Sum256(encoded)
	clear(encoded)
	if hex.EncodeToString(hash[:]) != snapshot.Hash {
		return settings, errors.New("dataset snapshot integrity check failed")
	}
	return manifest.Settings, nil
}

func (a *App) writeLoraDatasetTrainingArchive(ctx context.Context, snapshot domain.LoraDatasetSnapshot, target string) (int, error) {
	return a.writeLoraDatasetTrainingArchiveWithReferences(ctx, snapshot, target, false)
}

func (a *App) writeLoraDatasetTrainingArchiveWithReferences(ctx context.Context, snapshot domain.LoraDatasetSnapshot, target string, compare bool) (int, error) {
	manifest, err := a.decodeLoraDatasetManifest(snapshot.ManifestCipher)
	if err != nil {
		return 0, err
	}
	encoded, err := json.Marshal(manifest)
	if err != nil {
		return 0, err
	}
	hash := sha256.Sum256(encoded)
	clear(encoded)
	if hex.EncodeToString(hash[:]) != snapshot.Hash {
		return 0, errors.New("dataset version integrity check failed")
	}
	images, captions, err := loraDatasetTrainingCaptions(manifest)
	if err != nil {
		return 0, err
	}
	referenceHashes := make(map[string]bool)
	var references []domain.LoraDatasetAsset
	for _, item := range manifest.Images {
		if !item.ReferenceOnly {
			continue
		}
		asset, err := a.store.LoraSnapshotAsset(ctx, snapshot.UserID, snapshot.ID, snapshot.Hash, item.AssetID, snapshot.ManifestCipher)
		if err != nil {
			return 0, err
		}
		if referenceHashes[asset.Hash] {
			return 0, datasetInputError("Среди эталонов есть одинаковые изображения.")
		}
		referenceHashes[asset.Hash] = true
		references = append(references, asset)
	}
	file, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	success := false
	defer func() {
		file.Close()
		if !success {
			os.Remove(target)
		}
	}()
	archive := zip.NewWriter(file)
	defer archive.Close()
	var total int64
	for index, item := range images {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		asset, err := a.store.LoraDatasetAsset(ctx, snapshot.UserID, item.AssetID)
		if err != nil {
			return 0, err
		}
		if referenceHashes[asset.Hash] {
			return 0, datasetInputError("Эталон дублирует обучающий кадр. Оставьте изображение только в одной роли.")
		}
		total += asset.SizeBytes
		if total > domain.LoraDatasetMaxBytes {
			return 0, store.ErrLoraDatasetQuota
		}
		extension := ""
		switch asset.MIMEType {
		case "image/png":
			extension = ".png"
		case "image/jpeg":
			extension = ".jpg"
		case "image/webp":
			extension = ".webp"
		default:
			return 0, errors.New("unsupported dataset image format")
		}
		stem := fmt.Sprintf("images/%04d", index+1)
		err = func() error {
			image, err := a.materializeLoraDatasetAsset(ctx, asset)
			if err != nil {
				return err
			}
			defer image.Close()
			header := &zip.FileHeader{Name: stem + extension, Method: zip.Store}
			header.SetMode(0o600)
			entry, err := archive.CreateHeader(header)
			if err != nil {
				return err
			}
			_, err = io.Copy(entry, image)
			return err
		}()
		if err != nil {
			return 0, err
		}
		header := &zip.FileHeader{Name: stem + ".txt", Method: zip.Deflate}
		header.SetMode(0o600)
		entry, err := archive.CreateHeader(header)
		if err != nil {
			return 0, err
		}
		if _, err := io.WriteString(entry, captions[index]); err != nil {
			return 0, err
		}
	}
	if compare {
		if len(references) == 0 || len(references) > domain.LoraDatasetMaxReferences {
			return 0, datasetInputError("Для сравнения версий добавьте от одного до четырёх отдельных эталонов.")
		}
		for i, asset := range references {
			original, err := a.materializeLoraDatasetAsset(ctx, asset)
			if err != nil {
				return 0, err
			}
			data, err := io.ReadAll(io.LimitReader(original, maxLoraTrainingImageBytes+1))
			if err = errors.Join(err, original.Close()); err != nil {
				clear(data)
				return 0, err
			}
			image, _, err := prepareAutoVisionSource(data, asset.MIMEType, asset.Hash)
			if err != nil {
				return 0, datasetInputError("Не удалось подготовить эталон для сравнения версий.")
			}
			extension := map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/webp": "webp"}[image.MIMEType]
			header := &zip.FileHeader{Name: fmt.Sprintf("comparison-references/%d.%s", i+1, extension), Method: zip.Store}
			header.SetMode(0o600)
			entry, err := archive.CreateHeader(header)
			if err == nil {
				_, err = entry.Write(image.Data)
			}
			clear(image.Data)
			if err != nil {
				return 0, err
			}
		}
	}
	if err := archive.Close(); err != nil {
		return 0, err
	}
	if err := file.Close(); err != nil {
		return 0, err
	}
	info, err := os.Stat(target)
	if err != nil {
		return 0, err
	}
	if info.Size() > domain.LoraDatasetMaxBytes {
		return 0, store.ErrLoraDatasetQuota
	}
	success = true
	return len(images), nil
}

type loraAutoVerificationRequest struct {
	ImageLimit int    `json:"image_limit"`
	Prompt     string `json:"prompt,omitempty"`
	Seed       string `json:"seed,omitempty"`
}

func (a *App) makeLoraAutoVerificationPlan(userID int64, publicID, prompt string, request *loraAutoVerificationRequest) (*domain.LoraAutoVerificationPlan, error) {
	if request == nil {
		return nil, nil
	}
	if request.ImageLimit < 3 || request.ImageLimit > 600 {
		return nil, datasetInputError("Общий лимит автопроверки должен быть от 3 до 600 изображений.")
	}
	if len([]rune(request.Prompt)) > 2000 {
		return nil, datasetInputError("Тестовый промпт должен содержать не больше 2000 символов.")
	}
	testPrompt, seed := strings.TrimSpace(request.Prompt), strings.TrimSpace(request.Seed)
	if testPrompt != "" {
		testPrompt = ensureLoraCaptionTrigger(prompt, testPrompt)
	} else {
		testPrompt = prompt
	}
	if seed == "" {
		seed = "42"
	}
	plan, err := domain.NormalizeLoraVerificationPlan(domain.LoraVerificationPlan{Version: 1, Cases: []domain.LoraVerificationCase{{Prompt: testPrompt, Seed: seed}}, Weights: []string{"1"}})
	if err != nil {
		return nil, datasetInputError("Не удалось подготовить план автопроверки.")
	}
	plain, err := json.Marshal(plan)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(plain)
	cipher, err := a.contentCipher.EncryptBytesWithAAD(plain, []byte(fmt.Sprintf("lora-auto-plan:v1:%d:%s", userID, publicID)))
	if err != nil {
		return nil, err
	}
	return &domain.LoraAutoVerificationPlan{ImageLimit: request.ImageLimit, PlanCipher: cipher, PlanSHA256: hex.EncodeToString(sum[:])}, nil
}

func (a *App) handleLoraDatasetTraining(w http.ResponseWriter, r *http.Request, row domain.LoraDatasetRow, revision int64, auto *loraAutoVerificationRequest) {
	if auto != nil && !a.loraAutoVerificationConfigured() {
		writeGenerationError(w, http.StatusConflict, "Автопроверка пока недоступна. Обучение не запущено.")
		return
	}
	if auto != nil {
		ready, err := a.store.AutoLoraFeatureSchemaReady(r.Context())
		if err != nil || !ready {
			writeGenerationError(w, http.StatusConflict, "Автопроверка пока недоступна. Обучение не запущено.")
			return
		}
	}
	if row.Revision != revision {
		writeLoraDatasetError(w, store.ErrLoraDatasetConflict)
		return
	}
	manifest, err := a.decodeLoraDatasetManifest(row.ManifestCipher)
	if err != nil {
		writeLoraDatasetError(w, err)
		return
	}
	form := loraDatasetTrainingForm(manifest.Settings)
	if err := validateLoraTrainingForm(form); err != nil {
		writeLoraDatasetError(w, datasetInputError(err.Error()))
		return
	}
	included, _, err := loraDatasetTrainingCaptions(manifest)
	if err != nil {
		writeLoraDatasetError(w, err)
		return
	}
	preset, ok := loraTrainingPresetByID(form.Preset)
	if !ok {
		writeLoraDatasetError(w, datasetInputError("Выберите пресет обучения."))
		return
	}
	steps, ok := manifest.Settings.TrainingSteps(preset.Steps, len(included))
	if !ok {
		writeLoraDatasetError(w, datasetInputError(fmt.Sprintf("Бюджет обучения для этого набора должен составлять от %d до %d шагов.", domain.LoraTrainingMinSteps, domain.LoraTrainingMaxSteps)))
		return
	}
	profile, err := a.readyLoraTrainingProfile(r.Context(), form.ProfileID)
	if err != nil {
		writeGenerationError(w, http.StatusConflict, err.Error())
		return
	}
	if manifest.Settings.SaveCheckpoints && profile.CheckpointsProtocol != loratraining.CheckpointsProtocol {
		writeGenerationError(w, http.StatusConflict, "Агент обучения пока не поддерживает сохранение промежуточных версий.")
		return
	}
	compare := len(manifest.Settings.CheckpointCases) != 0
	if compare && (!a.checkpointComparisonAvailable(a.currentUser(r)) || !profile.CheckpointComparison || !hasLoraHeldOutReferences(manifest)) {
		writeGenerationError(w, http.StatusConflict, "Для сравнения нужны отдельные эталоны и профиль обучения с поддержкой сравнения.")
		return
	}
	if compare {
		if _, err := trainingCheckpointPlan(manifest.Settings, form.TriggerWord); err != nil {
			writeLoraDatasetError(w, datasetInputError("Проверьте промпты и сиды сравнения."))
			return
		}
	}
	_, hash, err := a.encryptLoraDatasetManifest(manifest)
	if err != nil {
		writeLoraDatasetError(w, err)
		return
	}
	user := a.currentUser(r)
	snapshot, err := a.store.CreateLoraDatasetSnapshot(r.Context(), user.ID, row.ID, revision, newRequestID(), hash)
	if err != nil {
		writeLoraDatasetError(w, err)
		return
	}
	publicID := newRequestID()
	autoPlan, err := a.makeLoraAutoVerificationPlan(user.ID, publicID, form.TriggerWord, auto)
	if err != nil {
		writeLoraDatasetError(w, err)
		return
	}
	workspace := filepath.Join(a.mediaSpoolDir(), "lora-training", publicID)
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		writeLoraDatasetError(w, err)
		return
	}
	keep := false
	defer func() {
		if !keep {
			os.RemoveAll(workspace)
		}
	}()
	archivePath := filepath.Join(workspace, "dataset.zip")
	count, err := a.writeLoraDatasetTrainingArchiveWithReferences(r.Context(), snapshot, archivePath, compare)
	if err != nil {
		writeLoraDatasetError(w, err)
		return
	}
	if count != len(included) {
		writeLoraDatasetError(w, errors.New("training archive count differs from dataset"))
		return
	}
	info, err := os.Stat(archivePath)
	if err != nil {
		writeLoraDatasetError(w, err)
		return
	}
	job, err := a.store.CreateLoraTrainingJob(r.Context(), domain.CreateLoraTrainingJobParams{
		AutoVerification: autoPlan,
		PublicID:         publicID, UserID: user.ID, UsernameSnapshot: user.Username, RequestID: publicID,
		ProfileID: profile.ID, Family: profile.Family, BaseModel: profile.BaseModel, Name: form.Name, OutputName: form.OutputName,
		TriggerWord: form.TriggerWord, ConceptType: form.ConceptType, Preset: preset.ID, Resolution: form.Resolution,
		MaxTrainSteps: steps, NetworkDim: preset.NetworkDim, NetworkAlpha: preset.NetworkAlpha, LearningRate: preset.LearningRate,
		Seed: randomTrainingSeed(), SampleCount: count, DatasetBytes: info.Size(), DatasetPath: archivePath,
		DatasetSnapshotID: snapshot.ID, DatasetSnapshotHash: snapshot.Hash,
	})
	if err != nil {
		writeLoraDatasetError(w, err)
		return
	}
	keep = true
	a.audit(r.Context(), &user.ID, "lora_training_created", "lora_training_job", &job.ID, a.clientIP(r), r.UserAgent(), map[string]any{
		"profile_id": profile.ID, "family": profile.Family, "samples": count, "preset": preset.ID, "resolution": form.Resolution, "dataset_snapshot_id": snapshot.ID, "dataset_snapshot_hash": snapshot.Hash,
		"epochs": manifest.Settings.Epochs, "max_steps": steps,
	})
	writeJSON(w, http.StatusCreated, map[string]any{"job": loraTrainingJSON(job, nil, false), "version": snapshot})
}

func trainingCheckpointPlan(settings domain.LoraDatasetSettings, trigger string) (*domain.LoraVerificationPlan, error) {
	if len(settings.CheckpointCases) == 0 {
		return nil, nil
	}
	cases := append([]domain.LoraVerificationCase(nil), settings.CheckpointCases...)
	for i := range cases {
		prompt := strings.TrimSpace(cases[i].Prompt)
		if prompt == "" || validateGenerationPrompt(prompt) != nil {
			return nil, domain.ErrLoraVerification
		}
		cases[i].Prompt = ensureLoraCaptionTrigger(trigger, prompt)
	}
	plan, err := loratraining.CheckpointComparisonPlan(cases)
	if err != nil {
		return nil, err
	}
	return &plan, nil
}

// A partial deployment must never accept a plan that cannot reach assessment
// and private preview; it would spend generation quota without the result.
func (a *App) loraAutoVerificationConfigured() bool {
	return a != nil && a.store != nil && a.store.GPUAdmissionDurableFenceEnabled() && a.contentCipher != nil && a.gpuCoordinator != nil &&
		a.promptAssistant.VisionConfigured() && a.loraTraining.Configured() && a.cfg.LoraAutoBatchWorkerEnabled &&
		a.cfg.LoraAutoVisionWorkerEnabled && a.cfg.LoraAutoVisionGPUEnabled && a.cfg.LoraPrivateSelectionEnabled &&
		a.cfg.ComfyGPUGuardRequired && a.cfg.OllamaGPUGuardRequired && a.cfg.MiningFencedCommands
}
