package miningagent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/store"
)

type ownedPermitController interface {
	StartOwnedPermit(context.Context, mining.Request) (mining.State, error)
	ConfirmOwnedPermitStopped(context.Context, mining.Request) error
}

type permitReleaser interface {
	ReleaseVisionMiningPermit(context.Context, store.VisionMiningPermit) error
}

// EnableGPUStartPermits must be called before Handler is exposed. Legacy
// starts and updates are then rejected even when the permit service fails.
func (s *Server) EnableGPUStartPermits(permits VisionMiningPermitClaimer) error {
	if s == nil || !s.requireFencing || permits == nil || s.startPermits != nil {
		return errors.New("GPU start permits require a fenced agent and permit service")
	}
	if _, ok := s.controller.(ownedPermitController); !ok {
		return errors.New("GPU start permits require an owned-process controller")
	}
	if _, ok := permits.(permitReleaser); !ok {
		return errors.New("GPU start permits require a permit release service")
	}
	s.startPermits = permits
	return nil
}

func (s *Server) handleStartPermitCapability(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(struct {
		Protocol             int    `json:"protocol"`
		Required             bool   `json:"gpu_start_permit_required"`
		Session              string `json:"owner_session,omitempty"`
		DurableStartReceipts bool   `json:"durable_start_receipts"`
	}{4, s.startPermits != nil, s.session, s.startPermits != nil && s.receipts != nil})
}

type permitStartCommand struct {
	Session  string         `json:"session"`
	Revision int64          `json:"revision"`
	Miner    mining.Request `json:"miner"`
	Permit   struct {
		ID            string `json:"id"`
		InstanceID    string `json:"instance_id"`
		Token         string `json:"token"`
		CommandSHA256 string `json:"command_sha256"`
	} `json:"permit"`
}

func (s *Server) handlePermitStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	if s.startPermits == nil || !s.requireFencing {
		http.Error(w, "GPU start permit capability unavailable", http.StatusServiceUnavailable)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var command permitStartCommand
	var extra any
	if dec.Decode(&command) != nil || dec.Decode(&extra) != io.EOF || command.Session != s.session || command.Revision <= 0 || command.Permit.InstanceID != s.session {
		http.Error(w, "invalid permit owner or command", http.StatusConflict)
		return
	}
	command.Miner.ScriptPath = strings.TrimSpace(command.Miner.ScriptPath)
	command.Miner.ProcessName = strings.TrimSpace(command.Miner.ProcessName)
	permit := store.VisionMiningPermit{ID: command.Permit.ID, InstanceID: command.Permit.InstanceID, Token: command.Permit.Token, CommandSHA256: command.Permit.CommandSHA256}
	select {
	case s.commandGate <- struct{}{}:
		defer func() { <-s.commandGate }()
	case <-r.Context().Done():
		return
	}
	if command.Revision <= s.commandRevision || s.commandUnconfirmed || s.activeStartPermit != nil || r.Context().Err() != nil {
		http.Error(w, "command fenced", http.StatusConflict)
		return
	}
	if s.receipts != nil {
		unknown, err := s.receipts.hasUnknown()
		if err != nil || unknown {
			http.Error(w, "previous durable command unconfirmed", http.StatusConflict)
			return
		}
	}
	// Consume the revision before claiming: ambiguous outcomes are never retried.
	s.commandRevision = command.Revision
	hash, err := VisionMiningCommandHash(command.Miner)
	if err != nil || hash != permit.CommandSHA256 {
		http.Error(w, "GPU start not confirmed", http.StatusConflict)
		return
	}
	// Retain the identity even when the claim response is ambiguous. A later
	// matching stop can close either reserved or running only after physical
	// quiescence, while commandGate excludes any delayed local start.
	s.activeStartPermit = &permit
	claimed, err := s.startPermits.ClaimVisionMiningPermit(r.Context(), permit)
	if err != nil || !claimed {
		s.commandUnconfirmed = true
		s.unconfirmedMiner = command.Miner
		http.Error(w, "GPU start not confirmed", http.StatusConflict)
		return
	}
	state, err := s.controller.(ownedPermitController).StartOwnedPermit(r.Context(), command.Miner)
	if err != nil {
		// A claim or start may have succeeded despite a lost response.
		s.commandUnconfirmed = true
		s.unconfirmedMiner = command.Miner
		http.Error(w, "GPU start not confirmed", http.StatusConflict)
		return
	}
	if !state.Running {
		s.commandUnconfirmed = true
		s.unconfirmedMiner = command.Miner
		http.Error(w, "GPU start not confirmed", http.StatusConflict)
		return
	}
	state.Available = true
	state.CollectedAt = time.Now().UTC()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(mining.CommandResult{Session: s.session, Revision: command.Revision, State: state})
}

// Called under commandGate, after the matching stop operation has succeeded.
func (s *Server) releaseStoppedPermit(ctx context.Context, request mining.Request) error {
	if s.startPermits == nil || s.activeStartPermit == nil {
		return nil
	}
	p := *s.activeStartPermit
	hash, err := VisionMiningCommandHash(request)
	if err != nil || hash != p.CommandSHA256 || p.InstanceID != s.session {
		return errors.New("mining permit owner mismatch")
	}
	if err = s.controller.(ownedPermitController).ConfirmOwnedPermitStopped(ctx, request); err != nil {
		return err
	}
	if err = s.startPermits.(permitReleaser).ReleaseVisionMiningPermit(ctx, p); err != nil {
		return err
	}
	s.activeStartPermit = nil
	return nil
}
