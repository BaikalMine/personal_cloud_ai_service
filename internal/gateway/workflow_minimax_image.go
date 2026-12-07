package gateway

import (
	"errors"
	"strconv"
	"strings"
)

const miniMaxImagePresetID = "minimax-h3-image"
const modelFamilyMiniMaxImage = "minimax_h3_image"
const miniMaxImageDefinitionID = "text-to-image-" + modelFamilyMiniMaxImage
const miniMaxImageEditPresetID = "minimax-h3-image-edit"
const miniMaxImageEditDefinitionID = "image-to-image-" + modelFamilyMiniMaxImage
const miniMaxImageEditMaxImages = 4
const miniMaxImageWeights = "minimax_h3_image_pruned_int8_convrot.safetensors"
const miniMaxImageVAE = "minimax_h3_image_vae_fp16.safetensors"
const miniMaxImageMaxPixels = 3840 * 2176

func miniMaxImageWorkflowManifest() workflowManifest {
	parameters := make([]workflowParameterManifest, 0)
	for _, p := range commonImageWorkflowParameters(6, 1, 1) {
		switch p.Name {
		case "negative_prompt", "denoise", "max_longest_side":
			continue
		case "width":
			p.Default, p.Minimum, p.Step = 1760, workflowNumber(256), workflowNumber(32)
		case "height":
			p.Default, p.Minimum, p.Step = 2336, workflowNumber(256), workflowNumber(32)
		case "output_megapixels":
			p.Default, p.Minimum, p.Maximum, p.Step = 4, workflowNumber(3.6), workflowNumber(7.97), workflowNumber(0.01)
		case "dimension_multiple":
			p.Default, p.Options = 32, []workflowOption{option(32, "32")}
		case "steps":
			p.Minimum, p.Maximum = workflowNumber(6), workflowNumber(6)
		case "cfg":
			p.Maximum = workflowNumber(1)
		case "sampler":
			p.Options = []workflowOption{option("euler", "Euler")}
		case "scheduler":
			p.Default, p.Options = "simple", []workflowOption{option("simple", "Simple")}
		}
		parameters = append(parameters, p)
	}
	return workflowManifest{
		ID: miniMaxImagePresetID, Version: "1", DefinitionID: miniMaxImageDefinitionID, TemplateID: "text-to-image", Family: modelFamilyMiniMaxImage,
		Name: "MiniMax H3 Image", Description: "Генерация изображений MiniMax H3 в 6 шагов.", ModelFamilies: []string{modelFamilyMiniMaxImage},
		Modes:      []workflowModeManifest{{ID: "text", Name: "Текст в изображение", Default: true, InputLimits: map[string]workflowLimit{"image": {Maximum: 0}}}},
		Parameters: parameters, RequiredClasses: []string{"UNETLoader", "CLIPLoader", "VAELoader", "MiniMaxH3ImageConditioning", "ConditioningZeroOut", "KSampler", "VAEDecode", "SaveImage"},
		PromptAssistant: workflowAssistantManifest{Profile: "workflow-default", Allowed: true, Rules: []string{"Опиши один законченный кадр. Текст, который должен быть на изображении, сохрани без перевода."}},
		Output:          workflowOutputManifest{Kinds: []string{"image"}},
	}
}

func miniMaxImageEditWorkflowManifest() workflowManifest {
	manifest := miniMaxImageWorkflowManifest()
	manifest.ID, manifest.DefinitionID, manifest.TemplateID = miniMaxImageEditPresetID, miniMaxImageEditDefinitionID, "image-to-image"
	manifest.Name = "MiniMax H3 Image · редактирование"
	manifest.Description = "Правка первого фото по промту и до трёх дополнительных референсов."
	manifest.Inputs = []workflowInputManifest{flux2EditImageInput()}
	manifest.Modes = []workflowModeManifest{{ID: "edit", Name: "Фото и промт", Default: true, InputLimits: map[string]workflowLimit{"image": {Minimum: 1, Maximum: miniMaxImageEditMaxImages}}}}
	manifest.RequiredClasses = append(manifest.RequiredClasses, "LoadImage")
	manifest.PromptAssistant.Rules = []string{
		"Первое фото — основной кадр. Ссылайся на изображения как <Picture 1>, <Picture 2> и далее.",
		"Опиши итоговый кадр: что меняется, что берётся из дополнительных референсов и что нужно сохранить в исходном фото. Не выдумывай детали референсов.",
	}
	return manifest
}

