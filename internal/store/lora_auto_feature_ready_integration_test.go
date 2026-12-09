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
	if _, err := db.ExecContext(ctx, `CREATE TABLE schema_migrations(version integer PRIMARY KEY,name text NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	if ok, err := repo.AutoLoraFeatureSchemaReady(ctx); err != nil || ok {
		t.Fatalf("empty schema accepted: %v %v", ok, err)
	}
	// A real 106+107 pair alone cannot enable the staged feature.
	if _, err := db.ExecContext(ctx, `INSERT INTO schema_migrations VALUES(106,'character_dataset_access'),(107,'ordinary_mining_resume_claim')`); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.AutoLoraFeatureSchemaReady(ctx); err != nil || ok {
		t.Fatalf("R5/mining catalog accepted: %v %v", ok, err)
	}
	rows := []struct {
		version int
		name    string
	}{
		{104, "lora_auto_verification_progress"}, {105, "lora_auto_verification_plans"}, {125, "lora_auto_verification_inference"}, {126, "lora_private_previews"},
		{108, "lora_auto_verification_finalization"}, {109, "lora_private_approvals"}, {110, "lora_auto_vision_items"}, {111, "lora_deletion_barrier"}, {112, "lora_auto_eligible_count"},
		{113, "lora_auto_input_plan"}, {114, "lora_auto_vision_mining_pause"}, {115, "lora_auto_vision_mining_evidence"}, {116, "lora_auto_budget_reservations"}, {117, "lora_auto_vision_barrier_intent"}, {118, "lora_vision_mining_gpu_permit"}, {119, "lora_auto_budget_schedule"},
		{120, "gpu_mining_preparation"}, {121, "auto_vision_waiting_stop"}, {122, "gpu_admission_durable_fence"}, {123, "auto_vision_resume_intent"},
	}
	for _, row := range rows {
		if _, err := db.ExecContext(ctx, `INSERT INTO schema_migrations(version,name) VALUES($1,$2)`, row.version, row.name); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := repo.AutoLoraFeatureSchemaReady(ctx); err != nil || !ok {
		t.Fatalf("complete schema rejected: %v %v", ok, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM schema_migrations WHERE version=110`); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.AutoLoraFeatureSchemaReady(ctx); err != nil || ok {
		t.Fatalf("schema without planned vision items accepted: %t %v", ok, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO schema_migrations VALUES(110,'lora_auto_vision_items')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE schema_migrations SET name='unexpected' WHERE version=116`); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.AutoLoraFeatureSchemaReady(ctx); err != nil || ok {
		t.Fatalf("mismatched migration accepted: %v %v", ok, err)
	}
}
