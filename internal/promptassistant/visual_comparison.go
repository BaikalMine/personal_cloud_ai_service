package promptassistant

import (
	"fmt"
	"math"
	"time"
)

type VisualReviewedMetrics struct {
	Evaluated        bool          `json:"evaluated"`
	Supported        int           `json:"supported"`
	Contradicted     int           `json:"contradicted"`
	Unverifiable     int           `json:"unverifiable"`
	DisputedClaims   int           `json:"disputed_claims"`
	Precision        *float64      `json:"precision"`
	Met              int           `json:"criteria_met"`
	Partial          int           `json:"criteria_partial"`
	NotMet           int           `json:"criteria_not_met"`
	DisputedCriteria int           `json:"criteria_disputed"`
	LatencyMS        int64         `json:"latency_ms"`
	Policy           RequestPolicy `json:"policy"`
	RequestSHA256    string        `json:"request_sha256,omitempty"`
}

type VisualCriterionComparison struct {
	Number        int    `json:"number"`
	Criterion     string `json:"criterion"`
	Baseline      string `json:"baseline"`
	Candidate     string `json:"candidate"`
	BaselineNote  string `json:"baseline_note"`
	CandidateNote string `json:"candidate_note"`
}

type VisualCaseComparison struct {
	ID                             string                      `json:"id"`
	Surface                        string                      `json:"surface"`
	Baseline                       VisualReviewedMetrics       `json:"baseline"`
	Candidate                      VisualReviewedMetrics       `json:"candidate"`
	Criteria                       []VisualCriterionComparison `json:"criteria"`
	Regressions                    []string                    `json:"regressions"`
	Unresolved                     []string                    `json:"unresolved"`
	CandidateMeetsReviewedCriteria bool                        `json:"candidate_meets_reviewed_criteria"`
}

type VisualComparisonEvidence struct {
	Model               string    `json:"model"`
	Label               string    `json:"label"`
	ModelDigest         string    `json:"model_digest"`
	ModelDigestEvidence string    `json:"model_digest_evidence"`
	Think               bool      `json:"think"`
	ReportSHA256        string    `json:"report_sha256"`
	ReviewSHA256        string    `json:"review_sha256"`
	Reviewer            string    `json:"reviewer"`
	ReviewedAt          time.Time `json:"reviewed_at"`
	AnnotationsApproved bool      `json:"annotations_approved"`
	AnnotationNote      string    `json:"annotation_note"`
}

type VisualComparison struct {
	SchemaVersion                  int                      `json:"schema_version"`
	SuiteID                        string                   `json:"suite_id"`
	SuiteFingerprint               string                   `json:"suite_fingerprint"`
	Scope                          string                   `json:"scope"`
	GeneratedAt                    time.Time                `json:"generated_at"`
	Baseline                       VisualComparisonEvidence `json:"baseline"`
	Candidate                      VisualComparisonEvidence `json:"candidate"`
	Conclusion                     string                   `json:"conclusion"`
	CandidateMeetsReviewedCriteria bool                     `json:"candidate_meets_reviewed_criteria"`
	Unresolved                     []string                 `json:"unresolved"`
	Cases                          []VisualCaseComparison   `json:"cases"`
}

func visualReviewedMetrics(row VisualCaseReport, review VisualCaseReview) VisualReviewedMetrics {
	metrics := VisualReviewedMetrics{Evaluated: visualRowEvaluable(row), LatencyMS: row.LatencyMS, Policy: row.Policy, RequestSHA256: row.RequestSHA256}
	for _, claim := range review.Claims {
		switch claim.Verdict {
		case "supported":
			metrics.Supported++
		case "contradicted":
			metrics.Contradicted++
		case "unverifiable":
			metrics.Unverifiable++
		case "disputed":
			metrics.DisputedClaims++
		}
	}
	denominator := metrics.Supported + metrics.Contradicted + metrics.Unverifiable
	if denominator > 0 && metrics.DisputedClaims == 0 {
		precision := math.Round(float64(metrics.Supported)/float64(denominator)*10000) / 10000
		metrics.Precision = &precision
	}
	for _, criterion := range review.Criteria {
		switch criterion.Verdict {
		case "met":
			metrics.Met++
		case "partial":
			metrics.Partial++
		case "not_met":
			metrics.NotMet++
		case "disputed":
			metrics.DisputedCriteria++
		}
	}
	return metrics
}

