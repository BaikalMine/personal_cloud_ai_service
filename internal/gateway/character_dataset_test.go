package gateway

import (
	"net/url"
	"reflect"
	"strings"
	"testing"

	"ai-access-gateway/internal/domain"
)

func TestCharacterDatasetSceneCatalogAndBoundaries(t *testing.T) {
	expected := map[string]int{"core24": 24, "lifestyle": 20, "lighting": 25, "expressions": 25, "headshots": 25, "action": 20}
	if len(characterDatasetPacks) != len(expected) {
		t.Fatalf("got %d scene packs", len(characterDatasetPacks))
	}
	for _, pack := range characterDatasetPacks {
		if len(pack.Scenes) != expected[pack.ID] || pack.Label == "" {
			t.Fatalf("invalid scene pack %q (%d scenes)", pack.ID, len(pack.Scenes))
		}
		delete(expected, pack.ID)
		seen := make(map[string]bool)
		for _, scene := range pack.Scenes {
			if strings.TrimSpace(scene) == "" || seen[scene] || validateGenerationPrompt(scene) != nil {
				t.Fatalf("invalid built-in scene in %s", pack.ID)
			}
			seen[scene] = true
		}
	}
	form := url.Values{
		"batch_mode": {"character_dataset"}, "batch_count": {"4"},
		"batch_scene_pack": {"core24"}, "batch_scene_start": {"21"},
	}
	spec, err := parseGenerationBatchSpec(form)
	if err != nil {
		t.Fatal(err)
	}
	got, err := characterDatasetScenes(spec)
	pack, _ := characterDatasetPackByID("core24")
	if err != nil || !reflect.DeepEqual(got, pack.Scenes[20:]) {
		t.Fatalf("incorrect final range: %v", err)
	}
	for _, v := range []string{"", "0", "1.5", "22", "99999999"} {
		form.Set("batch_scene_start", v)
		if _, err := parseGenerationBatchSpec(form); err == nil {
			t.Errorf("accepted start %q", v)
		}
	}
	form.Set("batch_scene_start", "1")
	form.Set("batch_scene_pack", "unknown")
	if _, err := parseGenerationBatchSpec(form); err == nil {
		t.Fatal("accepted unknown pack")
	}
}

func TestCharacterDatasetBaseAndDurableView(t *testing.T) {
	spec := generationBatchSpec{Mode: generationBatchCharacterDataset, Count: 3, SceneStart: 2, ParameterName: "core24"}
	input := generationForm{TemplateID: "image-to-image", PresetID: characterDatasetPresetID, Seed: 42, Positive: "Leave freckles visible."}
	if err := prepareCharacterDatasetBase(&input, spec); err == nil {
		t.Fatal("accepted absent primary reference")
	}
	input.InputImage = "gateway/ref-a.png"
	input.ReferenceImages[0] = "gateway/ref-b.png"
	if err := prepareCharacterDatasetBase(&input, spec); err != nil {
		t.Fatal(err)
	}
	if !input.KreaDatasetIdentity || input.Seed != 42 || !strings.Contains(input.Positive, "<Picture 1>") ||
		!strings.Contains(input.Positive, "<Picture 2>") || !strings.HasSuffix(input.Positive, "Leave freckles visible.") {
		t.Fatalf("wrong dataset input: %q", input.Positive)
	}
	form := url.Values{
		"template_id": {"image-to-image"}, "generation_workflow": {characterDatasetPresetID},
		characterDatasetJobField: {"true"}, "positive_prompt": {input.Positive},
	}
	ordinary := input
	ordinary.KreaDatasetIdentity = false
	if generationJobPayloadValues(ordinary, form)[characterDatasetJobField] != "" {
		t.Fatal("a request field marked a regular job as a dataset job")
	}
	values := generationJobPayloadValues(input, form)
	restored, err := parseGenerationValues(t.Context(), generationJobFormValues(values))
	if err != nil || !restored.KreaDatasetIdentity || restored.Positive != input.Positive || restored.Seed != 42 {
		t.Fatalf("lost dataset inputs after queue round trip: %v", err)
	}
	view := makeGenerationBatchView(domain.GenerationBatch{
		Mode: domain.GenerationBatchParameter, ParameterName: characterDatasetParamPrefix + "core24",
	}, []generationJobView{{JobID: "a", Seed: 42, ExperimentValue: "scene 2"}, {JobID: "b", Seed: 42, ExperimentValue: "scene 3"}})
	if view.Mode != string(generationBatchCharacterDataset) || view.ParameterName != "core24" || len(view.Differences) != 1 || view.Differences[0].Name != "character_scene" {
		t.Fatalf("dataset was not projected from the existing batch schema: %+v", view)
	}
}

