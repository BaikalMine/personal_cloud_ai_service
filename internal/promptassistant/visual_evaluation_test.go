package promptassistant

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func requireVisualEvaluationAsset(t *testing.T) {
	t.Helper()
	if _, err := os.Stat("testdata/visual-v1/images/02.jpg"); os.IsNotExist(err) {
		t.Skip("optional real-photo evaluation fixture is not distributed in the public repository")
	}
}

func loadVisualTestSuite(t *testing.T) *VisualEvaluationSuite {
	t.Helper()
	requireVisualEvaluationAsset(t)
	suite, err := LoadVisualEvaluation("testdata/visual-v1")
	if err != nil {
		t.Fatal(err)
	}
	return suite
}

func TestVisualCorpusIntegrityAndCoverage(t *testing.T) {
	suite := loadVisualTestSuite(t)
	if suite.CaseCount() != 12 || len(suite.manifest.Assets) != 4 || len(suite.Fingerprint()) != 64 {
		t.Fatal("unexpected pilot corpus")
	}
	if suite.Fingerprint() != loadVisualTestSuite(t).Fingerprint() {
		t.Fatal("unstable fingerprint")
	}
	covered := make(map[string]bool)
	for _, item := range suite.manifest.Cases {
		covered[item.Surface] = true
	}
	for _, surface := range []string{"krea2-generation", "krea2-edit", "flux2-edit", "minimax-text", "minimax-first", "minimax-first-last", "minimax-references", "lora-caption"} {
		if !covered[surface] {
			t.Fatalf("missing surface %s", surface)
		}
	}
}

func TestVisualCorpusRejectsInvalidData(t *testing.T) {
	original := loadVisualTestSuite(t)
	tests := []struct {
		name   string
		mutate func(*VisualEvaluationManifest)
	}{
		{"hash", func(m *VisualEvaluationManifest) { m.Assets[0].SHA256 = strings.Repeat("0", 64) }},
		{"dimensions", func(m *VisualEvaluationManifest) { m.Assets[0].Height++ }},
		{"traversal", func(m *VisualEvaluationManifest) { m.Assets[0].Path = "../outside.jpg" }},
		{"windows-path", func(m *VisualEvaluationManifest) { m.Assets[0].Path = `C:\outside.jpg` }},
		{"duplicate-asset", func(m *VisualEvaluationManifest) { m.Assets[1].ID = m.Assets[0].ID }},
		{"duplicate-case", func(m *VisualEvaluationManifest) { m.Cases[1].ID = m.Cases[0].ID }},
		{"missing-source", func(m *VisualEvaluationManifest) { m.Assets[0].Source = "" }},
		{"unknown-asset", func(m *VisualEvaluationManifest) { m.Cases[1].References[0].AssetID = "missing" }},
		{"unknown-role", func(m *VisualEvaluationManifest) { m.Cases[1].References[0].Role = "guess" }},
		{"wrong-surface", func(m *VisualEvaluationManifest) { m.Cases[1].Surface = "krea2-generation" }},
		{"image-count", func(m *VisualEvaluationManifest) { m.Cases[6].Video.ImageCount = 2 }},
		{"caption-two-images", func(m *VisualEvaluationManifest) {
			m.Cases[9].References = append(m.Cases[9].References, m.Cases[9].References[0])
		}},
		{"empty-rubric", func(m *VisualEvaluationManifest) { m.Cases[0].Rubric = []string{" "} }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()
			if err := os.CopyFS(directory, os.DirFS("testdata/visual-v1")); err != nil {
				t.Fatal(err)
			}
			data, _ := json.Marshal(original.manifest)
			var manifest VisualEvaluationManifest
			if err := json.Unmarshal(data, &manifest); err != nil {
				t.Fatal(err)
			}
			test.mutate(&manifest)
			data, _ = json.Marshal(manifest)
			if err := os.WriteFile(filepath.Join(directory, "manifest.json"), data, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadVisualEvaluation(directory); err == nil {
				t.Fatal("accepted invalid corpus")
			}
		})
	}
}

