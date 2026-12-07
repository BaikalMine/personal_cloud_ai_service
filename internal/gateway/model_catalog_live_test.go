package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	contentcrypto "ai-access-gateway/internal/content"
	"ai-access-gateway/internal/security"
)

// Opt-in benchmark against an existing LoRA Manager. It refreshes metadata,
// but does not install, delete, or load model weights.
func TestCatalogUpdatesLive(t *testing.T) {
	raw := os.Getenv("GATEWAY_CATALOG_QA_UPSTREAM")
	if raw == "" {
		t.Skip("requires an opt-in LoRA Manager endpoint")
	}
	upstream, err := url.Parse(raw)
	if err != nil || upstream.Host == "" || (upstream.Scheme != "http" && upstream.Scheme != "https") {
		t.Fatal("invalid QA endpoint")
	}
	cipher, err := contentcrypto.NewCipher(strings.Repeat("q", 32))
	if err != nil {
		t.Fatal(err)
	}
	a := &App{cfg: Config{ComfyUIUpstream: upstream, ComfyUIUpstreamAuthHeader: os.Getenv("GATEWAY_CATALOG_QA_AUTH")}, contentCipher: cipher, csrfSigner: security.NewCSRFSigner("catalog-live-qa")}
	call := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req = req.WithContext(context.WithValue(req.Context(), userCtxKey, &User{ID: 1, Role: "admin"}))
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "catalog-live-test"})
		req.Header.Set("X-CSRF-Token", a.csrfSigner.Token("catalog-live-test"))
		w := httptest.NewRecorder()
		a.handleModelLibraryAPI(w, req)
		return w
	}
	for _, kind := range []string{"loras", "checkpoints"} {
		t.Run(kind, func(t *testing.T) {
			started := time.Now()
			in := catalogUpdateCursor{Kind: kind}
			totalBatches, unconfirmed := 0, 0
			var out catalogUpdateBatch
			for range modelCatalogMaxPages * 2 {
				body, _ := json.Marshal(in)
				start := time.Now()
				w := call(http.MethodPost, "/models/api/check-catalog-updates", string(body))
				out = catalogUpdateBatch{}
				if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
					t.Fatalf("batch at offset %d failed in %s: %d %s", in.Offset, time.Since(start).Round(time.Millisecond), w.Code, w.Body.String())
				}
				totalBatches++
				unconfirmed += out.Unconfirmed
				t.Logf("batch %d: %d/%d, unconfirmed=%d, elapsed=%s", totalBatches, out.Processed, out.Total, out.Unconfirmed, time.Since(start).Round(time.Millisecond))
				if out.Updates != nil {
					break
				}
				in.Offset, in.Revision = out.Processed, out.Revision
			}
			if out.Updates == nil || out.Total == 0 || out.Processed != out.Total {
				t.Fatalf("full catalog was not checked: %+v", out)
			}
			elapsed := time.Since(started)
			visible := 0
			for page := 1; page <= modelCatalogMaxPages; page++ {
				q := url.Values{"kind": {kind}, "grouped": {"true"}, "updates": {"true"}, "page": {strconv.Itoa(page)}}
				w := call(http.MethodGet, "/models/api/catalog?"+q.Encode(), "")
				var grouped struct {
					Total int
					Pages int
					Items []json.RawMessage
				}
				if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &grouped) != nil || grouped.Total != *out.Updates {
					t.Fatalf("filtered list differs from counter %d (HTTP %d, total %d)", *out.Updates, w.Code, grouped.Total)
				}
				visible += len(grouped.Items)
				if grouped.Pages <= page {
					break
				}
			}
			t.Logf("full catalog: confirmed=%d/%d, unconfirmed=%d, updates=%d, listed=%d, batches=%d, elapsed=%s", out.Total-unconfirmed, out.Total, unconfirmed, *out.Updates, visible, totalBatches, elapsed.Round(time.Millisecond))
			if visible != *out.Updates {
				t.Fatal("filtered cards differ from counter")
			}
		})
	}
}
