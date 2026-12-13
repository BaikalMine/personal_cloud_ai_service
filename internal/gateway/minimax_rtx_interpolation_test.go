package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMiniMaxRTXInterpolationAndUpscaleUseOneOutput(t *testing.T) {
	for _, match := range []bool{false, true} {
		in := aiHubTestInput(t)
		in.TemplateID, in.PresetID = "minimax-h3-video", "minimax-h3-video"
		in.VideoMode, in.ReferenceModel = miniMaxH3ReferenceMode, "ref.safetensors"
		in.Width, in.Height = 704, 1280
		in.VideoDurationSeconds, in.VideoSteps, in.VideoSageAttention = 11, 20, true
		in.VideoMatchReferenceDuration, in.VideoReferenceOutputFrames = match, 264
		in.VideoRIFEEnabled, in.VideoInterpolationEngine, in.VideoRIFEMultiplier = true, "rtx", 2
		in.VideoRTXEnabled, in.VideoRTXScale, in.VideoRTXQuality = true, 1.5, "ULTRA"
		graph, err := buildMiniMaxH3Prompt(in)
		if err != nil {
			t.Fatal(err)
		}
		node := func(id string) map[string]any { return graph[id].(map[string]any) }
		fields := func(id string) map[string]any { return node(id)["inputs"].(map[string]any) }
		for id, class := range map[string]string{"5": "MiniMaxH3MemoryEfficientSageAttentionPatch", "22": "RTXVideoFrameGeneration", "20": "RTXVideoSuperResolution", "17": "VHS_VideoCombine"} {
			if node(id)["class_type"] != class {
				t.Fatalf("node %s: want %s", id, class)
			}
		}
		if fields("7")["length"] != 277 || fields("46")["length"] != 265 || fields("22")["generation_type.multiplier"] != 2 ||
			fields("44")["length"] != 528 || fields("45")["duration"] != 11.0 || fields("17")["frame_rate"] != 48 ||
			fields("20")["resize_type.scale"] != 1.5 || fields("20")["strength"] != 1.0 || fields("20")["image_encoding"] != "8-bit RGB" {
			t.Fatalf("invalid timing or scale in match=%v graph", match)
		}
		for _, edge := range []struct{ id, field, parent string }{{"22", "images", "46"}, {"44", "image", "22"}, {"20", "images", "44"}, {"17", "images", "20"}, {"17", "audio", "45"}} {
			if !reflect.DeepEqual(fields(edge.id)[edge.field], []any{edge.parent, 0}) {
				t.Fatalf("the encoder chain lost %s.%s -> %s", edge.id, edge.field, edge.parent)
			}
		}
		deps := generationJobDependencies(in, nil)
		if !slices.Contains(deps, "rtx-frame-generation") || !slices.Contains(deps, "rtx-video-super-resolution") || slices.Contains(deps, "rife") {
			t.Fatalf("unexpected dependencies: %v", deps)
		}
		in.VideoTurbo, in.VideoSteps = true, 4
		turbo, err := buildMiniMaxH3Prompt(in)
		if err != nil {
			t.Fatal(err)
		}
		turboFields := func(id string) map[string]any { return turbo[id].(map[string]any)["inputs"].(map[string]any) }
		if turboFields("6")["lora_name"] != miniMaxH3ReferenceTurboLoraName ||
			!reflect.DeepEqual(turboFields("6")["model"], []any{"5", 0}) ||
			!reflect.DeepEqual(turboFields("9")["model"], []any{"6", 0}) ||
			turbo["11"].(map[string]any)["class_type"] != "MiniMaxH3TurboSampler" || turboFields("12")["steps"] != 4 {
			t.Fatal("Ref2VA Turbo did not use ckpt850 on top of the existing Sage model")
		}
		if len(turbo) != len(graph)+1 {
			t.Fatal("Ref2VA Turbo changed the topology outside its own LoRA node")
		}
		for id, normal := range graph {
			if id != "9" && id != "11" && id != "12" && !reflect.DeepEqual(normal, turbo[id]) {
				t.Fatalf("Ref2VA Turbo changed the shared workflow at node %s", id)
			}
		}
		if fields("12")["scheduler"] != turboFields("12")["scheduler"] || fields("9")["shift_video"] != turboFields("9")["shift_video"] ||
			fields("9")["shift_audio"] != turboFields("9")["shift_audio"] {
			t.Fatal("Ref2VA Turbo unexpectedly reset the scheduler or shifts")
		}
		in.VideoTurbo, in.VideoSteps = false, 20
		if dir := os.Getenv("MINIMAX_RTX_QA_EXPORT_DIR"); match && dir != "" {
			fragment := make(map[string]any)
			for _, id := range []string{"46", "22", "44", "20"} {
				fragment[id] = graph[id]
			}
			buf, err := json.MarshalIndent(fragment, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "production-builder-rtx-fragment.json"), buf, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		in.VideoRTXScale = 2
		if _, err := buildMiniMaxH3Prompt(in); err == nil || !strings.Contains(err.Error(), "масштаб апскейла") {
			t.Fatalf("expected safe clip budget to reject the larger combination: %v", err)
		}
	}
}

func TestMiniMaxExportApprovedSageTurboAB(t *testing.T) {
	dir := os.Getenv("MINIMAX_SAGE_AB_DIR")
	if dir == "" {
		t.Skip("explicit private GPU regression export only")
	}
	read := func(path string) []byte {
		t.Helper()
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	var original map[string]struct {
		Inputs map[string]json.RawMessage `json:"inputs"`
	}
	if err := json.Unmarshal(read(filepath.Join(dir, "graph.json")), &original); err != nil {
		t.Fatal(err)
	}
	get := func(node, key string, dst any) {
		t.Helper()
		if err := json.Unmarshal(original[node].Inputs[key], dst); err != nil {
			t.Fatalf("approved graph lacks %s.%s", node, key)
		}
	}
	in := generationForm{TemplateID: "minimax-h3-video", PresetID: "minimax-h3-video", VideoMode: miniMaxH3ReferenceMode,
		Width: 352, Height: 640, VideoSageAttention: true, VideoMatchReferenceDuration: true, VideoDurationSeconds: 11,
		VideoRIFEEnabled: true, VideoInterpolationEngine: "rtx", VideoRIFEMultiplier: 2,
		VideoRTXEnabled: true, VideoRTXQuality: "ULTRA", VideoRTXScale: 1.5}
	get("1", "unet_name", &in.ReferenceModel)
	get("2", "clip_name", &in.TextEncoder)
	get("3", "vae_name", &in.VAE)
	get("4", "vae_name", &in.AudioVAE)
	get("7", "prompt", &in.Positive)
	get("7", "ref_image_size", &in.VideoReferenceSize)
	get("9", "shift_video", &in.VideoShiftVideo)
	get("9", "shift_audio", &in.VideoShiftAudio)
	get("10", "noise_seed", &in.Seed)
	get("11", "sampler_name", &in.Sampler)
	get("12", "scheduler", &in.VideoScheduler)
	get("17", "crf", &in.VideoOutputCRF)
	get("30", "image", &in.InputImage)
	get("42", "video", &in.InputVideo)
	get("42", "frame_load_cap", &in.VideoReferenceOutputFrames)

	schemaPath := filepath.Join(filepath.Dir(dir), "h3-turbo-ab-464b1111", "product-schema.json")
	info := decodeTestObjectInfo(t, string(read(schemaPath)))
	schema := buildComfySchemaCatalog(info, time.Time{}, "installed ComfyUI schema")
	for _, name := range []string{"native-turbo", "native-sage"} {
		in.VideoTurbo = name == "native-turbo"
		in.VideoSteps = 25
		if in.VideoTurbo {
			in.VideoSteps = 4
		}
		graph, err := buildMiniMaxH3Prompt(in)
		if err != nil {
			t.Fatal(err)
		}
		fields := graph["17"].(map[string]any)["inputs"].(map[string]any)
		fields["filename_prefix"], fields["save_metadata"] = "qa-h3-sage-regression-11s/"+name, false
		motion := in
		motion.PresetID, motion.ModelName = aiHubMotionWorkflowID, in.ReferenceModel
		motion.AIHubTask, motion.AIHubMode, motion.AIHubReferenceDetail = "motion_transfer", "video", "original"
		motion.AIHubMask, motion.AIHubAudioSource = "none", "native"
		motion.AIHubMatchDuration, motion.AIHubOutputFrames = true, in.VideoReferenceOutputFrames
		motion.AIHubMotionTurbo = in.VideoTurbo
		motionGraph, err := buildAIHubPrompt(motion)
		if err != nil {
			t.Fatal(err)
		}
		motionFields := motionGraph["17"].(map[string]any)["inputs"].(map[string]any)
		motionFields["filename_prefix"], motionFields["save_metadata"] = fields["filename_prefix"], fields["save_metadata"]
		if !reflect.DeepEqual(graph, motionGraph) {
			t.Fatal("native H3 Motion differs from the exact ordinary graph at identical settings")
		}
		applyRTXVideoDefaults(schema, graph)
		if issues := validateComfyPrompt(schema, graph); len(issues) != 0 {
			for _, issue := range issues {
				t.Errorf("%s node %s %s: %s (%s)", name, issue.NodeID, issue.ClassType, issue.InputName, issue.Code)
			}
			t.FailNow()
		}
		body, err := json.Marshal(graph)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".json"), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMiniMaxExportComplexReference(t *testing.T) {
	dir := os.Getenv("MINIMAX_COMPLEX_REFERENCE_DIR")
	if dir == "" {
		t.Skip("explicit private GPU regression export only")
	}
	read := func(name string) []byte {
		t.Helper()
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	var source map[string]struct {
		Inputs map[string]json.RawMessage `json:"inputs"`
	}
	if err := json.Unmarshal(read("graph.json"), &source); err != nil {
		t.Fatal(err)
	}
	get := func(node, key string, dst any) {
		t.Helper()
		if err := json.Unmarshal(source[node].Inputs[key], dst); err != nil {
			t.Fatalf("selected reference graph lacks %s.%s", node, key)
		}
	}
	in := generationForm{
		VideoMode: miniMaxH3ReferenceMode, VideoSageAttention: true, VideoMatchReferenceDuration: true,
		Sampler: "euler", VideoScheduler: "simple", VideoShiftVideo: 11, VideoShiftAudio: 3,
		VideoDurationSeconds: 7, VideoOutputCRF: 19,
		Positive: "Use <Picture 1> only for the adult performer's appearance. Reproduce <Video 1> at 1:1 timing, framing and scale. Preserve the very close opening with the lower body filling the frame, keep the continuous rise into view and then reproduce the same gestures, hand positions and steps at the same time. Follow the reference camera exactly. No cut, jump, reframing or new gesture.",
	}
	get("1", "unet_name", &in.ReferenceModel)
	get("2", "clip_name", &in.TextEncoder)
	get("3", "vae_name", &in.VAE)
	get("4", "vae_name", &in.AudioVAE)
	get("7", "width", &in.Width)
	get("7", "height", &in.Height)
	get("7", "ref_image_size", &in.VideoReferenceSize)
	get("10", "noise_seed", &in.Seed)
	get("17", "length", &in.VideoReferenceOutputFrames)
	get("20", "video", &in.InputVideo)
	get("40", "image", &in.InputImage)
	info := decodeTestObjectInfo(t, string(read("product-schema.json")))
	schema := buildComfySchemaCatalog(info, time.Time{}, "installed ComfyUI schema")
	for _, name := range []string{"complex-turbo", "complex-hybrid", "complex-source", "complex-geometry", "complex-turbo-head", "complex-sage", "complex-sage-hybrid", "complex-sage-source", "complex-sage-geometry", "complex-sage-identity", "complex-sage-head"} {
		in.VideoTurbo = !strings.HasPrefix(name, "complex-sage")
		in.VideoSteps = 25
		if in.VideoTurbo {
			in.VideoSteps = 4
		}
		graph, err := buildMiniMaxH3Prompt(in)
		if err != nil {
			t.Fatal(err)
		}
		fields := graph["17"].(map[string]any)["inputs"].(map[string]any)
		fields["filename_prefix"], fields["save_metadata"] = "qa-h3-turbo-ab-464b1111/"+name, false
		headDetail := strings.HasSuffix(name, "-head")
		geometryOnly := strings.HasSuffix(name, "-geometry") || strings.HasSuffix(name, "-identity") || headDetail
		if strings.HasSuffix(name, "-hybrid") || geometryOnly {
			graph["76"] = miniMaxH3Node("LCDepthAnythingV2", map[string]any{
				"image": []any{"43", 0}, "model": "Depth Anything V2 Small (Apache-2.0)", "resolution": 518, "invert": false,
			})
			graph["39"] = miniMaxH3Node("ModelPatchLoader", map[string]any{"name": aiHubPoseControlWeights})
			graph["52"] = miniMaxH3Node("MiniMaxH3FunControlNetApply", map[string]any{
				"model": []any{"9", 0}, "model_patch": []any{"39", 0}, "vae": []any{"3", 0}, "control_video": []any{"76", 0},
				"strength": 1.0, "start_percent": 0.0, "end_percent": 1.0,
			})
			for _, id := range []string{"12", "13"} {
				graph[id].(map[string]any)["inputs"].(map[string]any)["model"] = []any{"52", 0}
			}
			if geometryOnly {
				conditioning := graph["7"].(map[string]any)["inputs"].(map[string]any)
				conditioning["ref_videos.ref_video_0"] = []any{"76", 0}
				conditioning["prompt"] = "Generate a color video of the adult performer from <Picture 1>. Preserve that performer's appearance, face and hair. <Video 1> is only a grayscale geometry guide and must not be visible in the output. Match its exact framing and continuous movement at their original timestamps: a very close view of the knees and feet, the hand moving onto the knee, then a smooth rise and the rest of the gestures. Preserve camera timing. Make a natural color scene, with no grayscale, cut or jump."
				if strings.HasSuffix(name, "-identity") || headDetail {
					graph["79"] = miniMaxH3Node("ImageCrop", map[string]any{"image": []any{"30", 0}, "x": 224, "y": 0, "width": 608, "height": 744})
					conditioning["ref_images.ref_image_1"] = []any{"79", 0}
					conditioning["prompt"] = "Generate a natural-color video featuring the adult character from <Picture 1>. <Picture 2> is a detail of the same character: match her facial features, straight dark hair with bangs, and the light pointed ears wherever they are in frame. The pictures supply appearance only: do not copy their pose, phone or framing. <Video 1> supplies only the grayscale geometry, framing and timestamp of every movement. Start with the close knees and feet framing, place the hand on the knee at the same time as in the guide, rise in one continuous movement, and carry all original steps and hand gestures through to the end. Follow the source camera, without adding a cut or jump. Do not interpret shapes in the depth guide as instructions about the character's look."
				}
				if headDetail {
					graph["80"] = miniMaxH3Node("CheckpointLoaderSimple", map[string]any{"ckpt_name": "sam3.1_multiplex_fp16.safetensors"})
					graph["81"] = miniMaxH3Node("CLIPTextEncode", map[string]any{"clip": []any{"80", 1}, "text": "person's head and hair"})
					graph["82"] = miniMaxH3Node("SAM3_Detect", map[string]any{
						"model": []any{"80", 0}, "image": []any{"43", 0}, "conditioning": []any{"81", 0},
						"threshold": .3, "refine_iterations": 0, "individual_masks": false,
					})
					graph["83"] = miniMaxH3Node("GrowMaskWithBlur", map[string]any{
						"mask": []any{"82", 0}, "expand": 20, "incremental_expandrate": 0,
						"tapered_corners": true, "flip_input": false, "blur_radius": 8, "lerp_alpha": 1.0, "decay_factor": 1, "fill_holes": false,
					})
					graph["84"] = miniMaxH3Node("ImageBlur", map[string]any{"image": []any{"76", 0}, "blur_radius": 31, "sigma": 10.0})
					graph["85"] = miniMaxH3Node("ImageBlur", map[string]any{"image": []any{"84", 0}, "blur_radius": 31, "sigma": 10.0})
					graph["86"] = miniMaxH3Node("ImageCompositeMasked", map[string]any{
						"destination": []any{"76", 0}, "source": []any{"85", 0}, "mask": []any{"83", 0}, "x": 0, "y": 0, "resize_source": false,
					})
					conditioning["ref_videos.ref_video_0"] = []any{"86", 0}
					graph["52"].(map[string]any)["inputs"].(map[string]any)["control_video"] = []any{"86", 0}
				}
			}
		}
		if strings.HasSuffix(name, "-source") {
			graph["73"] = miniMaxH3Node("ImageScale", map[string]any{
				"image": []any{"43", 0}, "width": in.Width, "height": in.Height, "upscale_method": "lanczos", "crop": "center",
			})
			graph["74"] = miniMaxH3Node("VAEEncode", map[string]any{"pixels": []any{"73", 0}, "vae": []any{"3", 0}})
			graph["75"] = miniMaxH3Node("LTXVSeparateAVLatent", map[string]any{"av_latent": []any{"7", 1}})
			graph["78"] = miniMaxH3Node("LTXVConcatAVLatent", map[string]any{"video_latent": []any{"74", 0}, "audio_latent": []any{"75", 1}})
			graph["14"].(map[string]any)["inputs"].(map[string]any)["latent_image"] = []any{"78", 0}
			graph["12"].(map[string]any)["inputs"].(map[string]any)["denoise"] = 0.45
		}
		if issues := validateComfyPrompt(schema, graph); len(issues) != 0 {
			for _, issue := range issues {
				t.Errorf("%s node %s %s: %s (%s)", name, issue.NodeID, issue.ClassType, issue.InputName, issue.Code)
			}
			t.FailNow()
		}
		body, err := json.Marshal(graph)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".json"), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMiniMaxRTXInterpolationParsesExistingForm(t *testing.T) {
	form := url.Values{"template_id": {"minimax-h3-video"}, "video_rife_enabled": {"true"}, "video_interpolation_engine": {"rtx"}}
	req := httptest.NewRequest("POST", "/generate/run", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	in, err := parseGenerationForm(req)
	if err != nil || !in.usesMiniMaxRTXInterpolation() || in.VideoRIFEMultiplier != 2 {
		t.Fatalf("failed to select RTX from the existing generation form: %#v, %v", in.VideoInterpolationEngine, err)
	}
}

func TestMiniMaxTurboDefaultsToTheSelectedBranch(t *testing.T) {
	for mode, want := range map[string]int{miniMaxH3FrameMode: 6, miniMaxH3ReferenceMode: 4} {
		form := url.Values{"template_id": {"minimax-h3-video"}, "video_mode": {mode}, "video_turbo": {"true"}, "positive_prompt": {"A paper boat."}}
		req := httptest.NewRequest("POST", "/generate/run", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		in, err := parseGenerationForm(req)
		if err != nil {
			t.Fatal(err)
		}
		if err := normalizeMiniMaxH3(&in); err != nil {
			t.Fatal(err)
		}
		if in.VideoSteps != want {
			t.Fatalf("mode %s: defaulted to %d steps, want %d", mode, in.VideoSteps, want)
		}
	}
}

func TestMiniMaxTurboAvailabilityRequiresTheSelectedBranch(t *testing.T) {
	const choices = `{"MiniMaxH3TurboLoRA":{"input":{"required":{"lora_name":[[%s]]}}},"MiniMaxH3TurboSampler":{}}`
	for _, mode := range []string{miniMaxH3FrameMode, miniMaxH3ReferenceMode} {
		name, err := json.Marshal(miniMaxH3ExternalTurboLora(mode))
		if err != nil {
			t.Fatal(err)
		}
		info := decodeTestObjectInfo(t, strings.Replace(choices, "%s", string(name), 1))
		for _, other := range []string{miniMaxH3FrameMode, miniMaxH3ReferenceMode} {
			if got := miniMaxH3ExternalTurboInstalled(info, other); got != (other == mode) {
				t.Fatalf("installed %s: mode %s got %v", mode, other, got)
			}
		}
		delete(info, "MiniMaxH3TurboSampler")
		if miniMaxH3ExternalTurboInstalled(info, mode) {
			t.Fatal("advertised Turbo without the installed sampler")
		}
	}
}
