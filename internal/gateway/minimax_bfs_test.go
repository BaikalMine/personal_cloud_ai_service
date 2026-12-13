package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestMiniMaxBFSGraph(t *testing.T) {
	for _, mode := range []string{miniMaxBFSCharacter, miniMaxBFSMotion} {
		for _, turbo := range []bool{false, true} {
			in := testMiniMaxPhotoMotion(t)
			in.TemplateID, in.VideoPhotoMotion, in.VideoBFSMode, in.VideoBFSTurbo = "minimax-h3-video", false, mode, turbo
			in.VideoRIFEEnabled, in.VideoInterpolationEngine, in.VideoRIFEMultiplier = true, "rtx", 2
			graph := testMiniMaxBFSGraph(t, in)
			fields := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
			if !reflect.DeepEqual(fields("13")["conditioning"], []any{"bfs_guide", 0}) || fields("7")["ref_videos.ref_video_0"] != nil ||
				fields("42")["frame_load_cap"] != 264 || fields("44")["length"] != 528 || fields("17")["frame_rate"] != 48 {
				t.Fatalf("invalid guide or timing for %v, turbo=%v", mode, turbo)
			}
			if fields("bfs_task")["lora_name"] != in.miniMaxBFSTaskLora() || graph["6"] != nil {
				t.Fatal("wrong task adapter or regular Turbo leaked")
			}
			if turbo {
				if graph["9"] != nil || fields("12")["steps"] != 8 || !reflect.DeepEqual(fields("bfs_task")["model"], []any{"bfs_dmd", 0}) {
					t.Fatal("expected the upstream eight-step BFS profile")
				}
			} else if graph["bfs_dmd"] != nil || fields("12")["steps"] != 25 || !reflect.DeepEqual(fields("9")["model"], []any{"bfs_task", 0}) {
				t.Fatal("expected ordinary Ref2VA with only the BFS task adapter")
			}
			if mode == miniMaxBFSCharacter {
				if graph["bfs_isolated"] != nil || !strings.HasPrefix(fields("7")["prompt"].(string), "body_swap:") ||
					!reflect.DeepEqual(fields("bfs_composite")["destination"], []any{"42", 0}) ||
					!reflect.DeepEqual(fields("46")["image"], []any{"bfs_post_frames", 0}) {
					t.Fatal("character mode must keep the original backdrop before interpolation")
				}
			} else if graph["bfs_composite"] != nil || !strings.HasPrefix(fields("7")["prompt"].(string), "motion_transfer:") ||
				!reflect.DeepEqual(fields("43")["images"], []any{"bfs_isolated", 0}) {
				t.Fatal("motion mode must not use the original backdrop")
			}
		}
	}
}

func testMiniMaxBFSGraph(t *testing.T, in generationForm) map[string]any {
	t.Helper()
	in.Steps, in.CFG, in.Denoise = 25, 1, 1
	definition := workflowDefinition{ID: "minimax-h3-video", Builder: "minimax_h3"}
	graph, err := definition.buildPrompt(in)
	if err != nil {
		t.Fatal(err)
	}
	return graph
}

func TestMiniMaxBFSExplicitOnly(t *testing.T) {
	in := testMiniMaxPhotoMotion(t)
	in.TemplateID, in.VideoPhotoMotion = "minimax-h3-video", false
	for _, mode := range []string{"", "off"} {
		in.VideoBFSMode, in.VideoBFSTurbo = mode, true
		if graph := testMiniMaxBFSGraph(t, in); graph["bfs_guide"] != nil || graph["bfs_task"] != nil {
			t.Fatal("standard MiniMax must not load BFS")
		}
	}
	in.VideoBFSMode = miniMaxBFSMotion
	for _, modify := range []func(*generationForm){
		func(in *generationForm) { in.PresetID = aiHubWorkflowID },
		func(in *generationForm) { in.VideoLongEnabled = true },
		func(in *generationForm) { in.VideoPhotoMotion = true },
		func(in *generationForm) { in.VideoIntegratedTurbo = true },
		func(in *generationForm) { in.InputImage = "" },
		func(in *generationForm) { in.InputVideo = "" },
		func(in *generationForm) { in.InputAudio = "audio.wav" },
		func(in *generationForm) { in.VideoReferenceOutputFrames = 361 },
		func(in *generationForm) { in.VideoBFSCanvas = "unexpected" },
	} {
		invalid := in
		modify(&invalid)
		if normalizeMiniMaxBFS(&invalid) == nil {
			t.Fatal("accepted an incompatible setting")
		}
	}
}

