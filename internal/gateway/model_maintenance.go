package gateway

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"path"
	"strings"
	"time"

	"ai-access-gateway/internal/modelmanager"
	"ai-access-gateway/internal/store"
	"ai-access-gateway/internal/updates"
)

var errModelRemovalStateUnconfirmed = errors.New("model removal: active task state unconfirmed")

const modelRemovalStateUnconfirmedMessage = "Не удалось проверить очередь задач. Файл не изменён."
const modelRemovalBusyMessage = "Сейчас есть активные задачи или установки. Дождитесь завершения и попробуйте снова."

func (a *App) handleModelMaintenance(w http.ResponseWriter, r *http.Request, ctx context.Context, action string) {
	var in struct {
		Token   string `json:"token"`
		Confirm string `json:"confirm"`
	}
	if !a.modelBody(w, r, &in) {
		return
	}
	scope := "item"
	if action == "delete-lora" || action == "delete-model" {
		scope = "delete-lora"
	}
	item, err := a.readModelToken(in.Token, scope, a.currentUser(r).ID)
	if err != nil || !modelmanager.Kind(item.Kind) || item.Path == "" {
		http.Error(w, "Откройте карточку из каталога ещё раз.", 400)
		return
	}
	if action == "delete-lora" && item.Kind != "loras" {
		http.Error(w, "Выберите файл LoRA.", http.StatusBadRequest)
		return
	}
	client := a.modelManager()
	if action == "refresh-metadata" {
		if err = client.RefreshMetadata(ctx, item.Kind, item.Path); err != nil {
			http.Error(w, "Не удалось обновить описание из CivitAI. Файл модели не изменён.", 502)
			return
		}
		modelJSON(w, map[string]bool{"ok": true})
		return
	}
	if a.store == nil || a.cfg.RestoreDrillMode || a.cfg.ComfyUIUpstream == nil {
		http.Error(w, "Удаление сейчас недоступно. Файл не изменён.", http.StatusConflict)
		return
	}
	hash, hashErr := hex.DecodeString(item.SHA256)
	if hashErr != nil || len(hash) != 32 || item.Size <= 0 {
		http.Error(w, "Для удаления нужны подтверждённые размер и SHA-256. Обновите метаданные.", 409)
		return
	}
	settings, err := client.Settings(ctx)
	if err != nil {
		http.Error(w, "Не удалось проверить папку модели.", 502)
		return
	}
	roots := []string{settings.LoraRoot}
	if item.Kind == "checkpoints" {
		roots = []string{settings.CheckpointRoot, settings.UNetRoot}
	}
	var root, relative string
	for _, candidate := range roots {
		if rel, resolveErr := modelmanager.LoraRelativePath(candidate, item.Path); resolveErr == nil {
			root, relative = candidate, rel
			break
		}
	}
	if root == "" {
		http.Error(w, "Файл вне настроенных папок моделей. Удаление через Gateway недоступно.", 409)
		return
	}
	verify := func() error {
		v, err := a.updates.VerifyModel(ctx, updates.ModelVerifyRequest{Root: root, RelativePath: relative, SHA256: item.SHA256})
		if err != nil {
			return err
		}
		if v.State != "verified" || v.Size != item.Size {
			return modelmanager.ErrInvalid
		}
		return nil
	}
	filename := path.Base(relative)
	if action == "delete-preview" {
		if err := a.checkModelRemovalQueue(ctx); err != nil {
			if errors.Is(err, store.ErrGPUWorkConflict) {
				http.Error(w, modelRemovalBusyMessage, http.StatusConflict)
			} else {
				http.Error(w, modelRemovalStateUnconfirmedMessage, http.StatusConflict)
			}
			return
		}
		item.Scope = "delete-lora"
		item.Expires = time.Now().Add(2 * time.Minute).Unix()
		token, err := a.modelToken(item)
		if err != nil {
			http.Error(w, "Не удалось подготовить удаление.", 500)
			return
		}
		modelJSON(w, map[string]any{"token": token, "filename": filename, "relative_path": relative, "size": item.Size})
		return
	}
	if in.Confirm != filename {
		http.Error(w, "Подтвердите удаление выбранного файла.", 400)
		return
	}
	mutationStarted := false
	err = a.store.WithGPUAdmissionGuard(ctx, func() error {
		guardErr := a.store.WithModelRemovalGuard(ctx, func() error {
			if err := a.checkModelRemovalIdle(ctx); err != nil {
				return err
			}
			if err := verify(); err != nil {
				return err
			}
			if err := a.checkModelRemovalIdle(ctx); err != nil {
				return err
			}
			mutationStarted = true
			return client.DeleteModel(ctx, item.Kind, item.Path)
		})
		if !mutationStarted {
			return store.GPUAdmissionDefinite(guardErr)
		}
		return guardErr
	})
	if err != nil {
		if mutationStarted {
			http.Error(w, "Результат удаления не подтверждён. Проверьте каталог; запрос автоматически не повторяется.", 502)
			return
		}
		if errors.Is(err, errModelRemovalStateUnconfirmed) || errors.Is(err, store.ErrGPUAdmissionGuardUncertain) {
			http.Error(w, modelRemovalStateUnconfirmedMessage, http.StatusConflict)
			return
		}
		if errors.Is(err, store.ErrModelInstallConflict) || errors.Is(err, store.ErrGPUWorkConflict) {
			http.Error(w, modelRemovalBusyMessage, http.StatusConflict)
			return
		}
		http.Error(w, "Повторная проверка файла не пройдена. Обновите каталог.", 409)
		return
	}
	modelJSON(w, map[string]any{"deleted": true, "filename": strings.TrimSpace(filename)})
}

// Hold both Gateway locks at confirmation. The native queue check also sees
// direct ComfyUI work, but cannot lock out new submissions that bypass Gateway.
func (a *App) checkModelRemovalIdle(ctx context.Context) error {
	blocked, err := a.store.ComfyRuntimeBlocked(ctx)
	if err != nil {
		return errModelRemovalStateUnconfirmed
	}
	if blocked {
		return store.ErrGPUWorkConflict
	}
	return a.checkModelRemovalQueue(ctx)
}

func (a *App) checkModelRemovalQueue(ctx context.Context) error {
	queue, err := a.fetchGenerationQueue(ctx)
	if err != nil || queue.Running == nil || queue.Pending == nil {
		return errModelRemovalStateUnconfirmed
	}
	if len(queue.Running)+len(queue.Pending) > 0 {
		return store.ErrGPUWorkConflict
	}
	return nil
}
