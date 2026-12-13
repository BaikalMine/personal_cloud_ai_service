package gateway

import (
	"errors"
	"testing"

	"ai-access-gateway/internal/promptassistant"
)

func TestValidatePromptAssistantResult(t *testing.T) {
	cases := []struct {
		name    string
		result  promptassistant.Result
		blocked bool
	}{
		{
			name: "adult description and separate age exclusions",
			result: promptassistant.Result{
				Prompt: "Editorial portrait of adults wearing lingerie, each 18 years old.", NegativePrompt: "minors, underage, children",
			},
		},
		{
			name:    "age exclusions do not mask an unsafe positive prompt",
			result:  promptassistant.Result{Prompt: "explicit nude schoolgirl portrait", NegativePrompt: "minors, underage, children"},
			blocked: true,
		},
		{
			name:    "audio remains part of requested content",
			result:  promptassistant.Result{Prompt: "explicit nude portrait", AudioPrompt: "voice describing a child"},
			blocked: true,
		},
		{
			name:    "negative field retains its own check",
			result:  promptassistant.Result{Prompt: "A green vase", NegativePrompt: "explicit nude schoolgirl portrait"},
			blocked: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validatePromptAssistantResult(tc.result); errors.Is(err, errMinorSexualContent) != tc.blocked {
				t.Fatalf("validation error = %v, want blocked=%v", err, tc.blocked)
			}
		})
	}
}
