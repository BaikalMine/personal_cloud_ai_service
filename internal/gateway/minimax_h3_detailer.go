package gateway

import (
	"errors"
	"math"
	"strings"
)

const miniMaxDetailerMaxSeconds = 15
const miniMaxDetailerDefaultQuality = 1080
const miniMaxDetailerUpscaler = "minimax_h3_latent_upscaler_3d_bf16.safetensors"

func miniMaxV12DetailerClasses() []string {
	return []string{
		"ImageFromBatch", "ImageBatch", "RepeatImageBatch", "ImageCrop", "ImageScale", "TrimAudioDuration",
		"VAEEncode", "VAEDecodeTiled", "MiniMaxH3ReferenceToVideo", "MinimaxH3LatentUpscaler3D",
		"LTXVSeparateAVLatent", "LTXVConcatAVLatent", "LCH3AudioSync", "LCVRAMCacheClear",
		"UNETLoader", "MiniMaxH3TurboLoRA", "MiniMaxLowVRAMAttention", "MiniMaxChunkFeedForward",
		"MiniMaxH3SigmaShift", "ClownsharKSampler_Beta", "VHS_VideoCombine",
	}
}

func miniMaxV12DetailerReady(catalog generationModelCatalog) bool {
	info := catalog.ObjectInfo.Info
	return miniMaxV12Live(catalog) && hasGenerationNodes(info, miniMaxV12DetailerClasses()...) &&
		exactModel(comfyChoiceStrings(info, "UNETLoader", "unet_name"), miniMaxH3ReferenceWeights) != "" &&
		exactModel(comfyChoiceStrings(info, "MiniMaxH3TurboLoRA", "lora_name"), miniMaxH3ReferenceTurboLoraName) != "" &&
		exactModel(comfyChoiceStrings(info, "MinimaxH3LatentUpscaler3D", "model_name"), miniMaxDetailerUpscaler) != ""
}

func validateMiniMaxV12Detailer(input generationForm) error {
	if !input.VideoV12Detailer {
		return nil
	}
	referenceMotion := input.usesMiniMaxDetailerReferenceMotion()
	if input.imageCount() == 0 || !referenceMotion && (input.VideoMode != miniMaxH3FrameMode || input.VideoReferenceOnly || input.VideoMatchReferenceDuration) {
		return errors.New("V12 Detailer требует первый кадр в режиме I2VA / FL2VA")
	}
	if input.VideoV12Post || input.VideoRTXEnabled || input.VideoSharpenEnabled {
		return errors.New("для V12 Detailer отключите RelayVSR, RTX-апскейл и финальную резкость")
	}
	frames := input.VideoDurationSeconds * miniMaxH3VideoFPS
	if referenceMotion {
		frames = input.VideoReferenceOutputFrames
		if frames == 0 {
			// The input video is measured after parsing form settings.
			return validateMiniMaxDetailerQuality(input)
		}
	}
	if frames < miniMaxH3MinimumSeconds*miniMaxH3VideoFPS || frames > miniMaxDetailerMaxSeconds*miniMaxH3VideoFPS {
		return errors.New("V12 Detailer доступен для цельного клипа длительностью от 5 до 15 секунд")
	}
	return validateMiniMaxDetailerOutput(input, input.Width, input.Height, frames)
}

func (input generationForm) usesMiniMaxDetailerReferenceMotion() bool {
	return input.VideoBFSMode == miniMaxBFSMotion || input.VideoPhotoMotion && !input.VideoPhotoMotionParts && !input.usesMiniMaxBFS()
}

func addMiniMaxReferenceMotionDetailer(graph map[string]any, input generationForm) map[string]any {
	output := graph["17"].(map[string]any)["inputs"].(map[string]any)
	conditioning := graph["7"].(map[string]any)["inputs"].(map[string]any)
	return addMiniMaxV12Detailer(graph, input, output["images"].([]any), conditioning["ref_images.ref_image_0"].([]any),
		output["audio"].([]any), input.VideoReferenceOutputFrames, "17", input.VideoFilename)
}

