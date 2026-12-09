package gateway

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestExportLatestMiniMaxDetailerComparison(t *testing.T) {
	dir := os.Getenv("MINIMAX_DETAILER_COMPARISON_DIR")
	if dir == "" {
		t.Skip("private comparison fixture not requested")
	}
	name := filepath.Base(dir)
	load := func(file string) map[string]any {
		t.Helper()
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var graph map[string]any
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if err := d.Decode(&graph); err != nil {
			t.Fatal("could not decode the private comparison graph")
		}
		return graph
	}
	fields := func(graph map[string]any, id string) map[string]any {
		node, ok := graph[id].(map[string]any)
		if !ok {
			t.Fatalf("comparison graph missing expected node %s", id)
		}
		return node["inputs"].(map[string]any)
	}
	ref := func(id string, output int) []any { return []any{id, output} }
	integer := func(value any) int { n, _ := strconv.Atoi(string(value.(json.Number))); return n }
	base := load(filepath.Join(dir, "source-graph.private.json"))
	legacy := load(os.Getenv("MINIMAX_DETAILER_LEGACY_GRAPH"))
	conditioning := fields(base, "7")
	if base["detailer_sample"] != nil || base["22"].(map[string]any)["class_type"] != "RIFE VFI" || integer(conditioning["length"]) != miniMaxH3FrameCount(10) {
		t.Fatal("comparison source is not the expected non-Detailer 10-second MiniMax graph")
	}
	seed, err := fields(base, "10")["noise_seed"].(json.Number).Int64()
	if err != nil {
		t.Fatal("comparison source misses an exact seed")
	}
	width, height := integer(conditioning["width"]), integer(conditioning["height"])
	photo := fields(base, "30")
	photo["image"] = name + "/first.png"
	beforeInterpolation := fields(base, "22")["frames"]
	base["qa_trim_video"] = miniMaxH3Node("ImageFromBatch", map[string]any{"image": beforeInterpolation, "batch_index": 0, "length": 240})
	base["qa_trim_audio"] = miniMaxH3Node("TrimAudioDuration", map[string]any{"audio": ref("16", 0), "start_index": 0, "duration": 10.0})
	output := fields(base, "17")
	output["images"], output["audio"], output["frame_rate"] = ref("qa_trim_video", 0), ref("qa_trim_audio", 0), 24
	output["filename_prefix"], output["save_metadata"], output["crf"] = name+"/baseline", false, 12
	prompt := conditioning["prompt"].(string)
	shared := map[string]any{"source": legacy["1"], "2": base["2"], "3": base["3"], "4": base["4"], "photo": base["30"]}
	fields(legacy, "1")["video"] = name + "/base.mp4"
	input := generationForm{Width: width, Height: height, Positive: prompt, Seed: seed, VideoOutputCRF: 12, VideoV12DetailerQuality: 1080}
	shipping := addMiniMaxV12Detailer(shared, input, ref("source", 0), ref("photo", 0), ref("source", 2), 240, "17", name+"/shipping1080")
	outW, outH := miniMaxDetailerOutputSize(width, height, 1080)
	workW, workH := (outW+31)/32*32, (outH+31)/32*32
	fields(legacy, "3")["amount"] = miniMaxH3FrameCount(10) - 240
	fields(legacy, "8")["mode.width"], fields(legacy, "8")["mode.height"] = workW, workH
	fields(legacy, "10")["image"] = name + "/first.png"
	guide := fields(legacy, "11")
	guide["width"], guide["height"], guide["prompt"] = workW, workH, prompt
	fields(legacy, "22")["seed"] = seed
	fields(legacy, "17")["filename_prefix"] = name + "/detailer"
	fields(legacy, "17")["save_metadata"] = false
	fields(legacy, "5")["vae_name"], fields(legacy, "6")["vae_name"], fields(legacy, "9")["clip_name"] = fields(base, "3")["vae_name"], fields(base, "4")["vae_name"], fields(base, "2")["clip_name"]
	fields(legacy, "15")["unet_name"] = fields(shipping, "detailer_model")["unet_name"]
	fields(shipping, "17")["save_metadata"] = false
	for variant, graph := range map[string]map[string]any{"baseline": base, "detailer": legacy, "shipping1080": shipping} {
		// Keep exactly the inputs reachable from the single QA save node.
		used := map[string]any{}
		var visit func(string)
		visit = func(id string) {
			if used[id] != nil {
				return
			}
			used[id] = graph[id]
			for _, v := range fields(graph, id) {
				if pair, ok := v.([]any); ok && len(pair) == 2 {
					if link, ok := pair[0].(string); ok && graph[link] != nil {
						visit(link)
					}
				}
			}
		}
		visit("17")
		raw, err := json.Marshal(used)
		if err != nil {
			t.Fatal("could not encode private comparison graph")
		}
		if err := os.WriteFile(filepath.Join(dir, variant+".json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	shape, _ := json.Marshal([2]int{outW, outH})
	if err := os.WriteFile(filepath.Join(dir, "comparison-size.json"), shape, 0600); err != nil {
		t.Fatal(err)
	}
}
