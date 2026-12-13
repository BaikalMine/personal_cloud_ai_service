package gateway

// Recent NVIDIA RTX nodes require these settings; older releases do not
// declare them. Keep the existing full-strength SDR output in both cases.
func applyRTXVideoDefaults(catalog comfySchemaCatalog, prompt map[string]any) {
	schema, ok := catalog.Nodes["RTXVideoSuperResolution"]
	if !ok {
		return
	}
	defaults := map[string]any{"strength": 1.0, "image_encoding": "8-bit RGB"}
	for _, raw := range prompt {
		node, ok := promptNode(raw)
		if !ok || node["class_type"] != "RTXVideoSuperResolution" {
			continue
		}
		inputs, ok := node["inputs"].(map[string]any)
		if !ok {
			continue
		}
		for name, value := range defaults {
			_, required := schema.Required[name]
			_, optional := schema.Optional[name]
			if _, present := inputs[name]; !present && (required || optional) {
				inputs[name] = value
			}
		}
	}
}
