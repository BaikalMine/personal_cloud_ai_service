package store_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	contentcrypto "ai-access-gateway/internal/content"
	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/inference"
	"ai-access-gateway/internal/modelruntime"
	"ai-access-gateway/internal/promptassistant"
	"ai-access-gateway/internal/store"
)

// This runtime only speaks to an httptest server. Stopped is synthetic evidence,
// not a claim about a native process or a GPU.
type autoMockOwnedRuntime struct {
	owner       domain.GPUInferenceExecutor
	url         string
	unconfirmed bool
}

func (r *autoMockOwnedRuntime) Advance(context.Context) (domain.GPUInferenceExecutor, error) {
	return r.owner, nil
}
func (r *autoMockOwnedRuntime) Close() error { return nil }
func (r *autoMockOwnedRuntime) Execute(ctx context.Context, body []byte) (modelruntime.Result, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.url+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return modelruntime.Result{Stopped: true}, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return modelruntime.Result{Dispatched: true, Stopped: true}, err
	}
	defer resp.Body.Close()
	result, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return modelruntime.Result{Status: resp.StatusCode, Body: result, Dispatched: true, Stopped: !r.unconfirmed}, err
}

func syntheticVisionReceipt(t *testing.T, cipher *contentcrypto.Cipher, f *autoClaimFixture, prepared promptassistant.PreparedLoraVerification) []byte {
	t.Helper()
	digest := sha256.Sum256(prepared.Body)
	receipt := map[string]any{
		"version": 1, "request_sha256": hex.EncodeToString(digest[:]), "request": prepared,
		"sources": map[string]any{
			"version": 1, "verification_id": f.verificationID, "snapshot_id": f.source.SnapshotID, "snapshot_sha256": f.source.SnapshotSHA256,
			"training_public_id":f.source.TrainingID, "batch_public_id":f.source.BatchID, "model_id":f.source.ModelID, "workflow_id":f.source.WorkflowID, "family":f.source.Family,
			"generation_job_id": f.source.GenerationJobID, "media_id": f.source.MediaID,
			"references": []any{map[string]any{"asset_id": f.source.Assets[0].ID, "original_sha256": f.source.Assets[0].SHA256}},
			"output":     map[string]any{"original_sha256": f.source.MediaSHA256},
		},
	}
	plain, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(plain)
	aad := []byte(fmt.Sprintf("gateway:lora-auto-vision-inference:v1:%d:%d", f.userID, f.verificationID))
	sealed, err := cipher.EncryptBytesWithAAD(plain, aad)
	if err != nil {
		t.Fatal(err)
	}
	return sealed
}

