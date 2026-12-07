package gateway

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"fmt"
	"net/url"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/miningagent"
	"ai-access-gateway/internal/store"
)

func applyVisionMiningPermitTestMigration(t *testing.T, db *sql.DB) {
	t.Helper()
	var def string
	if err:=db.QueryRow(`SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid='gpu_executor_permits'::regclass AND conname='gpu_executor_permits_executor_check'`).Scan(&def); err!=nil { t.Fatal(err) }
	if strings.Contains(def,"vision_mining") { return }
	file,err:=parser.ParseFile(token.NewFileSet(),filepath.Join("..","database","lora_vision_mining_gpu_permit_migration.go"),nil,0); if err!=nil { t.Fatal(err) }
	var statements []string
	ast.Inspect(file,func(n ast.Node) bool { kv,ok:=n.(*ast.KeyValueExpr); if !ok { return true }; key,ok:=kv.Key.(*ast.Ident); if !ok || key.Name!="statements" { return true }; list,ok:=kv.Value.(*ast.CompositeLit); if !ok { t.Fatal("missing migration") }; for _,item:=range list.Elts { literal,ok:=item.(*ast.BasicLit); if !ok || literal.Kind!=token.STRING { t.Fatal("invalid statement") }; value,err:=strconv.Unquote(literal.Value); if err!=nil { t.Fatal(err) }; statements=append(statements,value) }; return false })
	if len(statements)!=3 { t.Fatalf("migration statements=%d",len(statements)) }
	tx,err:=db.Begin(); if err!=nil { t.Fatal(err) }; defer tx.Rollback()
	for _,statement:=range statements { if _,err=tx.Exec(statement); err!=nil { t.Fatal(err) } }; if err=tx.Commit(); err!=nil { t.Fatal(err) }
}

func TestVisionMiningPermitSurvivesGuardLossSyntheticIntegration(t *testing.T) {
	dsn:=os.Getenv("TEST_AUTO_VERIFICATION_DATABASE_URL"); if dsn=="" { t.Skip("dedicated TEST_AUTO_VERIFICATION_DATABASE_URL not set") }
	u,err:=url.Parse(dsn); if err!=nil || (u.Scheme!="postgres" && u.Scheme!="postgresql") { t.Skip("test requires PostgreSQL URL DSN") }
	tag:=fmt.Sprintf("synthetic_mining_fence_%d",time.Now().UnixNano()); query:=u.Query(); query.Set("application_name",tag); u.RawQuery=query.Encode(); t.Setenv("TEST_AUTO_VERIFICATION_DATABASE_URL",u.String())
	f:=visionMiningPermitFixture(t); ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second); defer cancel()
	p,request:=syntheticVisionMiningPermit(t)
	controller:=&fencedTestMiner{}
	entered,proceed,done:=make(chan struct{}),make(chan struct{}),make(chan error,1)
	go func(){ done<-f.app.store.WithGPUAdmissionGuard(ctx,func() error { if err:=f.app.store.ReserveVisionMiningPermit(ctx,p); err!=nil { return err }; close(entered); select { case <-proceed: _,err:=miningagent.StartVisionMiningWithPermit(ctx,controller,f.app.store,p,request); return err; case <-ctx.Done(): return ctx.Err() } }) }()
	defer func(){ select { case <-proceed: default: close(proceed) }; select { case <-done: case <-time.After(2*time.Second): } }()
	select { case <-entered: case err:=<-done: t.Fatalf("owner=%v",err); case <-ctx.Done(): t.Fatal(ctx.Err()) }
	rows,err:=f.db.QueryContext(ctx,`SELECT DISTINCT a.pid FROM pg_stat_activity a JOIN pg_locks l ON l.pid=a.pid WHERE a.application_name=$1 AND a.datname=current_database() AND l.locktype='advisory' AND l.granted`,tag); if err!=nil { t.Fatal(err) }
	var pids []int; for rows.Next(){ var pid int; if err=rows.Scan(&pid); err!=nil { rows.Close(); t.Fatal(err) }; pids=append(pids,pid) }; if err=rows.Err(); err!=nil { rows.Close(); t.Fatal(err) }; rows.Close()
	if len(pids)!=1 { t.Fatalf("synthetic lock owners=%d",len(pids)) }
	var terminated bool; if err=f.db.QueryRowContext(ctx,`SELECT pg_terminate_backend($1)`,pids[0]).Scan(&terminated); err!=nil || !terminated { t.Fatalf("terminate synthetic backend: %v",err) }
	var admission domain.GPUAdmission
	for {
		err=f.app.store.WithGPUAdmissionGuard(ctx,func() error { work,err:=f.app.store.EnqueueGPUWork(ctx,domain.GPUWorkRequest{ID:"synthetic-guard-loss-work",ResourceID:domain.GPUPrimaryResource,Kind:domain.GPUWorkAssistant,JobKey:"synthetic-guard-loss-work",UserID:f.user.ID}); if err!=nil { return err }; admission,err=f.app.store.AcquireGPUWork(ctx,work.ID,"synthetic-lease",time.Minute); return err })
		if !errors.Is(err,store.ErrGPUWorkConflict) { break }; select { case <-ctx.Done(): t.Fatal(ctx.Err()); case <-time.After(20*time.Millisecond): }
	}
	if err!=nil || admission.Granted || admission.WaitCode!="external_work" { t.Fatalf("guard-loss GPU admission=%+v err=%v",admission,err) }
	close(proceed)
	select { case err:=<-done: if err!=nil { t.Fatal(err) }; case <-ctx.Done(): t.Fatal(ctx.Err()) }
	if controller.starts.Load()!=1 { t.Fatalf("synthetic starts=%d",controller.starts.Load()) }
	if _,err:=miningagent.StartVisionMiningWithPermit(ctx,controller,store.New(f.db),p,request); err==nil || controller.starts.Load()!=1 { t.Fatal("lost guard allowed repeated start") }
}

