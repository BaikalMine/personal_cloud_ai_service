package gateway

import (
	"errors"
	"strconv"
	"strings"
)

const kreaLatentRefineMaxSeed = (1 << 50) - 1
const kreaRealixPresetID = "krea2-realix-local"
const kreaRealixDefinitionID = "text-to-image-krea2-realix"
const kreaRealixFaceDetector = "bbox/face_yolov8n.pt"
const kreaRealixLUTName = "Cool_Natural_Breeze.cube"

func kreaRealixWorkflowManifest() workflowManifest {
	m := krea2TextWorkflowManifest()
	m.ID, m.DefinitionID, m.Version = kreaRealixPresetID, kreaRealixDefinitionID, "1-local"
	m.Name = "Krea2 · Realix (локальный)"
	m.Description = "Два прохода Krea2, латентное масштабирование и отдельная обработка лица."
	m.RequiredClasses = []string{"UNETLoader", "CLIPLoader", "VAELoader", "CLIPTextEncode", "EmptyLatentImage", "KSampler", "VAEDecodeTiled", "LatentUpscale", "SaveImage"}
	m.Modes[0].Description = "Генерация по промпту с необязательным фотореференсом для ассистента."
	m.Modes[0].InputLimits["image"] = workflowLimit{Maximum: 1}
	m.Inputs = []workflowInputManifest{{ID: "prompt_reference", Kind: "image", Name: "Референс для промпта", FormFields: []string{"input_image"}}}
	m.PromptAssistant.Rules = append(m.PromptAssistant.Rules, "Фото используется только ассистентом: перенести в текст позу, кадрирование и свет. Диффузионная модель получает только итоговый текст.")
	m.Parameters = append(m.Parameters,
		stringWorkflowParameter("krea_refine_seed", "KreaRefineSeed", "Seed деталей", "upscale", "", 16),
		stringWorkflowParameter("krea_realix_trigger", "KreaRealixTrigger", "Триггер LoRA", "prompt", "", 96),
		booleanWorkflowParameter("krea_realix_lut", "KreaRealixLUT", "LUT Natural Breeze", "detail", false),
		booleanWorkflowParameter("krea_realix_face", "KreaRealixFace", "Обработка лица", "detail", false))
	m.Branches = append(m.Branches,
		workflowBranchManifest{ID: "face", Name: "Обработка лица", ToggleParameter: "krea_realix_face",
			RequiredClasses: []string{"UltralyticsDetectorProvider", "FaceDetailer"}, Order: 35},
		workflowBranchManifest{ID: "lut", Name: "LUT Natural Breeze", ToggleParameter: "krea_realix_lut",
			RequiredClasses: []string{"LCApplyLUT"}, Order: 90})
	m.QualityProfiles = nil
	for i := range m.Parameters {
		parameter := &m.Parameters[i]
		switch parameter.Name {
		case "base_megapixels":
			parameter.Default = 1.4
		case "output_megapixels":
			maximum := 4.0
			parameter.Default, parameter.Maximum = maximum, &maximum
		case "steps":
			parameter.Default = 8
		case "cfg":
			parameter.Default = 1.0
		case "upscale_steps":
			parameter.Default = 6
		case "upscale_auto_denoise":
			parameter.Default = false
		case "upscale_denoise":
			parameter.Default = 0.18
		case "upscale_sampler":
			parameter.Default = "euler"
		}
	}
	return m
}

func kreaRealixTrigger(input generationForm) string {
	return strings.Trim(input.KreaRealixTrigger, " ,\t")
}

func kreaRealixPrefixedPrompt(trigger, prompt string) string {
	first, _, _ := strings.Cut(prompt, ",")
	if trigger == "" || strings.EqualFold(strings.TrimSpace(first), trigger) {
		return prompt
	}
	return trigger + ", " + prompt
}

func applyKreaRealixLUT(nodes map[string]map[string]any, image []any) []any {
	const id = "gateway_realix_lut"
	nodes[id] = map[string]any{"class_type": "LCApplyLUT", "inputs": map[string]any{
		"image": image, "lut_name": kreaRealixLUTName, "strength": 0.2, "log": false, "interpolation": "tetrahedral",
	}}
	return []any{id, 0}
}

