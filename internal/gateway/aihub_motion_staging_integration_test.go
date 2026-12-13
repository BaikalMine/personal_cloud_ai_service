package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAIHubMotionStagingPreflightChecksOwnedStorage(t *testing.T) {
	f := newDispatchFixture(t)
	ctx := context.Background()
	var photo bytes.Buffer
	if err := png.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(t.TempDir(), "movement.mp4")
	cmd := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "color=size=160x90:rate=24", "-t", "5.25", "-c:v", "libx264", "-threads", "1", "-pix_fmt", "yuv420p", filename)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("video fixture: %v %s", err, out)
	}
	clip, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	namespace := comfyUploadNamespace(f.app.comfyClientID(f.user.ID))
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/view" || q.Get("subfolder") != namespace || q.Get("type") != "input" {
			t.Error("preflight called an unexpected route")
			http.NotFound(w, r)
			return
		}
		switch q.Get("filename") {
		case "character.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(photo.Bytes())
		case "movement.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write(clip)
		default:
			t.Error("preflight requested an unapproved asset")
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	f.app.cfg.ComfyUIUpstream, _ = url.Parse(server.URL)
	sha := func(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
	for _, asset := range []struct {
		id, name string
		value    []byte
	}{
		{strings.Repeat("a", 32), "character.png", photo.Bytes()},
		{strings.Repeat("b", 32), "movement.mp4", clip},
	} {
		if _, err := f.db.Exec(`INSERT INTO comfy_input_assets(id,user_id,filename,subfolder,size_bytes,content_hash,state,expires_at)
		VALUES($1,$2,$3,$4,$5,$6,'stored',$7)`, asset.id, f.user.ID, asset.name, namespace, len(asset.value), sha(asset.value), time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	seed := int64(42)
	approved := motionStagingSource{Image: namespace + "/character.png", Video: namespace + "/movement.mp4", ImageHash: sha(photo.Bytes()), VideoHash: sha(clip), Seed: &seed}
	source, err := resolveMotionStagingSource(ctx, f.app, f.user.ID, approved)
	if err != nil || source.Media.Width != 160 || source.Media.Height != 90 || source.Seed != seed || calls.Load() != 2 {
		t.Fatalf("valid fixture not resolved with two reads: %v", err)
	}
	for _, tc := range []struct {
		name  string
		owner int64
		input motionStagingSource
		reads int32
	}{
		{"other owner", f.user.ID + 1, approved, 0},
		{"wrong photo hash", f.user.ID, motionStagingSource{Image: approved.Image, Video: approved.Video, ImageHash: strings.Repeat("c", 64), VideoHash: approved.VideoHash, Seed: &seed}, 1},
		{"wrong video hash", f.user.ID, motionStagingSource{Image: approved.Image, Video: approved.Video, ImageHash: approved.ImageHash, VideoHash: strings.Repeat("c", 64), Seed: &seed}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := calls.Load()
			if _, err := resolveMotionStagingSource(ctx, f.app, tc.owner, tc.input); err == nil || calls.Load()-before != tc.reads {
				t.Fatalf("preflight did not stop after %d expected reads: %v", tc.reads, err)
			}
		})
	}
	if _, err := f.db.Exec(`UPDATE comfy_input_assets SET expires_at=now()-interval '1 second' WHERE filename='movement.mp4'`); err != nil {
		t.Fatal(err)
	}
	before := calls.Load()
	if _, err := resolveMotionStagingSource(ctx, f.app, f.user.ID, approved); err == nil || calls.Load() != before {
		t.Fatalf("expired upload must be rejected without contacting ComfyUI: %v", err)
	}
}
