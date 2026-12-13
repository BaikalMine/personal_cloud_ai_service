package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"ai-access-gateway/internal/config"
	"ai-access-gateway/internal/mediaprobe"
)

// One-shot QA against an isolated ComfyUI installation, using its Gateway fence.
func TestAIHubMotionLiveComparison(t *testing.T) {
	dir := os.Getenv("H3_MOTION_APPROVED_OUTPUT")
	if dir == "" {
		t.Skip("explicit staging opt-in required")
	}
	if !filepath.IsAbs(dir) {
		t.Fatal("use an absolute path to the private staging directory")
	}
	held, err := os.Open(filepath.Join(dir, "staging-source.json"))
	if err != nil {
		t.Fatal("cannot open the private staging source manifest")
	}
	approved, err := decodeMotionStagingSource(held)
	_ = held.Close()
	if err != nil {
		t.Fatal(err)
	}
	promptReceipt, err := os.Open(filepath.Join(dir, "assistant-prompt.json"))
	if err != nil {
		t.Fatal("a fresh prompt from the local assistant is required")
	}
	assistant, err := decodeMotionAssistantPrompt(promptReceipt)
	_ = promptReceipt.Close()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil || !motionBenchmarkIsStaging(cfg) {
		t.Fatal("an isolated H3 QA database, dedicated test executors and native ComfyUI GPU admission are required")
	}
	ownerID, err := strconv.ParseInt(os.Getenv("H3_MOTION_STAGING_OWNER_ID"), 10, 64)
	if err != nil || ownerID <= 0 {
		t.Fatal("the isolated Gateway operator ID must be configured explicitly")
	}
	// This isolated executor has no Ollama, Harness or training service. Do not
	// fall back to the host defaults used by a full Gateway installation.
	cfg.OllamaUpstream = nil
	cfg.LoraTrainingAgentURL = nil
	ctx, cancel := context.WithTimeout(context.Background(), 39*time.Minute)
	defer cancel()
	a, owner := openFencedComparisonWithConfig(t, ctx, cfg, ownerID)
	if a.probeComfyGPUGuard(ctx) != nil {
		t.Fatal("the native ComfyUI GPU admission guard could not be verified")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Fatal("ffprobe is required to verify benchmark output")
	}
	source, err := resolveMotionStagingSource(ctx, a, owner.ID, approved)
	if err != nil {
		t.Fatal(err)
	}
	source.Prompt = assistant.Prompt
	catalog := a.harnessUltraExecutorCatalog(ctx)
	if !catalog.Online {
		t.Fatal("live ComfyUI schema is unavailable")
	}
	only := os.Getenv("H3_MOTION_COMPARE_ONLY")
	var variants []kreaLiveVariant
	for _, tc := range motionBenchmarkCases() {
		if only != "" && tc.name != only {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, tc.name+".attempt.json")); !os.IsNotExist(err) {
			t.Fatal("selected variant already attempted; reconcile its executor ID before rerunning")
		}
		id, err := kreaComparisonUUID()
		if err != nil {
			t.Fatal(err)
		}
		prefix := "harness-ultra/" + id + "/" + tc.name
		graph := buildMotionBenchmarkGraph(t, source, catalog.ObjectInfo.Info, catalog.ObjectInfo.Schema, tc, prefix)
		variants = append(variants, kreaLiveVariant{name: tc.name, id: id, data: graph})
	}
	if len(variants) == 0 {
		t.Fatal("unknown benchmark variant")
	}
	fmt.Printf("PREFLIGHT_OK variants=%d miner=running\n", len(variants))
	if os.Getenv("H3_MOTION_PREFLIGHT_ONLY") == "true" {
		return
	}
	for _, v := range variants {
		passed := t.Run(v.name, func(t *testing.T) {
			journal, err := os.OpenFile(filepath.Join(dir, v.name+".attempt.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				t.Fatal(err)
			}
			err = json.NewEncoder(journal).Encode(map[string]any{"name": v.name, "prompt_id": v.id, "recorded_utc": time.Now().UTC()})
			closeErr := journal.Close()
			if err != nil || closeErr != nil {
				t.Fatal("cannot persist benchmark attempt")
			}
			if !runFencedComparison(t, ctx, a, owner, v, "h3-motion", "h3-motion", 9*time.Minute, func(settle context.Context, start time.Time) {
				collectMotionBenchmark(t, settle, a, dir, start, v)
			}) {
				cancel()
			}
		})
		if !passed || ctx.Err() != nil {
			t.Fatal("no additional variants submitted after a failed or unconfirmed attempt")
		}
	}
}

