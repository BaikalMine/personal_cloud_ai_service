package gateway

import (
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"ai-access-gateway/internal/mediaprobe"
	"ai-access-gateway/internal/promptassistant"
)

func TestWithInputVideoDistinguishesStorageErrors(t *testing.T) {
	for _, tt := range []struct {
		name, contentLength, body, want string
		status                          int
	}{
		{"missing", "", "", "недоступен в хранилище", http.StatusNotFound},
		{"empty", "0", "", "видеореференс пуст", http.StatusOK},
		{"over limit", strconv.Itoa(mediaprobe.MaxInputBytes + 1), "", "превышает 512 МБ", http.StatusOK},
		{"truncated transfer", "1024", "partial body", "не удалось дочитать", http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tt.contentLength != "" {
					w.Header().Set("Content-Length", tt.contentLength)
				}
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			defer upstream.Close()
			base, _ := url.Parse(upstream.URL)
			spool := t.TempDir()
			a := &App{cfg: Config{ComfyUIUpstream: base, MediaSpoolDir: spool}}
			err := a.withInputVideo(context.Background(), "test/reference.mp4", func(context.Context, string, string) error {
				t.Fatal("invalid input reached the decoder")
				return nil
			})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
			if entries, err := os.ReadDir(spool); err != nil || len(entries) != 0 {
				t.Fatalf("temporary input not cleaned up: %v, %v", entries, err)
			}
		})
	}
}

type videoPaddingReader struct{}

func (videoPaddingReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestPrepareAssistantVideoUsesDiskSpoolForLargeReference(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native video probing requires Linux")
	}
	spool := t.TempDir()
	if parent := os.Getenv("TEST_VIDEO_SPOOL_DIR"); parent != "" {
		var err error
		spool, err = os.MkdirTemp(parent, "test-assistant-video-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Remove(spool) })
	}
	source := filepath.Join(t.TempDir(), "reference.mp4")
	cmd := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=160x96:r=24", "-t", "2", "-c:v", "libx264", "-threads", "1", "-pix_fmt", "yuv420p", source)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make fixture: %v %s", err, out)
	}
	video, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	const referenceSize = 19_248_330
	paddingSize := referenceSize - len(video)
	var header [8]byte
	binary.BigEndian.PutUint32(header[:4], uint32(paddingSize))
	copy(header[4:], "free")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Length", strconv.Itoa(referenceSize))
		_, _ = w.Write(video)
		_, _ = w.Write(header[:])
		_, _ = io.CopyN(w, videoPaddingReader{}, int64(paddingSize-len(header)))
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)
	a := &App{cfg: Config{ComfyUIUpstream: base, MediaSpoolDir: spool, SessionSecret: "test-assistant-video-namespace-secret"}}
	userID := int64(42)
	r := httptest.NewRequest(http.MethodPost, "/generate/prompt-assistant/jobs", nil)
	r.Form = url.Values{
		"generation_workflow": {aiHubWorkflowID}, "aihub_match_duration": {"true"},
		"input_video": {comfyUploadNamespace(a.comfyClientID(userID)) + "/reference.mp4"},
	}
	input := promptassistant.VideoContext{DurationSeconds: 5}
	if err := a.prepareAssistantVideo(context.Background(), userID, r, &input); err != nil {
		t.Fatal(err)
	}
	if !input.VideoReference || input.DurationSeconds != 2 || len(input.VideoStoryboards) != 1 || len(input.VideoStoryboards[0]) == 0 || len(input.VideoStoryboardTimes[0]) != 8 {
		t.Fatal("assistant did not prepare the expected two-second storyboard")
	}
	if entries, err := os.ReadDir(spool); err != nil || len(entries) != 0 {
		t.Fatalf("temporary input not cleaned up: %v, %v", entries, err)
	}
}

