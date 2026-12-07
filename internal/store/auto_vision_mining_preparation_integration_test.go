package store_test

import (
	"context"
	"database/sql"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/miningagent"
	"ai-access-gateway/internal/store"
)

type syntheticOwnedMiner struct{ running atomic.Bool }

func (c *syntheticOwnedMiner) Start(ctx context.Context, r mining.Request) (mining.State, error) {
	return c.StartOwnedPermit(ctx, r)
}
func (c *syntheticOwnedMiner) StartOwnedPermit(_ context.Context, _ mining.Request) (mining.State, error) {
	c.running.Store(true)
	return mining.State{Running: true}, nil
}
func (c *syntheticOwnedMiner) Stop(_ context.Context, _ mining.Request) (mining.State, error) {
	c.running.Store(false)
	return mining.State{}, nil
}
func (c *syntheticOwnedMiner) ConfirmOwnedPermitStopped(_ context.Context, _ mining.Request) error {
	if c.running.Load() {
		return errors.New("synthetic process running")
	}
	return nil
}
func (c *syntheticOwnedMiner) State(_ context.Context, _ string) (mining.State, error) {
	return mining.State{Running: c.running.Load()}, nil
}
func (*syntheticOwnedMiner) Script(context.Context, string) (mining.Script, error) {
	return mining.Script{}, nil
}
func (*syntheticOwnedMiner) Update(context.Context, mining.UpdateRequest) (mining.UpdateResult, error) {
	return mining.UpdateResult{}, errors.New("unsupported")
}
func (*syntheticOwnedMiner) System(context.Context) (mining.SystemMetrics, error) {
	return mining.SystemMetrics{}, nil
}

