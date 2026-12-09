package database

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"
)

func TestLoraPrivatePreviewMigrationDormant(t *testing.T) {
	if loraPrivatePreviewMigration.version != 126 || len(loraPrivatePreviewMigration.statements) != 8 {
		t.Fatal("unexpected migration definition")
	}
	for _, item := range migrationCatalog {
		if item.name == loraPrivatePreviewMigration.name || item.version == loraPrivatePreviewMigration.version {
			t.Fatal("private previews must stay dormant on the R5 candidate")
		}
	}
}

func TestLoraPrivatePreviewRetentionAndDeletionIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_LORA_PRIVATE_PREVIEW_DATABASE_URL")
	if dsn == "" {
		t.Skip("dedicated local TEST_LORA_PRIVATE_PREVIEW_DATABASE_URL not set")
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1") || !strings.HasPrefix(strings.TrimPrefix(u.Path, "/"), "test_") {
		t.Fatal("test requires a local PostgreSQL URL and a test_ database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	schema := fmt.Sprintf("lora_preview_test_%d", time.Now().UnixNano())
	quoted := pq.QuoteIdentifier(schema)
	if _, err := conn.ExecContext(ctx, `CREATE SCHEMA `+quoted); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = conn.ExecContext(context.Background(), `DROP SCHEMA `+quoted+` CASCADE`) }()
	if _, err := conn.ExecContext(ctx, `SET search_path TO `+quoted); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`CREATE TABLE users(id bigint PRIMARY KEY)`,
		`CREATE TABLE lora_training_jobs(id bigint PRIMARY KEY,user_id bigint REFERENCES users(id) ON DELETE SET NULL)`,
		`CREATE TABLE content_events(id bigint PRIMARY KEY,user_id bigint REFERENCES users(id) ON DELETE SET NULL,service text NOT NULL CONSTRAINT content_events_service_check CHECK(service IN ('comfyui','openwebui','ollama')),kind text NOT NULL CONSTRAINT content_events_kind_check CHECK(kind IN ('comfyui_prompt','openwebui_chat','prompt_assistant')),expires_at timestamptz NOT NULL)`,
		`CREATE TABLE content_media(id bigint PRIMARY KEY,event_id bigint REFERENCES content_events(id) ON DELETE CASCADE,expires_at timestamptz NOT NULL)`,
	} {
		if _, err := conn.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, statement := range loraPrivatePreviewMigration.statements {
		if _, err := conn.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	fixture := func(user, job, event, media int64) {
		t.Helper()
		for _, query := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO users(id) VALUES($1)`, []any{user}},
			{`INSERT INTO lora_training_jobs(id,user_id) VALUES($1,$2)`, []any{job, user}},
			{`INSERT INTO content_events(id,user_id,service,kind,expires_at) VALUES($1,$2,'lora_preview','lora_preview','9999-12-31')`, []any{event, user}},
			{`INSERT INTO content_media(id,event_id,expires_at) VALUES($1,$2,'9999-12-31')`, []any{media, event}},
			{`INSERT INTO lora_private_previews(training_job_id,user_id,event_id,media_id,source_batch_public_id,source_generation_public_id,source_model_id,source_sha256) VALUES($1,$2,$3,$4,'batch-fixture-0001','generation-fixture-01','model',repeat('a',64))`, []any{job, user, event, media}},
		} {
			if _, err := conn.ExecContext(ctx, query.sql, query.args...); err != nil {
				t.Fatal(err)
			}
		}
	}
	fixture(1, 11, 21, 31)
	if _, err := conn.ExecContext(ctx, `UPDATE content_media SET expires_at=now() WHERE id=31`); err == nil {
		t.Fatal("preview expiration changed")
	}
	if _, err := conn.ExecContext(ctx, `UPDATE content_events SET expires_at=now() WHERE id=21`); err == nil {
		t.Fatal("event expiration changed")
	}
	if _, err := conn.ExecContext(ctx, `DELETE FROM content_media WHERE id=31`); err == nil {
		t.Fatal("referenced preview deleted directly")
	}
	if _, err := conn.ExecContext(ctx, `DELETE FROM lora_training_jobs WHERE id=11`); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := conn.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM content_events)+(SELECT count(*) FROM content_media)+(SELECT count(*) FROM lora_private_previews)`).Scan(&count); err != nil || count != 0 {
		t.Fatal("training deletion left preview", count, err)
	}
	fixture(2, 12, 22, 32)
	if _, err := conn.ExecContext(ctx, `DELETE FROM users WHERE id=2`); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM content_events)+(SELECT count(*) FROM content_media)+(SELECT count(*) FROM lora_private_previews)`).Scan(&count); err != nil || count != 0 {
		t.Fatal("owner deletion left preview", count, err)
	}
}
