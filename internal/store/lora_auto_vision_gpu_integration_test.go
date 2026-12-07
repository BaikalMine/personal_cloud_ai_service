package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

// The fixture creates synthetic rows only; TEST_AUTO_VERIFICATION_DATABASE_URL
// must point to a dedicated disposable PostgreSQL instance. No executor runs.
func TestAutoVisionAdmissionAndExpiredFenceIntegration(t *testing.T) {
	db := autoClaimDB(t)
	f := newAutoClaimFixtureWithSubmit(t, db, false)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	var batchID int64
	if err := db.QueryRowContext(ctx, `SELECT batch_id FROM generation_jobs WHERE public_id=$1`, f.generationID).Scan(&batchID); err != nil {
		t.Fatal(err)
	}
	exec(`DELETE FROM gpu_work WHERE id=$1`, f.workID)
	exec(`UPDATE generation_jobs SET batch_position=2 WHERE public_id=$1`, f.generationID)
	exec(`UPDATE lora_verification_members SET position=2,weight='1' WHERE batch_id=$1 AND job_public_id=$2`, batchID, f.generationID)
	baselineID := f.generationID + "-baseline"
	var baseline int64
	if err := db.QueryRowContext(ctx, `INSERT INTO generation_jobs(public_id,user_id,request_id,batch_id,batch_position,state) VALUES($1,$2,$3,$4,1,'completed') RETURNING id`, baselineID, f.userID, baselineID, batchID).Scan(&baseline); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO lora_verification_members(batch_id,position,job_id,job_public_id,case_index,variant_index,seed,weight) VALUES($1,1,$2,$3,0,0,42,'0')`, batchID, baseline, baselineID)
	workID := f.workID + "-admission"
	work, err := f.repo.EnqueueAutoVisionGPUWork(ctx, f.verificationID, f.userID, workID, false, time.Now())
	if err != nil || work.ID != workID || work.State != domain.GPUWorkWaiting {
		t.Fatalf("enqueue=%+v error=%v", work, err)
	}
	again, err := f.repo.EnqueueAutoVisionGPUWork(ctx, f.verificationID, f.userID, workID, false, time.Now())
	if err != nil || again.ID != work.ID {
		t.Fatalf("replay=%+v error=%v", again, err)
	}
	if _, err = f.repo.EnqueueAutoVisionGPUWork(ctx, f.verificationID, f.userID, workID+"-different", false, time.Now()); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("new identity accepted: %v", err)
	}
	resource, err := f.repo.GPUResource(ctx, domain.GPUPrimaryResource)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.repo.ObserveGPUResource(ctx, resource.ID, resource.Revision, "idle", "synthetic", 10*time.Second); err != nil {
		t.Fatal(err)
	}
	admission, err := f.repo.AcquireGPUWork(ctx, work.ID, "synthetic-lease", time.Minute)
	if err != nil || !admission.Granted {
		t.Fatalf("admission=%+v error=%v", admission, err)
	}
	if ok, err := f.repo.HeartbeatGPUWork(ctx, work.ID, "synthetic-lease", time.Minute); err != nil || !ok {
		t.Fatalf("heartbeat ok=%v error=%v", ok, err)
	}
	resource, err = f.repo.GPUResource(ctx, work.ResourceID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.repo.ReleaseGPUWork(ctx, work.ID, "synthetic-lease", domain.GPUReleaseEvidence{Code: "request_not_dispatched", ResourceRevision: resource.Revision}); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("unfenced release accepted: %v", err)
	}
	exec(`UPDATE gpu_work SET lease_until=now()-interval '1 second' WHERE id=$1`, work.ID)
	fenced, changed, err := f.repo.FenceExpiredGPUInferenceReservation(ctx, work.ID)
	if err != nil || !changed || fenced.State != domain.GPUWorkUncertain || fenced.InferenceCompletion != "request_not_dispatched" {
		t.Fatalf("fenced=%+v changed=%v error=%v", fenced, changed, err)
	}
	resource, err = f.repo.GPUResource(ctx, work.ResourceID)
	if err != nil {
		t.Fatal(err)
	}
	released, err := f.repo.ReleaseGPUWork(ctx, work.ID, "synthetic-lease", domain.GPUReleaseEvidence{Code: "request_not_dispatched", ResourceRevision: resource.Revision})
	if err != nil || released.State != domain.GPUWorkReleased || released.LeaseToken != "" {
		t.Fatalf("release=%+v error=%v", released, err)
	}
	retry, err := f.repo.RetryGPUWork(ctx, work.ID)
	if err != nil || retry.State != domain.GPUWorkWaiting {
		t.Fatalf("retry=%+v error=%v", retry, err)
	}
	resource, err = f.repo.GPUResource(ctx, work.ResourceID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.repo.ObserveGPUResource(ctx, resource.ID, resource.Revision, "idle", "synthetic retry", 10*time.Second); err != nil {
		t.Fatal(err)
	}
	admission, err = f.repo.AcquireGPUWork(ctx, work.ID, "new-synthetic-lease", time.Minute)
	if err != nil || !admission.Granted {
		t.Fatalf("retry admission=%+v error=%v", admission, err)
	}
	if ok, err := f.repo.HeartbeatGPUWork(ctx, work.ID, "synthetic-lease", time.Minute); err != nil || ok {
		t.Fatalf("old lease heartbeat ok=%v error=%v", ok, err)
	}
	stale := domain.GPUInference{ID: work.ID, LeaseToken: "synthetic-lease", RequestHash: strings.Repeat("a", 64), RequestCipher: []byte("synthetic"), TimeoutMS: 60000}
	if _, err := f.repo.SubmitAutoVerificationGPUInference(ctx, stale, f.verificationID, f.userID, 0, []byte("metadata"), []byte("receipt"), f.source); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("old lease submitted: %v", err)
	}
	exec(`UPDATE gpu_work SET lease_until=now()-interval '1 second' WHERE id=$1`, work.ID)
	if _, changed, err := f.repo.FenceExpiredGPUInferenceReservation(ctx, work.ID); err != nil || !changed {
		t.Fatalf("retry fence=%v error=%v", changed, err)
	}
	resource, err = f.repo.GPUResource(ctx, work.ResourceID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.repo.ReleaseGPUWork(ctx, work.ID, "new-synthetic-lease", domain.GPUReleaseEvidence{Code: "request_not_dispatched", ResourceRevision: resource.Revision}); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE lora_verification_members SET weight='0.5' WHERE batch_id=$1 AND variant_index=1`, batchID)
	if _, err = f.repo.EnqueueAutoVisionGPUWork(ctx, f.verificationID, f.userID, workID, false, time.Now()); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("legacy variant accepted: %v", err)
	}
	exec(`UPDATE lora_verification_members SET weight='1' WHERE batch_id=$1 AND variant_index=1`, batchID)
	exec(`UPDATE users SET disabled=true WHERE id=$1`, f.userID)
	if _, err = f.repo.EnqueueAutoVisionGPUWork(ctx, f.verificationID, f.userID, workID, false, time.Now()); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("revoked owner accepted: %v", err)
	}
}
