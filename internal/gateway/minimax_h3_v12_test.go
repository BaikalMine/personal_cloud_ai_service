package gateway

import (
	"errors"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestMiniMaxH3V12PostStreamsTheFinalVideo(t *testing.T) {
	for _, mode := range []string{miniMaxH3FrameMode, miniMaxH3ReferenceMode} {
		t.Run(mode, func(t *testing.T) {
			in := aiHubTestInput(t)
			in.TemplateID, in.PresetID = "minimax-h3-video", "minimax-h3-video"
			in.VideoMode, in.ReferenceModel = mode, "ref.safetensors"
			in.Width, in.Height, in.VideoDurationSeconds = 704, 864, 11
			in.VideoRIFEEnabled, in.VideoRTXEnabled, in.VideoSharpenEnabled = true, false, false
			in.VideoInterpolationEngine, in.VideoRIFEMultiplier = "rtx", 2
			in.VideoV12Post = true
			graph, err := buildMiniMaxH3Prompt(in)
			if err != nil {
				t.Fatal(err)
			}
			fields := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
			for id, class := range map[string]string{"45": "TrimAudioDuration", "22": "RTXVideoFrameGeneration", "44": "ImageFromBatch", "120": "LCRelayVSRUpscale", "17": "LCSaveVideo"} {
				if got := graph[id].(map[string]any)["class_type"]; got != class {
					t.Fatalf("node %s = %s, want %s", id, got, class)
				}
			}
			if fields("45")["duration"] != 11.0 || fields("44")["length"] != 528 || fields("120")["upscale"] != "2x" ||
				!reflect.DeepEqual(fields("120")["image"], []any{"44", 0}) {
				t.Fatal("candidate lost V12 timing or scale")
			}
			save := fields("17")
			if save["images"] != nil || !reflect.DeepEqual(save["relay"], []any{"120", 1}) ||
				save["frame_rate"] != 48 || !reflect.DeepEqual(save["audio"], []any{"45", 0}) ||
				save["format"] != "video/h264-mp4" || save["civitai_lookup"] != false {
				t.Fatalf("invalid streaming save: %v", save)
			}

			in.VideoV12Post = false
			legacy, err := buildMiniMaxH3Prompt(in)
			if err != nil {
				t.Fatal(err)
			}
			if legacy["120"] != nil || legacy["17"].(map[string]any)["class_type"] != "VHS_VideoCombine" {
				t.Fatal("legacy video path changed")
			}
		})
	}
}

func TestMiniMaxH3V12PostRejectsConflictsAndOversizedClips(t *testing.T) {
	base := generationForm{Width: 704, Height: 864, VideoDurationSeconds: 11, VideoV12Post: true}
	for name, modify := range map[string]func(*generationForm){
		"AIHUB":   func(in *generationForm) { in.PresetID = aiHubWorkflowID },
		"long":    func(in *generationForm) { in.VideoLongEnabled = true },
		"RTX":     func(in *generationForm) { in.VideoRTXEnabled = true },
		"sharpen": func(in *generationForm) { in.VideoSharpenEnabled = true },
		"budget": func(in *generationForm) {
			in.Width, in.Height, in.VideoRIFEEnabled, in.VideoRIFEMultiplier = 1280, 768, true, 2
		},
	} {
		t.Run(name, func(t *testing.T) {
			in := base
			modify(&in)
			if err := validateMiniMaxV12Post(in); err == nil {
				t.Fatal("expected an incompatible configuration")
			}
		})
	}
}

func TestMiniMaxH3V12Relay720pShowsTheActualLimit(t *testing.T) {
	for _, tt := range []struct {
		name        string
		seconds     int
		multiplier  int
		engine      string
		wantMessage string
	}{
		{name: "native last allowed", seconds: 16},
		{name: "native too long", seconds: 17, wantMessage: "704×1280 и 24 кадр/с доступно до 16 с"},
		{name: "RIFE last allowed", seconds: 8, multiplier: 2},
		{name: "RIFE too long", seconds: 9, multiplier: 2, wantMessage: "704×1280 и 48 кадр/с доступно до 8 с"},
		{name: "RTX interpolation last allowed", seconds: 8, multiplier: 2, engine: "rtx"},
		{name: "RTX interpolation too long", seconds: 9, multiplier: 2, engine: "rtx", wantMessage: "704×1280 и 48 кадр/с доступно до 8 с"},
		{name: "four times interpolation", seconds: 5, multiplier: 4, wantMessage: "704×1280 и 96 кадр/с даже 5 секунд"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in := generationForm{Width: 704, Height: 1280, VideoDurationSeconds: tt.seconds, VideoV12Post: true,
				VideoRIFEEnabled: tt.multiplier > 0, VideoRIFEMultiplier: tt.multiplier, VideoInterpolationEngine: tt.engine}
			err := validateMiniMaxV12Post(in)
			if tt.wantMessage == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var limit miniMaxV12RelayLimitError
			if !errors.As(err, &limit) || !strings.Contains(limit.Error(), tt.wantMessage) {
				t.Fatalf("expected targeted RelayVSR limit %q, got %v", tt.wantMessage, err)
			}
		})
	}
}

