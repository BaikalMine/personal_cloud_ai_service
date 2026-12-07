package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ai-access-gateway/internal/database"
	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/security"
	"ai-access-gateway/internal/store"
)

// Export the same graphs used by the Gateway against an isolated ComfyUI
// catalog. Normal test runs neither open files nor submit GPU jobs.
func TestExportCharacterDatasetQA(t *testing.T) {
	dir := os.Getenv("KREA2_DATASET_QA_DIR")
	if dir == "" {
		t.Skip("requires a private ComfyUI QA catalog")
	}
	catalogBytes, err := os.ReadFile(filepath.Join(dir, "object_info.json"))
	if err != nil {
		t.Fatal(err)
	}
	var info map[string]comfyNodeInfo
	if err := json.Unmarshal(catalogBytes, &info); err != nil {
		t.Fatal(err)
	}
	catalog := buildGenerationModelCatalog(info)
	preset, ok := findGenerationPreset(buildGenerationPresets(catalog), characterDatasetPresetID, "image-to-image")
	if !ok || !preset.Available {
		t.Fatal("Krea2 edit is not available in the private catalog")
	}
	model := catalog.byID[preset.ModelID]
	if model.Name != `Krea2\krea2TurboFP8_krea2TURBO.safetensors` {
		t.Fatalf("private QA did not select the expected Turbo checkpoint: %q", model.Name)
	}
	if model.IdentityLoraV2 != "krea2_identity_edit_v2.safetensors" {
		t.Fatal("private catalog did not resolve the pinned V2 LoRA")
	}
	definitions, err := loadWorkflowDefinitions()
	if err != nil {
		t.Fatal(err)
	}
	definition, ok := findWorkflow(definitions, "image-to-image-krea2")
	if !ok {
		t.Fatal("missing Krea2 edit graph")
	}
	schema := buildComfySchemaCatalog(info, time.Time{}, "")
	for _, trial := range []struct {
		name, pack string
		scene      int
		boost      float64
		dual       bool
	}{
		{"01-portrait-boost4", "core24", 1, 4, false},
		{"02-portrait-boost2", "core24", 1, 2, false},
		{"03-scene", "lifestyle", 2, 2, false},
		{"04-dual-profile", "core24", 3, 2, true},
	} {
		pack, ok := characterDatasetPackByID(trial.pack)
		if !ok {
			t.Fatal("missing scene pack")
		}
		input := generationForm{
			TemplateID: "image-to-image", PresetID: characterDatasetPresetID, ModelFamily: modelFamilyKrea2,
			ModelName: model.Name, IdentityLora: model.IdentityLoraV2, TextEncoder: model.TextEncoder, VAE: model.VAE,
			InputImage: "qa-primary.png", Width: 768, Height: 960, MaxLongestSide: 960,
			EditUseCustomSize: true, CFG: 1, Denoise: 1, Steps: 8, Sampler: "euler", Scheduler: "simple",
			Seed: 8675309, UpscaleFactor: 1.5, UpscaleSteps: 4, UpscaleCFG: 1, UpscaleDenoise: 0.15,
			ReferenceBoost: trial.boost, GroundingPixels: 768, KreaDatasetIdentity: true,
			Positive: characterDatasetPrompt(pack.Scenes[trial.scene-1], "Keep the thin round glasses and visible freckles.", trial.dual),
		}
		if trial.dual {
			input.ReferenceImages[0] = "qa-secondary.png"
		}
		prompt, err := definition.buildPrompt(input)
		if err != nil {
			t.Fatal(err)
		}
		applyCharacterDatasetIdentityGraph(schema, prompt)
		applyKrea2EditDenoiseCompatibility(schema, prompt)
		prompt["19"].(map[string]any)["inputs"].(map[string]any)["filename_prefix"] = trial.name + "-final"
		prompt["99"] = map[string]any{"class_type": "SaveImage", "inputs": map[string]any{"filename_prefix": trial.name + "-raw", "images": []any{"12", 0}}}
		if issues := validateComfyPrompt(schema, prompt); len(issues) != 0 {
			t.Fatalf("%s: %+v", trial.name, issues)
		}
		body, err := json.Marshal(map[string]any{"prompt": prompt})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, trial.name+".json"), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCharacterDatasetPostgresRoundTrip(t *testing.T) {
	dsn := os.Getenv("KREA2_DATASET_QA_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires a disposable PostgreSQL database")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	db, err := database.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	var owner int64
	const username = "character-dataset-qa"
	if err := db.QueryRowContext(ctx, `INSERT INTO users
		(username,password_hash,role,can_use_quick_generation,can_generate_image_to_image,generation_daily_limit,generation_total_limit)
		VALUES ($1,'qa-only','user',true,true,4,4) RETURNING id`, username).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	repository := store.New(db)
	user, err := repository.UserByID(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	templates, err := ParseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	a := &App{store: repository, tpl: templates, csrfSigner: security.NewCSRFSigner("character-dataset-qa")}
	mux := http.NewServeMux()
	a.registerGenerationRoutes(mux)
	page := func(path string, account *User) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if account != nil {
			req = req.WithContext(context.WithValue(ctx, userCtxKey, account))
		}
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}
	assistant := func(workflow, count string) *httptest.ResponseRecorder {
		form := url.Values{"csrf": {a.csrfSigner.Token("fixture")}, "template_id": {"image-to-image"},
			"assistant_template": {"character-dataset"}, "generation_workflow": {workflow}, "batch_mode": {"character_dataset"},
			"batch_scene_pack": {"core24"}, "batch_scene_start": {"21"}, "batch_count": {count}}
		req := httptest.NewRequest(http.MethodPost, "/generate/prompt-assistant", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "fixture"})
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req.WithContext(context.WithValue(ctx, userCtxKey, &user)))
		return res
	}
	if res := page("/character-dataset", nil); res.Code != http.StatusFound || res.Header().Get("Location") != "/login?next=%2Fcharacter-dataset" {
		t.Fatalf("anonymous dataset route: %d %q", res.Code, res.Header().Get("Location"))
	}
	if res := page("/character-dataset", &user); res.Code != http.StatusForbidden {
		t.Fatalf("ungranted dataset page: %d", res.Code)
	}
	if res := assistant(characterDatasetPresetID, "4"); res.Code != http.StatusForbidden {
		t.Fatalf("ungranted dataset assistant: %d", res.Code)
	}
	params := domain.CreateGenerationBatchParams{
		UserID: owner, PublicID: "character-dataset-qa-batch", UsernameSnapshot: username, RequestID: "character-dataset-qa-request",
		Mode: domain.GenerationBatchParameter, ParameterName: characterDatasetParamPrefix + "core24",
		SeedLocked: true, MaxParallel: 1, TemplateID: "image-to-image", WorkflowID: characterDatasetPresetID,
		ModelName: "Krea2 Turbo", ParameterValues: []string{"scene-21", "scene-22"},
	}
	for index, scene := range params.ParameterValues {
		params.Jobs = append(params.Jobs, domain.CreateGenerationBatchJobParams{
			PublicID: fmt.Sprintf("character-dataset-qa-job-%d", index), RequestID: fmt.Sprintf("character-dataset-qa-child-%d", index),
			CorrelationID: "character-dataset-qa-correlation", Position: index + 1, ExperimentValue: scene,
			Prepared: domain.PreparedGenerationJob{TemplateID: params.TemplateID, WorkflowID: params.WorkflowID,
				ModelName: params.ModelName, Seed: 8675309, PayloadCipher: []byte{byte(index + 1)}, Dependencies: []string{"comfyui"}},
		})
	}
	if _, fresh, err := repository.CreateGenerationBatch(ctx, params); fresh || !errors.Is(err, store.ErrCharacterDatasetAccess) {
		t.Fatalf("ordinary account created batch without permission: fresh=%v err=%v", fresh, err)
	}
	if changed, err := repository.SetCharacterDatasetAccess(ctx, owner, true); !changed || err != nil {
		t.Fatalf("grant: %v %v", changed, err)
	}
	if res := page("/character-dataset?workflow=minimax-h3-video", &user); res.Code != http.StatusOK ||
		!strings.Contains(res.Body.String(), `data-character-dataset="true"`) || !strings.Contains(res.Body.String(), `name="batch_scene_pack"`) ||
		strings.Contains(res.Body.String(), `data-workflow-id="minimax-h3-video"`) {
		t.Fatalf("granted dataset route: %d (response size %d)", res.Code, res.Body.Len())
	}
	if res := page("/generate", &user); res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `href="/character-dataset"`) ||
		strings.Contains(res.Body.String(), `name="batch_scene_pack"`) {
		t.Fatalf("regular studio has wrong dataset navigation or controls: %d", res.Code)
	}
	for _, tc := range []struct {
		workflow, count string
		want            int
	}{
		{"photoflow-flux2-edit", "4", http.StatusBadRequest},
		{characterDatasetPresetID, "5", http.StatusBadRequest},
		{characterDatasetPresetID, "4", http.StatusServiceUnavailable}, // No assistant executor in this fixture.
	} {
		if res := assistant(tc.workflow, tc.count); res.Code != tc.want {
			t.Errorf("dataset assistant workflow=%s count=%s: %d, want %d", tc.workflow, tc.count, res.Code, tc.want)
		}
	}
	created, fresh, err := repository.CreateGenerationBatch(ctx, params)
	if err != nil || !fresh || created.TotalCount != 2 || !created.SeedLocked {
		t.Fatalf("create dataset batch: %+v fresh=%v err=%v", created, fresh, err)
	}
	reloaded, err := repository.GenerationBatchByPublicID(ctx, owner, created.PublicID)
	if err != nil {
		t.Fatal(err)
	}
	projected := characterDatasetBatchViewMode(reloaded)
	if projected.Mode != generationBatchCharacterDataset || projected.ParameterName != "core24" {
		t.Fatalf("not reloaded as a dataset: %+v", projected)
	}
	children, err := repository.GenerationBatchJobs(ctx, owner, reloaded.ID)
	if err != nil || len(children) != 2 || children[0].Seed != 8675309 || children[1].Seed != 8675309 ||
		children[0].ExperimentValue != "scene-21" || children[1].ExperimentValue != "scene-22" {
		t.Fatalf("wrong stored children: %+v err=%v", children, err)
	}
	if _, err := repository.GenerationBatchByPublicID(ctx, owner+1, reloaded.PublicID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("foreign owner can read the batch or query failed: %v", err)
	}
	retry, fresh, err := repository.CreateGenerationBatch(ctx, params)
	if err != nil || fresh || retry.ID != reloaded.ID {
		t.Fatalf("retry was not idempotent: %+v fresh=%v err=%v", retry, fresh, err)
	}
	quota, err := repository.QuickGenerationQuota(ctx, owner)
	if err != nil || quota.Image.TotalUsed != 2 {
		t.Fatalf("wrong image quota after replay: %+v err=%v", quota, err)
	}
	if changed, err := repository.SetCharacterDatasetAccess(ctx, owner, false); !changed || err != nil {
		t.Fatalf("revoke: %v %v", changed, err)
	}
	params.PublicID += "-revoked"
	params.RequestID += "-revoked"
	if _, fresh, err := repository.CreateGenerationBatch(ctx, params); fresh || !errors.Is(err, store.ErrCharacterDatasetAccess) {
		t.Fatalf("revoked account created batch: fresh=%v err=%v", fresh, err)
	}
	if res := page("/character-dataset", &user); res.Code != http.StatusForbidden {
		t.Fatalf("dataset page after revoke: %d", res.Code)
	}
	form := url.Values{
		"csrf": {a.csrfSigner.Token("fixture")}, "batch_enabled": {"true"}, "batch_mode": {"character_dataset"},
		"batch_scene_pack": {"core24"}, "batch_scene_start": {"21"}, "batch_count": {"2"},
	}
	for path, handler := range map[string]http.HandlerFunc{
		"/generate/batches": a.handleGenerationBatches, "/generate/preflight": a.handleGenerationPreflight,
	} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "fixture"})
		req = req.WithContext(context.WithValue(ctx, userCtxKey, &user))
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != http.StatusForbidden {
			t.Fatalf("%s after revoke: status=%d body=%s", path, res.Code, res.Body.String())
		}
	}
	if _, err := a.prepareGeneration(ctx, &user, generationForm{KreaDatasetIdentity: true}, false); !errors.Is(err, store.ErrCharacterDatasetAccess) {
		t.Fatalf("revoked queued job passed runtime gate: %v", err)
	}
}
