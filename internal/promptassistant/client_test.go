package promptassistant

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestEnhanceUsesDedicatedVisionModelForAttachedReferences(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" || r.Method != http.MethodPost {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		var body chatRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Model != "test:vision" || body.Stream || body.Think || body.KeepAlive != "30s" || body.Format != "json" || len(body.Messages) != 2 {
			t.Fatalf("unexpected body: %#v", body)
		}
		if len(body.Messages[1].Images) != 2 {
			t.Fatalf("attached references were not sent to vision model: %#v", body.Messages[1])
		}
		if !strings.Contains(body.Messages[0].Content, "image editing") || !strings.Contains(body.Messages[0].Content, "image 1: the base scene") || !strings.Contains(body.Messages[0].Content, "image 2: the person") || body.Messages[1].Content != "change the jacket" {
			t.Fatalf("wrong prompt-assistant context: %#v", body.Messages)
		}
		writeAssistantResponse(t, w, `{"prompt":"Keep the same person in a red jacket.","references":[{"id":"Picture 1","summary":"A street portrait with a woman in a dark jacket.","use":"Preserve the base scene and composition."},{"id":"Picture 2","summary":"A woman with long blonde hair and pale skin.","use":"Preserve the person's identity."}]}`)
	}))
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(base, "test:e4b").WithVisionModel("test:vision", 75*time.Second, "30s")
	result, err := client.EnhanceResult(context.Background(), ModeImageToImage, ProfileFluxEdit, "change the jacket", []ImageReference{
		{Number: 1, Role: ImageReferenceBaseScene, Image: []byte("one"), MIMEType: "image/png"},
		{Number: 2, Role: ImageReferenceIdentity, Image: []byte("two"), MIMEType: "image/jpeg"},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Prompt != "Keep the same person in a red jacket." || result.Model != "test:vision" || result.Policy.Timeout != 75*time.Second {
		t.Fatalf("result = %+v", result)
	}
}

func TestEnhanceRejectsEmptyPrompt(t *testing.T) {
	client := NewClient(nil, "test:e4b")
	if _, err := client.Enhance(context.Background(), ModeTextToImage, ProfileWorkflowDefault, " ", nil, false); err == nil {
		t.Fatal("expected empty prompt error")
	}
}

func TestCharacterDatasetAssistantBuildsSharedDirectionWithoutImages(t *testing.T) {
	if ValidProfile(ModeTextToImage, ProfileCharacterDataset) {
		t.Fatal("dataset profile is only valid for identity edit")
	}
	base, _ := url.Parse("http://localhost:11434")
	client := NewClient(base, "fixture:text").WithVisionModel("fixture:vision", time.Minute, "30s")
	prepared, err := client.PrepareEnhancementWithEditContext(ModeImageToImage, ProfileCharacterDataset, " ", nil, VideoContext{}, EditContext{
		DatasetScenes: []string{"Front portrait in soft window light.", "Wide shot outdoors on a cloudy day."},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	var body chatRequest
	if err := json.Unmarshal(prepared.Body, &body); err != nil {
		t.Fatal(err)
	}
	if body.Model != "fixture:text" || len(body.Messages) != 2 || len(body.Messages[1].Images) != 0 || !strings.Contains(body.Messages[1].Content, "neutral shared finishing direction") {
		t.Fatalf("unexpected dataset transport: %+v", body)
	}
	for _, text := range []string{"not a complete image prompt", "Do not use Picture tags", "Front portrait in soft window light", "Wide shot outdoors", "empty references array"} {
		if !strings.Contains(body.Messages[0].Content, text) {
			t.Errorf("missing dataset instruction: %q", text)
		}
	}
}

func TestCharacterDatasetSceneAssistantSeparatesSceneAndRequestedChange(t *testing.T) {
	base, _ := url.Parse("http://localhost:11434")
	client := NewClient(base, "fixture:text")
	prepared, err := client.PrepareEnhancementWithEditContext(ModeImageToImage, ProfileCharacterScene, "Medium portrait indoors.", nil, VideoContext{}, EditContext{SceneDirection: "Move the setting outdoors."}, false)
	if err != nil {
		t.Fatal(err)
	}
	var body chatRequest
	if err := json.Unmarshal(prepared.Body, &body); err != nil {
		t.Fatal(err)
	}
	if !prepared.CharacterScene || len(body.Messages) != 2 || !strings.Contains(body.Messages[0].Content, "Rewrite only one Krea2 Identity Edit scene") || len(body.Messages[1].Images) != 0 {
		t.Fatal("scene profile instructions and response metadata were not selected")
	}
	var fields map[string]string
	if err := json.Unmarshal([]byte(body.Messages[1].Content), &fields); err != nil || fields["scene"] != "Medium portrait indoors." || fields["requested_change"] != "Move the setting outdoors." {
		t.Fatalf("wrong scene edit fields: %+v, %v", fields, err)
	}
	resultJSON, _ := json.Marshal(map[string]any{"message": Message{Content: strings.Repeat("a", MaxDatasetSceneCharacters+1)}})
	if _, err := ParseEnhancementResponse(prepared, http.StatusOK, resultJSON); err == nil {
		t.Fatal("accepted an overlong scene")
	}
}

func TestReferenceCorrectionIsUserDataForOnePicture(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body chatRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(body.Messages[0].Content, "Light hair") || !strings.Contains(body.Messages[1].Content, `"picture":2,"user_correction":"Light hair, not dark."`) {
			t.Fatalf("correction scope or role lost: %+v", body.Messages)
		}
		writeAssistantResponse(t, w, `{"prompt":"Preserve image 2 with light hair.","references":[{"id":"Picture 2","summary":"Light hair.","use":"Keep appearance."}]}`)
	}))
	defer server.Close()
	base, _ := url.Parse(server.URL)
	client := NewClient(base, "test:e4b").WithVisionModel("test:vision", time.Minute, "30s")
	_, err := client.EnhanceResult(context.Background(), ModeImageToImage, ProfileFluxEdit, "Keep the person", []ImageReference{{Number: 2, Role: ImageReferenceIdentity, Image: []byte("two"), MIMEType: "image/png", Correction: "Light hair, not dark."}}, false)
	if err != nil {
		t.Fatal(err)
	}
}