func applyPreparationMigration(t *testing.T, db *sql.DB, filename string) {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "database", filename), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var statements []string
	ast.Inspect(file, func(n ast.Node) bool {
		kv, ok := n.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok || key.Name != "statements" {
			return true
		}
		list, ok := kv.Value.(*ast.CompositeLit)
		if !ok {
			t.Fatal("missing statements")
		}
		for _, item := range list.Elts {
			literal, ok := item.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				t.Fatal("nonliteral statement")
			}
			value, err := strconv.Unquote(literal.Value)
			if err != nil {
				t.Fatal(err)
			}
			statements = append(statements, value)
		}
		return false
	})
	if len(statements) == 0 {
		t.Fatal("empty migration")
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, q := range statements {
		if _, err = tx.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// The explicitly named database must be disposable; only synthetic records are used.
func TestAutoVisionWaitingMiningPreparationSourceAndCancellationIntegration(t *testing.T) {
	db := autoClaimDB(t)
	applyPreparationMigration(t, db, "lora_vision_mining_gpu_permit_migration.go")
	applyPreparationMigration(t, db, "gpu_mining_preparation_migration.go")
	applyPreparationMigration(t, db, "auto_vision_waiting_stop_migration.go")
	applyPreparationMigration(t, db, "auto_vision_resume_intent_migration.go")
	f := newAutoClaimFixtureWithSubmit(t, db, false)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `UPDATE users SET pause_mining_for_quick_generation=true WHERE id=$1`, f.userID); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.EnsurePrimaryGPUResource(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE gpu_work SET resource_id='primary',state='waiting',phase='reserved',lease_token='',lease_until=NULL,ready_until=now()+interval '1 minute' WHERE id=$1`, f.workID); err != nil {
		t.Fatal(err)
	}
	resource, err := f.repo.GPUResource(ctx, domain.GPUPrimaryResource)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.repo.ObserveGPUResource(ctx, resource.ID, resource.Revision, "idle", "synthetic", 30*time.Second); err != nil {
		t.Fatal(err)
	}
	request := mining.Request{ScriptPath: `C:\synthetic\miner.bat`, ProcessName: "synthetic.exe"}
	miner, err := f.repo.CreateMiner(ctx, store.CreateMinerParams{Name: "synthetic", ScriptPath: request.ScriptPath, ProcessName: request.ProcessName, Enabled: true, CreatedByUserID: f.userID})
	if err != nil {
		t.Fatal(err)
	}
	hash, err := miningagent.VisionMiningCommandHash(request)
	if err != nil {
		t.Fatal(err)
	}
	controller := &syntheticOwnedMiner{}
	const agentToken = "synthetic-agent-token-000000000000000000"
	agent, err := miningagent.NewFencedServer(agentToken, controller)
	if err != nil {
		t.Fatal(err)
	}
	if err = agent.EnableGPUStartPermits(f.repo); err != nil {
		t.Fatal(err)
	}
	if err = agent.EnableDurableReceipts(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer agent.CloseDurableReceipts()
	server := httptest.NewServer(agent.Handler())
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := mining.NewClient(base, agentToken)
	capability, err := client.GPUStartCapability(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p := store.VisionMiningPermit{ID: strings.Repeat("a", 32), InstanceID: capability.Session, Token: strings.Repeat("c", 64), CommandSHA256: hash}
	if err = f.repo.ReserveVisionMiningPermit(ctx, p); err != nil {
		t.Fatal(err)
	}
	start := mining.DurableGPUStartCommand{Session: capability.Session, Revision: 1, Miner: request, Permit: mining.GPUStartPermit{ID: p.ID, InstanceID: p.InstanceID, Token: p.Token, CommandSHA256: p.CommandSHA256}}
	if _, err = client.SendDurableGPUStart(ctx, start); err != nil {
		t.Fatal(err)
	}
	lease := domain.QuickGenerationMiningLease{ID: "synthetic-auto-vision-preparation", GPUWorkID: f.workID, UserID: f.userID, MinerID: miner, ScriptPath: request.ScriptPath, ProcessName: request.ProcessName, ResumeMining: true}
	changed := f.source
	changed.MediaSHA256 = strings.Repeat("b", 64)
	if _, err = f.repo.PrepareWaitingAutoVisionMiningLease(ctx, lease, p.ID, hash, f.verificationID, changed); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("changed source=%v", err)
	}
	prepared, err := f.repo.PrepareWaitingAutoVisionMiningLease(ctx, lease, p.ID, hash, f.verificationID, f.source)
	if err != nil || prepared.ID != lease.ID {
		t.Fatalf("prepare=%+v err=%v", prepared, err)
	}
	alternate := f.source
	alternate.ModelID = ""
	if _, err = f.repo.PrepareWaitingAutoVisionMiningLease(ctx, lease, p.ID, hash, f.verificationID, alternate); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("source identity changed=%v", err)
	}
	if _, err = f.repo.PrepareWaitingAutoVisionMiningLease(ctx, lease, p.ID, hash, f.verificationID+1, f.source); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("foreign verification=%v", err)
	}
	command := mining.FencedCommand{Session: p.InstanceID, Revision: 2, Action: "stop", Miner: request}
	intent, err := f.repo.PrepareAutoVisionWaitingStop(ctx, f.userID, f.verificationID, f.workID, f.source, command)
	if err != nil || intent.State != "prepared" {
		t.Fatalf("intent=%+v err=%v", intent, err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE generation_batches SET cancellation_requested_at=now() WHERE public_id=$1`, f.source.BatchID); err != nil {
		t.Fatal(err)
	}
	if _, send, err := f.repo.ClaimAutoVisionWaitingStop(ctx, f.userID, f.verificationID, f.workID, f.source); !errors.Is(err, store.ErrGPUWorkConflict) || send {
		t.Fatalf("cancelled stop claim=%v send=%v", err, send)
	}
	if _, err = db.ExecContext(ctx, `UPDATE generation_batches SET cancellation_requested_at=NULL WHERE public_id=$1`, f.source.BatchID); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	type claimResult struct {
		send bool
		err  error
	}
	results := make(chan claimResult, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, send, err := f.repo.ClaimAutoVisionWaitingStop(ctx, f.userID, f.verificationID, f.workID, f.source)
			results <- claimResult{send, err}
		}()
	}
	wg.Wait()
	close(results)
	sends := 0
	for result := range results {
		if result.err != nil {
			t.Fatal(result.err)
		}
		if result.send {
			sends++
		}
	}
	if sends != 1 {
		t.Fatalf("send rights=%d", sends)
	}
	receipt := mining.DurableStopReceipt{Session: command.Session, Revision: command.Revision, CommandSHA256: intent.CommandSHA256, State: "stopped"}
	if err = f.repo.ConfirmAutoVisionWaitingStop(ctx, f.userID, f.verificationID, f.workID, receipt); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("unreleased permit accepted=%v", err)
	}
	receipt, err = client.SendDurableStop(ctx, command)
	if err != nil || receipt.State != "stopped" || controller.running.Load() {
		t.Fatalf("synthetic stop=%+v err=%v", receipt, err)
	}
	if recorded, err := client.LookupDurableGPUStart(ctx, start); err != nil || recorded.State != "started" {
		t.Fatalf("historical start receipt=%+v err=%v", recorded, err)
	}
	resource, err = f.repo.GPUResource(ctx, domain.GPUPrimaryResource)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.repo.ObserveGPUResource(ctx, resource.ID, resource.Revision, "idle", "synthetic", 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if admission, err := f.repo.AcquireGPUWork(ctx, f.workID, "synthetic-lease", time.Minute); err != nil || admission.Granted || admission.WaitCode != "mining_preparation" {
		t.Fatalf("unprepared acquisition=%+v err=%v", admission, err)
	}
	if _, err = f.repo.AcquirePreparedAutoVisionGPUWork(ctx, f.workID, "synthetic-lease", time.Minute, f.userID, f.verificationID, f.source); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("unconfirmed stop admitted=%v", err)
	}
	wrong := receipt
	wrong.CommandSHA256 = strings.Repeat("d", 64)
	if err = f.repo.ConfirmAutoVisionWaitingStop(ctx, f.userID, f.verificationID, f.workID, wrong); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("wrong receipt accepted=%v", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE generation_batches SET cancellation_requested_at=now() WHERE public_id=$1`, f.source.BatchID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.repo.PrepareWaitingAutoVisionMiningLease(ctx, lease, p.ID, hash, f.verificationID, f.source); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("cancelled source=%v", err)
	}
	if err = f.repo.ConfirmAutoVisionWaitingStop(ctx, f.userID, f.verificationID, f.workID, receipt); err != nil {
		t.Fatalf("confirmed stop after cancellation=%v", err)
	}
	if _, err = f.repo.AcquirePreparedAutoVisionGPUWork(ctx, f.workID, "synthetic-lease", time.Minute, f.userID, f.verificationID, f.source); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("cancelled source admitted=%v", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE generation_batches SET cancellation_requested_at=NULL WHERE public_id=$1`, f.source.BatchID); err != nil {
		t.Fatal(err)
	}
	if admission, err := f.repo.AcquirePreparedAutoVisionGPUWork(ctx, f.workID, "synthetic-lease", time.Minute, f.userID, f.verificationID, f.source); err != nil || !admission.Granted {
		t.Fatalf("prepared acquisition=%+v err=%v", admission, err)
	}
	if admission, err := f.repo.AcquirePreparedAutoVisionGPUWork(ctx, f.workID, "synthetic-lease", time.Minute, f.userID, f.verificationID, f.source); err != nil || !admission.Granted {
		t.Fatalf("idempotent acquisition=%+v err=%v", admission, err)
	}
	intent, send, err := f.repo.ClaimAutoVisionWaitingStop(ctx, f.userID, f.verificationID, f.workID, f.source)
	if err != nil || send || intent.State != "confirmed" {
		t.Fatalf("recovery intent=%+v send=%v err=%v", intent, send, err)
	}
	resumePermit := mining.GPUStartPermit{ID: strings.Repeat("d", 32), InstanceID: capability.Session, Token: strings.Repeat("e", 64), CommandSHA256: hash}
	resumeCommand := mining.DurableGPUStartCommand{Session: capability.Session, Revision: 3, Miner: request, Permit: resumePermit}
	if _, err = f.repo.PrepareAutoVisionResume(ctx, f.userID, f.verificationID, f.workID, resumeCommand); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("resume while held=%v", err)
	}
	// Synthetic completion only: production must settle the GPU executor first.
	if _, err = db.ExecContext(ctx, `UPDATE gpu_work SET state='released',lease_token='',lease_until=NULL,released_at=now() WHERE id=$1`, f.workID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE quick_generation_mining_leases SET resume_ready=true WHERE id=$1`, lease.ID); err != nil {
		t.Fatal(err)
	}
	resource, err = f.repo.GPUResource(ctx, domain.GPUPrimaryResource)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.repo.ObserveGPUResource(ctx, resource.ID, resource.Revision, "idle", "synthetic", 30*time.Second); err != nil {
		t.Fatal(err)
	}
	resumeIntent, err := f.repo.PrepareAutoVisionResume(ctx, f.userID, f.verificationID, f.workID, resumeCommand)
	if err != nil || resumeIntent.State != "prepared" {
		t.Fatalf("resume intent=%+v err=%v", resumeIntent, err)
	}
	results = make(chan claimResult, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, send, err := f.repo.ClaimAutoVisionResumeSend(ctx, f.userID, f.verificationID, f.workID, resumeCommand)
			results <- claimResult{send, err}
		}()
	}
	wg.Wait()
	close(results)
	sends = 0
	for result := range results {
		if result.err != nil {
			t.Fatal(result.err)
		}
		if result.send {
			sends++
		}
	}
	if sends != 1 {
		t.Fatalf("resume send rights=%d", sends)
	}
	startReceipt, err := client.SendDurableGPUStart(ctx, resumeCommand)
	if err != nil || startReceipt.State != "started" || !controller.running.Load() {
		t.Fatalf("resume receipt=%+v err=%v", startReceipt, err)
	}
	if _, send, err := f.repo.ClaimAutoVisionResumeSend(ctx, f.userID, f.verificationID, f.workID, resumeCommand); err != nil || send {
		t.Fatalf("replayed resume send=%v err=%v", send, err)
	}
	recovered, recoveredVerification, err := store.New(db).AutoVisionResumeForRecovery(ctx, f.userID, f.workID)
	if err != nil || recoveredVerification != f.verificationID || recovered.State != "sent" || recovered.CommandSHA256 != startReceipt.CommandSHA256 {
		t.Fatalf("restart identity=%+v verification=%d err=%v", recovered, recoveredVerification, err)
	}
	if _, _, err = store.New(db).AutoVisionResumeForRecovery(ctx, f.userID+1, f.workID); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("foreign recovery=%v", err)
	}
	if got, err := client.LookupDurableGPUStartReceipt(ctx, recovered.Session, recovered.Revision, recovered.CommandSHA256); err != nil || got.State != "started" {
		t.Fatalf("lookup after gateway restart=%+v err=%v", got, err)
	}
	wrongStart := startReceipt
	wrongStart.CommandSHA256 = strings.Repeat("f", 64)
	if err = f.repo.ConfirmAutoVisionResume(ctx, f.userID, f.verificationID, f.workID, wrongStart); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("foreign start receipt=%v", err)
	}
	if err = f.repo.ConfirmAutoVisionResume(ctx, f.userID, f.verificationID, f.workID, startReceipt); err != nil {
		t.Fatal(err)
	}
	var resumeState string
	if err = db.QueryRowContext(ctx, `SELECT state FROM auto_vision_resume_intents WHERE work_id=$1`, f.workID).Scan(&resumeState); err != nil || resumeState != "confirmed" {
		t.Fatalf("resume state=%s err=%v", resumeState, err)
	}
	if _, err = f.repo.ActiveQuickGenerationMiningLease(ctx); err != nil {
		t.Fatalf("receipt must not delete mining lease: %v", err)
	}
	var state string
	if err = db.QueryRowContext(ctx, `SELECT state FROM gpu_executor_permits WHERE id=$1`, p.ID).Scan(&state); err != nil || state != "closed" {
		t.Fatalf("permit=%s err=%v", state, err)
	}
}