func TestAutoVerificationExecutorMockIntegration(t *testing.T) {
	db := autoClaimDB(t)
	applyAutoFinalizationTestMigration(t, db)
	for _, tc := range []struct {
		name                  string
		tampered, unconfirmed bool
	}{{"completed", false, false}, {"tampered_receipt", true, false}, {"unconfirmed", false, true}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			f := newAutoClaimFixtureWithSubmit(t, db, false)
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != http.MethodPost || r.URL.Path != "/api/chat" {
					t.Error("unexpected request")
					http.Error(w, "fixture", 400)
					return
				}
				content := `{"description":"A visible object.","lora_description":"A stylized object.","similarities":["same outline"],"differences":[],"uncertainties":["lighting differs"]}`
				_ = json.NewEncoder(w).Encode(map[string]any{"done": true, "done_reason": "stop", "message": map[string]string{"content": content}})
			}))
			defer server.Close()
			endpoint, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			vision := promptassistant.NewClient(endpoint, "synthetic-vision")
			ref := promptassistant.AssessmentImage{MIMEType: "image/png", Data: []byte("\x89PNG\r\n\x1a\n\x01")}
			output := promptassistant.AssessmentImage{MIMEType: "image/png", Data: []byte("\x89PNG\r\n\x1a\n\x02")}
			prepared, err := vision.PrepareLoraVerification(promptassistant.LoraVerificationConcept{Type: "object", Trigger: "synthetic"}, []promptassistant.AssessmentImage{ref}, output)
			if err != nil {
				t.Fatal(err)
			}
			defer clear(prepared.Body)
			cipher, err := contentcrypto.NewCipher("synthetic-auto-executor-integration-secret")
			if err != nil {
				t.Fatal(err)
			}
			client := inference.NewClient(f.repo, cipher)
			metadata, err := client.EncryptAutoVerificationMetadata(prepared, f.userID, f.verificationID)
			if err != nil {
				t.Fatal(err)
			}
			receipt := syntheticVisionReceipt(t, cipher, f, prepared)
			work, err := f.repo.GPUWork(ctx, f.workID)
			if err != nil {
				t.Fatal(err)
			}
			job, err := client.SubmitAutoVerification(ctx, work, prepared, f.verificationID, f.userID, 0, metadata, receipt, f.source)
			if err != nil {
				t.Fatal(err)
			}
			if job.State != "queued" {
				t.Fatalf("initial state %q", job.State)
			}
			syntheticDigest := sha256.Sum256([]byte("synthetic-result"))
			syntheticHash := hex.EncodeToString(syntheticDigest[:])
			if _, err := f.repo.FinalizeAutoVerification(ctx, f.userID, f.verificationID, f.workID, work.LeaseToken, syntheticHash, syntheticHash, []byte("encrypted-fixture")); !errors.Is(err, store.ErrAutoVerificationConflict) {
				t.Fatalf("queued inference finalized: %v", err)
			}
			resource, err := f.repo.GPUResource(ctx, work.ResourceID)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.repo.ReleaseGPUWork(ctx, work.ID, work.LeaseToken, domain.GPUReleaseEvidence{Code: "executor_terminal", ResourceRevision: resource.Revision}); !errors.Is(err, store.ErrGPUWorkConflict) {
				t.Fatalf("released before completion: %v", err)
			}
			if tc.tampered {
				bad := bytes.Clone(receipt)
				bad[len(bad)-1] ^= 1
				if _, err := db.ExecContext(ctx, `UPDATE lora_auto_verification_inferences SET receipt_cipher=$2 WHERE verification_id=$1`, f.verificationID, bad); err != nil {
					t.Fatal(err)
				}
			}
			runtime := &autoMockOwnedRuntime{owner: f.executor, url: server.URL, unconfirmed: tc.unconfirmed}
			worker, err := inference.NewOwnedWorker(f.repo, cipher, runtime, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer worker.Close()
			if worked, err := worker.RunOneAutoVerification(ctx, f.workID); err != nil || !worked {
				t.Fatalf("executor worked=%v error=%v", worked, err)
			}
			saved, err := f.repo.GPUInference(ctx, f.workID)
			if err != nil {
				t.Fatal(err)
			}
			code := "executor_terminal"
			if tc.tampered {
				code = "request_not_dispatched"
			}
			if tc.unconfirmed {
				if _, err := f.repo.FinalizeAutoVerification(ctx, f.userID, f.verificationID, f.workID, work.LeaseToken, syntheticHash, syntheticHash, []byte("encrypted-fixture")); !errors.Is(err, store.ErrAutoVerificationConflict) {
					t.Fatalf("unconfirmed inference finalized: %v", err)
				}
				code = ""
			}
			wantState := "completed"
			if tc.tampered {
				wantState = "not_dispatched"
			}
			if tc.unconfirmed {
				wantState = "uncertain"
			}
			if saved.CompletionCode != code || saved.State != wantState {
				t.Fatalf("state=%q code=%q", saved.State, saved.CompletionCode)
			}
			if tc.tampered {
				if calls.Load() != 0 {
					t.Fatal("tampered receipt dispatched")
				}
			} else if !tc.unconfirmed {
				if len(saved.ResponseCipher) == 0 || bytes.Contains(saved.ResponseCipher, []byte("A visible object.")) {
					t.Fatal("response was not durably encrypted")
				}
				assessment, err := client.RecoverAutoVerification(ctx, f.userID, f.verificationID)
				if err != nil || assessment.Status != "needs_review" || assessment.Description != "A visible object." || calls.Load() != 1 {
					t.Fatalf("assessment=%+v calls=%d error=%v", assessment, calls.Load(), err)
				}
				plain, err := json.Marshal(assessment)
				if err != nil {
					t.Fatal(err)
				}
				responseSum, resultSum := sha256.Sum256(saved.ResponseCipher), sha256.Sum256(plain)
				responseHash, resultHash := hex.EncodeToString(responseSum[:]), hex.EncodeToString(resultSum[:])
				if _, err := db.ExecContext(ctx, `UPDATE gpu_work SET state='uncertain',lease_until=now()-interval '1 second' WHERE id=$1`, f.workID); err != nil {
					t.Fatal(err)
				}
				if _, err := f.repo.RecoverAutoVisionTerminalLease(ctx, f.userID+1, f.verificationID, f.workID, work.LeaseToken, responseHash, time.Minute); !errors.Is(err, store.ErrGPUWorkConflict) {
					t.Fatalf("foreign owner recovered lease: %v", err)
				}
				if _, err := db.ExecContext(ctx, `UPDATE users SET can_train_image_lora=false WHERE id=$1`, f.userID); err != nil {
					t.Fatal(err)
				}
				if _, err := f.repo.RecoverAutoVisionTerminalLease(ctx, f.userID, f.verificationID, f.workID, work.LeaseToken, responseHash, time.Minute); !errors.Is(err, store.ErrGPUWorkConflict) {
					t.Fatalf("revoked owner recovered lease: %v", err)
				}
				if _, err := db.ExecContext(ctx, `UPDATE users SET can_train_image_lora=true WHERE id=$1`, f.userID); err != nil {
					t.Fatal(err)
				}
				if _, err := f.repo.RecoverAutoVisionTerminalLease(ctx, f.userID, f.verificationID, f.workID, work.LeaseToken, syntheticHash, time.Minute); !errors.Is(err, store.ErrGPUWorkConflict) {
					t.Fatalf("wrong response recovered lease: %v", err)
				}
				if _, err := db.ExecContext(ctx, `UPDATE lora_dataset_assets SET content_hash=$2 WHERE id=$1`, f.assetID, syntheticHash); err != nil {
					t.Fatal(err)
				}
				if _, err := f.repo.RecoverAutoVisionTerminalLease(ctx, f.userID, f.verificationID, f.workID, work.LeaseToken, responseHash, time.Minute); !errors.Is(err, store.ErrGPUWorkConflict) {
					t.Fatalf("changed source recovered lease: %v", err)
				}
				if _, err := db.ExecContext(ctx, `UPDATE lora_dataset_assets SET content_hash=$2 WHERE id=$1`, f.assetID, f.source.Assets[0].SHA256); err != nil {
					t.Fatal(err)
				}
				recovered, err := f.repo.RecoverAutoVisionTerminalLease(ctx, f.userID, f.verificationID, f.workID, work.LeaseToken, responseHash, time.Minute)
				if err != nil || recovered.State != domain.GPUWorkHeld || recovered.LeaseToken != work.LeaseToken || recovered.LeaseUntil == nil || !recovered.LeaseUntil.After(time.Now()) {
					t.Fatalf("recovered=%+v error=%v", recovered, err)
				}
				sealed, err := cipher.EncryptBytesWithAAD(plain, []byte("synthetic-final-result"))
				if err != nil {
					t.Fatal(err)
				}
				if _, err = f.repo.FinalizeAutoVerification(ctx, f.userID, f.verificationID, f.workID, "wrong-lease", responseHash, resultHash, sealed); !errors.Is(err, store.ErrAutoVerificationConflict) {
					t.Fatalf("wrong lease accepted: %v", err)
				}
				var wg sync.WaitGroup
				wg.Add(2)
				type finalReply struct {
					created bool
					err     error
				}
				replies := make(chan finalReply, 2)
				for i := 0; i < 2; i++ {
					go func() {
						defer wg.Done()
						created, err := f.repo.FinalizeAutoVerification(ctx, f.userID, f.verificationID, f.workID, work.LeaseToken, responseHash, resultHash, sealed)
						replies <- finalReply{created, err}
					}()
				}
				wg.Wait()
				close(replies)
				createdCount := 0
				for reply := range replies {
					if reply.err != nil {
						t.Fatal(reply.err)
					}
					if reply.created {
						createdCount++
					}
				}
				if createdCount != 1 {
					t.Fatalf("created %d finalizations", createdCount)
				}
				if _, err := f.repo.FinalizeAutoVerification(ctx, f.userID, f.verificationID, f.workID, work.LeaseToken, responseHash, syntheticHash, sealed); !errors.Is(err, store.ErrAutoVerificationConflict) {
					t.Fatalf("changed result accepted: %v", err)
				}
				var state string
				if err := db.QueryRowContext(ctx, `SELECT state FROM lora_auto_verifications WHERE id=$1`, f.verificationID).Scan(&state); err != nil || state != "needs_review" {
					t.Fatalf("final state=%q error=%v", state, err)
				}
				final, err := f.repo.ReadAutoVerificationFinalization(ctx, f.userID, f.verificationID, f.workID, work.LeaseToken)
				if err != nil || !bytes.Equal(final.ResultCipher, sealed) {
					t.Fatal("final result not retained", err)
				}
				if _, err := f.repo.ReadAutoVerificationFinalization(ctx, f.userID, f.verificationID, f.workID, "wrong-lease"); !errors.Is(err, store.ErrAutoVerificationConflict) {
					t.Fatal("wrong lease read finalization", err)
				}
			} else if calls.Load() != 1 {
				t.Fatal("expected one mock execution")
			}
			if tc.unconfirmed {
				if _, err := db.ExecContext(ctx, `UPDATE gpu_work SET state='uncertain',lease_until=now()-interval '1 second' WHERE id=$1`, f.workID); err != nil {
					t.Fatal(err)
				}
				if _, err := f.repo.RecoverAutoVisionTerminalLease(ctx, f.userID, f.verificationID, f.workID, work.LeaseToken, syntheticHash, time.Minute); !errors.Is(err, store.ErrGPUWorkConflict) {
					t.Fatalf("uncertain lease recovered: %v", err)
				}
				if _, _, _, err := f.repo.ClaimOwnedAutoVerification(ctx, f.workID, "another-run", f.executor); !errors.Is(err, store.ErrGPUWorkConflict) || calls.Load() != 1 {
					t.Fatalf("uncertain work reclaimed: %v", err)
				}
				resource, err = f.repo.GPUResource(ctx, work.ResourceID)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = f.repo.ReleaseGPUWork(ctx, work.ID, work.LeaseToken, domain.GPUReleaseEvidence{Code: "executor_terminal", ResourceRevision: resource.Revision}); !errors.Is(err, store.ErrGPUWorkConflict) {
					t.Fatalf("unconfirmed execution released: %v", err)
				}
				return
			}
			resource, err = f.repo.GPUResource(ctx, work.ResourceID)
			if err != nil {
				t.Fatal(err)
			}
			released, err := f.repo.ReleaseGPUWork(ctx, work.ID, work.LeaseToken, domain.GPUReleaseEvidence{Code: code, ResourceRevision: resource.Revision})
			if err != nil || released.State != domain.GPUWorkReleased || released.LeaseToken != "" {
				t.Fatalf("lease state=%q error=%v", released.State, err)
			}
			if !tc.tampered {
				if _, err := f.repo.ReadAutoVerificationFinalization(ctx, f.userID, f.verificationID, f.workID, work.LeaseToken); err != nil {
					t.Fatalf("released replay failed: %v", err)
				}
			}
		})
	}
}
