package gateway

import (
	"errors"
	"math"
	"strings"
)

const (
	miniMaxBFSCharacter     = "character"
	miniMaxBFSMotion        = "motion"
	miniMaxBFSMaxSeconds    = 15
	miniMaxBFSCharacterLora = "BFS\\minimax_h3_character_swap_v1.1_ref2va_fro.safetensors"
	miniMaxBFSMotionLora    = "BFS\\minimax_h3_motion_transfer_v1.0_ref2va.safetensors"
	miniMaxBFSTurboLora     = "BFS\\minimax_h3_dmd_ref2va_8step_turbo_pruned.safetensors"
	miniMaxBFSCanvasNative  = "bfs_native"
	miniMaxBFSCanvasPlanner = "bfs_planner"
)

func (in generationForm) usesMiniMaxBFS() bool {
	return in.VideoBFSMode != "" && in.VideoBFSMode != "off"
}

func (in generationForm) miniMaxBFSTaskLora() string {
	if in.VideoBFSMode == miniMaxBFSCharacter {
		return miniMaxBFSCharacterLora
	}
	return miniMaxBFSMotionLora
}

func miniMaxBFSAvailable(info map[string]comfyNodeInfo, mode string, turbo bool) bool {
	in := generationForm{VideoBFSMode: mode}
	if !hasGenerationNodes(info, "LoraLoaderModelOnly", "MiniMaxH3AddGuide", "VHS_LoadVideo",
		"GatewayAIHubReferenceFrames", "ImageFromBatch", "RTDETR_detect", "SAM3_Detect", "SAM3_VideoTrack",
		"SAM3_TrackToMask", "ImageCompositeMasked", "CheckpointLoaderSimple", "UNETLoader") {
		return false
	}
	if mode == miniMaxBFSCharacter && !hasGenerationNodes(info, "GrowMaskWithBlur") ||
		mode == miniMaxBFSMotion && !hasGenerationNodes(info, "EmptyImage") {
		return false
	}
	weights := comfyChoiceStrings(info, "LoraLoaderModelOnly", "lora_name")
	return exactModel(weights, in.miniMaxBFSTaskLora()) != "" &&
		(!turbo || exactModel(weights, miniMaxBFSTurboLora) != "") &&
		exactModel(comfyChoiceStrings(info, "UNETLoader", "unet_name"), miniMaxH3ReferenceWeights) != "" &&
		exactModel(comfyChoiceStrings(info, "UNETLoader", "unet_name"), aiHubPoseDetectorWeights) != "" &&
		exactModel(comfyChoiceStrings(info, "CheckpointLoaderSimple", "ckpt_name"), aiHubGeometryHeadModel) != ""
}

// The aligned H3 guide shares the spatial grid of the generated latent.
func limitMiniMaxBFSCanvas(width, height int, video [2]int) (int, int, error) {
	if width < 32 || height < 32 || video[0] < 32 || video[1] < 32 {
		return 0, 0, errors.New("видеореференс слишком мал для кадра BFS")
	}
	if width <= video[0] && height <= video[1] {
		return width, height, nil
	}
	if int64(video[0])*int64(height) <= int64(video[1])*int64(width) {
		height, width = height*video[0]/width, video[0]
	} else {
		width, height = width*video[1]/height, video[1]
	}
	width, height = width-width%32, height-height%32
	if width < 32 || height < 32 {
		return 0, 0, errors.New("кадр BFS не помещается в видеореференс; выберите его пропорции")
	}
	return width, height, nil
}

func miniMaxBFSCompactProfile(sizing string) bool {
	return sizing == miniMaxBFSCanvasNative || sizing == miniMaxBFSCanvasPlanner
}

func miniMaxBFSCompactCanvas(video [2]int, quality int, sizing string) (int, int, error) {
	if video[0] < 32 || video[1] < 32 {
		return 0, 0, errors.New("видеореференс слишком мал для кадра BFS")
	}
	var width, height int
	if sizing == miniMaxBFSCanvasNative {
		// The upstream 0.3 MiPx square selector yields a 576x576 fit box.
		scale := min(1, 576/float64(max(video[0], video[1])))
		width = int(math.RoundToEven(float64(video[0]) * scale))
		height = int(math.RoundToEven(float64(video[1]) * scale))
	} else {
		ratio := float64(video[0]) / float64(video[1])
		width = 32 * int(math.RoundToEven(math.Sqrt(300000*ratio)/32))
		height = 32 * int(math.RoundToEven(math.Sqrt(300000/ratio)/32))
		if width > video[0] || height > video[1] {
			width, height = video[0], video[1]
		}
	}
	if short, ceiling := min(width, height), quality-quality%32; short > ceiling {
		width, height = width*ceiling/short, height*ceiling/short
	}
	width, height = width-width%32, height-height%32
	if min(width, height) < 32 {
		return 0, 0, errors.New("кадр BFS слишком вытянут для выбранного профиля")
	}
	return width, height, nil
}

