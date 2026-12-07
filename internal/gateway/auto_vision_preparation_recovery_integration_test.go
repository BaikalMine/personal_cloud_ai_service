package gateway

import (
	"context"
	"testing"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

func TestAutoVisionPreparationRecoveryHoldsOnCancellationSyntheticIntegration(t *testing.T) {
	f := visionMiningPermitFixture(t)
	applyVisionWorkerTestMigration(t, f.db, "lora_auto_verification_inference_migration.go", "lora_auto_verification_inferences")
	applyVisionWorkerTestMigration(t, f.db, "gpu_mining_preparation_migration.go", "gpu_mining_preparations")
	applyVisionWorkerTestMigration(t, f.db, "auto_vision_waiting_stop_migration.go", "auto_vision_waiting_stops")
	ctx := context.Background()
	p, request := syntheticVisionMiningPermit(t)
	if err := f.app.store.ReserveVisionMiningPermit(ctx, p); err != nil {
		t.Fatal(err)
	}
	if ok, err := f.app.store.ClaimVisionMiningPermit(ctx, p); err != nil || !ok {
		t.Fatalf("claim=%v err=%v", ok, err)
	}
	// Synthetic stand-in for an agent that has proved physical stop.
	if err := f.app.store.ReleaseVisionMiningPermit(ctx, p); err != nil {
		t.Fatal(err)
	}
	miner, err := f.app.store.CreateMiner(ctx, store.CreateMinerParams{Name: "synthetic", ScriptPath: request.ScriptPath, ProcessName: request.ProcessName, Enabled: true, CreatedByUserID: f.user.ID})
	if err != nil {
		t.Fatal(err)
	}
	const workID = "synthetic-auto-recovery"
	const leaseID = "synthetic-auto-recovery-lease"
	if _, err = f.db.ExecContext(ctx, `INSERT INTO gpu_work(id,resource_id,kind,job_key,user_id,state,phase,lease_token,lease_until,inference_completion,cancellation_requested) VALUES($1,'primary','lora_auto_verification','synthetic-auto-recovery',$2,'uncertain','reserved','synthetic-token',now()-interval '1 second','request_not_dispatched',true)`, workID, f.user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.ExecContext(ctx, `INSERT INTO quick_generation_mining_leases(id,user_id,miner_id,script_path,process_name,resume_mining,gpu_work_id) VALUES($1,$2,$3,$4,$5,true,$6)`, leaseID, f.user.ID, miner, request.ScriptPath, request.ProcessName, workID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.ExecContext(ctx, `INSERT INTO gpu_mining_preparations(work_id,mining_lease_id,permit_id,command_sha256) VALUES($1,$2,$3,$4)`, workID, leaseID, p.ID, p.CommandSHA256); err != nil {
		t.Fatal(err)
	}
	work, err := f.app.store.GPUWork(ctx, workID)
	if err != nil {
		t.Fatal(err)
	}
	restarted := &App{store: f.app.store, cfg: Config{MiningGPUStartPermitEnabled: true}}
	restarted.gpuCoordinator = &gpuCoordinator{app: restarted}
	if err = restarted.gpuCoordinator.reconcileAutoVisionGPU(ctx, work); err != nil {
		t.Fatal(err)
	}
	after, err := f.app.store.GPUWork(ctx, workID)
	if err != nil || after.State != domain.GPUWorkUncertain || !after.CancellationRequested {
		t.Fatalf("work=%+v err=%v", after, err)
	}
	lease, err := f.app.store.ActiveQuickGenerationMiningLease(ctx)
	if err != nil || lease.ID != leaseID || lease.ResumeReady {
		t.Fatalf("lease=%+v err=%v", lease, err)
	}
}
