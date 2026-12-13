package gateway

import (
	"context"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestLegacyMotionFieldsAreScopedToTheMotionPreset(t *testing.T) {
	parse := func(preset, split string) (generationForm, error) {
		form := url.Values{
			"template_id": {"minimax-h3-video"}, "generation_workflow": {preset},
			"aihub_motion_control": {"depth"}, "aihub_motion_split": {split},
		}
		r := httptest.NewRequest("POST", "/generate", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return parseGenerationForm(r)
	}
	if in, err := parse(aiHubMotionWorkflowID, "false"); err != nil || in.AIHubMotionControl != "depth" || in.AIHubMotionSplit {
		t.Fatalf("motion fields not parsed: control=%q split=%t err=%v", in.AIHubMotionControl, in.AIHubMotionSplit, err)
	}
	if _, err := parse(aiHubMotionWorkflowID, "invalid"); err == nil {
		t.Fatal("invalid motion flag accepted")
	}
	in, err := parse("", "true")
	if err != nil || in.AIHubMotionControl != "" || in.AIHubMotionSplit {
		t.Fatalf("motion fields leaked into the base workflow: control=%q split=%t err=%v", in.AIHubMotionControl, in.AIHubMotionSplit, err)
	}
}

func TestAIHubMotionControlsRouteOnlySelectedSignal(t *testing.T) {
	for kind, expectedNode := range map[string]string{"sdpose": "SDPoseKeypointExtractor", "rtmw": "GatewayH3RTMWPose", "depth": "GatewayH3MaskDepth", "depth_scene": "GatewayH3LocalDepth"} {
		t.Run(kind, func(t *testing.T) {
			in := aiHubTestInput(t)
			in.PresetID, in.ModelName = aiHubMotionWorkflowID, "MiniMax_H3_Ref2VA_pruned_int8_convrot.safetensors"
			in.AIHubTask, in.AIHubMotionControl, in.AIHubSteps = aiHubPoseTask, kind, 25
			in.AIHubPoseModel, in.AIHubPoseDetector, in.AIHubPosePatch = aiHubPoseCheckpoint, aiHubPoseDetectorWeights, aiHubPoseControlWeights
			in.AIHubMotionRTMW, in.AIHubMaskModel = aiHubRTMWWeights, "sam3.1_multiplex_fp16.safetensors"
			in.AIHubMotionDepthModel = aiHubDepthWeights
			in.AIHubMatchDuration, in.AIHubOutputFrames = true, 264
			in.ReferenceImages[0], in.AIHubMotionAnchor = "first-frame.png", true
			in.AIHubMotionCanvas = "portrait_720"
			if err := (&App{}).resolveMiniMaxH3ReferenceDimensions(context.Background(), &in); err != nil {
				t.Fatal(err)
			}
			graph, err := buildAIHubPrompt(in)
			if err != nil {
				t.Fatal(err)
			}
			inputs := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
			id, output := "37", "38"
			if kind == "depth" {
				id, output = "77", "77"
			} else if kind == "depth_scene" {
				id, output = "76", "76"
			}
			if graph[id].(map[string]any)["class_type"] != expectedNode || !reflect.DeepEqual(inputs("52")["control_video"], []any{output, 0}) {
				t.Fatal("the selected control did not reach the H3 patch")
			}
			if c := inputs("7"); c["width"] != 704 || c["height"] != 1280 || c["ref_videos.ref_video_0"] != nil || inputs("17")["length"] != 264 {
				t.Fatal("native dimensions, duration or motion-only conditioning changed")
			}
			if !reflect.DeepEqual(inputs("78")["image"], []any{"41", 0}) || inputs("78")["frame_idx"] != 0 || !reflect.DeepEqual(inputs("13")["conditioning"], []any{"78", 0}) {
				t.Fatal("explicit second photo did not reach frame zero")
			}
			if kind != "depth" && kind != "depth_scene" && graph["76"] != nil ||
				(kind == "depth" || kind == "depth_scene") && graph["37"] != nil ||
				kind == "depth_scene" && (graph["77"] != nil || graph["146"] != nil || inputs("52")["strength"] != 1.0) {
				t.Fatal("an unselected preprocessing branch entered the graph")
			}
		})
	}
}

func TestAIHubNativeMotionCanvasDoesNotBypassQualityLimit(t *testing.T) {
	in := generationForm{PresetID: aiHubMotionWorkflowID, AIHubMotionCanvas: "landscape_720", VideoQuality: 720}
	if err := validateVideoGenerationQuality(&User{MaxVideoGenerationQuality: 720}, in); err == nil {
		t.Fatal("a native 1280-pixel side bypassed a 720-pixel account limit")
	}
	in.AIHubHalfResolution = true
	if err := validateAIHubMotionOptions(in); err == nil {
		t.Fatal("half resolution silently overrode native size")
	}
	in.PresetID = aiHubWorkflowID
	if w, h := in.aiHubNativeMotionSize(); w != 0 || h != 0 {
		t.Fatal("motion canvas leaked to the existing AIHUB preset")
	}
}

func TestAIHubMotionDoesNotFallBackWhenControlIsUnavailable(t *testing.T) {
	for _, tc := range []struct {
		kind, node, diagnostic string
	}{
		{"rtmw", "GatewayH3RTMWPose", aiHubRTMWWeights},
		{"depth", "GatewayH3LocalDepth", aiHubDepthWeights},
		{"depth_scene", "GatewayH3LocalDepth", aiHubDepthWeights},
		{"split", "GatewayH3QwenMotionVideo", "раздельный референс"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			in := aiHubTestInput(t)
			in.PresetID = aiHubMotionWorkflowID
			if tc.kind == "split" {
				in.AIHubTask, in.AIHubMotionSplit = "motion_transfer", true
			} else {
				in.AIHubTask, in.AIHubMotionControl = aiHubPoseTask, tc.kind
			}
			info := aiHubTestSchema(t)
			for name, node := range decodeTestObjectInfo(t, `{
				"UNETLoader":{"input":{"required":{"unet_name":[["rt_detr_v4-x-hgnet_fp16.safetensors"]]}}},
				"CheckpointLoaderSimple":{"input":{"required":{"ckpt_name":[["sam3.1_multiplex_fp16.safetensors"]]}}}
			}`) {
				info[name] = node
			}
			if tc.kind == "split" {
				delete(info, tc.node)
			} else {
				info[tc.node] = comfyNodeInfo{}
			}
			if err := resolveAIHubModels(&in, info); err == nil || !strings.Contains(err.Error(), tc.diagnostic) {
				t.Fatalf("expected explicit missing dependency for %s, got %v", tc.kind, err)
			}

			in = aiHubTestInput(t)
			in.PresetID, in.AIHubTask = aiHubWorkflowID, "reference"
			if err := resolveAIHubModels(&in, info); err != nil {
				t.Fatalf("optional H3 Motion dependency blocked stock AIHUB: %v", err)
			}
		})
	}
}

func TestAIHubMotionTrackingCoexistsWithDLSSAndVoice(t *testing.T) {
	for _, kind := range []string{"depth", "split"} {
		t.Run(kind, func(t *testing.T) {
			in := aiHubTestInput(t)
			in.PresetID, in.ModelName = aiHubMotionWorkflowID, "MiniMax_H3_Ref2VA_pruned_int8_convrot.safetensors"
			in.AIHubMatchDuration, in.AIHubOutputFrames, in.AIHubSteps = true, 120, 25
			in.AIHubPoseDetector, in.AIHubMaskModel = aiHubPoseDetectorWeights, "sam3.1_multiplex_fp16.safetensors"
			in.AIHubDLSSEnabled, in.AIHubVoiceConversion, in.InputAudio = true, true, "voice.wav"
			if kind == "depth" {
				in.AIHubTask, in.AIHubMotionControl = aiHubPoseTask, "depth"
				in.AIHubPosePatch, in.AIHubMotionDepthModel = aiHubPoseControlWeights, aiHubDepthWeights
			} else {
				in.AIHubTask, in.AIHubMotionSplit = "motion_transfer", true
			}
			graph, err := buildAIHubPrompt(in)
			if err != nil {
				t.Fatal(err)
			}
			for id, want := range map[string]string{
				"71": "DLSS5Settings", "80": "LoadAudio", "81": "SeedVCRun", "90": "GatewayAIHubVideoStream",
				"140": "CheckpointLoaderSimple", "141": "CLIPTextEncode", "142": "ImageFromBatch",
				"145": "SAM3_Detect", "146": "SAM3_VideoTrack", "147": "SAM3_TrackToMask",
			} {
				if node, ok := graph[id].(map[string]any); !ok || node["class_type"] != want {
					t.Errorf("node %s should remain %s: %v", id, want, graph[id])
				}
			}
			if kind == "split" {
				conditioning := graph["7"].(map[string]any)["inputs"].(map[string]any)
				if !reflect.DeepEqual(conditioning["clip"], []any{"152", 0}) {
					t.Fatal("voice conversion overwrote the alternate Qwen video")
				}
			}
		})
	}
}
