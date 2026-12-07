package promptassistant

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func assessmentImage(marker byte) AssessmentImage {
	return AssessmentImage{MIMEType: "image/png", Data: append([]byte("\x89PNG\r\n\x1a\n"), marker)}
}

func assessmentClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return NewClient(base, "fixture-vision")
}

func TestAssessReferencesRequestAndReviewStatus(t *testing.T) {
	ref1, ref2, candidate := assessmentImage(1), assessmentImage(2), assessmentImage(3)
	client := assessmentClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/chat" {
			t.Error("unexpected endpoint")
		}
		var request chatRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		if request.Model != "fixture-vision" || request.Stream || request.Think || request.Format != "json" || len(request.Messages) != 2 {
			t.Error("unexpected request configuration")
			return
		}
		images := request.Messages[1].Images
		if len(images) != 3 {
			t.Error("unexpected image count")
			return
		}
		for i, expected := range []AssessmentImage{ref1, ref2, candidate} {
			if images[i] != base64.StdEncoding.EncodeToString(expected.Data) {
				t.Errorf("image %d out of order", i)
			}
		}
		content := `{"similarities":["similar colors"],"differences":[],"uncertainties":["identity cannot be determined"]}`
		_ = json.NewEncoder(w).Encode(map[string]any{"done": true, "done_reason": "stop", "message": map[string]string{"content": content}})
	})
	result, err := client.AssessReferences(context.Background(), []AssessmentImage{ref1, ref2}, candidate)
	if err != nil || result.Status != "needs_review" || result.Execution != ExecutionCompleted || result.Model != "fixture-vision" || len(result.Uncertainties) != 1 {
		t.Fatalf("unexpected result: %+v, %v", result, err)
	}
}

func TestAssessReferencesBoundsBeforeDispatch(t *testing.T) {
	calls := 0
	client := assessmentClient(t, func(w http.ResponseWriter, r *http.Request) { calls++ })
	valid := assessmentImage(1)
	big := AssessmentImage{MIMEType: "image/png", Data: append(valid.Data, make([]byte, ReferenceAssessmentMaxImageBytes)...)}
	maxImage := AssessmentImage{MIMEType: "image/png", Data: append(valid.Data, make([]byte, ReferenceAssessmentMaxImageBytes-len(valid.Data))...)}
	cases := []struct {
		refs []AssessmentImage
		test AssessmentImage
	}{
		{nil, valid},
		{[]AssessmentImage{valid, valid, valid, valid, valid}, valid},
		{[]AssessmentImage{valid}, AssessmentImage{}},
		{[]AssessmentImage{valid}, AssessmentImage{MIMEType: "image/jpeg", Data: valid.Data}},
		{[]AssessmentImage{valid}, big},
		{[]AssessmentImage{maxImage, maxImage, maxImage}, valid},
	}
	for i, tc := range cases {
		result, err := client.AssessReferences(context.Background(), tc.refs, tc.test)
		if err == nil || result.Execution != ExecutionNotDispatched {
			t.Errorf("case %d accepted", i)
		}
	}
	if calls != 0 {
		t.Fatal("invalid inputs dispatched")
	}
}

func TestParseReferenceAssessmentStrict(t *testing.T) {
	valid := `{"similarities":[],"differences":[],"uncertainties":["unclear"]}`
	invalid := []string{
		`{}`, `[]`, valid + `{}`, `{"similarities":[],"similarities":[],"differences":[],"uncertainties":["x"]}`,
		`{"similarities":[],"differences":[],"uncertainties":[]}`,
		`{"similarities":[],"differences":[],"uncertainties":null}`,
		`{"similarities":[],"differences":[],"uncertainties":[" "]}`,
		`{"similarities":[],"differences":[],"uncertainties":["x"],"approved":true}`,
		`{"similarities":[],"differences":[],"uncertainties":["` + strings.Repeat("x", 501) + `"]}`,
		`{"similarities":[],"differences":[],"uncertainties":["x\n"]}`,
	}
	if _, err := parseReferenceAssessment(valid); err != nil {
		t.Fatal(err)
	}
	for i, input := range invalid {
		if _, err := parseReferenceAssessment(input); err == nil {
			t.Errorf("case %d accepted", i)
		}
	}
}

func TestAssessReferencesIncompleteAndErrors(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		execution  ExecutionOutcome
	}{
		{"unfinished", `{"done":false}`, 200, ExecutionUnconfirmed},
		{"truncated", `{"done":true,"done_reason":"length"}`, 200, ExecutionCompleted},
		{"bad content", `{"done":true,"message":{"content":"not json"}}`, 200, ExecutionCompleted},
		{"http error", `private response`, 500, ExecutionUnconfirmed},
		{"oversized", strings.Repeat("x", maxResponseBytes+1), 200, ExecutionUnconfirmed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := assessmentClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			result, err := client.AssessReferences(context.Background(), []AssessmentImage{assessmentImage(1)}, assessmentImage(2))
			if err == nil || result.Execution != tc.execution || result.Status != "" || strings.Contains(err.Error(), "private response") {
				t.Fatalf("unexpected result: %+v, %v", result, err)
			}
		})
	}
	client := assessmentClient(t, func(w http.ResponseWriter, r *http.Request) { t.Error("cancelled request dispatched") })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := client.AssessReferences(ctx, []AssessmentImage{assessmentImage(1)}, assessmentImage(2))
	if err == nil || result.Execution != ExecutionUnconfirmed {
		t.Fatalf("unexpected cancellation result: %+v, %v", result, err)
	}
}

func TestAssessReferencesDoesNotFollowRedirect(t *testing.T) {
	redirected := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected = true }))
	defer target.Close()
	client := assessmentClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	})
	result, err := client.AssessReferences(context.Background(), []AssessmentImage{assessmentImage(1)}, assessmentImage(2))
	if err == nil || result.Execution != ExecutionUnconfirmed || redirected {
		t.Fatalf("redirect was followed or treated as complete: %+v, %v", result, err)
	}
}