func TestMiniMaxH3V12RelayCountsAlignedFramesUnlessGraphTrims(t *testing.T) {
	in := generationForm{Width: 640, Height: 1376, VideoDurationSeconds: 17, VideoV12Post: true}
	if err := validateMiniMaxV12Post(in); err == nil || !strings.Contains(err.Error(), "до 16 с") {
		t.Fatalf("413 aligned frames must not enter the 408-frame budget: %v", err)
	}
	in.VideoMatchReferenceDuration, in.VideoReferenceOutputFrames = true, 408
	if err := validateMiniMaxV12Post(in); err != nil {
		t.Fatalf("408 trimmed frames must fit: %v", err)
	}
	in.VideoMatchReferenceDuration = false
	in.Height, in.VideoDurationSeconds = 992, 25
	if err := validateMiniMaxV12Post(in); err == nil || !strings.Contains(err.Error(), "до 24 с") {
		t.Fatalf("the 567-frame budget can fit a clip of 566 aligned frames: %v", err)
	}
	in.Width, in.Height = 2048, 1536
	if err := validateMiniMaxV12Post(in); err == nil || !strings.Contains(err.Error(), "4096×3072") {
		t.Fatalf("single-frame limits must explain the output dimensions: %v", err)
	}
}

func TestMiniMaxH3V12RelayProtectionUsesOnlyAdvertisedInputs(t *testing.T) {
	graph := addMiniMaxV12Post(map[string]any{}, generationForm{}, "15", []any{"16", 0}, 24)
	fields := graph["120"].(map[string]any)["inputs"].(map[string]any)
	applyMiniMaxV12RelayProtection(comfySchemaCatalog{}, graph)
	if _, exists := fields["detect_faces"]; exists {
		t.Fatal("sent new fields to old RelayVSR")
	}
	catalog := comfySchemaCatalog{Nodes: map[string]comfyNodeSchema{
		"LCRelayVSRUpscale": {Optional: map[string]comfyInputSchema{"detect_faces": {}, "mask_protect_strength": {}}},
	}}
	applyMiniMaxV12RelayProtection(catalog, graph)
	if fields["detect_faces"] != true || fields["mask_protect_strength"] != 0.5 {
		t.Fatal("did not preserve V12 face protection")
	}
}

