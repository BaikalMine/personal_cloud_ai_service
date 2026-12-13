package gateway

import (
	"encoding/json"
	"net/url"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func miniMaxDetailerTestInput(seconds int) generationForm {
	return generationForm{
		TemplateID: "minimax-h3-video", PresetID: "minimax-h3-video", VideoMode: miniMaxH3FrameMode,
		ModelName: `MiniMax\MiniMax_H3_FL2VA_pruned_int8_convrot.safetensors`, ReferenceModel: miniMaxH3ReferenceWeights,
		TextEncoder: `MiniMax\qwen3vl_32b_minimax_h3_nvfp4_awq.safetensors`,
		VAE:         `MiniMax\minimax_h3_video_vae_fp16.safetensors`, AudioVAE: `MiniMax\minimax_h3_audio_vae_fp32.safetensors`,
		InputImage: "fixture/first.png", Positive: "A glass vase turns slowly.", Width: 480, Height: 864,
		VideoQuality: 480, VideoV12Detailer: true, VideoDurationSeconds: seconds,
	}
}

func TestMiniMaxV12DetailerSinglePass(t *testing.T) {
	for _, seconds := range []int{5, 6, 8, 15} {
		t.Run(strconv.Itoa(seconds), func(t *testing.T) {
			in := miniMaxDetailerTestInput(seconds)
			if err := normalizeMiniMaxH3(&in); err != nil {
				t.Fatal(err)
			}
			graph, err := buildMiniMaxH3Prompt(in)
			if err != nil {
				t.Fatal(err)
			}
			fields := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
			visible := seconds * 24
			aligned := miniMaxDetailerAlignedFrames(visible)
			if fields("7")["length"] != aligned || fields("detailer_reference")["length"] != aligned ||
				fields("detailer_frames")["length"] != visible || fields("detailer_audio")["duration"] != float64(seconds) ||
				fields("detailer_crop")["width"] != 1080 || fields("detailer_crop")["height"] != 1920 ||
				!reflect.DeepEqual(fields("17")["audio"], []any{"detailer_audio", 0}) ||
				!reflect.DeepEqual(fields("detailer_audio")["audio"], []any{"16", 0}) {
				t.Fatal("Detailer did not keep the exact duration, FHD canvas and original audio")
			}
			if (graph["detailer_pad"] != nil) != (aligned > visible) || graph["detailer_lora"].(map[string]any)["class_type"] != "MiniMaxH3TurboLoRA" {
				t.Fatal("invalid temporal padding or LoRA loader")
			}
			count := 0
			for _, n := range graph {
				if n.(map[string]any)["class_type"] == "ClownsharKSampler_Beta" {
					count++
				}
			}
			if count != 1 || fields("detailer_sample")["steps"] != 4 {
				t.Fatal("expected exactly one four-step Detailer over the complete clip")
			}
			in.VideoV12Detailer = false
			plain, err := buildMiniMaxH3Prompt(in)
			if err != nil || plain["detailer_sample"] != nil {
				t.Fatalf("Detailer was not optional: %v", err)
			}
		})
	}
}

func TestMiniMaxV12DetailerGuards(t *testing.T) {
	for label, change := range map[string]func(*generationForm){
		"16 seconds": func(in *generationForm) { in.VideoDurationSeconds = 16 },
		"long video": func(in *generationForm) { in.VideoLongEnabled = true },
		"no photo":   func(in *generationForm) { in.InputImage = "" },
		"references": func(in *generationForm) { in.VideoMode = miniMaxH3ReferenceMode },
		"Relay":      func(in *generationForm) { in.VideoV12Post = true },
		"RTX":        func(in *generationForm) { in.VideoRTXEnabled = true },
		"interpolation budget": func(in *generationForm) {
			in.VideoV12DetailerQuality, in.VideoRIFEEnabled, in.VideoRIFEMultiplier = 1440, true, 4
		},
		"unknown output": func(in *generationForm) { in.VideoV12DetailerQuality = 2160 },
	} {
		t.Run(label, func(t *testing.T) {
			in := miniMaxDetailerTestInput(15)
			change(&in)
			if _, err := buildMiniMaxH3Prompt(in); err == nil {
				t.Fatal("incompatible Detailer request was accepted")
			}
		})
	}
}

func TestMiniMaxDetailerInterpolatesAfterBothPasses(t *testing.T) {
	var schema *comfySchemaCatalog
	if info := readMiniMaxDetailerSchema(t); info != nil {
		loaded := buildComfySchemaCatalog(info, time.Now(), "detailer-fixture")
		schema = &loaded
	}
	for _, kind := range []string{"frames-rife", "frames-rtx", "bfs-motion", "photo-motion"} {
		t.Run(kind, func(t *testing.T) {
			in := miniMaxDetailerTestInput(5)
			if kind == "bfs-motion" || kind == "photo-motion" {
				weights := in
				in = testMiniMaxPhotoMotion(t)
				in.TextEncoder, in.VAE, in.AudioVAE = weights.TextEncoder, weights.VAE, weights.AudioVAE
				in.TemplateID, in.VideoDurationSeconds, in.VideoReferenceOutputFrames = "minimax-h3-video", 5, 120
				if kind == "bfs-motion" {
					in.VideoPhotoMotion, in.VideoBFSMode = false, miniMaxBFSMotion
					if err := normalizeMiniMaxBFS(&in); err != nil {
						t.Fatal(err)
					}
				}
			}
			in.VideoV12Detailer, in.VideoRIFEEnabled, in.VideoRIFEMultiplier = true, true, 2
			in.VideoInterpolationEngine = "rtx"
			if kind == "frames-rife" {
				in.VideoInterpolationEngine = "rife"
			}
			if err := normalizeMiniMaxH3(&in); err != nil {
				t.Fatal(err)
			}
			var graph map[string]any
			var err error
			switch kind {
			case "bfs-motion":
				graph, err = buildMiniMaxBFSPrompt(in)
			case "photo-motion":
				graph, err = buildMiniMaxPhotoMotionPrompt(in)
			default:
				graph, err = buildMiniMaxH3Prompt(in)
			}
			if err != nil {
				t.Fatal(err)
			}
			if schema != nil {
				if issues := validateComfyPrompt(*schema, graph); len(issues) != 0 {
					t.Fatalf("Detailer graph: %+v", issues)
				}
			}
			fields := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
			if graph["22"] != nil || fields("7")["length"] != 124 || fields("detailer_base")["length"] != 120 ||
				fields("detailer_reference")["length"] != 124 || !reflect.DeepEqual(fields("detailer_fg_source")["image1"], []any{"detailer_crop", 0}) ||
				fields("detailer_fg_trim")["length"] != 240 || fields("17")["frame_rate"] != 48 || fields("detailer_audio")["duration"] != float64(5) {
				t.Fatal("interpolation must follow the unchanged two passes and preserve duration")
			}
			if kind == "bfs-motion" || kind == "photo-motion" {
				if !reflect.DeepEqual(fields("detailer_reference")["ref_images.ref_image_0"], []any{"30", 0}) ||
					graph["43"] == nil || graph[map[string]string{"bfs-motion": "bfs_isolated", "photo-motion": "photo_motion_isolated"}[kind]] == nil {
					t.Fatal("the second pass must use the scene photo without bypassing movement isolation")
				}
			}
		})
	}
}

func TestMiniMaxDetailerOutputPresets(t *testing.T) {
	for _, tc := range []struct {
		quality, width, height, outWidth, outHeight int
		upscale, resize                             bool
	}{
		{720, 480, 864, 720, 1280, true, false},
		{1080, 480, 864, 1080, 1920, true, false},
		{1440, 480, 864, 1440, 2560, true, false},
		{720, 736, 1280, 720, 1280, false, false},
		{720, 704, 1344, 670, 1280, false, true},
	} {
		in := miniMaxDetailerTestInput(15)
		in.Width, in.Height, in.VideoV12DetailerQuality = tc.width, tc.height, tc.quality
		if err := normalizeMiniMaxH3(&in); err != nil {
			t.Fatal(err)
		}
		graph, err := buildMiniMaxH3Prompt(in)
		if err != nil {
			t.Fatal(err)
		}
		out := graph["detailer_crop"].(map[string]any)["inputs"].(map[string]any)
		if out["width"] != tc.outWidth || out["height"] != tc.outHeight || (graph["detailer_upscale"] != nil) != tc.upscale || (graph["detailer_resize_base"] != nil) != tc.resize {
			t.Fatalf("unexpected %dp graph for %dx%d: output=%v upscale=%v resize=%v", tc.quality, tc.width, tc.height, out, graph["detailer_upscale"] != nil, graph["detailer_resize_base"] != nil)
		}
	}
	for _, workflow := range []string{"minimax-h3-video", aiHubWorkflowID, aiHubMotionWorkflowID} {
		form := url.Values{"template_id": {"minimax-h3-video"}, "generation_workflow": {workflow}, "video_quality": {"720"}, "video_v12_detailer": {"true"}, "video_v12_detailer_quality": {"1440"}}
		in, err := parseGenerationValues(t.Context(), form)
		if err != nil || in.VideoQuality != 720 || !in.VideoV12Detailer || in.VideoV12DetailerQuality != 1440 {
			t.Fatalf("%s mixed native quality with Detailer output quality: %v", workflow, err)
		}
		form.Set("video_v12_detailer_quality", "2160")
		if _, err := parseGenerationValues(t.Context(), form); err == nil {
			t.Fatalf("%s accepted an unsupported Detailer output", workflow)
		}
	}
}

func TestMiniMaxNativeQualityRetiresHigherPresets(t *testing.T) {
	for _, workflow := range []string{"minimax-h3-video", aiHubWorkflowID, aiHubMotionWorkflowID} {
		for _, quality := range []string{"1080", "1440"} {
			in, err := parseGenerationValues(t.Context(), url.Values{
				"template_id": {"minimax-h3-video"}, "generation_workflow": {workflow}, "video_quality": {quality},
			})
			if err != nil || in.VideoQuality != 720 {
				t.Fatalf("%s did not migrate native %s to 720p: %d, %v", workflow, quality, in.VideoQuality, err)
			}
		}
	}
	if validateVideoGenerationQuality(&User{Role: "admin"}, generationForm{VideoQuality: 1080}) == nil {
		t.Fatal("admin bypassed the native resolution cap")
	}
	if err := validateVideoGenerationQuality(&User{Role: "admin"}, generationForm{VideoQuality: 720, VideoRTXEnabled: true, VideoRTXScale: 2}); err != nil {
		t.Fatal("native resolution limit was incorrectly applied to RTX output:", err)
	}
}

func TestAIHubDetailerKeepsFrameCountAndSelectedAudio(t *testing.T) {
	definition, ok := findWorkflowForDetailerTest(t, aiHubWorkflowID)
	if !ok || definition.Builder != "aihub_minimax" {
		t.Fatal("missing AIHUB workflow builder")
	}
	var schema *comfySchemaCatalog
	if info := readMiniMaxDetailerSchema(t); info != nil {
		loaded := buildComfySchemaCatalog(info, time.Now(), "detailer-fixture")
		schema = &loaded
	}
	for _, tc := range []struct {
		name, preset, task, reference, output, audioID string
	}{
		{"AIHUB original audio", aiHubWorkflowID, "reference", "detailed", "90", "18"},
		{"Motion compact original audio", aiHubMotionWorkflowID, "motion_transfer", "compact", "90", "18"},
		{"Motion native audio", aiHubMotionWorkflowID, "motion_transfer", "original", "17", "45"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := aiHubTestInput(t)
			weights := miniMaxDetailerTestInput(15)
			in.TextEncoder, in.VAE, in.AudioVAE = weights.TextEncoder, weights.VAE, weights.AudioVAE
			in.PresetID, in.AIHubTask, in.AIHubReferenceDetail = tc.preset, tc.task, tc.reference
			in.ModelName, in.ReferenceModel, in.AIHubSteps = miniMaxH3ReferenceWeights, miniMaxH3ReferenceWeights, 25
			in.VideoV12Detailer, in.AIHubMatchDuration, in.AIHubOutputFrames = true, true, 263
			if tc.preset == aiHubMotionWorkflowID {
				in.ReferenceMetadata[0].Role = "identity"
			}
			if tc.reference != "original" {
				in.AIHubAudioSource = "original"
			}
			for _, forbidden := range []func(*generationForm){
				func(f *generationForm) { f.VideoV12Post = true },
				func(f *generationForm) { f.VideoV12Face = true },
				func(f *generationForm) { f.VideoV12AudioSync = true },
				func(f *generationForm) { f.VideoV12RefMod1 = "fixture.safetensors" },
			} {
				bad := in
				forbidden(&bad)
				if _, err := definition.buildPrompt(bad); err == nil || !strings.Contains(err.Error(), "доступен только Detailer") {
					t.Fatalf("unavailable base option was not rejected by the workflow: %v", err)
				}
			}
			if err := normalizeAIHub(&in); err != nil {
				t.Fatal(err)
			}
			graph, err := definition.buildPrompt(in)
			if err != nil {
				t.Fatal(err)
			}
			fields := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
			if fields("detailer_base")["length"] != 263 || fields("detailer_frames")["length"] != 263 ||
				!reflect.DeepEqual(fields("detailer_audio")["audio"], []any{tc.audioID, 0}) ||
				!reflect.DeepEqual(fields(tc.output)["images"], []any{"detailer_crop", 0}) ||
				!reflect.DeepEqual(fields("detailer_reference")["ref_images.ref_image_0"], []any{"detailer_first_frame", 0}) {
				t.Fatal("Detailer changed the output duration, source audio or identity reference")
			}
			if schema != nil {
				if issues := validateComfyPrompt(*schema, graph); len(issues) != 0 {
					t.Fatalf("Detailer graph: %+v", issues)
				}
			}
			if tc.reference == "original" {
				in.VideoRIFEEnabled, in.VideoRIFEMultiplier = true, 2
			} else {
				in.AIHubFGEnabled, in.AIHubFGMultiplier = true, 2
			}
			graph, err = definition.buildPrompt(in)
			if err != nil {
				t.Fatal(err)
			}
			if graph["22"] != nil || fields("detailer_base")["length"] != 263 ||
				fields("detailer_audio")["duration"] != float64(263)/24 || !reflect.DeepEqual(fields(tc.output)["audio"], []any{"detailer_audio", 0}) {
				t.Fatal("AIHUB interpolation changed the base frames or original audio")
			}
			if tc.reference == "original" {
				if fields(tc.output)["frame_rate"] != 48 || fields("detailer_fg_trim")["length"] != 526 ||
					!reflect.DeepEqual(fields("detailer_fg_source")["image1"], []any{"detailer_crop", 0}) {
					t.Fatal("native frame generation did not follow Detailer")
				}
			} else if graph[tc.output].(map[string]any)["class_type"] != "GatewayAIHubVideoStream" ||
				fields(tc.output)["fg_multiplier"] != 2 || !reflect.DeepEqual(fields(tc.output)["images"], []any{"detailer_crop", 0}) {
				t.Fatal("streamed frame generation did not follow Detailer")
			}
			if schema != nil {
				if issues := validateComfyPrompt(*schema, graph); len(issues) != 0 {
					t.Fatalf("Detailer with interpolation: %+v", issues)
				}
			}
			in.AIHubOutputFrames = 361
			if _, err := buildAIHubPrompt(in); err == nil {
				t.Fatal("Detailer accepted more than 15 seconds of reference video")
			}
		})
	}
}

