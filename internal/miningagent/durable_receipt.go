package miningagent

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"ai-access-gateway/internal/mining"
)

type commandReceiptJournal struct {
	root *os.Root
	lock *os.File
	key  [32]byte
}
type signedStopReceipt struct {
	Receipt mining.DurableStopReceipt `json:"receipt"`
	MAC     string                    `json:"mac"`
}

// EnableDurableReceipts is opt-in and must run before serving requests. The
// directory must be persistent, dedicated, and protected by the operator.
func (s *Server) EnableDurableReceipts(directory string) error {
	if s == nil || !s.requireFencing || s.receipts != nil || !filepath.IsAbs(directory) {
		return errors.New("durable receipts require a dedicated absolute directory and fenced agent")
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return err
	}
	lock, err := root.OpenFile(".receipt-lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		root.Close()
		return err
	}
	if err = lockReceiptDirectory(lock); err != nil {
		lock.Close()
		root.Close()
		return err
	}
	s.receipts = &commandReceiptJournal{root: root, lock: lock, key: s.tokenHash}
	return nil
}

func (s *Server) CloseDurableReceipts() error {
	if s == nil || s.receipts == nil {
		return nil
	}
	err := s.receipts.lock.Close()
	rootErr := s.receipts.root.Close()
	s.receipts = nil
	return errors.Join(err, rootErr)
}

func stopReceiptName(session string, revision int64) string {
	return session + "-" + strconv.FormatInt(revision, 10) + ".json"
}
func (j *commandReceiptJournal) mac(receipt mining.DurableStopReceipt) string {
	data, _ := json.Marshal(receipt)
	h := hmac.New(sha256.New, j.key[:])
	_, _ = h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}
func (j *commandReceiptJournal) read(session string, revision int64) (mining.DurableStopReceipt, error) {
	var envelope signedStopReceipt
	name := stopReceiptName(session, revision)
	info, err := j.root.Lstat(name)
	if err != nil {
		return envelope.Receipt, err
	}
	if !info.Mode().IsRegular() || info.Size() > 4096 {
		return envelope.Receipt, errors.New("invalid receipt")
	}
	f, err := j.root.Open(name)
	if err != nil {
		return envelope.Receipt, err
	}
	defer f.Close()
	dec := json.NewDecoder(io.LimitReader(f, 4097))
	dec.DisallowUnknownFields()
	var extra any
	if dec.Decode(&envelope) != nil || dec.Decode(&extra) != io.EOF || envelope.Receipt.Session != session || envelope.Receipt.Revision != revision || (envelope.Receipt.State != "unknown" && envelope.Receipt.State != "stopped" && envelope.Receipt.State != "started" && envelope.Receipt.State != "observed_running" && envelope.Receipt.State != "observed_stopped") || len(envelope.Receipt.CommandSHA256) != 64 || !hmac.Equal([]byte(envelope.MAC), []byte(j.mac(envelope.Receipt))) {
		return mining.DurableStopReceipt{}, errors.New("invalid receipt")
	}
	return envelope.Receipt, nil
}

