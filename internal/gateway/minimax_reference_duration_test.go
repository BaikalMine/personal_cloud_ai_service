package gateway

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
)

func TestMiniMaxReferenceDurationGraph(t *testing.T) {
	for _, tc := range []struct{ target, multiplier, padded int }{
		{24, 1, 124}, {183, 1, 192}, {124, 2, 141}, {720, 2, 736},
	} {
		t.Run(fmt.Sprint(tc), func(t *testing.T) {
			in := aiHubTestInput(t)
			in.PresetID, in.VideoMode, in.ReferenceModel = "minimax-h3-video", miniMaxH3ReferenceMode, "ref.safetensors"
			in.VideoMatchReferenceDuration, in.VideoReferenceOutputFrames = true, tc.target
			in.VideoDurationSeconds, in.VideoReferenceStart, in.VideoReferenceDuration = 5, 3, 2
			in.VideoReferenceAudio = true
			in.VideoRIFEEnabled, in.VideoRIFEMultiplier = tc.multiplier > 1, tc.multiplier
			graph, err := buildMiniMaxH3Prompt(in)
			if err != nil {
				t.Fatal(err)
			}
			fields := func(id string) map[string]any { return graph[id].(map[string]any)["inputs"].(map[string]any) }
			if fields("42")["frame_load_cap"] != tc.target || fields("42")["skip_first_frames"] != 0 ||
				fields("7")["length"] != tc.padded || !reflect.DeepEqual(fields("7")["ref_videos.ref_video_0"], []any{"43", 0}) ||
				!reflect.DeepEqual(fields("7")["ref_video_audios.ref_video_audio_0"], []any{"42", 2}) {
				t.Fatal("the complete source must reach H3 still aligned to its original audio")
			}
			if fields("44")["length"] != tc.target*tc.multiplier || fields("45")["duration"] != float64(tc.target)/24 ||
				fields("17")["frame_rate"] != 24*tc.multiplier || !reflect.DeepEqual(fields("17")["images"], []any{"44", 0}) ||
				!reflect.DeepEqual(fields("17")["audio"], []any{"45", 0}) {
				t.Fatal("mux must use the trimmed video and audio at the selected FPS")
			}
			in.VideoMatchReferenceDuration = false
			graph, err = buildMiniMaxH3Prompt(in)
			if err != nil || graph["43"] != nil || graph["44"] != nil || graph["45"] != nil ||
				fields("42")["frame_load_cap"] != 48 || fields("42")["skip_first_frames"] != 72 {
				t.Fatal("manual trim or its original graph changed", err)
			}
		})
	}
}

func TestMiniMaxReferenceDurationUsesOwnedMP4(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("requires ffmpeg")
	}
	ctx := context.Background()
	filename := filepath.Join(t.TempDir(), "reference.mp4")
	fixture := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "color=c=black:s=64x64:r=24",
		"-frames:v", "183", "-c:v", "libx264", "-threads", "1", "-pix_fmt", "yuv420p", filename)
	if out, err := fixture.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, out)
	}
	a := &App{}
	const owner = 7
	subfolder := comfyUploadNamespace(a.comfyClientID(owner))
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/view" || r.URL.Query().Get("subfolder") != subfolder || r.URL.Query().Get("filename") != "reference.mp4" ||
			r.URL.Query().Get("type") != "input" {
			t.Error("unexpected media fetch", r.URL)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeFile(w, r, filename)
	}))
	defer host.Close()
	a.cfg.ComfyUIUpstream, _ = url.Parse(host.URL)
	a.cfg.MediaSpoolDir = t.TempDir()
	in := generationForm{VideoMode: miniMaxH3ReferenceMode, VideoMatchReferenceDuration: true, InputVideo: subfolder + "/reference.mp4"}
	for _, invalid := range []struct {
		user int64
		long bool
	}{{owner + 1, false}, {owner, true}} {
		in.VideoLongEnabled = invalid.long
		if err := a.resolveMiniMaxReferenceDuration(ctx, invalid.user, &in); err == nil {
			t.Fatal("accepted a foreign upload or a segmented workflow")
		}
	}
	in.VideoLongEnabled = false
	if err := a.resolveMiniMaxReferenceDuration(ctx, owner, &in); err != nil || in.VideoReferenceOutputFrames != 183 || in.VideoDurationSeconds != 8 {
		t.Fatalf("expected server-measured 183 frames, got %d: %v", in.VideoReferenceOutputFrames, err)
	}
	// Synthetic 48 FPS video and muxed audio exercise the same export limit.
	actual := filepath.Join(t.TempDir(), "result.mp4")
	seconds := float64(in.VideoReferenceOutputFrames) / 24
	mux := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "color=c=black:s=64x64:r=48",
		"-f", "lavfi", "-i", "anullsrc=r=48000:cl=mono", "-t", strconv.FormatFloat(seconds, 'f', 4, 64),
		"-c:v", "libx264", "-threads", "1", "-c:a", "aac", "-pix_fmt", "yuv420p", actual)
	if out, err := mux.CombinedOutput(); err != nil {
		t.Fatalf("mux: %v %s", err, out)
	}
	measured, err := probeVideoReferenceDuration(ctx, actual, "video/mp4")
	if err != nil || math.Abs(measured-seconds) > 0.001 {
		t.Fatalf("synthetic output duration = %v, want %v, err=%v", measured, seconds, err)
	}
}
