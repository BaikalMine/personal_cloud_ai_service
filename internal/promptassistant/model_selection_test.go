package promptassistant

import (
	"encoding/json"
	"errors"
	"net/url"
	"sync"
	"testing"
	"time"
)

func TestChosenModelReasoningBudgetDoesNotChangeNormalRequests(t *testing.T) {
	base, _ := url.Parse("http://127.0.0.1:11434")
	client := NewClient(base, "default").WithVisionModel("default-vision", time.Minute, "0")
	const qwen = "qwen4-uncensored:35b-a3b-q6-k"
	selected := client.ForModels(qwen, qwen, 600*time.Second).WithReasoningBudget(8192)
	for _, think := range []bool{false, true} {
		want := DefaultVideoNumPredict
		if think {
			want = 8192
		}
		req, err := selected.PrepareEnhancement(ModeTextToVideo, ProfileMiniMaxH3FL2VA, "A vase turns slowly.", nil, VideoContext{Mode: VideoModeFL2VA, DurationSeconds: 5}, think)
		var wire chatRequest
		if err != nil || json.Unmarshal(req.Body, &wire) != nil || wire.Model != qwen || wire.Options.NumPredict != want || wire.Think != think {
			t.Fatalf("bad Qwen reasoning policy: %v, think=%v, num_predict=%d", err, wire.Think, wire.Options.NumPredict)
		}
	}
	if got := client.PolicyFor(ModeTextToVideo, ProfileMiniMaxH3FL2VA, true).NumPredict; got != DefaultVideoThinkNumPredict {
		t.Fatal(got)
	}
	result, err := ParseEnhancementResponse(PreparedEnhancement{Model: qwen, Mode: ModeTextToVideo}, 200,
		[]byte(`{"done":true,"done_reason":"length","eval_count":8192,"message":{"thinking":"still reasoning","content":""}}`))
	if !errors.Is(err, ErrEnhancementTokenLimit) || result.Usage.CompletionTokens != 8192 {
		t.Fatal(result, err)
	}
}

func TestModelSelectionDoesNotMutateSharedClient(t *testing.T) {
	base, _ := url.Parse("http://127.0.0.1:11434")
	client := NewClient(base, "default-text").WithVisionModel("default-vision", time.Minute, "0")
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			selected := client.ForModels("powerful-text", "powerful-vision", 600*time.Second)
			refs := []ImageReference{{Number: 1, Role: ImageReferenceBaseScene, MIMEType: "image/png", Image: []byte("fixture")}}
			for _, withImages := range []bool{false, true} {
				input, want := []ImageReference(nil), "powerful-text"
				if withImages {
					input, want = refs, "powerful-vision"
				}
				prepared, err := selected.PrepareEnhancement(ModeTextToImage, ProfileWorkflowDefault, "A green vase", input, VideoContext{}, false)
				if err != nil || prepared.Model != want || prepared.Policy.TimeoutMS != 600000 {
					t.Errorf("selected model/policy lost: %+v %v", prepared, err)
				}
			}
			if _, err := client.ForModels("text-only", "", 0).PrepareEnhancement(ModeTextToImage, ProfileWorkflowDefault, "A green vase", refs, VideoContext{}, false); err == nil {
				t.Error("text-only choice silently used the default vision model")
			}
		}()
	}
	wg.Wait()
	if client.model != "default-text" || client.visionModel != "default-vision" || client.visionTimeout != time.Minute {
		t.Fatal("shared client was changed")
	}
}
