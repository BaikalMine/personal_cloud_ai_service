package gateway

import (
	"net/url"
	"testing"

	contentcrypto "ai-access-gateway/internal/content"
)

func TestMiniMaxH3V12BatchPayloadRetainsChosenOptions(t *testing.T) {
	for _, postprocessor := range []string{"video_v12_post", "video_v12_detailer"} {
		t.Run(postprocessor, func(t *testing.T) { testMiniMaxH3V12BatchPayloadRetainsChosenOptions(t, postprocessor) })
	}
}

func testMiniMaxH3V12BatchPayloadRetainsChosenOptions(t *testing.T, postprocessor string) {
	t.Helper()
	ctx := t.Context()
	options := map[string]string{
		postprocessor: "true", "video_v12_face": "true",
		"video_v12_audio_sync": "true", "video_v12_audio_start": "2.4", "video_v12_audio_short": "loop",
		"video_v12_refmod_1": "gateway-shared/one.safetensors", "video_v12_refmod_2": "gateway-shared/two.safetensors",
		"video_v12_ref_use_1": "pictures", "video_v12_ref_use_2": "voice",
		"video_v12_ref_strength_1": "0.85", "video_v12_ref_strength_2": "0.6",
	}
	if postprocessor == "video_v12_detailer" {
		options["video_v12_detailer_quality"] = "1440"
	}
	form := url.Values{
		"template_id": {"minimax-h3-video"}, "generation_workflow": {"minimax-h3-video"},
		"video_mode": {"frames"}, "video_duration_seconds": {"5"}, "video_resolution": {"480p"},
		"positive_prompt": {"A glass vase turns slowly."},
		"input_image":     {"gateway/fixture/first.png"}, "input_audio": {"gateway/fixture/track.ogg"},
		"video_v12_unknown": {"true"},
	}
	for key, value := range options {
		form.Set(key, value)
	}
	cipher, err := contentcrypto.NewCipher("minimax-v12-batch-fixture")
	if err != nil {
		t.Fatal(err)
	}
	app := &App{contentCipher: cipher}
	initial, err := parseGenerationValues(ctx, form)
	if err != nil {
		t.Fatal(err)
	}
	if err := normalizeMiniMaxH3(&initial); err != nil {
		t.Fatalf("initial preflight rejected the fixture: %v", err)
	}
	encoded, err := app.generationJobPayloadCipher(initial, form)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := app.decodeGenerationSavedPayload(encoded)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := parseGenerationValues(ctx, generationJobFormValues(decoded.Values))
	if err != nil {
		t.Fatal(err)
	}
	if err := normalizeMiniMaxH3(&restored); err != nil {
		t.Fatalf("queued preflight rejected the same request: %v", err)
	}
	if restored.InputAudio != initial.InputAudio || restored.InputImage != initial.InputImage {
		t.Fatal("job lost its media references")
	}

	draft, err := generationDraftValues(form)
	if err != nil {
		t.Fatal(err)
	}
	recipe := generationRecipeValues(form, 10)
	for key, value := range options {
		if decoded.Values[key] != value || draft[key] != value || recipe[key] != value {
			t.Errorf("%s was not retained in job, draft and recipe", key)
		}
	}
	for _, field := range []string{"input_audio", "input_image", "video_v12_unknown"} {
		if recipe[field] != "" || draft[field] != "" {
			t.Errorf("%s leaked into saved settings", field)
		}
	}
	if _, exists := decoded.Values["video_v12_unknown"]; exists {
		t.Error("job accepted an unknown V12 field")
	}
}
