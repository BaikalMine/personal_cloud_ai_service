package gateway

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/miningagent"
	"ai-access-gateway/internal/security"
	"ai-access-gateway/internal/store"
)

func TestAIHubMotionThroughManagedQuickGeneration(t *testing.T) {
	const (
		identityPrompt = "One adult performer follows the motion track precisely in a stationary full-body shot."
		fastWeights    = "MiniMax/10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors"
		poseWeights    = "MiniMax/MiniMax_H3_Ref2VA_pruned_int8_convrot.safetensors"
		minerToken     = "motion-fixture-mining-token-not-production"
		promptID       = "abcdef0123456789"
	)
	methods := append(motionBenchmarkCases(), motionBenchmarkCase{"native-rtmw", "compact", "none", aiHubPoseTask}, motionBenchmarkCase{"native-depth", "compact", "none", aiHubPoseTask}, motionBenchmarkCase{"native-split", "compact", "none", "motion_transfer"})
	for _, method := range methods {
		t.Run(method.name, func(t *testing.T) {
			f := gpuDispatchFixture(t)
			ctx := context.Background()
			f.app.csrfSigner = security.NewCSRFSigner("motion-fixture-csrf")
			f.app.cfg.MiningFencedCommands = true
			f.app.comfyMemorySlots = make(chan struct{}, 1)
			if _, err := f.db.Exec(`UPDATE users SET pause_mining_for_quick_generation=true, can_generate_video=true WHERE id=$1`, f.user.ID); err != nil {
				t.Fatal(err)
			}
			var err error
			f.user, err = f.app.store.UserByID(ctx, f.user.ID)
			if err != nil {
				t.Fatal(err)
			}
			miner := &fencedTestMiner{}
			miner.running.Store(true)
			agent, err := miningagent.NewFencedServer(minerToken, miner)
			if err != nil {
				t.Fatal(err)
			}
			miningHTTP := httptest.NewServer(agent.Handler())
			t.Cleanup(miningHTTP.Close)
			miningURL, _ := url.Parse(miningHTTP.URL)
			f.app.mining = mining.NewClient(miningURL, minerToken)
			if _, err := f.app.store.CreateMiner(ctx, store.CreateMinerParams{Name: "H3 fixture", ScriptPath: `C:\Mining\motion-fixture.bat`, ProcessName: "fixture.exe", Enabled: true, Default: true, CreatedByUserID: f.user.ID}); err != nil {
				t.Fatal(err)
			}

			clipFile := filepath.Join(t.TempDir(), "motion.mp4")
			ffmpeg := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "color=size=96x160:rate=24", "-t", "5", "-c:v", "libx264", "-threads", "1", "-pix_fmt", "yuv420p", clipFile)
			if output, err := ffmpeg.CombinedOutput(); err != nil {
				t.Fatalf("synthetic video: %v: %s", err, output)
			}
			clip, err := os.ReadFile(clipFile)
			if err != nil {
				t.Fatal(err)
			}
			photo := datasetTestPNG(t, 96, 160)
			namespace := comfyUploadNamespace(f.app.comfyClientID(f.user.ID))
			for _, media := range []struct {
				id, name string
				size     int
			}{
				{strings.Repeat("a", 32), "identity.png", len(photo)},
				{strings.Repeat("b", 32), "motion.mp4", len(clip)},
				{strings.Repeat("c", 32), "keyframe.png", len(photo)},
			} {
				if _, err := f.db.Exec(`INSERT INTO comfy_input_assets(id,user_id,filename,subfolder,size_bytes,content_hash,state,expires_at)
					VALUES($1,$2,$3,$4,$5,repeat('a',64),'stored',now()+interval '1 hour')`, media.id, f.user.ID, media.name, namespace, media.size); err != nil {
					t.Fatal(err)
				}
			}
			info := aiHubTestSchema(t)
			loader := info["UNETLoader"]
			models := comfyChoiceStrings(info, "UNETLoader", "unet_name")
			loader.Input.Required["unet_name"], _ = json.Marshal([]any{append(models, fastWeights, poseWeights, aiHubPoseDetectorWeights)})
			poseCheckpoint := info["CheckpointLoaderSimple"]
			poseCheckpoint.Input.Required["ckpt_name"], _ = json.Marshal([]any{append(comfyChoiceStrings(info, "CheckpointLoaderSimple", "ckpt_name"), aiHubPoseCheckpoint, "sam3.1_multiplex_fp16.safetensors")})
			posePatch := info["ModelPatchLoader"]
			posePatch.Input.Required["name"], _ = json.Marshal([]any{append(comfyChoiceStrings(info, "ModelPatchLoader", "name"), aiHubPoseControlWeights)})
			var finished atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/object_info":
					writeJSON(w, 200, info)
				case "/queue":
					writeJSON(w, 200, map[string]any{"queue_running": []any{}, "queue_pending": []any{}})
				case "/system_stats":
					writeJSON(w, 200, map[string]any{"devices": []any{map[string]any{"type": "cuda", "vram_total": 32 << 30, "vram_free": 31 << 30, "torch_vram_total": 0}}})
				case "/free":
					writeJSON(w, 200, map[string]any{})
				case "/view":
					if name := r.URL.Query().Get("filename"); name == "identity.png" || name == "keyframe.png" {
						w.Header().Set("Content-Type", "image/png")
						_, _ = w.Write(photo)
					} else {
						w.Header().Set("Content-Type", "video/mp4")
						_, _ = w.Write(clip)
					}
				case "/prompt":
					if miner.running.Load() {
						t.Error("ComfyUI received the graph before mining stopped")
					}
					var document struct{ Prompt json.RawMessage }
					if err := json.NewDecoder(r.Body).Decode(&document); err != nil {
						t.Error(err)
					}
					f.graph.Store(document.Prompt)
					f.posts.Add(1)
					writeJSON(w, 200, map[string]any{"prompt_id": promptID})
				case "/history/" + promptID:
					if finished.Load() {
						_, _ = fmt.Fprintf(w, `{"%s":{"status":{"completed":true,"status_str":"success"},"outputs":{"90":{"videos":[{"filename":"result.mp4","subfolder":"AIHub","type":"output"}]}}}}`, promptID)
					} else {
						_, _ = w.Write([]byte(`{}`))
					}
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(server.Close)
			f.app.cfg.ComfyUIUpstream, _ = url.Parse(server.URL)
			weights, steps := fastWeights, "8"
			if method.task == aiHubPoseTask {
				weights, steps = poseWeights, "20"
			}
			form := url.Values{
				"template_id": {"minimax-h3-video"}, "generation_workflow": {aiHubMotionWorkflowID}, "model": {generationModelID(modelFamilyMiniMaxH3, weights)},
				"positive_prompt": {identityPrompt}, "seed": {"123"}, "input_image": {namespace + "/identity.png"}, "input_video": {namespace + "/motion.mp4"}, "image_role_1": {"identity"},
				"video_mode": {"references"}, "video_quality": {"480"}, "video_aspect": {"9:16"}, "video_duration_seconds": {"5"}, "aihub_mode": {"video"},
				"aihub_task": {method.task}, "aihub_steps": {steps}, "aihub_match_duration": {"true"}, "aihub_reference_detail": {method.detail}, "aihub_mask": {method.mask},
				"csrf": {f.app.csrfSigner.Token("fixture-session")}, "client_request_id": {newRequestID()}, "correlation_id": {newRequestID()},
			}
			control, native := strings.CutPrefix(method.name, "native-")
			if native {
				if control == "split" {
					form.Set("aihub_motion_split", "true")
				} else {
					form.Set("aihub_motion_control", control)
				}
				form.Set("aihub_motion_canvas", "portrait_720")
				form.Set("aihub_motion_anchor", "true")
				form.Set("input_image_2", namespace+"/keyframe.png")
			}
			call := func(path string, handler http.HandlerFunc) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
				r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "fixture-session"})
				w := httptest.NewRecorder()
				handler(w, r.WithContext(context.WithValue(ctx, userCtxKey, &f.user)))
				return w
			}
			preflight := call("/generate/preflight", f.app.handleGenerationPreflight)
			if preflight.Code != 200 || !bytes.Contains(preflight.Body.Bytes(), []byte(`"ok":true`)) {
				t.Fatalf("new mode failed normal preflight: %d %s", preflight.Code, preflight.Body)
			}
			if w := call("/generate/run", f.app.handleGenerateRun); w.Code != 202 {
				t.Fatalf("new mode failed normal submission: %d %s", w.Code, w.Body)
			}
			if !miner.running.Load() || f.posts.Load() != 0 {
				t.Fatal("HTTP admission started execution independently of the GPU worker")
			}
			if _, err := f.app.dispatchGenerationJobs(ctx); err != nil || f.posts.Load() != 1 || miner.running.Load() {
				t.Fatalf("GPU worker did not submit once with mining stopped: %v", err)
			}
			var graph map[string]struct {
				Type   string `json:"class_type"`
				Inputs map[string]any
			}
			if err := json.Unmarshal(f.graph.Load().(json.RawMessage), &graph); err != nil {
				t.Fatal(err)
			}
			pose := method.task == aiHubPoseTask
			if (graph["52"].Inputs != nil) != pose || (graph["7"].Inputs["ref_videos.ref_video_0"] == nil) != pose ||
				graph["1"].Inputs["unet_name"] != weights || graph["10"].Inputs["noise_seed"] != float64(123) ||
				!strings.HasSuffix(fmt.Sprint(graph["7"].Inputs["prompt"]), "\n\n"+identityPrompt) || graph["17"].Inputs["length"] != float64(120) ||
				graph["40"].Inputs["image"] != namespace+"/identity.png" || graph["20"].Inputs["video"] != namespace+"/motion.mp4" {
				t.Fatal("managed submit changed the intended reference branch, weights, seed, duration or common prompt")
			}
			if !pose {
				megapixels := 1.05
				if method.detail == "compact" {
					megapixels = .50
				}
				if graph["30"].Inputs["resize_type.megapixels"] != megapixels || (graph["27"].Inputs != nil) != (method.mask != "none") {
					t.Fatal("managed submit lost RGB detail or the selected mask")
				}
			}
			if native {
				if graph["7"].Inputs["width"] != float64(704) || graph["7"].Inputs["height"] != float64(1280) || graph["41"].Inputs["image"] != namespace+"/keyframe.png" || graph["78"].Type != "MiniMaxH3AddGuide" {
					t.Fatal("managed submit lost native size or the explicitly owned first frame")
				}
				if control == "rtmw" && graph["37"].Type != "GatewayH3RTMWPose" || control == "depth" && (graph["76"].Type != "GatewayH3LocalDepth" || graph["77"].Type != "GatewayH3MaskDepth") {
					t.Fatal("managed submit lost the selected control")
				}
				if control == "split" && (graph["150"].Type != "GatewayH3SplitReference" || graph["152"].Type != "GatewayH3QwenMotionVideo" || fmt.Sprint(graph["7"].Inputs["clip"]) != "[152 0]" || fmt.Sprint(graph["31"].Inputs["images"]) != "[150 0]" || fmt.Sprint(graph["151"].Inputs["images"]) != "[150 1]") {
					t.Fatal("managed submit mixed the independent VAE and Qwen video inputs")
				}
			}
			finished.Store(true)
			if _, err := f.app.refreshTrackedGenerationStatuses(ctx); err != nil {
				t.Fatal(err)
			}
			job, err := f.app.store.GenerationJobByRequest(ctx, f.user.ID, form.Get("client_request_id"))
			if err != nil || job.State != domain.GenerationJobCompleted || !miner.running.Load() || miner.starts.Load() != 1 {
				t.Fatalf("standard reconciliation did not complete the movie and resume mining once: %s %v", job.State, err)
			}
			media, err := f.app.store.ListGenerationMediaForPrompts(ctx, f.user.ID, []string{job.PromptID})
			if err != nil || len(media[job.PromptID]) != 1 || media[job.PromptID][0].MIMEType != "video/mp4" {
				t.Fatalf("completed test movie was not archived as a video: %v", err)
			}
			if _, err := f.app.store.ActiveGPUWork(ctx, domain.GPUPrimaryResource); !errors.Is(err, sql.ErrNoRows) {
				t.Fatal("finished job retained GPU ownership", err)
			}
			if _, err := f.app.store.ActiveQuickGenerationMiningLease(ctx); !errors.Is(err, sql.ErrNoRows) {
				t.Fatal("finished job retained the mining lease", err)
			}
		})
	}
}