func visionMiningPermitFixture(t *testing.T) *dispatchFixture {
	t.Helper()
	dsn:=os.Getenv("TEST_AUTO_VERIFICATION_DATABASE_URL"); if dsn=="" { t.Skip("dedicated TEST_AUTO_VERIFICATION_DATABASE_URL not set") }
	t.Setenv("TEST_DATABASE_URL",dsn)
	f:=gpuDispatchFixture(t)
	applyVisionMiningPermitTestMigration(t,f.db)
	ctx:=context.Background()
	if err:=f.app.store.EnsurePrimaryGPUResource(ctx); err!=nil { t.Fatal(err) }
	resource,err:=f.app.store.GPUResource(ctx,domain.GPUPrimaryResource); if err!=nil { t.Fatal(err) }
	if _,err=f.app.store.ObserveGPUResource(ctx,resource.ID,resource.Revision,"idle","synthetic",30*time.Second); err!=nil { t.Fatal(err) }
	return f
}

func syntheticVisionMiningPermit(t *testing.T) (store.VisionMiningPermit,mining.Request) {
	t.Helper()
	request:=mining.Request{ScriptPath:`C:\synthetic\miner.bat`,ProcessName:"synthetic.exe"}
	hash,err:=miningagent.VisionMiningCommandHash(request); if err!=nil { t.Fatal(err) }
	return store.VisionMiningPermit{ID:strings.Repeat("a",32),InstanceID:strings.Repeat("b",32),Token:strings.Repeat("c",64),CommandSHA256:hash},request
}

func TestVisionMiningRealCoordinatorFenceSyntheticIntegration(t *testing.T) {
	f:=visionMiningPermitFixture(t); ctx:=context.Background()
	p,request:=syntheticVisionMiningPermit(t)
	if err:=f.app.store.ReserveVisionMiningPermit(ctx,p); err!=nil { t.Fatal(err) }
	controller:=&fencedTestMiner{}
	wrong:=p; wrong.Token=strings.Repeat("d",64)
	changed:=request; changed.ScriptPath=`C:\synthetic\other.bat`
	if _,err:=miningagent.StartVisionMiningWithPermit(ctx,controller,f.app.store,p,changed); err==nil || controller.starts.Load()!=0 { t.Fatal("changed command dispatched") }
	if _,err:=miningagent.StartVisionMiningWithPermit(ctx,controller,f.app.store,wrong,request); err==nil || controller.starts.Load()!=0 { t.Fatal("foreign permit dispatched") }
	if _,err:=miningagent.StartVisionMiningWithPermit(ctx,controller,f.app.store,p,request); err!=nil || controller.starts.Load()!=1 { t.Fatalf("start=%v calls=%d",err,controller.starts.Load()) }
	if _,err:=miningagent.StartVisionMiningWithPermit(ctx,controller,store.New(f.db),p,request); err==nil || controller.starts.Load()!=1 { t.Fatal("restart replayed start") }
	if err:=f.app.store.FinishGPUExecutorPermit(ctx,domain.GPUExecutorPermitRequest{ID:p.ID,InstanceID:p.InstanceID,Token:p.Token,Executor:"vision_mining"},"quiesced"); !errors.Is(err,store.ErrGPUWorkInput) { t.Fatalf("generic release accepted: %v",err) }
	if _,err:=f.app.gpuCoordinator.admit(ctx,domain.GPUWorkAssistant,"synthetic-coordinator",&f.user,"synthetic-lease",time.Now()); err==nil { t.Fatal("coordinator admitted GPU during mining permit") }
	var state string
	if err:=f.db.QueryRowContext(ctx,`SELECT state FROM gpu_executor_permits WHERE id=$1`,p.ID).Scan(&state); err!=nil || state!="running" { t.Fatalf("permit=%q err=%v",state,err) }
}