func TestCharacterDatasetSceneOverridesStayInsideSelectedRange(t *testing.T) {
	values := url.Values{"batch_mode": {"character_dataset"}, "batch_count": {"3"},
		"batch_scene_pack": {"core24"}, "batch_scene_start": {"21"},
		characterDatasetOverridesField: {`[{"number":21,"text":"  Natural side light in a quiet studio.  "},{"number":23,"text":"A full-body portrait outdoors."}]`}}
	spec, err := parseGenerationBatchSpec(values)
	if err != nil {
		t.Fatal(err)
	}
	scenes, err := characterDatasetScenes(spec)
	pack, _ := characterDatasetPackByID("core24")
	if err != nil || len(scenes) != 3 || scenes[0] != "Natural side light in a quiet studio." ||
		scenes[1] != pack.Scenes[21] || scenes[2] != "A full-body portrait outdoors." || pack.Scenes[20] == scenes[0] {
		t.Fatalf("overrides changed the wrong scene or the catalog: %#v: %v", scenes, err)
	}
	input := generationForm{TemplateID: "image-to-image", PresetID: characterDatasetPresetID, InputImage: "gateway/a.png", Positive: "Keep the colors muted."}
	if err := prepareCharacterDatasetBase(&input, spec); err != nil || !strings.Contains(input.Positive, "same person as <Picture 1>") ||
		!strings.Contains(input.Positive, scenes[0]) || !strings.HasSuffix(input.Positive, "Keep the colors muted.") {
		t.Fatalf("scene lost identity or common direction: %q, %v", input.Positive, err)
	}
	for _, raw := range []string{`{}`, `null`, `[{"number":20,"text":"outside"}]`, `[{"number":24,"text":"outside"}]`,
		`[{"number":21,"text":" "}]`, `[{"number":21,"text":"A"},{"number":21,"text":"B"}]`,
		`[{"number":21,"text":"` + strings.Repeat("a", 1201) + `"}]`} {
		values.Set(characterDatasetOverridesField, raw)
		if _, err := parseGenerationBatchSpec(values); err == nil {
			t.Errorf("accepted invalid override (length %d)", len(raw))
		}
	}
}

func TestCharacterDatasetIdentityGraph(t *testing.T) {
	definitions, err := loadWorkflowDefinitions()
	if err != nil {
		t.Fatal(err)
	}
	definition, ok := findWorkflow(definitions, "image-to-image-krea2")
	if !ok {
		t.Fatal("missing Krea2 edit")
	}
	input := generationForm{
		ModelName: "krea.safetensors", VAE: "vae.safetensors", TextEncoder: "clip.safetensors", IdentityLora: "identity.safetensors",
		InputImage: "gateway/ref-a.png", Positive: "Photograph of <Picture 1>.", Width: 1024, Height: 1024,
		Seed: 42, Steps: 8, CFG: 1, Denoise: 1, Sampler: "euler", Scheduler: "simple", ReferenceBoost: 2,
	}
	for _, example := range []struct{ dual, preencode bool }{{false, true}, {true, true}, {true, false}} {
		if example.dual {
			input.ReferenceImages[0] = "gateway/ref-b.png"
		}
		graph, err := definition.buildPrompt(input)
		if err != nil {
			t.Fatal(err)
		}
		schema := comfySchemaCatalog{}
		if example.preencode {
			schema.Nodes = map[string]comfyNodeSchema{"Krea2EditModelPatch": {Optional: map[string]comfyInputSchema{"target_latent": {}}}}
		}
		patch := graph["8"].(map[string]any)["inputs"].(map[string]any)
		ground := graph["9"].(map[string]any)["inputs"].(map[string]any)
		main, mainPixel := patch["source_latent"], patch["source_image"]
		aux, auxPixel := patch["source_latent_b"], patch["source_image_b"]
		groundMain, groundAux := ground["image"], ground["image_b"]
		applyCharacterDatasetIdentityGraph(schema, graph)
		if example.dual {
			if !reflect.DeepEqual(patch["source_latent_b"], main) || !reflect.DeepEqual(patch["source_image_b"], mainPixel) ||
				!reflect.DeepEqual(patch["source_latent"], aux) || !reflect.DeepEqual(patch["source_image"], auxPixel) {
				t.Fatal("primary photo must get the last identity slot")
			}
		} else if !reflect.DeepEqual(patch["source_latent"], main) || patch["source_latent_b"] != nil {
			t.Fatal("single reference changed or an extra slot was created")
		}
		if !reflect.DeepEqual(ground["image"], groundMain) || !reflect.DeepEqual(ground["image_b"], groundAux) {
			t.Fatal("the numbering of grounded pictures changed")
		}
		latent := graph["11"].(map[string]any)["inputs"].(map[string]any)["latent_image"]
		if example.preencode && !reflect.DeepEqual(patch["target_latent"], latent) || !example.preencode && patch["target_latent"] != nil {
			t.Fatal("target latent is not conditional on the live node schema")
		}
	}
}

