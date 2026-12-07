package gateway

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"ai-access-gateway/internal/mediaprobe"
)

func TestMiniMaxH3ResolvedCanvasSurvivesPhotoSettings(t *testing.T) {
	var body bytes.Buffer
	if err := png.Encode(&body, image.NewGray(image.Rect(0, 0, 1216, 1616))); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(body.Bytes())
	}))
	defer server.Close()
	upstream, _ := url.Parse(server.URL)
	app := &App{cfg: Config{ComfyUIUpstream: upstream}}
	definitions, err := loadWorkflowDefinitions()
	if err != nil {
		t.Fatal(err)
	}
	definition, ok := findWorkflow(definitions, "minimax-h3-video")
	if !ok {
		t.Fatal("video workflow missing")
	}
	for _, mode := range []string{miniMaxH3FrameMode, miniMaxH3ReferenceMode} {
		for _, quality := range []int{360, 480, 720, 1080, 1440} {
			for _, aspect := range []string{"3:4", "16:9", "custom"} {
				t.Run(fmt.Sprintf("%s/%d/%s", mode, quality, aspect), func(t *testing.T) {
					input := generationForm{ModelName: "MiniMax/base.safetensors", ReferenceModel: "MiniMax/ref.safetensors",
						TextEncoder: "MiniMax/text.safetensors", VAE: "MiniMax/video.safetensors", AudioVAE: "MiniMax/audio.safetensors",
						Positive: "A ceramic vase on a table.", InputImage: "gateway/first.png", Width: 1216, Height: 1616,
						AspectRatio: aspect, OutputMegapixels: 1.9, DimensionMultiple: 16, VideoQuality: quality,
						VideoMode: mode, VideoDurationSeconds: 5, VideoSteps: 25, VideoUseSourceAspect: true, Steps: 25, CFG: 1, Denoise: 1,
						Sampler: "euler", Scheduler: "simple", Seed: 42}
					if err := definition.normalizeAndValidate(&input); err != nil {
						t.Fatal(err)
					}
					if err := app.resolveMiniMaxH3ReferenceDimensions(context.Background(), &input); err != nil {
						t.Fatal(err)
					}
					width, height := input.Width, input.Height
					prompt, err := definition.buildPrompt(input)
					if err != nil {
						t.Fatal(err)
					}
					conditioning := prompt["7"].(map[string]any)["inputs"].(map[string]any)
					if conditioning["width"] != width || conditioning["height"] != height {
						t.Fatalf("photo settings replaced video canvas: %vx%v, want %dx%d", conditioning["width"], conditioning["height"], width, height)
					}
					if width%32 != 0 || height%32 != 0 || min(width, height) != quality/32*32 {
						t.Fatal("invalid video canvas")
					}
					if mode == miniMaxH3FrameMode {
						resize := prompt["50"].(map[string]any)["inputs"].(map[string]any)
						if resize["custom_width"] != width || resize["custom_height"] != height {
							t.Fatal("frame and canvas differ")
						}
					}
				})
			}
		}
	}
}

func TestMiniMaxVideoAspectFormPreservesLegacyDefaultAndExplicitChoice(t *testing.T) {
	for _, workflow := range []string{"minimax-h3-video", aiHubWorkflowID} {
		for _, value := range []string{"", "true", "false"} {
			t.Run(workflow+"/"+value, func(t *testing.T) {
				form := url.Values{"template_id": {"minimax-h3-video"}, "generation_workflow": {workflow}, "video_aspect": {"16:9"}, "video_aspect_source": {"video"}, "video_quality": {"360"}}
				if value != "" {
					form.Set("video_use_source_aspect", value)
				}
				req := httptest.NewRequest(http.MethodPost, "/generate/run", strings.NewReader(form.Encode()))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				input, err := parseGenerationForm(req)
				if err != nil || input.VideoUseSourceAspect != (value != "false") || input.VideoAspect != "16:9" || input.VideoAspectSource != "video" || input.VideoQuality != 360 {
					t.Fatalf("aspect=%s, use photo=%t, err=%v", input.VideoAspect, input.VideoUseSourceAspect, err)
				}
			})
		}
	}
}

