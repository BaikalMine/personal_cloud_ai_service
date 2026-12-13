package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	contentcrypto "ai-access-gateway/internal/content"
	"ai-access-gateway/internal/security"
	"ai-access-gateway/internal/store"
	"ai-access-gateway/internal/updates"
)

func modelRemovalPreviewStore(t *testing.T) *store.Store {
	t.Helper()
	db, err := sql.Open("postgres", "")
	if err != nil {
		t.Fatal(err)
	}
	// Preview only writes best-effort telemetry; never connect to a real DB.
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return store.New(db)
}

func TestModelRemovalPreviewAndConfirmation(t *testing.T) {
	var calls, verifies atomic.Int32
	var queueUnavailable, queueBusy atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/api/lm/settings":
			json.NewEncoder(w).Encode(map[string]any{"settings": map[string]string{"default_lora_root": "C:/models/loras"}})
		case "/queue":
			switch {
			case queueUnavailable.Load():
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
			case queueBusy.Load():
				_, _ = w.Write([]byte(`{"queue_running":[],"queue_pending":[[]]}`))
			default:
				_, _ = w.Write([]byte(`{"queue_running":[],"queue_pending":[]}`))
			}
		case "/v1/model-verify":
			verifies.Add(1)
			var in updates.ModelVerifyRequest
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				t.Error(err)
			}
			if in.Root != "C:/models/loras" || in.RelativePath != "family/old.safetensors" || in.SHA256 != strings.Repeat("a", 64) {
				t.Error("wrong verification target")
			}
			json.NewEncoder(w).Encode(map[string]any{"protocol": 1, "state": "verified", "size_bytes": 16})
		default:
			t.Errorf("unexpected mutation: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)
	cipher, _ := contentcrypto.NewCipher(strings.Repeat("s", 32))
	app := &App{cfg: Config{ComfyUIUpstream: base}, contentCipher: cipher, csrfSigner: security.NewCSRFSigner("test-removal"), updates: updates.NewClient(base, strings.Repeat("k", 32))}
	item := modelLibraryToken{Scope: "item", Owner: 1, Expires: time.Now().Add(time.Hour).Unix(), Kind: "loras", Path: "C:/models/loras/family/old.safetensors", SHA256: strings.Repeat("a", 64), Size: 16}
	token, _ := app.modelToken(item)
	request := func(action, token, confirm string) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"token": token, "confirm": confirm})
		r := httptest.NewRequest("POST", "/models/api/"+action, strings.NewReader(string(body)))
		r = r.WithContext(context.WithValue(r.Context(), userCtxKey, &User{ID: 1, Role: "admin"}))
		r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "test-session"})
		r.Header.Set("X-CSRF-Token", app.csrfSigner.Token("test-session"))
		w := httptest.NewRecorder()
		app.handleModelLibraryAPI(w, r)
		return w
	}
	w := request("delete-preview", token, "")
	if w.Code != 409 || calls.Load() != 0 {
		t.Fatalf("preview without store reached ComfyUI: %d: %s", w.Code, w.Body.String())
	}
	app.store = modelRemovalPreviewStore(t)
	queueUnavailable.Store(true)
	if w = request("delete-preview", token, ""); w.Code != 409 || !strings.Contains(w.Body.String(), modelRemovalStateUnconfirmedMessage) {
		t.Fatalf("unconfirmed queue granted preview: %d: %s", w.Code, w.Body.String())
	}
	queueUnavailable.Store(false)
	queueBusy.Store(true)
	if w = request("delete-preview", token, ""); w.Code != 409 || !strings.Contains(w.Body.String(), modelRemovalBusyMessage) {
		t.Fatalf("busy queue granted preview: %d: %s", w.Code, w.Body.String())
	}
	queueBusy.Store(false)
	w = request("delete-preview", token, "")
	if w.Code != 200 {
		t.Fatalf("preview %d: %s", w.Code, w.Body.String())
	}
	var quote struct {
		Token    string `json:"token"`
		Filename string `json:"filename"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &quote); err != nil {
		t.Fatal(err)
	}
	if quote.Filename != "old.safetensors" || verifies.Load() != 0 {
		t.Fatal("invalid preview")
	}
	signed, err := app.readModelToken(quote.Token, "delete-lora", 1)
	if err != nil || signed.SHA256 != item.SHA256 || signed.Size != 16 || signed.Expires > time.Now().Add(121*time.Second).Unix() {
		t.Fatal("invalid deletion snapshot", err)
	}
	before := calls.Load()
	if w = request("delete-lora", token, quote.Filename); w.Code != 400 || calls.Load() != before {
		t.Fatal("item token authorized deletion")
	}
	if w = request("delete-lora", quote.Token, "other.safetensors"); w.Code != 400 {
		t.Fatal("wrong filename accepted")
	}
	app.cfg.RestoreDrillMode = true
	if w = request("delete-lora", quote.Token, quote.Filename); w.Code != 409 {
		t.Fatal("deletion allowed in restore drill mode")
	}
	app.cfg.RestoreDrillMode = false
	item.Path = "C:/models/loras/../other.safetensors"
	token, _ = app.modelToken(item)
	before = verifies.Load()
	if w = request("delete-preview", token, ""); w.Code != 409 || verifies.Load() != before {
		t.Fatal("traversal reached verifier")
	}
}

func TestModelRemovalPreviewUsesMatchingModelRoot(t *testing.T) {
	for _, tc := range []struct{ root, file string }{
		{"C:/models/checkpoints", "C:/models/checkpoints/SDXL/a.safetensors"},
		{"C:/models/diffusion_models", "C:/models/diffusion_models/MiniMax/a.safetensors"},
	} {
		t.Run(tc.root, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/lm/settings":
					json.NewEncoder(w).Encode(map[string]any{"settings": map[string]string{"default_checkpoint_root": "C:/models/checkpoints", "default_unet_root": "C:/models/diffusion_models"}})
				case "/queue":
					_, _ = w.Write([]byte(`{"queue_running":[],"queue_pending":[]}`))
				case "/v1/model-verify":
					var in updates.ModelVerifyRequest
					if json.NewDecoder(r.Body).Decode(&in) != nil || in.Root != tc.root || !strings.HasSuffix(in.RelativePath, "/a.safetensors") {
						t.Errorf("wrong verification target: %+v", in)
					}
					json.NewEncoder(w).Encode(map[string]any{"protocol": 1, "state": "verified", "size_bytes": 16})
				default:
					t.Errorf("unexpected mutation %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer upstream.Close()
			base, _ := url.Parse(upstream.URL)
			cipher, _ := contentcrypto.NewCipher(strings.Repeat("s", 32))
			app := &App{cfg: Config{ComfyUIUpstream: base}, store: modelRemovalPreviewStore(t), contentCipher: cipher, csrfSigner: security.NewCSRFSigner("test-removal"), updates: updates.NewClient(base, strings.Repeat("k", 32))}
			token, _ := app.modelToken(modelLibraryToken{Scope: "item", Owner: 1, Expires: time.Now().Add(time.Hour).Unix(), Kind: "checkpoints", Path: tc.file, SHA256: strings.Repeat("a", 64), Size: 16})
			body, _ := json.Marshal(map[string]string{"token": token})
			r := httptest.NewRequest("POST", "/models/api/delete-preview", strings.NewReader(string(body)))
			r = r.WithContext(context.WithValue(r.Context(), userCtxKey, &User{ID: 1, Role: "admin"}))
			r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "test-session"})
			r.Header.Set("X-CSRF-Token", app.csrfSigner.Token("test-session"))
			w := httptest.NewRecorder()
			app.handleModelLibraryAPI(w, r)
			if w.Code != http.StatusOK {
				t.Fatalf("preview failed: %d %s", w.Code, w.Body.String())
			}
			var quote struct {
				RelativePath string `json:"relative_path"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &quote); err != nil || !strings.HasSuffix(quote.RelativePath, "/a.safetensors") {
				t.Fatalf("wrong preview path: %+v, %v", quote, err)
			}
		})
	}
}
