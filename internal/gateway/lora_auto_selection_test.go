package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"ai-access-gateway/internal/promptassistant"
	"ai-access-gateway/internal/security"
	"ai-access-gateway/internal/store"
)

func TestSelectableAssessmentMustBeRealAndBound(t *testing.T) {
	source := store.LoraAutoAssessment{GenerationID: "generation-fixture-01", MediaID: 7}
	result := autoVisionFinalResult{Version: 1, Status: "needs_review", GenerationJobID: source.GenerationID, MediaID: source.MediaID, Assessment: promptassistant.LoraVerificationAssessment{Status: "needs_review", Description: "synthetic", LoraDescription: "synthetic LoRA", Uncertainties: []string{"uncertain"}}}
	if !validLoraSelectableAssessment(source, result) { t.Fatal("valid assessment rejected") }
	result.MediaID++
	if validLoraSelectableAssessment(source, result) { t.Fatal("foreign image accepted") }
	result.MediaID = source.MediaID; result.Assessment.LoraDescription = ""
	if validLoraSelectableAssessment(source, result) { t.Fatal("missing assessment accepted") }
}

func TestAutoSelectionOffByDefaultAndRejectsPublicationFields(t *testing.T) {
	app := &App{csrfSigner: security.NewCSRFSigner("synthetic-csrf-secret")}
	user := &User{ID: 1}
	request := func(values url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/lora-training/auto-select/training-fixture-01", strings.NewReader(values.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "synthetic-session"})
		r = r.WithContext(context.WithValue(r.Context(), userCtxKey, user))
		w := httptest.NewRecorder(); app.handleLoraAutoSelection(w, r); return w
	}
	values := url.Values{"csrf": {app.csrfSigner.Token("synthetic-session")}, "model": {"model"}, "result_revision": {"1"}, "result_sha256": {strings.Repeat("a", 64)}}
	if w := request(values); w.Code != http.StatusServiceUnavailable { t.Fatal("selection enabled by default", w.Code) }
	app.cfg.LoraPrivateSelectionEnabled = true
	values.Set("publish", "true")
	if w := request(values); w.Code != http.StatusBadRequest { t.Fatal("publication field accepted", w.Code) }
	values.Del("publish"); values.Set("csrf", "bad")
	if w := request(values); w.Code != http.StatusForbidden { t.Fatal("invalid CSRF accepted", w.Code) }
}
