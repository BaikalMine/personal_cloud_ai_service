package thumbnail

import (
	"bytes"
	"context"
	"image/png"
	"math"
	"path/filepath"
	"testing"
)

func TestStoryboardSequenceBounds(t *testing.T) {
	for _, v := range [][2]float64{{-1, 5}, {601, 5}, {0, 0}, {0, 30.01}, {math.NaN(), 5}, {0, math.Inf(1)}} {
		if _, err := StoryboardSequence(context.Background(), "missing", "video/mp4", v[0], v[1]); err == nil {
			t.Fatal("invalid bounds accepted")
		}
	}
}

func TestStoryboardSequenceChronology(t *testing.T) {
	requireCodec(t)
	file := filepath.Join(t.TempDir(), "sequence.mp4")
	ffmpegFixture(t, "-f", "lavfi", "-i", "testsrc2=size=160x240:rate=24", "-t", "31", "-c:v", "libx264", "-threads", "1", file)
	for _, tc := range []struct {
		duration float64
		count    int
	}{{3.1, 12}, {3.2, 13}, {30, 120}} {
		pages, err := StoryboardSequence(context.Background(), file, "video/mp4", .5, tc.duration)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, page := range pages {
			config, err := png.DecodeConfig(bytes.NewReader(page.Image))
			if err != nil || config.Width != 1280 || config.Height != 960 {
				t.Fatal("invalid page", err)
			}
			for _, at := range page.Times {
				if at != .5+float64(count)/4 {
					t.Fatal("incorrect time", at)
				}
				count++
			}
		}
		if count != tc.count || len(pages) != (count+11)/12 {
			t.Fatal("missing samples", count, len(pages))
		}
	}
}

func TestStoryboardSequenceDoesNotSeekIntoSubsampleTail(t *testing.T) {
	requireCodec(t)
	file := filepath.Join(t.TempDir(), "short-tail.mp4")
	ffmpegFixture(t, "-f", "lavfi", "-i", "testsrc2=size=160x240:rate=30", "-t", "15", "-c:v", "libx264", "-threads", "1", file)
	pages, err := StoryboardSequence(context.Background(), file, "video/mp4", 0, 15.021333)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 5 || len(pages[4].Times) != 12 || pages[4].Times[11] != 14.75 {
		t.Fatal("an incomplete sampling interval must not add a sixth page")
	}
}
