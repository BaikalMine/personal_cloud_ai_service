package promptassistant

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"io"
	"io/fs"
	"net/url"
	"os"
	"strings"
	"time"
)

type VisualAsset struct {
	ID          string   `json:"id"`
	Path        string   `json:"path"`
	SHA256      string   `json:"sha256"`
	Width       int      `json:"width"`
	Height      int      `json:"height"`
	Author      string   `json:"author"`
	Source      string   `json:"source"`
	Download    string   `json:"download"`
	License     string   `json:"license"`
	LicenseURL  string   `json:"license_url"`
	Changes     string   `json:"changes"`
	Visible     []string `json:"visible"`
	Ambiguous   []string `json:"ambiguous"`
	Unsupported []string `json:"unsupported"`
}

type VisualReference struct {
	AssetID string             `json:"asset_id"`
	Role    ImageReferenceRole `json:"role"`
}

type VisualEvaluationCase struct {
	ID         string            `json:"id"`
	Surface    string            `json:"surface"`
	Mode       Mode              `json:"mode"`
	Profile    Profile           `json:"profile"`
	Prompt     string            `json:"prompt"`
	References []VisualReference `json:"references"`
	Video      VideoContext      `json:"video"`
	Trigger    string            `json:"trigger"`
	Concept    string            `json:"concept"`
	Rubric     []string          `json:"rubric"`
}

type VisualEvaluationManifest struct {
	SchemaVersion    int                    `json:"schema_version"`
	SuiteID          string                 `json:"suite_id"`
	AnnotationStatus string                 `json:"annotation_status"`
	Assets           []VisualAsset          `json:"assets"`
	Cases            []VisualEvaluationCase `json:"cases"`
}

// Keep the validated manifest and bytes private so a run cannot silently change
// the corpus after its fingerprint has been computed.
type VisualEvaluationSuite struct {
	manifest    VisualEvaluationManifest
	images      map[string][]byte
	fingerprint string
}

func (s *VisualEvaluationSuite) Fingerprint() string { return s.fingerprint }
func (s *VisualEvaluationSuite) CaseCount() int      { return len(s.manifest.Cases) }
func (s *VisualEvaluationSuite) ID() string          { return s.manifest.SuiteID }

func visualHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func LoadVisualEvaluation(directory string) (*VisualEvaluationSuite, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	read := func(name string, limit int64) ([]byte, error) {
		if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") {
			return nil, errors.New("invalid corpus path")
		}
		file, err := root.Open(name)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, limit+1))
		if err == nil && int64(len(data)) > limit {
			err = errors.New("corpus file exceeds size limit")
		}
		return data, err
	}
	data, err := read("manifest.json", 1<<20)
	if err != nil {
		return nil, err
	}
	var manifest VisualEvaluationManifest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, errors.New("trailing corpus JSON")
	}
	if manifest.SchemaVersion != 1 || manifest.SuiteID == "" || manifest.AnnotationStatus != "provisional-agent-reviewed" || len(manifest.Assets) == 0 || len(manifest.Assets) > 32 || len(manifest.Cases) == 0 || len(manifest.Cases) > 100 {
		return nil, errors.New("invalid visual corpus header")
	}
	suite := &VisualEvaluationSuite{manifest: manifest, images: make(map[string][]byte)}
	paths := make(map[string]bool)
	total := 0
	for _, asset := range manifest.Assets {
		if asset.ID == "" || suite.images[asset.ID] != nil || paths[strings.ToLower(asset.Path)] || asset.Author == "" || asset.License == "" || asset.Changes == "" || len(asset.Visible) == 0 || len(asset.Ambiguous) == 0 || len(asset.Unsupported) == 0 {
			return nil, fmt.Errorf("invalid/duplicate asset %q or missing attribution/rubric", asset.ID)
		}
		for _, value := range []string{asset.Source, asset.Download, asset.LicenseURL} {
			u, err := url.Parse(value)
			if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
				return nil, fmt.Errorf("invalid source URL for %s", asset.ID)
			}
		}
		data, err := read(asset.Path, 4<<20)
		if err != nil {
			return nil, fmt.Errorf("asset %s: %w", asset.ID, err)
		}
		total += len(data)
		if total > 32<<20 || visualHash(data) != asset.SHA256 {
			return nil, fmt.Errorf("asset %s: size or SHA256 mismatch", asset.ID)
		}
		config, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || format != "jpeg" || config.Width != asset.Width || config.Height != asset.Height || config.Width <= 0 || config.Height <= 0 || config.Width > 2048 || config.Height > 2048 {
			return nil, fmt.Errorf("asset %s: invalid JPEG dimensions", asset.ID)
		}
		if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
			return nil, fmt.Errorf("asset %s: corrupt JPEG: %w", asset.ID, err)
		}
		suite.images[asset.ID] = data
		paths[strings.ToLower(asset.Path)] = true
	}
	ids := make(map[string]bool)
	base, _ := url.Parse("http://127.0.0.1:1")
	client := NewClient(base, "offline-validation")
	for _, item := range manifest.Cases {
		if item.ID == "" || ids[item.ID] || len(item.Rubric) == 0 || len(item.References) > 4 {
			return nil, fmt.Errorf("invalid/duplicate case %q", item.ID)
		}
		ids[item.ID] = true
		for _, criterion := range item.Rubric {
			if strings.TrimSpace(criterion) == "" {
				return nil, fmt.Errorf("empty rubric in %s", item.ID)
			}
		}
		for _, ref := range item.References {
			if suite.images[ref.AssetID] == nil {
				return nil, fmt.Errorf("case %s: unknown asset %q", item.ID, ref.AssetID)
			}
			switch ref.Role {
			case ImageReferenceBaseScene, ImageReferenceIdentity, ImageReferenceWardrobeObject, ImageReferencePoseComposition, ImageReferenceStyle, ImageReferenceBackground, ImageReferenceDetails:
			default:
				return nil, fmt.Errorf("case %s: unknown reference role", item.ID)
			}
		}
		if err := validateVisualSurface(item); err != nil {
			return nil, fmt.Errorf("case %s: %w", item.ID, err)
		}
		body, _, err := suite.prepare(client, item, false)
		clear(body)
		if err != nil {
			return nil, fmt.Errorf("case %s: %w", item.ID, err)
		}
	}
	canonical, err := json.Marshal(manifest)
	if err != nil {
		return nil, err
	}
	suite.fingerprint = visualHash(canonical)
	return suite, nil
}