func (j *commandReceiptJournal) hasUnknown() (bool, error) {
	entries, err := fs.ReadDir(j.root.FS(), ".")
	if err != nil {
		return true, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		base := strings.TrimSuffix(name, ".json")
		if len(base) < 34 || base[32] != '-' {
			return true, errors.New("invalid receipt identity")
		}
		session := base[:32]
		revision, parseErr := strconv.ParseInt(base[33:], 10, 64)
		if parseErr != nil || revision <= 0 || strings.Trim(session, "0123456789abcdef") != "" || stopReceiptName(session, revision) != name {
			return true, errors.New("invalid receipt identity")
		}
		receipt, readErr := j.read(session, revision)
		if readErr != nil {
			return true, readErr
		}
		if receipt.State == "unknown" {
			return true, nil
		}
	}
	return false, nil
}
func (j *commandReceiptJournal) write(receipt mining.DurableStopReceipt) error {
	data, err := json.Marshal(signedStopReceipt{Receipt: receipt, MAC: j.mac(receipt)})
	if err != nil {
		return err
	}
	tmp := ".receipt-" + rand.Text() + ".tmp"
	f, err := j.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer j.root.Remove(tmp)
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = j.root.Rename(tmp, stopReceiptName(receipt.Session, receipt.Revision)); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		dir, err := j.root.Open(".")
		if err != nil {
			return err
		}
		defer dir.Close()
		if err = dir.Sync(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) handleCommandReceipt(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	if s.receipts == nil {
		http.Error(w, "receipt service unavailable", http.StatusServiceUnavailable)
		return
	}
	query := r.URL.Query()
	session := query.Get("session")
	revision, err := strconv.ParseInt(query.Get("revision"), 10, 64)
	if err != nil || revision <= 0 || len(query) != 2 || len(query["session"]) != 1 || len(query["revision"]) != 1 || len(session) != 32 || strings.Trim(session, "0123456789abcdef") != "" {
		http.Error(w, "invalid identity", http.StatusBadRequest)
		return
	}
	receipt, err := s.receipts.read(session, revision)
	if err != nil {
		http.Error(w, "receipt unavailable", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(receipt)
}

func (s *Server) handleDurableStop(w http.ResponseWriter, r *http.Request) {
	s.handleDurableCommand(w, r, "stop")
}

func (s *Server) handleDurableStart(w http.ResponseWriter, r *http.Request) {
	s.handleDurableCommand(w, r, "start")
}

func (s *Server) handleDurableObservation(w http.ResponseWriter, r *http.Request) {
	s.handleDurableCommand(w, r, "barrier")
}

func (s *Server) handleDurableCommand(w http.ResponseWriter, r *http.Request, action string) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	if s.startPermits != nil && action == "start" {
		http.Error(w, "GPU start permit required", http.StatusConflict)
		return
	}
	if s.receipts == nil || !s.requireFencing {
		http.Error(w, "receipt service unavailable", http.StatusServiceUnavailable)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var command mining.FencedCommand
	var extra any
	if dec.Decode(&command) != nil || dec.Decode(&extra) != io.EOF {
		http.Error(w, "invalid command", http.StatusBadRequest)
		return
	}
	command.Miner.ScriptPath = strings.TrimSpace(command.Miner.ScriptPath)
	command.Miner.ProcessName = strings.TrimSpace(command.Miner.ProcessName)
	var digest string
	var err error
	switch action { case "stop": digest, err = mining.DurableStopDigest(command); case "start": digest, err = mining.DurableStartDigest(command); case "barrier": digest, err = mining.DurableObservationDigest(command); default: err = errors.New("invalid action") }
	if err != nil || !validProcessName(command.Miner.ProcessName) || command.Session != s.session {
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
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(receipt)
		return
	} else if !errors.Is(readErr, fs.ErrNotExist) {
		http.Error(w, "receipt unavailable", http.StatusServiceUnavailable)
		return
	}
	if unknown, checkErr := s.receipts.hasUnknown(); checkErr != nil || unknown {
		http.Error(w, "previous command unconfirmed", http.StatusConflict)
		return
	}
	if command.Revision <= s.commandRevision || r.Context().Err() != nil || (s.commandUnconfirmed && (action != "stop" || !strings.EqualFold(command.Miner.ScriptPath, s.unconfirmedMiner.ScriptPath) || !strings.EqualFold(command.Miner.ProcessName, s.unconfirmedMiner.ProcessName))) {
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
	var state mining.State
	var commandErr error
	switch action { case "stop": state, commandErr = s.controller.Stop(r.Context(), command.Miner); if commandErr == nil && !state.Running { commandErr = s.releaseStoppedPermit(r.Context(), command.Miner) }; case "start": state, commandErr = s.controller.Start(r.Context(), command.Miner); case "barrier": state, commandErr = s.controller.State(r.Context(),command.Miner.ProcessName) }
	if commandErr != nil || (action != "barrier" && state.Running != (action == "start")) || (action == "barrier" && state.Running && (state.ScriptPath == "" || !strings.EqualFold(filepath.Clean(state.ScriptPath),filepath.Clean(command.Miner.ScriptPath)))) {
		if action != "barrier" { s.commandUnconfirmed = true; s.unconfirmedMiner = command.Miner }
	} else {
		if action != "barrier" { s.commandUnconfirmed = false }
		switch action { case "stop": receipt.State = "stopped"; case "start": receipt.State = "started"; case "barrier": receipt.State = "observed_stopped"; if state.Running { receipt.State = "observed_running" } }
		if err = s.receipts.write(receipt); err != nil {
			http.Error(w, "receipt unavailable", http.StatusServiceUnavailable)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(receipt)
}
