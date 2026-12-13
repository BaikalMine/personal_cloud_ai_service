package gateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ai-access-gateway/internal/config"
	"ai-access-gateway/internal/database"
	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/promptassistant"
	"ai-access-gateway/internal/store"
)

const kreaComparisonPrompt = "Photorealistic editorial waist-up portrait of a 20-year-old adult goth woman in a fully buttoned black velvet jacket over a charcoal high-neck blouse, with a thin silver pendant, dark shoulder-length wavy hair, subtle smoky eyeliner, muted plum lipstick, and a composed expression. Standing in a quiet stone arcade with soft overcast daylight, looking slightly past the camera, both eyes visible and in focus. Natural skin texture and individual strands of hair, realistic velvet and metal, restrained deep grey palette, realistic photography, vertical composition."

type kreaLiveVariant struct {
	name    string
	id      string
	data    map[string]any
	outputs []kreaLiveOutput
}

type kreaLiveOutput struct {
	id, name      string
	width, height int
}

func kreaComparisonGraphs(t *testing.T, maximum bool) []kreaLiveVariant {
	t.Helper()
	definitions, err := loadWorkflowDefinitions()
	if err != nil {
		t.Fatal(err)
	}
	input := kreaRefineFixture()
	input.ModelName = `Krea2\BSS_DesireX4_INT8_ConvRot.safetensors`
	input.Positive, input.Width, input.Height, input.BaseMegapixels = kreaComparisonPrompt, 1024, 1536, 0.75
	input.Seed, input.KreaRefineSeed = 294119, "294119"
	input.VAE = "qwen_image_vae.safetensors"
	names := []string{"photoflow", "realix", "pro-grade"}
	if maximum {
		input.Width, input.Height, input.BaseMegapixels = 1520, 2752, 1.4
		input.UpscaleSteps = 8
		names = append(names, "pro-grade-eyes")
	}
	var variants []kreaLiveVariant
	for _, name := range names {
		nonce, err := kreaComparisonUUID()
		if err != nil {
			t.Fatal(err)
		}
		f := input
		definitionID, outputID := "text-to-image-krea2", "16"
		switch name {
		case "photoflow":
			f.DetailEnabled, f.DetailSteps, f.DetailDenoise, f.DetailCFG = true, 2, 0.03, 1
			f.DetailSampler, f.DetailScheduler = "euler", "simple"
			if maximum {
				f.DetailSteps, f.DetailDenoise, f.ColorTransfer = 3, 0.035, true
			}
		case "realix":
			definitionID = kreaRealixDefinitionID
			f.KreaRealixFace = true
			f.KreaRealixLUT = maximum
		case "pro-grade", "pro-grade-eyes":
			definitionID, outputID = kreaProDefinitionID, "4071"
			f = kreaProTestInput()
			f.ModelName, f.TextEncoder, f.VAE = input.ModelName, input.TextEncoder, input.VAE
			f.Positive, f.Width, f.Height, f.Seed = input.Positive, input.Width, input.Height, input.Seed
			f.Steps, f.CFG, f.Denoise, f.Sampler, f.Scheduler = input.Steps, input.CFG, 1, "euler", "simple"
			f.KreaProUpscaler = "none"
			if maximum {
				f.Steps, f.CFG = 10, 2
				f.KreaProSettings = `{"enabled":{"4013":true,"4014":false,"4096":true,"3995":true,"3645":true,"3624":true}}`
				if name == "pro-grade-eyes" {
					f.KreaProSettings = strings.Replace(f.KreaProSettings, `"4014":false`, `"4014":true`, 1)
				}
			}
		}
		def, ok := findWorkflow(definitions, definitionID)
		if !ok {
			t.Fatalf("missing workflow %s", definitionID)
		}
		graph, err := def.buildPrompt(f)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		output, _ := graph[outputID].(map[string]any)
		fields, _ := output["inputs"].(map[string]any)
		if fields == nil {
			t.Fatalf("%s: no final output", name)
		}
		outdir := "harness-ultra/" + nonce
		if outputID == "4071" {
			fields["path"], fields["filename"], fields["filename_prefix"] = outdir, "result", "Krea2-QA-"+name
		} else {
			fields["filename_prefix"] = outdir + "/Krea2-QA-" + name
		}
		outputs := []kreaLiveOutput{{outputID, name, f.Width, f.Height}}
		if maximum && name == "realix" {
			addRealixDiagnosticOutputs(graph)
			fields["filename_prefix"] = outdir + "/Krea2-QA-realix-final"
			graph["stage3_save"] = map[string]any{"class_type": "SaveImage", "inputs": map[string]any{"images": []any{"gateway_realix_face", 0}}}
			baseW, baseH := baseGenerationDimensions(f.Width, f.Height, f.BaseMegapixels)
			extras := []kreaLiveOutput{
				{"stage1_save", "realix-stage1", baseW, baseH},
				{"stage2_save", "realix-before-face", f.Width, f.Height},
				{"stage3_save", "realix-after-face", f.Width, f.Height},
			}
			for _, extra := range extras {
				graph[extra.id].(map[string]any)["inputs"].(map[string]any)["filename_prefix"] = outdir + "/Krea2-QA-" + extra.name
			}
			outputs = append(outputs, extras...)
		}
		variants = append(variants, kreaLiveVariant{name: name, id: nonce, data: graph, outputs: outputs})
	}
	return variants
}

func kreaComparisonUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}

func TestKreaLiveComparisonGraphs(t *testing.T) {
	kreaComparisonGraphs(t, false)
	variants := kreaComparisonGraphs(t, true)
	for _, v := range variants {
		switch v.name {
		case "realix":
			if len(v.outputs) != 4 || v.data["gateway_realix_lut"] == nil {
				t.Fatal("full Realix is missing its visual checkpoints or LUT")
			}
		case "pro-grade", "pro-grade-eyes":
			for _, id := range []string{"4013", "4096", "3995", "3645", "3624"} {
				if v.data[id].(map[string]any)["class_type"] == "GatewayKreaProBypass" {
					t.Fatalf("%s: option %s was bypassed", v.name, id)
				}
			}
			eyes := v.data["4014"].(map[string]any)["class_type"] != "GatewayKreaProBypass"
			if eyes != (v.name == "pro-grade-eyes") {
				t.Fatalf("%s: incorrect eyes branch", v.name)
			}
		}
	}
}

func kreaDenoiseComparisonGraph(t *testing.T) kreaLiveVariant {
	t.Helper()
	for _, v := range kreaComparisonGraphs(t, true) {
		if v.name != "realix" {
			continue
		}
		sampler := v.data["13"].(map[string]any)["inputs"].(map[string]any)
		if sampler["denoise"] != 0.24 {
			t.Fatalf("Realix baseline denoise changed: %v", sampler["denoise"])
		}
		sampler["denoise"] = 0.18
		return v
	}
	t.Fatal("missing Realix comparison graph")
	return kreaLiveVariant{}
}

func TestKreaDenoiseComparisonGraph(t *testing.T) {
	v := kreaDenoiseComparisonGraph(t)
	inputs := v.data["13"].(map[string]any)["inputs"].(map[string]any)
	if inputs["denoise"] != 0.18 || inputs["seed"] != int64(294119) || len(v.outputs) != 4 {
		t.Fatalf("wrong conditions for Realix denoise test: %v", inputs)
	}
}

