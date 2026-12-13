package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"ai-access-gateway/internal/promptassistant"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "visual-eval-review:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("visual-eval-review", flag.ContinueOnError)
	action := flags.String("action", "validate", "template, validate, or compare (all offline)")
	corpus := flags.String("corpus", "internal/promptassistant/testdata/visual-v1", "validated visual corpus directory")
	reportPath := flags.String("report", "", "candidate/original model report JSON")
	reviewPath := flags.String("review", "", "completed reviewer JSON")
	baselinePath := flags.String("baseline-report", "", "baseline model report JSON")
	baselineReviewPath := flags.String("baseline-review", "", "completed baseline reviewer JSON")
	output := flags.String("output", "", "new template/comparison JSON; never overwrite")
	requireNoRegression := flags.Bool("require-no-regression", false, "fail comparison on regression or inconclusive evidence")
	requireCleanReview := flags.Bool("require-clean-review", false, "also require every candidate criterion met and no unsupported/disputed visual claims")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if *action != "template" && *action != "validate" && *action != "compare" {
		return errors.New("unknown action")
	}
	if *reportPath == "" {
		return errors.New("-report is required")
	}
	if *action == "template" && *reviewPath != "" {
		return errors.New("template does not accept -review")
	}
	if *action != "compare" && (*baselinePath != "" || *baselineReviewPath != "" || *requireNoRegression || *requireCleanReview) {
		return errors.New("baseline and quality gate flags require -action compare")
	}
	if *action == "validate" && *output != "" {
		return errors.New("validate is read-only and does not accept -output")
	}
	if *action != "template" && *reviewPath == "" {
		return errors.New("-review is required")
	}
	if *action == "compare" && (*baselinePath == "" || *baselineReviewPath == "") {
		return errors.New("compare requires both baseline report and baseline review")
	}
	if *action != "validate" && *output == "" {
		return errors.New("-output must name a new file")
	}

	suite, err := promptassistant.LoadVisualEvaluation(*corpus)
	if err != nil {
		return fmt.Errorf("corpus: %w", err)
	}
	var report promptassistant.VisualEvaluationReport
	if err := readJSON(*reportPath, &report); err != nil {
		return fmt.Errorf("report: %w", err)
	}
	if *action == "template" {
		template, err := promptassistant.NewVisualReview(suite, report)
		if err != nil {
			return err
		}
		if err := writeNewJSON(*output, template); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "suite=%s review_status=draft cases=%d output=%s\n", suite.ID(), len(template.Cases), *output)
		return nil
	}
	var review promptassistant.VisualReview
	if err := readJSON(*reviewPath, &review); err != nil {
		return fmt.Errorf("review: %w", err)
	}
	if *action == "validate" {
		if err := promptassistant.ValidateVisualReview(suite, report, review); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "suite=%s review_binding=valid completeness=complete annotations_approved=%t semantic_accuracy=not_automatically_verified\n", suite.ID(), review.AnnotationsApproved)
		return nil
	}
	var baseline promptassistant.VisualEvaluationReport
	var baselineReview promptassistant.VisualReview
	if err := readJSON(*baselinePath, &baseline); err != nil {
		return fmt.Errorf("baseline report: %w", err)
	}
	if err := readJSON(*baselineReviewPath, &baselineReview); err != nil {
		return fmt.Errorf("baseline review: %w", err)
	}
	comparison, err := promptassistant.CompareVisualEvaluations(suite, baseline, baselineReview, report, review)
	if err != nil {
		return err
	}
	if err := writeNewJSON(*output, comparison); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "suite=%s conclusion=%s candidate_meets_reviewed_criteria=%t output=%s\n", suite.ID(), comparison.Conclusion, comparison.CandidateMeetsReviewedCriteria, *output)
	for _, row := range comparison.Cases {
		for _, reason := range row.Regressions {
			fmt.Fprintf(stdout, "%s: regression: %s\n", row.ID, reason)
		}
		for _, reason := range row.Unresolved {
			fmt.Fprintf(stdout, "%s: unresolved: %s\n", row.ID, reason)
		}
	}
	if (*requireNoRegression || *requireCleanReview) && comparison.Conclusion != "no_observed_regression" {
		return errors.New("comparison does not establish no observed regression; see saved evidence")
	}
	if *requireCleanReview && !comparison.CandidateMeetsReviewedCriteria {
		return errors.New("candidate still has unmet criteria or unsupported claims; see saved evidence")
	}
	return nil
}

func readJSON(path string, target any) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	const maxBytes = 16 << 20
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxBytes {
		return errors.New("JSON exceeds 16 MiB limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("trailing JSON data")
	}
	return nil
}

func writeNewJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.Write(append(data, '\n')); err != nil {
		return err
	}
	return file.Sync()
}
