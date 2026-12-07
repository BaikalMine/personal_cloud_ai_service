package miningagent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/store"
)

type testStartClaimer struct {
	mu   sync.Mutex
	want store.VisionMiningPermit
	used bool
	err  error
}

func (c *testStartClaimer) ReleaseVisionMiningPermit(_ context.Context, p store.VisionMiningPermit) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil || !c.used || p != c.want {
		return errors.New("release denied")
	}
	return nil
}

func (c *delayedController) StartOwnedPermit(ctx context.Context, request mining.Request) (mining.State, error) {
	return c.Start(ctx, request)
}

func (c *delayedController) ConfirmOwnedPermitStopped(_ context.Context, _ mining.Request) error {
	if c.proofFailure || c.running.Load() {
		return errors.New("stop not proven")
	}
	return nil
}

func (c *testStartClaimer) ClaimVisionMiningPermit(_ context.Context, p store.VisionMiningPermit) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return false, c.err
	}
	if c.used || p != c.want {
		return false, nil
	}
	c.used = true
	return true, nil
}

func permitHTTP(s *Server, path string, value any) *httptest.ResponseRecorder {
	body, _ := json.Marshal(value)
	r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+fenceTestToken)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func permitFixture(t *testing.T) (*Server, *delayedController, *testStartClaimer, permitStartCommand) {
	t.Helper()
	c := &delayedController{}
	s, err := NewFencedServer(fenceTestToken, c)
	if err != nil {
		t.Fatal(err)
	}
	miner := mining.Request{ScriptPath: `C:\Mining\test.bat`, ProcessName: "test.exe"}
	hash, err := VisionMiningCommandHash(miner)
	if err != nil {
		t.Fatal(err)
	}
	p := store.VisionMiningPermit{ID: strings.Repeat("a", 32), InstanceID: s.session, Token: strings.Repeat("b", 64), CommandSHA256: hash}
	claimer := &testStartClaimer{want: p}
	if err = s.EnableGPUStartPermits(claimer); err != nil {
		t.Fatal(err)
	}
	cmd := permitStartCommand{Session: s.session, Revision: 1, Miner: miner}
	cmd.Permit.ID, cmd.Permit.InstanceID, cmd.Permit.Token, cmd.Permit.CommandSHA256 = p.ID, p.InstanceID, p.Token, p.CommandSHA256
	return s, c, claimer, cmd
}

func TestGPUStartPermitRejectsLegacyStartAndUpdate(t *testing.T) {
	s, c, _, cmd := permitFixture(t)
	update := mining.UpdateRequest{ScriptPath: cmd.Miner.ScriptPath, ProcessName: cmd.Miner.ProcessName, ArchiveURL: "https://example.test/miner.zip", ArchiveSHA256: strings.Repeat("a", 64)}
	for _, item := range []struct {
		path string
		body any
	}{
		{"/v1/start", cmd.Miner}, {"/v1/update", update},
		{"/v2/command", fenceCommand(s, 1, "start")},
		{"/v2/command", mining.FencedCommand{Session: s.session, Revision: 1, Action: "update", Miner: cmd.Miner, Update: &update}},
		{"/v3/start", fenceCommand(s, 1, "start")},
	} {
		w := permitHTTP(s, item.path, item.body)
		if w.Code != http.StatusConflict {
			t.Fatalf("%s: %d %s", item.path, w.Code, w.Body.String())
		}
	}
	if c.starts.Load() != 0 {
		t.Fatal("legacy route started controller")
	}
	if w := permitHTTP(s, "/v4/start", cmd); w.Code != http.StatusOK {
		t.Fatalf("valid permit: %d %s", w.Code, w.Body.String())
	}
	if w := permitHTTP(s, "/v4/start", cmd); w.Code != http.StatusConflict {
		t.Fatal("permit replay accepted")
	}
	if c.starts.Load() != 1 {
		t.Fatal("incorrect controller start count")
	}
}

func TestGPUStartPermitRejectsForeignOwnerCommandAndUnavailableStore(t *testing.T) {
	for _, kind := range []string{"session", "owner", "command", "token", "database"} {
		t.Run(kind, func(t *testing.T) {
			s, c, claimer, cmd := permitFixture(t)
			switch kind {
			case "session":
				cmd.Session = strings.Repeat("0", 32)
			case "owner":
				cmd.Permit.InstanceID = strings.Repeat("0", 32)
			case "command":
				cmd.Miner.ScriptPath = `C:\Mining\other.bat`
			case "token":
				cmd.Permit.Token = strings.Repeat("c", 64)
			case "database":
				claimer.err = errors.New("unavailable")
			}
			if w := permitHTTP(s, "/v4/start", cmd); w.Code == http.StatusOK {
				t.Fatal("invalid permit accepted")
			}
			if c.starts.Load() != 0 {
				t.Fatal("controller started")
			}
		})
	}
}