func TestEnhanceCanEnableThinking(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body chatRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if !body.Think || body.Options.NumPredict != DefaultImageThinkNumPredict || body.KeepAlive != "0" || body.Format != "json" {
			t.Fatalf("thinking request was not configured: %#v", body)
		}
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"A deliberate final prompt."}}`))
	}))
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	result, err := NewClient(base, "test:e4b").Enhance(context.Background(), ModeTextToImage, ProfileAnime, "hero portrait", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if result != "A deliberate final prompt." {
		t.Fatalf("result = %q", result)
	}
}

func TestClassifyImageSendsImageAndUnloadsModel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body chatRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if r.URL.Path != "/api/chat" || body.Model != "test:e4b" || body.Stream || body.Think || body.KeepAlive != "0" {
			t.Fatalf("unexpected vision request: %#v", body)
		}
		if len(body.Messages) != 2 || len(body.Messages[1].Images) != 1 || body.Messages[1].Images[0] != "c2FtcGxl" {
			t.Fatalf("image was not sent to the vision model: %#v", body.Messages)
		}
		if body.Options.NumPredict != 3 || body.Options.Temperature != 0 {
			t.Fatalf("unexpected vision options: %#v", body.Options)
		}
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"SENSITIVE."}}`))
	}))
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	sensitive, err := NewClient(base, "test:e4b").ClassifyImage(context.Background(), []byte("sample"), "image/png")
	if err != nil {
		t.Fatal(err)
	}
	if !sensitive {
		t.Fatal("expected sensitive image")
	}
}

func TestClassifyImageRejectsUnsupportedMedia(t *testing.T) {
	base, err := url.Parse("http://127.0.0.1:11434")
	if err != nil {
		t.Fatal(err)
	}
	_, err = NewClient(base, "test:e4b").ClassifyImage(context.Background(), []byte("sample"), "image/gif")
	if !errors.Is(err, ErrUnsupportedImage) {
		t.Fatalf("expected unsupported image error, got %v", err)
	}
}