func TestMiniMaxCanvasSourceUsesAvailableReferences(t *testing.T) {
	photo, video := "gateway/photo.png", "gateway/video.mp4"
	for _, tc := range []struct {
		name, preset, mode, aiHubMode, photo, video, choice, want string
		manual                                                    bool
	}{
		{name: "photo first by default", mode: miniMaxH3ReferenceMode, photo: photo, video: video, want: "photo"},
		{name: "explicit video", mode: miniMaxH3ReferenceMode, photo: photo, video: video, choice: "video", want: "video"},
		{name: "video without photo", mode: miniMaxH3ReferenceMode, video: video, want: "video"},
		{name: "fallback to photo", mode: miniMaxH3ReferenceMode, photo: photo, choice: "video", want: "photo"},
		{name: "manual", mode: miniMaxH3ReferenceMode, video: video, choice: "video", manual: true},
		{name: "inactive video", mode: miniMaxH3FrameMode, photo: photo, video: video, choice: "video", want: "photo"},
		{name: "AIHUB carousel ignores video", preset: aiHubWorkflowID, mode: miniMaxH3ReferenceMode, aiHubMode: "carousel", photo: photo, video: video, choice: "video", want: "photo"},
		{name: "AIHUB video reference", preset: aiHubWorkflowID, mode: miniMaxH3ReferenceMode, aiHubMode: "video", video: video, want: "video"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := generationForm{PresetID: tc.preset, VideoMode: tc.mode, AIHubMode: tc.aiHubMode,
				InputImage: tc.photo, InputVideo: tc.video, VideoUseSourceAspect: !tc.manual, VideoAspectSource: tc.choice}
			if got := input.miniMaxCanvasSource(); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMiniMaxRotatedVideoCanvasForEveryPreset(t *testing.T) {
	rotation := -90
	display := videoReferenceDisplaySize(mediaprobe.Measurement{Width: 720, Height: 576, RotationDegrees: &rotation, SampleAspectRatio: "64:45"})
	if display != [2]int{576, 1024} {
		t.Fatalf("display size = %v, want 576x1024", display)
	}
	for _, tc := range []struct{ quality, width, height int }{
		{360, 352, 640}, {480, 480, 864}, {720, 704, 1280}, {1080, 1056, 1920}, {1440, 1440, 2560},
	} {
		for _, preset := range []string{"minimax-h3-video", aiHubWorkflowID} {
			in := generationForm{PresetID: preset, AIHubMode: "video", VideoMode: miniMaxH3ReferenceMode,
				VideoQuality: tc.quality, VideoUseSourceAspect: true, InputVideo: "gateway/rotated.mp4", videoReferenceDisplay: display}
			if err := (&App{}).resolveMiniMaxH3ReferenceDimensions(context.Background(), &in); err != nil || in.Width != tc.width || in.Height != tc.height {
				t.Fatalf("%s/%dp: %dx%d (%v), want %dx%d", preset, tc.quality, in.Width, in.Height, err, tc.width, tc.height)
			}
		}
	}
}

func TestAIHubCanvasLimitsUseResolvedReferenceDimensions(t *testing.T) {
	for _, tc := range []struct {
		quality int
		reject  bool
	}{{720, false}, {1440, true}} {
		in := aiHubTestInput(t)
		in.InputImage = ""
		in.Width, in.Height = 4096, 4096
		in.VideoQuality, in.VideoRTXEnabled, in.VideoRTXScale = tc.quality, true, 2
		in.videoReferenceDisplay = [2]int{1080, 1920}
		err := normalizeAIHubWithCanvas(&in, func() error {
			return (&App{}).resolveMiniMaxH3ReferenceDimensions(context.Background(), &in)
		})
		if tc.reject {
			if err == nil || !strings.Contains(err.Error(), "после апскейла") {
				t.Fatalf("%dp: expected final upscale size error, got %v", tc.quality, err)
			}
		} else if err != nil || in.Width != 704 || in.Height != 1280 {
			t.Fatalf("%dp: got %dx%d (%v), want 704x1280", tc.quality, in.Width, in.Height, err)
		}
	}
}

func TestMiniMaxH3GraphRejectsUnalignedCanvas(t *testing.T) {
	for _, size := range [][2]int{{1216, 1616}, {1616, 1216}, {0, 704}, {512, -32}} {
		if _, err := buildMiniMaxH3Prompt(generationForm{Width: size[0], Height: size[1], VAE: "video", AudioVAE: "audio", TextEncoder: "text"}); err == nil {
			t.Fatalf("invalid canvas accepted: %v", size)
		}
	}
}

func TestMiniMax720NativeSizeInVideoModesOnly(t *testing.T) {
	for _, tc := range []struct {
		preset, mode, aspect string
		w, h                 int
	}{
		{"minimax-h3-video", "", "9:16", 704, 1280},
		{"minimax-h3-video", "", "16:9", 1280, 704},
		{aiHubWorkflowID, "video", "9:16", 704, 1280},
		{aiHubWorkflowID, "photo", "16:9", 1280, 704},
		{aiHubMotionWorkflowID, "video", "9:16", 704, 1280},
		{aiHubWorkflowID, "carousel", "9:16", 384, 704},
	} {
		input := generationForm{PresetID: tc.preset, AIHubMode: tc.mode, VideoQuality: 720, VideoAspect: tc.aspect}
		if err := (&App{}).resolveMiniMaxH3ReferenceDimensions(context.Background(), &input); err != nil || input.Width != tc.w || input.Height != tc.h {
			t.Fatalf("%s/%s %s: got %dx%d (%v), want %dx%d", tc.preset, tc.mode, tc.aspect, input.Width, input.Height, err, tc.w, tc.h)
		}
	}
}