func miniMaxImageModels(info map[string]comfyNodeInfo, diffusion, encoders, vaes []string) []generationModel {
	match := func(filename string) func(string) bool {
		return func(name string) bool {
			name = normalizeGenerationModelPath(name)
			return name == filename || strings.HasSuffix(name, "\\"+filename)
		}
	}
	encoder := firstMatchingModel(encoders, match("qwen3vl_32b_minimax_h3_nvfp4_awq.safetensors"), match("qwen3vl_32b_minimax_h3_int8_convrot.safetensors"))
	vae := firstMatchingModel(vaes, match(miniMaxImageVAE))
	var models []generationModel
	for _, name := range diffusion {
		if !match(miniMaxImageWeights)(name) {
			continue
		}
		model := generationModel{ID: generationModelID(modelFamilyMiniMaxImage, name), Name: name, DisplayName: "MiniMax H3 Image · INT8 ConvRot",
			Family: modelFamilyMiniMaxImage, TextEncoder: encoder, VAE: vae, DefaultSteps: 6, DefaultCFG: 1, DefaultSampler: "euler", DefaultScheduler: "simple"}
		model.Available = encoder != "" && vae != "" && exactModel(comfyChoiceStrings(info, "CLIPLoader", "type"), "minimax") != "" &&
			hasGenerationNodes(info, miniMaxImageWorkflowManifest().RequiredClasses...)
		model.SupportsImage = model.Available && hasGenerationNodes(info, "LoadImage")
		if !model.Available {
			model.Reason = "Нужны нода MiniMax H3 Image, энкодер Qwen3‑VL 32B и VAE для изображений"
		}
		models = append(models, model)
	}
	return models
}

func normalizeMiniMaxImage(input *generationForm) error {
	if input.Width%32 != 0 || input.Height%32 != 0 || input.Width*input.Height > miniMaxImageMaxPixels {
		return errors.New("MiniMax H3 Image: стороны должны быть кратны 32, максимум 8 355 840 пикселей")
	}
	if input.Width*input.Height < 3500000 {
		return errors.New("MiniMax H3 Image: выберите размер около 4 Мп или больше")
	}
	if input.TemplateID == "image-to-image" || input.PresetID == miniMaxImageEditPresetID {
		if strings.TrimSpace(input.InputImage) == "" || input.imageCount() > miniMaxImageEditMaxImages {
			return errors.New("MiniMax H3 Image: добавьте исходное фото и не более трёх референсов")
		}
		missing := false
		for _, name := range input.ReferenceImages {
			if strings.TrimSpace(name) == "" {
				missing = true
			} else if missing {
				return errors.New("MiniMax H3 Image: добавьте референсы по порядку, без пропущенных номеров")
			}
		}
	} else if input.imageCount() != 0 {
		return errors.New("Этот режим MiniMax H3 Image создаёт изображение из текста")
	}
	input.Steps, input.CFG, input.Denoise, input.Negative = 6, 1, 1, ""
	input.Sampler, input.Scheduler = "euler", "simple"
	return nil
}

func buildMiniMaxImagePrompt(input generationForm) map[string]any {
	graph := map[string]any{}
	add := func(id, class string, inputs map[string]any) {
		graph[id] = map[string]any{"class_type": class, "inputs": inputs}
	}
	add("1", "UNETLoader", map[string]any{"unet_name": input.ModelName, "weight_dtype": "default"})
	add("2", "CLIPLoader", map[string]any{"clip_name": input.TextEncoder, "type": "minimax", "device": "default"})
	add("3", "VAELoader", map[string]any{"vae_name": input.VAE})
	conditioning := map[string]any{"clip": []any{"2", 0}, "vae": []any{"3", 0}, "prompt": input.Positive, "width": input.Width, "height": input.Height}
	if input.TemplateID == "image-to-image" || input.PresetID == miniMaxImageEditPresetID {
		for index, name := range input.images() {
			number := strconv.Itoa(index + 1)
			nodeID := "picture_" + number
			add(nodeID, "LoadImage", map[string]any{"image": name})
			conditioning["images.image_"+number] = []any{nodeID, 0}
		}
	}
	add("4", "MiniMaxH3ImageConditioning", conditioning)
	add("5", "ConditioningZeroOut", map[string]any{"conditioning": []any{"4", 0}})
	add("6", "KSampler", map[string]any{"model": []any{"1", 0}, "positive": []any{"4", 0}, "negative": []any{"5", 0}, "latent_image": []any{"4", 1}, "seed": input.Seed, "steps": 6, "cfg": 1, "sampler_name": "euler", "scheduler": "simple", "denoise": 1})
	add("7", "VAEDecode", map[string]any{"samples": []any{"6", 0}, "vae": []any{"3", 0}})
	add("8", "SaveImage", map[string]any{"images": []any{"7", 0}, "filename_prefix": "AI-Gateway-MiniMax-H3-Image"})
	return graph
}
