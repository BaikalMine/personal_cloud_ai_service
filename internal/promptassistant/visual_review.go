package promptassistant

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type VisualCriterionReview struct {
	Number    int    `json:"number"`
	Criterion string `json:"criterion"`
	Verdict   string `json:"verdict"`
	Note      string `json:"note"`
}

type VisualClaimReview struct {
	Source      string `json:"source"`
	ReferenceID string `json:"reference_id,omitempty"`
	Excerpt     string `json:"excerpt"`
	AssetID     string `json:"asset_id,omitempty"`
	Verdict     string `json:"verdict"`
	Note        string `json:"note"`
}

type VisualCaseReview struct {
	ID             string                  `json:"id"`
	Status         string                  `json:"status"`
	ClaimsComplete bool                    `json:"claims_complete"`
	Claims         []VisualClaimReview     `json:"claims"`
	Criteria       []VisualCriterionReview `json:"criteria"`
	Note           string                  `json:"note"`
}

// These fields are reviewer attestations, not an identity/signature system.
// Templates deliberately leave all approvals and judgments unset.
type VisualReview struct {
	SchemaVersion       int                `json:"schema_version"`
	SuiteID             string             `json:"suite_id"`
	SuiteFingerprint    string             `json:"suite_fingerprint"`
	ReportSHA256        string             `json:"report_sha256"`
	Status              string             `json:"status"`
	Reviewer            string             `json:"reviewer"`
	ReviewedAt          *time.Time         `json:"reviewed_at"`
	AnnotationsApproved bool               `json:"annotations_approved"`
	AnnotationNote      string             `json:"annotation_note"`
	ModelDigest         string             `json:"model_digest"`
	ModelDigestEvidence string             `json:"model_digest_evidence"`
	Cases               []VisualCaseReview `json:"cases"`
}

func validVisualHash(value string) bool {
	data, err := hex.DecodeString(value)
	return err == nil && len(data) == 32 && value == strings.ToLower(value)
}

func visualDocumentHash(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return visualHash(data), nil
}

func visualRowEvaluable(row VisualCaseReport) bool {
	return row.Status == "response_received" && row.Execution == ExecutionCompleted
}

