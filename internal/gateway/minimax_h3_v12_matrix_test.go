package gateway

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestMiniMaxH3V12TimingMatrix(t *testing.T) {
	dir := os.Getenv("MINIMAX_V12_GPU_QA_DIR")
	prefix := "qa"
	if dir != "" {
		prefix = filepath.Base(dir)
		if !regexp.MustCompile(`^minimax-v12-qa-[a-f0-9]{12}$`).MatchString(prefix) {
			t.Fatal("expected a dedicated QA directory")
		}
	}
	definitions, err := loadWorkflowDefinitions()
	if err != nil {
		t.Fatal(err)
	}
	def, ok := findWorkflow(definitions, "minimax-h3-video")
	if !ok {
		t.Fatal("release definition unavailable")
	}
	base := generationForm{
		TemplateID: def.ID, PresetID: def.ID, VideoMode: miniMaxH3FrameMode,
		ModelName:   `MiniMax\MiniMax_H3_FL2VA_pruned_int8_convrot.safetensors`,
		TextEncoder: `MiniMax\qwen3vl_32b_minimax_h3_nvfp4_awq.safetensors`,
		VAE:         `MiniMax\minimax_h3_video_vae_fp16.safetensors`, AudioVAE: `MiniMax\minimax_h3_audio_vae_fp32.safetensors`,
		InputImage: prefix + "/first.png", Width: 832, Height: 480,
		Positive: "A 24-year-old Japanese woman wearing a white summer dress and a straw sun hat sits in a green summer garden. Fixed camera, natural expressions, details of summer flowers, gentle wind, no cuts.",
		Seed:     378492051, VideoAspect: "16:9", VideoQuality: 480,
		Steps: 25, VideoSteps: 25, CFG: 1, Denoise: 1, Sampler: "euler", Scheduler: "simple",
		VideoMemoryOptimize: true, VideoSageAttention: true, VideoAIMDOEnabled: true, VideoClearVRAM: true,
	}
	var receipt []map[string]any
	for _, seconds := range []int{5, 15, 30, 60} {
		for _, interpolation := range []string{"off", "rife", "rtx"} {
			for _, upscale := range []string{"off", "rtx", "relay"} {
				in := base
				in.VideoDurationSeconds = seconds
				in.VideoRIFEEnabled = interpolation != "off"
				if in.VideoRIFEEnabled {
					in.VideoInterpolationEngine = interpolation
					in.VideoRIFEMultiplier, in.VideoRIFECheckpoint = 2, "rife426.pth"
				}
				in.VideoRTXEnabled = upscale == "rtx"
				in.VideoV12Post = upscale == "relay"
				name := fmt.Sprintf("m%ds-%s-%s", seconds, interpolation, upscale)
				in.VideoFilename = prefix + name
				graph, err := def.buildPrompt(in)
				blocked := upscale == "relay" && (seconds == 60 || seconds == 30 && in.VideoRIFEEnabled) ||
					upscale == "rtx" && interpolation == "rtx" && seconds >= 30
				fact := map[string]any{"case": name, "seconds": seconds, "interpolation": interpolation, "upscale": upscale, "admitted": err == nil}
				switch {
				case blocked:
					if err == nil || !strings.Contains(err.Error(), "уменьшите") {
						t.Errorf("%s should be refused by the clip budget, got %v", name, err)
						continue
					}
					fact["reason"] = err.Error()
				case err != nil:
					t.Errorf("%s unexpected refusal: %v", name, err)
					continue
				default:
					export := graph["17"].(map[string]any)
					fps := 24
					if in.VideoRIFEEnabled {
						fps = 48
					}
					if export["inputs"].(map[string]any)["frame_rate"] != fps ||
						(graph["120"] != nil) != in.VideoV12Post || (graph["20"] != nil) != in.VideoRTXEnabled {
						t.Errorf("%s: wrong export route or frame rate", name)
					}
					if interpolation == "rife" && graph["22"].(map[string]any)["class_type"] != "LCFrameInterpolate" {
						t.Errorf("%s: RIFE 4.26 must use the LC checkpoint loader", name)
					}
					fact["fps"] = fps
					if dir != "" {
						matrixJSON(t, dir, name+".json", graph)
					}
				}
				receipt = append(receipt, fact)
			}
		}
	}
	if dir != "" {
		matrixJSON(t, dir, "matrix-preflight.json", receipt)
		input := base
		input.VideoLongEnabled, input.VideoLongParts = true, 4
		input.VideoIntegratedTurbo, input.VideoReferenceOnly = true, true
		input.ModelName = `MiniMax\10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors`
		input.ReferenceModel = input.ModelName
		input.VideoSteps, input.VideoShiftVideo, input.VideoShiftAudio = 8, 12, 7
		input.Positive = strings.Join([]string{
			"subject_definitions:",
			"An adult Japanese woman in a white summer dress and a straw sun hat, matching the reference photo.",
			"detailed_description:",
			"[Shot 1] She looks toward the fixed camera and smiles in the summer garden.",
			"[Shot 2] At 00:15.000, Continuing from the same position, she rests her hands on the table and observes the flowers.",
			"[Shot 3] At 00:30.000, Continuing from the same position, she turns slightly toward the flowers and takes a slow breath.",
			"[Shot 4] At 00:45.000, Continuing from the same position, she turns back and smiles at the camera.",
			"overall_soundscape:",
			"Quiet continuous summer garden ambience, no music and no cuts.",
		}, "\n")
		graph, err := def.buildPrompt(input)
		if err != nil {
			t.Fatal("60-second Long Video graph: ", err)
		}
		fields := graph["long_video"].(map[string]any)["inputs"].(map[string]any)
		if fields["length"] != 1440 {
			t.Fatal("the 60-second graph lost its four segments")
		}
		fields["cache_name"] = prefix + "-long60"
		matrixJSON(t, dir, "long60.json", graph)
	}
}

func matrixJSON(t *testing.T, dir, name string, value any) {
	t.Helper()
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
}