type motionStagingSource struct {
	Image     string `json:"image"`
	Video     string `json:"video"`
	ImageHash string `json:"image_sha256"`
	VideoHash string `json:"video_sha256"`
	Seed      *int64 `json:"seed"`
}

type motionAssistantPrompt struct {
	JobID  string `json:"assistant_job_id"`
	Model  string `json:"assistant_model"`
	Prompt string `json:"prompt"`
}

func decodeMotionAssistantPrompt(r io.Reader) (motionAssistantPrompt, error) {
	var receipt motionAssistantPrompt
	data, err := io.ReadAll(io.LimitReader(r, 24577))
	if err != nil || len(data) > 24576 {
		return receipt, errors.New("invalid assistant receipt size")
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	var extra json.RawMessage
	if dec.Decode(&receipt) != nil || dec.Decode(&extra) != io.EOF || receipt.Model != "huihui_ai/gemma-4-abliterated:31b" ||
		!regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(receipt.JobID) {
		return receipt, errors.New("receipt must identify the completed local Gemma prompt")
	}
	if n := utf8.RuneCountInString(receipt.Prompt); n < 50 || n > 4000 || receipt.Prompt != strings.TrimSpace(receipt.Prompt) ||
		regexp.MustCompile(`(?i)<\s*(?:video|picture|audio)\b`).MatchString(receipt.Prompt) {
		return receipt, errors.New("the common assistant prompt may not bind to a branch-specific media slot")
	}
	return receipt, nil
}

func TestAIHubMotionAssistantPromptIsSharedAcrossMethods(t *testing.T) {
	const shared = "One adult performer follows the supplied body motions in one uninterrupted full-body shot."
	const localModel = "huihui_ai/gemma-4-abliterated:31b"
	encode := func(model, prompt string) string {
		return fmt.Sprintf(`{"assistant_job_id":%q,"assistant_model":%q,"prompt":%q}`, strings.Repeat("f", 32), model, prompt)
	}
	receipt, err := decodeMotionAssistantPrompt(strings.NewReader(encode(localModel, shared)))
	if err != nil || receipt.Prompt != shared {
		t.Fatalf("common assistant receipt rejected: %v", err)
	}
	for _, bad := range []string{encode("unexpected-model", shared), encode(localModel, shared+" <Video 1>"), encode(localModel, "short")} {
		if _, err := decodeMotionAssistantPrompt(strings.NewReader(bad)); err == nil {
			t.Fatal("invalid assistant receipt accepted")
		}
	}
	for _, method := range []string{"motion_transfer", aiHubPoseTask} {
		in := aiHubTestInput(t)
		in.PresetID, in.AIHubTask, in.Positive = aiHubMotionWorkflowID, method, receipt.Prompt
		in.ReferenceMetadata[0].Role = "identity"
		if method == aiHubPoseTask {
			in.ModelName, in.AIHubSteps = "MiniMax_H3_Ref2VA_pruned_int8_convrot.safetensors", 20
			in.AIHubPoseDetector, in.AIHubPoseModel, in.AIHubPosePatch = aiHubPoseDetectorWeights, aiHubPoseCheckpoint, aiHubPoseControlWeights
			in.AIHubOutputFrames = 120
		}
		if err := normalizeAIHub(&in); err != nil {
			t.Fatal(err)
		}
		graph, err := buildAIHubPrompt(in)
		if err != nil {
			t.Fatal(err)
		}
		compiled := graph["7"].(map[string]any)["inputs"].(map[string]any)["prompt"].(string)
		if !strings.HasSuffix(compiled, "\n\n"+shared) || strings.Contains(compiled, "<Video 1>") != (method == "motion_transfer") {
			t.Fatal("different creative text or incorrect input tags across motion methods")
		}
	}
}

func decodeMotionStagingSource(r io.Reader) (motionStagingSource, error) {
	var approved motionStagingSource
	data, err := io.ReadAll(io.LimitReader(r, 8193))
	if err != nil || len(data) > 8192 {
		return approved, errors.New("staging source manifest exceeds its size limit")
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	var extra json.RawMessage
	digest := regexp.MustCompile(`^[0-9a-f]{64}$`)
	if dec.Decode(&approved) != nil || dec.Decode(&extra) != io.EOF || approved.Seed == nil || *approved.Seed < 0 ||
		approved.Image == approved.Video || !digest.MatchString(approved.ImageHash) || !digest.MatchString(approved.VideoHash) {
		return approved, errors.New("staging source must pin exactly two uploads, their SHA-256 hashes and the comparison seed")
	}
	for _, name := range []string{approved.Image, approved.Video} {
		normalized, err := normalizeComfyDataPath(name, false)
		if err != nil || name != normalized || !strings.Contains(normalized, "/") {
			return approved, errors.New("staging source contains an invalid upload path")
		}
	}
	return approved, nil
}

func motionBenchmarkIsStaging(cfg config.Config) bool {
	db, err := url.Parse(cfg.DatabaseURL)
	return err == nil && (db.Scheme == "postgres" || db.Scheme == "postgresql") &&
		db.Hostname() == "h3-motion-postgres" && db.Path == "/h3_motion_qa" && db.RawQuery == "sslmode=disable" &&
		cfg.PublicURL != nil && cfg.PublicURL.Hostname() == "h3-motion-stage.test" &&
		cfg.ComfyUIUpstream != nil && cfg.ComfyUIUpstream.Hostname() == "h3-motion-comfy" &&
		cfg.MiningAgentURL != nil && cfg.MiningAgentURL.Hostname() == "h3-motion-miner" && cfg.ComfyGPUGuardRequired &&
		!cfg.Harness.Enabled() && !cfg.OllamaGPUGuardRequired
}

func TestAIHubMotionStagingRejectsProductionConfiguration(t *testing.T) {
	stage := config.Config{
		DatabaseURL:           "postgres://fixture:fixture@h3-motion-postgres:5432/h3_motion_qa?sslmode=disable",
		PublicURL:             &url.URL{Scheme: "http", Host: "h3-motion-stage.test:8090"},
		ComfyUIUpstream:       &url.URL{Scheme: "http", Host: "h3-motion-comfy:8188"},
		MiningAgentURL:        &url.URL{Scheme: "http", Host: "h3-motion-miner:8092"},
		ComfyGPUGuardRequired: true,
	}
	if !motionBenchmarkIsStaging(stage) {
		t.Fatal("staging topology rejected")
	}
	for name, change := range map[string]func(*config.Config){
		"shared database":    func(c *config.Config) { c.DatabaseURL = strings.Replace(c.DatabaseURL, "h3-motion-postgres", "db", 1) },
		"wrong database":     func(c *config.Config) { c.DatabaseURL = strings.Replace(c.DatabaseURL, "/h3_motion_qa", "/gateway", 1) },
		"non-staging origin": func(c *config.Config) { c.PublicURL = &url.URL{Scheme: "https", Host: "gateway.example"} },
		"shared ComfyUI": func(c *config.Config) {
			c.ComfyUIUpstream = &url.URL{Scheme: "http", Host: "host.docker.internal:8188"}
		},
		"shared mining agent": func(c *config.Config) { c.MiningAgentURL = &url.URL{Scheme: "http", Host: "host.docker.internal:8092"} },
		"fallback admission":  func(c *config.Config) { c.ComfyGPUGuardRequired = false },
	} {
		t.Run(name, func(t *testing.T) {
			cfg := stage
			change(&cfg)
			if motionBenchmarkIsStaging(cfg) {
				t.Fatal("unsafe staging configuration accepted")
			}
		})
	}
}

func TestAIHubMotionStagingSourcePinsOnlyTwoUploads(t *testing.T) {
	const image = "gateway-input/h3-test/portrait.png"
	const video = "gateway-input/h3-test/motion.mp4"
	valid := fmt.Sprintf(`{"image":%q,"video":%q,"image_sha256":%q,"video_sha256":%q,"seed":0}`, image, video, strings.Repeat("a", 64), strings.Repeat("b", 64))
	approved, err := decodeMotionStagingSource(strings.NewReader(valid))
	if err != nil || approved.Image != image || approved.Video != video || *approved.Seed != 0 {
		t.Fatalf("valid fixed-seed staging source rejected: %v", err)
	}
	for name, data := range map[string]string{
		"extra reference": strings.Replace(valid, `,"seed":`, `,"extra":"third.png","seed":`, 1),
		"job history":     strings.Replace(valid, `,"seed":`, `,"source_job":"another-user","seed":`, 1),
		"missing seed":    strings.TrimSuffix(valid, `,"seed":0}`) + "}",
		"bad hash":        strings.Replace(valid, strings.Repeat("b", 64), "not-a-hash", 1),
		"local escape":    strings.Replace(valid, video, "../motion.mp4", 1),
		"duplicate input": strings.Replace(valid, video, image, 1),
		"trailing record": valid + " null",
		"oversized":       valid + strings.Repeat(" ", 8192),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeMotionStagingSource(strings.NewReader(data)); err == nil {
				t.Fatal("invalid staging source accepted")
			}
		})
	}
}

