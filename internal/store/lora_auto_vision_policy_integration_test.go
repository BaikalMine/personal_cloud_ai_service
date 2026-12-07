package store_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

// All entities are synthetic; TEST_AUTO_VERIFICATION_DATABASE_URL must be disposable.
func TestAutoVisionGranularPolicyIntegration(t *testing.T) {
	db := autoClaimDB(t)
	ctx := context.Background()
	for _, tc := range []struct {
		name   string
		policy domain.GenerationAccessPolicy
		revoke string
	}{
		{"model", domain.GenerationAccessPolicy{ModelIDs: []string{"different-model"}}, ""},
		{"preset", domain.GenerationAccessPolicy{PresetIDs: []string{"different-preset"}}, ""},
		{"lora_group", domain.GenerationAccessPolicy{KreaLoraGroups: []string{"different-group"}}, ""},
		{"advanced", domain.GenerationAccessPolicy{}, "can_use_advanced_generation_settings"},
		{"generation_type", domain.GenerationAccessPolicy{}, "can_generate_text_to_image"},
	} {
		for _, stage := range []string{"submit", "claim"} {
			t.Run(tc.name+"_"+stage, func(t *testing.T) {
				f := newAutoClaimFixtureWithSubmit(t, db, stage == "claim")
				p := tc.policy
				p.UserID = f.userID
				if err := f.repo.SaveGenerationAccessPolicy(ctx, p); err != nil {
					t.Fatal(err)
				}
				if tc.revoke != "" {
					// Column names are selected only from the fixed table above.
					if _, err := db.ExecContext(ctx, `UPDATE users SET `+tc.revoke+`=false WHERE id=$1`, f.userID); err != nil {
						t.Fatal(err)
					}
				}
				if stage == "submit" {
					input := domain.GPUInference{ID: f.workID, LeaseToken: "synthetic-lease", RequestHash: f.source.MediaSHA256, RequestCipher: []byte("synthetic"), TimeoutMS: 60000}
					if _, err := f.repo.SubmitAutoVerificationGPUInference(ctx, input, f.verificationID, f.userID, 0, []byte("metadata"), []byte("receipt"), f.source); !errors.Is(err, store.ErrGPUWorkConflict) {
						t.Fatalf("submit=%v", err)
					}
				} else {
					job, _, _, err := f.repo.ClaimOwnedAutoVerification(ctx, f.workID, "synthetic-run", f.executor)
					if err != nil || job.State != "not_dispatched" || len(job.RequestCipher) != 0 {
						t.Fatalf("claim=%+v err=%v", job, err)
					}
					if _, err := f.repo.AutoVerificationInference(ctx, f.userID+1000000000, f.verificationID); !errors.Is(err, sql.ErrNoRows) {
						t.Fatalf("foreign lookup=%v", err)
					}
				}
			})
		}
	}
	t.Run("allow", func(t *testing.T) {
		f := newAutoClaimFixtureWithSubmit(t, db, false)
		p := domain.GenerationAccessPolicy{UserID: f.userID, ModelIDs: []string{"synthetic-model"}, PresetIDs: []string{"fixture"}, KreaLoraGroups: []string{"Обученные Krea2"}}
		if err := f.repo.SaveGenerationAccessPolicy(ctx, p); err != nil {
			t.Fatal(err)
		}
		input := domain.GPUInference{ID: f.workID, LeaseToken: "synthetic-lease", RequestHash: f.source.MediaSHA256, RequestCipher: []byte("synthetic"), TimeoutMS: 60000}
		if _, err := f.repo.SubmitAutoVerificationGPUInference(ctx, input, f.verificationID, f.userID, 0, []byte("metadata"), []byte("receipt"), f.source); err != nil {
			t.Fatal(err)
		}
		job, _, _, err := f.repo.ClaimOwnedAutoVerification(ctx, f.workID, "synthetic-run", f.executor)
		if err != nil || job.State != "running" {
			t.Fatalf("allowed claim=%+v err=%v", job, err)
		}
	})
	t.Run("policy_insert_race", func(t *testing.T) {
		f := newAutoClaimFixture(t, db)
		if _, err := db.ExecContext(ctx, `DELETE FROM quick_generation_access_policies WHERE user_id=$1`, f.userID); err != nil {
			t.Fatal(err)
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx, `INSERT INTO quick_generation_access_policies(user_id,model_ids) VALUES($1,'["different-model"]'::jsonb)`, f.userID); err != nil {
			t.Fatal(err)
		}
		type reply struct {
			job domain.GPUInference
			err error
		}
		results := make(chan reply, 1)
		race, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		go func() {
			job, _, _, err := f.repo.ClaimOwnedAutoVerification(race, f.workID, "race-run", f.executor)
			results <- reply{job, err}
		}()
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		got := <-results
		if got.err != nil || got.job.State != "not_dispatched" {
			t.Fatalf("race claim=%+v err=%v", got.job, got.err)
		}
	})
	t.Run("revoked_after_claim", func(t *testing.T) {
		f := newAutoClaimFixture(t, db)
		job, _, _, err := f.repo.ClaimOwnedAutoVerification(ctx, f.workID, "synthetic-run", f.executor)
		if err != nil || job.State != "running" {
			t.Fatalf("claim=%+v err=%v", job, err)
		}
		if err := f.repo.SaveGenerationAccessPolicy(ctx, domain.GenerationAccessPolicy{UserID: f.userID, ModelIDs: []string{"different-model"}}); err != nil {
			t.Fatal(err)
		}
		if _, err := f.repo.AutoVerificationInference(ctx, f.userID, f.verificationID); !errors.Is(err, store.ErrGPUWorkConflict) {
			t.Fatalf("revoked source=%v", err)
		}
		job, err = f.repo.CancelInactiveAutoVisionInference(ctx, f.workID)
		if err != nil || job.State != "running" || !job.CancelRequested {
			t.Fatalf("cancel=%+v err=%v", job, err)
		}
		if err := f.repo.FinishAutoVisionWithoutResult(ctx, f.workID); !errors.Is(err, store.ErrGPUWorkConflict) {
			t.Fatalf("unconfirmed release=%v", err)
		}
	})
}
