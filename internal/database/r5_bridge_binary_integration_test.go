package database_test

import (
	"ai-access-gateway/internal/database"
	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestR5BridgeBinaryPreservesForwardWrites(t *testing.T) {
	dir := os.Getenv("R5_BRIDGE_DRILL_BUILD")
	if dir == "" {
		t.Skip("requires offline build.py --with-test-witness and disposable TEST_DATABASE_URL")
	}
	if !filepath.IsAbs(dir) {
		t.Fatal("absolute path to reviewed bridge required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db, dsn := database.PrepareR5BridgeFixtureForTest(t)
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	token := hex.EncodeToString(random[:])
	h := sha256.Sum256([]byte(token))
	userName, profile, job, claimID := "bridge-"+token, "synthetic-"+token, "job-"+token, "lease-"+token
	cmd := func(name string, args ...string) ([]byte, error) {
		p := exec.CommandContext(ctx, filepath.Join(dir, name), args...)
		p.Env = append(os.Environ(), "DATABASE_URL="+dsn, "R5_BRIDGE_DRILL_DSN="+dsn, "R5_BRIDGE_DRILL_TOKEN="+token)
		return p.CombinedOutput()
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	run := func(query string, args ...any) { t.Helper(); _, err := db.ExecContext(ctx, query, args...); must(err) }
	probe := func(want bool) {
		t.Helper()
		b, err := cmd("gateway", "-rollback-schema-check")
		if !want {
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(b), "exact schema check failed") {
				t.Fatalf("unexpected denial: %s (%v)", b, err)
			}
			return
		}
		var r struct {
			Ready  bool
			Schema int
		}
		if err != nil || json.Unmarshal(b, &r) != nil || !r.Ready || r.Schema != 107 {
			t.Fatalf("unexpected bridge result %s (%v)", b, err)
		}
	}
	probe(false)
	var max int
	must(db.QueryRowContext(ctx, "SELECT max(version) FROM schema_migrations").Scan(&max))
	if max != 106 {
		t.Fatal("bridge migrated 106")
	}
	must(database.Migrate(ctx, db))
	probe(true)
	var id, miner int64
	must(db.QueryRowContext(ctx, `INSERT INTO users(username,password_hash,role) VALUES($1,'synthetic-hash','user') RETURNING id`, userName).Scan(&id))
	must(db.QueryRowContext(ctx, `INSERT INTO miners(name,script_path,process_name) VALUES($1,$1,'synthetic.exe') RETURNING id`, profile).Scan(&miner))
	run(`INSERT INTO generation_jobs(public_id,request_id,user_id,state) VALUES($1,$1,$2,'completed')`, job, id)
	forward := store.New(db)
	must(forward.CreateQuickGenerationMiningLease(ctx, domain.QuickGenerationMiningLease{ID: claimID, UserID: id, MinerID: miner, ScriptPath: profile, ProcessName: "synthetic.exe", ResumeMining: true}))
	must(forward.MarkQuickGenerationMiningLeaseReady(ctx, claimID))
	won, err := forward.ClaimMiningResumeStart(ctx, claimID)
	must(err)
	if !won {
		t.Fatal("forward synthetic claim was not persisted")
	}
	run(`CREATE TABLE r5_bridge_test_witness(nonce_hash text PRIMARY KEY,user_id bigint,profile text,job_id text,user_name text,claim_id text)`)
	run(`INSERT INTO r5_bridge_test_witness VALUES($1,$2,$3,$4,$5,$6)`, hex.EncodeToString(h[:]), id, profile, job, userName, claimID)
	// The release fence precedes any schema/traffic check. Do not waive it even
	// for a valid bridge, or allow the probe to unfence the database on its own.
	release, err := database.BeginRuntimeRelease(ctx, db, database.RuntimeReleaseRequest{OperationID: token, Token: hex.EncodeToString(h[:]), PreviousManifestHash: strings.Repeat("a", 64), CandidateManifestHash: strings.Repeat("b", 64)})
	must(err)
	defer release.Close()
	probe(false)
	quiescent, err := release.TryQuiesce(ctx)
	must(err)
	if !quiescent {
		t.Fatal("fixture did not quiesce")
	}
	must(release.Unfence(ctx))
	release.Close()
	probe(true)
	if b, err := cmd("drill-only/witness.test", "-test.run=^TestR5BridgeDataWitness$", "-test.v"); err != nil || !strings.Contains(string(b), "--- PASS: TestR5BridgeDataWitness") {
		t.Fatalf("independent bridge store: %q %v", b, err)
	}
	var address string
	must(db.QueryRowContext(ctx, `SELECT email FROM users WHERE id=$1`, id).Scan(&address))
	if address != "bridge-verified@example.invalid" {
		t.Fatal("bridge write not visible to forward store")
	}
	lease, err := forward.ActiveQuickGenerationMiningLease(ctx)
	must(err)
	if lease.ID != claimID || !lease.ResumeStartClaimed {
		t.Fatal("bridge lost pending claim")
	}
	// Only tamper with this uniquely provisioned disposable database, never a
	// supplied database or a production history. A rejected probe must not repair it.
	run(`INSERT INTO schema_migrations(version,name,checksum) VALUES(108,'test_future',$1)`, strings.Repeat("a", 64))
	probe(false)
	must(db.QueryRowContext(ctx, "SELECT max(version) FROM schema_migrations").Scan(&max))
	if max != 108 {
		t.Fatal("bridge removed future version")
	}
	run("DELETE FROM schema_migrations WHERE version=108")
	var checksum string
	must(db.QueryRowContext(ctx, "SELECT checksum FROM schema_migrations WHERE version=107").Scan(&checksum))
	run("UPDATE schema_migrations SET checksum='damaged' WHERE version=107")
	probe(false)
	var actual string
	must(db.QueryRowContext(ctx, "SELECT checksum FROM schema_migrations WHERE version=107").Scan(&actual))
	if actual != "damaged" {
		t.Fatal("bridge repaired the checksum")
	}
	run("UPDATE schema_migrations SET checksum=$1 WHERE version=107", checksum)
	run("UPDATE schema_migrations SET name='wrong' WHERE version=107")
	probe(false)
	run("UPDATE schema_migrations SET name='ordinary_mining_resume_claim' WHERE version=107")
	run("ALTER TABLE quick_generation_mining_leases ALTER COLUMN resume_start_claimed DROP DEFAULT")
	probe(false)
	run("ALTER TABLE quick_generation_mining_leases ALTER COLUMN resume_start_claimed SET DEFAULT false")
	probe(true)
}