func resolveMotionStagingSource(ctx context.Context, a *App, ownerID int64, approved motionStagingSource) (motionBenchmarkSource, error) {
	src := motionBenchmarkSource{Image: approved.Image, Video: approved.Video, Seed: *approved.Seed}
	if a.validateGenerationImage(src.Image, ownerID) != nil ||
		a.validateGenerationVideo(src.Video, ownerID) != nil {
		return src, errors.New("selected inputs are outside the staging account's upload namespace")
	}
	imageFolder, imageFile := path.Split(src.Image)
	videoFolder, videoFile := path.Split(src.Video)
	image, imageErr := a.store.ComfyInputAssetByPathForUser(ctx, ownerID, imageFile, strings.TrimSuffix(imageFolder, "/"))
	video, videoErr := a.store.ComfyInputAssetByPathForUser(ctx, ownerID, videoFile, strings.TrimSuffix(videoFolder, "/"))
	if imageErr != nil || videoErr != nil {
		return src, errors.New("one of the two staging uploads is unavailable or expired")
	}
	size, checksum, err := a.comfyStoredInputFingerprint(ctx, comfyUploadAsset{Filename: image.Filename, Subfolder: image.Subfolder})
	if err != nil || size != image.SizeBytes || checksum != approved.ImageHash {
		return src, errors.New("staging image differs from the approved original")
	}
	if err := a.withInputVideo(ctx, src.Video, func(probe context.Context, file, mime string) error {
		seconds, measurement, err := probeVideoReferenceTiming(probe, file, mime)
		if err != nil || measurement.SizeBytes != video.SizeBytes || measurement.SHA256 != approved.VideoHash || seconds < 5 {
			return errors.New("approved staging video could not supply the five-second pilot")
		}
		src.Media = measurement
		return nil
	}); err != nil {
		return src, errors.New("cannot verify the approved staging video before dispatch")
	}
	return src, nil
}

