package gateway

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"ai-access-gateway/internal/mediaprobe"
)

func TestAIHubPoseDecodePreservesSourceGeometry(t *testing.T) {
	rotated := -90
	for _, tc := range []struct {
		name          string
		media         mediaprobe.Measurement
		width, height int
	}{
		{"portrait", mediaprobe.Measurement{Width: 1080, Height: 1920}, 0, 768},
		{"landscape", mediaprobe.Measurement{Width: 1920, Height: 1080}, 768, 0},
		{"already small", mediaprobe.Measurement{Width: 432, Height: 768}, 0, 0},
		{"rotated", mediaprobe.Measurement{Width: 1920, Height: 1080, RotationDegrees: &rotated}, 0, 0},
		{"invalid resized minor axis", mediaprobe.Measurement{Width: 1, Height: 32768}, 0, 0},
		{"unmeasured", mediaprobe.Measurement{}, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if w, h := aiHubPoseDecodeSize(tc.media); w != tc.width || h != tc.height {
				t.Errorf("decode resize %dx%d, want %dx%d", w, h, tc.width, tc.height)
			}
		})
	}
}

func aiHubPoseTestInput(t *testing.T) generationForm {
	t.Helper()
	in := aiHubTestInput(t)
	in.PresetID = aiHubMotionWorkflowID
	in.ModelName = "MiniMax/MiniMax_H3_Ref2VA_pruned_int8_convrot.safetensors"
	in.AIHubSteps = 25
	in.AIHubTask = aiHubPoseTask
	in.AIHubOutputFrames = 126
	in.ReferenceMetadata[0].Role = "identity"
	return in
}

func TestAIHubPoseSeparatesMotionAndAppearance(t *testing.T) {
	in := aiHubPoseTestInput(t)
	in.AIHubAudioSource, in.AIHubAudioReference = "original", true
	in.AIHubOutputFrames = 264
	in.AIHubPoseLoadWidth, in.AIHubPoseLoadHeight = aiHubPoseDecodeSize(mediaprobe.Measurement{Width: 1080, Height: 1920})
	if err := normalizeAIHub(&in); err != nil {
		t.Fatal(err)
	}
	info := aiHubTestSchema(t)
	for _, item := range []struct{ node, input, file string }{
		{"UNETLoader", "unet_name", "detectors/" + aiHubPoseDetectorWeights},
		{"UNETLoader", "unet_name", in.ModelName},
		{"CheckpointLoaderSimple", "ckpt_name", aiHubPoseCheckpoint},
		{"CLIPLoader", "clip_name", in.TextEncoder},
		{"VAELoader", "vae_name", in.VAE},
		{"VAELoader", "vae_name", in.AudioVAE},
	} {
		n := info[item.node]
		values := append(comfyChoiceStrings(info, item.node, item.input), item.file)
		n.Input.Required[item.input], _ = json.Marshal([]any{values})
	}
	if err := resolveAIHubModels(&in, info); err != nil {
		t.Fatal(err)
	}
	if in.AIHubPoseDetector != "detectors/"+aiHubPoseDetectorWeights || !in.AIHubMatchDuration {
		t.Fatalf("detector or duration unresolved: %q, %v", in.AIHubPoseDetector, in.AIHubMatchDuration)
	}
	graph, err := buildAIHubPrompt(in)
	if err != nil {
		t.Fatal(err)
	}
	inputs := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
	conditioning := inputs("7")
	if conditioning["ref_videos.ref_video_0"] != nil || conditioning["ref_video_audios.ref_video_audio_0"] != nil || graph["32"] != nil {
		t.Fatal("source appearance or paired RGB video leaked into pose conditioning")
	}
	if graph["33"] != nil {
		t.Fatal("a measured input must not resize the same frames again")
	}
	if prompt := conditioning["prompt"].(string); !strings.Contains(prompt, "<Picture 1>: identity.") || strings.Contains(prompt, "<Video 1>") {
		t.Fatal(prompt)
	}
	for _, expected := range []struct {
		node, input string
		value       any
	}{
		{"7", "ref_images.ref_image_0", []any{"40", 0}},
		{"7", "ref_audios.ref_audio_0", []any{"20", 2}},
		{"52", "control_video", []any{"38", 0}},
		{"38", "draw_face", false},
		{"37", "bboxes", []any{"35", 0}},
		{"35", "image", []any{"20", 0}},
		{"37", "image", []any{"20", 0}},
		{"20", "custom_width", 0},
		{"20", "custom_height", 768},
		{"20", "frame_load_cap", 264},
		{"20", "force_rate", 24},
		{"17", "length", 264},
		{"18", "duration", 11.0},
		{"9", "model", []any{"52", 0}},
		{"13", "model", []any{"9", 0}},
	} {
		if got := inputs(expected.node)[expected.input]; !reflect.DeepEqual(got, expected.value) {
			t.Errorf("node %s: %s = %#v, want %#v", expected.node, expected.input, got, expected.value)
		}
	}
	if issues := validateComfyPrompt(buildComfySchemaCatalog(info, time.Time{}, "pose fixture"), graph); len(issues) != 0 {
		t.Fatalf("pose prompt incompatible: %+v", issues)
	}
	in.AIHubPoseLoadHeight = 0
	graph, err = buildAIHubPrompt(in)
	if err != nil || graph["33"] == nil || !reflect.DeepEqual(inputs("37")["image"], []any{"33", 0}) {
		t.Fatal("unknown or rotated source must be resized after orientation is resolved")
	}
	delete(info, "SDPoseKeypointExtractor")
	if err := resolveAIHubModels(&in, info); err == nil {
		t.Fatal("missing pose node must not silently degrade to RGB")
	}
}

func TestAIHubPoseDecodeDoesNotChangeRGBWorkflows(t *testing.T) {
	for _, preset := range []string{aiHubWorkflowID, aiHubMotionWorkflowID} {
		in := aiHubTestInput(t)
		in.PresetID = preset
		in.AIHubPoseLoadWidth, in.AIHubPoseLoadHeight = 0, 768
		if preset == aiHubMotionWorkflowID {
			in.AIHubTask, in.ReferenceMetadata[0].Role = "motion_transfer", "identity"
		}
		if err := normalizeAIHub(&in); err != nil {
			t.Fatal(err)
		}
		graph, err := buildAIHubPrompt(in)
		if err != nil {
			t.Fatal(err)
		}
		load := graph["20"].(map[string]any)["inputs"].(map[string]any)
		if load["custom_width"] != 0 || load["custom_height"] != 0 || graph["33"] != nil {
			t.Fatalf("%s RGB decode unexpectedly changed", preset)
		}
	}
}

func TestAIHubPoseRejectsConflictingInputs(t *testing.T) {
	for name, edit := range map[string]func(*generationForm){
		"no identity":   func(in *generationForm) { in.ReferenceMetadata[0].Role = "base_scene" },
		"no video":      func(in *generationForm) { in.InputVideo = "" },
		"RGB guide":     func(in *generationForm) { in.AIHubMotionGuide = true },
		"RGB mask":      func(in *generationForm) { in.AIHubMask = "sam3" },
		"over 15 sec":   func(in *generationForm) { in.AIHubOutputFrames = 361 },
		"untested Eros": func(in *generationForm) { in.ModelName = "10eros_max_8stepturbo_v1.0_hybrid-int8_hq.safetensors" },
	} {
		t.Run(name, func(t *testing.T) {
			in := aiHubPoseTestInput(t)
			edit(&in)
			if err := normalizeAIHub(&in); err == nil {
				t.Fatal("incompatible input was accepted")
			}
		})
	}
}
