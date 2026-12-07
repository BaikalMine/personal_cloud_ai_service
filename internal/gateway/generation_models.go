package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"sort"
	"strings"
	"time"
)

const (
	modelFamilyCheckpoint     = "checkpoint"
	modelFamilyKrea2          = "krea2"
	modelFamilyFlux2          = "flux2"
	modelFamilyQwen21         = "qwen21"
	modelFamilyMiniMaxH3      = "minimax_h3"
	miniMaxH3ReferenceWeights = "MiniMax\\MiniMax_H3_Ref2VA_pruned_int8_convrot.safetensors"
)

type generationModel struct {
	ID                   string
	Name                 string
	DisplayName          string
	Family               string
	Available            bool
	Reason               string
	TextEncoder          string
	VAE                  string
	AudioVAE             string
	ReferenceModel       string
	Lora                 string
	LoraStrength         float64
	IdentityLora         string
	IdentityLoraV2       string
	SupportsImage        bool
	VideoIntegratedTurbo bool
	VideoReferenceOnly   bool
	AIHubOnly            bool
	AIHubMinSteps        int
	AIHubMaxSteps        int
	AIHubCarouselSteps   int
	AIHubMotionGuide     bool
	AIHubPoseTransfer    bool
	DefaultSteps         int
	DefaultCFG           float64
	DefaultSampler       string
	DefaultScheduler     string
	DefaultVideoShift    int
	DefaultAudioShift    int
}

type generationModelGroup struct {
	Name   string
	Models []generationModel
}

type generationModelCatalog struct {
	Online            bool
	AvailableCount    int
	Groups            []generationModelGroup
	LoraGroups        []generationLoraGroup
	FluxLoraGroups    []generationLoraGroup
	MiniMaxLoraGroups []generationLoraGroup
	MossLoraGroups    []generationLoraGroup
	QwenLoraGroups    []generationLoraGroup
	byID              map[string]generationModel
	ObjectInfo        comfyObjectInfoSnapshot
}

type generationLora struct {
	Name            string
	DisplayName     string
	DefaultStrength float64
	Default         bool
}

const miniMaxH3LoraDirectory = "MiniMaxH3\\"

type generationLoraGroup struct {
	Name  string
	Loras []generationLora
}

type generationPreset struct {
	ID               string
	TemplateID       string
	Name             string
	Description      string
	ModelID          string
	ModelName        string
	ModelCount       int
	Family           string
	Available        bool
	Reason           string
	RequiresImage    bool
	AllowsImages     bool
	AdminOnly        bool
	Restricted       bool
	Restriction      string
	MaxInputImages   int
	DefaultSteps     int
	DefaultCFG       float64
	DefaultSampler   string
	DefaultScheduler string
	LoraStrength     float64
}

type comfyNodeInfo struct {
	Input struct {
		Required map[string]json.RawMessage `json:"required"`
		Optional map[string]json.RawMessage `json:"optional"`
		Hidden   map[string]json.RawMessage `json:"hidden"`
	} `json:"input"`
	Output       []json.RawMessage `json:"output"`
	DisplayName  string            `json:"display_name"`
	PythonModule string            `json:"python_module"`
	Category     string            `json:"category"`
}

func isQwen21ModelPath(name string) bool {
	folder, _, found := strings.Cut(strings.ReplaceAll(strings.ToLower(name), "\\", "/"), "/")
	if !found {
		return false
	}
	switch folder {
	case "qwen 2.1", "qwen2.1", "qwenimage2.1", "base_qwen_2_1":
		return true
	default:
		return false
	}
}

func (a *App) comfyGenerationModels(ctx context.Context) generationModelCatalog {
	catalog := generationModelCatalog{byID: make(map[string]generationModel)}
	snapshot, err := a.comfyObjectInfo(ctx, false)
	if err != nil {
		return catalog
	}
	catalog = buildGenerationModelCatalog(snapshot.Info)
	catalog.ObjectInfo = snapshot
	catalog.Online = snapshot.Source != comfyObjectInfoLastKnownGood
	return catalog
}

