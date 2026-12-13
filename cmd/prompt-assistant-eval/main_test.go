package main

import (
	"context"
	"flag"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ai-access-gateway/internal/promptassistant"
)

const visualTestDirectory = "../../internal/promptassistant/testdata/visual-v1"

func runWithArgs(t *testing.T, args ...string) error {
	t.Helper()
	previousFlags, previousArgs := flag.CommandLine, os.Args
	flag.CommandLine = flag.NewFlagSet("eval-test", flag.ContinueOnError)
	os.Args = append([]string{"eval-test"}, args...)
	defer func() { flag.CommandLine, os.Args = previousFlags, previousArgs }()
	return run()
}

func TestVisualCLIValidationNeedsNeitherModelNorNetwork(t *testing.T) {
	t.Setenv("PROMPT_ASSISTANT_MODEL", "")
	if err := runWithArgs(t, "-visual-corpus", visualTestDirectory, "-validate-only", "-ollama-url", "not-a-url"); err != nil {
		t.Fatal(err)
	}
}

func TestVisualCLIGatesRequestsAndRejectsSyntheticScoring(t *testing.T) {
	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"-visual-corpus", visualTestDirectory}, "requires -allow-direct-model-requests"},
		{[]string{"-validate-only"}, "require -visual-corpus"},
		{[]string{"-visual-corpus", visualTestDirectory, "-baseline", "anything.json"}, "synthetic baseline/scoring flags do not apply"},
		{[]string{"-visual-corpus", visualTestDirectory, "-fail-on-regression"}, "synthetic baseline/scoring flags do not apply"},
	} {
		if err := runWithArgs(t, test.args...); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Fatalf("args=%v err=%v", test.args, err)
		}
	}
}

func TestVisualReportCannotOverwriteAndIncompleteRunFails(t *testing.T) {
	suite, err := promptassistant.LoadVisualEvaluation(visualTestDirectory)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; http.Error(w, "unknown", 504) }))
	defer server.Close()
	base, _ := url.Parse(server.URL)
	client := promptassistant.NewClient(base, "mock-only")
	output := filepath.Join(t.TempDir(), "report.json")
	if err := runVisual(context.Background(), client, suite, "mock-only", "test", output, false); err == nil {
		t.Fatal("incomplete run succeeded")
	}
	data, err := os.ReadFile(output)
	if err != nil || !strings.Contains(string(data), `"not_run"`) {
		t.Fatalf("missing incomplete evidence: %v", err)
	}
	if calls != 1 {
		t.Fatalf("requests=%d", calls)
	}
	if err := runVisual(context.Background(), client, suite, "mock-only", "test", output, false); err == nil {
		t.Fatal("overwrote report")
	}
	after, _ := os.ReadFile(output)
	if calls != 1 || string(after) != string(data) {
		t.Fatal("overwrite made requests or changed report")
	}
}