func miniMaxDetailerAlignedFrames(frames int) int {
	return 5 + (max(5, frames)-5+16)/17*17
}

func (input generationForm) miniMaxDetailerQuality() int {
	if input.VideoV12DetailerQuality == 0 {
		return miniMaxDetailerDefaultQuality
	}
	return input.VideoV12DetailerQuality
}

func validateMiniMaxDetailerQuality(input generationForm) error {
	switch input.miniMaxDetailerQuality() {
	case 720, 1080, 1440:
		return nil
	default:
		return errors.New("для Detailer выберите 720p, 1080p или 1440p Experimental")
	}
}

func miniMaxDetailerOutputSize(width, height, quality int) (int, int) {
	maxWidth, maxHeight := quality*16/9, quality
	if width < height {
		maxWidth, maxHeight = maxHeight, maxWidth
	}
	scale := min(float64(maxWidth)/float64(width), float64(maxHeight)/float64(height))
	outW, outH := float64(width)*scale, float64(height)*scale
	// Restore the standard aspect when the discrepancy is only from the base's 32px grid.
	if outW >= .97*float64(maxWidth) && outH >= .97*float64(maxHeight) {
		return maxWidth, maxHeight
	}
	return int(math.Floor(outW/2)) * 2, int(math.Floor(outH/2)) * 2
}

func validateMiniMaxDetailerOutput(input generationForm, width, height, frames int) error {
	if err := validateMiniMaxDetailerQuality(input); err != nil {
		return err
	}
	if !input.VideoRIFEEnabled && !input.AIHubFGEnabled {
		return nil
	}
	w, h := miniMaxDetailerOutputSize(width, height, input.miniMaxDetailerQuality())
	pixels := int64(w) * int64(h) * int64(frames)
	if input.AIHubFGEnabled {
		if pixels > 1_000_000_000 {
			return errors.New("DLSS FG после Detailer: уменьшите разрешение Detailer или длительность")
		}
		return validateAIHubFG(input)
	}
	if input.VideoRIFEMultiplier < 2 || input.VideoRIFEMultiplier > 4 {
		return errors.New("интерполяция после Detailer: выберите 48, 72 или 96 FPS")
	}
	if pixels*int64(input.VideoRIFEMultiplier) > miniMaxH3MaxRTXClipPixels {
		return errors.New("интерполяция после Detailer: уменьшите разрешение Detailer, длительность или FPS")
	}
	return nil
}

