package gateway

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
	"ai-access-gateway/internal/store"
)

type versionsAgentStub struct {
	status                   loratraining.JobStatus
	inspection               loratraining.CheckpointsResponse
	statusErr, inspectionErr error
	inspections              int
}

type versionsSQLDriver struct {
	calls *[]driver.NamedValue
	query *string
}
type versionsSQLConn struct{ driver *versionsSQLDriver }
type versionsSQLRows struct{}

func (d *versionsSQLDriver) Open(string) (driver.Conn, error) {
	return &versionsSQLConn{driver: d}, nil
}
func (c *versionsSQLConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected prepare")
}
func (c *versionsSQLConn) Close() error { return nil }
func (c *versionsSQLConn) Begin() (driver.Tx, error) {
	return nil, errors.New("unexpected transaction")
}
func (c *versionsSQLConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	*c.driver.query = query
	*c.driver.calls = append([]driver.NamedValue(nil), args...)
	return versionsSQLRows{}, nil
}
func (versionsSQLRows) Columns() []string         { return []string{"id"} }
func (versionsSQLRows) Close() error              { return nil }
func (versionsSQLRows) Next([]driver.Value) error { return io.EOF }

func TestCheckpointVersionsOwnerScoped(t *testing.T) {
	var args []driver.NamedValue
	var query string
	db := sql.OpenDB(&versionsConnector{driver: &versionsSQLDriver{calls: &args, query: &query}})
	defer db.Close()
	app := &App{store: store.New(db)}
	r := httptest.NewRequest("GET", "/api/lora-training/checkpoint-versions/source", nil)
	r = r.WithContext(context.WithValue(r.Context(), userCtxKey, &User{ID: 42, Role: "admin", CanTrainImageLora: true}))
	w := httptest.NewRecorder()
	app.publicMux().ServeHTTP(w, r)
	if w.Code != 404 || !strings.Contains(query, "public_id=$1 AND user_id=$2") || len(args) != 2 || args[0].Value != "source" || args[1].Value != int64(42) {
		t.Fatalf("status=%d query=%q args=%v", w.Code, query, args)
	}
}

type versionsConnector struct{ driver *versionsSQLDriver }

func (c *versionsConnector) Connect(context.Context) (driver.Conn, error) { return c.driver.Open("") }
func (c *versionsConnector) Driver() driver.Driver                        { return c.driver }

func (s *versionsAgentStub) Status(context.Context, string) (loratraining.JobStatus, error) {
	return s.status, s.statusErr
}
func (s *versionsAgentStub) InspectCheckpoints(context.Context, string) (loratraining.CheckpointsResponse, error) {
	s.inspections++
	return s.inspection, s.inspectionErr
}

func versionsFixture() (domain.LoraTrainingJob, *versionsAgentStub) {
	cp := loratraining.TrainingCheckpoint{Step: 100, LoraFileIdentity: domain.LoraFileIdentity{Name: "output-step00000100.safetensors", Bytes: 123, SHA256: strings.Repeat("a", 64)}}
	job := domain.LoraTrainingJob{PublicID: "source", AgentJobID: "agent", ProfileID: "profile", OutputName: "output", MaxTrainSteps: 400, DatasetPath: "secret/path", DispatchToken: "secret-token"}
	return job, &versionsAgentStub{status: loratraining.JobStatus{ID: "agent", GatewayJobID: "source", ProfileID: "profile", State: "completed", Checkpoints: []loratraining.TrainingCheckpoint{cp}}, inspection: loratraining.CheckpointsResponse{ProtocolVersion: loratraining.CheckpointsProtocol, JobID: "agent", Checkpoints: []loratraining.CheckpointInspection{{TrainingCheckpoint: cp, State: "verified"}}}}
}

