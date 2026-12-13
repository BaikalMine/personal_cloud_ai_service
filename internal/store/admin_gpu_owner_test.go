package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
)

func TestAdminGPUOwnerSnapshotScansReadOnlyEvidence(t *testing.T) {
	now := time.Now().UTC()
	owner := strings.Repeat("a", 64)
	marker := domain.HarnessGPUInstanceID(owner, 3)
	for _, tc := range []struct {
		name, executor, instance string
		current, harness         bool
	}{
		{"current Harness", "ollama", marker, true, true},
		{"native Ollama", "ollama", strings.Repeat("b", 32), true, false},
		{"different generation marker", "ollama", domain.HarnessGPUInstanceID(owner, 2), true, false},
		{"different owner marker", "ollama", domain.HarnessGPUInstanceID(strings.Repeat("b", 64), 3), true, false},
		{"stale Harness", "ollama", marker, false, false},
		{"Comfy never Harness", "comfyui", marker, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := sql.OpenDB(adminGPUOwnerTestDriver{query: func(query string, args []driver.NamedValue) (driver.Rows, error) {
				if !strings.HasPrefix(query, "SELECT ") || strings.Contains(query, "FOR UPDATE") ||
					!strings.Contains(query, "w.state IN ('held','uncertain')") || !strings.Contains(query, "p.state IN ('reserved','running')") ||
					len(args) != 1 || args[0].Value != domain.GPUPrimaryResource {
					t.Fatalf("unexpected snapshot query: %s, %v", query, args)
				}
				return &adminGPUOwnerTestRows{values: []driver.Value{now, int64(17), "work", "generation", "held", "dispatching", now.Add(time.Minute),
					"prompt", "", "", "", "permit", "work", tc.executor, "running", tc.current, tc.instance, owner, int64(3)}}, nil
			}})
			defer db.Close()
			got, err := New(db).AdminGPUOwnerSnapshot(context.Background())
			if err != nil || !got.At.Equal(now) || got.Revision != 17 || got.Work.PromptID != "prompt" || !got.Work.LeaseUntil.Equal(now.Add(time.Minute)) ||
				got.Permit.WorkID != got.Work.ID || got.Permit.HarnessTask != tc.harness || got.Permit.CurrentOllamaOwner != tc.current {
				t.Fatalf("snapshot=%+v err=%v", got, err)
			}
		})
	}
}

func TestAdminGPUOwnerSnapshotEmptyAndUnavailable(t *testing.T) {
	problem := errors.New("synthetic read failure")
	for _, wantErr := range []error{nil, problem} {
		db := sql.OpenDB(adminGPUOwnerTestDriver{query: func(string, []driver.NamedValue) (driver.Rows, error) {
			if wantErr != nil {
				return nil, wantErr
			}
			return &adminGPUOwnerTestRows{values: []driver.Value{time.Now(), int64(0), "", "", "", "", nil,
				"", "", "", "", "", "", "", "", false, "", "", int64(0)}}, nil
		}})
		got, err := New(db).AdminGPUOwnerSnapshot(context.Background())
		db.Close()
		if !errors.Is(err, wantErr) || got.Work != (AdminGPUOwnerWork{}) || got.Permit != (AdminGPUOwnerPermit{}) || got.At.IsZero() != (wantErr != nil) {
			t.Fatalf("snapshot=%+v err=%v; expected err=%v", got, err, wantErr)
		}
	}
}

// No live database: the connector only supports reading one synthetic row.
type adminGPUOwnerTestDriver struct {
	driver.Conn
	query func(string, []driver.NamedValue) (driver.Rows, error)
}

func (d adminGPUOwnerTestDriver) Connect(context.Context) (driver.Conn, error) { return d, nil }
func (d adminGPUOwnerTestDriver) Driver() driver.Driver                        { return nil }
func (d adminGPUOwnerTestDriver) Close() error                                 { return nil }
func (d adminGPUOwnerTestDriver) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	return d.query(query, args)
}

type adminGPUOwnerTestRows struct {
	values []driver.Value
	sent   bool
}

func (r *adminGPUOwnerTestRows) Columns() []string { return make([]string, len(r.values)) }
func (r *adminGPUOwnerTestRows) Close() error      { return nil }
func (r *adminGPUOwnerTestRows) Next(dest []driver.Value) error {
	if r.sent {
		return io.EOF
	}
	copy(dest, r.values)
	r.sent = true
	return nil
}
