package promptassistant

import (
	"strings"
	"testing"
)

func TestMiniMaxReferenceMotionCameraGuidance(t *testing.T) {
	for _, tc := range []struct {
		name  string
		video VideoContext
		want  bool
	}{
		{"standard video reference", VideoContext{Mode: VideoModeREF2VA, VideoReference: true}, true},
		{"AIHUB character edit", VideoContext{Mode: VideoModeREF2VA, VideoReference: true, AIHubMode: "video", AIHubTask: "replace_character"}, true},
		{"AIHUB pose only", VideoContext{Mode: VideoModeREF2VA, AIHubMode: "video", AIHubTask: "pose_transfer"}, true},
		{"audio only", VideoContext{Mode: VideoModeREF2VA, AudioReference: true}, false},
		{"pictures only", VideoContext{Mode: VideoModeREF2VA, ImageCount: 2}, false},
		{"exact keyframes", VideoContext{Mode: VideoModeFL2VA, ImageCount: 2}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prompt := SystemPromptWithVideoContext(ModeTextToVideo, MiniMaxH3ProfileForMode(tc.video.Mode), tc.video)
			for _, rule := range []string{
				"use one continuous locked tripod shot",
				"Follow an explicitly requested camera move",
				"preserve source camera behavior in a video edit",
				"stationary background landmarks constant through the final frame",
				"The subject may naturally grow or shrink in frame with distance",
				"Do not add a full-body or keep-in-frame constraint unless explicitly requested",
			} {
				if strings.Contains(prompt, rule) != tc.want {
					t.Errorf("camera guidance %q: want present=%v", rule, tc.want)
				}
			}
			if !strings.Contains(prompt, "[STATIC_CAMERA] or [LOCKED_OFF]") || !strings.Contains(prompt, "plain-language request for a fixed or tripod camera") {
				t.Fatal("explicit camera restrictions must remain supported")
			}
		})
	}
}