func TestCharacterDatasetIdentityWeightName(t *testing.T) {
	const weight = "krea2_identity_edit_v2.safetensors"
	const nested = `Krea2\Utilities\` + weight
	values := []string{"krea2_general_edit_v2.safetensors", "nonstandard_" + weight, nested}
	if got := uniqueModelBasename(values, weight); got != nested {
		t.Fatalf("wanted canonical nested choice, got %q", got)
	}
	if got := uniqueModelBasename(append(values, "Other/"+weight), weight); got != "" {
		t.Fatalf("ambiguous dependency selected: %q", got)
	}
}

func TestKreaEditPresetDoesNotSelectFineTunes(t *testing.T) {
	model := generationModel{Family: modelFamilyKrea2, Available: true, SupportsImage: true}
	mixed := model
	mixed.Name = `Krea2\third-party_krea2_Turbo_v4.safetensors`
	official := model
	official.Name = "Krea2/krea2TurboFP8_krea2TURBO.safetensors"
	official.ID = "known-turbo"
	official.DisplayName = generationModelDisplayName(official.Name)
	catalog := generationModelCatalog{Groups: []generationModelGroup{{Models: []generationModel{mixed}}}}
	if _, ok := findGenerationPreset(buildGenerationPresets(catalog), characterDatasetPresetID, "image-to-image"); ok {
		t.Fatal("enabled Krea2 Edit with only a third-party Turbo checkpoint")
	}
	catalog.Groups[0].Models = append(catalog.Groups[0].Models, official)
	got, ok := findGenerationPreset(buildGenerationPresets(catalog), characterDatasetPresetID, "image-to-image")
	if !ok || got.ModelID != official.ID {
		t.Fatalf("did not select the known Turbo checkpoint: %#v", got)
	}
}

func TestKrea2EditDenoiseCompatibility(t *testing.T) {
	required := map[string]comfyInputSchema{
		"mode":        {Default: "smart", Choices: []any{"smart", "legacy"}},
		"luma":        {Default: 1.0},
		"chroma":      {Default: 1.0},
		"keep_detail": {Default: 0.5},
	}
	inputs := map[string]any{"blur_strength": 1.2}
	graph := map[string]any{"15": map[string]any{"class_type": "LCImageDenoise", "inputs": inputs}}
	applyKrea2EditDenoiseCompatibility(comfySchemaCatalog{}, graph)
	if len(inputs) != 1 {
		t.Fatal("sent new fields to an older node")
	}
	schema := comfySchemaCatalog{Nodes: map[string]comfyNodeSchema{"LCImageDenoise": {Required: required}}}
	applyKrea2EditDenoiseCompatibility(schema, graph)
	if inputs["mode"] != "legacy" || inputs["blur_strength"] != 1.2 || inputs["luma"] != 1.0 || inputs["chroma"] != 1.0 || inputs["keep_detail"] != 0.5 {
		t.Fatalf("unexpected compatible inputs: %#v", inputs)
	}
}