func CompareVisualEvaluations(suite *VisualEvaluationSuite, baseline VisualEvaluationReport, baselineReview VisualReview, candidate VisualEvaluationReport, candidateReview VisualReview) (VisualComparison, error) {
	if err := ValidateVisualReview(suite, baseline, baselineReview); err != nil {
		return VisualComparison{}, fmt.Errorf("baseline: %w", err)
	}
	if err := ValidateVisualReview(suite, candidate, candidateReview); err != nil {
		return VisualComparison{}, fmt.Errorf("candidate: %w", err)
	}
	evidence := func(report VisualEvaluationReport, review VisualReview) VisualComparisonEvidence {
		hash, _ := visualDocumentHash(review)
		return VisualComparisonEvidence{Model: report.Model, Label: report.Label, ModelDigest: review.ModelDigest, ModelDigestEvidence: review.ModelDigestEvidence, Think: report.Think, ReportSHA256: review.ReportSHA256, ReviewSHA256: hash, Reviewer: review.Reviewer, ReviewedAt: *review.ReviewedAt, AnnotationsApproved: review.AnnotationsApproved, AnnotationNote: review.AnnotationNote}
	}
	comparison := VisualComparison{SchemaVersion: 1, SuiteID: suite.ID(), SuiteFingerprint: suite.Fingerprint(), Scope: "single-run reviewed corpus; not a release decision or variance estimate", GeneratedAt: time.Now().UTC(), Baseline: evidence(baseline, baselineReview), Candidate: evidence(candidate, candidateReview), Conclusion: "no_observed_regression", CandidateMeetsReviewedCriteria: true, Unresolved: []string{}, Cases: make([]VisualCaseComparison, 0, suite.CaseCount())}
	if !baselineReview.AnnotationsApproved || !candidateReview.AnnotationsApproved {
		comparison.Unresolved = append(comparison.Unresolved, "corpus annotations are not independently approved in both reviews")
	}
	regressed, unresolved := false, len(comparison.Unresolved) > 0
	for i, item := range suite.manifest.Cases {
		before := visualReviewedMetrics(baseline.Cases[i], baselineReview.Cases[i])
		after := visualReviewedMetrics(candidate.Cases[i], candidateReview.Cases[i])
		row := VisualCaseComparison{ID: item.ID, Surface: item.Surface, Baseline: before, Candidate: after, Criteria: make([]VisualCriterionComparison, 0, len(item.Rubric)), Regressions: []string{}, Unresolved: []string{}}
		if !before.Evaluated {
			row.Unresolved = append(row.Unresolved, "baseline has no confirmed successful response")
		}
		if !after.Evaluated {
			row.Unresolved = append(row.Unresolved, "candidate has no confirmed successful response")
			if before.Evaluated {
				row.Regressions = append(row.Regressions, "candidate lost a confirmed successful response")
			}
		}
		for j, criterion := range baselineReview.Cases[i].Criteria {
			current := candidateReview.Cases[i].Criteria[j]
			row.Criteria = append(row.Criteria, VisualCriterionComparison{Number: j + 1, Criterion: criterion.Criterion, Baseline: criterion.Verdict, Candidate: current.Verdict, BaselineNote: criterion.Note, CandidateNote: current.Note})
			if before.Evaluated && after.Evaluated {
				previousRank, currentRank := visualCriterionRank(criterion.Verdict), visualCriterionRank(current.Verdict)
				if previousRank >= 0 && currentRank >= 0 && currentRank < previousRank {
					row.Regressions = append(row.Regressions, fmt.Sprintf("criterion %d regressed: %s -> %s", j+1, criterion.Verdict, current.Verdict))
				}
			}
		}
		if before.DisputedClaims > 0 || after.DisputedClaims > 0 || before.DisputedCriteria > 0 || after.DisputedCriteria > 0 {
			row.Unresolved = append(row.Unresolved, "review contains disputed observations or criteria")
		}
		if before.Evaluated && after.Evaluated {
			if after.Contradicted > before.Contradicted {
				row.Regressions = append(row.Regressions, "more contradicted visual claims")
			}
			if after.Unverifiable > before.Unverifiable {
				row.Regressions = append(row.Regressions, "more unverifiable visual claims")
			}
			beforeTotal := before.Supported + before.Contradicted + before.Unverifiable
			afterTotal := after.Supported + after.Contradicted + after.Unverifiable
			// Compare integer fractions, not rounded presentation metrics.
			if before.Precision != nil && after.Precision != nil && after.Supported*beforeTotal < before.Supported*afterTotal {
				row.Regressions = append(row.Regressions, "visible-claim precision decreased")
			}
			if len(item.References) > 0 && (before.Precision == nil || after.Precision == nil) {
				row.Unresolved = append(row.Unresolved, "photo case has no comparable visible-claim precision")
			}
		}
		row.CandidateMeetsReviewedCriteria = after.Evaluated && after.Met == len(item.Rubric) && after.Contradicted == 0 && after.Unverifiable == 0 && after.DisputedClaims == 0 && (len(item.References) == 0 || after.Precision != nil)
		regressed = regressed || len(row.Regressions) > 0
		unresolved = unresolved || len(row.Unresolved) > 0
		comparison.CandidateMeetsReviewedCriteria = comparison.CandidateMeetsReviewedCriteria && row.CandidateMeetsReviewedCriteria
		comparison.Cases = append(comparison.Cases, row)
	}
	if unresolved {
		comparison.Conclusion = "inconclusive"
		comparison.CandidateMeetsReviewedCriteria = false
	}
	if regressed {
		comparison.Conclusion = "regression"
	}
	return comparison, nil
}

func visualCriterionRank(verdict string) int {
	switch verdict {
	case "met":
		return 2
	case "partial":
		return 1
	case "not_met":
		return 0
	default:
		return -1
	}
}
