package gateway

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"os"
	"testing"
)

func TestLoraDatasetFacePackagedCascade(t *testing.T) {
	if os.Getenv("LORA_QC_REQUIRE_CASCADE") != "1" {
		t.Skip("requires a runtime packaged with OpenCV and the cascade")
	}
	q := MeasureLoraDatasetFrame(t.Context(), image.NewGray(image.Rect(0, 0, 320, 320)), true)
	if !q.Valid() || q.Face == nil || q.Face.Status != "checked" || q.Face.Count != 0 {
		t.Fatalf("real cascade on synthetic blank frame: %+v", q.Face)
	}
}

func TestLoraDatasetFaceRegion(t *testing.T) {
	b := image.Rect(20, 30, 1300, 670)
	img := image.NewRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if (x/4+y/4)%2 == 0 {
				img.Set(x, y, color.White)
			} else {
				img.Set(x, y, color.Black)
			}
		}
	}
	detect := func(_ context.Context, g *image.Gray) (cascadeHit, bool) {
		if g.Bounds().Size() != image.Pt(640, 320) {
			t.Fatal(g.Bounds())
		}
		return cascadeHit{2, [4]int{100, 80, 60, 40}}, true
	}
	sharp := measureLoraFace(t.Context(), img, detect)
	draw.Draw(img, image.Rect(200, 160, 320, 240).Add(b.Min), image.White, image.Point{}, draw.Src)
	flat := measureLoraFace(t.Context(), img, detect)
	if !flat.Valid() || flat.Count != 2 || flat.ShortSide != 80 || flat.DetailScore != 0 || sharp.DetailScore < 12 {
		t.Fatalf("regional measures sharp=%+v flat=%+v", sharp, flat)
	}
}

func TestLoraDatasetFaceUnavailableIsNotZero(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 256, 256))
	t.Setenv("PATH", t.TempDir())
	q := MeasureLoraDatasetFrame(t.Context(), img, true)
	if !q.Valid() || !q.LowDetail || q.Face == nil || q.Face.Status != "unavailable" {
		t.Fatal("missing local runtime lost advisory status or base metrics")
	}
	if MeasureLoraDatasetFrame(t.Context(), img, false).Face != nil {
		t.Fatal("face QC without character opt-in")
	}
	none := measureLoraFace(t.Context(), img, func(context.Context, *image.Gray) (cascadeHit, bool) { return cascadeHit{}, true })
	if !none.Valid() || none.Status != "checked" || none.Count != 0 {
		t.Fatal(none)
	}
	bad := measureLoraFace(t.Context(), img, func(context.Context, *image.Gray) (cascadeHit, bool) {
		return cascadeHit{1, [4]int{200, 200, 100, 100}}, true
	})
	if bad.Status != "unavailable" {
		t.Fatal(bad)
	}
}