func buildGenerationModelCatalog(info map[string]comfyNodeInfo) generationModelCatalog {
	catalog := generationModelCatalog{Online: true, byID: make(map[string]generationModel)}
	catalog.ObjectInfo = comfyObjectInfoSnapshot{Info: info, Schema: buildComfySchemaCatalog(info, time.Time{}, ""), Source: comfyObjectInfoLive}
	checkpoints := comfyChoiceStrings(info, "CheckpointLoaderSimple", "ckpt_name")
	diffusion := comfyChoiceStrings(info, "UNETLoader", "unet_name")
	encoders := comfyChoiceStrings(info, "CLIPLoader", "clip_name")
	vaes := comfyChoiceStrings(info, "VAELoader", "vae_name")
	loras := comfyChoiceStrings(info, "LoraLoader", "lora_name")
	catalog.LoraGroups = buildGenerationLoraGroups(loras)
	catalog.FluxLoraGroups = buildFlux2LoraGroups(loras)
	modelOnlyLoras := comfyChoiceStrings(info, "LoraLoaderModelOnly", "lora_name")
	qwenLoras := append(append([]string{}, loras...), modelOnlyLoras...)
	catalog.QwenLoraGroups = buildQwen21LoraGroups(qwenLoras)
	catalog.MiniMaxLoraGroups = buildMiniMaxH3LoraGroups(loras)

	checkpointModels := make([]generationModel, 0, len(checkpoints))
	for _, name := range checkpoints {
		if isFlux2ModelReference(name) {
			continue
		}
		checkpointModels = append(checkpointModels, generationModel{
			ID: generationModelID(modelFamilyCheckpoint, name), Name: name, DisplayName: generationModelDisplayName(name), Family: modelFamilyCheckpoint,
			Available: true, SupportsImage: false, DefaultSteps: 25, DefaultCFG: 7, DefaultSampler: "euler", DefaultScheduler: "normal",
		})
	}
	if len(checkpointModels) > 0 {
		catalog.Groups = append(catalog.Groups, generationModelGroup{Name: "Обычные checkpoint", Models: checkpointModels})
	}

	kreaEncoder, kreaVAE := kreaCompanionAssets(encoders, vaes)
	kreaLora := exactModel(loras, "lenovo_krea2.safetensors")
	identityChoices := modelOnlyLoras
	if len(identityChoices) == 0 {
		identityChoices = loras
	}
	kreaIdentityLora := exactModel(identityChoices, "krea2_identity_edit_v1_2.safetensors")
	kreaIdentityLoraV2 := uniqueModelBasename(identityChoices, "krea2_identity_edit_v2.safetensors")
	if kreaIdentityLora == "" {
		kreaIdentityLora = kreaIdentityLoraV2
	}
	qwenEncoder := exactModel(encoders, "QwenImage2.1\\qwen3vl_8b_int8_convrot.safetensors")
	qwenVAE := exactModel(vaes, "QwenImage2.1\\qwen_image_2.1_vae_bf16.safetensors")
	miniMaxEncoder := firstMatchingModel(encoders,
		func(name string) bool {
			return strings.EqualFold(name, "MiniMax\\qwen3vl_32b_minimax_h3_nvfp4_awq.safetensors")
		},
		func(name string) bool {
			value := strings.ToLower(name)
			return strings.Contains(value, "minimax") && strings.Contains(value, "qwen")
		},
	)
	miniMaxVideoVAE := exactModel(vaes, "MiniMax\\minimax_h3_video_vae_fp16.safetensors")
	miniMaxAudioVAE := exactModel(vaes, "MiniMax\\minimax_h3_audio_vae_fp32.safetensors")
	miniMaxReferenceModel := exactModel(diffusion, miniMaxH3ReferenceWeights)

	var kreaModels, qwenModels, miniMaxModels []generationModel
	for _, name := range diffusion {
		if isFlux2ModelReference(name) {
			continue
		}
		lower := strings.ToLower(name)
		switch {
		case isQwen21ModelPath(name):
			model := generationModel{
				ID: generationModelID(modelFamilyQwen21, name), Name: name, DisplayName: generationModelDisplayName(name), Family: modelFamilyQwen21,
				TextEncoder: qwenEncoder, VAE: qwenVAE, SupportsImage: true, DefaultSteps: 25, DefaultCFG: 1, DefaultSampler: "euler", DefaultScheduler: "simple",
			}
			model.Available = qwenEncoder != "" && qwenVAE != "" && hasGenerationNodes(info, "TextEncodeQwenImage21", "UNETLoader", "CLIPLoader", "VAELoader", "LoadImage", "EmptyLatentImage", "KSampler", "VAEDecode", "SaveImage")
			if !model.Available {
				model.Reason = "Для Qwen Image 2.1 нужны совместимый энкодер, VAE и ноды ComfyUI"
			}
			qwenModels = append(qwenModels, model)
		case strings.Contains(lower, "krea2") || strings.Contains(lower, "krea 2"):
			model := generationModel{
				ID: generationModelID(modelFamilyKrea2, name), Name: name, DisplayName: generationModelDisplayName(name), Family: modelFamilyKrea2,
				TextEncoder: kreaEncoder, VAE: kreaVAE, Lora: kreaLora, LoraStrength: 0.8, IdentityLora: kreaIdentityLora, IdentityLoraV2: kreaIdentityLoraV2,
				DefaultSteps: 8, DefaultCFG: 1, DefaultSampler: "euler", DefaultScheduler: "simple",
			}
			if strings.Contains(lower, "turbo") {
				model.LoraStrength = 1.2
			}
			model.Available = kreaEncoder != "" && kreaVAE != "" && kreaLora != ""
			if !model.Available {
				model.Reason = missingKreaDependencies(kreaEncoder, kreaVAE, kreaLora)
			}
			model.SupportsImage = model.Available && kreaIdentityLora != "" && hasGenerationNodes(info, "Krea2EditModelPatch", "Krea2EditGroundedEncode", "AspectRatioSimplifier", "UltimateSDUpscale")
			kreaModels = append(kreaModels, model)
		case strings.Contains(lower, "minimax_h3_fl2va"):
			model := generationModel{
				ID: generationModelID(modelFamilyMiniMaxH3, name), Name: name, DisplayName: "MiniMax H3 v5 · FL2VA + REF2VA", Family: modelFamilyMiniMaxH3,
				TextEncoder: miniMaxEncoder, VAE: miniMaxVideoVAE, AudioVAE: miniMaxAudioVAE, ReferenceModel: miniMaxReferenceModel,
				DefaultSteps: 25, DefaultCFG: 1, DefaultSampler: "euler", DefaultScheduler: "simple", DefaultVideoShift: 11, DefaultAudioShift: 3,
			}
			model.Available = miniMaxEncoder != "" && miniMaxVideoVAE != "" && miniMaxAudioVAE != "" && miniMaxReferenceModel != "" && hasGenerationNodes(info,
				"MiniMaxH3ImageToVideo", "MiniMaxH3ReferenceToVideo", "MiniMaxH3SigmaShift", "MiniMaxH3MemoryEfficientSageAttentionPatch", "MiniMaxH3TurboLoRA", "MiniMaxH3TurboSampler",
				"H3MemoryOptimization", "H3AIMDOResidencyLimiter", "H3SparseAttentionAdvanced", "LCImageMaskResize", "LCVRAMCacheClear", "ImageSharpenKJ", "CR LoRA Stack", "CR Apply LoRA Stack", "VHS_LoadVideo", "VHS_VideoCombine")
			if !model.Available {
				model.Reason = missingMiniMaxH3Dependencies(miniMaxEncoder, miniMaxVideoVAE, miniMaxAudioVAE, miniMaxReferenceModel)
			}
			miniMaxModels = append(miniMaxModels, model)
		case aiHubSamplingModelInCatalog(name):
			profile, _ := aiHubSamplingForModel(name)
			model := generationModel{
				ID: generationModelID(modelFamilyMiniMaxH3, name), Name: name, Family: modelFamilyMiniMaxH3,
				TextEncoder: miniMaxEncoder, VAE: miniMaxVideoVAE, AudioVAE: miniMaxAudioVAE, ReferenceModel: name,
			}
			profile.applyToModel(&model)
			switch profile.id {
			case "eros-v1":
				model.DisplayName = "10Eros Max v1.0 INT8 · Turbo"
			case "eros-beta7":
				model.DisplayName = "10Eros Max beta7 INT8 · Turbo"
			case "eros-beta5":
				model.DisplayName = "10Eros Max H3 beta5 · Turbo"
			default:
				model.DisplayName = "MiniMax H3 Ref2VA · без Turbo"
			}
			model.Available = aiHubModelAvailable(model, profile, info)
			if !model.Available {
				model.Reason = "Для AIHUB отсутствуют обязательные модели H3 или ноды ComfyUI"
			}
			miniMaxModels = append(miniMaxModels, model)
			if profile.id == "eros-beta5" {
				// Separate workflow profile; both entries load the same installed weights.
				standard := model
				standard.ID += ":standard"
				standard.AIHubOnly = false
				standard.AIHubMinSteps, standard.AIHubMaxSteps = 0, 0
				standard.AIHubCarouselSteps = 0
				standard.Available = miniMaxEncoder != "" && miniMaxVideoVAE != "" && miniMaxAudioVAE != "" && hasGenerationNodes(info,
					"MiniMaxH3ReferenceToVideo", "KSamplerSelect", "BasicScheduler", "BasicGuider", "SamplerCustomAdvanced", "VAEDecode", "VAEDecodeAudio", "VHS_LoadVideo", "VHS_VideoCombine", "CR LoRA Stack", "CR Apply LoRA Stack")
				standard.Reason = ""
				if !standard.Available {
					standard.Reason = "Для MiniMax H3 отсутствуют обязательные модели или ноды ComfyUI"
				}
				miniMaxModels = append(miniMaxModels, standard)
			}
		case miniMaxErosVersion(name) == 4 || miniMaxErosBeta6(name):
			model := generationModel{
				ID: generationModelID(modelFamilyMiniMaxH3, name), Name: name, DisplayName: "H3 Eros Max beta4 · встроенный Turbo", Family: modelFamilyMiniMaxH3,
				TextEncoder: miniMaxEncoder, VAE: miniMaxVideoVAE, AudioVAE: miniMaxAudioVAE, ReferenceModel: name,
				VideoIntegratedTurbo: true, VideoReferenceOnly: true,
				DefaultSteps: 8, DefaultCFG: 1, DefaultSampler: "euler", DefaultScheduler: "simple", DefaultVideoShift: 12, DefaultAudioShift: 7,
			}
			if miniMaxErosBeta6(name) {
				model.DisplayName = "H3 Eros Max beta6 · встроенный Turbo"
				model.DefaultSteps, model.DefaultVideoShift, model.DefaultAudioShift = 10, 10, 3
			}
			model.Available = miniMaxEncoder != "" && miniMaxVideoVAE != "" && miniMaxAudioVAE != "" && hasGenerationNodes(info,
				"MiniMaxH3ReferenceToVideo", "MiniMaxH3SigmaShift", "MiniMaxH3MemoryEfficientSageAttentionPatch",
				"H3MemoryOptimization", "H3AIMDOResidencyLimiter", "H3SparseAttentionAdvanced", "LCVRAMCacheClear", "ImageSharpenKJ", "CR LoRA Stack", "CR Apply LoRA Stack", "VHS_LoadVideo", "VHS_VideoCombine")
			if !model.Available {
				model.Reason = missingMiniMaxH3Dependencies(miniMaxEncoder, miniMaxVideoVAE, miniMaxAudioVAE, name)
			}
			miniMaxModels = append(miniMaxModels, model)
			if miniMaxErosBeta6(name) {
				// AIHUB and ordinary MiniMax use separate profiles of the same weights.
				aiHub := model
				aiHub.ID += ":aihub"
				profile, _ := aiHubSamplingForModel(name)
				profile.applyToModel(&aiHub)
				aiHub.DisplayName = "H3 Eros Max beta6 · Turbo"
				aiHub.Available = aiHubModelAvailable(aiHub, profile, info)
				aiHub.Reason = ""
				if !aiHub.Available {
					aiHub.Reason = "Для AIHUB отсутствуют обязательные модели H3 или ноды ComfyUI"
				}
				miniMaxModels = append(miniMaxModels, aiHub)
			}
		}
	}
	if len(kreaModels) > 0 {
		catalog.Groups = append(catalog.Groups, generationModelGroup{Name: "Krea 2", Models: kreaModels})
	}
	if len(qwenModels) > 0 {
		catalog.Groups = append(catalog.Groups, generationModelGroup{Name: "Qwen Image 2.1", Models: qwenModels})
	}
	if len(miniMaxModels) > 0 {
		catalog.Groups = append(catalog.Groups, generationModelGroup{Name: "MiniMax H3", Models: miniMaxModels})
	}
	appendMossModels(&catalog, info, diffusion, encoders, vaes, loras)
	if models := miniMaxImageModels(info, diffusion, encoders, vaes); len(models) > 0 {
		catalog.Groups = append(catalog.Groups, generationModelGroup{Name: "MiniMax H3 Image", Models: models})
	}
	for _, group := range catalog.Groups {
		for _, model := range group.Models {
			catalog.byID[model.ID] = model
			if model.Available {
				catalog.AvailableCount++
			}
		}
	}
	return catalog
}

