package gateway

import (
	"reflect"
	"strings"
	"testing"
)

func TestAIHubMotionGuideUsesTheSameReferenceAtFrameZero(t *testing.T) {
	in := aiHubTestInput(t)
	in.ModelName = "MiniMax/MiniMax_H3_Ref2VA_pruned_int8_convrot.safetensors"
	in.AIHubSteps = 25
	const sourceFrames = 246
	in.AIHubMotionGuide, in.AIHubOutputFrames, in.VideoReferenceStart = true, sourceFrames, 3
	if err := normalizeAIHub(&in); err != nil {
		t.Fatal(err)
	}
	if !in.AIHubMatchDuration || in.VideoReferenceStart != 0 {
		t.Fatal("guide must use source timing without an offset")
	}
	graph, err := buildAIHubPrompt(in)
	if err != nil {
		t.Fatal(err)
	}
	inputs := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
	guide := graph["32"].(map[string]any)
	if guide["class_type"] != "MiniMaxH3AddGuide" || inputs("32")["frame_idx"] != 0 ||
		!reflect.DeepEqual(inputs("32")["image"], inputs("7")["ref_videos.ref_video_0"]) ||
		!reflect.DeepEqual(inputs("32")["latent"], inputs("14")["latent_image"]) ||
		!reflect.DeepEqual(inputs("13")["conditioning"], []any{"32", 0}) ||
		inputs("20")["frame_load_cap"] != sourceFrames || inputs("20")["skip_first_frames"] != 0 {
		t.Fatal("guide and generated video must share the exact source interval")
	}
	if _, changesAudio := inputs("32")["audio"]; changesAudio {
		t.Fatal("motion guidance must not change the selected soundtrack")
	}
	in.AIHubOutputFrames = 720
	graph, err = buildAIHubPrompt(in)
	if err != nil || inputs("20")["frame_load_cap"] != 720 || inputs("17")["length"] != 720 {
		t.Fatal("guide must allow the same 30-second reference as normal AIHUB", err)
	}
	in.AIHubOutputFrames = 721
	if _, err := buildAIHubPrompt(in); err == nil {
		t.Fatal("guide must not bypass the shared limit")
	}
	in.AIHubOutputFrames = sourceFrames
	in.AIHubMotionGuide = false
	graph, err = buildAIHubPrompt(in)
	if err != nil || graph["32"] != nil || !reflect.DeepEqual(inputs("13")["conditioning"], []any{"7", 0}) {
		t.Fatal("default routing changed", err)
	}
}

func TestAIHubMotionGuideRejectsUntestedCombinations(t *testing.T) {
	base := aiHubTestInput(t)
	base.ModelName = "MiniMax/MiniMax_H3_Ref2VA_pruned_int8_convrot.safetensors"
	base.AIHubSteps = 25
	base.AIHubMotionGuide, base.AIHubOutputFrames = true, 240
	if err := normalizeAIHub(&base); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		edit func(*generationForm)
		want string
	}{
		{"older-turbo", func(in *generationForm) { in.ModelName = "h3ErosMax_beta7_3329966.safetensors" }, "10Eros Max v1.0"},
		{"photo", func(in *generationForm) { in.AIHubMode = "photo" }, "Видео по видео"},
		{"mask", func(in *generationForm) { in.AIHubMask = "sam3" }, "Без маски"},
		{"large", func(in *generationForm) { in.Width = 800 }, "768 px"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := base
			tc.edit(&in)
			if err := normalizeAIHub(&in); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
}

func TestAIHubMotionGuideRetains10ErosV1TurboSampling(t *testing.T) {
	in := aiHubTestInput(t)
	in.ModelName = "MiniMax/10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors"
	in.AIHubSteps = 8
	in.AIHubMotionGuide, in.AIHubOutputFrames = true, 246
	if err := normalizeAIHub(&in); err != nil {
		t.Fatal(err)
	}
	graph, err := buildAIHubPrompt(in)
	if err != nil {
		t.Fatal(err)
	}
	node := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
	if node("1")["unet_name"] != in.ModelName || node("11")["sampler_name"] != "lcm" ||
		node("12")["scheduler"] != "simple" || node("12")["steps"] != 8 ||
		node("9")["shift_video"] != 12.0 || node("9")["shift_audio"] != 3.0 ||
		!reflect.DeepEqual(node("13")["conditioning"], []any{"32", 0}) {
		t.Fatal("motion guide replaced or changed the Turbo profile")
	}
}
