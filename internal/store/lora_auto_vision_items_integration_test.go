package store_test

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"ai-access-gateway/internal/store"
)

// Uses the existing disposable TEST_AUTO_VERIFICATION_DATABASE_URL fixture.
// Migration 110 is applied directly and is not registered in the catalog.
func TestAutoVisionSetMultipleResultsIntegration(t *testing.T) {
	db := autoClaimDB(t)
	var exists bool
	if err := db.QueryRow(`SELECT to_regclass('public.lora_auto_vision_sets') IS NOT NULL`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "database", "lora_auto_vision_items_migration.go"), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		var statements []string
		ast.Inspect(file, func(node ast.Node) bool {
			kv, ok := node.(*ast.KeyValueExpr)
			if !ok {
				return true
			}
			key, ok := kv.Key.(*ast.Ident)
			if !ok || key.Name != "statements" {
				return true
			}
			list, ok := kv.Value.(*ast.CompositeLit)
			if !ok {
				t.Fatal("missing statements")
			}
			for _, item := range list.Elts {
				literal, ok := item.(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING {
					t.Fatal("unexpected statement")
				}
				value, err := strconv.Unquote(literal.Value)
				if err != nil {
					t.Fatal(err)
				}
				statements = append(statements, value)
			}
			return false
		})
		if len(statements) != 3 {
			t.Fatalf("unexpected migration: %d statements", len(statements))
		}
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		for _, statement := range statements {
			if _, err := tx.Exec(statement); err != nil {
				t.Fatal(err)
			}
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	f := newAutoClaimFixtureWithSubmit(t, db, false)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	var batchID int64
	var batchPublic string
	if err := db.QueryRow(`SELECT b.id,b.public_id FROM generation_batches b JOIN lora_verifications v ON v.batch_id=b.id JOIN lora_auto_verifications av ON av.training_job_id=v.training_job_id WHERE av.id=$1`, f.verificationID).Scan(&batchID, &batchPublic); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE generation_jobs SET batch_position=2 WHERE public_id=$1`, f.generationID)
	exec(`UPDATE lora_verification_members SET position=2 WHERE batch_id=$1 AND job_public_id=$2`, batchID, f.generationID)
	exec(`UPDATE generation_batches SET total_count=3 WHERE id=$1`, batchID)
	exec(`UPDATE lora_auto_verification_model_plans SET image_count=3 WHERE batch_id=$1`, batchPublic)
	baselineID, secondID := f.generationID+"-base", f.generationID+"-second"
	var baseline, second, eventID, mediaID int64
	if err := db.QueryRow(`INSERT INTO generation_jobs(public_id,user_id,request_id,batch_id,batch_position,state) VALUES($1,$2,$3,$4,1,'completed') RETURNING id`, baselineID, f.userID, baselineID, batchID).Scan(&baseline); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`INSERT INTO generation_jobs(public_id,user_id,request_id,batch_id,batch_position,state) VALUES($1,$2,$3,$4,3,'completed') RETURNING id`, secondID, f.userID, secondID, batchID).Scan(&second); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO lora_verification_members(batch_id,position,job_id,job_public_id,case_index,variant_index,seed,weight) VALUES($1,1,$2,$3,0,0,42,'0'),($1,3,$4,$5,0,2,42,'1')`, batchID, baseline, baselineID, second, secondID)
	if err := db.QueryRow(`INSERT INTO content_events(user_id,service,kind,prompt_cipher,response_cipher,metadata_cipher,generation_job_id) VALUES($1,'comfyui','comfyui_prompt',$2,$2,$2,$3) RETURNING id`, f.userID, []byte("synthetic"), second).Scan(&eventID); err != nil {
		t.Fatal(err)
	}
	secondHash := strings.Repeat("b", 64)
	if err := db.QueryRow(`INSERT INTO content_media(event_id,media_type,mime_type,original_name,payload_cipher,size_bytes,content_hash) VALUES($1,'image','image/png','second.png',$2,1,$3) RETURNING id`, eventID, []byte("synthetic"), secondHash).Scan(&mediaID); err != nil {
		t.Fatal(err)
	}
	spec := store.AutoVisionSetSpec{VerificationID: f.verificationID, UserID: f.userID, BatchPublicID: batchPublic, SnapshotID: f.snapshotID, SnapshotSHA256: f.source.SnapshotSHA256, Assets: f.source.Assets,
		Items: []store.AutoVisionItemSpec{{ID: f.workID + "-item-one", Position: 2, GenerationJobID: f.generationID, MediaID: f.mediaID, MediaSHA256: f.source.MediaSHA256}, {ID: f.workID + "-item-two", Position: 3, GenerationJobID: secondID, MediaID: mediaID, MediaSHA256: secondHash}}}
	created, err := f.repo.PrepareAutoVisionSet(ctx, spec)
	if err != nil || !created {
		t.Fatalf("create=%v error=%v", created, err)
	}
	created, err = f.repo.PrepareAutoVisionSet(ctx, spec)
	if err != nil || created {
		t.Fatalf("replay=%v error=%v", created, err)
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM lora_auto_vision_items WHERE verification_id=$1 AND state='prepared'`, f.verificationID).Scan(&count); err != nil || count != 2 {
		t.Fatalf("items=%d error=%v", count, err)
	}
	missing := spec
	missing.Items = append([]store.AutoVisionItemSpec(nil), spec.Items[:1]...)
	if _, err := f.repo.PrepareAutoVisionSet(ctx, missing); !errors.Is(err, store.ErrAutoVerificationConflict) {
		t.Fatalf("incomplete set accepted: %v", err)
	}
	foreign := spec
	foreign.UserID++
	if _, err := f.repo.PrepareAutoVisionSet(ctx, foreign); !errors.Is(err, store.ErrAutoVerificationConflict) {
		t.Fatalf("foreign set accepted: %v", err)
	}
	exec(`DELETE FROM content_media WHERE id=$1`, mediaID)
	if _, err := f.repo.PrepareAutoVisionSet(ctx, spec); !errors.Is(err, store.ErrGPUWorkConflict) {
		t.Fatalf("removed output accepted: %v", err)
	}
}
