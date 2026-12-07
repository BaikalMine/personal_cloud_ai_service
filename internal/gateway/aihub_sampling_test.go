package gateway

import (
	"encoding/json"
	"testing"
	"time"
)

const aiHubV1INT8 = "MiniMax/10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors"
const aiHubBeta7INT8 = "MiniMax/h3ErosMax_beta7_3329966.safetensors"

func TestAIHubReleasedINT8Profiles(t *testing.T) {
	info := aiHubTestSchema(t)
	info["MiniMaxH3SigmaShift"] = loadObjectInfoFixture(t, "minimax_h3_v4.json").Nodes["MiniMaxH3SigmaShift"]
	for _, tc := range []struct{ model, sampler string }{{aiHubV1INT8, "lcm"}, {aiHubBeta7INT8, "euler"}} {
		for _, mode := range []string{"photo", "video", "carousel"} {
			t.Run(tc.sampler+"/"+mode, func(t *testing.T) {
				input := aiHubTestInput(t)
				input.ModelName, input.AIHubMode, input.AIHubSteps = tc.model, mode, 0
				input.AIHubLatentModel = "minimax_h3_latent_upscaler_3d_bf16.safetensors"
				if mode == "photo" {
					input.InputVideo = ""
				}
				if err := normalizeAIHub(&input); err != nil || input.AIHubSteps != 8 {
					t.Fatalf("expected default 8 steps: got %d, %v", input.AIHubSteps, err)
				}
				if input.Steps != 8 || input.VideoSteps != 8 || input.Sampler != tc.sampler || input.Scheduler != "simple" {
					t.Fatal("the recorded parameters must match the executed profile")
				}
				if err := validateWorkflowManifestInput(aiHubWorkflowManifest(), input); err != nil {
					t.Fatal(err)
				}
				loader := info["UNETLoader"]
				loader.Input.Required["unet_name"], _ = json.Marshal([]any{[]string{tc.model}})
				info["UNETLoader"] = loader
				catalog := buildGenerationModelCatalog(info)
				model := catalog.byID[generationModelID(modelFamilyMiniMaxH3, tc.model)]
				if !model.Available {
					t.Fatal("released model is not available in the test catalog")
				}
				input.TextEncoder, input.VAE, input.AudioVAE = model.TextEncoder, model.VAE, model.AudioVAE
				graph, err := buildAIHubPrompt(input)
				if err != nil {
					t.Fatal(err)
				}
				fields := func(node string) map[string]any { return graph[node].(map[string]any)["inputs"].(map[string]any) }
				if fields("11")["sampler_name"] != tc.sampler || fields("12")["steps"] != 8 || fields("12")["scheduler"] != "simple" ||
					fields("9")["shift_video"] != 12.0 || fields("9")["shift_audio"] != 3.0 {
					t.Fatalf("wrong released profile in graph: sampler=%v, schedule=%v, shift=%v", fields("11"), fields("12"), fields("9"))
				}
				if issues := validateComfyPrompt(buildComfySchemaCatalog(info, time.Now(), "aihub-release"), graph); len(issues) != 0 {
					t.Fatalf("invalid graph: %+v", issues)
				}
				input.AIHubSteps = 25
				if normalizeAIHub(&input) == nil {
					t.Fatal("regular 25-step settings accepted for Turbo")
				}
				input.AIHubSteps = 12
				if err := normalizeAIHub(&input); err != nil {
					t.Fatalf("12 valid steps rejected: %v", err)
				}
				input.AIHubSteps = 6
				if err := normalizeAIHub(&input); (tc.sampler == "lcm") == (err == nil) {
					t.Fatal("v1 and beta7 must use their respective allowed ranges")
				}
			})
		}
	}
}

func TestAIHubCatalogPrefersAvailableReleaseAndIgnoresPartialFiles(t *testing.T) {
	const regular = "MiniMax/MiniMax_H3_Ref2VA_pruned_int8_convrot.safetensors"
	const unclassified = "MiniMax/h3ErosMax_beta7_3346133.safetensors"
	const raw = "MiniMax/10Eros_Max_h3_raw_beta7_int8.safetensors"
	for _, tc := range []struct {
		name, want string
		names      []string
		noLCM      bool
	}{
		{"partial", regular, []string{regular, unclassified, raw, aiHubV1INT8 + ".part"}, false},
		{"new release", aiHubV1INT8, []string{regular, unclassified, aiHubBeta7INT8, aiHubV1INT8}, false},
		{"missing sampler", aiHubBeta7INT8, []string{regular, aiHubBeta7INT8, aiHubV1INT8}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info := aiHubTestSchema(t)
			info["MiniMaxH3SigmaShift"] = loadObjectInfoFixture(t, "minimax_h3_v4.json").Nodes["MiniMaxH3SigmaShift"]
			loader := info["UNETLoader"]
			loader.Input.Required["unet_name"], _ = json.Marshal([]any{tc.names})
			info["UNETLoader"] = loader
			if tc.noLCM {
				sampler := info["KSamplerSelect"]
				sampler.Input.Required["sampler_name"] = json.RawMessage(`[["euler","er_sde"]]`)
				info["KSamplerSelect"] = sampler
			}
			catalog := buildGenerationModelCatalog(info)
			preset, ok := findGenerationPreset(buildGenerationPresets(catalog), aiHubWorkflowID, "minimax-h3-video")
			model := catalog.byID[preset.ModelID]
			if !ok || !preset.Available || model.Name != tc.want {
				t.Fatalf("unexpected default: %+v", model)
			}
			for _, name := range []string{unclassified, raw, aiHubV1INT8 + ".part"} {
				if model, ok := catalog.byID[generationModelID(modelFamilyMiniMaxH3, name)]; ok && model.AIHubOnly {
					t.Fatalf("unverified file got an AIHUB profile: %s", name)
				}
			}
		})
	}
}
