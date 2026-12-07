package gateway

import (
	"encoding/json"
	"net/url"
	"testing"
)

func TestGenerationDraftVideoWorkspacesArePrivateSettings(t *testing.T) {
	form := url.Values{
		"draft_video_workspaces": {`{"minimax-h3-video":{"positive_prompt":"  keep spacing  ","video_match_reference_duration":"true","input_video":"another-user/file.mp4","csrf":"ignored"},"aihub-minimax-h3":{"positive_prompt":"AIHUB","aihub_audio_prompt":"Footsteps"}}`},
	}
	values, err := generationDraftValues(form)
	if err != nil {
		t.Fatal(err)
	}
	var drafts map[string]map[string]string
	if err := json.Unmarshal([]byte(values["draft_video_workspaces"]), &drafts); err != nil {
		t.Fatal(err)
	}
	ordinary, aiHub := drafts["minimax-h3-video"], drafts[aiHubWorkflowID]
	if len(ordinary) != 2 || ordinary["positive_prompt"] != "  keep spacing  " || ordinary["video_match_reference_duration"] != "true" ||
		aiHub["positive_prompt"] != "AIHUB" || aiHub["aihub_audio_prompt"] != "Footsteps" {
		t.Fatal(drafts)
	}
	if saved := generationRecipeValues(form, 7); saved["draft_video_workspaces"] != "" {
		t.Fatal("inactive workspaces leaked into a generation recipe")
	}
	form.Set("draft_video_workspaces", `{"unrelated-workflow":{"positive_prompt":"bad"}}`)
	if _, err := generationDraftValues(form); err == nil {
		t.Fatal("accepted unrelated workspace")
	}
}
