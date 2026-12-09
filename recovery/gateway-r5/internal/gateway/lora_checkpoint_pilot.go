package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"net/http"
	"os"
	"time"

	"ai-access-gateway/internal/domain"
)

func (a *App) checkpointComparisonAvailable(user *User) bool {
	return a != nil && user != nil && user.Role == "admin" && os.Getenv("LORA_CHECKPOINT_COMPARISON_ADMIN_PILOT") == "1" &&
		a.gpuCoordinator != nil && a.cfg.MiningFencedCommands && a.mining.Configured() && a.systemMonitor.Configured()
}

func (a *App) verifyCheckpointPilotGPU(ctx context.Context) error {
	overview := a.miningOverview(ctx, true, false)
	if !overview.Available || !overview.InventoryKnown || overview.Running || miningUncontrolled(overview) {
		return errors.New("Windows-agent не подтвердил остановку майнинга")
	}
	metrics, err := a.systemMonitor.System(ctx)
	if err != nil || !idleMiningGPU(metrics, time.Now()) {
		return errors.New("монитор Windows не подтвердил свободную GPU")
	}
	return nil
}

func hasLoraHeldOutReferences(manifest domain.LoraDatasetManifest) bool {
	for _, item := range manifest.Images {
		if item.ReferenceOnly {
			return true
		}
	}
	return false
}

func prepareCheckpointPilotReference(data []byte, mime, expected string) ([]byte, string, error) {
	sum := sha256.Sum256(data)
	if len(data) == 0 || len(data) > maxLoraTrainingImageBytes || hex.EncodeToString(sum[:]) != expected || http.DetectContentType(data) != mime {
		clear(data)
		return nil, "", errors.New("invalid reference image")
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > 16000000 {
		clear(data)
		return nil, "", errors.New("invalid reference dimensions")
	}
	prepared, mime, changed, err := prepareVisionReference(data, mime)
	if err != nil || changed {
		clear(data)
	}
	return prepared, mime, err
}