func collectMotionBenchmark(t *testing.T, ctx context.Context, a *App, dir string, start time.Time, v kreaLiveVariant) {
	t.Helper()
	body, status, err := a.ultraComfy(ctx, http.MethodGet, "/history/"+v.id, nil, nil, "", nil)
	var history map[string]struct {
		Outputs map[string]struct {
			Legacy []generationOutput `json:"gifs"`
			Videos []generationOutput `json:"videos"`
		} `json:"outputs"`
		Status struct {
			State     string            `json:"status_str"`
			Completed bool              `json:"completed"`
			Messages  []json.RawMessage `json:"messages"`
		} `json:"status"`
	}
	if err != nil || status != 200 || json.Unmarshal(body, &history) != nil {
		t.Fatal("unable to verify executor terminal history")
	}
	entry := history[v.id]
	if !entry.Status.Completed || entry.Status.State != "success" {
		for _, m := range entry.Status.Messages {
			var event []json.RawMessage
			if json.Unmarshal(m, &event) != nil || len(event) != 2 || string(event[0]) != `"execution_error"` {
				continue
			}
			var fault struct {
				NodeID string `json:"node_id"`
				Class  string `json:"node_type"`
				Type   string `json:"exception_type"`
			}
			if json.Unmarshal(event[1], &fault) == nil {
				t.Logf("execution failure: node=%s class=%s type=%s", fault.NodeID, fault.Class, fault.Type)
			}
		}
		t.Fatal("benchmark video did not render; miner was restored")
	}
	out := entry.Outputs["90"]
	files := out.Videos
	if len(files) == 0 {
		files = out.Legacy
	}
	if len(files) != 1 {
		t.Fatal("expected exactly one MP4 from the test node")
	}
	media := files[0]
	if media.Type != "output" || strings.ReplaceAll(media.Subfolder, "\\", "/") != "harness-ultra/"+v.id ||
		path.Base(media.Filename) != media.Filename || strings.ContainsAny(media.Filename, "\\:\x00") ||
		!strings.HasSuffix(strings.ToLower(media.Filename), ".mp4") {
		t.Fatal("unexpected benchmark output location")
	}
	data, status, err := a.ultraComfy(ctx, http.MethodGet, "/view", url.Values{
		"filename": {media.Filename}, "subfolder": {media.Subfolder}, "type": {"output"},
	}, nil, "", nil)
	if err != nil || status != 200 || len(data) == 0 {
		t.Fatal("unable to read the bounded benchmark MP4")
	}
	file := filepath.Join(dir, v.name+".mp4")
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	meta, err := mediaprobe.Probe(ctx, file, "video/mp4")
	duration, durationErr := strconv.ParseFloat(meta.DurationSeconds, 64)
	if err != nil || durationErr != nil || meta.Width != 384 || meta.Height != 704 || meta.Codec != "h264" || meta.AverageFPS != "24/1" || math.Abs(duration-5) > 0.01 {
		t.Fatalf("unexpected benchmark media metadata: %dx%d %s %s fps %s s", meta.Width, meta.Height, meta.Codec, meta.AverageFPS, meta.DurationSeconds)
	}
	finished := time.Now().UTC()
	result, err := json.MarshalIndent(map[string]any{"case": v.name, "prompt_id": v.id,
		"submitted_utc": start.UTC(), "verified_utc": finished, "wall_seconds": finished.Sub(start).Seconds(),
		"miner_resumed": true, "media": meta}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, v.name+".result.json"), result, 0600); err != nil {
		t.Fatal(err)
	}
	fmt.Printf("VIDEO %s %dx%d %s fps %s seconds\n", v.name, meta.Width, meta.Height, meta.AverageFPS, meta.DurationSeconds)
}
