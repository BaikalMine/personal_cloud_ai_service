package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"
)

func TestAutoBatchWorkerDiscoversOnlyNewOptInsIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_LORA_AUTO_BATCH_WORKER_DATABASE_URL")
	if dsn == "" {
		t.Skip("dedicated local TEST_LORA_AUTO_BATCH_WORKER_DATABASE_URL not set")
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1") || !strings.HasPrefix(strings.TrimPrefix(u.Path, "/"), "test_") {
		t.Fatal("test requires local PostgreSQL and a test_ database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	root, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	schema := fmt.Sprintf("lora_batch_worker_test_%d", time.Now().UnixNano())
	quoted := pq.QuoteIdentifier(schema)
	if _, err := root.ExecContext(ctx, `CREATE SCHEMA `+quoted); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = root.ExecContext(context.Background(), `DROP SCHEMA `+quoted+` CASCADE`) }()
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{
		`CREATE TABLE lora_training_jobs(id bigint PRIMARY KEY,user_id bigint,public_id text,state text,created_at timestamptz NOT NULL DEFAULT now())`,
		`CREATE TABLE lora_auto_verification_plans(training_job_id bigint,user_id bigint,created_at timestamptz NOT NULL DEFAULT now(),catalog_sha256 text,catalog_count integer,eligible_count integer)`,
		`CREATE TABLE lora_auto_verification_model_plans(training_job_id bigint,state text)`,
		`INSERT INTO lora_training_jobs VALUES(1,1,'legacy-without-plan','completed',now())`,
		`INSERT INTO lora_training_jobs VALUES(2,1,'attached-after-training','completed',now()-interval '1 day')`,
		`INSERT INTO lora_auto_verification_plans(training_job_id,user_id,created_at) VALUES(2,1,now())`,
		`INSERT INTO lora_training_jobs VALUES(3,1,'active-training-01','running',now())`,
		`INSERT INTO lora_auto_verification_plans(training_job_id,user_id,created_at) SELECT id,user_id,created_at FROM lora_training_jobs WHERE id=3`,
		`INSERT INTO lora_training_jobs VALUES(4,2,'wrong-owner-job-01','completed',now())`,
		`INSERT INTO lora_auto_verification_plans(training_job_id,user_id,created_at) SELECT id,1,created_at FROM lora_training_jobs WHERE id=4`,
		`INSERT INTO lora_training_jobs VALUES(5,1,'new-optin-job-0001','completed',now())`,
		`INSERT INTO lora_auto_verification_plans(training_job_id,user_id,created_at) SELECT id,user_id,created_at FROM lora_training_jobs WHERE id=5`,
		`INSERT INTO lora_training_jobs VALUES(6,2,'new-optin-job-0002','completed',now())`,
		`INSERT INTO lora_auto_verification_plans(training_job_id,user_id,created_at) SELECT id,user_id,created_at FROM lora_training_jobs WHERE id=6`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	repo := New(db)
	first, err := repo.NextLoraAutoBatchCandidate(ctx, 0)
	if err != nil || first.TrainingID != 5 || first.UserID != 1 {
		t.Fatal(first, err)
	}
	second, err := repo.NextLoraAutoBatchCandidate(ctx, first.TrainingID)
	if err != nil || second.TrainingID != 6 || second.UserID != 2 {
		t.Fatal(second, err)
	}
	if _, err := repo.NextLoraAutoBatchCandidate(ctx, second.TrainingID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE lora_auto_verification_plans SET catalog_sha256='frozen',catalog_count=3,eligible_count=1 WHERE training_job_id=5`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO lora_auto_verification_model_plans VALUES(5,'submitted')`); err != nil {
		t.Fatal(err)
	}
	if next, err := repo.NextLoraAutoBatchCandidate(ctx, 0); err != nil || next.TrainingID != 6 {
		t.Fatal("finished plan reselected", next, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE lora_auto_verification_model_plans SET state='unknown' WHERE training_job_id=5`); err != nil {
		t.Fatal(err)
	}
	if next, err := repo.NextLoraAutoBatchCandidate(ctx, 0); err != nil || next.TrainingID != 5 {
		t.Fatal("unknown not recovered", next, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE lora_auto_verification_model_plans SET state='skipped' WHERE training_job_id=5`); err != nil {
		t.Fatal(err)
	}
	if next, err := New(db).NextLoraAutoBatchCandidate(ctx, 0); err != nil || next.TrainingID != 6 {
		t.Fatal("skipped eligible plan reselected after restart", next, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE lora_auto_verification_plans SET catalog_count=3,eligible_count=NULL WHERE training_job_id=5`); err != nil {
		t.Fatal(err)
	}
	if next, err := New(db).NextLoraAutoBatchCandidate(ctx, 0); err != nil || next.TrainingID != 5 {
		t.Fatal("legacy catalog must be recovered", next, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE lora_auto_verification_plans SET eligible_count=0 WHERE training_job_id=5`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM lora_auto_verification_model_plans WHERE training_job_id=5`); err != nil {
		t.Fatal(err)
	}
	if next, err := New(db).NextLoraAutoBatchCandidate(ctx, 0); err != nil || next.TrainingID != 6 {
		t.Fatal("all skipped catalog reselected", next, err)
	}
}
