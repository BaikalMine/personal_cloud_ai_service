package store_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

// TEST_AUTO_VERIFICATION_DATABASE_URL must point at a disposable database.
func TestAutoVisionClaimLeaseAndBatchCancellationIntegration(t *testing.T) {
	db := autoClaimDB(t)
	ctx := context.Background()
	for _, tc := range []struct{ name, update string }{
		{"uncertain", `UPDATE gpu_work SET state='uncertain' WHERE id=$1`},
		{"expired", `UPDATE gpu_work SET lease_until=now()-interval '1 second' WHERE id=$1`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAutoClaimFixture(t, db)
			if _, err := db.ExecContext(ctx, tc.update, f.workID); err != nil {
				t.Fatal(err)
			}
			if _, _, _, err := f.repo.ClaimOwnedAutoVerification(ctx, f.workID, "synthetic-run", f.executor); !errors.Is(err, store.ErrGPUWorkConflict) {
				t.Fatalf("claim=%v", err)
			}
			job, err := f.repo.GPUInference(ctx, f.workID)
			if err != nil || job.State != "queued" || job.RunToken != "" {
				t.Fatalf("job=%+v err=%v", job, err)
			}
		})
	}
	t.Run("cancel_before_submit", func(t *testing.T) {
		f := newAutoClaimFixtureWithSubmit(t, db, false)
		if _, err := db.ExecContext(ctx, `UPDATE generation_batches SET cancellation_requested_at=now() WHERE id=(SELECT batch_id FROM generation_jobs WHERE public_id=$1)`, f.generationID); err != nil {
			t.Fatal(err)
		}
		input := domain.GPUInference{ID: f.workID, LeaseToken: "synthetic-lease", RequestHash: f.source.MediaSHA256, RequestCipher: []byte("synthetic"), TimeoutMS: 60000}
		if _, err := f.repo.SubmitAutoVerificationGPUInference(ctx, input, f.verificationID, f.userID, 0, []byte("metadata"), []byte("receipt"), f.source); !errors.Is(err, store.ErrGPUWorkConflict) {
			t.Fatalf("cancelled submit=%v", err)
		}
	})
	t.Run("cancel_claim_race", func(t *testing.T) {
		f := newAutoClaimFixture(t, db)
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx, `UPDATE generation_batches SET cancellation_requested_at=now() WHERE id=(SELECT batch_id FROM generation_jobs WHERE public_id=$1)`, f.generationID); err != nil {
			t.Fatal(err)
		}
		type reply struct {
			job domain.GPUInference
			err error
		}
		result := make(chan reply, 1)
		race, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		go func() {
			job, _, _, err := f.repo.ClaimOwnedAutoVerification(race, f.workID, "race-run", f.executor)
			result <- reply{job, err}
		}()
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		got := <-result
		if got.err != nil || got.job.State != "not_dispatched" {
			t.Fatalf("claim=%+v err=%v", got.job, got.err)
		}
	})
	t.Run("lease_expires_while_source_locked", func(t *testing.T) {
		f := newAutoClaimFixture(t, db)
		if _, err := db.ExecContext(ctx, `UPDATE gpu_work SET lease_until=clock_timestamp()+interval '1 second' WHERE id=$1`, f.workID); err != nil {
			t.Fatal(err)
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx, `UPDATE generation_batches SET updated_at=now() WHERE id=(SELECT batch_id FROM generation_jobs WHERE public_id=$1)`, f.generationID); err != nil {
			t.Fatal(err)
		}
		result := make(chan error, 1)
		race, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		go func() {
			_, _, _, err := f.repo.ClaimOwnedAutoVerification(race, f.workID, "race-run", f.executor)
			result <- err
		}()
		time.Sleep(1500 * time.Millisecond)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		if err := <-result; !errors.Is(err, store.ErrGPUWorkConflict) {
			t.Fatalf("expired claim=%v", err)
		}
		job, err := f.repo.GPUInference(ctx, f.workID)
		if err != nil || job.State != "queued" {
			t.Fatalf("job=%+v err=%v", job, err)
		}
	})
	t.Run("cancel_after_claim", func(t *testing.T) {
		f := newAutoClaimFixture(t, db)
		if job, _, _, err := f.repo.ClaimOwnedAutoVerification(ctx, f.workID, "synthetic-run", f.executor); err != nil || job.State != "running" {
			t.Fatalf("claim=%+v err=%v", job, err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE generation_batches SET cancellation_requested_at=now() WHERE id=(SELECT batch_id FROM generation_jobs WHERE public_id=$1)`, f.generationID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.repo.AutoVerificationInference(ctx, f.userID, f.verificationID); !errors.Is(err, store.ErrGPUWorkConflict) {
			t.Fatalf("cancelled source=%v", err)
		}
		job, err := f.repo.CancelInactiveAutoVisionInference(ctx, f.workID)
		if err != nil || job.State != "running" || !job.CancelRequested {
			t.Fatalf("cancel=%+v err=%v", job, err)
		}
		if err := f.repo.FinishAutoVisionWithoutResult(ctx, f.workID); !errors.Is(err, store.ErrGPUWorkConflict) {
			t.Fatalf("unconfirmed finalized=%v", err)
		}
	})
	t.Run("lease_lost_after_claim", func(t *testing.T) {
		f := newAutoClaimFixture(t, db)
		if _, _, _, err := f.repo.ClaimOwnedAutoVerification(ctx, f.workID, "synthetic-run", f.executor); err != nil {
			t.Fatal(err)
		}
		if live, err := f.repo.AutoVisionExecutionLeaseLive(ctx, f.workID, "synthetic-lease", "synthetic-run"); err != nil || !live {
			t.Fatalf("live=%v err=%v", live, err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE gpu_work SET lease_until=now()-interval '1 second' WHERE id=$1`, f.workID); err != nil {
			t.Fatal(err)
		}
		if live, err := f.repo.AutoVisionExecutionLeaseLive(ctx, f.workID, "synthetic-lease", "synthetic-run"); err != nil || live {
			t.Fatalf("expired live=%v err=%v", live, err)
		}
	})
}