func addMiniMaxV12Detailer(nodes map[string]any, input generationForm, video, reference, audio []any, visible int, outputID, filename string) map[string]any {
	add := func(id, class string, fields map[string]any) { nodes[id] = miniMaxH3Node(class, fields) }
	ref := func(id string, output int) []any { return []any{id, output} }
	frames := miniMaxDetailerAlignedFrames(visible)
	quality := input.miniMaxDetailerQuality()
	width, height := miniMaxDetailerOutputSize(input.Width, input.Height, quality)
	workW, workH := max(64, (width+31)/32*32), max(64, (height+31)/32*32)
	chunks := 4
	if visible > 10*miniMaxH3VideoFPS {
		chunks = 8
	}
	if quality == 1440 {
		chunks = 12
	}
	add("detailer_base", "ImageFromBatch", map[string]any{"image": video, "batch_index": 0, "length": visible})
	pixels := ref("detailer_base", 0)
	if reference == nil {
		// With video-only inputs, use the generated first frame instead of copying source identity.
		add("detailer_first_frame", "ImageFromBatch", map[string]any{"image": pixels, "batch_index": 0, "length": 1})
		reference = ref("detailer_first_frame", 0)
	}
	if frames > visible {
		add("detailer_tail", "ImageFromBatch", map[string]any{"image": pixels, "batch_index": visible - 1, "length": 1})
		add("detailer_pad", "RepeatImageBatch", map[string]any{"image": ref("detailer_tail", 0), "amount": frames - visible})
		add("detailer_padded", "ImageBatch", map[string]any{"image1": ref("detailer_base", 0), "image2": ref("detailer_pad", 0)})
		pixels = ref("detailer_padded", 0)
	}
	learnedUpscale := workW >= input.Width && workH >= input.Height && (workW > input.Width || workH > input.Height)
	if !learnedUpscale && (workW != input.Width || workH != input.Height) {
		// The learned latent upscaler rejects a smaller target (e.g. Detailer 720p on a wide 720p base).
		add("detailer_resize_base", "ImageScale", map[string]any{"image": pixels, "upscale_method": "lanczos", "width": workW, "height": workH, "crop": "center"})
		pixels = ref("detailer_resize_base", 0)
	}
	add("detailer_encode", "VAEEncode", map[string]any{"pixels": pixels, "vae": ref("3", 0)})
	videoLatent := ref("detailer_encode", 0)
	if learnedUpscale {
		add("detailer_upscale", "MinimaxH3LatentUpscaler3D", map[string]any{
			"latent": videoLatent, "model_name": miniMaxDetailerUpscaler,
			"mode": "target dimensions", "mode.width": workW, "mode.height": workH, "align": 32,
			"enable_temporal_chunking": true, "force_unload": true, "device": "cuda", "precision": "bf16",
		})
		videoLatent = ref("detailer_upscale", 0)
	}
	add("detailer_reference", "MiniMaxH3ReferenceToVideo", map[string]any{
		"clip": ref("2", 0), "prompt": input.Positive, "width": workW, "height": workH, "length": frames,
		"ref_image_size": "max", "vae": ref("3", 0), "audio_vae": ref("4", 0), "ref_images.ref_image_0": reference,
	})
	add("detailer_audio_latent", "LTXVSeparateAVLatent", map[string]any{"av_latent": ref("detailer_reference", 1)})
	add("detailer_av_latent", "LTXVConcatAVLatent", map[string]any{"video_latent": videoLatent, "audio_latent": ref("detailer_audio_latent", 1)})
	add("detailer_audio_sync", "LCH3AudioSync", map[string]any{
		"latent": ref("detailer_av_latent", 0), "positive": ref("detailer_reference", 0), "audio": audio,
		"audio_vae": ref("4", 0), "start_seconds": 0, "when_short": "silence",
	})
	checkpoint := strings.TrimSpace(input.ReferenceModel)
	if checkpoint == "" {
		checkpoint = miniMaxH3ReferenceWeights
	}
	add("detailer_model", "UNETLoader", map[string]any{"unet_name": checkpoint, "weight_dtype": "default"})
	add("detailer_lora", "MiniMaxH3TurboLoRA", map[string]any{"model": ref("detailer_model", 0), "lora_name": miniMaxH3ReferenceTurboLoraName, "strength": 0.5, "low_vram": true})
	add("detailer_attention", "MiniMaxLowVRAMAttention", map[string]any{"model": ref("detailer_lora", 0), "head_chunks": chunks})
	add("detailer_chunk_ff", "MiniMaxChunkFeedForward", map[string]any{"model": ref("detailer_attention", 0), "chunks": chunks, "seq_threshold": 4096})
	add("detailer_shift", "MiniMaxH3SigmaShift", map[string]any{"model": ref("detailer_chunk_ff", 0), "shift_video": 12, "shift_audio": 3})
	add("detailer_clear_before_sampling", "LCVRAMCacheClear", map[string]any{"any": ref("detailer_audio_sync", 0)})
	add("detailer_sample", "ClownsharKSampler_Beta", map[string]any{
		"model": ref("detailer_shift", 0), "positive": ref("detailer_audio_sync", 3), "negative": ref("detailer_audio_sync", 3),
		"latent_image": ref("detailer_clear_before_sampling", 0), "eta": 0, "sampler_name": "multistep/res_2m", "scheduler": "beta57",
		"steps": 4, "steps_to_run": -1, "denoise": 0.45, "cfg": 1, "seed": input.Seed, "sampler_mode": "standard", "bongmath": true,
	})
	add("detailer_clear_before_decode", "LCVRAMCacheClear", map[string]any{"any": ref("detailer_sample", 0)})
	add("detailer_decode", "VAEDecodeTiled", map[string]any{
		"samples": ref("detailer_clear_before_decode", 0), "vae": ref("3", 0), "tile_size": 512, "overlap": 64, "temporal_size": 64, "temporal_overlap": 16,
	})
	add("detailer_frames", "ImageFromBatch", map[string]any{"image": ref("detailer_decode", 0), "batch_index": 0, "length": visible})
	add("detailer_crop", "ImageCrop", map[string]any{"image": ref("detailer_frames", 0), "width": width, "height": height, "x": (workW - width) / 2, "y": (workH - height) / 2})
	add("detailer_audio", "TrimAudioDuration", map[string]any{"audio": audio, "start_index": 0, "duration": float64(visible) / miniMaxH3VideoFPS})
	outputImages, outputAudio := ref("detailer_crop", 0), ref("detailer_audio", 0)
	frameRate := miniMaxH3VideoFPS
	if input.AIHubFGEnabled {
		add(outputID, "GatewayAIHubVideoStream", map[string]any{
			"images": outputImages, "audio": outputAudio, "fg_multiplier": input.AIHubFGMultiplier,
			"nr_enabled": false, "rtx_enabled": false, "rtx_scale": 1.0, "rtx_quality": "HIGH",
			"crf": input.VideoOutputCRF, "filename_prefix": filename,
		})
		return nodes
	}
	if input.VideoRIFEEnabled {
		// Add the boundary frame only after refinement, then trim at the new FPS.
		add("detailer_fg_tail", "ImageFromBatch", map[string]any{"image": outputImages, "batch_index": visible - 1, "length": 1})
		add("detailer_fg_source", "ImageBatch", map[string]any{"image1": outputImages, "image2": ref("detailer_fg_tail", 0)})
		nodes["detailer_interpolate"] = miniMaxH3InterpolationNode(input, ref("detailer_fg_source", 0), frameRate)
		frameRate *= input.VideoRIFEMultiplier
		add("detailer_fg_trim", "ImageFromBatch", map[string]any{"image": ref("detailer_interpolate", 0), "batch_index": 0, "length": visible * input.VideoRIFEMultiplier})
		outputImages = ref("detailer_fg_trim", 0)
	}
	add(outputID, "VHS_VideoCombine", map[string]any{
		"images": outputImages, "audio": outputAudio, "frame_rate": frameRate,
		"filename_prefix": filename, "format": "video/h264-mp4", "pix_fmt": "yuv420p", "crf": input.VideoOutputCRF,
		"loop_count": 0, "pingpong": false, "save_output": true, "save_metadata": false,
	})
	return nodes
}

