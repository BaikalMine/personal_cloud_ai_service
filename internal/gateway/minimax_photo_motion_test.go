package gateway

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func testMiniMaxPhotoMotion(t *testing.T) generationForm {
	t.Helper()
	in := aiHubTestInput(t)
	in.PresetID, in.ModelName, in.ReferenceModel = "minimax-h3-video", miniMaxH3ReferenceWeights, miniMaxH3ReferenceWeights
	in.VideoMode, in.VideoSageAttention, in.VideoPhotoMotion = miniMaxH3ReferenceMode, true, true
	in.VideoSteps, in.VideoDurationSeconds, in.VideoReferenceOutputFrames = 25, 11, 264
	in.VideoQuality, in.Width, in.Height = 720, 704, 1280
	in.VideoReferenceAudio = true
	in.Positive = "A red toy car travels across the tabletop from Picture 1. Omit the bottle."
	return in
}

func TestMiniMaxPhotoMotionOptionalParts(t *testing.T) {
	for _, tc := range []struct {
		name       string
		parts, rtx bool
		wantFrames int
		wantLoop   bool
	}{
		{"single", false, true, 264, false},
		{"parts", true, false, 264, true},
		{"parts-rtx", true, true, 264, true},
		{"short", true, false, 120, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := testMiniMaxPhotoMotion(t)
			in.VideoPhotoMotionParts = tc.parts
			in.VideoReferenceOutputFrames = tc.wantFrames
			in.VideoRIFEEnabled, in.VideoInterpolationEngine, in.VideoRIFEMultiplier = tc.rtx, "rtx", 2
			if err := normalizeMiniMaxH3(&in); err != nil {
				t.Fatal(err)
			}
			if !in.VideoMatchReferenceDuration || in.VideoReferenceAudio {
				t.Fatal("video should supply only movement and duration")
			}
			g, err := buildMiniMaxPhotoMotionPrompt(in)
			if err != nil {
				t.Fatal(err)
			}
			fields := func(id string) map[string]any { return g[id].(map[string]any)["inputs"].(map[string]any) }
			if fields("42")["frame_load_cap"] != tc.wantFrames || fields("42")["skip_first_frames"] != 0 ||
				fields("photo_motion_gray")["width"] != 352 || fields("photo_motion_gray")["height"] != 640 {
				t.Fatal("motion guide does not use the complete time window or expected canvas")
			}
			if tc.wantLoop {
				attachGenerationOutputPrefixes(g, strings.Repeat("a", 32))
				f := fields(miniMaxPhotoMotionLoopID)
				if f["chain_id"] != "gateway-photo-motion-"+strings.Repeat("a", 32) ||
					f["render_window_frames"] != 124 || f["context_frames"] != 22 || f["steps"] != 25 ||
					f["total_duration_seconds"] != 11.0 || !reflect.DeepEqual(f["model"], []any{"5", 0}) ||
					!reflect.DeepEqual(f["source_motion"], []any{"photo_motion_windows", 0}) {
					t.Fatalf("unexpected segment contract: %+v", f)
				}
				if g["7"] != nil || f["ref_videos.ref_video_0"] != nil || !strings.Contains(f["global_prompt"].(string), "Omit the bottle.") {
					t.Fatal("raw video or stale prompt replaced the prepared guidance")
				}
				if tc.rtx {
					if fields("44")["length"] != 528 || fields("photo_motion_final_frame")["batch_index"] != 263 ||
						!reflect.DeepEqual(fields(miniMaxPhotoMotionExportID)["audio"], []any{"45", 0}) {
						t.Fatal("final RTX export did not preserve the duration or soundtrack")
					}
				} else if g[miniMaxPhotoMotionExportID] != nil {
					t.Fatal("base clip was exported twice")
				}
			} else if g[miniMaxPhotoMotionLoopID] != nil || !reflect.DeepEqual(fields("43")["images"], []any{"photo_motion_isolated", 0}) {
				t.Fatal("one-pass rendering did not use the isolated guide")
			}
		})
	}
}

