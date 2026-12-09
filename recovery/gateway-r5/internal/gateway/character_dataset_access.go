package gateway

import (
	"context"
	"errors"
	"net/http"
	"time"

	"ai-access-gateway/internal/store"
)

func (a *App) canCreateCharacterDataset(ctx context.Context, user *User) (bool, error) {
	if a.store == nil || user == nil || user.Disabled || !user.CanUseQuickGenerationType("image-to-image") ||
		user.AccountExpiresAt.Valid && !user.AccountExpiresAt.Time.After(time.Now()) {
		return false, nil
	}
	return a.store.CharacterDatasetAccess(ctx, user.ID)
}

func (a *App) requireCharacterDatasetAccess(ctx context.Context, user *User) error {
	granted, err := a.canCreateCharacterDataset(ctx, user)
	if err != nil {
		return err
	}
	if !granted {
		return store.ErrCharacterDatasetAccess
	}
	return nil
}

func writeCharacterDatasetAccessError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrCharacterDatasetAccess) {
		writeGenerationError(w, http.StatusForbidden, "Создание датасета персонажа отключено для этой учётной записи.")
		return
	}
	writeGenerationError(w, http.StatusServiceUnavailable, "Не удалось проверить доступ к датасету персонажа.")
}

func (a *App) updateCharacterDatasetAccess(w http.ResponseWriter, r *http.Request, actorID, userID int64) {
	values := r.PostForm["character_dataset_access"]
	if len(values) > 1 || len(values) == 1 && values[0] != "on" {
		http.Error(w, "Проверьте разрешение на создание датасета.", http.StatusBadRequest)
		return
	}
	granted := len(values) == 1
	changed, err := a.store.SetCharacterDatasetAccess(r.Context(), userID, granted)
	if err != nil {
		http.Error(w, "Не удалось сохранить разрешение на создание датасета.", http.StatusServiceUnavailable)
		return
	}
	if changed {
		a.audit(r.Context(), &actorID, "user_character_dataset_access_updated", "user", &userID, a.clientIP(r), r.UserAgent(), map[string]any{"granted": granted})
	}
	redirectAdminProfile(w, r, userID, "access", "character_dataset", "changed")
}
