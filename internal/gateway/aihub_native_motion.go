package gateway

import "errors"

const aiHubGeometryDetail = "geometry"
const aiHubGeometryDepthModel = "Depth Anything V2 Small (Apache-2.0)"
const aiHubGeometryHeadModel = "sam3.1_multiplex_fp16.safetensors"

func (in generationForm) usesAIHubGeometry() bool {
	return in.PresetID == aiHubMotionWorkflowID && in.AIHubTask == "motion_transfer" && in.AIHubReferenceDetail == aiHubGeometryDetail
}

// Reuse the ordinary H3 conditioning and exporter for the non-experimental paths.
func (in generationForm) usesNativeAIHubMotion() bool {
	profile, _ := aiHubSamplingForModel(in.ModelName)
	return in.PresetID == aiHubMotionWorkflowID && profile.id == "ref2va" &&
		(in.AIHubTask == "reference" || in.AIHubTask == "motion_transfer" && in.AIHubReferenceDetail == "original" || in.usesAIHubGeometry()) &&
		in.AIHubMask == "none" && !in.AIHubMotionAnchor && !in.AIHubMotionSplit &&
		!in.AIHubRemoveBackground && !in.AIHubDLSSEnabled && !in.AIHubFGEnabled &&
		in.AIHubAudioSource == "native" && !in.AIHubVoiceConversion && !in.AIHubT8
}

func validateNativeAIHubMotion(in generationForm) error {
	if in.PresetID != aiHubMotionWorkflowID {
		return nil
	}
	if (in.usesAIHubGeometry() || in.AIHubMotionTurbo || in.VideoRIFEEnabled || in.AIHubTask == "motion_transfer" && in.AIHubReferenceDetail == "original") && !in.usesNativeAIHubMotion() {
		return errors.New("нативный граф нужен для Ref2VA без маски, покадрового контроля, DLSS и внешней озвучки; для дополнительных обработок выберите другой режим референса")
	}
	if in.usesAIHubGeometry() && in.AIHubOutputFrames > aiHubPoseMaxFrames {
		return errors.New("перенос по геометрии: загрузите видео длительностью до 15 секунд")
	}
	return nil
}

func buildNativeAIHubMotionPrompt(in generationForm) (map[string]any, error) {
	w, h := aiHubBaseDimensions(in)
	base := generationForm{
		ReferenceModel: in.ModelName, TextEncoder: in.TextEncoder, VAE: in.VAE, AudioVAE: in.AudioVAE,
		Positive: in.Positive, Seed: in.Seed, Sampler: in.Sampler, Width: w, Height: h,
		LoraNames: in.LoraNames, LoraModel: in.LoraModel, LoraClip: in.LoraClip,
		VideoMode: miniMaxH3ReferenceMode, VideoSageAttention: true, VideoTurbo: in.AIHubMotionTurbo,
		VideoShiftVideo: 11, VideoShiftAudio: 3, VideoSteps: in.VideoSteps, VideoScheduler: in.VideoScheduler,
		VideoReferenceStart: in.VideoReferenceStart, VideoReferenceSize: in.VideoReferenceSize,
		VideoReferenceDuration: in.VideoDurationSeconds, VideoDurationSeconds: in.VideoDurationSeconds,
		VideoMatchReferenceDuration: in.AIHubMatchDuration, VideoReferenceOutputFrames: in.AIHubOutputFrames,
		VideoFilename: "AIHub/Video", VideoOutputCRF: in.VideoOutputCRF,
		VideoRTXEnabled: in.VideoRTXEnabled, VideoRTXQuality: in.VideoRTXQuality, VideoRTXScale: in.VideoRTXScale,
		VideoRIFEEnabled: in.VideoRIFEEnabled && !in.VideoV12Detailer, VideoInterpolationEngine: "rtx", VideoRIFEMultiplier: in.VideoRIFEMultiplier,
	}
	if in.aiHubNeedsVideo() {
		base.InputVideo = in.InputVideo
	}
	if in.usesAIHubGeometry() && (!in.AIHubMatchDuration || in.AIHubOutputFrames < 5 || base.InputVideo == "") {
		return nil, errors.New("перенос по геометрии: не удалось определить длину видеореференса")
	}
	graph, err := buildMiniMaxH3VideoPrompt(base, aiHubImages(in))
	if err != nil {
		return graph, err
	}
	if in.usesAIHubGeometry() {
		if in.AIHubPosePatch == "" || in.AIHubMaskModel == "" {
			return nil, errors.New("перенос по геометрии: недоступны веса ControlNet или SAM3")
		}
		load := graph["42"].(map[string]any)["inputs"].(map[string]any)
		load["custom_width"], load["custom_height"] = in.AIHubPoseLoadWidth, in.AIHubPoseLoadHeight
		addAIHubGeometryGuide(graph, in.AIHubPosePatch, in.AIHubMaskModel)
	}
	if in.VideoV12Detailer {
		in.VideoInterpolationEngine = "rtx"
		visible := aiHubDetailerFrames(in)
		if !in.AIHubMatchDuration {
			graph["7"].(map[string]any)["inputs"].(map[string]any)["length"] = miniMaxDetailerAlignedFrames(visible)
		}
		output := graph["17"].(map[string]any)["inputs"].(map[string]any)
		in.Width, in.Height = w, h
		return addMiniMaxV12Detailer(graph, in, output["images"].([]any), nil, output["audio"].([]any), visible, "17", "AIHub/Video"), nil
	}
	return graph, nil
}

