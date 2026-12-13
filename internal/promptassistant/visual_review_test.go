package promptassistant

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"
)

// All judgments here are fabricated test data. They are never written to the
// corpus or artifacts and must not be used as a real model baseline.
func visualReviewFixture(t *testing.T) (*VisualEvaluationSuite, VisualEvaluationReport, VisualReview) {
	t.Helper()
	suite := loadVisualTestSuite(t)
	base, _ := url.Parse("http://127.0.0.1:1")
	client := NewClient(base, "mock-model")
	report := VisualEvaluationReport{SchemaVersion: 1, SuiteID: suite.ID(), SuiteFingerprint: suite.Fingerprint(), AnnotationStatus: suite.manifest.AnnotationStatus, Model: "mock-model", Label: "test-only", GeneratedAt: time.Date(2026, 9, 6, 12, 0, 0, 0, time.UTC), QualityStatus: "needs_review"}
	for _, item := range suite.manifest.Cases {
		body, policy, err := suite.prepare(client, item, false)
		if err != nil {
			t.Fatal(err)
		}
		row := VisualCaseReport{ID: item.ID, Surface: item.Surface, Status: "response_received", QualityStatus: "needs_review", RequestSHA256: visualHash(body), InputImages: len(item.References), AudioInput: "none", VideoInput: "none", LatencyMS: 100, Output: "alpha beta gamma", Policy: policy, Execution: ExecutionCompleted}
		clear(body)
		if item.Video.AudioReference {
			row.AudioInput = "presence_metadata_only"
		}
		if item.Video.VideoReference {
			row.VideoInput = "presence_metadata_only"
		}
		if item.Surface != "lora-caption" {
			refs := make([]ImageReference, len(item.References))
			for i, ref := range item.References {
				refs[i] = ImageReference{Number: i + 1, Role: ref.Role}
			}
			row.References = expectedReferenceMap(item.Mode, refs, item.Video)
			for i := range row.References {
				row.References[i].Inspected = row.References[i].Kind == "image"
				row.References[i].Summary = "alpha beta gamma"
			}
		}
		report.Cases = append(report.Cases, row)
	}
	review := completedVisualFixtureReview(t, suite, report)
	return suite, report, review
}

func completedVisualFixtureReview(t *testing.T, suite *VisualEvaluationSuite, report VisualEvaluationReport) VisualReview {
	t.Helper()
	review, err := NewVisualReview(suite, report)
	if err != nil {
		t.Fatal(err)
	}
	now := report.GeneratedAt.Add(time.Minute)
	review.Status, review.Reviewer, review.ReviewedAt = "complete", "TEST FIXTURE, NOT A HUMAN REVIEW", &now
	review.AnnotationsApproved, review.AnnotationNote = true, "Synthetic test attestation only."
	review.ModelDigest, review.ModelDigestEvidence = strings.Repeat("a", 64), "Synthetic test digest, no model was run."
	for i, row := range report.Cases {
		if !visualRowEvaluable(row) {
			continue
		}
		review.Cases[i].Status, review.Cases[i].ClaimsComplete = "reviewed", true
		for j := range review.Cases[i].Criteria {
			review.Cases[i].Criteria[j].Verdict = "met"
			review.Cases[i].Criteria[j].Note = "Synthetic criterion evidence."
		}
		if row.InputImages > 0 {
			review.Cases[i].Claims = []VisualClaimReview{{Source: "output", Excerpt: "alpha", AssetID: suite.manifest.Cases[i].References[0].AssetID, Verdict: "supported", Note: "Synthetic claim evidence."}}
		}
	}
	return review
}

func cloneVisualValue[T any](t *testing.T, value T) T {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var copy T
	if err := json.Unmarshal(data, &copy); err != nil {
		t.Fatal(err)
	}
	return copy
}

func TestVisualReviewTemplateLeavesAllJudgmentsPending(t *testing.T) {
	suite, report, _ := visualReviewFixture(t)
	review, err := NewVisualReview(suite, report)
	if err != nil {
		t.Fatal(err)
	}
	if review.Status != "draft" || review.Reviewer != "" || review.ReviewedAt != nil || review.AnnotationsApproved || review.ModelDigest != "" {
		t.Fatal("template invented review authority")
	}
	for _, row := range review.Cases {
		if row.Status != "pending" || row.ClaimsComplete || len(row.Claims) != 0 {
			t.Fatal("template invented claims")
		}
		for _, criterion := range row.Criteria {
			if criterion.Verdict != "pending" || criterion.Note != "" {
				t.Fatal("template invented criteria")
			}
		}
	}
	if err := ValidateVisualReview(suite, report, review); err == nil {
		t.Fatal("draft passed completeness validation")
	}
}