func TestVisionMiningPermitRealAcquireRaceSyntheticIntegration(t *testing.T) {
	f:=visionMiningPermitFixture(t); ctx:=context.Background()
	work,err:=f.app.store.EnqueueGPUWork(ctx,domain.GPUWorkRequest{ID:"synthetic-work",ResourceID:domain.GPUPrimaryResource,Kind:domain.GPUWorkAssistant,JobKey:"synthetic-work",UserID:f.user.ID}); if err!=nil { t.Fatal(err) }
	p,_:=syntheticVisionMiningPermit(t)
	var wg sync.WaitGroup; wg.Add(2)
	var reserveErr,acquireErr error; var admission domain.GPUAdmission
	go func(){ defer wg.Done(); reserveErr=f.app.store.ReserveVisionMiningPermit(ctx,p) }()
	go func(){ defer wg.Done(); admission,acquireErr=f.app.store.AcquireGPUWork(ctx,work.ID,"synthetic-lease",time.Minute) }()
	wg.Wait()
	if acquireErr!=nil { t.Fatal(acquireErr) }
	if reserveErr==nil && admission.Granted { t.Fatal("both miner and GPU admitted") }
	if reserveErr!=nil && !errors.Is(reserveErr,store.ErrGPUExecutorBusy) { t.Fatal(reserveErr) }
	if reserveErr==nil && admission.WaitCode!="external_work" { t.Fatalf("GPU wait=%q",admission.WaitCode) }
	if admission.Granted && !errors.Is(reserveErr,store.ErrGPUExecutorBusy) { t.Fatal("miner not fenced by active GPU") }
}

func TestVisionMiningPermitExternalExecutorRaceSyntheticIntegration(t *testing.T) {
	for _, executor := range []string{domain.GPUExecutorComfyUI, domain.GPUExecutorOllama} {
		t.Run(executor, func(t *testing.T) {
			f := visionMiningPermitFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			p, _ := syntheticVisionMiningPermit(t)
			input := domain.GPUExecutorPermitRequest{
				Executor: executor, ID: strings.Repeat("d", 32),
				InstanceID: strings.Repeat("e", 32), Token: strings.Repeat("f", 64),
			}
			if executor == domain.GPUExecutorOllama {
				owner := domain.GPUInferenceExecutor{ID: strings.Repeat("1", 64), Generation: 1, Token: strings.Repeat("2", 64)}
				if err := f.app.store.RegisterOwnedInferenceExecutor(ctx, owner); err != nil {
					t.Fatal(err)
				}
				input.OwnerID, input.OwnerGeneration, input.OwnerToken = owner.ID, owner.Generation, owner.Token
			}
			start := make(chan struct{})
			var wg sync.WaitGroup
			var miningErr, executorErr error
			wg.Add(2)
			go func() {
				defer wg.Done()
				<-start
				miningErr = f.app.store.ReserveVisionMiningPermit(ctx, p)
			}()
			go func() {
				defer wg.Done()
				<-start
				_, executorErr = f.app.store.ReserveGPUExecutorPermit(ctx, input)
			}()
			close(start)
			wg.Wait()
			if (miningErr == nil) == (executorErr == nil) {
				t.Fatalf("expected exactly one reservation: mining=%v executor=%v", miningErr, executorErr)
			}
			if miningErr != nil && !errors.Is(miningErr, store.ErrGPUExecutorBusy) {
				t.Fatalf("mining reservation: %v", miningErr)
			}
			if executorErr != nil && !errors.Is(executorErr, store.ErrGPUExecutorBusy) {
				t.Fatalf("executor reservation: %v", executorErr)
			}
			active, err := f.app.store.ActiveGPUExecutorPermit(ctx, domain.GPUPrimaryResource)
			if err != nil {
				t.Fatal(err)
			}
			if miningErr == nil && active.ID != p.ID || executorErr == nil && active.ID != input.ID {
				t.Fatalf("unexpected active permit: %+v", active)
			}
		})
	}
}

