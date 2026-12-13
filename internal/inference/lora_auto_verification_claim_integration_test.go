package inference

import (
	"context"
	"strings"
	"testing"

	"ai-access-gateway/internal/store"
)

// TEST_DATABASE_URL must point to a disposable database; newFixture truncates
// its inference and user data. No model endpoint or worker is started.
func TestAutoVerificationClaimFailsClosed(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.submit(t)
	if _, err := f.db.ExecContext(ctx, `UPDATE gpu_work SET kind=$2 WHERE id=$1`, f.work.ID, store.AutoVerificationGPUKind); err != nil {
		t.Fatal(err)
	}
	job, err := f.store.ClaimGPUInference(ctx, "fixture-run-token")
	if err != nil || job.ID != "" {
		t.Fatalf("generic polling claimed auto verification: %+v %v", job, err)
	}
	saved, err := f.store.GPUInference(ctx, f.work.ID)
	if err != nil || saved.State != "queued" || saved.CompletionCode != "" {
		t.Fatalf("generic polling changed auto verification: %+v %v", saved, err)
	}
	if _, err := f.db.ExecContext(ctx, `INSERT INTO gpu_resources(id) VALUES('synthetic-generic-resource')`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(ctx, `INSERT INTO gpu_work(id,resource_id,kind,job_key,user_id,state,phase,lease_token,lease_until,external_id) VALUES('synthetic-generic','synthetic-generic-resource','prompt_assistant','synthetic-generic-key',$1,'held','dispatching','synthetic-lease',now()+interval '1 minute','inference/synthetic-generic')`, *f.work.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(ctx, `INSERT INTO gpu_inference_requests(id,lease_token,request_hash,request_cipher,timeout_ms) VALUES('synthetic-generic','synthetic-lease',$1,$2,60000)`, strings.Repeat("a", 64), []byte("synthetic")); err != nil {
		t.Fatal(err)
	}
	job, err = f.store.ClaimGPUInference(ctx, "second-fixture-run")
	if err != nil || job.ID != "synthetic-generic" || job.State != "running" {
		t.Fatalf("ordinary work starved: %+v %v", job, err)
	}
	saved, err = f.store.GPUInference(ctx, f.work.ID)
	if err != nil || saved.State != "queued" {
		t.Fatalf("auto request was modified: %+v %v", saved, err)
	}
}