func TestCaptionImageSendsExactlyOneImageWithDatasetMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body chatRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if r.URL.Path != "/api/chat" || body.Model != "test:vision" || body.Stream || body.Think || body.Format != "json" || body.KeepAlive != "30s" {
			t.Fatalf("unexpected caption request: %#v", body)
		}
		if len(body.Messages) != 2 || len(body.Messages[1].Images) != 1 || body.Messages[1].Images[0] != "c2luZ2xlLWltYWdl" {
			t.Fatalf("caption request must contain exactly one image: %#v", body.Messages)
		}
		if !strings.Contains(body.Messages[0].Content, "Analyze exactly the one attached image") ||
			!strings.Contains(body.Messages[0].Content, "begin with the exact trigger_word") ||
			!strings.Contains(body.Messages[0].Content, "compare roots, mid-lengths, ends, and highlights") {
			t.Fatalf("missing LoRA caption constraints: %s", body.Messages[0].Content)
		}
		var metadata map[string]string
		if err := json.Unmarshal([]byte(body.Messages[1].Content), &metadata); err != nil {
			t.Fatal(err)
		}
		if metadata["trigger_word"] != "anna_person" || metadata["concept_type"] != "character" {
			t.Fatalf("unexpected caption metadata: %#v", metadata)
		}
		if body.Options.NumPredict != DefaultLoraCaptionNumPredict || body.Options.Temperature != 0 {
			t.Fatalf("unexpected caption policy: %#v", body.Options)
		}
		writeAssistantResponse(t, w, `{"caption":"anna_person, three-quarter portrait in soft window light"}`)
	}))
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	result, err := NewClient(base, "test:e4b").WithVisionModel("test:vision", 5*time.Minute, "30s").CaptionImage(context.Background(), "anna_person", "character", []byte("single-image"), "image/png")
	if err != nil {
		t.Fatal(err)
	}
	if result.Caption != "anna_person, three-quarter portrait in soft window light" || result.Model != "test:vision" || result.Policy.NumPredict != DefaultLoraCaptionNumPredict || result.Policy.Timeout != 5*time.Minute {
		t.Fatalf("unexpected caption result: %+v", result)
	}
}

func TestCaptionImageRejectsUnsupportedConceptAndMedia(t *testing.T) {
	base, err := url.Parse("http://127.0.0.1:11434")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(base, "test:e4b")
	if _, err := client.CaptionImage(context.Background(), "subject", "video", []byte("image"), "image/png"); err == nil {
		t.Fatal("expected unsupported concept error")
	}
	if _, err := client.CaptionImage(context.Background(), "subject", "character", []byte("image"), "image/gif"); !errors.Is(err, ErrUnsupportedImage) {
		t.Fatalf("expected unsupported image error, got %v", err)
	}
}

func TestWorkflowProfilesAreLimitedToCompatibleGenerationModes(t *testing.T) {
	profiles := []Profile{ProfileWorkflowDefault, ProfilePhotographic, ProfileRealistic, ProfileAnime, ProfileNSFW}
	for _, profile := range profiles {
		if !ValidProfile(ModeTextToImage, profile) {
			t.Fatalf("profile %q must be available for text-to-image", profile)
		}
		if !ValidProfile(ModeImageToImage, profile) {
			t.Fatalf("profile %q must be available for image-to-image", profile)
		}
		if ValidProfile(ModeTextToVideo, profile) {
			t.Fatalf("profile %q must not be available for MiniMax H3 video", profile)
		}
	}
	if ValidProfile(ModeTextToImage, ProfileFluxEdit) {
		t.Fatal("identity-transfer profile must be limited to image-to-image")
	}
	if !ValidProfile(ModeImageToImage, ProfileFluxEdit) {
		t.Fatal("identity-transfer profile must be available for image-to-image")
	}
	for _, profile := range []Profile{ProfileMiniMaxH3, ProfileMiniMaxH3FL2VA, ProfileMiniMaxH3REF2VA} {
		if !ValidProfile(ModeTextToVideo, profile) {
			t.Fatalf("MiniMax H3 profile %q must be available for video", profile)
		}
		if ValidProfile(ModeTextToImage, profile) || ValidProfile(ModeImageToImage, profile) {
			t.Fatalf("MiniMax H3 profile %q must be limited to video", profile)
		}
	}
	if !MiniMaxH3ProfileMatchesMode(ProfileMiniMaxH3FL2VA, VideoModeFL2VA) || MiniMaxH3ProfileMatchesMode(ProfileMiniMaxH3FL2VA, VideoModeREF2VA) ||
		!MiniMaxH3ProfileMatchesMode(ProfileMiniMaxH3REF2VA, VideoModeREF2VA) || MiniMaxH3ProfileMatchesMode(ProfileMiniMaxH3REF2VA, VideoModeFL2VA) {
		t.Fatal("branch-specific MiniMax H3 profiles must stay bound to their workflow modes")
	}
	if MiniMaxH3ProfileMatchesMode(ProfileMiniMaxH3FL2VA, "unknown") || MiniMaxH3ProfileMatchesMode(ProfileMiniMaxH3, "unknown") {
		t.Fatal("MiniMax H3 profiles must reject unknown workflow modes")
	}
}

