package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	contentcrypto "ai-access-gateway/internal/content"
	"ai-access-gateway/internal/modelmanager"
	"ai-access-gateway/internal/security"
)

func TestCatalogUpdatesBatchAndGroupedCount(t *testing.T) {
	for _, kind := range []string{"loras", "checkpoints"} {
		t.Run(kind, func(t *testing.T) {
			var items, filtered []modelmanager.Item
			for i := int64(1); i <= 45; i++ {
				item := modelmanager.Item{Path: fmt.Sprintf("local-%d", i), Civitai: modelmanager.Version{ModelID: i}}
				items = append(items, item)
				if i == 1 || i == 25 || i == 45 {
					item.Update = true
					filtered = append(filtered, item)
				}
			}
			secondVersion := modelmanager.Item{Path: "second-version", Update: true, Civitai: items[0].Civitai}
			items = append(items, secondVersion, modelmanager.Item{Path: "unlinked"})
			filtered = append(filtered, secondVersion)
			var batches [][]int64
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch suffix := strings.TrimPrefix(r.URL.Path, "/api/lm/"+kind); {
				case suffix == "/list":
					rows := items
					if r.URL.Query().Get("update_available_only") == "true" {
						rows = filtered
					}
					p, _ := strconv.Atoi(r.URL.Query().Get("page"))
					start := (p - 1) * modelCatalogPageSize
					modelJSON(w, modelmanager.Catalog{Items: rows[start:min(len(rows), start+modelCatalogPageSize)], Total: len(rows), Page: p, Pages: (len(rows) + modelCatalogPageSize - 1) / modelCatalogPageSize})
				case suffix == "/updates/refresh":
					var in struct {
						IDs   []int64 `json:"modelIds"`
						Force bool    `json:"force"`
					}
					if err := json.NewDecoder(r.Body).Decode(&in); err != nil || !in.Force {
						t.Error("expected a forced batch")
					}
					batches = append(batches, in.IDs)
					modelJSON(w, map[string]bool{"success": true})
				case strings.HasPrefix(suffix, "/updates/status/"):
					id, _ := strconv.ParseInt(strings.TrimPrefix(suffix, "/updates/status/"), 10, 64)
					now := time.Now().Unix()
					if id == 17 {
						now -= 60
					}
					modelJSON(w, map[string]any{"success": true, "record": map[string]any{"modelId": id, "lastCheckedAt": now}})
				default:
					t.Errorf("unexpected request: %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer upstream.Close()
			base, _ := url.Parse(upstream.URL)
			cipher, _ := contentcrypto.NewCipher(strings.Repeat("s", 32))
			a := &App{cfg: Config{ComfyUIUpstream: base}, contentCipher: cipher, csrfSigner: security.NewCSRFSigner("catalog-batch-test")}
			call := func(in catalogUpdateCursor, role string, csrf bool) *httptest.ResponseRecorder {
				body, _ := json.Marshal(in)
				req := httptest.NewRequest(http.MethodPost, "/models/api/check-catalog-updates", strings.NewReader(string(body)))
				req = req.WithContext(context.WithValue(req.Context(), userCtxKey, &User{ID: 1, Role: role}))
				req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "catalog-qa"})
				if csrf {
					req.Header.Set("X-CSRF-Token", a.csrfSigner.Token("catalog-qa"))
				}
				w := httptest.NewRecorder()
				a.handleModelLibraryAPI(w, req)
				return w
			}
			in := catalogUpdateCursor{Kind: kind}
			if call(in, "user", true).Code != 403 || call(in, "admin", false).Code != 403 || len(batches) != 0 {
				t.Fatal("catalog refresh bypassed access control")
			}
			var out catalogUpdateBatch
			unconfirmed := 0
			for _, end := range []int{20, 40, 45} {
				w := call(in, "admin", true)
				out = catalogUpdateBatch{}
				if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Total != 45 || out.Processed != end || (out.Updates != nil) != (end == 45) {
					t.Fatalf("unusable progress: %d %s", w.Code, w.Body.String())
				}
				unconfirmed += out.Unconfirmed
				in.Offset, in.Revision = out.Processed, out.Revision
			}
			if unconfirmed != 1 || *out.Updates != 3 || len(batches) != 3 {
				t.Fatalf("unconfirmed=%d updates=%d batches=%v", unconfirmed, *out.Updates, batches)
			}
			got := slices.Concat(batches...)
			for i, id := range got {
				if id != int64(i+1) {
					t.Fatalf("unexpected ID sequence: %v", got)
				}
			}
			if len(got) != 45 || len(batches[0]) != 20 || len(batches[1]) != 20 || len(batches[2]) != 5 {
				t.Fatalf("wrong batch boundaries: %v", batches)
			}
			bad := catalogUpdateCursor{Kind: kind, Offset: 20, Revision: strings.Repeat("a", 64)}
			if call(bad, "admin", true).Code != 409 || len(batches) != 3 {
				t.Fatal("stale cursor reached CivitAI")
			}
			w := httptest.NewRecorder()
			a.handleGroupedModelCatalog(w, context.Background(), a.modelManager(), 1, kind, "", "", 1, true)
			var grouped struct{ Total int }
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &grouped) != nil || grouped.Total != *out.Updates {
				t.Fatalf("grouped count diverged: %d %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestCatalogUpdatesRateLimitDoesNotAdvance(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/lm/loras/list" && r.URL.Query().Get("update_available_only") == "" {
			_, _ = w.Write([]byte(`{"items":[{"file_path":"a","civitai":{"modelId":42}}],"total":1}`))
			return
		}
		if r.URL.Path != "/api/lm/loras/updates/refresh" {
			t.Errorf("rate-limited refresh reached %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)
	out, err := runCatalogUpdateBatch(t.Context(), &modelmanager.Client{Base: base}, catalogUpdateCursor{Kind: "loras"})
	if !errors.Is(err, modelmanager.ErrRateLimited) || out.Processed != 0 || out.Updates != nil {
		t.Fatalf("bad partial result: %+v, %v", out, err)
	}
}