func buildGenerationLoraGroups(values []string) []generationLoraGroup {
	order := []string{"Базовые Krea2", "Обученные Krea2", "Реализм и детали", "Стили", "Остальные Krea2"}
	grouped := make(map[string][]generationLora)
	for _, name := range values {
		lower := normalizeGenerationModelPath(name)
		if strings.Contains(lower, "ltx2\\") || !isKreaLora(lower) {
			continue
		}
		category := "Остальные Krea2"
		switch {
		case strings.HasPrefix(lower, "trained\\krea2\\"):
			category = "Обученные Krea2"
		case strings.Contains(lower, "lenovo") || strings.Contains(lower, "turbo") || strings.Contains(lower, "projector") || strings.Contains(lower, "textfusion") || strings.Contains(lower, "filterbypass"):
			category = "Базовые Krea2"
		case strings.Contains(lower, "real") || strings.Contains(lower, "detail") || strings.Contains(lower, "skin") || strings.Contains(lower, "onglass") || strings.Contains(lower, "photo"):
			category = "Реализм и детали"
		case strings.Contains(lower, "zidius") || strings.Contains(lower, "altgirl") || strings.Contains(lower, "style") || strings.Contains(lower, "low_resolution"):
			category = "Стили"
		}
		grouped[category] = append(grouped[category], generationLora{
			Name: name, DisplayName: generationModelDisplayName(name), DefaultStrength: generationLoraDefaultStrength(lower),
			Default: strings.EqualFold(name, "lenovo_krea2.safetensors"),
		})
	}
	groups := make([]generationLoraGroup, 0, len(grouped))
	for _, category := range order {
		loras := grouped[category]
		if len(loras) == 0 {
			continue
		}
		sort.Slice(loras, func(i, j int) bool {
			return strings.ToLower(loras[i].DisplayName) < strings.ToLower(loras[j].DisplayName)
		})
		groups = append(groups, generationLoraGroup{Name: category, Loras: loras})
	}
	return groups
}

