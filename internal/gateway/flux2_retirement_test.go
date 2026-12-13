package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/security"
)

func TestFlux2RetirementKeepsHistoryButRejectsNewWork(t *testing.T) {
	a := &App{}
	for _, form := range []generationForm{
		{PresetID: "photoflow-flux2-edit"},
		{TemplateID: "text-to-image-flux2"},
		{ModelID: generationModelID(modelFamilyFlux2, "FLUX.2-dev.safetensors")},
		{ModelName: `FLUX.2\Klein9B.safetensors`},
	} {
		if _, err := a.prepareGeneration(context.Background(), nil, form, false); !errors.Is(err, errFlux2Retired) {
			t.Errorf("unexpected result for retired selection %+v: %v", form, err)
		}
	}
	definition, family, err := generationJobDefinition(domain.GenerationJob{WorkflowID: "photoflow-flux2-edit", TemplateID: "image-to-image"})
	if err != nil || definition.ID != "image-to-image-flux2" || family != modelFamilyFlux2 {
		t.Fatalf("historical job definition no longer resolves: %q, %q, %v", definition.ID, family, err)
	}
	if _, ok := workflowManifestByID("photoflow-flux2-edit"); !ok {
		t.Fatal("historical Flux.2 manifest no longer resolves")
	}
}

func TestFlux2RetirementHidesPublicManifests(t *testing.T) {
	userCatalog, err := GenerationCapabilitiesForUser(&User{Role: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	for _, catalog := range []workflowManifestCatalog{workflowManifestCatalogValue(), userCatalog} {
		seen := map[string]bool{}
		for _, manifest := range catalog.Workflows {
			if manifest.Family == modelFamilyFlux2 || isRetiredFlux2Selection(manifest.ID) {
				t.Errorf("Flux.2 leaked into active manifest catalog: %q", manifest.ID)
			}
			seen[manifest.Family] = true
		}
		for _, expected := range []string{modelFamilyKrea2, modelFamilyMoss, modelFamilyMiniMaxH3} {
			if !seen[expected] {
				t.Errorf("active manifest catalog dropped %q", expected)
			}
		}
	}
}

func TestFlux2RetirementAtPromptAssistant(t *testing.T) {
	a := &App{csrfSigner: security.NewCSRFSigner("offline-test")}
	for _, tc := range []struct{ profile, workflow string }{
		{"flux-edit", "photoflow-krea2-edit"},
		{"workflow-default", "photoflow-flux2-edit"},
	} {
		form := url.Values{
			"csrf": {a.csrfSigner.Token("fixture")}, "template_id": {"image-to-image"},
			"assistant_template": {tc.profile}, "generation_workflow": {tc.workflow},
		}
		r := httptest.NewRequest(http.MethodPost, "/generate/prompt-assistant", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "fixture"})
		w := httptest.NewRecorder()
		a.handlePromptAssistant(w, r.WithContext(context.WithValue(r.Context(), userCtxKey, &User{Role: "admin"})))
		if w.Code != http.StatusGone {
			t.Errorf("assistant %q / %q: status = %d, want 410", tc.profile, tc.workflow, w.Code)
		}
	}
}

func TestFlux2RetirementAtComfySubmission(t *testing.T) {
	for _, tc := range []struct {
		name, graph string
		retired     bool
	}{
		{"Klein diffusion", `{"1":{"class_type":"UNETLoader","inputs":{"unet_name":"Klein9B.safetensors"}}}`, true},
		{"Dev checkpoint", `{"1":{"class_type":"CheckpointLoaderSimple","inputs":{"ckpt_name":"black-forest-labs/FLUX.2-dev.safetensors"}}}`, true},
		{"Flux LoRA", `{"1":{"class_type":"Power Lora Loader (rgthree)","inputs":{"lora_1":{"lora":"trained/flux2-klein/adapter.safetensors"}}}}`, true},
		{"BFL API", `{"1":{"class_type":"Flux2ImageNode"}}`, true},
		{"Comfy cloud", `{"1":{"class_type":"ComfyCloudFlux2TextToImageNode"}}`, true},
		{"MOSS shared VAE and latent", `{"1":{"class_type":"VAELoader","inputs":{"vae_name":"flux2-vae.safetensors"}},"2":{"class_type":"EmptyFlux2LatentImage"},"3":{"class_type":"UNETLoader","inputs":{"unet_name":"MOSSImage/moss.safetensors"}}}`, false},
		{"MiniMax BFS with shared loader", `{"1":{"class_type":"LoraLoaderModelOnly","inputs":{"lora_name":"BFS/minimax_h3_motion_transfer.safetensors"}}}`, false},
		{"Krea and plain text", `{"1":{"class_type":"UNETLoader","inputs":{"unet_name":"Krea2/turbo.safetensors"}},"2":{"class_type":"CLIPTextEncode","inputs":{"text":"Discuss Flux.2"}}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, route := range []string{"/prompt", "/api/prompt", "/comfyui/prompt", "/comfyui/api/prompt"} {
				r := httptest.NewRequest(http.MethodPost, route, strings.NewReader(`{"prompt":`+tc.graph+`}`))
				err := (&App{}).enforceComfyPromptSafety(r)
				if (tc.retired && !errors.Is(err, errFlux2Retired)) || (!tc.retired && err != nil) {
					t.Errorf("%s: unexpected result: %v", route, err)
				}
			}
		})
	}
	if err := (&App{}).enforceComfyPromptSafety(httptest.NewRequest(http.MethodGet, "/api/prompt", nil)); err != nil {
		t.Fatalf("read-only queue status was blocked: %v", err)
	}
}