func TestCheckpointVersionsInspection(t *testing.T) {
	for _, tc := range []struct {
		name        string
		change      func(*domain.LoraTrainingJob, *versionsAgentStub)
		want        string
		wantErr     bool
		inspections int
	}{
		{"verified", func(*domain.LoraTrainingJob, *versionsAgentStub) {}, "verified", false, 1},
		{"missing", func(_ *domain.LoraTrainingJob, s *versionsAgentStub) { s.inspection.Checkpoints[0].State = "missing" }, "missing", false, 1},
		{"changed", func(_ *domain.LoraTrainingJob, s *versionsAgentStub) { s.inspection.Checkpoints[0].State = "changed" }, "changed", false, 1},
		{"offline", func(_ *domain.LoraTrainingJob, s *versionsAgentStub) { s.inspectionErr = errors.New("secret/path") }, "unavailable", false, 1},
		{"different identity", func(_ *domain.LoraTrainingJob, s *versionsAgentStub) {
			s.inspection.Checkpoints[0].SHA256 = strings.Repeat("b", 64)
		}, "unavailable", false, 1},
		{"wrong inspection job", func(_ *domain.LoraTrainingJob, s *versionsAgentStub) { s.inspection.JobID = "other" }, "unavailable", false, 1},
		{"running", func(_ *domain.LoraTrainingJob, s *versionsAgentStub) { s.status.State = "running" }, "unavailable", false, 0},
		{"unconfirmed", func(_ *domain.LoraTrainingJob, s *versionsAgentStub) { s.status.ExecutionUnconfirmed = true }, "unavailable", false, 0},
		{"recovery", func(_ *domain.LoraTrainingJob, s *versionsAgentStub) { s.status.CheckpointRecoveryRequired = true }, "unavailable", false, 0},
		{"wrong source", func(_ *domain.LoraTrainingJob, s *versionsAgentStub) { s.status.GatewayJobID = "other" }, "", true, 0},
		{"wrong profile", func(_ *domain.LoraTrainingJob, s *versionsAgentStub) { s.status.ProfileID = "other" }, "", true, 0},
		{"bad provenance", func(_ *domain.LoraTrainingJob, s *versionsAgentStub) {
			s.status.Provenance = &domain.LoraTrainingProvenance{GatewayJobID: "other"}
		}, "", true, 0},
		{"path in inventory", func(_ *domain.LoraTrainingJob, s *versionsAgentStub) { s.status.Checkpoints[0].Name = "secret/path" }, "", true, 0},
		{"duplicate", func(_ *domain.LoraTrainingJob, s *versionsAgentStub) {
			s.status.Checkpoints = append(s.status.Checkpoints, s.status.Checkpoints[0])
		}, "", true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			job, agent := versionsFixture()
			tc.change(&job, agent)
			got, err := readCheckpointVersions(context.Background(), agent, job)
			if (err != nil) != tc.wantErr || agent.inspections != tc.inspections {
				t.Fatalf("error=%v inspections=%d", err, agent.inspections)
			}
			if !tc.wantErr && (len(got.Versions) != 1 || got.Versions[0].State != tc.want) {
				t.Fatalf("result: %+v", got)
			}
			data, _ := json.Marshal(got)
			if strings.Contains(string(data), "secret") || strings.Contains(string(data), "agent") {
				t.Fatalf("leaked: %s", data)
			}
		})
	}
}

func TestCheckpointComparisonRejectsDifferentSeedOrAdapter(t *testing.T) {
	weights := map[int]string{26: "first", 100: "final"}
	items := []loratraining.CheckpointAssessment{
		{Case: 1, Step: 26, Seed: "42", SHA256: "first", FaceSimilarity: "near", PromptAdherence: "missing"},
		{Case: 1, Step: 100, Seed: "42", SHA256: "final", Final: true, FaceSimilarity: "different", PromptAdherence: "matches"},
	}
	if !validCheckpointComparison(items, weights, 100) {
		t.Fatal("rejected a complete comparison")
	}
	for _, change := range []func(*loratraining.CheckpointAssessment){
		func(row *loratraining.CheckpointAssessment) { row.Seed = "43" },
		func(row *loratraining.CheckpointAssessment) { row.SHA256 = "first" },
		func(row *loratraining.CheckpointAssessment) { row.FaceSimilarity = "" },
	} {
		bad := append([]loratraining.CheckpointAssessment(nil), items...)
		change(&bad[1])
		if validCheckpointComparison(bad, weights, 100) {
			t.Fatal("accepted unbound comparison data")
		}
	}
}

func TestCheckpointVersionsPublicBoundary(t *testing.T) {
	app := &App{}
	for _, tc := range []struct {
		method, path string
		user         *User
		want         int
	}{
		{"GET", "/api/lora-training/checkpoint-versions/job", nil, 401},
		{"GET", "/api/lora-training/checkpoint-versions/job/frames/1/26", nil, 401},
		{"POST", "/api/lora-training/checkpoint-versions/job", nil, 405},
		{"GET", "/api/lora-training/checkpoint-versions/job", &User{ID: 1}, 403},
		{"GET", "/api/lora-training/checkpoint-versions/job", &User{ID: 1, CanTrainImageLora: true, Disabled: true}, 401},
		{"GET", "/api/lora-training/checkpoint-versions/job", &User{ID: 1, CanTrainImageLora: true, AccountExpiresAt: sql.NullTime{Time: time.Now().Add(-time.Hour), Valid: true}}, 401},
		{"GET", "/api/lora-training/checkpoint-versions/job/extra", &User{ID: 1, CanTrainImageLora: true}, 400},
		{"GET", "/api/lora-training/checkpoint-versions/job/frames/5/26", &User{ID: 1, CanTrainImageLora: true}, 400},
		{"GET", "/api/lora-training/checkpoint-versions/job?owner=2", &User{ID: 1, CanTrainImageLora: true}, 400},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		if tc.user != nil {
			r = r.WithContext(context.WithValue(r.Context(), userCtxKey, tc.user))
		}
		w := httptest.NewRecorder()
		app.publicMux().ServeHTTP(w, r)
		if w.Code != tc.want || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s %s: %d %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}