func normalizeMiniMaxBFS(in *generationForm) error {
	if !in.usesMiniMaxBFS() {
		in.VideoBFSMode = "off"
		in.VideoBFSTurbo = false
		in.VideoBFSCanvas = miniMaxCanvasCurrent
		return nil
	}
	if !miniMaxH3Allowed(in.VideoBFSMode, miniMaxBFSCharacter, miniMaxBFSMotion) {
		return errors.New("выберите режим BFS: замена персонажа или перенос движений")
	}
	if in.VideoBFSCanvas == "" {
		in.VideoBFSCanvas = miniMaxCanvasCurrent
	}
	if !miniMaxH3Allowed(in.VideoBFSCanvas, miniMaxCanvasCurrent, miniMaxCanvasClassic, miniMaxCanvasLongSide, miniMaxBFSCanvasNative, miniMaxBFSCanvasPlanner) {
		return errors.New("выберите корректный расчёт разрешения BFS")
	}
	if in.TemplateID != "minimax-h3-video" || in.isAIHub() ||
		(in.VideoMode != miniMaxH3ReferenceMode && !in.VideoReferenceOnly) ||
		in.VideoLongEnabled || in.VideoPhotoMotion || in.VideoPhotoMotionParts {
		return errors.New("BFS доступен только в MiniMax H3 «По референсам», отдельно от фрагментов и других режимов")
	}
	if len(in.images()) != 1 || strings.TrimSpace(in.InputImage) == "" || strings.TrimSpace(in.InputVideo) == "" || strings.TrimSpace(in.InputAudio) != "" {
		return errors.New("для BFS добавьте одно фото и один видеореференс без отдельного аудиореференса")
	}
	if in.VideoIntegratedTurbo || !strings.EqualFold(strings.ReplaceAll(in.ReferenceModel, "/", "\\"), miniMaxH3ReferenceWeights) {
		return errors.New("для BFS выберите обычную модель MiniMax H3 Ref2VA")
	}
	if in.VideoReferenceOutputFrames != 0 &&
		(in.VideoReferenceOutputFrames < 2*miniMaxH3VideoFPS || in.VideoReferenceOutputFrames > miniMaxBFSMaxSeconds*miniMaxH3VideoFPS) {
		return errors.New("для BFS нужен видеореференс от 2 до 15 секунд")
	}

	in.VideoMatchReferenceDuration, in.VideoReferenceAudio = true, false
	in.VideoMode = miniMaxH3ReferenceMode
	in.VideoTurbo, in.VideoSteps = false, 25
	in.VideoSampler, in.VideoScheduler = "euler", "simple"
	in.VideoShiftVideo, in.VideoShiftAudio = 11, 3
	in.VideoReferenceSize = "max"
	in.LoraNames = [maxGenerationLoraSlots]string{}
	in.LoraModel = [maxGenerationLoraSlots]float64{}
	in.LoraClip = [maxGenerationLoraSlots]float64{}
	if in.VideoBFSMode == miniMaxBFSCharacter || miniMaxBFSCompactProfile(in.VideoBFSCanvas) {
		in.VideoUseSourceAspect, in.VideoAspectSource, in.VideoSwapDimensions = true, "video", false
	}
	if in.VideoBFSMode == miniMaxBFSCharacter {
		in.VideoReferenceSize = "match"
		in.VideoColorMatch = false
	}
	return nil
}

func miniMaxBFSPrompt(mode, text string) string {
	if mode == miniMaxBFSCharacter {
		return "body_swap: subject_definitions: <Subject 1> is the person, outfit, face and hair shown in <Picture 1>. " +
			"summary: Replace only the guide performer with <Subject 1>. Keep the original background, light, framing and camera. " +
			"detailed_description: [Shot 1] Match the guide performance at the same timestamps, including the hands, feet and ending.\n\n" + text
	}
	return "motion_transfer: subject_definitions: <Subject 1> is the person in <Picture 1>. " +
		"summary: Transfer the guide performance to the full scene of <Picture 1>. " +
		"retention_analysis: Use the photo for identity, clothes, lighting and background. The guide supplies only choreography and timing. " +
		"detailed_description: [Shot 1] Follow the guide through its final pose. Do not copy the guide background, logos or outfits, " +
		"invent steps, reverse motion or change the camera.\n\n" + text
}