func TestEnhanceVideoUsesMiniMaxContextForReferenceAudio(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body chatRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		system := body.Messages[0].Content
		_, structured := body.Format.(map[string]any)
		if !strings.Contains(system, "dedicated MiniMax H3 REF2VA prompt assistant") ||
			!strings.Contains(system, "prompt-driven Ref2VA with 2 attached image reference") ||
			!strings.Contains(system, "subject_definitions, summary, retention_analysis, detailed_description, overall_soundscape, non_diegetic_music") ||
			!strings.Contains(system, "fully_preserved, partially_preserved, referenced, or transformed") ||
			!strings.Contains(system, "<Audio 1> reference is attached") ||
			!strings.Contains(system, "<Video 1> reference is attached") ||
			!strings.Contains(system, "<Picture 1> (attached image 1): the base scene") ||
			!strings.Contains(system, "<Picture 2> (attached image 2): the person or character's identity") ||
			!strings.Contains(system, "Carry only role-relevant retained attributes") ||
			!strings.Contains(system, "keyframe completion, reference generation, video editing, video continuation, audio reuse, audio reference") ||
			!strings.Contains(system, "Target 1500-2500 characters for detailed_description") ||
			!strings.Contains(system, "Danbooru-style tags") ||
			!strings.Contains(system, "which body part contacts which") ||
			!strings.Contains(system, "<Subject 1>") ||
			!structured || body.Options.NumPredict != DefaultVideoNumPredict || len(body.Messages[1].Images) != 2 || body.Messages[1].Images[0] != "aW1hZ2UtMQ==" || body.Messages[1].Images[1] != "aW1hZ2UtMg==" {
			t.Fatalf("wrong MiniMax context: %#v", body)
		}
		writeAssistantResponse(t, w, `{"prompt":"summary: a concise video.","references":{"Picture 1":{"summary":"A dancer in a bright studio.","use":"Use as the base scene."},"Picture 2":{"summary":"The same dancer's face and costume.","use":"Preserve identity."},"Video 1":{"summary":"Attached motion reference.","use":"Use for motion timing."},"Audio 1":{"summary":"Attached voice reference.","use":"Use for voice and synchronization."}}}`)
	}))
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	references := []ImageReference{{Number: 1, Role: ImageReferenceBaseScene, MIMEType: "image/png", Image: []byte("image-1")}, {Number: 2, Role: ImageReferenceIdentity, MIMEType: "image/webp", Image: []byte("image-2")}}
	result, err := NewClient(base, "test:e4b").EnhanceVideo(context.Background(), ModeTextToVideo, ProfileMiniMaxH3REF2VA, "a dancer turns", references, VideoContext{Mode: "references", DurationSeconds: 10, ImageCount: 2, AudioReference: true, VideoReference: true}, false)
	if err != nil || result != "summary: a concise video." {
		t.Fatalf("result = %q, err = %v", result, err)
	}
}