func TestPrepareAssistantVideoReferenceRegression(t *testing.T) {
	file := os.Getenv("TEST_ASSISTANT_VIDEO_REFERENCE")
	if file == "" {
		t.Skip("optional read-only media regression fixture")
	}
	spool, err := os.MkdirTemp(os.Getenv("TEST_VIDEO_SPOOL_DIR"), "assistant-reference-regression-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(spool)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeFile(w, r, file)
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)
	a := &App{cfg: Config{ComfyUIUpstream: base, MediaSpoolDir: spool, SessionSecret: "test-assistant-video-namespace-secret"}}
	userID := int64(42)
	r := httptest.NewRequest(http.MethodPost, "/generate/prompt-assistant/jobs", nil)
	r.Form = url.Values{
		"generation_workflow": {aiHubWorkflowID}, "aihub_match_duration": {"true"},
		"input_video": {comfyUploadNamespace(a.comfyClientID(userID)) + "/reference.mp4"},
	}
	var input promptassistant.VideoContext
	if err := a.prepareAssistantVideo(context.Background(), userID, r, &input); err != nil {
		t.Fatal(err)
	}
	if !input.VideoReference || input.VideoSampleDuration <= 15 || input.VideoSampleDuration >= 15.125 || len(input.VideoStoryboards) != 5 {
		t.Fatal("the reported reference did not produce its five storyboard pages")
	}
	for i, page := range input.VideoStoryboards {
		if len(page) == 0 || len(input.VideoStoryboardTimes[i]) != 12 {
			t.Fatal("an incomplete storyboard page was returned")
		}
	}
}

func TestPrepareMiniMaxAssistantVideoBoundsStoryboardToSelectedWindow(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native video probing requires Linux")
	}
	spool := t.TempDir()
	source := filepath.Join(t.TempDir(), "motion.mp4")
	cmd := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=160x96:r=24", "-t", "6", "-c:v", "libx264", "-threads", "1", "-pix_fmt", "yuv420p", source)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make fixture: %v %s", err, out)
	}
	var reads atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeFile(w, r, source)
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)
	a := &App{cfg: Config{ComfyUIUpstream: base, MediaSpoolDir: spool, SessionSecret: "test-fragment-namespace-secret"}}
	userID := int64(42)
	r := httptest.NewRequest(http.MethodPost, "/generate/prompt-assistant/jobs", nil)
	r.Form = url.Values{
		"generation_workflow": {"minimax-h3-video"}, "input_video": {comfyUploadNamespace(a.comfyClientID(userID)) + "/motion.mp4"},
		"video_reference_start": {"4.25"}, "video_reference_duration": {"5"},
	}
	v := promptassistant.VideoContext{Mode: "references", DurationSeconds: 5}
	if err := a.prepareAssistantVideo(context.Background(), userID, r, &v); err != nil {
		t.Fatal(err)
	}
	if !v.VideoReference || v.VideoStart != 4.25 || v.VideoSampleDuration != 1.75 || len(v.VideoStoryboardTimes) != 1 || len(v.VideoStoryboardTimes[0]) != 7 || v.VideoStoryboardTimes[0][0] != 4.25 || v.VideoStoryboardTimes[0][6] != 5.75 || len(v.VideoStoryboards) != 1 || reads.Load() != 1 {
		t.Fatalf("unexpected reference window: %v + %v, pages %v, reads %d", v.VideoStart, v.VideoSampleDuration, v.VideoStoryboardTimes, reads.Load())
	}
	r.Form.Set("video_reference_start", "6")
	if err := a.prepareAssistantVideo(context.Background(), userID, r, &v); err == nil {
		t.Fatal("accepted a reference window beyond the end of the video")
	}
	r.Form.Set("video_match_reference_duration", "true")
	r.Form.Set("video_reference_duration", "1")
	whole := promptassistant.VideoContext{Mode: "references", DurationSeconds: 5}
	if err := a.prepareAssistantVideo(context.Background(), userID, r, &whole); err != nil {
		t.Fatal(err)
	}
	if whole.VideoStart != 0 || whole.VideoSampleDuration != 6 || whole.DurationSeconds != 6 || len(whole.VideoStoryboardTimes) != 2 || len(whole.VideoStoryboardTimes[1]) != 12 || whole.VideoStoryboardTimes[1][11] != 5.75 || reads.Load() != 3 {
		t.Fatalf("match duration reused the stale fragment: %v + %v, pages %v, reads %d", whole.VideoStart, whole.VideoSampleDuration, whole.VideoStoryboardTimes, reads.Load())
	}
	if entries, err := os.ReadDir(spool); err != nil || len(entries) != 0 {
		t.Fatalf("temporary input not cleaned up: %v, %v", entries, err)
	}
}