// Opt-in one-shot comparison. No HTTP listener, migrations, other queued jobs,
// user chats, or service restarts. GPU work uses the ordinary Gateway fencing.
func TestKreaLiveComparison(t *testing.T) {
	dir := os.Getenv("KREA_COMPARISON_APPROVED_OUTPUT")
	if dir == "" {
		t.Skip("explicit opt-in real GPU test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 27*time.Minute)
	defer cancel()
	a, owner := openFencedComparison(t, ctx)
	var variants []kreaLiveVariant
	if os.Getenv("KREA_REALIX_DENOISE_018") == "1" {
		variants = []kreaLiveVariant{kreaDenoiseComparisonGraph(t)}
	} else {
		variants = kreaComparisonGraphs(t, os.Getenv("KREA_COMPARISON_MAXIMUM") == "1")
	}
	catalog := a.harnessUltraExecutorCatalog(ctx)
	if !catalog.Online {
		t.Fatal("ComfyUI catalog is unavailable")
	}
	for _, v := range variants {
		if issues := validateComfyPrompt(catalog.ObjectInfo.Schema, v.data); len(issues) > 0 {
			t.Fatalf("%s live schema: %+v", v.name, issues)
		}
		graph, err := json.MarshalIndent(v.data, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, v.name+".graph.json"), graph, 0600); err != nil {
			t.Fatal(err)
		}
	}
	fmt.Printf("PREFLIGHT_OK variants=%d miner=running\n", len(variants))
	for _, v := range variants {
		t.Run(v.name, func(t *testing.T) {
			if !runKreaComparisonVariant(t, ctx, a, owner, dir, v) {
				cancel()
			}
		})
		if ctx.Err() != nil {
			t.Fatal("stopped before submitting any further comparison jobs")
		}
	}
}

func openFencedComparison(t *testing.T, ctx context.Context) (*App, *User) {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Harness.PauseMining || !cfg.Harness.Enabled() {
		t.Fatal("registered Harness mining operator is required")
	}
	return openFencedComparisonWithConfig(t, ctx, cfg, cfg.Harness.MiningUserID)
}

func openFencedComparisonWithConfig(t *testing.T, ctx context.Context, cfg config.Config, ownerID int64) (*App, *User) {
	t.Helper()
	if ownerID <= 0 || !cfg.MiningFencedCommands || cfg.ComfyUIUpstream == nil || cfg.MiningAgentURL == nil {
		t.Fatal("registered Gateway mining and GPU fencing are required")
	}
	db, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	a := &App{
		cfg: cfg, store: store.New(db), mining: mining.NewClient(cfg.MiningAgentURL, cfg.MiningAgentToken),
		systemMonitor:    mining.NewClient(cfg.SystemMonitorAgentURL, cfg.SystemMonitorAgentToken),
		loraTraining:     loratraining.NewClient(cfg.LoraTrainingAgentURL, cfg.LoraTrainingAgentToken),
		promptAssistant:  promptassistant.NewClient(cfg.OllamaUpstream, cfg.PromptAssistantModel),
		comfyMemorySlots: make(chan struct{}, 1), serviceLatencies: newServiceLatencyRegistry(),
		mediaOperations: newMediaOperationRegistry(), proxyCounts: map[string]int64{},
	}
	a.gpuCoordinator = &gpuCoordinator{app: a}
	owner, err := a.store.UserByID(ctx, ownerID)
	if err != nil || owner.Role != "admin" || owner.Disabled || owner.AccountExpiresAt.Valid && !owner.AccountExpiresAt.Time.After(time.Now()) {
		t.Fatal("configured mining operator is unavailable")
	}
	owner.QueuePriority, owner.PauseMiningForQuickGeneration = false, true
	before := a.miningOverview(ctx, true, false)
	if !before.Available || !before.Running || miningUncontrolled(before) {
		t.Fatal("managed miner running state could not be confirmed before the probe")
	}
	return a, &owner
}

func runFencedComparison(t *testing.T, parent context.Context, a *App, owner *User, v kreaLiveVariant, client, suite string, limit time.Duration, collect func(context.Context, time.Time)) (safe bool) {
	t.Helper()
	const kind = domain.GPUWorkHarnessUltra
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()
	wait, stopWait := context.WithTimeout(ctx, 45*time.Second)
	var lastWait string
	work, err := a.gpuCoordinator.wait(wait, kind, v.id, owner, time.Now(), func(message string) {
		if lastWait != message {
			fmt.Printf("WAIT %s %s\n", v.name, message)
			lastWait = message
		}
	})
	stopWait()
	if err != nil {
		t.Errorf("GPU admission: %v", err)
		return false
	}
	ctx, stopHeartbeat := a.gpuCoordinator.maintain(ctx, work)
	defer stopHeartbeat()
	var lease *domain.QuickGenerationMiningLease
	possiblyDispatched := false
	defer func() {
		if possiblyDispatched {
			return
		}
		a.gpuCoordinator.finishInference(kind, v.id, promptassistant.ExecutionNotDispatched)
		if lease != nil {
			cleanup, stop := context.WithTimeout(context.Background(), 25*time.Second)
			a.releaseMiningPause(cleanup, lease.ID)
			stop()
		}
	}()
	if err = a.store.SetGPUInferencePreparation(ctx, work.ID, work.LeaseToken, false); err == nil {
		lease, _, err = a.reserveMiningForGPUWork(ctx, owner, 0, 0, &work, nil)
	}
	if err == nil && lease == nil {
		err = errors.New("no mining resume lease")
	}
	if err == nil {
		err = a.store.SetGPUInferencePreparation(ctx, work.ID, work.LeaseToken, true)
	}
	if err != nil {
		t.Errorf("miner pause: %v", err)
		return false
	}
	payload, err := json.Marshal(map[string]any{"prompt_id": v.id, "client_id": client + "-comparison-" + v.id, "prompt": v.data, "extra_data": map[string]any{"qa": suite}})
	if err != nil {
		t.Error(err)
		return false
	}
	work, err = a.store.BeginHarnessUltraDispatch(ctx, work.ID, work.LeaseToken, v.id)
	if err != nil {
		t.Errorf("dispatch fence: %v", err)
		return false
	}
	possiblyDispatched = true
	start := time.Now()
	fmt.Printf("SUBMIT %s %s %s\n", v.name, v.id, start.UTC().Format(time.RFC3339Nano))
	body, status, postErr := a.ultraComfy(ctx, http.MethodPost, "/prompt", nil, bytes.NewReader(payload), "application/json", &work)
	var receipt struct {
		PromptID string          `json:"prompt_id"`
		Error    json.RawMessage `json:"error"`
	}
	jsonReceipt := json.Unmarshal(body, &receipt) == nil
	if postErr == nil && status == 200 && jsonReceipt && receipt.PromptID == v.id {
		_ = a.store.AcknowledgeHarnessUltraDispatch(ctx, work.ID, work.LeaseToken, v.id)
	} else if postErr == nil && (status == 400 && jsonReceipt && len(receipt.Error) > 0 || a.cfg.ComfyGPUGuardRequired && status == 409 && strings.TrimSpace(string(body)) == "GPU admission deferred") {
		_ = a.store.RecordGPUInferenceCompletion(context.Background(), kind, v.id, "executor_terminal")
		t.Errorf("executor rejected graph (HTTP %d); inspect only the selected prompt history", status)
	} else {
		t.Logf("submission response was ambiguous (status %d); not retrying", status)
	}
	discovery := time.NewTicker(2 * time.Second)
	defer discovery.Stop()
	var previous string
	for {
		current, err := a.store.GPUWorkBySource(ctx, kind, v.id)
		if err == nil {
			_ = a.reconcileHarnessUltraWork(ctx, current)
			if current.State == domain.GPUWorkReleased || current.State == domain.GPUWorkCancelled {
				break
			}
			if current.Phase != previous {
				fmt.Printf("PHASE %s %s\n", v.name, current.Phase)
				previous = current.Phase
			}
		}
		select {
		case <-ctx.Done():
			cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
			a.harnessUltraCancel(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil).WithContext(cleanup), v.id)
			stop()
			t.Errorf("test job exceeded deadline; only its cancellation was requested; Gateway retains release ownership: %s", v.id)
			return false
		case <-discovery.C:
		}
	}
	settle, stopSettle := context.WithTimeout(parent, 50*time.Second)
	defer stopSettle()
	for {
		resumed := a.releaseMiningPause(settle, lease.ID)
		miner := a.miningOverview(settle, true, false)
		if resumed && miner.Available && miner.Running {
			break
		}
		select {
		case <-settle.Done():
			t.Error("miner return could not be confirmed; durable Gateway recovery remains in charge")
			return false
		case <-time.After(2 * time.Second):
		}
	}
	fmt.Printf("SETTLED %s %s miner=running\n", v.name, time.Now().UTC().Format(time.RFC3339Nano))
	collectCtx, stopCollect := context.WithTimeout(parent, 50*time.Second)
	defer stopCollect()
	collect(collectCtx, start)
	return true
}

