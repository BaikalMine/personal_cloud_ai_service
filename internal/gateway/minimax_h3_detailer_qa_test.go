package gateway

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"testing"
)

const (
	detailerQASeed         = 378492051
	detailerQAPrompt       = "Preserve the adult subject, appearance, clothing, framing and background from the first image. A continuous fixed-camera shot with subtle natural movement, natural blinking and steady lighting. No scene changes. Quiet ambient sound."
	detailerMotionQAPrompt = "One continuous 15-second mirror-selfie shot, starting on the exact reference composition. Preserve the same adult subject, appearance, accessories, phone and room. First she shifts her weight and glances sideways, then makes a slow quarter-turn of the shoulders while the phone moves gently sideways with natural mirror parallax. She lifts her free hand to sweep a strand of hair away from her face, lowers the hand naturally, then looks back toward the phone as the movement settles. Keep the reflection coherent, fingers natural, the face consistent and the background fixed to the room. No cuts, no zoom, steady lighting and quiet ambient sound."
)

// Export an isolated baseline, postprocessing graphs, and a direct control. These are QA
// fixtures, not selectable workflows on a production Gateway.
func miniMaxDetailerQAGraphs(t *testing.T, name string, portrait bool, seconds int) map[string]map[string]any {
	t.Helper()
	visibleFrames := seconds * miniMaxH3VideoFPS
	prompt, detailerChunks := detailerQAPrompt, 4
	if seconds == 15 {
		prompt, detailerChunks = detailerMotionQAPrompt, 8
	}
	width, height := 864, 480
	outW, outH := 1920, 1088
	if portrait {
		width, height, outW, outH = height, width, outH, outW
	}
	in := generationForm{
		TemplateID: "minimax-h3-video", PresetID: "minimax-h3-video", VideoMode: miniMaxH3FrameMode,
		ModelName: `MiniMax\MiniMax_H3_FL2VA_pruned_int8_convrot.safetensors`, ReferenceModel: `MiniMax\MiniMax_H3_Ref2VA_pruned_int8_convrot.safetensors`,
		TextEncoder: `MiniMax\qwen3vl_32b_minimax_h3_nvfp4_awq.safetensors`,
		VAE:         `MiniMax\minimax_h3_video_vae_fp16.safetensors`, AudioVAE: `MiniMax\minimax_h3_audio_vae_fp32.safetensors`,
		InputImage: name + "/first.png", Width: width, Height: height,
		Seed: detailerQASeed, VideoQuality: 480, VideoDurationSeconds: seconds, VideoSteps: 25,
		Positive: prompt, Sampler: "euler", VideoScheduler: "simple", VideoShiftVideo: 6, VideoShiftAudio: 3,
		VideoResizeMethod: "bicubic", VideoProportion: "crop", VideoCropLocation: "center", VideoPadColor: "0, 0, 0",
		VideoMemoryOptimize: true, VideoMemoryPrecision: "Auto", VideoMemoryQKV: "Auto",
		VideoMemoryMLP: "auto", VideoMemoryAttention: "Standard", VideoMemoryChunkRows: 4096,
		VideoSageAttention: true, VideoClearVRAM: true, VideoOutputCRF: 12, VideoFilename: name + "/baseline",
	}
	base, err := buildMiniMaxH3Prompt(in)
	if err != nil {
		t.Fatal(err)
	}
	// The installed resize node does not expose a pad color for center crops.
	delete(base["50"].(map[string]any)["inputs"].(map[string]any), "pad_color")
	node := miniMaxH3Node
	ref := func(id string, output int) []any { return []any{id, output} }
	load := func() map[string]any {
		return map[string]any{"1": node("VHS_LoadVideo", map[string]any{
			"video": name + "/base.mp4", "force_rate": 24, "custom_width": 0, "custom_height": 0,
			"frame_load_cap": visibleFrames, "skip_first_frames": 0, "select_every_nth": 1, "format": "None",
		})}
	}
	save := func(label string, images []any) map[string]any {
		return node("VHS_VideoCombine", map[string]any{
			"images": images, "frame_rate": 24, "loop_count": 0, "filename_prefix": name + "/" + label,
			"format": "video/h264-mp4", "pix_fmt": "yuv420p", "crf": 12,
			"pingpong": false, "save_output": true, "save_metadata": false,
		})
	}
	base["44"] = node("ImageFromBatch", map[string]any{
		"image": base["17"].(map[string]any)["inputs"].(map[string]any)["images"], "batch_index": 0, "length": visibleFrames,
	})
	base["45"] = node("TrimAudioDuration", map[string]any{"audio": ref("16", 0), "start_index": 0, "duration": seconds})
	base["17"] = save("baseline", ref("44", 0))
	base["17"].(map[string]any)["inputs"].(map[string]any)["audio"] = ref("45", 0)

	directInput := in
	directInput.Width, directInput.Height = outW, outH
	direct, err := buildMiniMaxH3Prompt(directInput)
	if err != nil {
		t.Fatal(err)
	}
	delete(direct["50"].(map[string]any)["inputs"].(map[string]any), "pad_color")
	decoded := direct["15"].(map[string]any)["inputs"].(map[string]any)
	decoded["tile_size"], decoded["overlap"] = 512, 64
	decoded["temporal_size"], decoded["temporal_overlap"] = 64, 16
	direct["15"] = node("VAEDecodeTiled", decoded)
	direct["44"], direct["45"] = base["44"], base["45"]
	direct["17"] = save("native", ref("44", 0))
	direct["17"].(map[string]any)["inputs"].(map[string]any)["audio"] = ref("45", 0)

	rtx := load()
	rtx["20"] = node("RTXVideoSuperResolution", map[string]any{
		"images": ref("1", 0), "resize_type": "target dimensions",
		"resize_type.width": outW, "resize_type.height": outH,
		"quality": "ULTRA", "strength": 1.0, "image_encoding": "8-bit RGB",
	})
	rtx["17"] = save("rtx", ref("20", 0))

	relay := load()
	addMiniMaxV12Post(relay, generationForm{VideoFilename: name + "/relay", VideoOutputCRF: 12}, "1", ref("1", 2), 24)
	ri := relay["120"].(map[string]any)["inputs"].(map[string]any)
	ri["detect_faces"], ri["mask_protect_strength"] = true, 0.5

	detail := load()
	add := func(id, class string, inputs map[string]any) { detail[id] = node(class, inputs) }
	frames := miniMaxH3FrameCount(seconds)
	add("2", "ImageFromBatch", map[string]any{"image": ref("1", 0), "batch_index": visibleFrames - 1, "length": 1})
	add("3", "RepeatImageBatch", map[string]any{"image": ref("2", 0), "amount": frames - visibleFrames})
	add("4", "ImageBatch", map[string]any{"image1": ref("1", 0), "image2": ref("3", 0)})
	add("5", "VAELoader", map[string]any{"vae_name": in.VAE})
	add("6", "VAELoader", map[string]any{"vae_name": in.AudioVAE})
	add("7", "VAEEncode", map[string]any{"pixels": ref("4", 0), "vae": ref("5", 0)})
	add("8", "MinimaxH3LatentUpscaler3D", map[string]any{
		"latent": ref("7", 0), "model_name": "minimax_h3_latent_upscaler_3d_bf16.safetensors",
		"mode": "target dimensions", "mode.width": outW, "mode.height": outH, "align": 32,
		"enable_temporal_chunking": true, "force_unload": true, "device": "cuda", "precision": "bf16",
	})
	add("9", "CLIPLoader", map[string]any{"clip_name": in.TextEncoder, "type": "minimax", "device": "default"})
	add("10", "LoadImage", map[string]any{"image": in.InputImage})
	add("11", "MiniMaxH3ReferenceToVideo", map[string]any{
		"clip": ref("9", 0), "prompt": in.Positive, "width": outW, "height": outH, "length": frames,
		"ref_image_size": "max", "vae": ref("5", 0), "audio_vae": ref("6", 0), "ref_images.ref_image_0": ref("10", 0),
	})
	add("12", "LTXVSeparateAVLatent", map[string]any{"av_latent": ref("11", 1)})
	add("13", "LTXVConcatAVLatent", map[string]any{"video_latent": ref("8", 0), "audio_latent": ref("12", 1)})
	add("14", "LCH3AudioSync", map[string]any{
		"latent": ref("13", 0), "positive": ref("11", 0), "audio": ref("1", 2), "audio_vae": ref("6", 0),
		"start_seconds": 0, "when_short": "silence",
	})
	add("15", "UNETLoader", map[string]any{"unet_name": in.ReferenceModel, "weight_dtype": "default"})
	// Pruned H3 needs the curve-aware loader for its time-embedding projections.
	add("16", "MiniMaxH3TurboLoRA", map[string]any{
		"model": ref("15", 0), "lora_name": miniMaxH3ExternalTurboLora(miniMaxH3ReferenceMode), "strength": 0.5, "low_vram": true,
	})
	add("18", "MiniMaxLowVRAMAttention", map[string]any{"model": ref("16", 0), "head_chunks": detailerChunks})
	add("19", "MiniMaxChunkFeedForward", map[string]any{"model": ref("18", 0), "chunks": detailerChunks, "seq_threshold": 4096})
	add("20", "MiniMaxH3SigmaShift", map[string]any{"model": ref("19", 0), "shift_video": 12, "shift_audio": 3})
	add("21", "LCVRAMCacheClear", map[string]any{"any": ref("14", 0)})
	add("22", "ClownsharKSampler_Beta", map[string]any{
		"model": ref("20", 0), "positive": ref("14", 3), "negative": ref("14", 3), "latent_image": ref("21", 0),
		"eta": 0, "sampler_name": "multistep/res_2m", "scheduler": "beta57", "steps": 4, "steps_to_run": -1,
		"denoise": 0.45, "cfg": 1, "seed": detailerQASeed, "sampler_mode": "standard", "bongmath": true,
	})
	add("23", "LCVRAMCacheClear", map[string]any{"any": ref("22", 0)})
	add("24", "VAEDecodeTiled", map[string]any{
		"samples": ref("23", 0), "vae": ref("5", 0), "tile_size": 512, "overlap": 64,
		"temporal_size": 64, "temporal_overlap": 16,
	})
	add("25", "ImageFromBatch", map[string]any{"image": ref("24", 0), "batch_index": 0, "length": visibleFrames})
	detail["17"] = save("detailer", ref("25", 0))
	return map[string]map[string]any{"baseline": base, "rtx": rtx, "relay": relay, "detailer": detail, "native": direct}
}