func TestEnhanceVideoUsesPromptOnlyRef2VAStructure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body chatRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		system := body.Messages[0].Content
		if !strings.Contains(system, "dedicated MiniMax H3 REF2VA prompt assistant") ||
			!strings.Contains(system, "prompt-driven Ref2VA with 0 attached image reference") ||
			!strings.Contains(system, "Reference files are optional") ||
			!strings.Contains(system, "N/A - no reference media supplied") ||
			strings.Contains(system, "<Picture 1> (attached image") || len(body.Messages[1].Images) != 0 {
			t.Fatalf("wrong prompt-only Ref2VA context: %#v", body)
		}
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"summary: prompt-only Ref2VA."}}`))
	}))
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	result, err := NewClient(base, "test:e4b").EnhanceVideo(context.Background(), ModeTextToVideo, ProfileMiniMaxH3REF2VA, "a quiet city at dawn", nil, VideoContext{Mode: "references", DurationSeconds: 5}, false)
	if err != nil || result != "summary: prompt-only Ref2VA." {
		t.Fatalf("result = %q, err = %v", result, err)
	}
}

func TestEnhanceVideoGroundsExactFrameImages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body chatRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		system := body.Messages[0].Content
		if !strings.Contains(system, "dedicated MiniMax H3 frames-branch prompt assistant") ||
			!strings.Contains(system, "The attached keyframes are") ||
			!strings.Contains(system, "<Picture 1> (attached image 1): the exact opening frame") ||
			!strings.Contains(system, "<Picture 2> (attached image 2): the exact final frame") ||
			!strings.Contains(system, "Picture 1 (from [Shot 1]) aligns with the 0.00-second mark") ||
			!strings.Contains(system, "exactly one [Shot 1]") ||
			!strings.Contains(system, "Do not add Shot 2, cuts, scene switches, or timestamp subsections") ||
			!strings.Contains(system, "Target 2000-3000 characters for the integrated description") ||
			!strings.Contains(system, "2-4 sentences that explicitly anchor") ||
			!strings.Contains(system, "[STATIC_CAMERA] or [LOCKED_OFF]") ||
			!strings.Contains(system, "visually identical") ||
			!strings.Contains(system, "Do not treat either keyframe as a loose style reference") || len(body.Messages[1].Images) != 2 {
			t.Fatalf("wrong FL2VA visual context: %#v", body)
		}
		writeAssistantResponse(t, w, `{"prompt":"A grounded first-to-last-frame prompt.","references":[{"id":"Picture 1","summary":"The exact opening frame shows a dancer facing left.","use":"Use as the exact first frame."},{"id":"Picture 2","summary":"The exact final frame shows the dancer facing camera.","use":"Use as the exact final frame."}]}`)
	}))
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	references := []ImageReference{
		{Number: 1, Role: ImageReferenceBaseScene, MIMEType: "image/png", Image: []byte("first")},
		{Number: 2, Role: ImageReferenceIdentity, MIMEType: "image/png", Image: []byte("last")},
	}
	result, err := NewClient(base, "test:e4b").EnhanceVideo(context.Background(), ModeTextToVideo, ProfileMiniMaxH3FL2VA, "move from the first frame to the last", references, VideoContext{Mode: "frames", DurationSeconds: 10, ImageCount: 2}, false)
	if err != nil || result != "A grounded first-to-last-frame prompt." {
		t.Fatalf("result = %q, err = %v", result, err)
	}
}

func TestEnhanceVideoUsesT2VAStructureWithoutImages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body chatRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		system := body.Messages[0].Content
		if !strings.Contains(system, "dedicated MiniMax H3 frames-branch prompt assistant") ||
			!strings.Contains(system, "selected mode is T2VA") ||
			!strings.Contains(system, "There is no opening or closing picture") ||
			!strings.Contains(system, "60-second video") ||
			!strings.Contains(system, "Additional sequential shots are allowed") ||
			!strings.Contains(system, "Target 2500-5000 characters for integrated_multimodal_description") {
			t.Fatalf("wrong T2VA context: %s", system)
		}
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"A complete text-to-video prompt."}}`))
	}))
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	result, err := NewClient(base, "test:e4b").EnhanceVideo(context.Background(), ModeTextToVideo, ProfileMiniMaxH3FL2VA, "a distant storm approaches", nil, VideoContext{Mode: "frames", DurationSeconds: 60, ImageCount: 0}, false)
	if err != nil || result != "A complete text-to-video prompt." {
		t.Fatalf("result = %q, err = %v", result, err)
	}
}