func runKreaComparisonVariant(t *testing.T, parent context.Context, a *App, owner *User, dir string, v kreaLiveVariant) bool {
	return runFencedComparison(t, parent, a, owner, v, "krea", "krea3way", 6*time.Minute, func(settle context.Context, start time.Time) {
		collectKreaComparison(t, settle, a, dir, v, start)
	})
}

func collectKreaComparison(t *testing.T, settle context.Context, a *App, dir string, v kreaLiveVariant, start time.Time) {
	t.Helper()
	entry, known, err := a.ultraHistory(settle, v.id)
	if err != nil || !known || entry.Status.Status != "success" {
		t.Errorf("generation did not finish successfully: %+v", entry.Status)
		return
	}
	for _, expected := range v.outputs {
		outputs := entry.Outputs[expected.id].Images
		if len(outputs) != 1 || !validUltraOutput(outputs[0], v.id) {
			t.Errorf("%s: expected one PNG under the test job's namespace", expected.name)
			continue
		}
		image := outputs[0]
		pngData, code, err := a.ultraComfy(settle, http.MethodGet, "/view", url.Values{
			"filename": {image.Filename}, "subfolder": {image.Subfolder}, "type": {image.Type},
		}, nil, "", nil)
		if err != nil || code != 200 {
			t.Errorf("%s: could not read PNG (HTTP %d): %v", expected.name, code, err)
			continue
		}
		meta, err := png.DecodeConfig(bytes.NewReader(pngData))
		if err != nil || meta.Width != expected.width || meta.Height != expected.height {
			t.Errorf("%s: expected %dx%d PNG, got %dx%d: %v", expected.name, expected.width, expected.height, meta.Width, meta.Height, err)
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, expected.name+".png"), pngData, 0600); err != nil {
			t.Error(err)
			continue
		}
		fmt.Printf("IMAGE %s %dx%d\n", expected.name, meta.Width, meta.Height)
	}
	result, _ := json.MarshalIndent(map[string]any{"name": v.name, "id": v.id, "submitted_utc": start.UTC(), "messages": entry.Status.Messages,
		"miner_resumed": true, "width": v.outputs[0].width, "height": v.outputs[0].height}, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, v.name+".result.json"), result, 0600); err != nil {
		t.Error(err)
	}
}
