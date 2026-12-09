package gateway

import (
	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/security"
	"ai-access-gateway/internal/store"
	"context"
	"database/sql"
	"database/sql/driver"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestComparisonPreviewOwnerAndCSRF(t *testing.T) {
	var args []driver.NamedValue
	var query string
	db := sql.OpenDB(&versionsConnector{driver: &versionsSQLDriver{calls: &args, query: &query}})
	defer db.Close()
	a := &App{store: store.New(db), csrfSigner: security.NewCSRFSigner("preview-test")}
	for _, tc := range []struct {
		user *User
		csrf string
		want int
	}{
		{nil, "", 401}, {&User{ID: 1}, "", 403}, {&User{ID: 41, Role: "admin"}, "invalid", 403}, {&User{ID: 41, Role: "admin"}, a.csrfSigner.Token("fixture"), 404},
	} {
		v := url.Values{"csrf": {tc.csrf}, "version_id": {"step2", "step4"}, "weight": {"1"}, "prompt": {"sample"}, "seed": {"0"}}
		r := httptest.NewRequest(http.MethodPost, loraComparisonPreviewPrefix+"source", strings.NewReader(v.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if tc.user != nil {
			r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "fixture"})
			r = r.WithContext(context.WithValue(r.Context(), userCtxKey, tc.user))
		}
		w := httptest.NewRecorder()
		a.publicMux().ServeHTTP(w, r)
		if w.Code != tc.want || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("status=%d want=%d", w.Code, tc.want)
		}
		if tc.want != 404 && len(args) != 0 {
			t.Fatal("inventory read before authorization")
		}
	}
	if !strings.Contains(query, "public_id=$1 AND user_id=$2") || len(args) != 2 || args[1].Value != int64(41) {
		t.Fatal("lookup was not owner bound")
	}
}

func TestComparisonPreviewVerifiedOnly(t *testing.T) {
	v := url.Values{"csrf": {"token"}, "weight": {"1"}, "prompt": {" test "}, "seed": {"10"}, "version_id": {"step2", "step4"}}
	plan, err := comparisonPreviewInput(v)
	if err != nil || plan.Cases[0].Prompt != "test" {
		t.Fatal(plan, err)
	}
	v.Set("path", "local")
	if _, err := comparisonPreviewInput(v); err == nil {
		t.Fatal("extra field accepted")
	}
	inv := checkpointVersionsResponse{}
	for i, h := range []string{"a", "b"} {
		inv.Versions = append(inv.Versions, checkpointVersion{Step: 2 + i*2, State: "verified", LoraFileIdentity: domain.LoraFileIdentity{Name: "file.safetensors", Bytes: 8, SHA256: strings.Repeat(h, 64)}})
	}
	if !previewVersionsVerified(plan.VersionIDs, inv) {
		t.Fatal("verified pair rejected")
	}
	for _, s := range []string{"missing", "changed", "unavailable"} {
		inv.Versions[1].State = s
		if previewVersionsVerified(plan.VersionIDs, inv) {
			t.Fatal(s)
		}
	}
	inv.Versions[1].State = "verified"
	inv.Versions[1].SHA256 = inv.Versions[0].SHA256
	if previewVersionsVerified(plan.VersionIDs, inv) || previewVersionsVerified(plan.VersionIDs, checkpointVersionsResponse{}) {
		t.Fatal("duplicate/empty inventory accepted")
	}
}