func TestEnhanceVideoUsesI2VAStructureWithOneOpeningFrame(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body chatRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		system := body.Messages[0].Content
		if !strings.Contains(system, "selected mode is I2VA") ||
			!strings.Contains(system, "at 0.00 seconds into the target video, <Picture 1> (from [Shot 1]) is fully referenced") ||
			!strings.Contains(system, "Additional sequential shots are allowed") ||
			strings.Contains(system, "Picture 2 (from [Shot 1]) aligns") ||
			!strings.Contains(body.Messages[1].Content, "supplied visual references") || len(body.Messages[1].Images) != 1 {
			t.Fatalf("wrong I2VA context: %#v", body)
		}
		writeAssistantResponse(t, w, `{"prompt":"A grounded image-to-video prompt.","references":[{"id":"Picture 1","summary":"A woman stands by a bright window.","use":"Use as the exact opening frame."}]}`)
	}))
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	references := []ImageReference{{Number: 1, Role: ImageReferenceBaseScene, MIMEType: "image/png", Image: []byte("first")}}
	result, err := NewClient(base, "test:e4b").EnhanceVideo(context.Background(), ModeTextToVideo, ProfileMiniMaxH3FL2VA, "", references, VideoContext{Mode: "frames", DurationSeconds: 5, ImageCount: 1}, false)
	if err != nil || result != "A grounded image-to-video prompt." {
		t.Fatalf("result = %q, err = %v", result, err)
	}
}

func TestEnhanceVideoThinkUsesExtendedTokenBudget(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body chatRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if !body.Think || body.Options.NumPredict != DefaultVideoThinkNumPredict {
			t.Fatalf("wrong MiniMax think budget: %#v", body.Options)
		}
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"A complete video prompt."}}`))
	}))
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewClient(base, "test:e4b").EnhanceVideo(context.Background(), ModeTextToVideo, ProfileMiniMaxH3FL2VA, "a dancer turns", nil, VideoContext{Mode: "frames", DurationSeconds: 15, ImageCount: 2}, true); err != nil {
		t.Fatal(err)
	}
}

func TestEnhanceVideoRejectsAssistantFromTheOtherBranch(t *testing.T) {
	base, err := url.Parse("http://127.0.0.1:11434")
	if err != nil {
		t.Fatal(err)
	}
	_, err = NewClient(base, "test:e4b").EnhanceVideo(context.Background(), ModeTextToVideo, ProfileMiniMaxH3FL2VA, "a dancer turns", nil, VideoContext{Mode: VideoModeREF2VA, DurationSeconds: 5}, false)
	if err == nil || !strings.Contains(err.Error(), "не соответствует ветке") {
		t.Fatalf("expected branch mismatch error, got %v", err)
	}
}

func TestEnhanceResultReportsUsageAndCustomPolicy(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body chatRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Options.NumPredict != 1234 || body.KeepAlive != "45s" || body.Format != "json" {
			t.Fatalf("custom request policy was not applied: %#v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(chatResponse{
			Message:            Message{Role: "assistant", Content: `{"prompt":"A measured final prompt.","references":[]}`},
			TotalDuration:      int64(3 * time.Second),
			LoadDuration:       int64(250 * time.Millisecond),
			PromptEvalCount:    81,
			PromptEvalDuration: int64(900 * time.Millisecond),
			EvalCount:          144,
			EvalDuration:       int64(1800 * time.Millisecond),
			DoneReason:         "stop",
		}); err != nil {
			t.Fatal(err)
		}
	}))
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := NewClientWithPolicy(base, "test:e4b", ModelPolicy{
		ImageNumPredict: 1234, ImageTimeout: 75 * time.Second, KeepAlive: "45s",
	})
	result, err := client.EnhanceResult(context.Background(), ModeTextToImage, ProfilePhotographic, "portrait", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Prompt != "A measured final prompt." || result.Policy.NumPredict != 1234 || result.Policy.TimeoutMS != 75000 || result.Policy.KeepAlive != "45s" {
		t.Fatalf("unexpected result policy: %+v", result)
	}
	if result.Usage.PromptTokens != 81 || result.Usage.CompletionTokens != 144 || result.Usage.TotalDurationMS != 3000 ||
		result.Usage.LoadDurationMS != 250 || result.Usage.PromptDurationMS != 900 || result.Usage.CompletionTimeMS != 1800 || result.Usage.DoneReason != "stop" {
		t.Fatalf("unexpected usage metrics: %+v", result.Usage)
	}
}

func writeAssistantResponse(t *testing.T, w http.ResponseWriter, content string) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(chatResponse{Message: Message{Role: "assistant", Content: content}}); err != nil {
		t.Fatal(err)
	}
}