func findWorkflowForDetailerTest(t *testing.T, id string) (workflowDefinition, bool) {
	t.Helper()
	definitions, err := loadWorkflowDefinitions()
	if err != nil {
		t.Fatal(err)
	}
	for _, manifest := range workflowManifests() {
		if manifest.ID == id {
			return findWorkflow(definitions, manifest.DefinitionID)
		}
	}
	return workflowDefinition{}, false
}

func readMiniMaxDetailerSchema(t *testing.T) map[string]comfyNodeInfo {
	t.Helper()
	file := os.Getenv("MINIMAX_DETAILER_SCHEMA_FILE")
	if file == "" {
		return nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var info map[string]comfyNodeInfo
	if err := json.Unmarshal(data, &info); err != nil {
		t.Fatal(err)
	}
	return info
}

func TestMiniMaxV12DetailerLiveSchema(t *testing.T) {
	info := readMiniMaxDetailerSchema(t)
	if info == nil {
		t.Skip("requires an exported ComfyUI object_info snapshot")
	}
	if !miniMaxV12DetailerReady(generationModelCatalog{Online: true, ObjectInfo: comfyObjectInfoSnapshot{Info: info, Source: comfyObjectInfoLive}}) {
		t.Fatal("Detailer dependencies not in snapshot")
	}
	for _, tc := range []struct {
		quality   int
		audioSync bool
	}{
		{720, false}, {1080, false}, {1080, true}, {1440, false},
	} {
		in := miniMaxDetailerTestInput(15)
		in.VideoV12DetailerQuality, in.VideoV12AudioSync = tc.quality, tc.audioSync
		if tc.quality == 720 {
			in.Width, in.Height = 704, 1344
		}
		if tc.audioSync {
			in.InputAudio = "fixture/voice.wav"
		}
		if err := normalizeMiniMaxH3(&in); err != nil {
			t.Fatal(err)
		}
		graph, err := buildMiniMaxH3Prompt(in)
		if err != nil {
			t.Fatal(err)
		}
		if issues := validateComfyPrompt(buildComfySchemaCatalog(info, time.Now(), "detailer-fixture"), graph); len(issues) != 0 {
			t.Fatalf("Detailer %dp graph (Audio Sync: %v): %+v", tc.quality, tc.audioSync, issues)
		}
	}
}
