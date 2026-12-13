package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"ai-access-gateway/internal/database"
	"github.com/lib/pq"
)

func TestAutoLoraFeatureSchemaReadyIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_LORA_FEATURE_READY_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable TEST_LORA_FEATURE_READY_DATABASE_URL not set")
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" && u.Hostname() != "::1") || !strings.HasPrefix(strings.TrimPrefix(u.Path, "/"), "test_") {
		t.Fatal("dedicated local test database required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	root, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	schema := fmt.Sprintf("lora_feature_ready_%d", time.Now().UnixNano())
	quoted := pq.QuoteIdentifier(schema)
	if _, err := root.ExecContext(ctx, `CREATE SCHEMA `+quoted); err != nil {
		t.Fatal(err)
	}
	defer root.ExecContext(context.Background(), `DROP SCHEMA `+quoted+` CASCADE`)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	check := func(want bool) {
		t.Helper()
		for _, ready := range []func(context.Context) (bool, error){repo.AutoLoraFeatureSchemaReady, repo.AutoVisionSchemaReady} {
			if ok, err := ready(ctx); err != nil || ok != want {
				t.Fatalf("schema readiness = %v, want %v: %v", ok, want, err)
			}
		}
	}
	check(true)
	if _, err := db.ExecContext(ctx, "CREATE TABLE saved_history AS TABLE schema_migrations"); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`UPDATE schema_migrations SET name='lora_auto_verification_inference' WHERE version=106`,
		`UPDATE schema_migrations SET checksum=repeat('0',64) WHERE version=107`,
		`DELETE FROM schema_migrations WHERE version=111`,
		`DELETE FROM schema_migrations WHERE version=125`,
	} {
		if _, err := db.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
		check(false)
		if _, err := db.ExecContext(ctx, "TRUNCATE schema_migrations; INSERT INTO schema_migrations TABLE saved_history"); err != nil {
			t.Fatal(err)
		}
		check(true)
	}
}