func aiHubDetailerFrames(input generationForm) int {
	if input.AIHubMatchDuration {
		return input.AIHubOutputFrames
	}
	return input.VideoDurationSeconds * miniMaxH3VideoFPS
}

func validateAIHubDetailer(input generationForm) error {
	if !input.VideoV12Detailer {
		return nil
	}
	if input.AIHubMode == "carousel" || input.AIHubTask == aiHubCharacterOnlyTask {
		return errors.New("Detailer недоступен для фотокарусели и замены только персонажа с сохранением фона")
	}
	if frames := aiHubDetailerFrames(input); frames < miniMaxH3MinimumSeconds*miniMaxH3VideoFPS || frames > miniMaxDetailerMaxSeconds*miniMaxH3VideoFPS {
		return errors.New("Detailer требует цельный клип от 5 до 15 секунд; для видео по референсу проверьте его длительность")
	}
	if input.VideoRTXEnabled || input.AIHubDLSSEnabled {
		return errors.New("для Detailer отключите RTX-апскейл и DLSS5 для детализации")
	}
	if input.VideoRIFEEnabled && input.AIHubFGEnabled {
		return errors.New("выберите только один метод интерполяции после Detailer")
	}
	if input.VideoRIFEEnabled && !input.usesNativeAIHubMotion() {
		return errors.New("для этого режима AIHUB используйте DLSS FG после Detailer")
	}
	w, h := aiHubBaseDimensions(input)
	return validateMiniMaxDetailerOutput(input, w, h, aiHubDetailerFrames(input))
}
