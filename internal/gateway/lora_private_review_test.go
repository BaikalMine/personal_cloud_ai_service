package gateway

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"ai-access-gateway/internal/store"
)

func TestPrivateReviewSyntheticHTTP(t *testing.T) {
	job := "training-fixture-01"
	path := "/api/lora-training/private-review/" + job
	digest := strings.Repeat("a", 64)
	approved := 0
	saved := 0
	sensitive := false
	ops := privateReviewOps{
		load: func(_ context.Context, userID int64, trainingID string) (privateReviewLoaded, error) {
			if userID != 1 || trainingID != job {
				return privateReviewLoaded{}, sql.ErrNoRows
			}
			return privateReviewLoaded{View: privateReviewView{PreviewRevision: 2, ResultRevision: 3, ResultSHA256: digest}, Binding: store.LoraPrivateReview{UserID: 1, PreviewRevision: 2, ResultRevision: 3, ResultSHA256: digest}, Preview: loraPrivatePreviewView{Data: []byte("synthetic image"), MIMEType: "image/png", Sensitive: sensitive}}, nil
		},
		approve: func(_ context.Context, userID int64, _ string, _ store.LoraPrivateReview) error {
			if userID != 1 {
				t.Fatal("foreign approval")
			}
			approved++
			return nil
		},
		saveDescription: func(_ context.Context, userID int64, _ string, binding store.LoraPrivateReview, description string) (int64, error) {
			if userID != 1 || binding.PreviewRevision != 2 || description != "Synthetic draft" { t.Fatal("invalid draft binding") }
			saved++
			return 3, nil
		},
		csrf: func(r *http.Request) bool { return r.ParseForm() == nil && r.PostForm.Get("csrf") == "fixture" },
	}
	request := func(method, target string, userID int64, values url.Values) *httptest.ResponseRecorder {
		var body *strings.Reader
		if values == nil {
			body = strings.NewReader("")
		} else {
			body = strings.NewReader(values.Encode())
		}
		r := httptest.NewRequest(method, target, body)
		if method == http.MethodPost {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		w := httptest.NewRecorder()
		serveLoraPrivateReview(w, r, userID, ops)
		return w
	}
	if w := request(http.MethodGet, path, 2, nil); w.Code != http.StatusNotFound {
		t.Fatal("foreign read", w.Code)
	}
	if w := request(http.MethodGet, path, 1, nil); w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := request(http.MethodGet, path+"/preview", 1, nil); w.Code != http.StatusOK || w.Body.String() != "synthetic image" {
		t.Fatal(w.Code, w.Body.String())
	}
	values := url.Values{"csrf": {"fixture"}, "preview_revision": {"2"}, "result_revision": {"3"}, "result_sha256": {digest}}
	bad := url.Values{"csrf": {"bad"}, "preview_revision": {"2"}, "result_revision": {"3"}, "result_sha256": {digest}}
	if w := request(http.MethodPost, path+"/approve", 1, bad); w.Code != http.StatusForbidden {
		t.Fatal("csrf", w.Code)
	}
	values.Set("publish", "true")
	if w := request(http.MethodPost, path+"/approve", 1, values); w.Code != http.StatusBadRequest || approved != 0 {
		t.Fatal("publication parameter accepted", w.Code)
	}
	values.Del("publish")
	values.Set("preview_revision", "1")
	if w := request(http.MethodPost, path+"/approve", 1, values); w.Code != http.StatusConflict || approved != 0 {
		t.Fatal("stale approval", w.Code)
	}
	values.Set("preview_revision", "2")
	draft := url.Values{"csrf": {"fixture"}, "preview_revision": {"2"}, "result_revision": {"3"}, "result_sha256": {digest}, "description": {"Synthetic draft"}}
	if w := request(http.MethodPost, path+"/description", 2, draft); w.Code != http.StatusNotFound || saved != 0 { t.Fatal("foreign draft", w.Code) }
	draft.Set("csrf", "bad")
	if w := request(http.MethodPost, path+"/description", 1, draft); w.Code != http.StatusForbidden || saved != 0 { t.Fatal("draft csrf", w.Code) }
	draft.Set("csrf", "fixture"); draft.Set("preview_revision", "1")
	if w := request(http.MethodPost, path+"/description", 1, draft); w.Code != http.StatusConflict || saved != 0 { t.Fatal("stale draft", w.Code) }
	draft.Set("preview_revision", "2"); draft.Set("publish", "true")
	if w := request(http.MethodPost, path+"/description", 1, draft); w.Code != http.StatusBadRequest || saved != 0 { t.Fatal("draft publication", w.Code) }
	draft.Del("publish")
	if w := request(http.MethodPost, path+"/description", 1, draft); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"preview_revision":3`) || saved != 1 { t.Fatal("draft save", w.Code, w.Body.String()) }
	sensitive = true
	if w := request(http.MethodGet, path+"/preview", 1, nil); w.Code != http.StatusForbidden {
		t.Fatal("sensitive preview exposed", w.Code)
	}
	if w := request(http.MethodPost, path+"/approve", 1, values); w.Code != http.StatusForbidden || approved != 0 {
		t.Fatal("unseen preview approved", w.Code)
	}
	sensitive = false
	if w := request(http.MethodPost, path+"/approve", 1, values); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"visibility":"private"`) || approved != 1 {
		t.Fatal(w.Code, w.Body.String(), approved)
	}
}

func TestPrivateReviewRequiresMatchingSavedImage(t *testing.T) {
	binding := store.LoraPrivateReview{GenerationID: "generation-01", SourceMediaID: 10, PreviewMediaID: 20, PreviewRevision: 3, SourceSHA256: "fixture", PreviewCipher: []byte("cipher"), PreviewMIME: "image/png", PreviewSize: 4}
	result := autoVisionFinalResult{GenerationJobID: "generation-01", MediaID: 10}
	preview := loraPrivatePreviewView{MediaID: 20, Revision: 3, SourceSHA256: "fixture", MediaCipherSHA256: autoHash(binding.PreviewCipher), MIMEType: "image/png", Data: []byte("data")}
	if !privateReviewMatches(binding, result, preview) {
		t.Fatal("matching result rejected")
	}
	preview.SourceSHA256 = "other"
	if privateReviewMatches(binding, result, preview) {
		t.Fatal("different image accepted")
	}
	preview.SourceSHA256 = "fixture"
	result.MediaID = 11
	if privateReviewMatches(binding, result, preview) {
		t.Fatal("different result accepted")
	}
	result.MediaID = 10
	preview.Revision++
	if privateReviewMatches(binding, result, preview) {
		t.Fatal("stale preview accepted")
	}
}

func TestPrivateReviewHandlerRequiresSession(t *testing.T) {
	w := httptest.NewRecorder()
	(&App{}).handleLoraPrivateReview(w, httptest.NewRequest(http.MethodGet, "/api/lora-training/private-review/training-fixture-01", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatal(w.Code)
	}
}

func TestPrivateReviewHandlerDisabledByDefault(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/lora-training/private-review/training-fixture-01", nil)
	r = r.WithContext(context.WithValue(r.Context(), userCtxKey, &User{ID: 1}))
	(&App{}).handleLoraPrivateReview(w, r)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatal(w.Code)
	}
}