func buildFlux2LoraGroups(values []string) []generationLoraGroup {
	loras := make([]generationLora, 0)
	for _, name := range values {
		lower := normalizeGenerationModelPath(name)
		if !strings.HasPrefix(lower, "flux2\\") && !strings.HasPrefix(lower, "flux.2\\") && !strings.HasPrefix(lower, "trained\\flux2-klein\\") {
			continue
		}
		loras = append(loras, generationLora{
			Name: name, DisplayName: generationModelDisplayName(name), DefaultStrength: 1,
		})
	}
	if len(loras) == 0 {
		return nil
	}
	sort.Slice(loras, func(i, j int) bool {
		return strings.ToLower(loras[i].DisplayName) < strings.ToLower(loras[j].DisplayName)
	})
	return []generationLoraGroup{{Name: "Flux2", Loras: loras}}
}

func buildMiniMaxH3LoraGroups(values []string) []generationLoraGroup {
	loras := make([]generationLora, 0)
	for _, name := range values {
		lower := strings.ToLower(strings.ReplaceAll(name, "/", "\\"))
		if !strings.HasPrefix(lower, strings.ToLower(miniMaxH3LoraDirectory)) {
			continue
		}
		if lower == strings.ToLower(miniMaxH3TurboLoraName) || lower == strings.ToLower(miniMaxH3ReferenceTurboLoraName) {
			continue
		}
		loras = append(loras, generationLora{
			Name:            name,
			DisplayName:     miniMaxH3LoraDisplayName(name),
			DefaultStrength: miniMaxH3LoraDefaultStrength(lower),
		})
	}
	if len(loras) == 0 {
		return nil
	}
	sort.Slice(loras, func(i, j int) bool {
		return strings.ToLower(loras[i].DisplayName) < strings.ToLower(loras[j].DisplayName)
	})
	return []generationLoraGroup{{Name: "MiniMax H3", Loras: loras}}
}

