package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ai-access-gateway/internal/promptassistant"
)

const testCorpus = "../../internal/promptassistant/testdata/visual-v1"

func mockReport(t *testing.T) (*promptassistant.VisualEvaluationSuite, promptassistant.VisualEvaluationReport) {
	t.Helper()
	suite, err := promptassistant.LoadVisualEvaluation(testCorpus)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Format json.RawMessage `json:"format"`
			Messages []struct {
				Content string            `json:"content"`
				Images  []json.RawMessage `json:"images"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			http.Error(w, "bad fixture request", 400)
			return
		}
		if len(request.Messages) < 2 {
			t.Error("missing visual evaluation messages")
			http.Error(w, "bad fixture request", http.StatusBadRequest)
			return
		}
		var metadata struct {
			Trigger string `json:"trigger_word"`
		}
		_ = json.Unmarshal([]byte(request.Messages[1].Content), &metadata)
		var output any
		if metadata.Trigger != "" {
			output = map[string]string{"caption": metadata.Trigger + ", alpha beta gamma."}
		} else {
			// Use the transport contract, not the wording of the system prompt.
			var refs any
			if string(request.Format) == `"json"` {
				pictures := make([]map[string]string, len(request.Messages[1].Images))
				for i := range pictures {
					pictures[i] = map[string]string{"id": fmt.Sprintf("Picture %d", i+1), "summary": "alpha beta gamma", "use": "Follow the declared reference role."}
				}
				refs = pictures
			} else {
				var schema struct {
					Properties struct {
						References struct {
							Required []string `json:"required"`
						} `json:"references"`
					} `json:"properties"`
				}
				if err := json.Unmarshal(request.Format, &schema); err != nil || len(schema.Properties.References.Required) == 0 {
					t.Error("missing structured reference contract")
					http.Error(w, "bad reference schema", http.StatusBadRequest)
					return
				}
				keyed := make(map[string]map[string]string)
				for _, id := range schema.Properties.References.Required {
					keyed[id] = map[string]string{"summary": "alpha beta gamma", "use": "Follow the declared reference role."}
				}
				refs = keyed
			}
			output = map[string]any{"prompt": "alpha beta gamma", "references": refs}
		}
		content, _ := json.Marshal(output)
		_ = json.NewEncoder(w).Encode(map[string]any{"done": true, "message": map[string]string{"role": "assistant", "content": string(content)}})
	}))
	defer server.Close()
	base, _ := url.Parse(server.URL)
	report := promptassistant.RunVisualEvaluation(context.Background(), promptassistant.NewClient(base, "TEST-MOCK-NOT-A-MODEL"), suite, "TEST-MOCK-NOT-A-MODEL", "test-only", false, nil)
	if err := promptassistant.ValidateVisualReport(suite, report); err != nil {
		t.Fatal(err)
	}
	return suite, report
}

func fakeReview(t *testing.T, suite *promptassistant.VisualEvaluationSuite, report promptassistant.VisualEvaluationReport) promptassistant.VisualReview {
	t.Helper()
	review, err := promptassistant.NewVisualReview(suite, report)
	if err != nil {
		t.Fatal(err)
	}
	var manifest promptassistant.VisualEvaluationManifest
	if err := readJSON(filepath.Join(testCorpus, "manifest.json"), &manifest); err != nil {
		t.Fatal(err)
	}
	now := report.GeneratedAt.Add(time.Second)
	review.Status, review.Reviewer, review.ReviewedAt = "complete", "TEST FIXTURE ONLY", &now
	review.AnnotationsApproved, review.AnnotationNote = true, "Not a real approval; test data only."
	review.ModelDigest, review.ModelDigestEvidence = strings.Repeat("b", 64), "Fabricated test digest; no real model request."
	for i := range review.Cases {
		row := &review.Cases[i]
		row.Status, row.ClaimsComplete = "reviewed", true
		for j := range row.Criteria {
			row.Criteria[j].Verdict, row.Criteria[j].Note = "met", "Synthetic test evidence."
		}
		if len(manifest.Cases[i].References) > 0 {
			row.Claims = []promptassistant.VisualClaimReview{{Source: "output", Excerpt: "alpha", AssetID: manifest.Cases[i].References[0].AssetID, Verdict: "supported", Note: "Synthetic test claim; not image-quality evidence."}}
		}
	}
	return review
}

func saveTestJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOfflineTemplateValidationAndComparisonWorkflow(t *testing.T) {
	suite, baseline := mockReport(t)
	directory := t.TempDir()
	baselinePath, baselineReviewPath := filepath.Join(directory, "baseline.json"), filepath.Join(directory, "baseline-review.json")
	reportPath, reviewPath := filepath.Join(directory, "candidate.json"), filepath.Join(directory, "candidate-review.json")
	templatePath := filepath.Join(directory, "draft.json")
	saveTestJSON(t, baselinePath, baseline)
	var stdout bytes.Buffer
	if err := run([]string{"-action", "template", "-corpus", testCorpus, "-report", baselinePath, "-output", templatePath}, &stdout); err != nil {
		t.Fatal(err)
	}
	var draft promptassistant.VisualReview
	if err := readJSON(templatePath, &draft); err != nil {
		t.Fatal(err)
	}
	if draft.Status != "draft" || draft.AnnotationsApproved || draft.Reviewer != "" {
		t.Fatal("template approved itself")
	}
	if err := run([]string{"-action", "validate", "-corpus", testCorpus, "-report", baselinePath, "-review", templatePath}, &stdout); err == nil {
		t.Fatal("draft passed CLI validation")
	}
	baselineReview := fakeReview(t, suite, baseline)
	saveTestJSON(t, baselineReviewPath, baselineReview)
	if err := run([]string{"-action", "validate", "-corpus", testCorpus, "-report", baselinePath, "-review", baselineReviewPath}, &stdout); err != nil {
		t.Fatal(err)
	}
	candidate := baseline
	candidate.Label = "candidate-test-only"
	candidate.GeneratedAt = baseline.GeneratedAt.Add(time.Second)
	review := fakeReview(t, suite, candidate)
	saveTestJSON(t, reportPath, candidate)
	saveTestJSON(t, reviewPath, review)
	output := filepath.Join(directory, "comparison.json")
	args := []string{"-action", "compare", "-corpus", testCorpus, "-report", reportPath, "-review", reviewPath, "-baseline-report", baselinePath, "-baseline-review", baselineReviewPath, "-require-clean-review", "-output", output}
	if err := run(args, &stdout); err != nil {
		t.Fatal(err)
	}
	var comparison promptassistant.VisualComparison
	if err := readJSON(output, &comparison); err != nil {
		t.Fatal(err)
	}
	if comparison.Conclusion != "no_observed_regression" || !comparison.CandidateMeetsReviewedCriteria {
		t.Fatal("valid fixture comparison failed")
	}
	before, _ := os.ReadFile(output)
	if err := run(args, &stdout); err == nil {
		t.Fatal("overwrote comparison")
	}
	after, _ := os.ReadFile(output)
	if !bytes.Equal(before, after) {
		t.Fatal("comparison was changed by overwrite attempt")
	}
	for _, scenario := range []string{"regression", "inconclusive"} {
		changed := fakeReview(t, suite, candidate)
		if scenario == "regression" {
			changed.Cases[1].Criteria[0].Verdict = "partial"
		} else {
			changed.AnnotationsApproved = false
		}
		saveTestJSON(t, reviewPath, changed)
		args[len(args)-1] = filepath.Join(directory, scenario+".json")
		if err := run(args, &stdout); err == nil {
			t.Fatalf("%s passed strict gate", scenario)
		}
		if err := readJSON(args[len(args)-1], &comparison); err != nil {
			t.Fatal("failed gate lost evidence:", err)
		}
		if comparison.Conclusion != scenario {
			t.Fatalf("got %s for %s", comparison.Conclusion, scenario)
		}
	}
}

func TestReviewCLIRejectsInvalidFlagCombinations(t *testing.T) {
	for _, args := range [][]string{
		{"-action", "unknown"},
		{"-action", "template", "-report", "r"},
		{"-action", "template", "-report", "r", "-review", "v", "-output", "o"},
		{"-action", "validate", "-report", "r", "-review", "v", "-output", "o"},
		{"-action", "validate", "-report", "r", "-review", "v", "-require-clean-review"},
		{"-action", "compare", "-report", "r", "-review", "v", "-output", "o"},
		{"extra"},
	} {
		if err := run(args, &bytes.Buffer{}); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}

func TestReviewJSONRejectsUnknownTrailingAndOversizedDocuments(t *testing.T) {
	for _, data := range []string{`{"unknown":true}`, `{"name":"x"} {}`, strings.Repeat(" ", (16<<20)+1)} {
		path := filepath.Join(t.TempDir(), "input.json")
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		var target struct {
			Name string `json:"name"`
		}
		if err := readJSON(path, &target); err == nil {
			t.Fatal("accepted malformed/oversized JSON")
		}
	}
}
