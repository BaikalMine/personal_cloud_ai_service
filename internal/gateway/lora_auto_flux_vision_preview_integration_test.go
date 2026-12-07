package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/inference"
	"ai-access-gateway/internal/promptassistant"
	"ai-access-gateway/internal/security"
)

// Continues the actual Flux planner/batch fixture with a mock generation
// service and an owned mock vision executor; no GPU process is started.
func runAutoFluxVisionPreview(t *testing.T, ctx context.Context, f *dispatchFixture, jobID string, trainingID int64, modelID string, output []byte) {
	t.Helper()
	a := f.app
	exec := func(query string, args ...any) { t.Helper(); if _, err := f.db.ExecContext(ctx, query, args...); err != nil { t.Fatal(err) } }
	for i := 0; i < 20; i++ {
		if _, err := a.dispatchGenerationJobs(ctx); err != nil { t.Fatal("mock generation dispatch", err) }
		if _, err := a.refreshTrackedGenerationStatuses(ctx); err != nil { t.Fatal("mock generation recovery", err) }
		var completed int
		if err := f.db.QueryRowContext(ctx, `SELECT count(*) FROM generation_jobs WHERE user_id=$1 AND state='completed'`, f.user.ID).Scan(&completed); err != nil { t.Fatal(err) }
		if completed == 2 { break }
		if i == 19 { t.Fatal("generation did not complete", completed) }
	}
	var pairs int
	if err := f.db.QueryRowContext(ctx, `SELECT count(*) FROM lora_verifications v WHERE v.training_job_id=$1 AND v.family='flux2-klein' AND v.model_id=$2 AND (SELECT count(*) FROM lora_verification_members m JOIN generation_jobs j ON j.id=m.job_id WHERE m.batch_id=v.batch_id AND j.state='completed' AND ((m.variant_index=0 AND m.weight='0') OR (m.variant_index=1 AND m.weight='1'))) = 2`, trainingID, modelID).Scan(&pairs); err != nil || pairs != 1 { t.Fatal("Flux pair", pairs, err) }
	var calls atomic.Int32
	vision := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/healthz" { _ = json.NewEncoder(w).Encode(map[string]any{"service":"inference-worker", "protocol":2, "ready":true, "owned":true, "ollama_admission":true, "auto_vision":true}); return }
		if r.Method != http.MethodPost || r.URL.Path != "/api/chat" { http.Error(w, "unexpected request", 400); return }
		calls.Add(1)
		content := `{"description":"Synthetic Flux image.","lora_description":"A synthetic Flux concept.","similarities":["similar outline"],"differences":[],"uncertainties":["synthetic fixture"]}`
		_ = json.NewEncoder(w).Encode(map[string]any{"done":true,"done_reason":"stop","message":map[string]string{"content":content}})
	}))
	defer vision.Close()
	endpoint, _ := url.Parse(vision.URL)
	a.cfg.InferenceWorkerURL = endpoint
	a.promptAssistant = promptassistant.NewClient(endpoint, "synthetic-vision")
	// These guards are enabled only on this isolated App and mock runtime.
	a.cfg.LoraAutoVisionGPUEnabled, a.cfg.LoraAutoVisionWorkerEnabled, a.cfg.ComfyGPUGuardRequired, a.cfg.OllamaGPUGuardRequired, a.cfg.MiningFencedCommands = true, true, true, true, true
	a.gpuCoordinator = &gpuCoordinator{app:a}
	exec(`INSERT INTO gpu_resources(id) VALUES($1) ON CONFLICT(id) DO NOTHING`, domain.GPUPrimaryResource)
	candidate, err := a.store.NextAutoVisionCandidate(ctx, 0, "")
	if err != nil || candidate.ModelID != modelID { t.Fatal("Flux vision candidate", candidate, err) }
	verification, _, err := a.store.CreateAutoVerification(ctx, f.user.ID, jobID, modelID, candidate.PlanSHA256)
	if err != nil { t.Fatal(err) }
	workID, lease := autoVisionWorkID(f.user.ID, verification.ID), "synthetic-flux-lease"
	exec(`INSERT INTO gpu_work(id,resource_id,kind,job_key,user_id,state,phase,lease_token,lease_until) VALUES($1,$2,'lora_auto_verification',$3,$4,'held','reserved',$5,now()+interval '5 minutes')`, workID, domain.GPUPrimaryResource, fmt.Sprintf("lora-auto-verification:%d", verification.ID), f.user.ID, lease)
	a.loraAutoVisionCursor = autoVisionCursor{}
	if n, err := a.refreshAutoVisionWorker(ctx); n != 1 || err != nil { t.Fatal("vision submit", n, err) }
	ownerID := sha256.Sum256([]byte("synthetic-flux-owner:"+workID))
	ownerToken := sha256.Sum256([]byte("synthetic-flux-token:"+workID))
	owner := domain.GPUInferenceExecutor{ID:hex.EncodeToString(ownerID[:]), Token:hex.EncodeToString(ownerToken[:]), Generation:1}
	worker, err := inference.NewOwnedWorker(a.store, a.contentCipher, &visionTestRuntime{owner:owner, endpoint:vision.URL}, t.TempDir())
	if err != nil { t.Fatal(err) }
	run, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- worker.RunAutoVisionLoop(run) }()
	_, body, waitErr := inference.NewClient(a.store, a.contentCipher).Wait(ctx, workID, lease)
	clear(body); stop(); loopErr := <-done; worker.Close()
	if waitErr != nil || !errors.Is(loopErr, context.Canceled) { t.Fatal("mock vision executor", waitErr, loopErr) }
	a.loraAutoVisionCursor = autoVisionCursor{}
	if n, err := a.refreshAutoVisionWorker(ctx); n != 1 || err != nil { t.Fatal("vision finalization", n, err) }
	if calls.Load() != 1 { t.Fatal("vision calls", calls.Load()) }
	final, err := a.store.ReadAutoVerificationFinalization(ctx, f.user.ID, verification.ID, workID, lease)
	if err != nil { t.Fatal(err) }
	result, err := a.decodeAutoVisionFinal(f.user.ID, verification.ID, workID, final)
	if err != nil || result.Assessment.Description != "Synthetic Flux image." || result.Assessment.LoraDescription != "A synthetic Flux concept." { t.Fatal("finalized result", result, err) }
	if bytes.Contains(final.ResultCipher, []byte("Synthetic Flux")) { t.Fatal("plaintext final assessment") }
	var bound int
	if err := f.db.QueryRowContext(ctx, `SELECT count(*) FROM lora_verifications v JOIN lora_verification_members m ON m.batch_id=v.batch_id JOIN generation_jobs g ON g.id=m.job_id JOIN content_events e ON e.generation_job_id=g.id JOIN content_media media ON media.event_id=e.id WHERE v.training_job_id=$1 AND v.family='flux2-klein' AND v.model_id=$2 AND m.variant_index=1 AND g.public_id=$3 AND media.id=$4 AND e.user_id=$5`, trainingID, modelID, result.GenerationJobID, result.MediaID, f.user.ID).Scan(&bound); err != nil || bound != 1 { t.Fatal("final result binding", bound, err) }
	if _, err := a.finalizeAutoVision(ctx, f.user.ID, verification.ID, workID, lease); err != nil { t.Fatal("finalization replay", err) }
	work, err := a.store.GPUWork(ctx, workID)
	if err != nil || work.State != domain.GPUWorkReleased || work.LeaseToken != "" { t.Fatal("vision lease not released", work.State, err) }
	// The fixture explicitly classifies its synthetic output as non-sensitive.
	exec(`UPDATE content_media SET visual_sensitivity_classified_at=now() WHERE id=$1`, result.MediaID)
	var revision int64
	if err := f.db.QueryRowContext(ctx, `SELECT revision FROM lora_auto_verifications WHERE id=$1 AND state='needs_review'`, verification.ID).Scan(&revision); err != nil { t.Fatal(err) }
	var count int
	if err := f.db.QueryRowContext(ctx, `SELECT count(*) FROM lora_private_previews`).Scan(&count); err != nil || count != 0 { t.Fatal("preview created without selection", count, err) }
	var otherID int64
	if err := f.db.QueryRowContext(ctx, `INSERT INTO users(username,password_hash,role) VALUES('synthetic-flux-other','disabled','user') RETURNING id`).Scan(&otherID); err != nil { t.Fatal(err) }
	other, err := a.store.UserByID(ctx, otherID); if err != nil { t.Fatal(err) }
	a.csrfSigner = security.NewCSRFSigner("synthetic-flux-csrf-secret")
	values := url.Values{"csrf":{a.csrfSigner.Token("synthetic-session")}, "model":{modelID}, "result_revision":{strconv.FormatInt(revision,10)}, "result_sha256":{final.ResultSHA256}}
	request := func(user *User, method, path string, values url.Values) *httptest.ResponseRecorder {
		t.Helper(); r := httptest.NewRequest(method,path,strings.NewReader(values.Encode())); r.AddCookie(&http.Cookie{Name:sessionCookieName,Value:"synthetic-session"})
		if method == http.MethodPost { r.Header.Set("Content-Type","application/x-www-form-urlencoded") }
		r = r.WithContext(context.WithValue(r.Context(),userCtxKey,user)); w := httptest.NewRecorder(); mux := http.NewServeMux(); a.registerLoraTrainingRoutes(mux); mux.ServeHTTP(w,r); return w
	}
	selectPath := "/api/lora-training/auto-select/"+jobID
	if w := request(&f.user,http.MethodPost,selectPath,values); w.Code != http.StatusServiceUnavailable { t.Fatal("selection enabled by default", w.Code) }
	a.cfg.LoraPrivateSelectionEnabled = true // Test-local App only.
	if w := request(&other,http.MethodPost,selectPath,values); w.Code != http.StatusNotFound { t.Fatal("foreign selection", w.Code, w.Body.String()) }
	if w := request(&f.user,http.MethodPost,selectPath,values); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"created":true`) { t.Fatal("owner selection", w.Code, w.Body.String()) }
	if w := request(&f.user,http.MethodPost,selectPath,values); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"created":false`) { t.Fatal("selection retry", w.Code, w.Body.String()) }
	preview, err := a.store.LoraPrivatePreview(ctx, f.user.ID, jobID)
	if err != nil || preview.Media.ID == result.MediaID || bytes.Equal(preview.Media.PayloadCipher, output) { t.Fatal("encrypted durable copy", preview.Media.ID, err) }
	if _, err := a.store.LoraPrivatePreview(ctx, otherID, jobID); !errors.Is(err, sql.ErrNoRows) { t.Fatal("foreign preview", err) }
	description, err := a.contentCipher.DecryptBytesWithAAD(preview.DescriptionCipher,loraPrivateDescriptionAAD(f.user.ID,jobID))
	if err != nil || string(description) != "A synthetic Flux concept." { t.Fatal("private description", err) }; clear(description)
	// Expire only the synthetic generation result; the private copy must survive.
	exec(`UPDATE content_media SET expires_at=now()-interval '1 minute' WHERE id=$1`, result.MediaID)
	exec(`UPDATE content_events SET expires_at=now()-interval '1 minute' WHERE id=(SELECT event_id FROM content_media WHERE id=$1)`, result.MediaID)
	if _, err := a.store.DeleteExpiredMedia(ctx); err != nil { t.Fatal(err) }
	if _, err := a.store.DeleteExpiredContent(ctx); err != nil { t.Fatal(err) }
	previewPath := "/api/lora-training/private-review/"+jobID+"/preview"
	if w := request(&f.user,http.MethodGet,previewPath,nil); w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(),output) { t.Fatal("retained owner preview", w.Code) }
	if w := request(&other,http.MethodGet,previewPath,nil); w.Code != http.StatusNotFound { t.Fatal("foreign retained preview", w.Code) }
	if w := request(&f.user,http.MethodPost,selectPath,values); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"created":false`) { t.Fatal("retry after retention", w.Code, w.Body.String()) }
}