func TestVisionMiningPermitAgentProtocolSyntheticIntegration(t *testing.T) {
	f := visionMiningPermitFixture(t)
	ctx := context.Background()
	controller := &fencedTestMiner{}
	const token = "synthetic-agent-token-000000000000000000"
	agent, err := miningagent.NewFencedServer(token, controller)
	if err != nil { t.Fatal(err) }
	if err = agent.EnableGPUStartPermits(f.app.store); err != nil { t.Fatal(err) }
	request := httptest.NewRequest(http.MethodGet, "/v4/capabilities", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	agent.Handler().ServeHTTP(response, request)
	var capability struct { Required bool `json:"gpu_start_permit_required"`; Session string `json:"owner_session"` }
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &capability) != nil || !capability.Required || capability.Session == "" { t.Fatalf("capability: %d %s", response.Code, response.Body.String()) }
	p, miner := syntheticVisionMiningPermit(t)
	p.InstanceID = capability.Session
	if err = f.app.store.ReserveVisionMiningPermit(ctx, p); err != nil { t.Fatal(err) }
	body, err := json.Marshal(map[string]any{"session": capability.Session, "revision": 1, "miner": miner, "permit": map[string]string{"id": p.ID, "instance_id": p.InstanceID, "token": p.Token, "command_sha256": p.CommandSHA256}})
	if err != nil { t.Fatal(err) }
	send := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/v4/start", bytes.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		agent.Handler().ServeHTTP(w, r)
		return w
	}
	if w := send(); w.Code != http.StatusOK { t.Fatalf("start: %d %s", w.Code, w.Body.String()) }
	if w := send(); w.Code != http.StatusConflict || controller.starts.Load() != 1 { t.Fatalf("replay: %d starts=%d", w.Code, controller.starts.Load()) }
	if _, err = f.app.gpuCoordinator.admit(ctx, domain.GPUWorkAssistant, "synthetic-agent-protocol", &f.user, "synthetic-lease", time.Now()); err == nil { t.Fatal("GPU admitted while mining permit active") }
}

func TestVisionMiningGatewayIssuanceSyntheticIntegration(t *testing.T) {
	f := visionMiningPermitFixture(t)
	ctx := context.Background()
	controller := &fencedTestMiner{}
	const token = "synthetic-agent-token-000000000000000000"
	agent, err := miningagent.NewFencedServer(token, controller)
	if err != nil { t.Fatal(err) }
	if err = agent.EnableGPUStartPermits(f.app.store); err != nil { t.Fatal(err) }
	server := httptest.NewServer(agent.Handler())
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil { t.Fatal(err) }
	f.app.mining = mining.NewClient(base, token)
	f.app.cfg.MiningFencedCommands, f.app.cfg.MiningGPUStartPermitEnabled = true, true
	f.app.cfg.ComfyGPUGuardRequired, f.app.cfg.OllamaGPUGuardRequired = true, true
	_, miner := syntheticVisionMiningPermit(t)
	result, err := f.app.miningCommand(ctx, "start", miner, nil)
	if err != nil || !result.State.Running || controller.starts.Load() != 1 { t.Fatalf("start=%+v err=%v starts=%d", result, err, controller.starts.Load()) }
	permit, err := f.app.store.ActiveGPUExecutorPermit(ctx, domain.GPUPrimaryResource)
	if err != nil || permit.Executor != "vision_mining" || permit.State != "running" { t.Fatalf("permit=%+v err=%v", permit, err) }
	if _, err = f.app.miningCommand(ctx, "start", miner, nil); err == nil || controller.starts.Load() != 1 { t.Fatalf("duplicate start err=%v starts=%d", err, controller.starts.Load()) }
	if _, err = f.app.miningCommand(ctx, "stop", miner, nil); err != nil { t.Fatal(err) }
	permit, err = f.app.store.ActiveGPUExecutorPermit(ctx, domain.GPUPrimaryResource)
	if !errors.Is(err, sql.ErrNoRows) { t.Fatalf("confirmed stop retained permit: %+v %v", permit, err) }
}