func ValidateVisualReport(suite *VisualEvaluationSuite, report VisualEvaluationReport) error {
	if report.SchemaVersion != 1 || report.SuiteID != suite.ID() || report.SuiteFingerprint != suite.Fingerprint() || report.AnnotationStatus != suite.manifest.AnnotationStatus {
		return errors.New("visual report does not match the validated corpus")
	}
	if strings.TrimSpace(report.Model) == "" || report.GeneratedAt.IsZero() || report.QualityStatus != "needs_review" || len(report.Cases) != suite.CaseCount() {
		return errors.New("invalid visual report header or case count")
	}
	halted := false
	for i, row := range report.Cases {
		item := suite.manifest.Cases[i]
		if halted && row.Status != "not_run" {
			return fmt.Errorf("case %s: report continues after an incomplete execution", item.ID)
		}
		if row.ID != item.ID || row.Surface != item.Surface || row.InputImages != len(item.References) {
			return fmt.Errorf("case %d: report order or input contract mismatch", i+1)
		}
		audio, video := "none", "none"
		if item.Video.AudioReference {
			audio = "presence_metadata_only"
		}
		if item.Video.VideoReference {
			video = "presence_metadata_only"
		}
		if row.AudioInput != audio || row.VideoInput != video {
			return fmt.Errorf("case %s: unsupported modality claim", row.ID)
		}
		if row.LatencyMS < 0 || row.Usage.PromptTokens < 0 || row.Usage.CompletionTokens < 0 || row.Usage.TotalDurationMS < 0 || row.Usage.LoadDurationMS < 0 || row.Usage.PromptDurationMS < 0 || row.Usage.CompletionTimeMS < 0 {
			return fmt.Errorf("case %s: invalid measurements", row.ID)
		}
		if row.RequestSHA256 != "" && !validVisualHash(row.RequestSHA256) {
			return fmt.Errorf("case %s: invalid request hash", row.ID)
		}
		if row.RequestSHA256 != "" {
			keepAlive, err := time.ParseDuration(row.Policy.KeepAlive)
			if err != nil || keepAlive < 0 || row.Policy.NumPredict <= 0 || row.Policy.TimeoutMS <= 0 {
				return fmt.Errorf("case %s: invalid request policy", row.ID)
			}
		}
		switch row.Execution {
		case ExecutionNotDispatched, ExecutionUnconfirmed, ExecutionCompleted:
		default:
			return fmt.Errorf("case %s: invalid execution outcome", row.ID)
		}
		switch row.Status {
		case "not_run":
			if row.Execution != ExecutionNotDispatched || row.QualityStatus != "not_evaluated" || row.RequestSHA256 != "" || row.Output != "" || row.Error != "" || len(row.References) != 0 || row.LatencyMS != 0 {
				return fmt.Errorf("case %s: unexecuted case contains execution evidence", row.ID)
			}
		case "error":
			if row.QualityStatus != "not_evaluated" || strings.TrimSpace(row.Error) == "" || (row.Execution != ExecutionNotDispatched && row.RequestSHA256 == "") {
				return fmt.Errorf("case %s: invalid error evidence", row.ID)
			}
		case "response_received":
			if row.QualityStatus != "needs_review" || row.Execution == ExecutionNotDispatched || !validVisualHash(row.RequestSHA256) || strings.TrimSpace(row.Output) == "" || row.Error != "" {
				return fmt.Errorf("case %s: invalid response evidence", row.ID)
			}
			expected := []ReferenceUnderstanding{}
			if item.Surface != "lora-caption" {
				refs := make([]ImageReference, len(item.References))
				for j, ref := range item.References {
					refs[j] = ImageReference{Number: j + 1, Role: ref.Role}
				}
				expected = expectedReferenceMap(item.Mode, refs, item.Video)
			}
			if len(expected) != len(row.References) {
				return fmt.Errorf("case %s: reference count mismatch", row.ID)
			}
			for j, ref := range row.References {
				want := expected[j]
				want.Inspected = want.Kind == "image"
				if ref.Identifier != want.Identifier || ref.Kind != want.Kind || ref.Role != want.Role || ref.Inspected != want.Inspected {
					return fmt.Errorf("case %s: reference contract mismatch", row.ID)
				}
			}
		default:
			return fmt.Errorf("case %s: invalid report status", row.ID)
		}
		halted = halted || row.Status == "not_run" || row.Execution == ExecutionUnconfirmed
	}
	return nil
}

func NewVisualReview(suite *VisualEvaluationSuite, report VisualEvaluationReport) (VisualReview, error) {
	if err := ValidateVisualReport(suite, report); err != nil {
		return VisualReview{}, err
	}
	hash, err := visualDocumentHash(report)
	if err != nil {
		return VisualReview{}, err
	}
	review := VisualReview{SchemaVersion: 1, SuiteID: suite.ID(), SuiteFingerprint: suite.Fingerprint(), ReportSHA256: hash, Status: "draft", Cases: make([]VisualCaseReview, 0, suite.CaseCount())}
	for i, item := range suite.manifest.Cases {
		row := VisualCaseReview{ID: item.ID, Status: "pending", Claims: []VisualClaimReview{}, Criteria: make([]VisualCriterionReview, 0, len(item.Rubric))}
		verdict := "pending"
		if !visualRowEvaluable(report.Cases[i]) {
			row.Status, verdict = "not_evaluated", "not_evaluated"
		}
		for j, criterion := range item.Rubric {
			row.Criteria = append(row.Criteria, VisualCriterionReview{Number: j + 1, Criterion: criterion, Verdict: verdict})
		}
		review.Cases = append(review.Cases, row)
	}
	return review, nil
}

