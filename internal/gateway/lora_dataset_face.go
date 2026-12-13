package gateway

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"io"
	"math"
	"os/exec"
	"runtime"
	"strconv"
	"time"

	"ai-access-gateway/internal/domain"
	xdraw "golang.org/x/image/draw"
)

//go:embed lora_dataset_face.py
var localCascadeScript string

var cascadeSlot = make(chan struct{}, 1)

type cascadeHit struct {
	Count int
	Box   [4]int
}

// MeasureLoraDatasetFrame adds opt-in local character QC to the ordinary image checks.
func MeasureLoraDatasetFrame(ctx context.Context, source image.Image, character bool) loraDatasetQuality {
	q := MeasureLoraDatasetQuality(source)
	if character {
		f := measureLoraFace(ctx, source, detectLocalFaces)
		q.Face = &f
	}
	return q
}

func detectLocalFaces(ctx context.Context, gray *image.Gray) (cascadeHit, bool) {
	select {
	case cascadeSlot <- struct{}{}:
		defer func() { <-cascadeSlot }()
	default:
		return cascadeHit{}, false
	}
	python := "python3"
	if runtime.GOOS == "windows" {
		python = "python"
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// Fixed local program and numeric dimensions only. No filenames, metadata,
	// captions or credentials belong on the command line or in diagnostics.
	cmd := exec.CommandContext(ctx, python, "-I", "-B", "-c", localCascadeScript,
		strconv.Itoa(gray.Bounds().Dx()), strconv.Itoa(gray.Bounds().Dy()))
	cmd.Stdin = bytes.NewReader(gray.Pix)
	cmd.Stderr = io.Discard
	out, err := cmd.Output()
	if err != nil {
		return cascadeHit{}, false
	}
	var result struct {
		Count *int
		Box   [4]int
	}
	if json.Unmarshal(out, &result) != nil || result.Count == nil || *result.Count < 0 {
		return cascadeHit{}, false
	}
	return cascadeHit{*result.Count, result.Box}, true
}

func measureLoraFace(ctx context.Context, source image.Image, detect func(context.Context, *image.Gray) (cascadeHit, bool)) domain.LoraFaceQuality {
	missing := domain.LoraFaceQuality{Status: "unavailable"}
	if ctx.Err() != nil {
		return missing
	}
	b := source.Bounds()
	scale := math.Min(1, 640/float64(max(b.Dx(), b.Dy())))
	w, h := max(1, int(float64(b.Dx())*scale)), max(1, int(float64(b.Dy())*scale))
	gray := image.NewGray(image.Rect(0, 0, w, h))
	draw.Draw(gray, gray.Bounds(), image.White, image.Point{}, draw.Src)
	xdraw.ApproxBiLinear.Scale(gray, gray.Bounds(), source, b, draw.Over, nil)
	defer clear(gray.Pix)
	hit, ok := detect(ctx, gray)
	if !ok || ctx.Err() != nil || hit.Count < 0 {
		return missing
	}
	f := domain.LoraFaceQuality{Status: "checked", Count: hit.Count}
	if hit.Count == 0 {
		return f
	}
	x, y, width, height := hit.Box[0], hit.Box[1], hit.Box[2], hit.Box[3]
	if x < 0 || y < 0 || width < 3 || height < 3 || x > w-width || y > h-height {
		return missing
	}
	roi := image.Rect(x*b.Dx()/w, y*b.Dy()/h, (x+width)*b.Dx()/w, (y+height)*b.Dy()/h).Add(b.Min)
	f.ShortSide = min(roi.Dx(), roi.Dy())
	scale = math.Min(1, 128/float64(max(roi.Dx(), roi.Dy())))
	crop := image.NewRGBA(image.Rect(0, 0, max(3, int(float64(roi.Dx())*scale)), max(3, int(float64(roi.Dy())*scale))))
	defer clear(crop.Pix)
	draw.Draw(crop, crop.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	xdraw.ApproxBiLinear.Scale(crop, crop.Bounds(), source, roi, draw.Over, nil)
	f.DetailScore = math.Round(loraDetailVariance(crop)*100) / 100
	return f
}
