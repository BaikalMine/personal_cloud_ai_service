package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"ai-access-gateway/internal/modelmanager"
)

type catalogUpdateCursor struct {
	Kind     string `json:"kind"`
	Offset   int    `json:"offset"`
	Revision string `json:"revision"`
}

type catalogUpdateBatch struct {
	Revision    string `json:"revision"`
	Total       int    `json:"total"`
	Processed   int    `json:"processed"`
	Unconfirmed int    `json:"unconfirmed"`
	Updates     *int   `json:"updates,omitempty"`
}

func (a *App) handleCatalogUpdateBatch(w http.ResponseWriter, r *http.Request, client *modelmanager.Client) {
	var in catalogUpdateCursor
	if !a.modelBody(w, r, &in) {
		return
	}
	if !modelmanager.Kind(in.Kind) || in.Offset < 0 || (in.Offset > 0 && len(in.Revision) != 64) || (in.Offset == 0 && in.Revision != "") {
		http.Error(w, "Проверьте параметры проверки каталога.", http.StatusBadRequest)
		return
	}
	if !a.modelUpdateMu.TryLock() {
		http.Error(w, "Другой запрос уже проверяет обновления. Попробуйте чуть позже.", http.StatusConflict)
		return
	}
	defer a.modelUpdateMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()

	out, err := runCatalogUpdateBatch(ctx, client, in)
	switch {
	case errors.Is(err, errModelCatalogChanged):
		http.Error(w, "Состав каталога изменился. Запустите новую проверку.", http.StatusConflict)
	case errors.Is(err, modelmanager.ErrRateLimited):
		http.Error(w, "CivitAI ограничил частоту запросов. Продолжите проверку позже.", http.StatusTooManyRequests)
	case err != nil:
		http.Error(w, "Пакетная проверка не завершена. Продолжите позже.", http.StatusBadGateway)
	default:
		modelJSON(w, out)
	}
}

var errModelCatalogChanged = errors.New("model catalog changed")

func catalogUpdateIDs(kind string, items []modelmanager.Item) ([]int64, string) {
	var ids []int64
	for _, group := range groupModelCatalog(items, nil) {
		if id := group[0].Civitai.ModelID; id > 0 {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	digest := sha256.New()
	_, _ = digest.Write([]byte(kind))
	var value [8]byte
	for _, id := range ids {
		binary.BigEndian.PutUint64(value[:], uint64(id))
		_, _ = digest.Write(value[:])
	}
	return ids, hex.EncodeToString(digest.Sum(nil))
}

func runCatalogUpdateBatch(ctx context.Context, client *modelmanager.Client, in catalogUpdateCursor) (catalogUpdateBatch, error) {
	items, err := allModelCatalogItems(ctx, client, in.Kind, "", "", false)
	if err != nil {
		return catalogUpdateBatch{}, err
	}
	ids, revision := catalogUpdateIDs(in.Kind, items)
	if (in.Revision != "" && in.Revision != revision) || in.Offset > len(ids) {
		return catalogUpdateBatch{}, errModelCatalogChanged
	}
	end := min(len(ids), in.Offset+modelmanager.UpdateBatchSize)
	out := catalogUpdateBatch{Revision: revision, Total: len(ids), Processed: end}
	if batch := ids[in.Offset:end]; len(batch) > 0 {
		started := float64(time.Now().Unix()) - 2
		if err := client.RefreshUpdates(ctx, in.Kind, batch); err != nil {
			return catalogUpdateBatch{}, err
		}
		out.Unconfirmed, err = unconfirmedCatalogUpdateStatuses(ctx, client, in.Kind, batch, started)
		if err != nil {
			return catalogUpdateBatch{}, err
		}
	}
	if end == len(ids) {
		// Count the same grouped cards as the unfiltered "updates only" view.
		filtered, err := allModelCatalogItems(ctx, client, in.Kind, "", "", true)
		if err != nil {
			return catalogUpdateBatch{}, err
		}
		count := 0
		if len(filtered) > 0 {
			count = len(groupModelCatalog(items, filtered))
		}
		out.Updates = &count
	}
	return out, nil
}

func unconfirmedCatalogUpdateStatuses(ctx context.Context, client *modelmanager.Client, kind string, ids []int64, started float64) (int, error) {
	// Status reads use the local record when present; a cache miss can fall back to CivitAI.
	const parallel = 3
	var missing atomic.Int32
	var limited atomic.Bool
	var wg sync.WaitGroup
	for i := range min(parallel, len(ids)) {
		wg.Go(func() {
			for j := i; j < len(ids) && ctx.Err() == nil && !limited.Load(); j += parallel {
				err := client.ConfirmUpdateStatus(ctx, kind, ids[j], started)
				if errors.Is(err, modelmanager.ErrRateLimited) {
					limited.Store(true)
				}
				if err != nil {
					missing.Add(1)
				}
			}
		})
	}
	wg.Wait()
	if limited.Load() {
		return 0, modelmanager.ErrRateLimited
	}
	return int(missing.Load()), ctx.Err()
}