func TestGPUStartPermitCapabilityAndDisabledCompatibility(t *testing.T) {
	c := &delayedController{}
	s, _ := NewFencedServer(fenceTestToken, c)
	if err := s.EnableGPUStartPermits(nil); err == nil {
		t.Fatal("nil permit service accepted")
	}
	if w := permitHTTP(s, "/v4/start", struct{}{}); w.Code != http.StatusServiceUnavailable {
		t.Fatal(w.Code)
	}
	if w := sendFence(s, context.Background(), fenceCommand(s, 1, "start")); w.Code != http.StatusOK {
		t.Fatalf("legacy disabled mode: %d", w.Code)
	}
	if c.starts.Load() != 1 {
		t.Fatal("legacy start changed")
	}
	r := httptest.NewRequest(http.MethodGet, "/v4/capabilities", nil)
	r.Header.Set("Authorization", "Bearer "+fenceTestToken)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	var capability struct {
		Required bool   `json:"gpu_start_permit_required"`
		Session  string `json:"owner_session"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &capability) != nil || capability.Required || capability.Session != s.session {
		t.Fatalf("disabled capability: %d %s", w.Code, w.Body.String())
	}
	plain, _ := NewServer(fenceTestToken, &delayedController{})
	if err := plain.EnableGPUStartPermits(&testStartClaimer{}); err == nil {
		t.Fatal("unfenced server enabled")
	}
}

func TestGPUStartPermitConcurrentReplay(t *testing.T) {
	s, c, _, cmd := permitFixture(t)
	var wg sync.WaitGroup
	codes := make(chan int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); codes <- permitHTTP(s, "/v4/start", cmd).Code }()
	}
	wg.Wait()
	close(codes)
	success := 0
	for code := range codes {
		if code == http.StatusOK {
			success++
		} else if code != http.StatusConflict {
			t.Fatalf("unexpected status: %d", code)
		}
	}
	if success != 1 || c.starts.Load() != 1 {
		t.Fatalf("success=%d starts=%d", success, c.starts.Load())
	}
}

func TestGPUStartPermitStopRequiresPhysicalProof(t *testing.T) {
	s, c, claimer, cmd := permitFixture(t)
	if w := permitHTTP(s, "/v4/start", cmd); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	c.proofFailure = true
	if w := sendFence(s, context.Background(), fenceCommand(s, 2, "stop")); w.Code != http.StatusConflict {
		t.Fatalf("unproven stop: %d", w.Code)
	}
	if s.activeStartPermit == nil || !claimer.used {
		t.Fatal("unproven stop released permit")
	}
	c.proofFailure = false
	if w := sendFence(s, context.Background(), fenceCommand(s, 3, "stop")); w.Code != http.StatusOK {
		t.Fatalf("confirmed stop: %d %s", w.Code, w.Body.String())
	}
	if s.activeStartPermit != nil {
		t.Fatal("confirmed stop retained permit")
	}
}

func TestGPUStartPermitCannotReplaceActiveIdentity(t *testing.T) {
	s, c, _, cmd := permitFixture(t)
	if w := permitHTTP(s, "/v4/start", cmd); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	other := cmd
	other.Revision = 2
	other.Permit.ID = strings.Repeat("d", 32)
	if w := permitHTTP(s, "/v4/start", other); w.Code != http.StatusConflict {
		t.Fatal("replacement accepted")
	}
	if s.activeStartPermit == nil || s.activeStartPermit.ID != cmd.Permit.ID || c.starts.Load() != 1 {
		t.Fatal("active identity replaced")
	}
	if w := sendFence(s, context.Background(), fenceCommand(s, 3, "stop")); w.Code != http.StatusOK {
		t.Fatalf("stop: %d %s", w.Code, w.Body.String())
	}
}

func TestGPUStartPermitRejectsUnknownDurableCommand(t *testing.T) {
	s, c, _, cmd := permitFixture(t)
	if err := s.EnableDurableReceipts(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer s.CloseDurableReceipts()
	if err := s.receipts.write(mining.DurableStopReceipt{Session: s.session, Revision: 9, CommandSHA256: strings.Repeat("a", 64), State: "unknown"}); err != nil {
		t.Fatal(err)
	}
	if w := permitHTTP(s, "/v4/start", cmd); w.Code != http.StatusConflict {
		t.Fatalf("unknown receipt: %d %s", w.Code, w.Body.String())
	}
	if c.starts.Load() != 0 {
		t.Fatal("controller started with unknown receipt")
	}
}

func TestGPUStartPermitOldSessionAndBarrier(t *testing.T) {
	s, c, _, cmd := permitFixture(t)
	if w := sendFence(s, context.Background(), fenceCommand(s, 2, "barrier")); w.Code != http.StatusOK {
		t.Fatal(w.Code)
	}
	if w := permitHTTP(s, "/v4/start", cmd); w.Code != http.StatusConflict {
		t.Fatal("superseded start accepted")
	}
	restarted, _ := NewFencedServer(fenceTestToken, c)
	if err := restarted.EnableGPUStartPermits(&testStartClaimer{}); err != nil {
		t.Fatal(err)
	}
	cmd.Revision = 3
	if w := permitHTTP(restarted, "/v4/start", cmd); w.Code != http.StatusConflict {
		t.Fatal("previous owner accepted")
	}
	if c.starts.Load() != 0 {
		t.Fatal("stale start executed")
	}
}