func miniMaxH3LoraDisplayName(name string) string {
	baseName := strings.ReplaceAll(name, "\\", "/")
	if separator := strings.LastIndex(baseName, "/"); separator >= 0 {
		baseName = baseName[separator+1:]
	}
	baseName = strings.TrimSuffix(baseName, ".safetensors")
	if strings.EqualFold(baseName, "h3_Better_NSFW_Motion_V1") {
		return "Better NSFW Motion (H3 Ref2VA V1)"
	}
	return generationModelDisplayName(name)
}

func miniMaxH3LoraDefaultStrength(lower string) float64 {
	if strings.Contains(lower, "h3_better_nsfw_motion_v1") {
		return 0.9
	}
	return 1
}

func isKreaLora(lower string) bool {
	return strings.Contains(lower, "krea") || strings.Contains(lower, "lenovo")
}

func normalizeGenerationModelPath(name string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(name), "/", "\\"))
}

func generationLoraDefaultStrength(lower string) float64 {
	switch {
	case strings.Contains(lower, "detailer"):
		return 2
	case strings.Contains(lower, "mons_pubis") || strings.Contains(lower, "filterbypass"):
		return 5
	case strings.Contains(lower, "pubes"):
		return 0.5
	case strings.Contains(lower, "low_resolution"):
		return -2
	case strings.Contains(lower, "bss_"):
		return 1.5
	case strings.Contains(lower, "lenovo"):
		return 0.8
	default:
		return 1
	}
}

func generationLoraAllowed(groups []generationLoraGroup, name string) bool {
	for _, group := range groups {
		for _, lora := range group.Loras {
			if lora.Name == name {
				return true
			}
		}
	}
	return false
}

