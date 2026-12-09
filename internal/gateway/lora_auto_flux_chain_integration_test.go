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
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
	"ai-access-gateway/internal/store"
	"github.com/lib/pq"
)

// Only synthetic images and local mock HTTP servers are used. The database is
// an isolated schema in a disposable local test_ database; no GPU is started.
// Flux.2 was retired for NEW generation. Recovery must not turn a saved plan
// into a fresh upload or generation; positive end-to-end/preview cases run
// under the independently supported Krea2/private selection fixture suites.
func TestRetiredAutoFluxPlanCannotDispatchOnRestartIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_LORA_AUTO_FLUX_DATABASE_URL")
	if dsn == "" {
		t.Skip("local synthetic TEST_LORA_AUTO_FLUX_DATABASE_URL not set")
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1") || !strings.HasPrefix(strings.TrimPrefix(u.Path, "/"), "test_") {
		t.Fatal("requires a local disposable test_ database")
	}
	root, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	schema := fmt.Sprintf("auto_flux_%d", time.Now().UnixNano())
	quoted := pq.QuoteIdentifier(schema)
	if _, err = root.Exec(`CREATE SCHEMA ` + quoted); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = root.Exec(`DROP SCHEMA ` + quoted + ` CASCADE`) }()
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	t.Setenv("TEST_DATABASE_URL", u.String())
	f := newDispatchFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := f.db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	a := f.app
	image := datasetTestPNG(t, 256, 256)
	asset, err := a.persistLoraDatasetImage(ctx, f.user.ID, "synthetic.png", bytes.NewReader(image))
	if err != nil {
		t.Fatal(err)
	}
	manifest := domain.LoraDatasetManifest{Version: 1, Settings: domain.LoraDatasetSettings{TriggerWord: "synthetic", ConceptType: "object"}, Images: []domain.LoraDatasetImage{{ID: "synthetic-image-0001", AssetID: asset.ID}}}
	manifestCipher, snapshotHash, err := a.encryptLoraDatasetManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	snapshotID, jobID := "synthetic-flux-snapshot", "synthetic-flux-training"
	exec(`INSERT INTO lora_dataset_snapshots(id,user_id,name,revision,manifest_cipher,manifest_hash,image_count,size_bytes) VALUES($1,$2,'synthetic',1,$3,$4,1,$5)`, snapshotID, f.user.ID, manifestCipher, snapshotHash, len(image))
	exec(`INSERT INTO lora_dataset_asset_refs(asset_id,snapshot_id) VALUES($1,$2)`, asset.ID, snapshotID)
	budget := 3
	plan, err := a.makeLoraAutoVerificationPlan(f.user.ID, jobID, "synthetic", &loraAutoVerificationRequest{ImageLimit: budget})
	if err != nil {
		t.Fatal(err)
	}
	fixture := loraUsageFixture(t)
	fixture.Family = "flux2-klein"
	fixture.Provenance.GatewayJobID = jobID
	fixture.Provenance.Profile.Family = fixture.Family
	fixture.Provenance.Profile.ModelVersion = "klein-base-9b"
	fixture.Provenance.ProfileSHA256 = fixture.Provenance.Profile.Hash()
	p := fixture.Provenance
	training, err := a.store.CreateLoraTrainingJob(ctx, domain.CreateLoraTrainingJobParams{PublicID: jobID, RequestID: jobID, UserID: f.user.ID, UsernameSnapshot: f.user.Username, ProfileID: fixture.ProfileID, Family: fixture.Family, BaseModel: fixture.BaseModel, Name: "synthetic", OutputName: "synthetic", TriggerWord: "synthetic", ConceptType: "object", Preset: "quick", Resolution: 512, MaxTrainSteps: 100, NetworkDim: 16, NetworkAlpha: 16, LearningRate: 0.001, Seed: 1, SampleCount: 5, DatasetBytes: 100, DatasetPath: "synthetic", DatasetSnapshotID: snapshotID, DatasetSnapshotHash: snapshotHash, AutoVerification: plan})
	if err != nil {
		t.Fatal(err)
	}
	if err = a.store.UpdateLoraTrainingJob(ctx, training.ID, store.UpdateLoraTrainingJobParams{State: domain.LoraTrainingCompleted, Provenance: p, ArtifactName: p.Artifact.Name, ArtifactBytes: p.Artifact.Bytes}); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE lora_training_jobs SET agent_job_id=$2 WHERE id=$1`, training.ID, fixture.AgentJobID)
	info := compatibilityFixtureObjectInfo(t)
	loader := info["UNETLoader"]
	var options []json.RawMessage
	if err = json.Unmarshal(loader.Input.Required["unet_name"], &options); err != nil || len(options) == 0 {
		t.Fatal("model options", err)
	}
	modelNames := []string{`Flux2\synthetic-a.safetensors`, `Flux2\synthetic-b.safetensors`}
	options[0], _ = json.Marshal(modelNames)
	loader.Input.Required["unet_name"], _ = json.Marshal(options)
	info["UNETLoader"] = loader
	reference, err := loratraining.ArtifactRelativeName(f.user.Username, fixture.Family, fixture.ArtifactName)
	if err != nil {
		t.Fatal(err)
	}
	loader = info["LoraLoader"]
	if err = json.Unmarshal(loader.Input.Required["lora_name"], &options); err != nil || len(options) == 0 {
		t.Fatal("lora options", err)
	}
	options[0], _ = json.Marshal([]string{reference})
	loader.Input.Required["lora_name"], _ = json.Marshal(options)
	info["LoraLoader"] = loader
	var mutations atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/object_info" {
			_ = json.NewEncoder(w).Encode(info)
			return
		}
		mutations.Add(1)
		t.Errorf("unexpected external call %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer upstream.Close()
	a.cfg.ComfyUIUpstream, _ = url.Parse(upstream.URL)
	a.loraTraining = loratraining.NewClient(a.cfg.ComfyUIUpstream, strings.Repeat("test", 8))
	job, err := a.store.LoraTrainingJobByPublicID(ctx, jobID, f.user.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	view, _, err := a.loraUseOptions(ctx, &f.user, job)
	if err != nil || view.State != "workflow_unavailable" {
		t.Fatalf("retired workflow availability %s %v", view.State, err)
	}
	for range 2 {
		if err := a.planAutoVerification(ctx, f.user.ID, jobID); !errors.Is(err, store.ErrLoraVerificationSource) {
			t.Fatalf("unexpected planning result: %v", err)
		}
	}
	snapshot, err := a.store.AutoVerificationPlanSnapshot(ctx, f.user.ID, jobID)
	if err != nil || snapshot.CatalogSHA256.Valid {
		t.Fatalf("retired catalog frozen: %t %v", snapshot.CatalogSHA256.Valid, err)
	}
	var batches, plans, leases int
	if err := f.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM generation_batches),(SELECT count(*) FROM lora_auto_verification_model_plans WHERE training_job_id=$1),(SELECT count(*) FROM quick_generation_mining_leases)`, training.ID).Scan(&batches, &plans, &leases); err != nil || batches != 0 || plans != 0 || leases != 0 || mutations.Load() != 0 {
		t.Fatalf("batches=%d plans=%d leases=%d external mutations=%d err=%v", batches, plans, leases, mutations.Load(), err)
	}
}