func TestVisualReviewRequiresBoundCompleteEvidence(t *testing.T) {
	suite, originalReport, originalReview := visualReviewFixture(t)
	if err := ValidateVisualReview(suite, originalReport, originalReview); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		change func(*VisualEvaluationReport, *VisualReview)
	}{
		{"changed-output", func(r *VisualEvaluationReport, _ *VisualReview) { r.Cases[0].Output += " altered" }},
		{"changed-policy", func(r *VisualEvaluationReport, _ *VisualReview) { r.Cases[0].Policy.NumPredict++ }},
		{"wrong-corpus", func(r *VisualEvaluationReport, _ *VisualReview) { r.SuiteFingerprint = strings.Repeat("b", 64) }},
		{"duplicate-report-case", func(r *VisualEvaluationReport, _ *VisualReview) { r.Cases[1].ID = r.Cases[0].ID }},
		{"missing-report-case", func(r *VisualEvaluationReport, _ *VisualReview) { r.Cases = r.Cases[:len(r.Cases)-1] }},
		{"forged-quality", func(r *VisualEvaluationReport, _ *VisualReview) { r.QualityStatus = "passed" }},
		{"missing-policy", func(r *VisualEvaluationReport, _ *VisualReview) { r.Cases[0].Policy.NumPredict = 0 }},
		{"negative-duration", func(r *VisualEvaluationReport, _ *VisualReview) { r.Cases[0].Usage.TotalDurationMS = -1 }},
		{"unseen-audio", func(r *VisualEvaluationReport, _ *VisualReview) { r.Cases[8].AudioInput = "analyzed_sound" }},
		{"wrong-image-role", func(r *VisualEvaluationReport, _ *VisualReview) { r.Cases[2].References[1].Role = "identity" }},
		{"false-inspection", func(r *VisualEvaluationReport, _ *VisualReview) { r.Cases[8].References[4].Inspected = true }},
		{"pending-review", func(_ *VisualEvaluationReport, v *VisualReview) { v.Status = "draft" }},
		{"missing-reviewer", func(_ *VisualEvaluationReport, v *VisualReview) { v.Reviewer = " " }},
		{"missing-date", func(_ *VisualEvaluationReport, v *VisualReview) { v.ReviewedAt = nil }},
		{"missing-model-digest", func(_ *VisualEvaluationReport, v *VisualReview) { v.ModelDigest = "latest" }},
		{"missing-model-evidence", func(_ *VisualEvaluationReport, v *VisualReview) { v.ModelDigestEvidence = "" }},
		{"changed-criterion", func(_ *VisualEvaluationReport, v *VisualReview) {
			v.Cases[0].Criteria[0].Criterion = "Easier criterion"
		}},
		{"missing-criterion", func(_ *VisualEvaluationReport, v *VisualReview) { v.Cases[0].Criteria = v.Cases[0].Criteria[:1] }},
		{"pending-criterion", func(_ *VisualEvaluationReport, v *VisualReview) { v.Cases[0].Criteria[0].Verdict = "pending" }},
		{"unsupported-na", func(_ *VisualEvaluationReport, v *VisualReview) { v.Cases[0].Criteria[0].Verdict = "not_applicable" }},
		{"no-criterion-evidence", func(_ *VisualEvaluationReport, v *VisualReview) { v.Cases[0].Criteria[0].Note = "" }},
		{"claims-not-complete", func(_ *VisualEvaluationReport, v *VisualReview) { v.Cases[1].ClaimsComplete = false }},
		{"unknown-claim-verdict", func(_ *VisualEvaluationReport, v *VisualReview) { v.Cases[1].Claims[0].Verdict = "looks_good" }},
		{"absent-quote", func(_ *VisualEvaluationReport, v *VisualReview) { v.Cases[1].Claims[0].Excerpt = "not in response" }},
		{"unknown-asset", func(_ *VisualEvaluationReport, v *VisualReview) { v.Cases[1].Claims[0].AssetID = "04" }},
		{"support-with-no-image", func(_ *VisualEvaluationReport, v *VisualReview) { v.Cases[1].Claims[0].AssetID = "" }},
		{"wrong-source-field", func(_ *VisualEvaluationReport, v *VisualReview) { v.Cases[1].Claims[0].Source = "system_prompt" }},
		{"absent-reference", func(_ *VisualEvaluationReport, v *VisualReview) {
			c := &v.Cases[1].Claims[0]
			c.Source, c.ReferenceID = "reference_summary", "Picture 4"
		}},
		{"mixed-reference-observation", func(_ *VisualEvaluationReport, v *VisualReview) {
			c := &v.Cases[2].Claims[0]
			c.Source, c.ReferenceID = "reference_summary", "Picture 2"
		}},
		{"duplicate-claim", func(_ *VisualEvaluationReport, v *VisualReview) {
			v.Cases[1].Claims = append(v.Cases[1].Claims, v.Cases[1].Claims[0])
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			report, review := cloneVisualValue(t, originalReport), cloneVisualValue(t, originalReview)
			test.change(&report, &review)
			if err := ValidateVisualReview(suite, report, review); err == nil {
				t.Fatal("accepted invalid review evidence")
			}
		})
	}
}