func TestAutoVisionInvalidTerminalFencesIntegration(t *testing.T) {
	db := autoClaimDB(t)
	applyAutoFinalizationTestMigration(t, db)
	ctx := context.Background()
	f := newAutoClaimFixture(t, db)
	response := []byte("synthetic-encrypted-terminal-response")
	sum := sha256.Sum256(response)
	digest := hex.EncodeToString(sum[:])
	if err := f.repo.FailAutoVisionInvalidTerminal(ctx, f.userID, f.verificationID, f.workID, "synthetic-lease", digest); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("queued failure=%v", err)
	}
	if job, _, _, err := f.repo.ClaimOwnedAutoVerification(ctx, f.workID, "synthetic-run", f.executor); err != nil || job.State != "running" {
		t.Fatalf("claim=%+v err=%v", job, err)
	}
	if err := f.repo.FinishGPUInference(ctx, f.workID, "synthetic-run", "executor_terminal", 200, response); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.FailAutoVisionInvalidTerminal(ctx, f.userID, f.verificationID, f.workID, "synthetic-lease", strings.Repeat("b", 64)); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("wrong hash=%v", err)
	}
	if err := f.repo.FailAutoVisionInvalidTerminal(ctx, f.userID+1, f.verificationID, f.workID, "synthetic-lease", digest); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("wrong owner=%v", err)
	}
	if err := f.repo.FailAutoVisionInvalidTerminal(ctx, f.userID, f.verificationID, f.workID, "wrong-lease", digest); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("wrong lease=%v", err)
	}
	work, err := f.repo.GPUWork(ctx, f.workID)
	if err != nil {
		t.Fatal(err)
	}
	permitID := f.executor.ID[:32]
	if _, err := db.ExecContext(ctx, `INSERT INTO gpu_executor_permits(id,resource_id,executor,instance_id,token_hash) VALUES($1,$2,'comfyui',$3,$4)`, permitID, work.ResourceID, strings.Repeat("b", 32), strings.Repeat("c", 64)); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.FailAutoVisionInvalidTerminal(ctx, f.userID, f.verificationID, f.workID, "synthetic-lease", digest); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("active permit failure=%v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE gpu_executor_permits SET state='closed',completion_code='quiesced' WHERE id=$1`, permitID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE generation_batches SET cancellation_requested_at=now() WHERE id=(SELECT batch_id FROM generation_jobs WHERE public_id=$1)`, f.generationID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.RecoverAutoVisionTerminalLease(ctx, f.userID, f.verificationID, f.workID, "synthetic-lease", digest, time.Minute); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("cancelled recovery=%v", err)
	}
	if err := f.repo.FailAutoVisionInvalidTerminal(ctx, f.userID, f.verificationID, f.workID, "synthetic-lease", digest); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("cancelled failure=%v", err)
	}
	job, err := f.repo.CancelInactiveAutoVisionInference(ctx, f.workID)
	if err != nil || !job.CancelRequested || job.State != "completed" {
		t.Fatalf("cancelled terminal=%+v err=%v", job, err)
	}
	if err = f.repo.FinishAutoVisionWithoutResult(ctx, f.workID); err != nil {
		t.Fatal(err)
	}
	work, err = f.repo.GPUWork(ctx, f.workID)
	if err != nil {
		t.Fatal(err)
	}
	resource, err := f.repo.GPUResource(ctx, work.ResourceID)
	if err != nil {
		t.Fatal(err)
	}
	work, err = f.repo.ReleaseGPUWork(ctx, work.ID, work.LeaseToken, domain.GPUReleaseEvidence{Code: "executor_terminal", ResourceRevision: resource.Revision})
	if err != nil || work.State != domain.GPUWorkCancelled {
		t.Fatalf("release=%+v err=%v", work, err)
	}
}