type syntheticUnconfirmedStopMiner struct { fencedTestMiner; failProof bool }

type syntheticAmbiguousClaim struct { *store.Store; commit bool }

func (c *syntheticAmbiguousClaim) ClaimVisionMiningPermit(ctx context.Context, p store.VisionMiningPermit) (bool, error) {
	if c.commit {
		if _, err := c.Store.ClaimVisionMiningPermit(ctx, p); err != nil { return false, err }
	}
	return false, errors.New("synthetic ambiguous claim")
}

func TestVisionMiningAmbiguousClaimStopSyntheticIntegration(t *testing.T) {
	for _, committed := range []bool{false, true} {
		t.Run(fmt.Sprintf("committed_%v", committed), func(t *testing.T) {
			f := visionMiningPermitFixture(t)
			ctx := context.Background()
			controller := &fencedTestMiner{}
			const token = "synthetic-agent-token-000000000000000000"
			agent, err := miningagent.NewFencedServer(token, controller); if err != nil { t.Fatal(err) }
			if err = agent.EnableGPUStartPermits(&syntheticAmbiguousClaim{Store:f.app.store, commit:committed}); err != nil { t.Fatal(err) }
			server := httptest.NewServer(agent.Handler()); defer server.Close()
			base, err := url.Parse(server.URL); if err != nil { t.Fatal(err) }
			client := mining.NewClient(base, token)
			capability, err := client.GPUStartCapability(ctx); if err != nil { t.Fatal(err) }
			p, miner := syntheticVisionMiningPermit(t); p.InstanceID = capability.Session
			if err = f.app.store.ReserveVisionMiningPermit(ctx, p); err != nil { t.Fatal(err) }
			_, err = client.SendGPUStart(ctx, capability.Session, 1, miner, mining.GPUStartPermit{ID:p.ID,InstanceID:p.InstanceID,Token:p.Token,CommandSHA256:p.CommandSHA256})
			if err == nil || controller.starts.Load()!=0 { t.Fatalf("ambiguous claim dispatched: %v",err) }
			active, err := f.app.store.ActiveGPUExecutorPermit(ctx, domain.GPUPrimaryResource)
			if err != nil || (active.State != "reserved" && active.State != "running") { t.Fatalf("lost fence: %+v %v",active,err) }
			if _, err = client.Fenced(ctx, mining.FencedCommand{Revision:2,Action:"stop",Miner:miner}); err != nil { t.Fatal(err) }
			if _, err = f.app.store.ActiveGPUExecutorPermit(ctx, domain.GPUPrimaryResource); !errors.Is(err,sql.ErrNoRows) { t.Fatalf("reconciliation failed: %v",err) }
			if claimed, err := f.app.store.ClaimVisionMiningPermit(ctx,p); err == nil || claimed { t.Fatal("late claim reopened closed permit") }
		})
	}
}

func TestVisionMiningAgentRestartKeepsUnownedPermitSyntheticIntegration(t *testing.T) {
	f := visionMiningPermitFixture(t)
	ctx := context.Background()
	controller := &fencedTestMiner{}
	const token = "synthetic-agent-token-000000000000000000"
	first, err := miningagent.NewFencedServer(token, controller); if err != nil { t.Fatal(err) }
	if err = first.EnableGPUStartPermits(f.app.store); err != nil { t.Fatal(err) }
	server := httptest.NewServer(first.Handler()); defer server.Close()
	base, err := url.Parse(server.URL); if err != nil { t.Fatal(err) }
	client := mining.NewClient(base, token)
	capability, err := client.GPUStartCapability(ctx); if err != nil { t.Fatal(err) }
	p, miner := syntheticVisionMiningPermit(t); p.InstanceID = capability.Session
	if err = f.app.store.ReserveVisionMiningPermit(ctx, p); err != nil { t.Fatal(err) }
	if _, err = client.SendGPUStart(ctx, capability.Session, 1, miner, mining.GPUStartPermit{ID:p.ID,InstanceID:p.InstanceID,Token:p.Token,CommandSHA256:p.CommandSHA256}); err != nil { t.Fatal(err) }
	second, err := miningagent.NewFencedServer(token, controller); if err != nil { t.Fatal(err) }
	if err = second.EnableGPUStartPermits(f.app.store); err != nil { t.Fatal(err) }
	restarted := httptest.NewServer(second.Handler()); defer restarted.Close()
	base, err = url.Parse(restarted.URL); if err != nil { t.Fatal(err) }
	client = mining.NewClient(base, token)
	if _, err = client.Fenced(ctx, mining.FencedCommand{Revision:2,Action:"stop",Miner:miner}); err != nil { t.Fatal(err) }
	active, err := f.app.store.ActiveGPUExecutorPermit(ctx, domain.GPUPrimaryResource)
	if err != nil || active.ID != p.ID || active.State != "running" { t.Fatalf("restart released foreign owner permit: %+v %v", active, err) }
}

