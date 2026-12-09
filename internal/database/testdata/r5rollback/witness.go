package store

import (
	"ai-access-gateway/internal/database"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Deliberately separate test binary compiled with the bridge's store source.
// Never distributed as an administration utility. Checks a per-run witness
// and writes ONLY that synthetic user's test address after a successful read.
func TestR5BridgeDataWitness(t *testing.T) {
	raw, token := os.Getenv("R5_BRIDGE_DRILL_DSN"), os.Getenv("R5_BRIDGE_DRILL_TOKEN")
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "postgres" || u.Hostname() != "127.0.0.1" || !regexp.MustCompile(`^/runtime_fence_[a-f0-9]{24}$`).MatchString(u.Path) || !regexp.MustCompile(`^[a-f0-9]{32}$`).MatchString(token) {
		t.Fatal("isolated local test fixture required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	db, err := database.OpenRuntime(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = database.RequireR5BridgeSchema(ctx, db); err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256([]byte(token))
	var id int64
	var profile, job, userName, claimID string
	if err = db.QueryRowContext(ctx, `SELECT user_id,profile,job_id,user_name,claim_id FROM r5_bridge_test_witness WHERE nonce_hash=$1`, hex.EncodeToString(h[:])).Scan(&id, &profile, &job, &userName, &claimID); err != nil {
		t.Fatal(err)
	}
	if userName != "bridge-"+token || job != "job-"+token || claimID != "lease-"+token || !strings.HasPrefix(profile, "synthetic-") {
		t.Fatal("bad fixture identity")
	}
	s := New(db)
	user, err := s.UserByID(ctx, id)
	if err != nil || user.Username != userName {
		t.Fatal("forward-created user missing", err)
	}
	var state string
	if err = db.QueryRowContext(ctx, `SELECT state FROM generation_jobs WHERE public_id=$1 AND user_id=$2`, job, id).Scan(&state); err != nil || state != "completed" {
		t.Fatal("forward job missing", err)
	}
	lease, err := s.ActiveQuickGenerationMiningLease(ctx)
	if err != nil || lease.ID != claimID || !lease.ResumeStartClaimed || lease.ScriptPath != profile || lease.UserID != id {
		t.Fatal("forward claim missing", err)
	}
	won, err := s.ClaimMiningResumeStart(ctx, claimID)
	if err != nil || won {
		t.Fatal("bridge re-claimed uncertain start", err)
	}
	if _, _, err = s.DeleteQuickGenerationMiningLease(ctx, claimID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("bridge dropped ambiguous claim", err)
	}
	r, err := db.ExecContext(ctx, `UPDATE users SET email=$3 WHERE id=$1 AND username=$2 AND email IS NULL`, id, userName, "bridge-verified@example.invalid")
	if err != nil {
		t.Fatal(err)
	}
	n, err := r.RowsAffected()
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
}
