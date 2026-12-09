package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
	"ai-access-gateway/internal/security"
	"ai-access-gateway/internal/testdb"
)

func TestComparisonPreviewLocalIntegration(t *testing.T) {
	if dsn := os.Getenv("TEST_DATABASE_URL"); dsn != "" {
		if _, err := testdb.DisposableURL(dsn); err != nil {
			t.Fatal(err)
		}
	}
	f := newDispatchFixture(t)
	a := f.app
	a.csrfSigner = security.NewCSRFSigner("preview-local-test")
	source, agent := versionsFixture()
	source.PublicID = "comparison-preview-fixture"
	agent.status.GatewayJobID = source.PublicID
	second := agent.status.Checkpoints[0]
	second.Step = 200
	second.Name = "output-step00000200.safetensors"
	second.SHA256 = strings.Repeat("b", 64)
	agent.status.Checkpoints = append(agent.status.Checkpoints, second)
	agent.inspection.Checkpoints = append(agent.inspection.Checkpoints, loratraining.CheckpointInspection{TrainingCheckpoint: second, State: "verified"})
	job, err := a.store.CreateLoraTrainingJob(context.Background(), domain.CreateLoraTrainingJobParams{PublicID: source.PublicID, RequestID: "preview-fixture-request", UserID: f.user.ID, UsernameSnapshot: f.user.Username, ProfileID: source.ProfileID, Family: "krea2", BaseModel: "base.safetensors", Name: "Fixture", OutputName: source.OutputName, TriggerWord: "fixture", ConceptType: "object", Preset: "quick", Resolution: 512, MaxTrainSteps: source.MaxTrainSteps, NetworkDim: 16, NetworkAlpha: 16, LearningRate: 0.001, Seed: 1, SampleCount: 5, DatasetBytes: 100, DatasetPath: "internal-only"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec("UPDATE lora_training_jobs SET state='completed',agent_job_id=$2 WHERE id=$1", job.ID, source.AgentJobID); err != nil {
		t.Fatal(err)
	}
	var reads atomic.Int32
	var changed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected mutation")
			http.Error(w, "method", 405)
			return
		}
		reads.Add(1)
		switch r.URL.Path {
		case "/v1/jobs/agent":
			_ = json.NewEncoder(w).Encode(agent.status)
		case "/v1/jobs/agent/checkpoints":
			data := agent.inspection
			data.Checkpoints = append([]loratraining.CheckpointInspection(nil), data.Checkpoints...)
			if changed.Load() {
				data.Checkpoints[1].State = "changed"
			}
			_ = json.NewEncoder(w).Encode(data)
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	a.loraTraining = loratraining.NewClient(u, strings.Repeat("x", 32))
	call := func(user *User) *httptest.ResponseRecorder {
		form := url.Values{"csrf": {a.csrfSigner.Token("fixture")}, "prompt": {"sample"}, "seed": {"42"}, "weight": {"1"}, "version_id": {"step100", "step200"}}
		req := httptest.NewRequest(http.MethodPost, loraComparisonPreviewPrefix+source.PublicID, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "fixture"})
		req = req.WithContext(context.WithValue(req.Context(), userCtxKey, user))
		w := httptest.NewRecorder()
		a.publicMux().ServeHTTP(w, req)
		return w
	}
	foreign := f.user
	foreign.ID += 1234
	if w := call(&foreign); w.Code != 404 || reads.Load() != 0 {
		t.Fatalf("foreign status=%d reads=%d", w.Code, reads.Load())
	}
	w := call(&f.user)
	var got struct {
		Mode    string
		Count   int
		Plan    domain.LoraVersionComparisonPlan
		Members []domain.LoraVersionComparisonMember
	}
	if w.Code != 200 || json.NewDecoder(w.Body).Decode(&got) != nil || got.Mode != "preview_only" || got.Count != 3 || len(got.Members) != 3 || !got.Members[0].Baseline || got.Members[1].VersionID != "step100" || got.Members[2].VersionID != "step200" || len(got.Plan.Cases) != 1 || got.Plan.Cases[0].Seed != "42" || reads.Load() != 2 {
		t.Fatalf("owner status=%d response=%+v reads=%d", w.Code, got, reads.Load())
	}
	changed.Store(true)
	if w := call(&f.user); w.Code != 409 || strings.Contains(w.Body.String(), "safetensors") {
		t.Fatalf("changed: %d %s", w.Code, w.Body.String())
	}
	var count int
	if err := f.db.QueryRow("SELECT count(*) FROM generation_jobs").Scan(&count); err != nil || count != 0 || f.posts.Load() != 0 {
		t.Fatalf("unexpected generation jobs=%d posts=%d err=%v", count, f.posts.Load(), err)
	}
}
