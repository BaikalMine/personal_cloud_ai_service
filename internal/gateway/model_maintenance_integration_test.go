package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/security"
	"ai-access-gateway/internal/store"
	"ai-access-gateway/internal/updates"
)

func TestModelRemovalWithoutNativeAdapter(t *testing.T) {
	f := gpuDispatchFixture(t)
	ctx := context.Background()
	applyVisionWorkerTestMigration(t, f.db, "gpu_admission_durable_fence_migration.go", "gpu_admission_durable_fence")
	t.Cleanup(func() { _, _ = f.db.Exec("DROP TABLE gpu_admission_durable_fence") })
	f.app.store = store.NewWithGPUAdmissionDurableFence(f.db)
	const root = "C:/fixture-models"
	const relative = "group/old.safetensors"
	oldVersion := filepath.Join(t.TempDir(), "old.safetensors")
	otherVersion := filepath.Join(filepath.Dir(oldVersion), "new.safetensors")
	content := []byte("synthetic old model")
	hash := sha256.Sum256(content)
	digest := hex.EncodeToString(hash[:])
	for file, data := range map[string][]byte{oldVersion: content, otherVersion: []byte("synthetic new model")} {
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var queueUnavailable, busy, changed, queueBecomesBusy atomic.Bool
	var checks, deletes atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/lm/settings":
			modelJSON(w, map[string]any{"settings": map[string]string{"default_unet_root": root}})
		case "/queue":
			if queueUnavailable.Load() {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			pending := "[]"
			if busy.Load() {
				pending = "[[]]"
			}
			fmt.Fprintf(w, `{"queue_running":[],"queue_pending":%s}`, pending)
		case "/v1/model-verify":
			checks.Add(1)
			var request updates.ModelVerifyRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil ||
				request.Root != root || request.RelativePath != relative || request.SHA256 != digest {
				t.Error("incorrect verification target")
				http.Error(w, "wrong file", http.StatusBadRequest)
				return
			}
			size := len(content)
			if changed.Load() {
				size++
			}
			if queueBecomesBusy.Load() {
				busy.Store(true)
			}
			modelJSON(w, map[string]any{"protocol": 1, "state": "verified", "size_bytes": size})
		case "/api/lm/checkpoints/delete":
			var request struct {
				Path string `json:"file_path"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Path != root+"/"+relative {
				t.Error("incorrect removal target")
				http.Error(w, "wrong file", http.StatusBadRequest)
				return
			}
			if err := os.Remove(oldVersion); err != nil {
				t.Error(err)
				http.Error(w, "fixture delete failed", http.StatusInternalServerError)
				return
			}
			deletes.Add(1)
			modelJSON(w, map[string]bool{"success": true})
		default:
			t.Errorf("unexpected fixture request: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	base, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	a := f.app
	a.csrfSigner = security.NewCSRFSigner("model-removal-fixture")
	a.cfg.ComfyUIUpstream = base
	a.updates = updates.NewClient(base, strings.Repeat("k", 32))
	item, err := a.modelToken(modelLibraryToken{Scope: "item", Owner: f.user.ID, Expires: time.Now().Add(time.Hour).Unix(),
		Kind: "checkpoints", Path: root + "/" + relative, SHA256: digest, Size: int64(len(content))})
	if err != nil {
		t.Fatal(err)
	}
	call := func(action, token, confirm string, code int, message string) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(map[string]string{"token": token, "confirm": confirm})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/models/api/"+action, strings.NewReader(string(body)))
		r = r.WithContext(context.WithValue(r.Context(), userCtxKey, &User{ID: f.user.ID, Role: "admin"}))
		r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "test-session"})
		r.Header.Set("X-CSRF-Token", a.csrfSigner.Token("test-session"))
		w := httptest.NewRecorder()
		a.handleModelLibraryAPI(w, r)
		if w.Code != code || !strings.Contains(w.Body.String(), message) {
			t.Fatalf("%s: got %d %s, want %d %q", action, w.Code, w.Body.String(), code, message)
		}
		return w
	}
	w := call("delete-preview", item, "", 200, "old.safetensors")
	var quote struct{ Token string }
	if err := json.Unmarshal(w.Body.Bytes(), &quote); err != nil {
		t.Fatal(err)
	}
	busy.Store(true)
	call("delete-model", quote.Token, "old.safetensors", 409, "активные задачи")
	busy.Store(false)
	if err := a.store.EnsurePrimaryGPUResource(ctx); err != nil {
		t.Fatal(err)
	}
	resource, err := a.store.GPUResource(ctx, domain.GPUPrimaryResource)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.store.ObserveGPUResource(ctx, resource.ID, resource.Revision, "idle", "fixture", 20*time.Second); err != nil {
		t.Fatal(err)
	}
	permit := domain.GPUExecutorPermitRequest{Executor: domain.GPUExecutorComfyUI, ID: strings.Repeat("a", 32),
		InstanceID: strings.Repeat("b", 32), Token: strings.Repeat("c", 64)}
	if _, err := a.store.ReserveGPUExecutorPermit(ctx, permit); err != nil {
		t.Fatal(err)
	}
	call("delete-model", quote.Token, "old.safetensors", 409, "активные задачи")
	if err := a.store.FinishGPUExecutorPermit(ctx, permit, "not_started"); err != nil {
		t.Fatal(err)
	}
	queueUnavailable.Store(true)
	call("delete-model", quote.Token, "old.safetensors", 409, modelRemovalStateUnconfirmedMessage)
	queueUnavailable.Store(false)
	if checks.Load() != 0 || deletes.Load() != 0 {
		t.Fatal("unsafe request reached file verification or deletion")
	}
	changed.Store(true)
	call("delete-model", quote.Token, "old.safetensors", 409, "Повторная проверка")
	changed.Store(false)
	queueBecomesBusy.Store(true)
	call("delete-model", quote.Token, "old.safetensors", 409, modelRemovalBusyMessage)
	queueBecomesBusy.Store(false)
	busy.Store(false)
	call("delete-model", quote.Token, "old.safetensors", 200, `"deleted":true`)
	if deletes.Load() != 1 {
		t.Fatalf("delete calls: %d", deletes.Load())
	}
	if _, err := os.Stat(oldVersion); !os.IsNotExist(err) {
		t.Fatalf("selected fixture was not deleted: %v", err)
	}
	if _, err := os.Stat(otherVersion); err != nil {
		t.Fatalf("another version was affected: %v", err)
	}
}