func TestMiniMaxBFSCanvasReachesGenerationGraph(t *testing.T) {
	for _, mode := range []string{miniMaxBFSCharacter, miniMaxBFSMotion} {
		for _, tc := range []struct {
			profile                string
			quality, width, height int
		}{
			{"", 720, 704, 1280},
			{miniMaxCanvasClassic, 720, 704, 1280},
			{miniMaxCanvasLongSide, 720, 384, 704},
			{miniMaxCanvasCurrent, 1080, 1056, 1920},
			{miniMaxCanvasClassic, 1080, 1088, 1920},
			{miniMaxCanvasLongSide, 1080, 608, 1056},
		} {
			in := testMiniMaxPhotoMotion(t)
			in.TemplateID, in.VideoPhotoMotion, in.VideoBFSMode = "minimax-h3-video", false, mode
			in.VideoBFSCanvas, in.VideoQuality = tc.profile, tc.quality
			in.VideoAspect, in.VideoUseSourceAspect = "9:16", false
			in.videoReferenceDisplay = [2]int{1440, 2560}
			in.Seed = 42
			if err := normalizeMiniMaxBFS(&in); err != nil {
				t.Fatal(err)
			}
			if err := (&App{}).resolveMiniMaxH3ReferenceDimensions(context.Background(), &in); err != nil {
				t.Fatal(err)
			}
			graph := testMiniMaxBFSGraph(t, in)
			fields := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
			if fields("7")["width"] != tc.width || fields("7")["height"] != tc.height ||
				fields("42")["custom_width"] != tc.width || fields("42")["custom_height"] != tc.height ||
				fields("10")["noise_seed"] != in.Seed || fields("12")["steps"] != 25 || graph["46"] != nil {
				t.Fatalf("%s/%s/%dp: expected %dx%d in the latent and guide, fixed seed and 25 steps without upscaling", mode, tc.profile, tc.quality, tc.width, tc.height)
			}
		}
	}
}

func TestMiniMaxBFSDoesNotEnlargeVideoReference(t *testing.T) {
	for _, mode := range []string{"off", miniMaxBFSMotion, miniMaxBFSCharacter} {
		t.Run(mode, func(t *testing.T) {
			in := testMiniMaxPhotoMotion(t)
			in.TemplateID, in.VideoPhotoMotion, in.VideoBFSMode = "minimax-h3-video", false, mode
			in.VideoAspect, in.VideoUseSourceAspect = "9:16", false
			in.videoReferenceDisplay = [2]int{352, 640}
			in.VideoQuality, in.VideoReferenceOutputFrames, in.Seed = 720, 154, 147790021871191
			if err := normalizeMiniMaxBFS(&in); err != nil {
				t.Fatal(err)
			}
			if err := (&App{}).resolveMiniMaxH3ReferenceDimensions(context.Background(), &in); err != nil {
				t.Fatal(err)
			}
			graph := testMiniMaxBFSGraph(t, in)
			fields := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
			if mode == "off" {
				if fields("7")["width"] != 704 || fields("7")["height"] != 1280 ||
					fields("42")["custom_width"] != 0 || fields("42")["custom_height"] != 0 {
					t.Fatal("ordinary Ref2VA changed its requested canvas or resized its reference")
				}
				return
			}
			if fields("42")["custom_width"] != 352 || fields("42")["custom_height"] != 640 ||
				fields("7")["width"] != 352 || fields("7")["height"] != 640 {
				t.Fatal("BFS loader and latent must both match the 352x640 source")
			}
			if fields("44")["length"] != 154 || fields("10")["noise_seed"] != in.Seed ||
				fields("12")["steps"] != 25 || graph["bfs_dmd"] != nil {
				t.Fatal("the source cap changed timing, the seed or the sampling profile")
			}
			if mode == miniMaxBFSMotion && (fields("bfs_gray")["width"] != 352 || fields("bfs_gray")["height"] != 640) {
				t.Fatal("motion matte must use the same source-limited size")
			}
		})
	}
}

