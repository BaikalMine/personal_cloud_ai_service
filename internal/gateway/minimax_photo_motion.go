package gateway

import (
	"errors"
	"fmt"
	"strings"
)

const (
	miniMaxPhotoMotionSingleMaxSeconds = 15
	miniMaxPhotoMotionLoopClass        = "MiniMaxH3LongVideoInNodeLoopEffectsT8Advanced"
	miniMaxPhotoMotionLoopID           = "photo_motion_loop"
	miniMaxPhotoMotionExportID         = "photo_motion_export"
)

func (in generationForm) miniMaxPhotoMotionMaxSeconds() int {
	if in.VideoPhotoMotionParts {
		return miniMaxReferenceMaxSeconds
	}
	return miniMaxPhotoMotionSingleMaxSeconds
}

func miniMaxPhotoMotionClasses() []string {
	return []string{"VHS_LoadVideo", "UNETLoader", "CheckpointLoaderSimple", "RTDETR_detect", "ImageFromBatch",
		"SAM3_Detect", "SAM3_VideoTrack", "SAM3_TrackToMask", "EmptyImage", "ImageCompositeMasked", "GatewayAIHubReferenceFrames"}
}

func normalizeMiniMaxPhotoMotion(in *generationForm) error {
	if !in.VideoPhotoMotion {
		in.VideoPhotoMotionParts = false
		return nil
	}
	if in.VideoLongEnabled || in.VideoMode != miniMaxH3ReferenceMode && !in.VideoReferenceOnly {
		return errors.New("сцена из фото доступна в режиме «По референсам», отдельно от режима «Длинное видео»")
	}
	if len(in.images()) != 1 || strings.TrimSpace(in.InputImage) == "" || strings.TrimSpace(in.InputVideo) == "" {
		return errors.New("для сцены из фото добавьте одно фото со сценой и один видеореференс с движением")
	}
	if in.VideoPhotoMotionParts && in.VideoTurbo && !in.VideoIntegratedTurbo {
		return errors.New("внешняя Turbo LoRA поддерживается при генерации одним проходом; для фрагментов отключите внешнюю Turbo LoRA")
	}
	if in.VideoPhotoMotionParts && in.VideoRIFEEnabled && in.VideoInterpolationEngine != "rtx" {
		return errors.New("для генерации фрагментами выберите RTX-интерполяцию или отключите интерполяцию")
	}
	if in.VideoReferenceOutputFrames > in.miniMaxPhotoMotionMaxSeconds()*miniMaxH3VideoFPS {
		if !in.VideoPhotoMotionParts && in.VideoReferenceOutputFrames <= miniMaxReferenceMaxSeconds*miniMaxH3VideoFPS {
			return errors.New("один проход рассчитан на видеореференс до 15 секунд; для более длинного ролика включите генерацию фрагментами")
		}
		return fmt.Errorf("для сцены из фото выберите видеореференс до %d секунд", in.miniMaxPhotoMotionMaxSeconds())
	}
	in.VideoMatchReferenceDuration = true
	in.VideoReferenceAudio = false
	return nil
}