// Validation checks binding and completeness, never the truth of a human claim.
// Semantic review of pixels and text remains an explicit reviewer responsibility.
func ValidateVisualReview(suite *VisualEvaluationSuite, report VisualEvaluationReport, review VisualReview) error {
	if err := ValidateVisualReport(suite, report); err != nil {
		return err
	}
	hash, err := visualDocumentHash(report)
	if err != nil {
		return err
	}
	if review.SchemaVersion != 1 || review.SuiteID != suite.ID() || review.SuiteFingerprint != suite.Fingerprint() || review.ReportSHA256 != hash || len(review.Cases) != suite.CaseCount() {
		return errors.New("visual review is not bound to this exact report and corpus")
	}
	if review.Status != "complete" || strings.TrimSpace(review.Reviewer) == "" || review.ReviewedAt == nil || review.ReviewedAt.IsZero() {
		return errors.New("visual review is not complete: set reviewer and reviewed_at after independent review")
	}
	if !validVisualHash(review.ModelDigest) || strings.TrimSpace(review.ModelDigestEvidence) == "" || strings.TrimSpace(review.AnnotationNote) == "" {
		return errors.New("visual review needs a full model SHA256, its evidence, and an annotation-review note")
	}
	for i, assessed := range review.Cases {
		item, row := suite.manifest.Cases[i], report.Cases[i]
		if assessed.ID != item.ID || len(assessed.Criteria) != len(item.Rubric) {
			return fmt.Errorf("case %s: review order or criterion count mismatch", item.ID)
		}
		evaluable := visualRowEvaluable(row)
		if evaluable {
			if assessed.Status != "reviewed" || !assessed.ClaimsComplete {
				return fmt.Errorf("case %s: incomplete claim review", item.ID)
			}
		} else if assessed.Status != "not_evaluated" || assessed.ClaimsComplete || len(assessed.Claims) != 0 {
			return fmt.Errorf("case %s: cannot assess incomplete model execution", item.ID)
		}
		for j, criterion := range assessed.Criteria {
			if criterion.Number != j+1 || criterion.Criterion != item.Rubric[j] {
				return fmt.Errorf("case %s: changed or reordered criterion", item.ID)
			}
			if !evaluable {
				if criterion.Verdict != "not_evaluated" {
					return fmt.Errorf("case %s: scored an unexecuted criterion", item.ID)
				}
				continue
			}
			switch criterion.Verdict {
			case "met", "partial", "not_met", "disputed":
			default:
				return fmt.Errorf("case %s: pending or unknown criterion verdict", item.ID)
			}
			if strings.TrimSpace(criterion.Note) == "" {
				return fmt.Errorf("case %s: each criterion needs review evidence", item.ID)
			}
		}
		seenClaims := make(map[string]bool)
		if len(assessed.Claims) > 1000 {
			return fmt.Errorf("case %s: too many claim entries", item.ID)
		}
		for _, claim := range assessed.Claims {
			if err := validateVisualClaim(item, row, claim); err != nil {
				return fmt.Errorf("case %s: %w", item.ID, err)
			}
			key := claim.Source + "\x00" + claim.ReferenceID + "\x00" + claim.Excerpt + "\x00" + claim.AssetID
			if seenClaims[key] {
				return fmt.Errorf("case %s: duplicate reviewed claim", item.ID)
			}
			seenClaims[key] = true
		}
	}
	return nil
}

func validateVisualClaim(item VisualEvaluationCase, row VisualCaseReport, claim VisualClaimReview) error {
	if strings.TrimSpace(claim.Excerpt) == "" || len(claim.Excerpt) > 2000 || strings.TrimSpace(claim.Note) == "" {
		return errors.New("claim needs a bounded exact excerpt and an evidence note")
	}
	switch claim.Verdict {
	case "supported", "contradicted", "unverifiable", "disputed":
	default:
		return errors.New("unknown claim verdict")
	}
	text := row.Output
	if claim.Source == "output" {
		if claim.ReferenceID != "" {
			return errors.New("output claim must not specify a reference field")
		}
	} else {
		if claim.Source != "reference_summary" && claim.Source != "reference_use" {
			return errors.New("unknown claim source")
		}
		found := false
		for _, ref := range row.References {
			if ref.Identifier == claim.ReferenceID {
				found = true
				text = ref.Summary
				if claim.Source == "reference_use" {
					text = ref.Use
				}
				break
			}
		}
		if !found {
			return errors.New("claim references an absent response field")
		}
	}
	if !strings.Contains(text, claim.Excerpt) {
		return errors.New("claim excerpt is absent from the specified response field")
	}
	if claim.AssetID == "" {
		if claim.Verdict != "unverifiable" && claim.Verdict != "disputed" {
			return errors.New("supported/contradicted visual claim needs an image asset")
		}
		return nil
	}
	foundAsset := false
	for i, ref := range item.References {
		if ref.AssetID != claim.AssetID {
			continue
		}
		foundAsset = true
		if claim.Source == "reference_summary" && claim.ReferenceID != fmt.Sprintf("Picture %d", i+1) {
			continue
		}
		return nil
	}
	if foundAsset {
		return errors.New("reference observation assigned to a different image")
	}
	return errors.New("claim cites an image not supplied to this case")
}
