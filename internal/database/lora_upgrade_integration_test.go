package database

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPublishedMigrationPrefix106(t *testing.T) {
	// SHA-256 of the deployed version:name:checksum lines, joined with LF.
	var lines []string
	for _, m := range ReleaseMigrations() {
		if m.Version <= 106 {
			lines = append(lines, fmt.Sprintf("%d:%s:%s", m.Version, m.Name, m.Checksum))
		}
	}
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	if fmt.Sprintf("%x", sum) != "a1a2816c3ebf8b230e80d56db339755595d6520a44a2c9370d4cc38f3bcf3827" {
		t.Fatalf("published history changed: %x", sum)
	}
}

func TestLoraUpgradeFrom106(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	db, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	resetMigrationIntegrationSchema(t, ctx, db)
	defer resetMigrationIntegrationSchema(t, ctx, db)
	if err := applyMigrationsThroughForTest(ctx, db, 106); err != nil {
		t.Fatal(err)
	}
	exec := func(q string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`WITH u AS (INSERT INTO users(username,password_hash,role)
		VALUES('migration106','test','user') RETURNING id)
		INSERT INTO character_dataset_access(user_id,granted) SELECT id,true FROM u`)
	exec(`CREATE TABLE prefix106 AS SELECT * FROM schema_migrations`)
	for _, tc := range []struct{ edit, want string }{
		{`UPDATE schema_migrations SET name='lora_auto_verification_inference' WHERE version=106`, "name mismatch"},
		{`DELETE FROM schema_migrations WHERE version=105`, "non-contiguous"},
		{`UPDATE schema_migrations SET checksum='invalid' WHERE version=106`, "checksum mismatch"},
	} {
		exec(tc.edit)
		if err := Migrate(ctx, db); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("expected %q, got %v", tc.want, err)
		}
		exec(`TRUNCATE schema_migrations; INSERT INTO schema_migrations SELECT * FROM prefix106`)
	}
	exec(`CREATE TABLE lora_training_mining_stops(id int)`)
	if err := Migrate(ctx, db); err == nil || !strings.Contains(err.Error(), "apply migration 125") {
		t.Fatalf("expected failure at migration 125, got %v", err)
	}
	var ok bool
	if err := db.QueryRowContext(ctx, `SELECT max(version)=106 AND count(*)=106 AND
		to_regclass('lora_auto_verification_inferences') IS NULL FROM schema_migrations`).Scan(&ok); err != nil || !ok {
		t.Fatalf("partial migration persisted: %v", err)
	}
	exec(`DROP TABLE lora_training_mining_stops`)
	for i := 0; i < 2; i++ {
		if err := Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
		if err := RequireCurrentSchema(ctx, db); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRowContext(ctx, `SELECT NOT EXISTS(TABLE prefix106 EXCEPT TABLE schema_migrations)
			AND EXISTS(SELECT FROM character_dataset_access a JOIN users u ON a.user_id=u.id WHERE u.username='migration106' AND a.granted)`).Scan(&ok); err != nil || !ok {
			t.Fatalf("published rows or grants changed: %v", err)
		}
	}
}