func TestMiniMaxH3V12DetailerQA(t *testing.T) {
	dir := os.Getenv("MINIMAX_DETAILER_QA_DIR")
	name := "minimax-v12-detailer-0123456789ab"
	if dir != "" {
		name = filepath.Base(dir)
		if !regexp.MustCompile(`^minimax-v12-detailer-[a-f0-9]{12}$`).MatchString(name) {
			t.Fatal("expected a dedicated QA directory")
		}
	}
	portrait := os.Getenv("MINIMAX_DETAILER_QA_PORTRAIT") == "true"
	if dir == "" {
		for _, seconds := range []int{5, 10, 15} {
			t.Run(strconv.Itoa(seconds), func(t *testing.T) {
				checkMiniMaxDetailerQAGraphs(t, miniMaxDetailerQAGraphs(t, name, portrait, seconds), name, seconds)
			})
		}
		return
	}
	seconds := 5
	if value := os.Getenv("MINIMAX_DETAILER_QA_SECONDS"); value != "" {
		var err error
		seconds, err = strconv.Atoi(value)
		if err != nil || (seconds != 5 && seconds != 10 && seconds != 15) {
			t.Fatal("expected a 5-, 10-, or 15-second QA clip")
		}
	}
	graphs := miniMaxDetailerQAGraphs(t, name, portrait, seconds)
	checkMiniMaxDetailerQAGraphs(t, graphs, name, seconds)
	if seconds == 5 {
		in := miniMaxDetailerTestInput(seconds)
		in.InputImage, in.VideoFilename, in.Positive = name+"/first.png", "product1440", detailerQAPrompt
		in.VideoQuality, in.VideoV12DetailerQuality, in.VideoOutputCRF = 720, 1440, 18
		in.Width, in.Height, in.Seed, in.VideoSteps = 1280, 704, detailerQASeed, 25
		if portrait {
			in.Width, in.Height = in.Height, in.Width
		}
		in.VideoMemoryOptimize, in.VideoSageAttention, in.VideoClearVRAM = true, true, true
		if err := normalizeMiniMaxH3(&in); err != nil {
			t.Fatal(err)
		}
		graph, err := buildMiniMaxH3Prompt(in)
		if err != nil {
			t.Fatal(err)
		}
		// Scope QA media to its run directory after product filename sanitization.
		graph["17"].(map[string]any)["inputs"].(map[string]any)["filename_prefix"] = name + "/product1440"
		graphs["product1440"] = graph
	}
	for mode, graph := range graphs {
		raw, err := json.MarshalIndent(graph, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, mode+".json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func checkMiniMaxDetailerQAGraphs(t *testing.T, graphs map[string]map[string]any, name string, seconds int) {
	t.Helper()
	visibleFrames := seconds * miniMaxH3VideoFPS
	inputs := func(graph, id string) map[string]any {
		return graphs[graph][id].(map[string]any)["inputs"].(map[string]any)
	}
	for _, mode := range []string{"rtx", "relay", "detailer"} {
		if inputs(mode, "1")["video"] != name+"/base.mp4" || inputs(mode, "1")["frame_load_cap"] != visibleFrames {
			t.Fatalf("%s does not use the shared %d-second clip", mode, seconds)
		}
	}
	if inputs("detailer", "22")["steps"] != 4 || inputs("detailer", "22")["denoise"] != 0.45 ||
		!reflect.DeepEqual(inputs("detailer", "14")["audio"], []any{"1", 2}) ||
		inputs("detailer", "17")["audio"] != nil {
		t.Fatal("detailer must condition on source audio and leave its final mux to the QA runner")
	}
	if graphs["detailer"]["16"].(map[string]any)["class_type"] != "MiniMaxH3TurboLoRA" || inputs("detailer", "16")["strength"] != 0.5 {
		t.Fatal("pruned H3 requires the curve-aware Turbo LoRA loader")
	}
	direct := inputs("native", "7")
	if direct["width"].(int)*direct["height"].(int) != 1920*1088 || graphs["native"]["20"] != nil || graphs["native"]["120"] != nil {
		t.Fatal("direct control must sample the high-resolution latent without an upscaler")
	}
	if inputs("baseline", "44")["length"] != visibleFrames || inputs("baseline", "45")["duration"] != seconds ||
		inputs("detailer", "3")["amount"] != miniMaxH3FrameCount(seconds)-visibleFrames || inputs("detailer", "25")["length"] != visibleFrames {
		t.Fatal("QA graph must align internal frames and export the exact visible duration")
	}
	if seconds == 15 && (inputs("baseline", "7")["prompt"] != detailerMotionQAPrompt || inputs("detailer", "11")["prompt"] != detailerMotionQAPrompt || inputs("detailer", "18")["head_chunks"] != 8) {
		t.Fatal("the 15-second stress test must use the same motion prompt in both passes and tighter memory chunking")
	}
}
