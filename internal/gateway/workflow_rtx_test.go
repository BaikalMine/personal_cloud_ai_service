package gateway

import (
	"encoding/json"
	"testing"
	"time"
)

func updatedRTXTestSchema(t *testing.T) comfySchemaCatalog {
	t.Helper()
	info := decodeTestObjectInfo(t, testObjectInfoJSON)
	node := info["RTXVideoSuperResolution"]
	node.Input.Required["strength"] = json.RawMessage(`["FLOAT",{"default":1.0,"min":0.0,"max":1.0}]`)
	node.Input.Required["image_encoding"] = json.RawMessage(`["COMBO",{"default":"8-bit RGB","options":["8-bit RGB","10-bit RGB (RGB10A2)"]}]`)
	info["RTXVideoSuperResolution"] = node
	return buildComfySchemaCatalog(info, time.Time{}, "installed RTX schema")
}

func TestRTXVideoDefaultsPreventUpdatedNodePreflightFailure(t *testing.T) {
	graph := testRTXPrompt()
	inputs := graph["20"].(map[string]any)["inputs"].(map[string]any)
	legacy := buildComfySchemaCatalog(decodeTestObjectInfo(t, testObjectInfoJSON), time.Time{}, "legacy RTX schema")
	applyRTXVideoDefaults(legacy, graph)
	if inputs["strength"] != nil || inputs["image_encoding"] != nil {
		t.Fatalf("new settings leaked into legacy node: %v", inputs)
	}
	updated := updatedRTXTestSchema(t)
	issues := validateComfyPrompt(updated, graph)
	if len(issues) != 2 || issues[0].InputName != "image_encoding" || issues[1].InputName != "strength" {
		t.Fatalf("expected the two reported preflight errors, got %+v", issues)
	}
	applyRTXVideoDefaults(updated, graph)
	if issues := validateComfyPrompt(updated, graph); len(issues) != 0 {
		t.Fatalf("updated graph rejected: %+v", issues)
	}
	if inputs["strength"] != 1.0 || inputs["image_encoding"] != "8-bit RGB" || inputs["resize_type.scale"] != 2.0 {
		t.Fatalf("unexpected RTX defaults or lost user scale: %v", inputs)
	}
	inputs["strength"], inputs["image_encoding"] = 0.4, "10-bit RGB (RGB10A2)"
	applyRTXVideoDefaults(updated, graph)
	if inputs["strength"] != 0.4 || inputs["image_encoding"] != "10-bit RGB (RGB10A2)" {
		t.Fatalf("explicit settings were overwritten: %v", inputs)
	}
}

func TestPostprocessRTXVideoDefaultsWithUpdatedSchema(t *testing.T) {
	catalog := postprocessTestCatalog()
	updated := updatedRTXTestSchema(t).Nodes["RTXVideoSuperResolution"]
	node := catalog.Nodes["RTXVideoSuperResolution"]
	for _, name := range []string{"image_encoding", "strength"} {
		node.Required[name] = updated.Required[name]
	}
	catalog.Nodes["RTXVideoSuperResolution"] = node
	graph, _, err := buildPostprocessPrompt(postprocessVideoSource(), postprocessTestOptions(), "gateway/gateway-owner/source.mp4", "", "gateway/gateway-owner", catalog)
	if err != nil {
		t.Fatal(err)
	}
	inputs := graph["5"].(map[string]any)["inputs"].(map[string]any)
	if inputs["strength"] != 1.0 || inputs["image_encoding"] != "8-bit RGB" || inputs["resize_type"] != "target dimensions" {
		t.Fatalf("unexpected RTX postprocessing inputs: %v", inputs)
	}
}
