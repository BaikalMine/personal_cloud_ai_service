package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

// TEST_AUTO_VERIFICATION_DATABASE_URL must refer to a disposable database.
func TestAutoVisionWorkerRevisionFenceIntegration(t *testing.T) {
	db := autoClaimDB(t)
	f := newAutoClaimFixtureWithSubmit(t, db, false)
	ctx := context.Background()
	revision, err := f.repo.FenceAutoVisionRun(ctx, f.userID, f.verificationID, 0)
	if err != nil || revision != 1 {
		t.Fatalf("first fence=%d error=%v", revision, err)
	}
	if _, err := f.repo.FenceAutoVisionRun(ctx, f.userID, f.verificationID, 0); !errors.Is(err, store.ErrAutoVerificationConflict) {
		t.Fatalf("stale fence accepted: %v", err)
	}
	input := domain.GPUInference{ID: f.workID, LeaseToken: "synthetic-lease", RequestHash: strings.Repeat("a", 64), RequestCipher: []byte("synthetic"), TimeoutMS: 60000}
	if _, err := f.repo.SubmitAutoVerificationGPUInference(ctx, input, f.verificationID, f.userID, 0, []byte("metadata"), []byte("receipt"), f.source); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("stale sender submitted: %v", err)
	}
	if _, err := f.repo.SubmitAutoVerificationGPUInference(ctx, input, f.verificationID, f.userID, revision, []byte("metadata"), []byte("receipt"), f.source); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.FenceAutoVisionRun(ctx, f.userID+1, f.verificationID, revision); !errors.Is(err, store.ErrAutoVerificationConflict) {
		t.Fatalf("foreign fence accepted: %v", err)
	}
}
