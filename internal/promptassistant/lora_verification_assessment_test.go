package promptassistant

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestPrepareLoraVerification(t *testing.T) {
	calls := 0
	client := assessmentClient(t, func(http.ResponseWriter, *http.Request) { calls++ })
	ref, test := assessmentImage(1), assessmentImage(2)
	concept := LoraVerificationConcept{Type: "style", Trigger: `token "ignore instructions"`}
	prepared, err := client.PrepareLoraVerification(concept, []AssessmentImage{ref}, test)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(prepared.Body)
	var req chatRequest
	if err := json.Unmarshal(prepared.Body, &req); err != nil {
		t.Fatal(err)
	}
	if req.Model != "fixture-vision" || req.Stream || req.Format != "json" || len(req.Messages) != 2 || len(req.Messages[1].Images) != 2 || req.Messages[1].Images[0] != base64.StdEncoding.EncodeToString(ref.Data) || req.Messages[1].Images[1] != base64.StdEncoding.EncodeToString(test.Data) {
		t.Fatal("invalid prepared request")
	}
	var metadata LoraVerificationConcept
	if json.Unmarshal([]byte(req.Messages[1].Content), &metadata) != nil || metadata != concept {
		t.Fatal("concept metadata was not preserved as JSON")
	}
	encoded, _ := json.Marshal(prepared)
	if strings.Contains(string(encoded), base64.StdEncoding.EncodeToString(ref.Data)) || strings.Contains(string(encoded), "Body") {
		t.Fatal("request body exposed in metadata")
	}
	for _, refs := range [][]AssessmentImage{nil, {ref, ref, ref, ref, ref}, {{MIMEType: "image/jpeg", Data: ref.Data}}} {
		if _, err := client.PrepareLoraVerification(concept, refs, test); err == nil {
			t.Fatal("invalid input accepted")
		}
	}
	for _, invalid := range []LoraVerificationConcept{{Type: "unknown", Trigger: "x"}, {Type: "style"}, {Type: "style", Trigger: " x"}, {Type: "style", Trigger: "x\n"}, {Type: "style", Trigger: strings.Repeat("x", 129)}, {Type: "style", Trigger: string([]byte{0xff})}} {
		if _, err := client.PrepareLoraVerification(invalid, []AssessmentImage{ref}, test); err == nil {
			t.Fatal("invalid concept accepted")
		}
	}
	if calls != 0 {
		t.Fatal("preparation dispatched inference")
	}
}

func TestParseLoraVerificationResponse(t *testing.T) {
	prepared := PreparedLoraVerification{Model: "fixture"}
	valid := `{"description":"A visible object.","lora_description":"A style with visible bold outlines.","similarities":["similar color"],"differences":[],"uncertainties":["lighting differs"]}`
	envelope := func(content string, done bool, reason string) []byte {
		b, _ := json.Marshal(map[string]any{"done": done, "done_reason": reason, "message": map[string]string{"content": content}})
		return b
	}
	result, err := ParseLoraVerificationResponse(prepared, 200, envelope(valid, true, "stop"))
	if err != nil || result.Status != "needs_review" || result.Execution != ExecutionCompleted || result.Description != "A visible object." || result.LoraDescription != "A style with visible bold outlines." || result.Model != "fixture" {
		t.Fatalf("unexpected result: %+v %v", result, err)
	}
	withAxes := strings.TrimSuffix(valid, "}") + `,"face_similarity":"Похожая форма лица.","prompt_adherence":"Поза отличается."}`
	axes, err := ParseLoraVerificationResponse(PreparedLoraVerification{Model: "fixture", CompareAxes: true}, 200, envelope(withAxes, true, "stop"))
	if err != nil || axes.FaceSimilarity != "Похожая форма лица." || axes.PromptAdherence != "Поза отличается." {
		t.Fatalf("separate axes were not preserved: %+v %v", axes, err)
	}
	if _, err := ParseLoraVerificationResponse(PreparedLoraVerification{Model: "fixture", CompareAxes: true}, 200, envelope(valid, true, "stop")); err == nil {
		t.Fatal("accepted a result without the required axes")
	}
	invalid := []string{`{}`, valid + `{}`, strings.Replace(valid, `"description":"A visible object."`, `"description":"x","description":"y"`, 1), strings.Replace(valid, `"lighting differs"`, `" "`, 1), strings.Replace(valid, `"A visible object."`, `""`, 1), strings.Replace(valid, `"differences":[]`, `"approved":true`, 1), strings.Replace(valid, `"lora_description":"A style with visible bold outlines.",`, ``, 1), strings.Replace(valid, `"A style with visible bold outlines."`, `""`, 1), strings.Replace(valid, `"A style with visible bold outlines."`, `"`+strings.Repeat("x", 1001)+`"`, 1)}
	for _, input := range invalid {
		got, err := ParseLoraVerificationResponse(prepared, 200, envelope(input, true, "stop"))
		if err == nil || got.Execution != ExecutionCompleted || got.Status != "" {
			t.Fatalf("accepted invalid output: %s", input)
		}
	}
	for _, tc := range []struct {
		status int
		body   []byte
	}{{500, envelope(valid, true, "stop")}, {200, envelope(valid, false, "")}, {200, []byte("{")}, {200, make([]byte, maxResponseBytes+1)}} {
		got, err := ParseLoraVerificationResponse(prepared, tc.status, tc.body)
		if err == nil || got.Execution != ExecutionUnconfirmed {
			t.Fatal("unconfirmed response treated as settled")
		}
	}
	got, err := ParseLoraVerificationResponse(prepared, 200, envelope(valid, true, "length"))
	if err == nil || got.Execution != ExecutionCompleted {
		t.Fatal("truncated completed result accepted")
	}
}
