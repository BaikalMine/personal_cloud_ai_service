package gateway

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestAIHubMotionReferencePromptIsSpecificToVideo(t *testing.T) {
	for _, mode := range []string{"video", "photo", "carousel"} {
		t.Run(mode, func(t *testing.T) {
			in := aiHubTestInput(t)
			in.AIHubMode = mode
			in.AIHubTask = "reference"
			in.AIHubLatentModel = "synthetic-latent-model"
			if mode == "photo" {
				in.InputVideo = ""
			}
			graph, err := buildAIHubPrompt(in)
			if err != nil {
				t.Fatal(err)
			}
			inputs := graph["7"].(map[string]any)["inputs"].(map[string]any)
			prompt := inputs["prompt"].(string)
			if mode != "video" {
				if prompt != in.Positive {
					t.Fatal("non-video mode changed the user prompt", prompt)
				}
				return
			}
			if !reflect.DeepEqual(inputs["ref_videos.ref_video_0"], []any{"31", 0}) ||
				!strings.Contains(prompt, "starts, pauses and transitions") ||
				!strings.Contains(prompt, "<Video 1>") || !strings.HasSuffix(prompt, in.Positive) {
				t.Fatal("video or its motion priority was lost", inputs)
			}
		})
	}
}

func TestAIHubAudioConditioningIsExplicitAndIndependentOfT8(t *testing.T) {
	for _, source := range []string{"original", "ltx"} {
		for _, reference := range []bool{false, true} {
			for _, t8 := range []bool{false, true} {
				in := aiHubTestInput(t)
				in.AIHubAudioSource, in.AIHubAudioReference, in.AIHubT8 = source, reference, t8
				in.AIHubAudioPrompt = "Quiet street ambience."
				in.AIHubLTXModel, in.AIHubGemma, in.AIHubAudioVAE = "ltx", "gemma", "vae"
				graph, err := buildAIHubPrompt(in)
				if err != nil {
					t.Fatal(err)
				}
				inputs := graph["7"].(map[string]any)["inputs"].(map[string]any)
				key, other, link := "ref_video_audios.ref_video_audio_0", "ref_audios.ref_audio_0", []any{"20", 2}
				if source == "ltx" {
					key, other, link = other, key, []any{"118", 0}
				}
				if reference && !reflect.DeepEqual(inputs[key], link) {
					t.Fatalf("%s reference: %v", source, inputs)
				}
				if !reference && inputs[key] != nil || inputs[other] != nil {
					t.Fatal("unexpected audio reference", inputs)
				}
				if (graph["120"] != nil) != t8 {
					t.Fatal("reference changed T8 selection")
				}
			}
		}
	}
}

func TestAIHubMaskProfilesMatchAuthor(t *testing.T) {
	for _, tc := range []struct {
		mask         string
		expand, blur int
	}{{"sam3", 18, 4}, {"sapiens", 28, 8}} {
		in := aiHubTestInput(t)
		in.AIHubMask, in.AIHubMaskModel = tc.mask, "mask-model"
		graph, err := buildAIHubPrompt(in)
		if err != nil {
			t.Fatal(err)
		}
		inputs := graph["28"].(map[string]any)["inputs"].(map[string]any)
		if inputs["expand"] != tc.expand || inputs["blur_radius"] != tc.blur {
			t.Fatal(tc.mask, inputs)
		}
	}
}

