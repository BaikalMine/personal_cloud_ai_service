package gateway

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestExportMiniMaxH3V12GPU(t *testing.T) {
	dir := os.Getenv("MINIMAX_V12_GPU_QA_DIR")
	if dir == "" {
		t.Skip("offline graph export for the controlled GPU acceptance test")
	}
	name := filepath.Base(dir)
	if !regexp.MustCompile(`^minimax-v12-qa-[a-f0-9]{12}$`).MatchString(name) {
		t.Fatal("expected a dedicated QA directory")
	}
	input := generationForm{
		TemplateID: "minimax-h3-video", PresetID: "minimax-h3-video", VideoMode: "frames",
		ModelName:   `MiniMax\MiniMax_H3_FL2VA_pruned_int8_convrot.safetensors`,
		TextEncoder: `MiniMax\qwen3vl_32b_minimax_h3_nvfp4_awq.safetensors`,
		VAE:         `MiniMax\minimax_h3_video_vae_fp16.safetensors`, AudioVAE: `MiniMax\minimax_h3_audio_vae_fp32.safetensors`,
		Positive:   "A 24-year-old Japanese woman in a white summer dress and a straw hat sits at a garden table. She looks at the camera and says, 'It's a beautiful summer morning. I love the flowers in this garden.' She smiles naturally and blinks once. Her face stays in the same position, with a locked medium camera, no zoom, no cuts, and a gentle summer breeze.",
		InputImage: name + "/first.png", Width: 832, Height: 480,
		Seed: 378492051, VideoAspect: "16:9", VideoQuality: 480, VideoDurationSeconds: 5,
		Steps: 25, CFG: 1, Denoise: 1, Sampler: "euler", Scheduler: "simple", VideoSteps: 25,
		VideoMemoryOptimize: true, VideoSageAttention: true, VideoAIMDOEnabled: true, VideoClearVRAM: true,
	}
	definitions, err := loadWorkflowDefinitions()
	if err != nil {
		t.Fatal(err)
	}
	def, ok := findWorkflow(definitions, input.TemplateID)
	if !ok {
		t.Fatal("release definition unavailable")
	}
	for _, mode := range []string{"baseline", "enhanced"} {
		in := input
		in.VideoFilename = name + "/" + mode
		if mode == "enhanced" {
			in.InputAudio = name + "/voice.wav"
			in.VideoV12AudioSync, in.VideoV12Face, in.VideoV12Post, in.VideoRIFEEnabled = true, true, true, true
			in.VideoRIFEMultiplier, in.VideoRIFECheckpoint = 2, "rife426.pth"
			in.VideoV12RefMod1, in.VideoV12RefUse1, in.VideoV12RefStrength1 = name+"/picture.safetensors", "pictures", 0.75
			in.VideoV12RefMod2, in.VideoV12RefUse2, in.VideoV12RefStrength2 = name+"/voice.safetensors", "voice", 0.9
		}
		graph, err := def.buildPrompt(in)
		if err != nil {
			t.Fatal(err)
		}
		if mode == "enhanced" {
			fields := graph["120"].(map[string]any)["inputs"].(map[string]any)
			fields["detect_faces"], fields["mask_protect_strength"] = true, 0.5
			for id, from := range map[string][]any{"901": {"122", 1}, "902": {"124", 1}, "903": {"126", 2}, "904": {"127", 1}} {
				graph[id] = miniMaxH3Node("PreviewAny", map[string]any{"source": from})
			}
		}
		receipt, err := json.MarshalIndent(graph, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, mode+".json"), receipt, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
