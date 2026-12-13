package gateway

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ai-access-gateway/internal/mediaprobe"
)

type motionBenchmarkSource struct {
	Image  string                 `json:"image"`
	Video  string                 `json:"video"`
	Seed   int64                  `json:"seed"`
	Media  mediaprobe.Measurement `json:"media,omitempty"`
	Prompt string                 `json:"-"`
}

type motionBenchmarkCase struct{ name, detail, mask, task string }

func motionBenchmarkCases() []motionBenchmarkCase {
	return []motionBenchmarkCase{
		{"01-rgb-detailed", "detailed", "none", "motion_transfer"},
		{"02-rgb-compact", "compact", "none", "motion_transfer"},
		{"03-rgb-sapiens", "compact", "sapiens", "motion_transfer"},
		{"04-ref2va-pose", "compact", "none", aiHubPoseTask},
	}
}

// Export candidates without requesting a GPU reservation or dispatching.
func TestAIHubMotionExportBenchmark(t *testing.T) {
	dir := os.Getenv("AIHUB_MOTION_EXPORT_DIR")
	if dir == "" {
		t.Skip("explicit benchmark export only")
	}
	read := func(name string) []byte {
		t.Helper()
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	var source motionBenchmarkSource
	if err := json.Unmarshal(read("source.json"), &source); err != nil || source.Image == "" || source.Video == "" || source.Seed < 0 {
		t.Fatal("benchmark source must include exactly the selected image, video and seed")
	}
	if os.Getenv("H3_MOTION_EXPORT_ASSISTANT_PROMPT") == "true" {
		receipt, err := decodeMotionAssistantPrompt(strings.NewReader(string(read("assistant-prompt.json"))))
		if err != nil {
			t.Fatal(err)
		}
		source.Prompt = receipt.Prompt
	}
	info := decodeTestObjectInfo(t, string(read("schema.json")))
	schema := buildComfySchemaCatalog(info, time.Time{}, "live ComfyUI benchmark schema")
	for _, tc := range motionBenchmarkCases() {
		t.Run(tc.name, func(t *testing.T) {
			graph := buildMotionBenchmarkGraph(t, source, info, schema, tc, "AIHub/MotionQA/"+tc.name)
			data, err := json.Marshal(graph)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, tc.name+".json"), data, 0600); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Export the three product paths for an opt-in run on the installed worker.
func TestAIHubMotionExportProduct(t *testing.T) {
	dir := os.Getenv("AIHUB_MOTION_PRODUCT_DIR")
	if dir == "" {
		t.Skip("explicit product export only")
	}
	read := func(name string) []byte {
		t.Helper()
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	info := decodeTestObjectInfo(t, string(read("product-schema.json")))
	schema := buildComfySchemaCatalog(info, time.Time{}, "live ComfyUI product schema")
	var control map[string]struct {
		Inputs map[string]json.RawMessage `json:"inputs"`
	}
	if err := json.Unmarshal(read("graph.json"), &control); err != nil {
		t.Fatal(err)
	}
	get := func(node, key string, target any) {
		t.Helper()
		if err := json.Unmarshal(control[node].Inputs[key], target); err != nil {
			t.Fatalf("benchmark graph field %s.%s: %v", node, key, err)
		}
	}
	depthAlias := !hasGenerationNodes(info, "GatewayH3LocalDepth")
	if depthAlias {
		for name, node := range decodeTestObjectInfo(t, `{"GatewayH3LocalDepth":{"input":{"required":{"image":["IMAGE"],"model_name":[["depth_anything_v2_vits.pth"]]}},"output":["IMAGE"]}}`) {
			info[name] = node
		}
	}
	for _, name := range []string{"generate-new", "replace-all", "replace-only"} {
		t.Run(name, func(t *testing.T) {
			in := aiHubTestInput(t)
			in.PresetID = aiHubMotionWorkflowID
			in.AIHubFGEnabled, in.AIHubDLSSEnabled, in.VideoRTXEnabled = false, false, false
			get("2", "clip_name", &in.TextEncoder)
			get("3", "vae_name", &in.VAE)
			get("4", "vae_name", &in.AudioVAE)
			get("10", "noise_seed", &in.Seed)
			for _, model := range comfyChoiceStrings(info, "UNETLoader", "unet_name") {
				if strings.EqualFold(path.Base(strings.ReplaceAll(model, "\\", "/")), "10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors") {
					in.ModelName = model
				}
			}
			in.AIHubSteps = 8
			if name == "generate-new" {
				in.AIHubMode, in.AIHubTask = "photo", "reference"
				in.InputVideo, in.InputImage = "", ""
				in.VideoDurationSeconds = 5
				in.Positive = "A red wind-up toy robot rolls forward across a studio tabletop, pauses briefly, then turns. Locked camera, soft daylight."
			} else {
				get("20", "video", &in.InputVideo)
				get("40", "image", &in.InputImage)
				in.ReferenceMetadata[0].Role = "identity"
				in.AIHubMode, in.AIHubMatchDuration, in.AIHubOutputFrames = "video", true, 154
				in.AIHubMaskPrompt = "person"
				in.Positive = "Use <Picture 1> for the performer's appearance. Match the timing and the visible poses. Start in a low position and rise continuously, with no cuts, jumps or extra gestures."
				if name == "replace-only" {
					in.AIHubTask = aiHubCharacterOnlyTask
					in.Positive += " Replace only the performer in <Video 1>. Preserve its background, framing and camera motion."
				} else {
					get("1", "unet_name", &in.ModelName)
					in.AIHubSteps, in.AIHubTask, in.AIHubMotionControl = 20, aiHubPoseTask, "depth_scene"
					in.Positive += " Recreate the entire shot with a clean rehearsal room background."
				}
			}
			if err := normalizeAIHub(&in); err != nil {
				t.Fatal(err)
			}
			if err := resolveAIHubModels(&in, info); err != nil {
				t.Fatal(err)
			}
			graph, err := buildAIHubPrompt(in)
			if err != nil {
				t.Fatal(err)
			}
			if name == "replace-all" && depthAlias {
				node := graph["76"].(map[string]any)
				fields := node["inputs"].(map[string]any)
				node["class_type"] = "LCDepthAnythingV2"
				delete(fields, "model_name")
				fields["model"], fields["resolution"], fields["invert"] = "Depth Anything V2 Small (Apache-2.0)", 518, false
			}
			fields := graph["90"].(map[string]any)["inputs"].(map[string]any)
			fields["filename_prefix"] = "qa-h3-turbo-ab-464b1111/" + name
			if _, ok := fields["save_metadata"]; ok {
				fields["save_metadata"] = false
			}
			if issues := validateComfyPrompt(schema, graph); len(issues) != 0 {
				for _, issue := range issues {
					t.Errorf("node %s %s: %s (%s)", issue.NodeID, issue.ClassType, issue.InputName, issue.Code)
				}
				t.FailNow()
			}
			data, err := json.Marshal(graph)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "product-"+name+".json"), data, 0600); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func buildMotionBenchmarkGraph(t *testing.T, source motionBenchmarkSource, info map[string]comfyNodeInfo, schema comfySchemaCatalog, tc motionBenchmarkCase, prefix string) map[string]any {
	t.Helper()
	resolve := func(node, field, filename string) string {
		t.Helper()
		for _, item := range comfyChoiceStrings(info, node, field) {
			if strings.EqualFold(path.Base(strings.ReplaceAll(item, "\\", "/")), filename) {
				return item
			}
		}
		t.Fatalf("missing required benchmark weight: %s", filename)
		return ""
	}
	in := aiHubTestInput(t)
	in.PresetID = aiHubMotionWorkflowID
	in.ModelName = resolve("UNETLoader", "unet_name", "10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors")
	in.AIHubSteps = 8
	if tc.task == aiHubPoseTask {
		in.ModelName = resolve("UNETLoader", "unet_name", "MiniMax_H3_Ref2VA_pruned_int8_convrot.safetensors")
		in.AIHubSteps = 20
		in.AIHubPoseLoadWidth, in.AIHubPoseLoadHeight = aiHubPoseDecodeSize(source.Media)
	}
	in.TextEncoder = resolve("CLIPLoader", "clip_name", "qwen3vl_32b_minimax_h3_nvfp4_awq.safetensors")
	in.VAE = resolve("VAELoader", "vae_name", "minimax_h3_video_vae_fp16.safetensors")
	in.AudioVAE = resolve("VAELoader", "vae_name", "minimax_h3_audio_vae_fp32.safetensors")
	in.AIHubTask, in.AIHubReferenceDetail, in.AIHubMask = tc.task, tc.detail, tc.mask
	in.InputVideo, in.InputImage, in.Seed = source.Video, source.Image, source.Seed
	in.Width, in.Height = 384, 704
	in.AIHubMatchDuration, in.AIHubOutputFrames = true, 120
	in.ReferenceMetadata[0].Role = "identity"
	in.Positive = source.Prompt
	if in.Positive == "" {
		in.Positive = "Offline schema fixture: one performer follows the motion reference in a static full-body shot."
	}
	if err := normalizeAIHub(&in); err != nil {
		t.Fatal(err)
	}
	if err := resolveAIHubModels(&in, info); err != nil {
		t.Fatal(err)
	}
	graph, err := buildAIHubPrompt(in)
	if err != nil {
		t.Fatal(err)
	}
	graph["90"].(map[string]any)["inputs"].(map[string]any)["filename_prefix"] = prefix
	if issues := validateComfyPrompt(schema, graph); len(issues) != 0 {
		for _, issue := range issues {
			t.Errorf("node %s %s: %s (%s)", issue.NodeID, issue.ClassType, issue.InputName, issue.Code)
		}
		t.FailNow()
	}
	return graph
}