func TestLimitMiniMaxBFSCanvas(t *testing.T) {
	for _, tc := range []struct {
		name   string
		canvas [2]int
		video  [2]int
		want   [2]int
	}{
		{"source smaller", [2]int{704, 1280}, [2]int{352, 640}, [2]int{352, 640}},
		{"source larger", [2]int{704, 1280}, [2]int{1080, 1920}, [2]int{704, 1280}},
		{"also align a non-multiple source", [2]int{704, 1280}, [2]int{371, 665}, [2]int{352, 640}},
		{"portrait on a landscape source", [2]int{704, 1280}, [2]int{1920, 1080}, [2]int{576, 1056}},
		{"invalid source", [2]int{704, 1280}, [2]int{23, 640}, [2]int{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, h, err := limitMiniMaxBFSCanvas(tc.canvas[0], tc.canvas[1], tc.video)
			if [2]int{w, h} != tc.want || (err != nil) != (tc.want == [2]int{}) {
				t.Fatalf("got %dx%d, %v; want %v", w, h, err, tc.want)
			}
		})
	}
}

func TestMiniMaxBFSCompactProfilesReachGuideAndLatent(t *testing.T) {
	for _, tc := range []struct {
		name, sizing string
		video        [2]int
		quality      int
		want         [2]int
	}{
		{"native full HD", miniMaxBFSCanvasNative, [2]int{1080, 1920}, 720, [2]int{320, 576}},
		{"planner full HD", miniMaxBFSCanvasPlanner, [2]int{1080, 1920}, 720, [2]int{416, 736}},
		{"native short source", miniMaxBFSCanvasNative, [2]int{352, 640}, 720, [2]int{288, 576}},
		{"planner does not enlarge short source", miniMaxBFSCanvasPlanner, [2]int{352, 640}, 720, [2]int{352, 640}},
		{"planner respects quality ceiling", miniMaxBFSCanvasPlanner, [2]int{1920, 1080}, 360, [2]int{608, 352}},
	} {
		for _, mode := range []string{miniMaxBFSCharacter, miniMaxBFSMotion} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				in := testMiniMaxPhotoMotion(t)
				in.TemplateID, in.VideoPhotoMotion, in.VideoBFSMode = "minimax-h3-video", false, mode
				in.VideoBFSCanvas, in.VideoQuality = tc.sizing, tc.quality
				in.VideoUseSourceAspect, in.VideoAspectSource, in.VideoSwapDimensions = true, "photo", true
				in.videoReferenceDisplay, in.VideoReferenceOutputFrames, in.Seed = tc.video, 360, 147790021871191
				if err := normalizeMiniMaxBFS(&in); err != nil {
					t.Fatal(err)
				}
				if in.miniMaxCanvasSource() != "video" || in.VideoSwapDimensions {
					t.Fatal("compact profile must keep video proportions instead of photo or swap settings")
				}
				if err := (&App{}).resolveMiniMaxH3ReferenceDimensions(context.Background(), &in); err != nil {
					t.Fatal(err)
				}
				graph := testMiniMaxBFSGraph(t, in)
				fields := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
				if fields("7")["width"] != tc.want[0] || fields("7")["height"] != tc.want[1] ||
					fields("42")["custom_width"] != tc.want[0] || fields("42")["custom_height"] != tc.want[1] {
					t.Fatalf("expected %v; got latent %vx%v, guide %vx%v", tc.want, fields("7")["width"], fields("7")["height"],
						fields("42")["custom_width"], fields("42")["custom_height"])
				}
				if fields("44")["length"] != 360 || fields("10")["noise_seed"] != in.Seed ||
					fields("12")["steps"] != 25 || fields("bfs_task")["lora_name"] != in.miniMaxBFSTaskLora() || graph["bfs_dmd"] != nil {
					t.Fatal("size profile must not change duration, seed, steps or LoRA")
				}
			})
		}
	}
}

