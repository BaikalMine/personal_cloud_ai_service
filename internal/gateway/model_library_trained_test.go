package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	contentcrypto "ai-access-gateway/internal/content"
	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
	"ai-access-gateway/internal/modelmanager"
)

func TestOwnTrainedLoraRequiresOwnerPassportPathAndFileIdentity(t *testing.T) {
	job := loraUsageFixture(t)
	owner := int64(42)
	job.UserID = &owner
	relative, _ := loratraining.ArtifactRelativeName(job.UsernameSnapshot, job.Family, job.ArtifactName)
	root := "C:/Comfy/models/loras"
	item := modelmanager.Item{Path: root + "/" + relative, Hash: job.Provenance.Artifact.SHA256, Size: job.ArtifactBytes}
	identities := trainedLoraIdentities(owner, []domain.LoraTrainingJob{job})
	if !ownTrainedLora(item, root, identities) {
		t.Fatal("verified owned artifact was not matched")
	}
	for _, candidate := range []modelmanager.Item{
		{Path: root + "/other/" + job.ArtifactName, Hash: item.Hash, Size: item.Size},
		{Path: item.Path, Hash: strings.Repeat("e", 64), Size: item.Size},
		{Path: item.Path, Hash: item.Hash, Size: item.Size + 1},
		{Path: "C:/Comfy/models/loras-other/" + relative, Hash: item.Hash, Size: item.Size},
		{Path: root + "/../loras/" + relative, Hash: item.Hash, Size: item.Size},
	} {
		if ownTrainedLora(candidate, root, identities) {
			t.Errorf("unexpected match: %+v", candidate)
		}
	}
	if ownTrainedLora(item, root, trainedLoraIdentities(43, []domain.LoraTrainingJob{job})) {
		t.Fatal("another owner's job matched")
	}
	job.Provenance = job.Provenance.Clone()
	job.Provenance.Artifact = nil
	job.Provenance.VerifiedAt = nil
	if ownTrainedLora(item, root, trainedLoraIdentities(owner, []domain.LoraTrainingJob{job})) {
		t.Fatal("unverified passport matched")
	}
}

func TestGroupedCatalogMarksOnlyMatchingVersion(t *testing.T) {
	job := loraUsageFixture(t)
	owner := int64(42)
	job.UserID = &owner
	relative, _ := loratraining.ArtifactRelativeName(job.UsernameSnapshot, job.Family, job.ArtifactName)
	root := "C:/Comfy/models/loras"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []modelmanager.Item{
			{Path: root + "/other.safetensors", Civitai: modelmanager.Version{ModelID: 1}},
			{Path: root + "/" + relative, Hash: job.Provenance.Artifact.SHA256, Size: job.ArtifactBytes, Civitai: modelmanager.Version{ModelID: 1}},
		}, "page": 1, "total_pages": 1})
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)
	cipher, _ := contentcrypto.NewCipher(strings.Repeat("s", 32))
	w := httptest.NewRecorder()
	(&App{contentCipher: cipher}).handleGroupedModelCatalogWithTrained(w, context.Background(), &modelmanager.Client{Base: base}, owner, "loras", "", "", 1, false, root, trainedLoraIdentities(owner, []domain.LoraTrainingJob{job}))
	var result struct {
		Items []struct {
			Own      bool `json:"own_trained"`
			Versions []struct {
				Own bool `json:"own_trained"`
			} `json:"versions"`
		} `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != http.StatusOK || len(result.Items) != 1 || len(result.Items[0].Versions) != 2 || !result.Items[0].Own || result.Items[0].Versions[0].Own || !result.Items[0].Versions[1].Own {
		t.Fatalf("unexpected grouped ownership: %s (%v)", w.Body.String(), err)
	}
}

func TestModelPrivateTrainingRequiresUniqueExactVersion(t *testing.T) {
	job := loraUsageFixture(t)
	owner := int64(42)
	job.UserID = &owner
	relative, err := loratraining.ArtifactRelativeName(job.UsernameSnapshot, job.Family, job.ArtifactName)
	if err != nil {
		t.Fatal(err)
	}
	root := "C:/Comfy/models/loras"
	item := modelmanager.Item{Path: root + "/" + relative, Hash: job.Provenance.Artifact.SHA256, Size: job.ArtifactBytes}
	token := modelLibraryToken{Kind: "loras", Path: item.Path, SHA256: item.Hash, Size: item.Size}
	if got, ok := uniqueModelPrivateTraining(owner, token, root, []modelmanager.Item{item}, []domain.LoraTrainingJob{job}); !ok || got.PublicID != job.PublicID {
		t.Fatal("matching version not resolved")
	}
	if _, ok := uniqueModelPrivateTraining(owner+1, token, root, []modelmanager.Item{item}, []domain.LoraTrainingJob{job}); ok {
		t.Fatal("foreign owner resolved")
	}
	if _, ok := uniqueModelPrivateTraining(owner, token, root, []modelmanager.Item{item, item}, []domain.LoraTrainingJob{job}); ok {
		t.Fatal("ambiguous catalog resolved")
	}
	duplicate := job
	duplicate.PublicID = "other-training-001"
	duplicate.Provenance = duplicate.Provenance.Clone()
	duplicate.Provenance.GatewayJobID = duplicate.PublicID
	if _, ok := uniqueModelPrivateTraining(owner, token, root, []modelmanager.Item{item}, []domain.LoraTrainingJob{job, duplicate}); ok {
		t.Fatal("ambiguous training resolved")
	}
	changed := item
	changed.Hash = strings.Repeat("f", 64)
	if _, ok := uniqueModelPrivateTraining(owner, token, root, []modelmanager.Item{changed}, []domain.LoraTrainingJob{job}); ok {
		t.Fatal("changed hash resolved")
	}
	changed = item
	changed.Size++
	if _, ok := uniqueModelPrivateTraining(owner, token, root, []modelmanager.Item{changed}, []domain.LoraTrainingJob{job}); ok {
		t.Fatal("changed size resolved")
	}
	token.Kind = "checkpoints"
	if _, ok := uniqueModelPrivateTraining(owner, token, root, []modelmanager.Item{item}, []domain.LoraTrainingJob{job}); ok {
		t.Fatal("non-LoRA resolved")
	}
}

func TestModelPrivateReviewIsDisabledByDefault(t *testing.T) {
	w := httptest.NewRecorder()
	(&App{}).handleModelPrivateReview(w, httptest.NewRequest(http.MethodGet, "/models/api/private-review?token=fixture", nil), &User{ID: 42}, "private-review")
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatal(w.Code)
	}
}

func TestModelPrivateRootsMatch(t *testing.T) {
	if !modelPrivateRootsMatch(`C:\Comfy\models\loras`, `c:/comfy/models/loras/`) {
		t.Fatal("equivalent roots rejected")
	}
	for _, root := range []string{"", `C:\other\loras`, `C:\Comfy\models\loras\..\loras`, `/linux/models/loras`} {
		if modelPrivateRootsMatch(`C:\Comfy\models\loras`, root) {
			t.Fatalf("unverified root accepted: %q", root)
		}
	}
}