func buildMiniMaxBFSPrompt(in generationForm) (map[string]any, error) {
	if in.VideoReferenceOutputFrames < 2*miniMaxH3VideoFPS || in.VideoReferenceOutputFrames > miniMaxBFSMaxSeconds*miniMaxH3VideoFPS {
		return nil, errors.New("для BFS нужен видеореференс от 2 до 15 секунд")
	}
	if err := validateMiniMaxV12(in); err != nil {
		return nil, err
	}
	base := in
	base.Positive = miniMaxBFSPrompt(in.VideoBFSMode, in.Positive)
	if in.VideoV12Detailer {
		base.VideoV12Detailer, base.VideoRIFEEnabled = false, false
	}
	graph, err := buildMiniMaxH3Prompt(base)
	if err != nil {
		return nil, err
	}
	fields := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
	add := func(id, kind string, values map[string]any) []any {
		graph[id] = miniMaxH3Node(kind, values)
		return []any{id, 0}
	}
	source := []any{"42", 0}
	fields("42")["custom_width"], fields("42")["custom_height"] = in.Width, in.Height
	masks := addMiniMaxPerformerMask(add, "bfs_", source)
	guide := source
	if in.VideoBFSMode == miniMaxBFSMotion {
		gray := add("bfs_gray", "EmptyImage", map[string]any{"width": in.Width, "height": in.Height, "batch_size": []any{"42", 1}, "color": 0x808080})
		guide = add("bfs_isolated", "ImageCompositeMasked", map[string]any{"destination": gray, "source": source, "mask": masks, "x": 0, "y": 0, "resize_source": false})
	}
	// Pad just the guide, then use the stock export trim for the exact duration.
	aligned := add("43", "GatewayAIHubReferenceFrames", map[string]any{"images": guide})
	delete(fields("7"), "ref_videos.ref_video_0")
	fields("13")["conditioning"] = add("bfs_guide", "MiniMaxH3AddGuide", map[string]any{
		"positive": []any{"7", 0}, "latent": []any{"7", 1}, "vae": []any{"3", 0}, "image": aligned, "frame_idx": 0,
	})
	model := fields("9")["model"]
	if in.VideoBFSTurbo {
		model = add("bfs_dmd", "LoraLoaderModelOnly", map[string]any{"model": model, "lora_name": miniMaxBFSTurboLora, "strength_model": 1.0})
	}
	model = add("bfs_task", "LoraLoaderModelOnly", map[string]any{"model": model, "lora_name": in.miniMaxBFSTaskLora(), "strength_model": 1.0})
	if in.VideoBFSTurbo {
		fields("12")["steps"] = 8
		fields("12")["model"], fields("13")["model"] = model, model
		delete(graph, "9")
	} else {
		fields("9")["model"] = model
	}
	if in.VideoBFSMode == miniMaxBFSCharacter {
		frames := in.VideoReferenceOutputFrames
		mask := add("bfs_soft_mask", "GrowMaskWithBlur", map[string]any{
			"mask": masks, "expand": 12, "incremental_expandrate": 0, "tapered_corners": true,
			"flip_input": false, "blur_radius": 5, "lerp_alpha": 1, "decay_factor": 1, "fill_holes": false,
		})
		video := []any{"15", 0}
		if graph["23"] != nil {
			video = []any{"23", 0}
		}
		generated := add("bfs_trim_character", "ImageFromBatch", map[string]any{"image": video, "batch_index": 0, "length": []any{"42", 1}})
		mixed := add("bfs_composite", "ImageCompositeMasked", map[string]any{"destination": source, "source": generated, "mask": mask, "x": 0, "y": 0, "resize_source": false})
		if in.VideoRIFEEnabled {
			tail := add("bfs_last_frame", "ImageFromBatch", map[string]any{"image": mixed, "batch_index": frames - 1, "length": 1})
			padded := add("bfs_post_frames", "ImageBatch", map[string]any{"image1": mixed, "image2": tail})
			if in.usesMiniMaxRTXInterpolation() {
				fields("46")["image"] = padded
			} else {
				fields("22")["frames"] = padded
			}
		} else {
			fields("44")["image"] = mixed
		}
	}
	if in.VideoV12Detailer {
		graph = addMiniMaxReferenceMotionDetailer(graph, in)
	}
	return photoMotionGraphFrom(graph, "17"), nil
}