func TestAIHubEditingValidationAndPrompt(t *testing.T) {
	for _, task := range []string{"replace_character", "replace_clothing"} {
		in := aiHubTestInput(t)
		in.AIHubTask = task
		if normalizeAIHub(&in) == nil {
			t.Fatal("replacement without an explicit photo role accepted")
		}
		in.ReferenceMetadata[0].Role = "identity"
		if task == "replace_clothing" {
			in.ReferenceMetadata[0].Role = "wardrobe_object"
		}
		if err := normalizeAIHub(&in); err != nil {
			t.Fatal(err)
		}
		graph, err := buildAIHubPrompt(in)
		if err != nil {
			t.Fatal(err)
		}
		prompt := graph["7"].(map[string]any)["inputs"].(map[string]any)["prompt"].(string)
		if !strings.HasPrefix(prompt, "Video editing:") || !strings.HasSuffix(prompt, in.Positive) {
			t.Fatal(prompt)
		}
		legacyGuide := in
		legacyGuide.ModelName = "MiniMax/MiniMax_H3_Ref2VA_pruned_int8_convrot.safetensors"
		legacyGuide.AIHubSteps, legacyGuide.AIHubOutputFrames, legacyGuide.AIHubMotionGuide = 25, 240, true
		if err := normalizeAIHub(&legacyGuide); err != nil {
			t.Fatalf("legacy AIHUB must still accept replacement with frame guidance: %v", err)
		}
		in.InputImage = ""
		if normalizeAIHub(&in) == nil {
			t.Fatal("replacement without photo accepted")
		}
		in.InputImage, in.AIHubMode, in.InputVideo = "photo.png", "photo", ""
		if normalizeAIHub(&in) == nil {
			t.Fatal("replacement without video accepted")
		}
	}
	in := aiHubTestInput(t)
	in.AIHubAudioReference = true
	if normalizeAIHub(&in) == nil {
		t.Fatal("native audio reference accepted")
	}
}

func TestAIHubReplaceOnlyCharacterCompositesOnOriginalVideo(t *testing.T) {
	for _, subject := range []string{"person", "person in a red jacket"} {
		t.Run(subject, func(t *testing.T) {
			in := aiHubTestInput(t)
			in.AIHubTask = aiHubCharacterOnlyTask
			in.ReferenceMetadata[0].Role = "identity"
			in.AIHubMaskPrompt = subject
			in.AIHubOutputFrames = 120
			in.AIHubMotionGuide, in.AIHubMask = true, "sapiens"
			in.VideoAspectSource, in.VideoSwapDimensions, in.VideoReferenceStart = "photo", true, 0.5
			if err := normalizeAIHub(&in); err != nil {
				t.Fatal(err)
			}
			if !in.AIHubMatchDuration || in.miniMaxCanvasSource() != "video" || in.VideoSwapDimensions || in.VideoReferenceStart != 0 ||
				in.AIHubMotionGuide || in.AIHubMask != "none" {
				t.Fatal("source geometry, timing or mask state was not locked to the selected video")
			}
			schema := aiHubTestSchema(t)
			unet := schema["UNETLoader"]
			models, err := json.Marshal([]any{append(comfyChoiceStrings(schema, "UNETLoader", "unet_name"), aiHubPoseDetectorWeights)})
			if err != nil {
				t.Fatal(err)
			}
			unet.Input.Required["unet_name"] = models
			schema["UNETLoader"] = unet
			if err := resolveAIHubModels(&in, schema); err != nil {
				t.Fatal(err)
			}
			graph, err := buildAIHubPrompt(in)
			if err != nil {
				t.Fatal(err)
			}
			if issues := validateComfyPrompt(aiHubGraphTestSchema(schema), graph); len(issues) > 0 {
				t.Fatalf("incompatible composition: %+v", issues)
			}
			inputs := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
			link := func(id string, index int) []any { return []any{id, index} }
			compose := inputs("19")
			if !reflect.DeepEqual(compose["destination"], link("20", 0)) || !reflect.DeepEqual(compose["source"], link("17", 0)) ||
				!reflect.DeepEqual(compose["mask"], link("148", 0)) || !reflect.DeepEqual(inputs("17")["length"], link("20", 1)) ||
				!reflect.DeepEqual(inputs("90")["images"], link("19", 0)) || graph["29"] != nil || graph["32"] != nil {
				t.Fatal("full rendered frame could bypass source-preserving composition")
			}
			if inputs("20")["custom_width"] != in.Width || inputs("20")["custom_height"] != in.Height || inputs("146")["conditioning"] != nil {
				t.Fatal("original geometry drifted or the tracker can switch to a new detection")
			}
			if subject == "person" {
				if inputs("145")["conditioning"] != nil || !reflect.DeepEqual(inputs("145")["bboxes"], link("144", 0)) {
					t.Fatal("automatic target is not restricted to the detected person")
				}
			} else if inputs("141")["text"] != subject || !reflect.DeepEqual(inputs("146")["initial_mask"], link("155", 0)) {
				t.Fatal("custom target fell back to a general person mask")
			}
		})
	}
}
