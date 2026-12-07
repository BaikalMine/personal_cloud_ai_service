package gateway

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

	"ai-access-gateway/internal/store"
	"github.com/lib/pq"
)

func TestAutoBatchWorkerRestartDoesNotResubmitUnknownIntegration(t *testing.T) {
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
	schema := fmt.Sprintf("lora_worker_restart_%d", time.Now().UnixNano())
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
		`CREATE TABLE lora_auto_verification_plans(training_job_id bigint PRIMARY KEY,user_id bigint,created_at timestamptz,catalog_sha256 text,catalog_count integer,eligible_count integer)`,
		`CREATE TABLE lora_auto_verification_model_plans(training_job_id bigint PRIMARY KEY,state text)`,
		`INSERT INTO lora_training_jobs VALUES(1,1,'training-fixture-01','completed',now())`,
		`INSERT INTO lora_auto_verification_plans(training_job_id,user_id,created_at) SELECT id,user_id,created_at FROM lora_training_jobs WHERE id=1`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	repo := store.New(db)
	submits := 0
	ops := autoBatchWorkerOps{
		next:     repo.NextLoraAutoBatchCandidate,
		validate: func(context.Context, store.LoraAutoBatchCandidate) error { return nil },
		plan: func(ctx context.Context, c store.LoraAutoBatchCandidate) error {
			if _, err := db.ExecContext(ctx, `UPDATE lora_auto_verification_plans SET catalog_sha256='fixture',catalog_count=3,eligible_count=1 WHERE training_job_id=$1`, c.TrainingID); err != nil {
				return err
			}
			_, err := db.ExecContext(ctx, `INSERT INTO lora_auto_verification_model_plans(training_job_id,state) VALUES($1,'prepared') ON CONFLICT DO NOTHING`, c.TrainingID)
			return err
		},
		orchestrate: func(ctx context.Context, c store.LoraAutoBatchCandidate) error {
			var state string
			if err := db.QueryRowContext(ctx, `SELECT state FROM lora_auto_verification_model_plans WHERE training_job_id=$1`, c.TrainingID).Scan(&state); err != nil {
				return err
			}
			return runAutoBatch(ctx, state, "batch-fixture-0001", autoBatchOperations{
				lookup: func(context.Context) (string, error) { return "", sql.ErrNoRows },
				begin: func(ctx context.Context) (bool, error) {
					var id int64
					err := db.QueryRowContext(ctx, `UPDATE lora_auto_verification_model_plans SET state='unknown' WHERE training_job_id=$1 AND state='prepared' RETURNING training_job_id`, c.TrainingID).Scan(&id)
					if errors.Is(err, sql.ErrNoRows) {
						return false, nil
					}
					return err == nil, err
				},
				submit:    func(context.Context) (string, error) { submits++; return "", errors.New("synthetic response lost") },
				reconcile: func(context.Context) (bool, error) { return false, nil },
			})
		},
	}
	cursor := int64(0)
	if _, err := runAutoBatchWorkerCycle(ctx, &cursor, ops); !errors.Is(err, errAutoBatchWorkerSubmit) || submits != 1 {
		t.Fatal(err, submits)
	}
	cursor = 0 // Simulate a fresh worker process.
	if _, err := runAutoBatchWorkerCycle(ctx, &cursor, ops); !errors.Is(err, errAutoBatchWorkerSubmit) || submits != 1 {
		t.Fatal("unknown was resubmitted", err, submits)
	}
	var state string
	if err := db.QueryRowContext(ctx, `SELECT state FROM lora_auto_verification_model_plans WHERE training_job_id=1`).Scan(&state); err != nil || state != "unknown" {
		t.Fatal(state, err)
	}
}
