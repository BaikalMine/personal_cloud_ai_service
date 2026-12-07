package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAutoFluxRetryRequiresOptInAndOwner(t *testing.T) {
	app := &App{}
	request := func(user *User) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/lora-training/auto-retry/synthetic-job-0001", strings.NewReader("model=synthetic"))
		if user != nil { r = r.WithContext(context.WithValue(r.Context(), userCtxKey, user)) }
		w := httptest.NewRecorder(); app.handleAutoFluxRetry(w,r); return w
	}
	if w := request(nil); w.Code != http.StatusUnauthorized { t.Fatal(w.Code) }
	if w := request(&User{ID:1}); w.Code != http.StatusServiceUnavailable { t.Fatal("retry available with worker disabled", w.Code) }
}