func TestMiniMaxH3V12BuildsBothRefModsAudioSyncAndFacePass(t *testing.T) {
	in := aiHubTestInput(t)
	in.TemplateID, in.PresetID, in.VideoMode = "minimax-h3-video", "minimax-h3-video", miniMaxH3FrameMode
	in.Width, in.Height, in.VideoDurationSeconds = 512, 768, 5
	in.VideoV12AudioSync, in.VideoV12Face, in.VideoV12Post = true, true, true
	in.VideoRIFEEnabled, in.VideoRTXEnabled, in.VideoSharpenEnabled, in.VideoClearVRAM = false, false, false, true
	in.InputImage, in.InputAudio = "first.png", "track.wav"
	in.VideoV12AudioShort, in.VideoV12AudioStart = "loop", 0.3
	in.VideoV12RefMod1, in.VideoV12RefUse1, in.VideoV12RefStrength1 = "gateway-shared/one.safetensors", "pictures", 0.8
	in.VideoV12RefMod2, in.VideoV12RefUse2, in.VideoV12RefStrength2 = "gateway-shared/two.safetensors", "voice", 1
	graph, err := buildMiniMaxH3Prompt(in)
	if err != nil {
		t.Fatal(err)
	}
	fields := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
	for _, edge := range []struct {
		node, field, parent string
		slot                int
	}{
		{"122", "conditioning", "7", 0}, {"124", "conditioning", "122", 0}, {"126", "positive", "124", 0},
		{"13", "conditioning", "126", 3}, {"18", "any", "126", 0}, {"127", "audio", "126", 1},
		{"44", "image", "127", 0}, {"45", "audio", "126", 1}, {"17", "audio", "45", 0},
		{"120", "image", "44", 0}, {"17", "relay", "120", 1},
	} {
		if !reflect.DeepEqual(fields(edge.node)[edge.field], []any{edge.parent, edge.slot}) {
			t.Errorf("%s.%s not connected to %s:%d", edge.node, edge.field, edge.parent, edge.slot)
		}
	}
	if graph["16"] != nil || fields("44")["length"] != 120 || fields("45")["duration"] != 5.0 ||
		fields("126")["when_short"] != "loop" || fields("123")["use"] != "voice" {
		t.Fatal("V12 lost recorded soundtrack, timebase, or RefMod slot options")
	}

	in.VideoMode, in.ReferenceModel, in.InputAudio = miniMaxH3ReferenceMode, "refs.safetensors", ""
	in.VideoV12AudioSync, in.VideoV12Face = false, false
	graph, err = buildMiniMaxH3Prompt(in)
	if err != nil || !reflect.DeepEqual(fields("13")["conditioning"], []any{"124", 0}) || graph["126"] != nil || graph["127"] != nil {
		t.Fatalf("REF2VA should accept RefMods without frame-only nodes: %v", err)
	}
}

func TestMiniMaxH3V12ChoicesAndSubmittedValues(t *testing.T) {
	snapshot := comfyObjectInfoSnapshot{Info: loadObjectInfoFixture(t, "minimax-h3-v12.json").Nodes, Source: comfyObjectInfoLive}
	catalog := generationModelCatalog{Online: true, ObjectInfo: snapshot}
	if got := miniMaxV12RefModChoices(catalog, false); !reflect.DeepEqual(got, []string{"gateway-shared/example.safetensors"}) {
		t.Fatalf("shared RefMod choices = %v", got)
	}
	if got := miniMaxV12RefModChoices(catalog, true); len(got) != 2 {
		t.Fatalf("admin RefMod choices = %v", got)
	}
	input := generationForm{VideoV12RefMod2: "private/example.safetensors"}
	if validateMiniMaxV12Availability(input, catalog, false) == nil || validateMiniMaxV12Availability(input, catalog, true) != nil {
		t.Fatal("RefMod selections were not scoped")
	}
	for _, invalid := range []string{"", "../secret.safetensors", "gateway-shared/../other.safetensors", "C:/file.safetensors", "file.pt"} {
		if miniMaxV12RefModName(invalid) {
			t.Errorf("unsafe RefMod name accepted: %s", invalid)
		}
	}
	request := httptest.NewRequest("POST", "/", nil)
	request.Form = url.Values{"template_id": {"minimax-h3-video"}, "video_v12_audio_sync": {"true"},
		"video_v12_audio_start": {"2.4"}, "video_v12_audio_short": {"loop"}, "video_v12_face": {"true"},
		"video_v12_refmod_2": {"gateway-shared/example.safetensors"}, "video_v12_ref_use_2": {"pictures"}, "video_v12_ref_strength_2": {"0.85"}}
	parsed, err := parseGenerationForm(request)
	if err != nil || !parsed.VideoV12AudioSync || !parsed.VideoV12Face || parsed.VideoV12AudioStart != 2.4 ||
		parsed.VideoV12RefUse2 != "pictures" || parsed.VideoV12RefStrength2 != 0.85 {
		t.Fatalf("V12 form did not survive parsing: %v", err)
	}
}