func buildMiniMaxPhotoMotionPrompt(in generationForm) (map[string]any, error) {
	frames := in.VideoReferenceOutputFrames
	if frames < 48 || frames > in.miniMaxPhotoMotionMaxSeconds()*miniMaxH3VideoFPS {
		return nil, fmt.Errorf("для сцены из фото нужен видеореференс от 2 до %d секунд", in.miniMaxPhotoMotionMaxSeconds())
	}
	guideW, guideH := in.videoReferenceDisplay[0], in.videoReferenceDisplay[1]
	if guideW == 0 || guideH == 0 {
		guideW, guideH = in.Width, in.Height
	}
	w, h, err := miniMaxH3VideoDimensions(guideW, guideH, 360)
	if err != nil {
		return nil, err
	}
	if err := validateMiniMaxV12(in); err != nil {
		return nil, err
	}
	detailer := in
	if in.VideoV12Detailer {
		in.VideoV12Detailer, in.VideoRIFEEnabled = false, false
	}
	// The photo owns the scene. The isolated RGB guide still carries visible hand
	// and body motion; neither the guide's backdrop nor wardrobe should be used.
	in.Positive = "Use <Picture 1> for the entire scene, background, lighting, person, face, hair and wardrobe. " +
		"Use <Video 1> only for continuous body, hand and foot motion and its timing. The gray background is not the scene. " +
		"Follow the motion in every supplied frame, at its own pace. Continue past the preceding pose without resets, invented reversals, cuts or zoom. " +
		"Keep the objects in the photo except the ones explicitly excluded below.\n\n" + in.Positive
	in.VideoReferenceSize = "max"
	graph, err := buildMiniMaxH3Prompt(in)
	if err != nil {
		return nil, err
	}
	inputs := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
	add := func(id, kind string, values map[string]any) []any {
		graph[id] = miniMaxH3Node(kind, values)
		return []any{id, 0}
	}
	load := inputs("42")
	load["custom_width"], load["custom_height"] = w, h
	source := []any{"42", 0}
	masks := addMiniMaxPerformerMask(add, "photo_motion_", source)
	gray := add("photo_motion_gray", "EmptyImage", map[string]any{"width": w, "height": h, "batch_size": []any{"42", 1}, "color": 0x808080})
	isolated := add("photo_motion_isolated", "ImageCompositeMasked", map[string]any{"destination": gray, "source": source, "mask": masks, "x": 0, "y": 0, "resize_source": false})
	if !in.VideoPhotoMotionParts || frames <= 124 {
		inputs("43")["images"] = isolated
		if detailer.VideoV12Detailer {
			graph = photoMotionGraphFrom(addMiniMaxReferenceMotionDetailer(graph, detailer), "17")
		}
		return graph, nil
	}
	dance := add("photo_motion_windows", "MiniMaxH3DanceMotionSourceEXPT8", map[string]any{
		"source_frames": isolated, "source_fps_numerator": miniMaxH3VideoFPS, "source_fps_denominator": 1, "source_start_seconds": 0.0,
	})
	ref := inputs("7")
	model := inputs("12")["model"]
	if graph["9"] != nil {
		// The loop applies the shifts itself.
		model = inputs("9")["model"]
	}
	loopInputs := map[string]any{
		"model": model, "clip": ref["clip"], "video_vae": ref["vae"], "audio_vae": ref["audio_vae"],
		"chain_id": "gateway-photo-motion", "total_duration_seconds": float64(frames) / miniMaxH3VideoFPS,
		"width": in.Width, "height": in.Height, "render_window_frames": 124, "context_frames": 22,
		"global_prompt": in.Positive, "segment_prompts_json": "", "seed_policy": "fixed", "base_seed": in.Seed, "steps": in.VideoSteps,
		"sampler_name": in.Sampler, "scheduler": in.VideoScheduler, "shift_video": in.VideoShiftVideo, "shift_audio": in.VideoShiftAudio,
		"task_type": "Ref2VA", "context_audio": "video_and_audio", "audio_mode": "native", "add_source_as_reference": false,
		"strict_prompt_tags": false, "ref_image_size": in.VideoReferenceSize, "reference_video_policy": "model_minimum",
		"resume_existing": false, "filename_prefix": in.VideoFilename, "crf": in.VideoOutputCRF, "model_id": in.ReferenceModel,
		"prompt_relay_mode": "disabled", "query_chunk_rows": 256, "eav_mode": "disabled",
		"eav_tau": 4.0, "eav_start_video_progress": .15, "eav_end_video_progress": .9, "eav_max_workspace_mib": 32, "eav_g_hard_limit": 1.5,
		"minimum_free_vram_mib": 512, "audio_denoise_strength": .35, "prompt_primary_audio_ordinal": 0,
		"first_frame_reuse": "segment0_only", "persistent_identity_strategy": "single_reference", "persistent_identity_interval": 1,
		"audio_seam_policy": "cosine_bridge", "bridge_ms": 5.0, "bit_depth": 8,
		"source_motion": dance,
	}
	for key, value := range ref {
		if strings.HasPrefix(key, "ref_images.") || strings.HasPrefix(key, "ref_audios.") {
			loopInputs[key] = value
		}
	}
	loop := add(miniMaxPhotoMotionLoopID, miniMaxPhotoMotionLoopClass, loopInputs)
	if !in.VideoRIFEEnabled && !in.VideoRTXEnabled && !in.VideoColorMatch && !in.VideoSharpenEnabled {
		return photoMotionGraphFrom(graph, miniMaxPhotoMotionLoopID), nil
	}

	// Preserve the normal postprocessing controls. The final source frame is
	// repeated solely to give interpolation exactly one last frame interval.
	graph["15"] = miniMaxH3Node("GetVideoComponents", map[string]any{"video": loop})
	output := inputs("17")
	output["audio"] = []any{"45", 0}
	inputs("45")["audio"] = []any{"15", 1}
	if in.VideoRIFEEnabled {
		video := inputs("46")["image"]
		tail := add("photo_motion_final_frame", "ImageFromBatch", map[string]any{"image": video, "batch_index": frames - 1, "length": 1})
		graph["46"] = miniMaxH3Node("ImageBatch", map[string]any{"image1": video, "image2": tail})
	}
	graph[miniMaxPhotoMotionExportID] = graph["17"]
	return photoMotionGraphFrom(graph, miniMaxPhotoMotionExportID), nil
}

func addMiniMaxPerformerMask(add func(string, string, map[string]any) []any, prefix string, source []any) []any {
	segmenter := add(prefix+"sam", "CheckpointLoaderSimple", map[string]any{"ckpt_name": aiHubGeometryHeadModel})
	detector := add(prefix+"detector", "UNETLoader", map[string]any{"unet_name": aiHubPoseDetectorWeights, "weight_dtype": "default"})
	first := add(prefix+"frame", "ImageFromBatch", map[string]any{"image": source, "batch_index": 0, "length": 1})
	box := add(prefix+"box", "RTDETR_detect", map[string]any{"model": detector, "image": first, "threshold": .5, "class_name": "person", "max_detections": 1})
	mask := add(prefix+"initial", "SAM3_Detect", map[string]any{"model": segmenter, "image": first, "bboxes": box, "threshold": .35, "refine_iterations": 4, "individual_masks": true})
	track := add(prefix+"track", "SAM3_VideoTrack", map[string]any{"model": segmenter, "images": source, "initial_mask": mask, "detection_threshold": .4, "detect_interval": 1, "max_objects": 1})
	return add(prefix+"masks", "SAM3_TrackToMask", map[string]any{"track_data": track, "object_indices": "0"})
}

func photoMotionGraphFrom(graph map[string]any, output string) map[string]any {
	result := make(map[string]any)
	var visit func(string)
	visit = func(id string) {
		if _, found := result[id]; found {
			return
		}
		node := graph[id].(map[string]any)
		result[id] = node
		for _, value := range node["inputs"].(map[string]any) {
			if link, ok := value.([]any); ok && len(link) == 2 {
				visit(link[0].(string))
			}
		}
	}
	visit(output)
	return result
}
