package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"ai-access-gateway/internal/security"
)

func runAutoFluxScheduledFailureTest(t *testing.T, ctx context.Context, f *dispatchFixture, jobID string, trainingID int64, failedModel string, checkUploads func()) {
	t.Helper()
	a := f.app
	var failed, exhausted, reserved int
	if err := f.db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE state='failed'),count(*) FILTER (WHERE state='budget_exhausted'),count(*) FILTER (WHERE state='reserved') FROM lora_auto_budget_schedule WHERE training_job_id=$1`, trainingID).Scan(&failed, &exhausted, &reserved); err != nil || failed != 1 || exhausted != 5 || reserved != 2 {
		t.Fatal("scheduled outcomes", failed, exhausted, reserved, err)
	}
	checkUploads()
	if err := a.orchestrateAutoVerificationSnapshot(ctx, f.user.ID, jobID); err != nil {
		t.Fatal("other models blocked", err)
	}
	var batches int
	if err := f.db.QueryRowContext(ctx, `SELECT count(*) FROM generation_batches WHERE user_id=$1`, f.user.ID).Scan(&batches); err != nil || batches != 2 {
		t.Fatal("other model batches", batches, err)
	}
	a.cfg.LoraAutoBatchWorkerEnabled = true // Isolated test App only.
	a.csrfSigner = security.NewCSRFSigner("synthetic-schedule-csrf-secret")
	values := url.Values{"csrf": {a.csrfSigner.Token("synthetic-session")}, "model": {failedModel}}
	request := func(user *User, method, path string, values url.Values) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(values.Encode()))
		r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "synthetic-session"})
		if method == http.MethodPost {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		r = r.WithContext(context.WithValue(r.Context(), userCtxKey, user))
		w := httptest.NewRecorder()
		mux := http.NewServeMux()
		a.registerLoraTrainingRoutes(mux)
		mux.ServeHTTP(w, r)
		return w
	}
	if w := request(&f.user, http.MethodGet, "/api/lora-training/auto-results/"+jobID, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"can_retry":true`) || !strings.Contains(w.Body.String(), `"budget_exhausted":5`) {
		t.Fatal("honest results", w.Code, w.Body.String())
	}
	var otherID int64
	if err := f.db.QueryRowContext(ctx, `INSERT INTO users(username,password_hash,role) VALUES('synthetic-schedule-other','disabled','user') RETURNING id`).Scan(&otherID); err != nil {
		t.Fatal(err)
	}
	other, err := a.store.UserByID(ctx, otherID)
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/lora-training/auto-retry/" + jobID
	if w := request(&other, http.MethodPost, path, values); w.Code != http.StatusNotFound {
		t.Fatal("foreign retry", w.Code, w.Body.String())
	}
	bad := url.Values{"csrf": {"wrong"}, "model": {failedModel}}
	if w := request(&f.user, http.MethodPost, path, bad); w.Code != http.StatusForbidden {
		t.Fatal("retry CSRF", w.Code)
	}
	if _, err := f.db.ExecContext(ctx, `DROP TRIGGER synthetic_auto_input_failure ON comfy_input_assets`); err != nil {
		t.Fatal(err)
	}
	if w := request(&f.user, http.MethodPost, path, values); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"accepted":true`) {
		t.Fatal("owner retry", w.Code, w.Body.String())
	}
	if w := request(&f.user, http.MethodPost, path, values); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"already_requested":true`) {
		t.Fatal("retry replay", w.Code, w.Body.String())
	}
	if err := a.planAutoVerification(ctx, f.user.ID, jobID); err != nil {
		t.Fatal("retry planning", err)
	}
	if err := a.orchestrateAutoVerificationSnapshot(ctx, f.user.ID, jobID); err != nil {
		t.Fatal("retry batch", err)
	}
	if err := f.db.QueryRowContext(ctx, `SELECT count(*) FROM generation_batches WHERE user_id=$1`, f.user.ID).Scan(&batches); err != nil || batches != 3 {
		t.Fatal("batch coverage", batches, err)
	}
	if err := f.db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE state='failed'),count(*) FILTER (WHERE state='budget_exhausted'),count(*) FILTER (WHERE state='reserved') FROM lora_auto_budget_schedule WHERE training_job_id=$1`, trainingID).Scan(&failed, &exhausted, &reserved); err != nil || failed != 0 || exhausted != 5 || reserved != 3 {
		t.Fatal("retry changed budget", failed, exhausted, reserved, err)
	}
}
