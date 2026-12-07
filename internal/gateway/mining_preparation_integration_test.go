package gateway

import (
	"context"
	"errors"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/miningagent"
	"ai-access-gateway/internal/store"
)

func TestSyntheticMiningPreparationBeforeAcquireIntegration(t *testing.T) {
	f := visionMiningPermitFixture(t)
	applyVisionWorkerTestMigration(t, f.db, "gpu_mining_preparation_migration.go", "gpu_mining_preparations")
	ctx := context.Background()
	if _, err := f.db.ExecContext(ctx, `UPDATE users SET pause_mining_for_quick_generation=true WHERE id=$1`, f.user.ID); err != nil {
		t.Fatal(err)
	}
	_, request := syntheticVisionMiningPermit(t)
	miner, err := f.app.store.CreateMiner(ctx, store.CreateMinerParams{Name: "synthetic", ScriptPath: request.ScriptPath, ProcessName: request.ProcessName, Enabled: true, Default: true, CreatedByUserID: f.user.ID})
	if err != nil {
		t.Fatal(err)
	}
	controller := &fencedTestMiner{}
	const token = "synthetic-agent-token-000000000000000000"
	agent, err := miningagent.NewFencedServer(token, controller)
	if err != nil {
		t.Fatal(err)
	}
	if err = agent.EnableGPUStartPermits(f.app.store); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(agent.Handler())
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := mining.NewClient(base, token)
	capability, err := client.GPUStartCapability(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := syntheticVisionMiningPermit(t)
	p.InstanceID = capability.Session
	if err = f.app.store.ReserveVisionMiningPermit(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err = client.SendGPUStart(ctx, capability.Session, 1, request, mining.GPUStartPermit{ID: p.ID, InstanceID: p.InstanceID, Token: p.Token, CommandSHA256: p.CommandSHA256}); err != nil {
		t.Fatal(err)
	}
	work, err := f.app.store.EnqueueGPUWork(ctx, domain.GPUWorkRequest{ID: "synthetic-preparation-work", ResourceID: domain.GPUPrimaryResource, Kind: domain.GPUWorkAssistant, JobKey: "synthetic-preparation", UserID: f.user.ID})
	if err != nil {
		t.Fatal(err)
	}
	lease := domain.QuickGenerationMiningLease{ID: "synthetic-preparation-lease", GPUWorkID: work.ID, UserID: f.user.ID, MinerID: miner, ScriptPath: request.ScriptPath, ProcessName: request.ProcessName, ResumeMining: true}
	bad := lease
	bad.UserID++
	if _, err = f.app.store.PrepareWaitingInferenceMiningLease(ctx, bad, p.ID, p.CommandSHA256); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("foreign owner: %v", err)
	}
	if _, err = f.app.store.PrepareWaitingInferenceMiningLease(ctx, lease, p.ID, strings.Repeat("f", 64)); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("wrong command: %v", err)
	}
	if _, err = f.db.ExecContext(ctx, `UPDATE gpu_work SET cancellation_requested=true WHERE id=$1`, work.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.app.store.PrepareWaitingInferenceMiningLease(ctx, lease, p.ID, p.CommandSHA256); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("cancelled: %v", err)
	}
	if _, err = f.db.ExecContext(ctx, `UPDATE gpu_work SET cancellation_requested=false WHERE id=$1`, work.ID); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.app.store.PrepareWaitingInferenceMiningLease(ctx, lease, p.ID, p.CommandSHA256)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatalf("concurrent preparation: %v", err)
		}
	}
	prepared, err := f.app.store.PrepareWaitingInferenceMiningLease(ctx, lease, p.ID, p.CommandSHA256)
	if err != nil || prepared.ID != lease.ID {
		t.Fatalf("prepare: %+v %v", prepared, err)
	}
	if again, err := f.app.store.PrepareWaitingInferenceMiningLease(ctx, lease, p.ID, p.CommandSHA256); err != nil || again.ID != prepared.ID {
		t.Fatalf("retry: %+v %v", again, err)
	}
	if _, err = f.db.ExecContext(ctx, `UPDATE users SET pause_mining_for_quick_generation=false WHERE id=$1`, f.user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.app.store.PrepareWaitingInferenceMiningLease(ctx, lease, p.ID, p.CommandSHA256); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("revoked policy retry: %v", err)
	}
	if _, err = f.db.ExecContext(ctx, `UPDATE users SET pause_mining_for_quick_generation=true WHERE id=$1`, f.user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.app.store.PrepareWaitingInferenceMiningLease(ctx, lease, strings.Repeat("e", 32), p.CommandSHA256); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("permit identity changed: %v", err)
	}
	admission, err := f.app.store.AcquireGPUWork(ctx, work.ID, "synthetic-work-token", time.Minute)
	if err != nil || admission.Granted || admission.WaitCode != "external_work" {
		t.Fatalf("acquired before stop: %+v %v", admission, err)
	}
	if _, err = client.Fenced(ctx, mining.FencedCommand{Revision: 2, Action: "stop", Miner: request}); err != nil {
		t.Fatal(err)
	}
	resource, err := f.app.store.GPUResource(ctx, domain.GPUPrimaryResource)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.app.store.ObserveGPUResource(ctx, resource.ID, resource.Revision, "idle", "synthetic", 30*time.Second); err != nil {
		t.Fatal(err)
	}
	admission, err = f.app.store.AcquireGPUWork(ctx, work.ID, "synthetic-work-token", time.Minute)
	if err != nil || !admission.Granted {
		t.Fatalf("acquire after stop: %+v %v", admission, err)
	}
	var bindings int
	if err = f.db.QueryRowContext(ctx, `SELECT count(*) FROM gpu_mining_preparations WHERE work_id=$1 AND mining_lease_id=$2 AND permit_id=$3`, work.ID, lease.ID, p.ID).Scan(&bindings); err != nil || bindings != 1 {
		t.Fatalf("durable binding=%d err=%v", bindings, err)
	}
}
