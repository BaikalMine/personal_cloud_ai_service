package gateway

import (
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestAIHubMotionTransferUsesV3ReferenceWithoutGuide(t *testing.T) {
	in := aiHubTestInput(t)
	in.ModelName = "10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors"
	in.PresetID = aiHubMotionWorkflowID
	in.AIHubSteps = 8
	in.AIHubTask = "motion_transfer"
	in.AIHubReferenceDetail = "compact"
	if err := normalizeAIHub(&in); err != nil || in.ReferenceMetadata[0].Role != "identity" {
		t.Fatalf("single character photo was not assigned automatically: %v", err)
	}
	ambiguous := in
	ambiguous.ReferenceMetadata[0].Role = "base_scene"
	ambiguous.ReferenceImages[0] = "input/other.png"
	if err := normalizeAIHub(&ambiguous); err == nil {
		t.Fatal("multiple photos without an identity role were accepted")
	}
	for _, mask := range []string{"none", "sapiens"} {
		in.AIHubMask = mask
		in.AIHubMaskModel = "seg/sapiens2_1b_seg.safetensors"
		if err := normalizeAIHub(&in); err != nil {
			t.Fatal(err)
		}
		graph, err := buildAIHubPrompt(in)
		if err != nil {
			t.Fatal(err)
		}
		fields := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
		conditioning, resize := fields("7"), fields("30")
		if resize["resize_type.megapixels"] != 0.50 || graph["32"] != nil || graph["52"] != nil ||
			!reflect.DeepEqual(conditioning["ref_videos.ref_video_0"], []any{"31", 0}) ||
			!reflect.DeepEqual(conditioning["ref_images.ref_image_0"], []any{"40", 0}) {
			t.Fatalf("unexpected motion-only RGB wiring for mask %q", mask)
		}
		if mask == "sapiens" && !reflect.DeepEqual(resize["input"], []any{"29", 0}) {
			t.Fatal("mask branch did not feed the reference resize")
		}
		if p := conditioning["prompt"].(string); !strings.Contains(p, "attribute_transfer") || !strings.Contains(p, "<Picture 1>: identity.") {
			t.Fatal("the generated instruction does not bind motion and identity separately")
		}
		if fields("11")["sampler_name"] != "lcm" || fields("12")["steps"] != 8 {
			t.Fatal("10Eros v1 sampling changed")
		}
	}
	in.AIHubMask, in.AIHubMotionGuide = "none", true
	if err := normalizeAIHub(&in); err == nil || !strings.Contains(err.Error(), "отключите") {
		t.Fatalf("RGB frame anchor must be rejected, got %v", err)
	}
	in.PresetID, in.AIHubTask, in.AIHubMotionGuide, in.AIHubReferenceDetail = aiHubWorkflowID, "reference", false, "compact"
	if err := normalizeAIHub(&in); err != nil || in.AIHubReferenceDetail != "detailed" {
		t.Fatalf("legacy default changed: %q, %v", in.AIHubReferenceDetail, err)
	}
}

func TestAIHubGeometrySeparatesMotionFromAppearance(t *testing.T) {
	var info map[string]comfyNodeInfo
	if schemaPath := os.Getenv("H3_RELEASE_OBJECT_INFO"); schemaPath != "" {
		data, err := os.ReadFile(schemaPath)
		if err != nil {
			t.Fatal(err)
		}
		info = decodeTestObjectInfo(t, string(data))
	}
	for _, turbo := range []bool{false, true} {
		in := aiHubTestInput(t)
		in.PresetID, in.AIHubTask, in.AIHubReferenceDetail = aiHubMotionWorkflowID, "motion_transfer", aiHubGeometryDetail
		in.ModelName = `MiniMax\MiniMax_H3_Ref2VA_pruned_int8_convrot.safetensors`
		in.TextEncoder = `MiniMax\qwen3vl_32b_minimax_h3_nvfp4_awq.safetensors`
		in.VAE, in.AudioVAE = `MiniMax\minimax_h3_video_vae_fp16.safetensors`, `MiniMax\minimax_h3_audio_vae_fp32.safetensors`
		in.ReferenceMetadata[0].Role = "identity"
		in.AIHubOutputFrames, in.AIHubSteps, in.AIHubMotionTurbo = 154, 0, turbo
		in.VideoRIFEEnabled, in.VideoRTXEnabled = true, true
		if err := normalizeAIHub(&in); err != nil {
			t.Fatal(err)
		}
		in.AIHubPosePatch, in.AIHubMaskModel = aiHubPoseControlWeights, aiHubGeometryHeadModel
		if info != nil {
			if err := resolveAIHubModels(&in, info); err != nil {
				t.Fatal(err)
			}
		}
		graph, err := buildAIHubPrompt(in)
		if err != nil {
			t.Fatal(err)
		}
		fields := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
		if !in.AIHubMatchDuration || fields("42")["frame_load_cap"] != 154 || fields("44")["length"] != 308 ||
			!reflect.DeepEqual(fields("7")["ref_videos.ref_video_0"], []any{"86", 0}) ||
			!reflect.DeepEqual(fields("7")["ref_images.ref_image_0"], []any{"30", 0}) ||
			!reflect.DeepEqual(fields("52")["control_video"], []any{"86", 0}) ||
			!reflect.DeepEqual(fields("12")["model"], []any{"52", 0}) || !reflect.DeepEqual(fields("13")["model"], []any{"52", 0}) ||
			(graph["6"] != nil) != turbo {
			t.Fatalf("geometry did not retain duration, conditioning and sampler selection (turbo=%v)", turbo)
		}
		if info != nil {
			schema := buildComfySchemaCatalog(info, time.Time{}, "current local ComfyUI")
			for _, issue := range validateComfyPrompt(schema, graph) {
				if issue.Level == "error" {
					t.Errorf("turbo=%v: %s", turbo, issue.Message)
				}
			}
		}
		in.AIHubOutputFrames = aiHubPoseMaxFrames + 1
		if _, err := buildAIHubPrompt(in); err == nil {
			t.Fatal("accepted a geometry clip over 15 seconds")
		}
		in.AIHubOutputFrames = 0
		if _, err := buildAIHubPrompt(in); err == nil {
			t.Fatal("accepted geometry without a probed reference duration")
		}
	}
}

func TestAIHubNativeMotionTurboSurvivesSubmission(t *testing.T) {
	values := url.Values{
		"template_id": {"minimax-h3-video"}, "generation_workflow": {aiHubMotionWorkflowID},
		"aihub_mode": {"video"}, "aihub_task": {"motion_transfer"}, "aihub_reference_detail": {"original"},
		"aihub_motion_turbo": {"true"}, "aihub_steps": {"4"}, "video_rife_enabled": {"true"}, "video_rife_multiplier": {"2"},
	}
	parse := func(values url.Values) generationForm {
		t.Helper()
		r := httptest.NewRequest("POST", "/generate/run", strings.NewReader(values.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		in, err := parseGenerationForm(r)
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	for _, in := range []generationForm{parse(values), parse(generationJobFormValues(generationJobValues(values, 42)))} {
		if !in.AIHubMotionTurbo || in.AIHubSteps != 4 || in.AIHubReferenceDetail != "original" || !in.VideoRIFEEnabled || in.VideoRIFEMultiplier != 2 {
			t.Fatal("original graph, Turbo or RTX option was lost in submission")
		}
	}
}

func TestAIHubMotionWorkflowDoesNotChangeLegacyManifest(t *testing.T) {
	legacy := aiHubWorkflowManifest()
	motion := aiHubMotionWorkflowManifest()
	if legacy.Version != "14" || legacy.ID == motion.ID || len(legacy.Modes) != 3 || len(motion.Modes) != 2 ||
		legacy.requiresInput("image") || motion.requiresInput("image") || motion.Modes[0].InputLimits["image"].Minimum != 1 {
		t.Fatal("motion workflow changed the existing AIHUB contract")
	}
	if _, ok := workflowManifestParameter(legacy, "aihub_reference_detail"); ok {
		t.Fatal("legacy AIHUB unexpectedly exposes the motion workflow reference profile")
	}
	if _, ok := workflowManifestParameter(motion, "aihub_motion_guide"); ok {
		t.Fatal("motion workflow exposes a conflicting frame anchor")
	}
	presets := buildGenerationPresets(generationModelCatalog{Groups: []generationModelGroup{{Models: []generationModel{{
		ID: "h3", Family: modelFamilyMiniMaxH3, AIHubOnly: true, Available: true,
	}}}}})
	preset, ok := findGenerationPreset(presets, aiHubMotionWorkflowID, "minimax-h3-video")
	if !ok || preset.RequiresImage || !preset.AllowsImages {
		t.Fatal("the UI preset must allow generation without an input photo")
	}
}
func TestAIHubMotionSelectsDistinctGenerationAndReplacementGraphs(t *testing.T) {
	for _, task := range []string{"reference", "motion_transfer", aiHubCharacterOnlyTask} {
		t.Run(task, func(t *testing.T) {
			in := aiHubTestInput(t)
			in.PresetID, in.AIHubTask = aiHubMotionWorkflowID, task
			if task == "reference" {
				in.AIHubMode, in.InputVideo, in.InputImage = "photo", "", ""
			} else {
				in.ReferenceMetadata[0].Role = "identity"
			}
			if task == aiHubCharacterOnlyTask {
				in.VideoRTXEnabled, in.AIHubDLSSEnabled, in.AIHubFGEnabled = true, true, true
				in.AIHubHalfResolution, in.AIHubMotionCanvas = true, "portrait_720"
			}
			in.AIHubPoseDetector, in.AIHubMaskModel = aiHubPoseDetectorWeights, "sam3.1_multiplex_fp16.safetensors"
			in.AIHubOutputFrames = 120
			if err := normalizeAIHub(&in); err != nil {
				t.Fatal(err)
			}
			graph, err := buildAIHubPrompt(in)
			if err != nil {
				t.Fatal(err)
			}
			condition := graph["7"].(map[string]any)["inputs"].(map[string]any)
			switch task {
			case "reference":
				if graph["20"] != nil || graph["19"] != nil || condition["ref_videos.ref_video_0"] != nil || condition["ref_images.ref_image_0"] != nil {
					t.Fatal("text-only generation loaded replacement references")
				}
				in.InputVideo = "kept-in-draft.mp4"
			case "motion_transfer":
				if graph["20"] == nil || graph["19"] != nil || condition["ref_videos.ref_video_0"] == nil {
					t.Fatal("whole scene replacement did not regenerate the frame")
				}
				in.InputVideo = ""
			case aiHubCharacterOnlyTask:
				composite := graph["19"].(map[string]any)["inputs"].(map[string]any)
				if !reflect.DeepEqual(composite["destination"], []any{"20", 0}) ||
					!reflect.DeepEqual(composite["mask"], []any{"148", 0}) ||
					!in.AIHubMatchDuration || in.miniMaxCanvasSource() != "video" ||
					in.VideoRTXEnabled || in.AIHubDLSSEnabled || in.AIHubFGEnabled || in.AIHubHalfResolution {
					t.Fatal("character-only replacement did not keep the source frame outside the mask")
				}
				in.ReferenceMetadata[0].Role = "style"
			}
			if err := normalizeAIHub(&in); err == nil {
				t.Fatal("accepted contradictory media for the selected task")
			}
		})
	}
}

func TestAIHubNativeMotionSharesTheOrdinaryRef2VAGraph(t *testing.T) {
	for _, task := range []string{"reference", "motion_transfer"} {
		for _, turbo := range []bool{false, true} {
			in := aiHubTestInput(t)
			in.PresetID, in.AIHubTask, in.ModelName = aiHubMotionWorkflowID, task, "MiniMax_H3_Ref2VA_pruned_int8_convrot.safetensors"
			in.AIHubReferenceDetail = "original"
			in.AIHubSteps, in.AIHubMotionTurbo = 0, turbo
			in.VideoRIFEEnabled, in.VideoRIFEMultiplier = true, 2
			in.VideoRTXEnabled, in.VideoRTXScale = true, 1.5
			in.Width, in.Height = 704, 1280
			if task == "reference" {
				in.AIHubMode, in.InputVideo, in.InputImage = "photo", "", ""
			} else {
				in.ReferenceMetadata[0].Role = "identity"
				in.AIHubMatchDuration, in.AIHubOutputFrames = true, 264
			}
			if err := normalizeAIHub(&in); err != nil {
				t.Fatal(err)
			}
			graph, err := buildAIHubPrompt(in)
			if err != nil {
				t.Fatal(err)
			}
			fields := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
			if graph["5"].(map[string]any)["class_type"] != "MiniMaxH3MemoryEfficientSageAttentionPatch" ||
				graph["22"].(map[string]any)["class_type"] != "RTXVideoFrameGeneration" ||
				graph["90"] != nil || fields("17")["frame_rate"] != 48 ||
				fields("7")["prompt"] != in.Positive || (graph["6"] != nil) != turbo {
				t.Fatalf("unexpected native graph for %s turbo=%v", task, turbo)
			}
			if turbo && (fields("6")["lora_name"] != miniMaxH3ReferenceTurboLoraName || fields("12")["steps"] != 4) {
				t.Fatal("native motion did not select the external Ref2VA Turbo profile")
			}
			if task == "motion_transfer" {
				if fields("42")["custom_width"] != 0 || fields("42")["custom_height"] != 0 ||
					fields("42")["frame_load_cap"] != 264 || fields("44")["length"] != 528 ||
					graph["52"] != nil || !reflect.DeepEqual(fields("7")["ref_videos.ref_video_0"], []any{"43", 0}) {
					t.Fatal("native video reference was resized, replaced, or lost")
				}
			} else if graph["42"] != nil {
				t.Fatal("generation added an unwanted source")
			}
		}
	}
}