func TestVisualRequestDoesNotLeakAnnotationsAndUsesExactImages(t *testing.T) {
	suite := loadVisualTestSuite(t)
	base, _ := url.Parse("http://127.0.0.1:1")
	client := NewClient(base, "offline-test")
	for _, item := range suite.manifest.Cases {
		body, _, err := suite.prepare(client, item, true)
		if err != nil {
			t.Fatal(err)
		}
		var request chatRequest
		if err := json.Unmarshal(body, &request); err != nil {
			t.Fatal(err)
		}
		var images []string
		for _, message := range request.Messages {
			images = append(images, message.Images...)
		}
		if len(images) != len(item.References) {
			t.Fatalf("%s images=%d", item.ID, len(images))
		}
		for i, ref := range item.References {
			if images[i] != base64.StdEncoding.EncodeToString(suite.images[ref.AssetID]) {
				t.Fatalf("%s changed image/order", item.ID)
			}
		}
		for _, asset := range suite.manifest.Assets {
			for _, forbidden := range append(append(append([]string{asset.Source, asset.Path, asset.Author}, asset.Visible...), asset.Ambiguous...), asset.Unsupported...) {
				if bytes.Contains(body, []byte(forbidden)) {
					t.Fatalf("%s leaked annotation %q", item.ID, forbidden)
				}
			}
		}
		for _, rubric := range item.Rubric {
			if bytes.Contains(body, []byte(rubric)) {
				t.Fatal("leaked rubric")
			}
		}
		if item.Surface == "lora-caption" && request.Think {
			t.Fatal("caption unexpectedly enabled reasoning")
		}
		clear(body)
	}
	copy := suite.references(suite.manifest.Cases[1])
	clear(copy[0].Image)
	if visualHash(suite.images["01"]) != suite.manifest.Assets[0].SHA256 {
		t.Fatal("mutable image alias")
	}
}

