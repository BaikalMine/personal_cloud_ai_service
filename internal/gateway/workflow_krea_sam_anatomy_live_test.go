package gateway

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestKreaSAMAnatomyFixtures(t *testing.T) {
	dir := os.Getenv("KREA_COMPARISON_APPROVED_OUTPUT")
	if dir == "" {
		t.Skip("explicit opt-in real GPU test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	app, owner := openFencedComparison(t, ctx)
	cfg := app.harnessUltraExecutorCatalog(ctx)
	if !cfg.Online {
		t.Fatal("ComfyUI catalog is unavailable")
	}
	const description = "Naturalistic fine-art studio reference photo of a 32-year-old adult woman, standing in a neutral pose, front view, relaxed arms at her sides, soft daylight and a gray cyclorama, realistic anatomy, no makeup, no suggestive pose"
	cases := []struct {
		name, prompt string
	}{
		{"studio-full", description + ", standing nude, framed from head to feet"},
		{"studio-crop", description + ", standing nude, framed from shoulders to knees"},
		{"studio-covered", description + ", wearing an opaque crew-neck shirt and trousers, framed from shoulders to knees"},
	}
	for i, tc := range cases {
		id, err := kreaComparisonUUID()
		if err != nil {
			t.Fatal(err)
		}
		f := kreaProTestInput()
		f.ModelName = `Krea2\gonzaLomoKrea2_v50_int8_convrot_clean.safetensors`
		f.VAE = "qwen_image_vae.safetensors"
		f.Positive, f.KreaProMode, f.KreaProUpscaler = tc.prompt, "text", "none"
		f.Width, f.Height, f.Steps, f.CFG, f.Denoise = 704, 1024, 8, 1, 1
		f.Seed = int64(874010 + i)
		graph, err := buildKreaProPrompt(f)
		if err != nil {
			t.Fatal(err)
		}
		fields := graph["4071"].(map[string]any)["inputs"].(map[string]any)
		fields["path"], fields["filename"], fields["filename_prefix"] = "harness-ultra/"+id, "result", "Krea2-SAM-QA"
		if issues := validateComfyPrompt(cfg.ObjectInfo.Schema, graph); len(issues) > 0 {
			t.Fatalf("%s live schema: %+v", tc.name, issues)
		}
		v := kreaLiveVariant{name: tc.name, id: id, data: graph, outputs: []kreaLiveOutput{{"4071", tc.name, f.Width, f.Height}}}
		if !runKreaComparisonVariant(t, ctx, app, owner, dir, v) || t.Failed() {
			t.Fatalf("stopping after %s", tc.name)
		}
	}
}