func buildGenerationPresets(catalog generationModelCatalog) []generationPreset {
	var krea, kreaEdit, qwen *generationModel
	kreaCount := 0
	for _, group := range catalog.Groups {
		for index := range group.Models {
			model := group.Models[index]
			switch model.Family {
			case modelFamilyQwen21:
				if qwen == nil || generationModelPreference(model) > generationModelPreference(*qwen) {
					copy := model
					qwen = &copy
				}
			case modelFamilyKrea2:
				if model.Available {
					kreaCount++
				}
				if krea == nil || generationModelPreference(model) > generationModelPreference(*krea) {
					copy := model
					krea = &copy
				}
				if preference := kreaEditModelPreference(model); preference >= 0 && (kreaEdit == nil || preference > kreaEditModelPreference(*kreaEdit)) {
					copy := model
					kreaEdit = &copy
				}
			}
		}
	}
	presets := make([]generationPreset, 0, 4)
	if krea != nil {
		manifest := krea2TextWorkflowManifest()
		preset := presetFromModel(manifest.ID, manifest.TemplateID, manifest.Name, manifest.Description, *krea, manifest.requiresInput("image"))
		preset.ModelCount = kreaCount
		presets = append(presets, preset)
		ultraManifest := kreaUltraWorkflowManifest()
		ultraModel := *krea
		for _, group := range catalog.Groups {
			for _, candidate := range group.Models {
				if candidate.Family == modelFamilyKrea2 && candidate.Available && strings.Contains(strings.ToLower(candidate.Name), "krea2turbo") {
					ultraModel = candidate
				}
			}
		}
		ultra := presetFromModel(ultraManifest.ID, ultraManifest.TemplateID, ultraManifest.Name, ultraManifest.Description, ultraModel, false)
		ultra.DefaultSteps, ultra.DefaultCFG, ultra.DefaultSampler, ultra.DefaultScheduler = 10, 2, "euler", "simple"
		ultra.LoraStrength = 0
		ultra.ModelCount = kreaCount
		if !hasGenerationNodes(catalog.ObjectInfo.Info, "GatewayKreaUltraSampler") || exactModel(comfyChoiceStrings(catalog.ObjectInfo.Info, "CLIPLoader", "clip_name"), "qwen3vl_4b_bf16.safetensors") == "" {
			ultra.Available = false
			ultra.Reason = "Для Ультра качества нужны пакет Krea2 Ultra и Qwen3VL 4B BF16"
		}
		presets = append(presets, ultra)
		realixManifest := kreaRealixWorkflowManifest()
		realix := presetFromModel(realixManifest.ID, realixManifest.TemplateID, realixManifest.Name, realixManifest.Description, ultraModel, false)
		realix.DefaultSteps, realix.DefaultCFG, realix.DefaultSampler, realix.DefaultScheduler = 8, 1, "euler", "simple"
		realix.LoraStrength, realix.ModelCount = 0, kreaCount
		realix.AllowsImages, realix.MaxInputImages = true, 1
		if !hasGenerationNodes(catalog.ObjectInfo.Info, "LatentUpscale") {
			realix.Available, realix.Reason = false, "Realix: нода LatentUpscale недоступна"
		}
		presets = append(presets, realix)
		fullManifest := quickKreaProWorkflowManifest()
		full := presetFromModel(fullManifest.ID, fullManifest.TemplateID, fullManifest.Name, fullManifest.Description, ultraModel, false)
		full.DefaultSteps, full.DefaultCFG, full.DefaultSampler, full.DefaultScheduler = 10, 2, "euler", "simple"
		full.LoraStrength, full.ModelCount, full.MaxInputImages, full.AllowsImages = 0, kreaCount, 4, true
		if !hasGenerationNodes(catalog.ObjectInfo.Info, fullManifest.RequiredClasses...) || exactModel(comfyChoiceStrings(catalog.ObjectInfo.Info, "GatewayKreaProOptimizer", "assets"), "ready") == "" {
			full.Available = false
			full.Reason = "Полный Lonecat: ноды или вспомогательные модели ещё не установлены"
		}
		presets = append(presets, full)
		if kreaEdit != nil {
			editManifest := krea2EditWorkflowManifest()
			edit := presetFromModel(editManifest.ID, editManifest.TemplateID, editManifest.Name, editManifest.Description, *kreaEdit, editManifest.requiresInput("image"))
			// The original identity-edit recipe is trained for Krea2 Turbo at
			// 8-12 steps and CFG 1.0; arbitrary Krea fine-tunes visibly diverge.
			edit.DefaultSteps = 8
			edit.DefaultCFG = 1
			edit.DefaultSampler = "euler"
			edit.DefaultScheduler = "simple"
			edit.ModelCount = kreaCount
			edit.MaxInputImages = editManifest.maximumInput("image")
			edit.AllowsImages = edit.MaxInputImages > 0
			presets = append(presets, edit)
		}
	}
	if qwen != nil {
		manifest := qwen21TextWorkflowManifest()
		preset := presetFromModel(manifest.ID, manifest.TemplateID, manifest.Name, manifest.Description, *qwen, false)
		presets = append(presets, preset)
		editManifest := qwen21EditWorkflowManifest()
		edit := presetFromModel(editManifest.ID, editManifest.TemplateID, editManifest.Name, editManifest.Description, *qwen, true)
		edit.MaxInputImages = editManifest.maximumInput("image")
		edit.AllowsImages = true
		presets = append(presets, edit)
	}
	var moss *generationModel
	mossCount := 0
	for _, group := range catalog.Groups {
		for _, candidate := range group.Models {
			if candidate.Family != modelFamilyMoss {
				continue
			}
			if candidate.Available {
				mossCount++
			}
			if moss == nil || !moss.Available && candidate.Available {
				copy := candidate
				moss = &copy
			}
		}
	}
	if moss != nil {
		manifest := mossWorkflowManifest()
		preset := presetFromModel(manifest.ID, manifest.TemplateID, manifest.Name, manifest.Description, *moss, false)
		preset.ModelCount = mossCount
		presets = append(presets, preset)
	}
	for _, group := range catalog.Groups {
		for _, model := range group.Models {
			if model.Family == modelFamilyMiniMaxImage {
				manifest := miniMaxImageWorkflowManifest()
				presets = append(presets, presetFromModel(manifest.ID, manifest.TemplateID, manifest.Name, manifest.Description, model, false))
				editManifest := miniMaxImageEditWorkflowManifest()
				edit := presetFromModel(editManifest.ID, editManifest.TemplateID, editManifest.Name, editManifest.Description, model, true)
				edit.Available = model.SupportsImage
				edit.AllowsImages, edit.MaxInputImages = true, miniMaxImageEditMaxImages
				presets = append(presets, edit)
				break
			}
		}
	}
	var miniMax, aiHub, nativeMotion *generationModel
	miniMaxCount, aiHubCount := 0, 0
	for _, group := range catalog.Groups {
		for index := range group.Models {
			model := group.Models[index]
			if model.Family != modelFamilyMiniMaxH3 {
				continue
			}
			if model.AIHubOnly && preferAIHubModel(model, aiHub) {
				copy := model
				aiHub = &copy
			}
			if model.AIHubOnly {
				profile, _ := aiHubSamplingForModel(model.Name)
				if model.Available && profile.id == "ref2va" &&
					(nativeMotion == nil || strings.EqualFold(strings.ReplaceAll(model.Name, "/", "\\"), miniMaxH3ReferenceWeights)) {
					copy := model
					nativeMotion = &copy
				}
				if model.Available {
					aiHubCount++
				}
				continue
			}
			if model.Available {
				miniMaxCount++
			}
			if miniMax == nil || (!miniMax.Available && model.Available) {
				copy := model
				miniMax = &copy
			}
		}
	}
	if miniMax != nil {
		manifest := miniMaxH3WorkflowManifest()
		preset := presetFromModel(manifest.ID, manifest.TemplateID, manifest.Name, manifest.Description, *miniMax, manifest.requiresInput("image"))
		preset.ModelCount = miniMaxCount
		preset.MaxInputImages = manifest.maximumInput("image")
		preset.AllowsImages = preset.MaxInputImages > 0
		presets = append(presets, preset)
	}
	if aiHub != nil {
		manifest := aiHubWorkflowManifest()
		preset := presetFromModel(manifest.ID, manifest.TemplateID, manifest.Name, manifest.Description, *aiHub, false)
		preset.ModelCount = aiHubCount
		preset.MaxInputImages = 9
		preset.AllowsImages = true
		presets = append(presets, preset)
		motion := aiHubMotionWorkflowManifest()
		preset.ID, preset.Name, preset.Description, preset.RequiresImage = motion.ID, motion.Name, motion.Description, motion.requiresInput("image")
		if nativeMotion != nil {
			preset = presetFromModel(motion.ID, motion.TemplateID, motion.Name, motion.Description, *nativeMotion, motion.requiresInput("image"))
			preset.ModelCount, preset.MaxInputImages, preset.AllowsImages = aiHubCount, 9, true
		}
		presets = append(presets, preset)
	}
	return presets
}