func validateVisualSurface(c VisualEvaluationCase) error {
	count := len(c.References)
	valid := false
	switch c.Surface {
	case "krea2-generation":
		valid = c.Mode == ModeTextToImage && c.Profile == ProfileWorkflowDefault && count == 0
	case "krea2-edit":
		valid = c.Mode == ModeImageToImage && c.Profile == ProfileWorkflowDefault && count > 0
	case "flux2-edit":
		valid = c.Mode == ModeImageToImage && c.Profile == ProfileFluxEdit && count > 0
	case "minimax-text", "minimax-first", "minimax-first-last":
		want := map[string]int{"minimax-text": 0, "minimax-first": 1, "minimax-first-last": 2}[c.Surface]
		valid = c.Mode == ModeTextToVideo && c.Profile == ProfileMiniMaxH3FL2VA && c.Video.Mode == VideoModeFL2VA && count == want && !c.Video.AudioReference && !c.Video.VideoReference
	case "minimax-references":
		valid = c.Mode == ModeTextToVideo && c.Profile == ProfileMiniMaxH3REF2VA && c.Video.Mode == VideoModeREF2VA
	case "lora-caption":
		valid = count == 1 && c.Mode == "" && c.Profile == "" && c.Prompt == "" && c.Trigger != "" && c.Concept != ""
	}
	if c.Mode == ModeTextToVideo {
		valid = valid && c.Video.ImageCount == count && (c.Video.DurationSeconds == 5 || c.Video.DurationSeconds == 10 || c.Video.DurationSeconds == 15)
	} else {
		valid = valid && c.Video.Mode == "" && c.Video.DurationSeconds == 0 && c.Video.ImageCount == 0 && !c.Video.AudioReference && !c.Video.VideoReference && c.Video.AIHubMode == "" && c.Video.AudioSource == "" && c.Video.AudioPrompt == "" && !c.Video.VoiceReference && len(c.Video.VideoStoryboard) == 0 && len(c.Video.VideoStoryboards) == 0 && len(c.Video.VideoStoryboardTimes) == 0 && c.Video.VideoStart == 0 && c.Video.VideoSampleDuration == 0 && c.Video.AIHubTask == "" && !c.Video.AIHubT8
	}
	if c.Surface != "lora-caption" {
		valid = valid && c.Trigger == "" && c.Concept == ""
	}
	if !valid {
		return errors.New("surface and request contract disagree")
	}
	return nil
}

func (s *VisualEvaluationSuite) references(c VisualEvaluationCase) []ImageReference {
	refs := make([]ImageReference, len(c.References))
	for i, ref := range c.References {
		refs[i] = ImageReference{Number: i + 1, Role: ref.Role, MIMEType: "image/jpeg", Image: bytes.Clone(s.images[ref.AssetID])}
	}
	return refs
}

