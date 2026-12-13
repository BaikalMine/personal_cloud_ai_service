package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestKreaYOLOBoxSAM(t *testing.T) {
	dir := os.Getenv("KREA_COMPARISON_APPROVED_OUTPUT")
	if dir == "" {
		t.Skip("explicit opt-in real GPU test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	app, owner := openFencedComparison(t, ctx)
	catalog := app.harnessUltraExecutorCatalog(ctx)
	if !catalog.Online {
		t.Fatal("ComfyUI catalog is unavailable")
	}
	data, err := os.ReadFile(filepath.Join(dir, "yolo-only.json"))
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Models map[string]struct {
			Task  string
			Cases map[string]struct {
				Width, Height int
				Detections    []struct{ Box [4]int }
			}
		}
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	id, err := kreaComparisonUUID()
	if err != nil {
		t.Fatal(err)
	}
	node := func(kind string, inputs map[string]any) map[string]any {
		return map[string]any{"class_type": kind, "inputs": inputs}
	}
	link := func(n string, output int) []any { return []any{n, output} }
	v := kreaLiveVariant{name: "yolo-box-sam3", id: id, data: map[string]any{
		"sam-model": node("ImageOnlyCheckpointLoader", map[string]any{"ckpt_name": "sam3.1_multiplex_fp16.safetensors"}),
	}}
	cases := []string{"front-full", "three-quarter", "covered", "known-positive", "opaque-jacket"}
	models := []string{"breast-v4.2", "nipples", "vagina-v2.6", "vagina-v3.2", "vagina-v4.2", "pussy"}
	for _, name := range cases {
		v.data[name+"-input"] = node("LoadImage", map[string]any{"image": "pro-grade-sam-qa/yolo-" + name + ".png"})
	}
	for _, name := range models {
		model, ok := report.Models[name]
		if !ok || model.Task != "bbox" || len(model.Cases) != len(cases) {
			t.Fatalf("missing distinct YOLO bbox result: %s", name)
		}
		for _, label := range cases {
			c := model.Cases[label]
			if c.Width < 1 || c.Height < 1 || len(c.Detections) > 20 {
				t.Fatalf("unexpected detection record for %s / %s", label, name)
			}
			for i, d := range c.Detections {
				x, y, x2, y2 := d.Box[0], d.Box[1], d.Box[2], d.Box[3]
				if x < 0 || y < 0 || x2 <= x || y2 <= y || x2 > c.Width || y2 > c.Height {
					t.Fatalf("invalid box for %s / %s", label, name)
				}
				prefix := fmt.Sprintf("%s-%s-%d", label, name, i)
				v.data[prefix+"-box"] = node("PrimitiveBoundingBox", map[string]any{"x": x, "y": y, "width": x2 - x, "height": y2 - y})
				v.data[prefix+"-sam"] = node("SAM3_Detect", map[string]any{
					"model": link("sam-model", 0), "image": link(label+"-input", 0), "bboxes": link(prefix+"-box", 0),
					"threshold": 0.5, "refine_iterations": 2, "individual_masks": false,
				})
				v.data[prefix+"-image"] = node("MaskToImage", map[string]any{"mask": link(prefix+"-sam", 0)})
				v.data[prefix+"-save"] = node("SaveImage", map[string]any{
					"images": link(prefix+"-image", 0), "filename_prefix": "harness-ultra/" + id + "/" + prefix,
				})
				v.outputs = append(v.outputs, kreaLiveOutput{prefix + "-save", prefix + "-sam-mask", c.Width, c.Height})
			}
		}
	}
	if len(v.outputs) == 0 {
		t.Fatal("no YOLO boxes to refine")
	}
	if issues := validateComfyPrompt(catalog.ObjectInfo.Schema, v.data); len(issues) > 0 {
		t.Fatalf("live SAM bbox schema: %+v", issues)
	}
	fmt.Printf("SAM %d YOLO boxes, no text prompt or pelvis restriction\n", len(v.outputs))
	raw, err := json.Marshal(v.data)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "submitted-graph.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if !runKreaComparisonVariant(t, ctx, app, owner, dir, v) {
		t.Fatal("YOLO plus SAM did not settle via Gateway")
	}
}
