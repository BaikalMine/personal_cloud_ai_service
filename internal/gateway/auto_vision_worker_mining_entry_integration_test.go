package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/miningagent"
	"ai-access-gateway/internal/store"
)

type autoVisionEntryMiner struct {
	fencedTestMiner
	request mining.Request
}

func (c *autoVisionEntryMiner) Inventory(context.Context) (mining.Inventory, error) {
	now := time.Now().UTC()
	states := []mining.State{}
	if c.running.Load() {
		states = append(states, mining.State{Available: true, Running: true, CollectedAt: now, ProcessName: c.request.ProcessName, ScriptPath: c.request.ScriptPath, PIDs: []int{1234}})
	}
	return mining.Inventory{CollectedAt: now, States: states}, nil
}

func setupAutoVisionWorkerMiningEntry(t *testing.T, f *dispatchFixture, ctx context.Context) *autoVisionEntryMiner {
	t.Helper()
	applyVisionMiningPermitTestMigration(t, f.db)
	for _, m := range []struct{ file, table string }{{"gpu_mining_preparation_migration.go", "gpu_mining_preparations"}, {"auto_vision_waiting_stop_migration.go", "auto_vision_waiting_stops"}, {"gpu_admission_durable_fence_migration.go", "gpu_admission_durable_fence"}, {"auto_vision_resume_intent_migration.go", "auto_vision_resume_intents"}} {
		applyVisionWorkerTestMigration(t, f.db, m.file, m.table)
	}
	a := f.app
	a.store = store.NewWithGPUAdmissionDurableFence(f.db)
	a.cfg.MiningGPUStartPermitEnabled = true
	if _, err := f.db.ExecContext(ctx, `UPDATE users SET pause_mining_for_quick_generation=true WHERE id=$1`, f.user.ID); err != nil {
		t.Fatal(err)
	}
	comfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ai-gateway/gpu/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"protocol": 1, "enforced": true, "instance_id": strings.Repeat("d", 32)})
		case "/queue":
			_, _ = w.Write([]byte(`{"queue_running":[],"queue_pending":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(comfy.Close)
	a.cfg.ComfyUIUpstream, _ = url.Parse(comfy.URL)
	a.cfg.ComfyGPUGuardToken = strings.Repeat("g", 32)
	request := mining.Request{ScriptPath: `C:\synthetic\miner.bat`, ProcessName: "synthetic.exe"}
	if _, err := a.store.CreateMiner(ctx, store.CreateMinerParams{Name: "synthetic", ScriptPath: request.ScriptPath, ProcessName: request.ProcessName, Enabled: true, Default: true, CreatedByUserID: f.user.ID}); err != nil {
		t.Fatal(err)
	}
	controller := &autoVisionEntryMiner{request: request}
	const token = "synthetic-agent-token-000000000000000000"
	agent, err := miningagent.NewFencedServer(token, controller)
	if err != nil {
		t.Fatal(err)
	}
	if err = agent.EnableGPUStartPermits(a.store); err != nil {
		t.Fatal(err)
	}
	if err = agent.EnableDurableReceipts(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agent.CloseDurableReceipts() })
	server := httptest.NewServer(agent.Handler())
	t.Cleanup(server.Close)
	base, _ := url.Parse(server.URL)
	a.mining = mining.NewClient(base, token)
	capability, err := a.mining.GPUStartCapability(ctx)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := miningagent.VisionMiningCommandHash(request)
	if err != nil {
		t.Fatal(err)
	}
	resource, err := a.store.GPUResource(ctx, domain.GPUPrimaryResource)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.store.ObserveGPUResource(ctx, resource.ID, resource.Revision, "idle", "synthetic", 30*time.Second); err != nil {
		t.Fatal(err)
	}
	p := store.VisionMiningPermit{ID: strings.Repeat("a", 32), InstanceID: capability.Session, Token: strings.Repeat("c", 64), CommandSHA256: hash}
	if err = a.store.ReserveVisionMiningPermit(ctx, p); err != nil {
		t.Fatal(err)
	}
	revision, err := a.store.NextMiningCommandRevision(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.mining.SendGPUStart(ctx, capability.Session, revision, request, mining.GPUStartPermit{ID: p.ID, InstanceID: p.InstanceID, Token: p.Token, CommandSHA256: p.CommandSHA256}); err != nil {
		t.Fatal(err)
	}
	return controller
}