func aiHubGeometryClasses() []string {
	return []string{"LCDepthAnythingV2", "ModelPatchLoader", "MiniMaxH3FunControlNetApply", "CheckpointLoaderSimple",
		"CLIPTextEncode", "SAM3_Detect", "GrowMaskWithBlur", "ImageBlur", "ImageCompositeMasked"}
}

func addAIHubGeometryGuide(graph map[string]any, patch, segmenter string) {
	link := func(id string) []any { return []any{id, 0} }
	fields := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
	add := func(id, kind string, inputs map[string]any) { graph[id] = miniMaxH3Node(kind, inputs) }
	add("76", "LCDepthAnythingV2", map[string]any{"image": link("43"), "model": aiHubGeometryDepthModel, "resolution": 518, "invert": false})
	add("80", "CheckpointLoaderSimple", map[string]any{"ckpt_name": segmenter})
	add("81", "CLIPTextEncode", map[string]any{"clip": []any{"80", 1}, "text": "person's head and hair"})
	add("82", "SAM3_Detect", map[string]any{"model": link("80"), "image": link("43"), "conditioning": link("81"), "threshold": .3, "refine_iterations": 0, "individual_masks": false})
	add("83", "GrowMaskWithBlur", map[string]any{"mask": link("82"), "expand": 20, "incremental_expandrate": 0,
		"tapered_corners": true, "flip_input": false, "blur_radius": 8, "lerp_alpha": 1.0, "decay_factor": 1, "fill_holes": false})
	add("84", "ImageBlur", map[string]any{"image": link("76"), "blur_radius": 31, "sigma": 10.0})
	add("85", "ImageBlur", map[string]any{"image": link("84"), "blur_radius": 31, "sigma": 10.0})
	add("86", "ImageCompositeMasked", map[string]any{"destination": link("76"), "source": link("85"), "mask": link("83"), "x": 0, "y": 0, "resize_source": false})
	add("39", "ModelPatchLoader", map[string]any{"name": patch})
	add("52", "MiniMaxH3FunControlNetApply", map[string]any{"model": link("9"), "model_patch": link("39"), "vae": link("3"),
		"control_video": link("86"), "strength": 1.0, "start_percent": 0.0, "end_percent": 1.0})
	// The raw video is used only to find the edit region, not as an identity reference.
	fields("7")["ref_videos.ref_video_0"] = link("86")
	fields("12")["model"], fields("13")["model"] = link("52"), link("52")
}
