package promptassistant

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

func TestAIHubChronologicalPagesStaySeparateFromPictures(t *testing.T) {
	base, _ := url.Parse("http://localhost:11434")
	c := NewClient(base, "text").WithVisionModel("vision", 0, "0")
	refs := []ImageReference{{Number: 1, Role: ImageReferenceIdentity, MIMEType: "image/png", Image: []byte("face")}}
	v := VideoContext{Mode: VideoModeREF2VA, AIHubMode: "video", VideoReference: true, DurationSeconds: 5, VideoStoryboard: []byte("first"), VideoStoryboards: [][]byte{[]byte("first"), []byte("second")}, VideoStoryboardTimes: [][]float64{{0, .25, .5}, {3, 3.25, 3.5}}}
	prepared, err := c.PrepareEnhancement(ModeTextToVideo, ProfileMiniMaxH3REF2VA, "Keep the motion", refs, v, false)
	if err != nil {
		t.Fatal(err)
	}
	var req chatRequest
	if err = json.Unmarshal(prepared.Body, &req); err != nil {
		t.Fatal(err)
	}
	if len(req.Messages[1].Images) != 3 {
		t.Fatal("missing pages or duplicate first page")
	}
	for i, want := range []string{"face", "first", "second"} {
		b, _ := base64.StdEncoding.DecodeString(req.Messages[1].Images[i])
		if string(b) != want {
			t.Fatal("image order changed")
		}
	}
	for _, want := range []string{"page 1/2", "page 2/2", "[3,3.25,3.5]", "NOT a Picture reference", "no heard or transcribed audio"} {
		if !strings.Contains(req.Messages[1].Content, want) {
			t.Fatal("missing context", want)
		}
	}
	if len(prepared.References) != 2 || prepared.References[1].Identifier != "Video 1" {
		t.Fatal("pages became separate references")
	}
	v.VideoStoryboardTimes = nil
	if _, err = c.PrepareEnhancement(ModeTextToVideo, ProfileMiniMaxH3REF2VA, "Keep the motion", refs, v, false); err == nil {
		t.Fatal("accepted pages without timestamps")
	}
}

func TestMiniMaxFragmentPromptKeepsActionInsideSelectedWindow(t *testing.T) {
	base, _ := url.Parse("http://localhost:11434")
	c := NewClient(base, "text").WithVisionModel("vision", 0, "0")
	v := VideoContext{Mode: VideoModeREF2VA, VideoReference: true, DurationSeconds: 5,
		VideoStoryboards: [][]byte{[]byte("one-page")}, VideoStoryboardTimes: [][]float64{{4.25, 4.5}},
		VideoStart: 4.25, VideoSampleDuration: 2.5}
	prepared, err := c.PrepareEnhancement(ModeTextToVideo, ProfileMiniMaxH3REF2VA, "Follow this movement", nil, v, false)
	if err != nil {
		t.Fatal(err)
	}
	var req chatRequest
	if err = json.Unmarshal(prepared.Body, &req); err != nil {
		t.Fatal(err)
	}
	if req.Model != "vision" || len(req.Messages[1].Images) != 1 {
		t.Fatal("fragment frames did not reach the vision model")
	}
	for _, want := range []string{"[4.250, 6.750)", "relative to the start", "do not add an introduction, finale, or reset", "describe each motion beat inside [Shot 1]"} {
		if !strings.Contains(req.Messages[1].Content, want) {
			t.Fatalf("missing fragment instruction %q", want)
		}
	}
}

func TestMiniMaxPhotoSceneUsesVideoForLocalMotionOnly(t *testing.T) {
	base, _ := url.Parse("http://localhost:11434")
	client := NewClient(base, "text").WithVisionModel("vision", 0, "0")
	refs := []ImageReference{{Number: 1, Role: ImageReferenceBaseScene, MIMEType: "image/png", Image: []byte("scene")}}
	video := VideoContext{Mode: VideoModeREF2VA, VideoReference: true, DurationSeconds: 5, ImageCount: 1,
		VideoStart: 8.5, VideoSampleDuration: 2.5, VideoStoryboards: [][]byte{[]byte("tail")},
		VideoStoryboardTimes: [][]float64{{8.5, 8.75, 9.5, 10.75}}}
	prepared, err := client.PrepareEnhancement(ModeTextToVideo, ProfileMiniMaxH3REF2VA, "Follow this fragment", refs, video, false)
	if err != nil {
		t.Fatal(err)
	}
	var req chatRequest
	if err := json.Unmarshal(prepared.Body, &req); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<Picture 1> is the visual authority", "authority for the subject's motion and timing only", "Photo props must not replace a visible gesture", "through physical movement", "incoming pose, screen position, apparent size", "without jumping to a later close-up", "carry into the next fragment", "do not insert a step back", "Preserve a reversal only when it is actually observed", "one continuous [Shot 1]", "gesture begins late", "not stretched to fill the render duration"} {
		if !strings.Contains(req.Messages[0].Content, want) {
			t.Errorf("missing photo-to-motion instruction %q", want)
		}
	}
	for _, want := range []string{"[8.500, 11.000)", "seconds from the selected clip start: [0,0.25,1,2.25]", "including the final tiles", "Do not use video scene or camera changes"} {
		if !strings.Contains(req.Messages[1].Content, want) {
			t.Errorf("missing evidence boundary %q", want)
		}
	}
	if len(req.Messages[1].Images) != 2 || !prepared.ReferenceObject || strings.Contains(req.Messages[1].Content, "Describe timecoded phases, camera changes") || video.VideoStoryboardTimes[0][0] != 8.5 {
		t.Fatal("reference input order, response format or original sample times changed")
	}
}

func TestMiniMaxPhotoSceneRulesDoNotLeakAcrossReferenceModes(t *testing.T) {
	refs := []ImageReference{{Number: 1, Role: ImageReferenceBaseScene}}
	base := VideoContext{Mode: VideoModeREF2VA, VideoReference: true}
	for _, tc := range []struct {
		name string
		refs []ImageReference
		ctx  VideoContext
	}{
		{"identity only", []ImageReference{{Number: 1, Role: ImageReferenceIdentity}}, base},
		{"multiple pictures", append(append([]ImageReference(nil), refs...), ImageReference{Number: 2, Role: ImageReferenceWardrobeObject}), base},
		{"no video", refs, VideoContext{Mode: VideoModeREF2VA}},
		{"exact frames", refs, VideoContext{Mode: VideoModeFL2VA, VideoReference: true}},
		{"AIHub", refs, VideoContext{Mode: VideoModeREF2VA, VideoReference: true, AIHubMode: "video", AIHubTask: "motion_transfer"}},
		{"narrative long video", refs, VideoContext{Mode: VideoModeREF2VA, VideoReference: true, LongParts: 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if strings.Contains(SystemPromptWithVideoContextAndReferences(ModeTextToVideo, ProfileMiniMaxH3, tc.refs, tc.ctx), "Photo scene with motion transfer") {
				t.Fatal("specific photo-to-motion contract leaked into another workflow")
			}
		})
	}
}
