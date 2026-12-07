package store_test

import (
	"context"
	"errors"
	"testing"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

// Synthetic rows only. TEST_AUTO_VERIFICATION_DATABASE_URL must be disposable.
func TestAutoVisionRecoveryRevocationIntegration(t *testing.T) {
	db := autoClaimDB(t)
	ctx := context.Background()
	t.Run("queued", func(t *testing.T) {
		f := newAutoClaimFixture(t, db)
		job, err := f.repo.CancelInactiveAutoVisionInference(ctx, f.workID)
		if err != nil || job.State != "queued" || job.CancelRequested {
			t.Fatalf("active=%+v error=%v", job, err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE users SET can_train_image_lora=false WHERE id=$1`, f.userID); err != nil {
			t.Fatal(err)
		}
		job, err = f.repo.CancelInactiveAutoVisionInference(ctx, f.workID)
		if err != nil || job.State != "not_dispatched" || job.CompletionCode != "request_not_dispatched" || len(job.RequestCipher) != 0 {
			t.Fatalf("revoked=%+v error=%v", job, err)
		}
		if err := f.repo.FinishAutoVisionWithoutResult(ctx, f.workID); err != nil {
			t.Fatal(err)
		}
		var status string
		if err := db.QueryRowContext(ctx, `SELECT state FROM lora_auto_verifications WHERE id=$1`, f.verificationID).Scan(&status); err != nil || status != "cancelled" {
			t.Fatalf("state=%q error=%v", status, err)
		}
		work, err := f.repo.GPUWork(ctx, f.workID)
		if err != nil {
			t.Fatal(err)
		}
		resource, err := f.repo.GPUResource(ctx, work.ResourceID)
		if err != nil {
			t.Fatal(err)
		}
		released, err := f.repo.ReleaseGPUWork(ctx, work.ID, work.LeaseToken, domain.GPUReleaseEvidence{Code: "request_not_dispatched", ResourceRevision: resource.Revision})
		if err != nil || released.State != domain.GPUWorkCancelled {
			t.Fatalf("release=%+v error=%v", released, err)
		}
	})
	t.Run("running", func(t *testing.T) {
		f := newAutoClaimFixture(t, db)
		job, _, _, err := f.repo.ClaimOwnedAutoVerification(ctx, f.workID, "synthetic-run", f.executor)
		if err != nil || job.State != "running" {
			t.Fatalf("claim=%+v error=%v", job, err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE users SET can_use_quick_generation=false WHERE id=$1`, f.userID); err != nil {
			t.Fatal(err)
		}
		job, err = f.repo.CancelInactiveAutoVisionInference(ctx, f.workID)
		if err != nil || job.State != "running" || !job.CancelRequested {
			t.Fatalf("running=%+v error=%v", job, err)
		}
		if err := f.repo.FinishAutoVisionWithoutResult(ctx, f.workID); !errors.Is(err, store.ErrGPUWorkConflict) {
			t.Fatalf("unconfirmed work finalized: %v", err)
		}
		work, err := f.repo.GPUWork(ctx, f.workID)
		if err != nil {
			t.Fatal(err)
		}
		resource, err := f.repo.GPUResource(ctx, work.ResourceID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.repo.ReleaseGPUWork(ctx, work.ID, work.LeaseToken, domain.GPUReleaseEvidence{Code: "executor_terminal", ResourceRevision: resource.Revision}); !errors.Is(err, store.ErrGPUWorkConflict) {
			t.Fatalf("running work released: %v", err)
		}
	})
}