func TestAutoVisionInvalidTerminalConcurrentFailureIntegration(t *testing.T) {
	db := autoClaimDB(t)
	ctx := context.Background()
	f := newAutoClaimFixture(t, db)
	if _, _, _, err := f.repo.ClaimOwnedAutoVerification(ctx, f.workID, "synthetic-run", f.executor); err != nil {
		t.Fatal(err)
	}
	response := []byte("synthetic-terminal-response")
	if err := f.repo.FinishGPUInference(ctx, f.workID, "synthetic-run", "executor_terminal", 200, response); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(response)
	digest := hex.EncodeToString(sum[:])
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- f.repo.FailAutoVisionInvalidTerminal(ctx, f.userID, f.verificationID, f.workID, "synthetic-lease", digest)
		}()
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else if !errors.Is(err, store.ErrGPUWorkConflict) && !errors.Is(err, store.ErrAutoVerificationConflict) {
			t.Fatal(err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful failures=%d", successes)
	}
	if ok, err := f.repo.AutoVisionFailedTerminal(ctx, f.workID); err != nil || !ok {
		t.Fatalf("terminal failure evidence=%v err=%v", ok, err)
	}
	if _, _, _, err := f.repo.ClaimOwnedAutoVerification(ctx, f.workID, "second-run", f.executor); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("terminal reclaimed=%v", err)
	}
	work, err := f.repo.GPUWork(ctx, f.workID)
	if err != nil {
		t.Fatal(err)
	}
	resource, err := f.repo.GPUResource(ctx, work.ResourceID)
	if err != nil {
		t.Fatal(err)
	}
	work, err = f.repo.ReleaseGPUWork(ctx, work.ID, work.LeaseToken, domain.GPUReleaseEvidence{Code: "executor_terminal", ResourceRevision: resource.Revision})
	if err != nil || work.State != domain.GPUWorkReleased || work.LeaseToken != "" {
		t.Fatalf("release=%+v err=%v", work, err)
	}
}