// Only request fields enter the production preparation methods. Attribution,
// filenames, visible facts, ambiguities, and scoring rubrics never enter chat.
func (s *VisualEvaluationSuite) prepare(client *Client, c VisualEvaluationCase, think bool) ([]byte, RequestPolicy, error) {
	refs := s.references(c)
	defer func() {
		for _, ref := range refs {
			clear(ref.Image)
		}
	}()
	if c.Surface == "lora-caption" {
		prepared, err := client.PrepareCaptionImageWithInstruction(c.Trigger, c.Concept, refs[0].Image, refs[0].MIMEType, loraCaptionInstruction)
		return prepared.Body, prepared.Policy, err
	}
	prepared, err := client.PrepareEnhancement(c.Mode, c.Profile, c.Prompt, refs, c.Video, think)
	return prepared.Body, prepared.Policy, err
}

type VisualCaseReport struct {
	ID            string                   `json:"id"`
	Surface       string                   `json:"surface"`
	Status        string                   `json:"status"`
	QualityStatus string                   `json:"quality_status"`
	RequestSHA256 string                   `json:"request_sha256,omitempty"`
	InputImages   int                      `json:"input_images"`
	AudioInput    string                   `json:"audio_input"`
	VideoInput    string                   `json:"video_input"`
	LatencyMS     int64                    `json:"latency_ms"`
	Output        string                   `json:"output,omitempty"`
	References    []ReferenceUnderstanding `json:"references,omitempty"`
	Usage         Usage                    `json:"usage"`
	Policy        RequestPolicy            `json:"policy"`
	Execution     ExecutionOutcome         `json:"execution"`
	Error         string                   `json:"error,omitempty"`
}

type VisualEvaluationReport struct {
	SchemaVersion    int                `json:"schema_version"`
	SuiteID          string             `json:"suite_id"`
	SuiteFingerprint string             `json:"suite_fingerprint"`
	AnnotationStatus string             `json:"annotation_status"`
	Model            string             `json:"model"`
	Label            string             `json:"label"`
	Think            bool               `json:"think"`
	GeneratedAt      time.Time          `json:"generated_at"`
	QualityStatus    string             `json:"quality_status"`
	Cases            []VisualCaseReport `json:"cases"`
}

func RunVisualEvaluation(ctx context.Context, client *Client, suite *VisualEvaluationSuite, model, label string, think bool, progress func(int, int, string)) VisualEvaluationReport {
	report := VisualEvaluationReport{SchemaVersion: 1, SuiteID: suite.ID(), SuiteFingerprint: suite.Fingerprint(), AnnotationStatus: suite.manifest.AnnotationStatus, Model: model, Label: label, Think: think, GeneratedAt: time.Now().UTC(), QualityStatus: "needs_review"}
	halted := false
	for i, item := range suite.manifest.Cases {
		row := VisualCaseReport{ID: item.ID, Surface: item.Surface, Status: "not_run", QualityStatus: "not_evaluated", InputImages: len(item.References), AudioInput: "none", VideoInput: "none", Execution: ExecutionNotDispatched}
		if item.Video.AudioReference {
			row.AudioInput = "presence_metadata_only"
		}
		if item.Video.VideoReference {
			row.VideoInput = "presence_metadata_only"
		}
		if halted || ctx.Err() != nil {
			report.Cases = append(report.Cases, row)
			continue
		}
		if progress != nil {
			progress(i+1, len(suite.manifest.Cases), item.ID)
		}
		body, policy, err := suite.prepare(client, item, think)
		if err == nil {
			row.RequestSHA256 = visualHash(body)
		}
		clear(body)
		row.Policy = policy
		started := time.Now()
		if err == nil {
			refs := suite.references(item)
			if item.Surface == "lora-caption" {
				var result CaptionResult
				result, err = client.CaptionImage(ctx, item.Trigger, item.Concept, refs[0].Image, refs[0].MIMEType)
				row.Output, row.Usage, row.Execution = result.Caption, result.Usage, result.Execution
			} else {
				var result Result
				result, err = client.EnhanceVideoResult(ctx, item.Mode, item.Profile, item.Prompt, refs, item.Video, think)
				row.Output, row.References, row.Usage, row.Execution = result.Prompt, result.References, result.Usage, result.Execution
			}
			for _, ref := range refs {
				clear(ref.Image)
			}
		}
		row.LatencyMS = time.Since(started).Milliseconds()
		row.Status, row.QualityStatus = "response_received", "needs_review"
		if err != nil {
			row.Status, row.Error, row.QualityStatus = "error", err.Error(), "not_evaluated"
		}
		// A timed-out direct call can still be running remotely. Never dispatch
		// the next case until the operator has resolved that unknown execution.
		if row.Execution == ExecutionUnconfirmed {
			halted = true
		}
		report.Cases = append(report.Cases, row)
	}
	return report
}
