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

// The temporary schema contains only synthetic rows and never runs application migrations.
func TestPrivateReviewOwnerAndStaleSnapshotsIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_LORA_PRIVATE_REVIEW_DATABASE_URL")
	if dsn == "" {
		t.Skip("dedicated local TEST_LORA_PRIVATE_REVIEW_DATABASE_URL not set")
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1") || !strings.HasPrefix(strings.TrimPrefix(u.Path, "/"), "test_") {
		t.Fatal("test requires a local PostgreSQL URL and a test_ database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	root, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	schema := fmt.Sprintf("lora_review_test_%d", time.Now().UnixNano())
	quoted := pq.QuoteIdentifier(schema)
	if _, err := root.ExecContext(ctx, `CREATE SCHEMA `+quoted); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = root.ExecContext(context.Background(), `DROP SCHEMA `+quoted+` CASCADE`) }()
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{
		`CREATE TABLE users(id bigint PRIMARY KEY,disabled boolean NOT NULL DEFAULT false,account_expires_at timestamptz,role text,can_train_image_lora boolean,can_use_quick_generation boolean)`,
		`CREATE TABLE lora_training_jobs(id bigint PRIMARY KEY,user_id bigint,public_id text,state text)`,
		`CREATE TABLE content_events(id bigint PRIMARY KEY,user_id bigint,service text,kind text,is_sensitive boolean)`,
		`CREATE TABLE content_media(id bigint PRIMARY KEY,event_id bigint,content_hash text,media_type text,payload_cipher bytea,mime_type text,size_bytes bigint,visual_sensitivity_classified_at timestamptz)`,
		`CREATE TABLE lora_private_previews(training_job_id bigint PRIMARY KEY,user_id bigint,event_id bigint,media_id bigint,revision bigint,source_model_id text,source_batch_public_id text,source_generation_public_id text,source_sha256 text)`,
		`CREATE TABLE lora_auto_verification_model_plans(training_job_id bigint,model_id text,batch_id text,state text)`,
		`CREATE TABLE lora_auto_verifications(id bigint PRIMARY KEY,training_job_id bigint,user_id bigint,model_id text,state text,progress integer,revision bigint,result_cipher bytea)`,
		`CREATE TABLE lora_auto_verification_inferences(verification_id bigint,user_id bigint,generation_job_id text,media_sha256 text,inference_work_id text,media_id bigint)`,
		`CREATE TABLE lora_auto_verification_finalizations(verification_id bigint,inference_work_id text,result_sha256 text)`,
		`CREATE TABLE lora_private_approvals(training_job_id bigint PRIMARY KEY,user_id bigint,preview_media_id bigint,preview_revision bigint,verification_id bigint,result_revision bigint,result_sha256 text,preview_cipher_sha256 text,result_cipher_sha256 text,preview_sensitive boolean,preview_visual_pending boolean,approved_at timestamptz DEFAULT now())`,
		`INSERT INTO users VALUES(1,false,NULL,'user',true,true),(2,false,NULL,'user',true,true)`,
		`INSERT INTO lora_training_jobs VALUES(11,1,'training-fixture-01','completed')`,
		`INSERT INTO content_events VALUES(12,1,'lora_preview','lora_preview',false)`,
		`INSERT INTO content_media VALUES(13,12,'imagehash','image','preview-cipher','image/png',4,now())`,
		`INSERT INTO lora_private_previews VALUES(11,1,12,13,0,'model','batch-fixture-0001','generation-fixture-01','imagehash')`,
		`INSERT INTO lora_auto_verification_model_plans VALUES(11,'model','batch-fixture-0001','submitted')`,
		`INSERT INTO lora_auto_verifications VALUES(14,11,1,'model','needs_review',100,1,'result-cipher')`,
		`INSERT INTO lora_auto_verification_inferences VALUES(14,1,'generation-fixture-01','imagehash','work-fixture',15)`,
		`INSERT INTO lora_auto_verification_finalizations VALUES(14,'work-fixture',repeat('a',64))`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	repo := New(db)
	if _, err := repo.LoraPrivateReview(ctx, 2, "training-fixture-01"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("foreign review", err)
	}
	value, err := repo.LoraPrivateReview(ctx, 1, "training-fixture-01")
	if err != nil || value.Approved {
		t.Fatal(value, err)
	}
	if err := repo.ApproveLoraPrivateReview(ctx, 1, "training-fixture-01", value); err != nil {
		t.Fatal(err)
	}
	if err := repo.ApproveLoraPrivateReview(ctx, 1, "training-fixture-01", value); err != nil {
		t.Fatal("retry", err)
	}
	approved, err := repo.LoraPrivateReview(ctx, 1, "training-fixture-01")
	if err != nil || !approved.Approved {
		t.Fatal(approved, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE lora_private_previews SET revision=revision+1 WHERE training_job_id=11`); err != nil {
		t.Fatal(err)
	}
	if err := repo.ApproveLoraPrivateReview(ctx, 1, "training-fixture-01", value); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("stale approval", err)
	}
	changed, err := repo.LoraPrivateReview(ctx, 1, "training-fixture-01")
	if err != nil || changed.Approved {
		t.Fatal("stale approval visible", changed, err)
	}
	if err := repo.ApproveLoraPrivateReview(ctx, 1, "training-fixture-01", changed); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE content_media SET payload_cipher='different' WHERE id=13`); err != nil {
		t.Fatal(err)
	}
	changed, err = repo.LoraPrivateReview(ctx, 1, "training-fixture-01")
	if err != nil || changed.Approved {
		t.Fatal("changed preview approved", changed, err)
	}
}