func kreaRefineSeed(input generationForm) (int64, error) {
	if input.KreaRefineSeed == "" {
		return (input.Seed ^ 0x269ec3a5745) & kreaLatentRefineMaxSeed, nil
	}
	seed, err := strconv.ParseUint(input.KreaRefineSeed, 10, 50)
	if err != nil {
		return 0, errors.New("Seed второго прохода должен быть целым числом от 0 до 1125899906842623")
	}
	return int64(seed), nil
}

func validateKreaLatentRefine(input generationForm) error {
	switch input.KreaStage2Space {
	case "", "pixel":
		return nil
	case "latent":
		if input.Width < 256 || input.Height < 256 || max(input.Width, input.Height) > 4096 ||
			input.Width%16 != 0 || input.Height%16 != 0 || int64(input.Width)*int64(input.Height) > 4*1024*1024 {
			return errors.New("Латентный проход Realix: итоговые стороны должны быть кратны 16, до 4096 и суммарно не больше 4 МП")
		}
		baseWidth, baseHeight := baseGenerationDimensions(input.Width, input.Height, input.BaseMegapixels)
		if baseWidth >= input.Width || baseHeight >= input.Height {
			return errors.New("Латентный проход Realix: итоговое разрешение должно быть больше базового")
		}
		_, err := kreaRefineSeed(input)
		return err
	default:
		return errors.New("Неизвестный режим второго прохода Krea2")
	}
}

// Replace only the pixel resize and re-encode, keeping the existing Krea2 model,
// conditioning, LoRAs, and optional processing after the refinement.
func applyKreaLatentRefine(nodes map[string]map[string]any, input generationForm) {
	if input.KreaStage2Space != "latent" {
		return
	}
	const id = "gateway_krea_latent_resize"
	nodes[id] = map[string]any{
		"class_type": "LatentUpscale",
		"inputs": map[string]any{
			"samples": []any{"9", 0}, "upscale_method": "bislerp", "width": input.Width, "height": input.Height, "crop": "disabled",
		},
	}
	delete(nodes, "11")
	delete(nodes, "12")
	if !input.ColorTransfer {
		delete(nodes, "10")
	}
	seed, _ := kreaRefineSeed(input) // Already checked by normalizeAndValidate.
	if sampler, ok := workflowNodeInputs(nodes, "13"); ok {
		sampler["latent_image"] = []any{id, 0}
		sampler["seed"] = seed
	}
	if sampler, ok := workflowNodeInputs(nodes, "14"); ok {
		sampler["seed"] = seed
	}
}

func applyKreaRealixFace(nodes map[string]map[string]any, input generationForm, image, model []any, clip string) []any {
	const detector, face, text = "gateway_realix_bbox", "gateway_realix_face", "gateway_realix_face_prompt"
	nodes[detector] = map[string]any{"class_type": "UltralyticsDetectorProvider", "inputs": map[string]any{"model_name": kreaRealixFaceDetector}}
	nodes[text] = map[string]any{"class_type": "CLIPTextEncode", "inputs": map[string]any{
		"text": kreaRealixPrefixedPrompt(kreaRealixTrigger(input), "close-up of the face, natural skin and eye detail"), "clip": []any{clip, 1},
	}}
	seed, _ := kreaRefineSeed(input)
	nodes[face] = map[string]any{"class_type": "FaceDetailer", "inputs": map[string]any{
		"image": image, "model": model, "clip": []any{clip, 1}, "vae": []any{"3", 0},
		"positive": []any{text, 0}, "negative": []any{"7", 0}, "bbox_detector": []any{detector, 0},
		"guide_size": 512, "guide_size_for": true, "max_size": 768, "seed": seed, "steps": 6, "cfg": 1,
		"sampler_name": "euler", "scheduler": "simple", "denoise": 0.18, "feather": 24, "noise_mask": true, "force_inpaint": true,
		"bbox_threshold": 0.55, "bbox_dilation": 8, "bbox_crop_factor": 1.8, "sam_detection_hint": "none",
		"sam_dilation": 0, "sam_threshold": 0.93, "sam_bbox_expansion": 0, "sam_mask_hint_threshold": 0.7,
		"sam_mask_hint_use_negative": "False", "drop_size": 32, "wildcard": "", "cycle": 1,
	}}
	return []any{face, 0}
}
