package miningagent

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strings"

	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/store"
)

// The unknown receipt is durable before claiming a permit or starting a
// process. A duplicate can read the receipt but never executes twice.
func (s *Server) handleDurablePermitStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	if s.startPermits == nil || !s.requireFencing || s.receipts == nil {
		http.Error(w, "durable GPU start unavailable", http.StatusServiceUnavailable)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var command mining.DurableGPUStartCommand
	var extra any
	if dec.Decode(&command) != nil || dec.Decode(&extra) != io.EOF {
		http.Error(w, "invalid command", http.StatusBadRequest)
		return
	}
	command.Miner.ScriptPath = strings.TrimSpace(command.Miner.ScriptPath)
	command.Miner.ProcessName = strings.TrimSpace(command.Miner.ProcessName)
	digest, err := mining.DurableGPUStartDigest(command)
	hash, hashErr := VisionMiningCommandHash(command.Miner)
	if err != nil || hashErr != nil || hash != command.Permit.CommandSHA256 || command.Session != s.session {
		http.Error(w, "invalid command identity", http.StatusConflict)
		return
	}
	select {
	case s.commandGate <- struct{}{}:
		defer func() { <-s.commandGate }()
	case <-r.Context().Done():
		return
	}
	if receipt, readErr := s.receipts.read(command.Session, command.Revision); readErr == nil {
		if receipt.CommandSHA256 != digest {
			http.Error(w, "identity conflict", http.StatusConflict)
			return
		}
		writeDurablePermitReceipt(w, receipt)
		return
	} else if !errors.Is(readErr, fs.ErrNotExist) {
		http.Error(w, "receipt unavailable", http.StatusServiceUnavailable)
		return
	}
	if unknown, checkErr := s.receipts.hasUnknown(); checkErr != nil || unknown {
		http.Error(w, "previous command unconfirmed", http.StatusConflict)
		return
	}
	if command.Revision <= s.commandRevision || s.commandUnconfirmed || s.activeStartPermit != nil || r.Context().Err() != nil {
		http.Error(w, "command fenced", http.StatusConflict)
		return
	}
	entries, err := fs.ReadDir(s.receipts.root.FS(), ".")
	if err != nil || len(entries) >= 10000 {
		http.Error(w, "receipt storage unavailable", http.StatusServiceUnavailable)
		return
	}
	receipt := mining.DurableStopReceipt{Session: command.Session, Revision: command.Revision, CommandSHA256: digest, State: "unknown"}
	if err = s.receipts.write(receipt); err != nil {
		http.Error(w, "receipt storage unavailable", http.StatusServiceUnavailable)
		return
	}
	s.commandRevision = command.Revision
	permit := store.VisionMiningPermit{ID: command.Permit.ID, InstanceID: command.Permit.InstanceID, Token: command.Permit.Token, CommandSHA256: command.Permit.CommandSHA256}
	s.activeStartPermit = &permit
	claimed, err := s.startPermits.ClaimVisionMiningPermit(r.Context(), permit)
	if err == nil && claimed {
		var state mining.State
		state, err = s.controller.(ownedPermitController).StartOwnedPermit(r.Context(), command.Miner)
		if err == nil && state.Running {
			receipt.State = "started"
			if err = s.receipts.write(receipt); err != nil {
				http.Error(w, "receipt unavailable", http.StatusServiceUnavailable)
				return
			}
			writeDurablePermitReceipt(w, receipt)
			return
		}
	}
	s.commandUnconfirmed = true
	s.unconfirmedMiner = command.Miner
	writeDurablePermitReceipt(w, receipt)
}

func writeDurablePermitReceipt(w http.ResponseWriter, receipt mining.DurableStopReceipt) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(receipt)
}
