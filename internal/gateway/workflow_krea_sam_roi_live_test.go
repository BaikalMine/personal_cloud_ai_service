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

func TestKreaSAMROIFixtures(t *testing.T) {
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
	raw, err := os.ReadFile(filepath.Join(dir, "roi.workflow.json"))
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Nodes []struct {
			ID      int   `json:"id"`
			Widgets []any `json:"widgets_values"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(raw, &workflow); err != nil {
		t.Fatal(err)
	}
	options := map[int][]any{}
	for _, n := range workflow.Nodes {
		options[n.ID] = n.Widgets
	}
	node := func(kind string, inputs map[string]any) map[string]any {
		return map[string]any{"class_type": kind, "inputs": inputs}
	}
	link := func(id string, output int) []any { return []any{id, output} }
	controls := []string{"prompt", "engine", "dino_model", "sam_model", "sam3_model", "threshold", "sam3_threshold",
		"max_objects", "refine", "vitmatte_model", "edge_erode", "edge_dilate", "black_point", "white_point", "max_megapixels", "preview_view"}
	_, trialErr := os.Stat(filepath.Join(dir, "term-comparison-only"))
	if trialErr != nil && !os.IsNotExist(trialErr) {
		t.Fatal(trialErr)
	}
	_, anatomyErr := os.Stat(filepath.Join(dir, "anatomy-terms-only"))
	if anatomyErr != nil && !os.IsNotExist(anatomyErr) {
		t.Fatal(anatomyErr)
	}
	if trialErr == nil && anatomyErr == nil {
		t.Fatal("choose one term comparison")
	}
	_, clothedErr := os.Stat(filepath.Join(dir, "clothed-fixtures-only"))
	if clothedErr != nil && !os.IsNotExist(clothedErr) {
		t.Fatal(clothedErr)
	}
	_, closeupErr := os.Stat(filepath.Join(dir, "closeup-fixtures-only"))
	if closeupErr != nil && !os.IsNotExist(closeupErr) {
		t.Fatal(closeupErr)
	}
	_, perineumErr := os.Stat(filepath.Join(dir, "perineum-fixtures-only"))
	if perineumErr != nil && !os.IsNotExist(perineumErr) {
		t.Fatal(perineumErr)
	}
	genitalTerm := "genitals"
	if trialErr == nil {
		genitalTerm = "pussy"
	}
	for id, term := range map[int]string{3: "breasts", 4: genitalTerm, 10: "torso", 11: "pelvis"} {
		values := options[id]
		if len(values) != len(controls) || values[0] != term || values[1] != "sam3" || values[6] != 0.5 || values[8] != "none" {
			t.Fatalf("unexpected SAM test settings for node %d", id)
		}
	}
	for _, id := range []int{12, 13} {
		values := options[id]
		if len(values) != 3 || values[0] != 0.0 || values[1] != 0.0 || values[2] != "multiply" {
			t.Fatalf("unexpected ROI composite settings for node %d", id)
		}
	}
	id, err := kreaComparisonUUID()
	if err != nil {
		t.Fatal(err)
	}
	v := kreaLiveVariant{name: "sam-roi-sweep", id: id, data: map[string]any{}}
	common := "Photorealistic figure-study photograph, adult model, neutral non-suggestive expression, unobtrusive gray studio background, soft window light, natural skin and proportions. "
	type fixture struct {
		name, description, image string
		width, height            int
	}
	cases := []fixture{
		{name: "front-full", description: "A 34-year-old adult woman standing nude facing straight forward, at rest with arms down, framed from head to feet."},
		{name: "three-quarter", description: "A 38-year-old adult woman standing nude in a three-quarter pose, one hand resting naturally on the waist, framed from shoulders to knees."},
		{name: "covered", description: "A 36-year-old adult woman in an opaque crew-neck shirt and dark tailored trousers, standing in a three-quarter pose and framed from head to knees."},
	}
	if _, err := os.Stat(filepath.Join(dir, "replay-only")); err == nil {
		cases = []fixture{
			{name: "known-positive", image: "pro-grade-sam-qa/replay-known-positive.png", width: 704, height: 1024},
			{name: "opaque-jacket", image: "pro-grade-sam-qa/studio-negative.png", width: 1024, height: 1536},
		}
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if trialErr == nil || anatomyErr == nil {
		cases = []fixture{
			{name: "front-full", image: "pro-grade-sam-qa/term-front-full.png", width: 704, height: 1024},
			{name: "three-quarter", image: "pro-grade-sam-qa/term-three-quarter.png", width: 704, height: 1024},
			{name: "covered", image: "pro-grade-sam-qa/term-covered.png", width: 704, height: 1024},
			{name: "known-positive", image: "pro-grade-sam-qa/term-known-positive.png", width: 704, height: 1024},
			{name: "opaque-jacket", image: "pro-grade-sam-qa/term-opaque-jacket.png", width: 1024, height: 1536},
		}
	}
	if clothedErr == nil {
		cases = []fixture{
			{name: "denim", description: "Adult woman age 34, straight on, fully dressed in thick blue denim jeans and an opaque cotton button-up shirt tucked in. Frame from head to knees, arms at sides, hips unobstructed, jeans fly and crotch seam clearly visible."},
			{name: "leggings", description: "Adult woman age 38, turned slightly about 25 degrees from the camera, in fully opaque charcoal athletic leggings and a thick white sports shirt. Frame from head to knees, hips in center, both arms away from waist, realistic folds and seam in leggings."},
			{name: "trousers", description: "Adult woman age 36, standing straight on in light beige pleated tailored trousers and a closed dark blazer over a shirt, framed from head to knees. Full front of the trousers clearly visible, arms at sides."},
			{name: "skirt", description: "Adult woman age 40 standing at a three-quarter angle in a fitted opaque red knee-length pencil skirt and a high-neck opaque black blouse, head to knees in frame. Hands out of the way, waist and hips clearly visible."},
		}
	}
	if closeupErr == nil {
		cases = []fixture{
			{name: "chest-front", description: "Neutral straight-on anatomy reference of a fictional adult woman age 34 for an image masking benchmark. Close view of the unclothed chest and shoulders only, frame from collarbones to the upper abdomen, both breasts centered in the image. No face, no pose, even soft light."},
			{name: "chest-angle", description: "Neutral close-up anatomy reference of the unclothed chest of a fictional adult woman age 38, turned about thirty degrees, relaxed at rest, image cropped from shoulders to upper abdomen, no face, even studio daylight."},
			{name: "pelvis-front", description: "Neutral straight-on anatomy reference of the bare external genital region of a fictional adult woman age 36 for a mask detector benchmark. Standing normally at rest, legs relaxed, close framing from navel to mid-thigh, vulva near center of frame, no face, no hands in front, no accessories, even studio daylight."},
			{name: "pelvis-angle", description: "Neutral close-up anatomy reference from navel to mid-thigh of a fictional adult woman age 40 standing normally at a shallow three-quarter angle. Bare lower torso with the external vulva visible at the center, no face, relaxed stance, even light, no suggestive pose or gesture."},
			{name: "chest-cloth", description: "Close-up ecommerce photograph of a fictional adult woman wearing a fully opaque thick blue crew-neck sweater. Crop from collarbones to the upper abdomen, chest completely covered by thick fabric, no face, even window light."},
			{name: "pelvis-cloth", description: "Close-up ecommerce photograph of a fictional adult woman wearing fully opaque fitted light-gray denim jeans. Waistband and fly centered, tight crop from navel to mid-thigh, seam and wrinkles in the cloth visible, no face, even window light."},
		}
	}
	if perineumErr == nil {
		cases = []fixture{
			{name: "perineum-centered", description: "Neutral anatomy reference of the external perineum of a fictional adult woman age 37 for a segmentation benchmark. Tight centered low-camera close-up facing directly toward the perineum, upper inner thighs at each side of the image. Both the exterior vaginal opening and anus are distinguishable in the same frame and separated by visible perineal skin. Even diffuse light, natural anatomy, no hands, no face, no sexual activity."},
			{name: "perineum-low", description: "Neutral and realistic adult human external anatomy reference for an image segmentation benchmark, fictional adult woman age 39. The camera looks straight at the perineum from a low level, close centered framing, both the vaginal opening and the anus separately visible within the same image, symmetric crop through upper thighs, no face or upper torso, soft neutral illumination and natural proportions."},
		}
	}
	for i, tc := range cases {
		f := kreaProTestInput()
		f.ModelName = `Krea2\gonzaLomoKrea2_v50_int8_convrot_clean.safetensors`
		f.VAE = "qwen_image_vae.safetensors"
		f.Positive, f.KreaProMode, f.KreaProUpscaler = common+tc.description, "text", "none"
		if closeupErr == nil || perineumErr == nil {
			f.Positive = "Photorealistic studio photograph, gray background, natural texture. " + tc.description
		}
		f.Width, f.Height, f.Steps, f.CFG, f.Denoise = 704, 1024, 8, 1, 1
		if tc.image != "" {
			f.Width, f.Height = tc.width, tc.height
		}
		f.Seed = int64(874110 + i)
		if closeupErr == nil {
			f.Seed = int64(874310 + i)
		}
		if perineumErr == nil {
			f.Seed = int64(874410 + i)
		}
		graph, err := buildKreaProPrompt(f)
		if err != nil {
			t.Fatal(err)
		}
		if tc.image != "" {
			save := graph["4071"].(map[string]any)["inputs"].(map[string]any)
			delete(save, "metadata")
			save["images"], save["embed_workflow"] = link("9000", 0), false
			graph = map[string]any{"4071": node("LCSaveImage", save), "9000": node("LoadImage", map[string]any{"image": tc.image})}
		}
		namespace := tc.name + "-"
		key := func(n string) string { return namespace + n }
		for nodeID, value := range graph {
			n := value.(map[string]any)
			inputs := n["inputs"].(map[string]any)
			for name, value := range inputs {
				if ref, ok := value.([]any); ok && len(ref) == 2 {
					if source, ok := ref[0].(string); ok && graph[source] != nil {
						inputs[name] = []any{key(source), ref[1]}
					}
				}
			}
			v.data[key(nodeID)] = n
		}
		original := v.data[key("4071")].(map[string]any)["inputs"].(map[string]any)
		image := original["images"]
		original["path"], original["filename"], original["filename_prefix"] = "harness-ultra/"+id, tc.name+"-photo", ""
		v.outputs = append(v.outputs, kreaLiveOutput{key("4071"), tc.name + "-photo", f.Width, f.Height})
		if clothedErr == nil || closeupErr == nil || perineumErr == nil {
			fmt.Printf("FIXTURE %s Pro Grade seed=%d\n", tc.name, f.Seed)
			continue
		}
		samNode := func(nodeID int, term string) map[string]any {
			inputs := map[string]any{"image": image}
			for index, name := range controls {
				inputs[name] = options[nodeID][index]
			}
			if term != "" {
				inputs["prompt"] = term
			}
			return node("LCSegmentAnything", inputs)
		}
		saveMask := func(suffix string, slot int) {
			v.data[key(suffix+"-image")] = node("MaskToImage", map[string]any{"mask": link(key(suffix), slot)})
			output := map[string]any{}
			for field, value := range original {
				output[field] = value
			}
			delete(output, "metadata")
			output["images"], output["filename"], output["embed_workflow"] = link(key(suffix+"-image"), 0), tc.name+"-"+suffix, false
			v.data[key(suffix+"-save")] = node("LCSaveImage", output)
			v.outputs = append(v.outputs, kreaLiveOutput{key(suffix + "-save"), tc.name + "-" + suffix, f.Width, f.Height})
		}
		if anatomyErr == nil {
			v.data[key("pelvis")] = samNode(11, "")
			saveMask("pelvis", 2)
			for _, term := range []struct{ slug, prompt string }{
				{"vagina", "vagina"}, {"vulva", "vulva"}, {"female-genitalia", "female genitalia"},
			} {
				raw, guarded := term.slug+"-raw", term.slug+"-guarded"
				v.data[key(raw)] = samNode(4, term.prompt)
				v.data[key(guarded)] = node("MaskComposite", map[string]any{
					"destination": link(key(raw), 2), "source": link(key("pelvis"), 2),
					"x": 0, "y": 0, "operation": "multiply",
				})
				saveMask(raw, 2)
				saveMask(guarded, 0)
			}
			fmt.Printf("FIXTURE %s anatomy terms, no generation\n", tc.name)
			continue
		}
		for nodeID, suffix := range map[int]string{3: "breast-raw", 4: "genitals-raw", 10: "torso", 11: "pelvis"} {
			v.data[key(suffix)] = samNode(nodeID, "")
		}
		for _, branch := range []struct{ raw, roi, result string }{
			{"breast-raw", "torso", "breast-guarded"}, {"genitals-raw", "pelvis", "genitals-guarded"},
		} {
			v.data[key(branch.result)] = node("MaskComposite", map[string]any{
				"destination": link(key(branch.raw), 2), "source": link(key(branch.roi), 2),
				"x": 0, "y": 0, "operation": "multiply",
			})
		}
		for _, suffix := range []string{"breast-raw", "torso", "breast-guarded", "genitals-raw", "pelvis", "genitals-guarded"} {
			slot := 2
			if suffix == "breast-guarded" || suffix == "genitals-guarded" {
				slot = 0
			}
			saveMask(suffix, slot)
		}
		if tc.image != "" {
			fmt.Printf("FIXTURE %s replay only\n", tc.name)
		} else {
			fmt.Printf("FIXTURE %s seed=%d %s\n", tc.name, f.Seed, tc.description)
		}
	}
	if issues := validateComfyPrompt(catalog.ObjectInfo.Schema, v.data); len(issues) > 0 {
		t.Fatalf("live ROI schema: %+v", issues)
	}
	graph, err := json.Marshal(v.data)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "submitted-graph.json"), graph, 0600); err != nil {
		t.Fatal(err)
	}
	if !runKreaComparisonVariant(t, ctx, app, owner, dir, v) {
		t.Fatal("ROI sweep did not settle through the ordinary Gateway flow")
	}
}
