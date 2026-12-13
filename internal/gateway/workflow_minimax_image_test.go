package gateway

import (
	"reflect"
	"testing"
)

func TestMiniMaxImageNativeDimensions(t *testing.T) {
	definitions, err := loadWorkflowDefinitions()
	if err != nil {
		t.Fatal(err)
	}
	definition, ok := findWorkflow(definitions, miniMaxImageDefinitionID)
	if !ok {
		t.Fatal("MiniMax H3 Image definition not registered")
	}
	for _, tc := range []struct {
		aspect        string
		mp            float64
		width, height int
		wantErr       bool
	}{
		{"3:4", 4, 1760, 2336, false},
		{"custom", 7.92, 2496, 3328, false},
		{"custom", 0, 3840, 2176, false},
		{"custom", 0, 2176, 3840, false},
		{"custom", 0, 3840, 2160, true},
		{"custom", 0, 4096, 4096, true},
		{"custom", 0, 1761, 2336, true},
	} {
		input := generationForm{Positive: "A ceramic teapot", ModelName: miniMaxImageWeights,
			TextEncoder: "encoder.safetensors", VAE: miniMaxImageVAE, AspectRatio: tc.aspect,
			Width: tc.width, Height: tc.height, OutputMegapixels: tc.mp, Steps: 6, CFG: 1, Denoise: 1}
		graph, err := definition.buildPrompt(input)
		if tc.wantErr {
			if err == nil {
				t.Errorf("accepted unsupported size %dx%d", tc.width, tc.height)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%dx%d: %v", tc.width, tc.height, err)
		}
		condition := graph["4"].(map[string]any)["inputs"].(map[string]any)
		if condition["width"] != tc.width || condition["height"] != tc.height {
			t.Errorf("unexpected native size: %v x %v", condition["width"], condition["height"])
		}
	}
}

func TestMiniMaxImageEditReferenceOrder(t *testing.T) {
	definitions, err := loadWorkflowDefinitions()
	if err != nil {
		t.Fatal(err)
	}
	definition, ok := findWorkflow(definitions, miniMaxImageEditDefinitionID)
	if !ok {
		t.Fatal("MiniMax H3 Image edit definition not registered")
	}
	input := generationForm{TemplateID: "image-to-image", PresetID: miniMaxImageEditPresetID,
		Positive:  "Keep <Picture 1> and add the woman from <Picture 2>.",
		ModelName: miniMaxImageWeights, TextEncoder: "encoder.safetensors", VAE: miniMaxImageVAE,
		Width: 3840, Height: 2176, Steps: 6, CFG: 1, Denoise: 1, InputImage: "landscape.png"}
	input.ReferenceImages[0] = "portrait.png"
	graph, err := definition.buildPrompt(input)
	if err != nil {
		t.Fatal(err)
	}
	condition := graph["4"].(map[string]any)["inputs"].(map[string]any)
	for key, want := range map[string][]any{"images.image_1": {"picture_1", 0}, "images.image_2": {"picture_2", 0}, "vae": {"3", 0}} {
		if !reflect.DeepEqual(condition[key], want) {
			t.Errorf("%s = %v, want %v", key, condition[key], want)
		}
	}
	if got := graph["picture_2"].(map[string]any)["inputs"].(map[string]any)["image"]; got != "portrait.png" {
		t.Fatalf("second reference = %v", got)
	}
	input.ReferenceImages[0], input.ReferenceImages[1] = "", "portrait.png"
	if _, err := definition.buildPrompt(input); err == nil {
		t.Fatal("accepted a gap in reference numbering")
	}
}
