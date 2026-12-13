package gateway

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"

	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/miningagent"
	"ai-access-gateway/internal/store"
)

// Reservation is committed before network delivery. Neither a network error
// nor an agent restart proves that a start did not happen.
func (a *App) miningStartWithGPUPermit(ctx context.Context, request mining.Request) (mining.CommandResult, error) {
	if a == nil || a.store == nil || a.mining == nil || a.gpuCoordinator == nil || !a.cfg.MiningFencedCommands || !a.cfg.ComfyGPUGuardRequired || !a.cfg.OllamaGPUGuardRequired {
		return mining.CommandResult{}, errors.New("mining GPU permit unavailable")
	}
	capability, err := a.mining.GPUStartCapability(ctx)
	if err != nil {
		return mining.CommandResult{}, err
	}
	hash, err := miningagent.VisionMiningCommandHash(request)
	if err != nil {
		return mining.CommandResult{}, err
	}
	var id [16]byte
	var token [32]byte
	if _, err = rand.Read(id[:]); err != nil {
		return mining.CommandResult{}, err
	}
	if _, err = rand.Read(token[:]); err != nil {
		return mining.CommandResult{}, err
	}
	permit := store.VisionMiningPermit{ID: hex.EncodeToString(id[:]), InstanceID: capability.Session, Token: hex.EncodeToString(token[:]), CommandSHA256: hash}
	revision, err := a.store.NextMiningCommandRevision(ctx)
	if err != nil {
		return mining.CommandResult{}, err
	}
	if err = a.store.ReserveVisionMiningPermit(ctx, permit); err != nil {
		return mining.CommandResult{}, err
	}
	return a.mining.SendGPUStart(ctx, capability.Session, revision, request, mining.GPUStartPermit{ID: permit.ID, InstanceID: permit.InstanceID, Token: permit.Token, CommandSHA256: permit.CommandSHA256})
}