func TestVisualFingerprintIncludesRubricAndReferenceRoles(t *testing.T) {
	requireVisualEvaluationAsset(t)
	original := loadVisualTestSuite(t)
	for _, change := range []string{"rubric", "role"} {
		directory := t.TempDir()
		if err := os.CopyFS(directory, os.DirFS("testdata/visual-v1")); err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(original.manifest)
		var manifest VisualEvaluationManifest
		_ = json.Unmarshal(data, &manifest)
		if change == "rubric" {
			manifest.Cases[0].Rubric[0] += " Revised."
		} else {
			manifest.Cases[2].References[1].Role = ImageReferenceStyle
		}
		data, _ = json.Marshal(manifest)
		if err := os.WriteFile(filepath.Join(directory, "manifest.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		updated, err := LoadVisualEvaluation(directory)
		if err != nil {
			t.Fatal(err)
		}
		if updated.Fingerprint() == original.Fingerprint() {
			t.Fatalf("%s not fingerprinted", change)
		}
	}
}

func TestVisualCorpusRejectsCorruptImageEvenWithMatchingHash(t *testing.T) {
	requireVisualEvaluationAsset(t)
	suite := loadVisualTestSuite(t)
	directory := t.TempDir()
	if err := os.CopyFS(directory, os.DirFS("testdata/visual-v1")); err != nil {
		t.Fatal(err)
	}
	data := suite.images["01"][:len(suite.images["01"])/2]
	suite.manifest.Assets[0].SHA256 = visualHash(data)
	if err := os.WriteFile(filepath.Join(directory, "images", "01.jpg"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	manifest, _ := json.Marshal(suite.manifest)
	if err := os.WriteFile(filepath.Join(directory, "manifest.json"), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadVisualEvaluation(directory); err == nil || !strings.Contains(err.Error(), "corrupt JPEG") {
		t.Fatalf("accepted truncated image: %v", err)
	}
}

func TestVisualCorpusRejectsEscapingSymlink(t *testing.T) {
	requireVisualEvaluationAsset(t)
	suite := loadVisualTestSuite(t)
	directory := t.TempDir()
	if err := os.CopyFS(directory, os.DirFS("testdata/visual-v1")); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.jpg")
	if err := os.WriteFile(outside, suite.images["01"], 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(directory, "linked.jpg")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	suite.manifest.Assets[0].Path = "linked.jpg"
	manifest, _ := json.Marshal(suite.manifest)
	if err := os.WriteFile(filepath.Join(directory, "manifest.json"), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadVisualEvaluation(directory); err == nil {
		t.Fatal("read image outside corpus root")
	}
}

func TestVisualRunCollectsButNeverAutoPassesQuality(t *testing.T) {
	suite := loadVisualTestSuite(t)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request chatRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			http.Error(w, "decode", 400)
			return
		}
		item := suite.manifest.Cases[calls]
		calls++
		var value any
		if item.Surface == "lora-caption" {
			value = map[string]any{"caption": item.Trigger + ", an intentionally generic test caption."}
		} else {
			refs := expectedReferenceMap(item.Mode, suite.references(item), item.Video)
			entries := []map[string]string{}
			keyed := map[string]map[string]string{}
			for _, ref := range refs {
				entries = append(entries, map[string]string{"id": ref.Identifier, "summary": "An intentionally generic observation.", "use": "Use the assigned role."})
				keyed[ref.Identifier] = map[string]string{"summary": "An intentionally generic observation.", "use": "Use the assigned role."}
			}
			var outputReferences any = entries
			if _, ok := request.Format.(map[string]any); ok {
				outputReferences = keyed
			}
			value = map[string]any{"prompt": "An intentionally generic test prompt.", "references": outputReferences}
		}
		content, _ := json.Marshal(value)
		_ = json.NewEncoder(w).Encode(chatResponse{Done: true, Message: Message{Role: "assistant", Content: string(content)}, PromptEvalCount: 3, EvalCount: 5})
	}))
	defer server.Close()
	base, _ := url.Parse(server.URL)
	report := RunVisualEvaluation(context.Background(), NewClient(base, "test"), suite, "test", "mock-only", true, nil)
	if err := ValidateVisualReport(suite, report); err != nil {
		t.Fatal(err)
	}
	if calls != 12 || len(report.Cases) != 12 || report.QualityStatus != "needs_review" {
		t.Fatalf("calls=%d report=%+v", calls, report)
	}
	for _, row := range report.Cases {
		if row.Status != "response_received" || row.QualityStatus != "needs_review" || row.Execution != ExecutionCompleted || row.Usage.PromptTokens != 3 || len(row.RequestSHA256) != 64 {
			t.Fatalf("bad row %+v", row)
		}
		if row.Surface == "minimax-references" && (row.AudioInput != "presence_metadata_only" || row.VideoInput != "presence_metadata_only") {
			t.Fatal("invented analyzed modalities")
		}
	}
}

func TestVisualRunStopsAfterUnknownExecutionOrCancellation(t *testing.T) {
	suite := loadVisualTestSuite(t)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; http.Error(w, "unknown runtime", 504) }))
	defer server.Close()
	base, _ := url.Parse(server.URL)
	client := NewClient(base, "test")
	report := RunVisualEvaluation(context.Background(), client, suite, "test", "mock", false, nil)
	if calls != 1 || report.Cases[0].Status != "error" || report.Cases[0].Execution != ExecutionUnconfirmed {
		t.Fatalf("unexpected calls/report: %d %+v", calls, report.Cases[0])
	}
	for _, row := range report.Cases[1:] {
		if row.Status != "not_run" {
			t.Fatal("continued after uncertain request")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	report = RunVisualEvaluation(ctx, client, suite, "test", "cancelled", false, nil)
	if calls != 1 {
		t.Fatal("dispatched after cancellation")
	}
	for _, row := range report.Cases {
		if row.Status != "not_run" {
			t.Fatal("lost cancelled row")
		}
	}
}
