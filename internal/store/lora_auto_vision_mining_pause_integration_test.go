package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"ai-access-gateway/internal/store"
)

// Only TEST_AUTO_VERIFICATION_DATABASE_URL is used; it must be disposable.
func applyAutoVisionMiningTestMigration(t *testing.T, db *sql.DB) {
	t.Helper()
	var exists bool
	if err := db.QueryRow(`SELECT to_regclass('public.lora_auto_vision_mining_pauses') IS NOT NULL`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists {
		return
	}
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "database", "lora_auto_vision_mining_migration.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var statements []string
	ast.Inspect(file, func(n ast.Node) bool {
		kv, ok := n.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok || key.Name != "statements" {
			return true
		}
		list, ok := kv.Value.(*ast.CompositeLit)
		if !ok {
			t.Fatal("missing statements")
		}
		for _, item := range list.Elts {
			literal, ok := item.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				t.Fatal("invalid statement")
			}
			value, err := strconv.Unquote(literal.Value)
			if err != nil {
				t.Fatal(err)
			}
			statements = append(statements, value)
		}
		return false
	})
	if len(statements) != 1 {
		t.Fatalf("migration statements=%d", len(statements))
	}
	if _, err := db.Exec(statements[0]); err != nil {
		t.Fatal(err)
	}
}

func TestAutoVisionMiningPausePreparationIntegration(t *testing.T) {
	db := autoClaimDB(t)
	applyAutoVisionMiningTestMigration(t, db)
	ctx := context.Background()
	for _, initiallyRunning := range []bool{false, true} {
		t.Run(fmt.Sprintf("running_%v", initiallyRunning), func(t *testing.T) {
			f := newAutoClaimFixtureWithSubmit(t, db, false)
			if _, err := db.ExecContext(ctx, `UPDATE users SET pause_mining_for_quick_generation=true WHERE id=$1`, f.userID); err != nil {
				t.Fatal(err)
			}
			minerID, err := f.repo.CreateMiner(ctx, store.CreateMinerParams{Name: "synthetic", ScriptPath: `C:\synthetic\` + f.workID + `.bat`, ProcessName: "synthetic.exe", IconData: []byte{}, Enabled: true, CreatedByUserID: f.userID})
			if err != nil {
				t.Fatal(err)
			}
			p := store.AutoVisionMiningPause{WorkID: f.workID, LeaseID: "lease-" + f.workID, UserID: f.userID, MinerID: minerID, OriginalRunning: initiallyRunning}
			if initiallyRunning {
				p.CommandSession = f.executor.ID[:32]
				p.CommandRevision = 1
			}
			var wg sync.WaitGroup
			type reply struct {
				value store.AutoVisionMiningPause
				err   error
			}
			results := make(chan reply, 2)
			for i := 0; i < 2; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					got, err := f.repo.PrepareAutoVisionMiningPause(ctx, p, "synthetic-lease", f.verificationID, f.source)
					results <- reply{got, err}
				}()
			}
			wg.Wait()
			close(results)
			want := "not_required"
			if initiallyRunning {
				want = "prepared"
			}
			for result := range results {
				if result.err != nil || result.value.State != want || result.value.OriginalRunning != initiallyRunning || result.value.CommandSession != p.CommandSession || result.value.CommandRevision != p.CommandRevision {
					t.Fatalf("prepared=%+v err=%v", result.value, result.err)
				}
			}
			var count int
			var resume bool
			var state string
			if err := db.QueryRowContext(ctx, `SELECT count(*),bool_or(l.resume_mining),max(p.state) FROM lora_auto_vision_mining_pauses p JOIN quick_generation_mining_leases l ON l.id=p.mining_lease_id WHERE p.work_id=$1`, f.workID).Scan(&count, &resume, &state); err != nil || count != 1 || resume != initiallyRunning || state != want {
				t.Fatalf("persisted=%d resume=%v state=%q err=%v", count, resume, state, err)
			}
			changed := p
			changed.LeaseID += "-other"
			if _, err := f.repo.PrepareAutoVisionMiningPause(ctx, changed, "synthetic-lease", f.verificationID, f.source); !errors.Is(err, store.ErrGPUWorkConflict) {
				t.Fatalf("changed identity=%v", err)
			}
			if initiallyRunning {
				changed = p
				changed.CommandRevision++
				if _, err := f.repo.PrepareAutoVisionMiningPause(ctx, changed, "synthetic-lease", f.verificationID, f.source); !errors.Is(err, store.ErrGPUWorkConflict) {
					t.Fatalf("changed command=%v", err)
				}
			}
			if _, err := f.repo.PrepareAutoVisionMiningPause(ctx, p, "foreign-lease", f.verificationID, f.source); !errors.Is(err, store.ErrGPUWorkConflict) {
				t.Fatalf("foreign lease=%v", err)
			}
			if _, err := db.ExecContext(ctx, `UPDATE users SET pause_mining_for_quick_generation=false WHERE id=$1`, f.userID); err != nil {
				t.Fatal(err)
			}
			if _, err := f.repo.PrepareAutoVisionMiningPause(ctx, p, "synthetic-lease", f.verificationID, f.source); !errors.Is(err, store.ErrGPUWorkConflict) {
				t.Fatalf("revoked preference=%v", err)
			}
			if strings.TrimSpace(state) == "" {
				t.Fatal("missing durable state")
			}
		})
	}
}