func TestMiniMaxBFSSavedSettings(t *testing.T) {
	form := url.Values{"video_bfs_mode": {miniMaxBFSCharacter}, "video_bfs_turbo": {"true"}, "video_bfs_canvas": {miniMaxCanvasClassic}}
	req := httptest.NewRequest(http.MethodPost, "/generate/run", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	in, err := parseGenerationForm(req)
	if err != nil || in.VideoBFSCanvas != miniMaxCanvasClassic {
		t.Fatalf("parsed canvas = %q (%v)", in.VideoBFSCanvas, err)
	}
	in.VideoBFSMode = "off"
	if err := normalizeMiniMaxBFS(&in); err != nil || in.VideoBFSCanvas != miniMaxCanvasCurrent {
		t.Fatalf("ordinary MiniMax inherited canvas %q (%v)", in.VideoBFSCanvas, err)
	}
	check := func(settings map[string]string) {
		t.Helper()
		if settings["video_bfs_mode"] != miniMaxBFSCharacter || settings["video_bfs_turbo"] != "true" ||
			settings["video_bfs_canvas"] != miniMaxCanvasClassic {
			t.Fatal("BFS task, speed or canvas was lost from saved settings")
		}
	}
	check(generationRecipeValues(form, 42))
	form.Set("draft_video_workspaces", `{"minimax-h3-video":{"video_bfs_mode":"character","video_bfs_turbo":"true","video_bfs_canvas":"classic"}}`)
	draft, err := generationDraftValues(form)
	if err != nil {
		t.Fatal(err)
	}
	check(draft)
	var workspaces map[string]map[string]string
	if err := json.Unmarshal([]byte(draft["draft_video_workspaces"]), &workspaces); err != nil {
		t.Fatal(err)
	}
	check(workspaces["minimax-h3-video"])
}

func TestMiniMaxBFSLiveSchema(t *testing.T) {
	file := os.Getenv("MINIMAX_BFS_SCHEMA")
	if file == "" {
		t.Skip("set MINIMAX_BFS_SCHEMA to a captured ComfyUI object info")
	}
	body, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var info map[string]comfyNodeInfo
	if err := json.Unmarshal(body, &info); err != nil {
		t.Fatal(err)
	}
	if miniMaxBFSAvailable(info, miniMaxBFSMotion, false) && os.Getenv("MINIMAX_BFS_EXPECT_MISSING") == "1" {
		t.Fatal("BFS should not appear with the production weights snapshot")
	}
	// Add only the pinned names; all node ports and other choices use the captured schema.
	options, err := json.Marshal([]any{[]string{miniMaxBFSCharacterLora, miniMaxBFSMotionLora, miniMaxBFSTurboLora}})
	if err != nil {
		t.Fatal(err)
	}
	info["LoraLoaderModelOnly"].Input.Required["lora_name"] = options
	schema := buildComfySchemaCatalog(info, time.Now(), "bfs")
	for _, mode := range []string{miniMaxBFSCharacter, miniMaxBFSMotion} {
		for _, turbo := range []bool{false, true} {
			if !miniMaxBFSAvailable(info, mode, turbo) {
				t.Fatalf("BFS dependencies not recognized: %s turbo=%v", mode, turbo)
			}
			in := testMiniMaxPhotoMotion(t)
			in.TemplateID, in.VideoPhotoMotion, in.VideoBFSMode, in.VideoBFSTurbo = "minimax-h3-video", false, mode, turbo
			for _, name := range []*string{&in.TextEncoder, &in.VAE, &in.AudioVAE} {
				*name = strings.ReplaceAll(*name, "/", "\\")
			}
			in.VideoRIFEEnabled, in.VideoInterpolationEngine, in.VideoRIFEMultiplier = true, "rtx", 2
			graph := testMiniMaxBFSGraph(t, in)
			applyRTXVideoDefaults(schema, graph)
			if issues := validateComfyPrompt(schema, graph); len(issues) > 0 {
				t.Fatalf("%s turbo=%v: %+v", mode, turbo, issues)
			}
		}
	}
}