func (c *syntheticUnconfirmedStopMiner) ConfirmOwnedPermitStopped(ctx context.Context, request mining.Request) error {
	if c.failProof { return errors.New("synthetic process proof unavailable") }
	return c.fencedTestMiner.ConfirmOwnedPermitStopped(ctx, request)
}

func TestVisionMiningGatewayLostReplyAndStopProofSyntheticIntegration(t *testing.T) {
	f := visionMiningPermitFixture(t)
	ctx := context.Background()
	controller := &syntheticUnconfirmedStopMiner{failProof:true}
	const token = "synthetic-agent-token-000000000000000000"
	agent, err := miningagent.NewFencedServer(token, controller)
	if err != nil { t.Fatal(err) }
	if err = agent.EnableGPUStartPermits(f.app.store); err != nil { t.Fatal(err) }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v4/start" {
			recorded := httptest.NewRecorder()
			agent.Handler().ServeHTTP(recorded, r)
			if recorded.Code == http.StatusOK { http.Error(w, "synthetic lost reply", http.StatusServiceUnavailable); return }
			w.WriteHeader(recorded.Code)
			return
		}
		agent.Handler().ServeHTTP(w, r)
	}))
	defer server.Close()
	base, err := url.Parse(server.URL); if err != nil { t.Fatal(err) }
	f.app.mining = mining.NewClient(base, token)
	f.app.cfg.MiningFencedCommands, f.app.cfg.MiningGPUStartPermitEnabled = true, true
	f.app.cfg.ComfyGPUGuardRequired, f.app.cfg.OllamaGPUGuardRequired = true, true
	_, miner := syntheticVisionMiningPermit(t)
	if _, err = f.app.miningCommand(ctx, "start", miner, nil); err == nil || controller.starts.Load()!=1 { t.Fatalf("lost response err=%v starts=%d",err,controller.starts.Load()) }
	if _, err = f.app.miningCommand(ctx, "start", miner, nil); err == nil || controller.starts.Load()!=1 { t.Fatalf("replayed start err=%v starts=%d",err,controller.starts.Load()) }
	if _, err = f.app.miningCommand(ctx, "stop", miner, nil); err == nil { t.Fatal("unproven stop accepted") }
	permit, err := f.app.store.ActiveGPUExecutorPermit(ctx, domain.GPUPrimaryResource)
	if err != nil || permit.State != "running" { t.Fatalf("unproven stop released permit: %+v %v",permit,err) }
	controller.failProof = false
	if _, err = f.app.miningCommand(ctx, "stop", miner, nil); err != nil { t.Fatal(err) }
	if _, err = f.app.store.ActiveGPUExecutorPermit(ctx, domain.GPUPrimaryResource); !errors.Is(err,sql.ErrNoRows) { t.Fatalf("confirmed stop retained permit: %v",err) }
}

func TestVisionMiningUnknownStartKeepsRealCoordinatorFencedSyntheticIntegration(t *testing.T) {
	f:=visionMiningPermitFixture(t); ctx:=context.Background(); p,request:=syntheticVisionMiningPermit(t)
	if err:=f.app.store.ReserveVisionMiningPermit(ctx,p); err!=nil { t.Fatal(err) }
	controller:=&recoverableTestMiner{fail:true}
	if _,err:=miningagent.StartVisionMiningWithPermit(ctx,controller,f.app.store,p,request); err==nil { t.Fatal("unknown start accepted") }
	if _,err:=miningagent.StartVisionMiningWithPermit(ctx,controller,store.New(f.db),p,request); err==nil || len(controller.actions)!=1 { t.Fatalf("start replayed: %v",controller.actions) }
	if _,err:=f.app.gpuCoordinator.admit(ctx,domain.GPUWorkAssistant,"synthetic-unknown",&f.user,"synthetic-lease",time.Now()); err==nil { t.Fatal("unknown mining released GPU") }
}
