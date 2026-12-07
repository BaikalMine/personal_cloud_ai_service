package store

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"ai-access-gateway/internal/database"
)

// This test requires a dedicated, disposable database with migrations 104 and
// 105 applied. It only queries synthetic negative IDs and starts no executor.
func TestAutoVerificationSourceMissingFailsClosedIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_AUTO_VERIFICATION_DATABASE_URL")
	if dsn == "" {
		t.Skip("dedicated TEST_AUTO_VERIFICATION_DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := database.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	hash := strings.Repeat("a", 64)
	source := AutoVerificationInferenceSource{SnapshotID: "synthetic-snapshot", SnapshotSHA256: hash, GenerationJobID: "synthetic-output", MediaID: 1, MediaSHA256: hash, Assets: []AutoVerificationSourceAsset{{ID: "synthetic-asset", SHA256: hash}}}
	if err := checkAutoVerificationInferenceSource(ctx, tx, -1, -1, source); !errors.Is(err, ErrGPUWorkConflict) {
		t.Fatalf("missing source was not rejected: %v", err)
	}
}