func hasGenerationNodes(info map[string]comfyNodeInfo, names ...string) bool {
	for _, name := range names {
		if _, ok := info[name]; !ok {
			return false
		}
	}
	return true
}

func quickGenerationModels(catalog generationModelCatalog) []generationModel {
	var models []generationModel
	for _, group := range catalog.Groups {
		for _, model := range group.Models {
			if model.Available && (model.Family == modelFamilyKrea2 || model.Family == modelFamilyQwen21 || model.Family == modelFamilyMiniMaxH3 || model.Family == modelFamilyMoss || model.Family == modelFamilyMiniMaxImage) {
				models = append(models, model)
			}
		}
	}
	return models
}

func presetFromModel(id, templateID, name, description string, model generationModel, requiresImage bool) generationPreset {
	return generationPreset{
		ID: id, TemplateID: templateID, Name: name, Description: description,
		ModelID: model.ID, ModelName: model.DisplayName, Family: model.Family,
		Available: model.Available, Reason: model.Reason, RequiresImage: requiresImage,
		DefaultSteps: model.DefaultSteps, DefaultCFG: model.DefaultCFG,
		DefaultSampler: model.DefaultSampler, DefaultScheduler: model.DefaultScheduler,
		LoraStrength: model.LoraStrength,
	}
}