func TestVisualIncompleteExecutionCannotBecomeQualityEvidence(t *testing.T) {
	suite, report, _ := visualReviewFixture(t)
	report.Cases[0].Execution = ExecutionUnconfirmed
	if err := ValidateVisualReport(suite, report); err == nil {
		t.Fatal("accepted dispatch after uncertain response")
	}
	for i := 1; i < len(report.Cases); i++ {
		row := &report.Cases[i]
		row.Status, row.QualityStatus, row.Execution = "not_run", "not_evaluated", ExecutionNotDispatched
		row.RequestSHA256, row.Output, row.Error = "", "", ""
		row.References, row.LatencyMS, row.Policy = nil, 0, RequestPolicy{}
	}
	review := completedVisualFixtureReview(t, suite, report)
	if err := ValidateVisualReview(suite, report, review); err != nil {
		t.Fatal(err)
	}
	for _, row := range review.Cases {
		if row.Status != "not_evaluated" || len(row.Claims) != 0 {
			t.Fatal("incomplete execution scored")
		}
	}
	review.Cases[0].Status, review.Cases[0].ClaimsComplete = "reviewed", true
	if err := ValidateVisualReview(suite, report, review); err == nil {
		t.Fatal("accepted review of unconfirmed response")
	}
}

func TestVisualComparisonDoesNotHideOneCriterionRegression(t *testing.T) {
	suite, baseline, baselineReview := visualReviewFixture(t)
	candidate := cloneVisualValue(t, baseline)
	candidate.Label = "candidate-test"
	candidateReview := completedVisualFixtureReview(t, suite, candidate)
	baselineReview.Cases[0].Criteria[0].Verdict = "partial"
	candidateReview.Cases[1].Criteria[0].Verdict = "partial"
	comparison, err := CompareVisualEvaluations(suite, baseline, baselineReview, candidate, candidateReview)
	if err != nil {
		t.Fatal(err)
	}
	if comparison.Conclusion != "regression" || len(comparison.Cases[1].Regressions) != 1 || comparison.CandidateMeetsReviewedCriteria {
		t.Fatalf("masked regression: %+v", comparison)
	}
	if len(comparison.Cases[0].Regressions) != 0 {
		t.Fatal("improvement marked as regression")
	}
}

func TestVisualComparisonHandlesUnknownsWithoutFalsePass(t *testing.T) {
	suite, baseline, baselineReview := visualReviewFixture(t)
	for _, scenario := range []string{"clean", "unapproved", "no-claims", "disputed-claim", "disputed-criterion", "same-existing-failure", "new-error"} {
		t.Run(scenario, func(t *testing.T) {
			beforeReview := cloneVisualValue(t, baselineReview)
			candidate := cloneVisualValue(t, baseline)
			candidate.Label = "candidate-test"
			if scenario == "new-error" {
				candidate.Cases[1].Status, candidate.Cases[1].QualityStatus, candidate.Cases[1].Error = "error", "not_evaluated", "mock parse error after done=true"
			}
			afterReview := completedVisualFixtureReview(t, suite, candidate)
			want, clean := "inconclusive", false
			switch scenario {
			case "clean":
				want, clean = "no_observed_regression", true
			case "unapproved":
				afterReview.AnnotationsApproved = false
			case "no-claims":
				afterReview.Cases[1].Claims = nil
			case "disputed-claim":
				afterReview.Cases[1].Claims[0].Verdict = "disputed"
			case "disputed-criterion":
				afterReview.Cases[1].Criteria[0].Verdict = "disputed"
			case "same-existing-failure":
				beforeReview.Cases[1].Criteria[0].Verdict, afterReview.Cases[1].Criteria[0].Verdict = "not_met", "not_met"
				want = "no_observed_regression"
			case "new-error":
				want = "regression"
			}
			comparison, err := CompareVisualEvaluations(suite, baseline, beforeReview, candidate, afterReview)
			if err != nil {
				t.Fatal(err)
			}
			if comparison.Conclusion != want || comparison.CandidateMeetsReviewedCriteria != clean {
				t.Fatalf("want=%s clean=%v got=%+v", want, clean, comparison)
			}
			if scenario == "no-claims" && comparison.Cases[1].Candidate.Precision != nil {
				t.Fatal("zero observations became perfect precision")
			}
		})
	}
}

func TestVisualComparisonCountsContradictionsAndUnverifiableClaims(t *testing.T) {
	suite, baseline, baselineReview := visualReviewFixture(t)
	candidate := cloneVisualValue(t, baseline)
	candidate.Label = "candidate-test"
	review := completedVisualFixtureReview(t, suite, candidate)
	review.Cases[1].Claims = append(review.Cases[1].Claims,
		VisualClaimReview{Source: "output", Excerpt: "beta", AssetID: "01", Verdict: "contradicted", Note: "Test contradiction."},
		VisualClaimReview{Source: "output", Excerpt: "gamma", Verdict: "unverifiable", Note: "Test ungrounded detail."},
	)
	comparison, err := CompareVisualEvaluations(suite, baseline, baselineReview, candidate, review)
	if err != nil {
		t.Fatal(err)
	}
	row := comparison.Cases[1]
	if comparison.Conclusion != "regression" || len(row.Regressions) != 3 || row.Candidate.Precision == nil || *row.Candidate.Precision != 0.3333 {
		t.Fatalf("wrong claim metrics: %+v", row)
	}
}
