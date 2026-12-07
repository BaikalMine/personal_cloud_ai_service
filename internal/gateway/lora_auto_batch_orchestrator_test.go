package gateway

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	contentcrypto "ai-access-gateway/internal/content"
	"ai-access-gateway/internal/store"
)

func TestAutoFluxCandidatesRequireExactSingleInput(t *testing.T) {
	name := "gateway/owner/gateway-synthetic.png"
	candidates := []generationBatchCandidate{{Input: generationForm{InputImage: name}}, {Input: generationForm{InputImage: name}}}
	if !autoFluxCandidatesHaveInput(candidates, name) { t.Fatal("matching inputs rejected") }
	candidates[1].Input.InputImage = "gateway/other.png"
	if autoFluxCandidatesHaveInput(candidates, name) { t.Fatal("different input accepted") }
	candidates[1].Input.InputImage = name
	candidates[1].Input.InputAudio = "gateway/audio.wav"
	if autoFluxCandidatesHaveInput(candidates, name) { t.Fatal("extra input accepted") }
}

func TestRunAutoBatchRecovery(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, state string
		existing    bool
		submitErr   error
		want        error
		submits     int
	}{
		{name: "new batch", state: "prepared", submits: 1},
		{name: "commit with lost response", state: "prepared", submitErr: errors.New("lost response"), submits: 1},
		{name: "recover existing", state: "unknown", existing: true},
		{name: "existing batch before submit", state: "prepared", existing: true},
		{name: "unknown remains unknown", state: "unknown", want: errAutoBatchUnconfirmed},
		{name: "budget exhausted", state: "budget_exhausted"},
		{name: "skipped", state: "skipped"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exists, submissions, begins := tc.existing, 0, 0
			ops := autoBatchOperations{
				lookup: func(context.Context) (string, error) {
					if exists {
						return "batch-0000000001", nil
					}
					return "", sql.ErrNoRows
				},
				begin: func(context.Context) (bool, error) { begins++; return true, nil },
				submit: func(context.Context) (string, error) {
					submissions++
					exists = true
					return "batch-0000000001", tc.submitErr
				},
				reconcile: func(context.Context) (bool, error) { return exists, nil },
			}
			err := runAutoBatch(ctx, tc.state, "batch-0000000001", ops)
			if !errors.Is(err, tc.want) || submissions != tc.submits {
				t.Fatalf("err=%v submissions=%d", err, submissions)
			}
			if tc.state != "prepared" && begins != 0 {
				t.Fatal("non-prepared model began submission")
			}
		})
	}
}

func TestAutoBatchSnapshotAADIsBoundToIdentity(t *testing.T) {
	cipher, err := contentcrypto.NewCipher("auto-batch-test-secret-at-least-32-characters")
	if err != nil {
		t.Fatal(err)
	}
	aad := autoModelAAD(1, "training-fixture-1", "model-a", "request-fixture-1", "batch-fixture-001")
	value, err := cipher.EncryptBytesWithAAD([]byte("synthetic"), aad)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cipher.DecryptBytesWithAAD(value, aad); err != nil {
		t.Fatal(err)
	}
	if _, err := cipher.DecryptBytesWithAAD(value, autoModelAAD(1, "training-fixture-1", "model-b", "request-fixture-1", "batch-fixture-001")); err == nil {
		t.Fatal("model swap accepted")
	}
	if _, err := cipher.DecryptBytesWithAAD(value, autoModelAAD(2, "training-fixture-1", "model-a", "request-fixture-1", "batch-fixture-001")); err == nil {
		t.Fatal("owner swap accepted")
	}
}

func TestRunAutoBatchNeverRetriesUncertainOrConflictingSubmission(t *testing.T) {
	ctx := context.Background()
	submissions := 0
	ops := autoBatchOperations{
		lookup:    func(context.Context) (string, error) { return "", sql.ErrNoRows },
		begin:     func(context.Context) (bool, error) { return true, nil },
		submit:    func(context.Context) (string, error) { submissions++; return "", errors.New("connection lost") },
		reconcile: func(context.Context) (bool, error) { return false, nil },
	}
	if err := runAutoBatch(ctx, "prepared", "batch-0000000001", ops); !errors.Is(err, errAutoBatchUnconfirmed) {
		t.Fatal(err)
	}
	if err := runAutoBatch(ctx, "unknown", "batch-0000000001", ops); !errors.Is(err, errAutoBatchUnconfirmed) || submissions != 1 {
		t.Fatal(err, submissions)
	}
	ops.lookup = func(context.Context) (string, error) { return "other-batch-00001", nil }
	if err := runAutoBatch(ctx, "unknown", "batch-0000000001", ops); !errors.Is(err, store.ErrAutoVerificationConflict) || submissions != 1 {
		t.Fatal(err, submissions)
	}
}

func TestRunAutoBatchFailedClaimCannotSubmit(t *testing.T) {
	submissions := 0
	ops := autoBatchOperations{
		lookup:    func(context.Context) (string, error) { return "", sql.ErrNoRows },
		begin:     func(context.Context) (bool, error) { return false, nil },
		submit:    func(context.Context) (string, error) { submissions++; return "batch-0000000001", nil },
		reconcile: func(context.Context) (bool, error) { return false, nil },
	}
	if err := runAutoBatch(context.Background(), "prepared", "batch-0000000001", ops); !errors.Is(err, errAutoBatchUnconfirmed) || submissions != 0 {
		t.Fatal(err, submissions)
	}
	ops.begin = func(context.Context) (bool, error) { return false, errors.New("claim response lost") }
	if err := runAutoBatch(context.Background(), "prepared", "batch-0000000001", ops); err == nil || submissions != 0 {
		t.Fatal(err, submissions)
	}
}