func generationModelPreference(model generationModel) int {
	value := strings.ToLower(model.Name)
	score := 0
	if model.Available {
		score += 1000
	}
	if strings.Contains(value, "v40") || strings.Contains(value, "v4.0") {
		score += 100
	}
	if !strings.Contains(value, "turbo") {
		score += 20
	}
	return score
}

func kreaEditModelPreference(model generationModel) int {
	if !model.Available || !model.SupportsImage {
		return -1
	}
	basename := strings.ToLower(model.Name[strings.LastIndexAny(model.Name, "/\\")+1:])
	switch basename {
	case "krea2turboofficialcomfy_krea2turbobf16.safetensors", "krea2_turbo_bf16.safetensors":
		return 300
	case "krea2_turbo_fp8_scaled.safetensors", "krea2turbofp8_krea2turbo.safetensors":
		return 200
	default:
		return -1
	}
}

func findGenerationPreset(presets []generationPreset, id, templateID string) (generationPreset, bool) {
	for _, preset := range presets {
		if preset.ID == id && preset.TemplateID == templateID {
			return preset, true
		}
	}
	return generationPreset{}, false
}

func missingKreaDependencies(encoder, vae, lora string) string {
	missing := make([]string, 0, 3)
	if encoder == "" {
		missing = append(missing, "Qwen3-VL 4B text encoder")
	}
	if vae == "" {
		missing = append(missing, "qwen_image_vae.safetensors")
	}
	if lora == "" {
		missing = append(missing, "lenovo_krea2.safetensors")
	}
	return "Не установлено: " + strings.Join(missing, ", ")
}

func comfyChoiceStrings(info map[string]comfyNodeInfo, nodeName, inputName string) []string {
	node, ok := info[nodeName]
	if !ok {
		return nil
	}
	raw, ok := node.Input.Required[inputName]
	if !ok {
		return nil
	}
	var choices []json.RawMessage
	if json.Unmarshal(raw, &choices) != nil || len(choices) == 0 {
		return nil
	}
	var values []string
	if json.Unmarshal(choices[0], &values) != nil {
		var kind string
		var options struct {
			Options []string `json:"options"`
		}
		if json.Unmarshal(choices[0], &kind) != nil || kind != "COMBO" || len(choices) < 2 || json.Unmarshal(choices[1], &options) != nil {
			return nil
		}
		values = options.Options
	}
	values = uniqueNonEmptyStrings(values)
	sort.Strings(values)
	return values
}

func uniqueNonEmptyStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func generationModelID(family, name string) string {
	return family + ":" + base64.RawURLEncoding.EncodeToString([]byte(name))
}

func generationModelDisplayName(name string) string {
	name = strings.TrimSuffix(strings.TrimSpace(name), ".safetensors")
	return strings.ReplaceAll(name, "\\", " / ")
}

func firstMatchingModel(values []string, matches ...func(string) bool) string {
	for _, match := range matches {
		for _, value := range values {
			if match(value) {
				return value
			}
		}
	}
	return ""
}

func exactModel(values []string, wanted string) string {
	return firstMatchingModel(values, func(value string) bool { return strings.EqualFold(value, wanted) })
}

func uniqueModelBasename(values []string, wanted string) string {
	var found string
	for _, value := range values {
		basename := value[strings.LastIndexAny(value, "/\\")+1:]
		if !strings.EqualFold(basename, wanted) {
			continue
		}
		if found != "" && found != value {
			return ""
		}
		found = value
	}
	return found
}

func missingGenerationDependencies(encoder, vae, encoderName, vaeName string) string {
	missing := make([]string, 0, 2)
	if encoder == "" {
		missing = append(missing, encoderName)
	}
	if vae == "" {
		missing = append(missing, vaeName)
	}
	return "Не установлено: " + strings.Join(missing, ", ")
}

func missingMiniMaxH3Dependencies(encoder, videoVAE, audioVAE, referenceModel string) string {
	missing := make([]string, 0, 4)
	if encoder == "" {
		missing = append(missing, "MiniMax H3 Qwen3-VL encoder")
	}
	if videoVAE == "" {
		missing = append(missing, "MiniMax H3 video VAE")
	}
	if audioVAE == "" {
		missing = append(missing, "MiniMax H3 audio VAE")
	}
	if referenceModel == "" {
		missing = append(missing, "MiniMax H3 reference model")
	}
	if len(missing) == 0 {
		return "Не установлены обязательные ноды MiniMax H3 v5"
	}
	return "Не установлено: " + strings.Join(missing, ", ")
}