func TestMiniMaxPhotoMotionGuardsAndOutput(t *testing.T) {
	in := testMiniMaxPhotoMotion(t)
	in.VideoPhotoMotionParts, in.VideoPhotoMotion = true, false
	if err := normalizeMiniMaxPhotoMotion(&in); err != nil || in.VideoPhotoMotionParts || in.VideoMatchReferenceDuration {
		t.Fatal("split leaked into the ordinary graph")
	}
	in.VideoPhotoMotion, in.InputVideo = true, ""
	if normalizeMiniMaxPhotoMotion(&in) == nil {
		t.Fatal("a reference video is required")
	}
	long := testMiniMaxPhotoMotion(t)
	long.VideoDurationSeconds, long.VideoReferenceOutputFrames = 30, 720
	if err := normalizeMiniMaxPhotoMotion(&long); err == nil {
		t.Fatal("single-pass limit was ignored")
	}
	long.VideoPhotoMotionParts = true
	if err := normalizeMiniMaxH3(&long); err != nil {
		t.Fatal(err)
	}
	g, err := buildMiniMaxPhotoMotionPrompt(long)
	if err != nil || g[miniMaxPhotoMotionLoopID].(map[string]any)["inputs"].(map[string]any)["total_duration_seconds"] != 30.0 {
		t.Fatalf("30-second segmented video not compiled: %v", err)
	}
	raw := map[string]json.RawMessage{
		miniMaxPhotoMotionLoopID:   json.RawMessage(`{"images":[{"filename":"intermediate.mp4"}]}`),
		miniMaxPhotoMotionExportID: json.RawMessage(`{"gifs":[{"filename":"final.mp4"}]}`),
	}
	out, err := parseGenerationOutputs(raw)
	if err != nil || len(out) != 1 || out[0].Filename != "final.mp4" {
		t.Fatalf("wrong final outputs: %+v, %v", out, err)
	}
}

func TestMiniMaxPhotoMotionLiveSchema(t *testing.T) {
	file := os.Getenv("MINIMAX_PHOTO_MOTION_SCHEMA")
	if file == "" {
		t.Skip("set MINIMAX_PHOTO_MOTION_SCHEMA to the live ComfyUI object info")
	}
	body, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var info map[string]comfyNodeInfo
	if err := json.Unmarshal(body, &info); err != nil {
		t.Fatal(err)
	}
	schema := buildComfySchemaCatalog(info, time.Now(), "photo-motion")
	for _, split := range []bool{false, true} {
		in := testMiniMaxPhotoMotion(t)
		in.VideoPhotoMotionParts = split
		for _, name := range []*string{&in.TextEncoder, &in.VAE, &in.AudioVAE} {
			*name = strings.ReplaceAll(*name, "/", "\\")
		}
		in.VideoRIFEEnabled, in.VideoInterpolationEngine, in.VideoRIFEMultiplier = true, "rtx", 2
		if recipe := os.Getenv("MINIMAX_PHOTO_MOTION_RECIPE"); recipe != "" {
			buf, err := os.ReadFile(recipe)
			if err != nil {
				t.Fatal(err)
			}
			if err = json.Unmarshal(buf, &in); err != nil {
				t.Fatal(err)
			}
		}
		if err := normalizeMiniMaxH3(&in); err != nil {
			t.Fatal(err)
		}
		g, err := buildMiniMaxPhotoMotionPrompt(in)
		if err != nil {
			t.Fatal(err)
		}
		applyRTXVideoDefaults(schema, g)
		if issues := validateComfyPrompt(schema, g); len(issues) > 0 {
			t.Fatalf("split=%v: %+v", split, issues)
		}
		if dir := os.Getenv("MINIMAX_PHOTO_MOTION_EXPORT"); dir != "" {
			name := "single.json"
			if split {
				name = "parts.json"
			}
			buf, err := json.Marshal(g)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dir, name), buf, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
