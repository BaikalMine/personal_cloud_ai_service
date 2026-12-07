package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/store"
)

func TestAdminGPUOwnerClaims(t *testing.T) {
	now := time.Now().UTC()
	work := func(kind domain.GPUWorkKind, phase, prompt string) store.AdminGPUOwnerWork {
		return store.AdminGPUOwnerWork{ID: "private-work", Kind: kind, Phase: phase, PromptID: prompt,
			State: domain.GPUWorkHeld, LeaseUntil: now.Add(time.Minute)}
	}
	assistant := work(domain.GPUWorkAssistant, "running", "")
	assistant.InferenceState = "running"
	expired := assistant
	expired.LeaseUntil = now
	settled := assistant
	settled.InferenceState = "completed"
	uncertain := assistant
	uncertain.State = domain.GPUWorkUncertain
	unconfirmedInference := assistant
	unconfirmedInference.InferenceState = "uncertain"
	managed := work(domain.GPUWorkGeneration, "dispatching", "managed-prompt")
	dispatch := managed
	dispatch.PromptID = ""
	ultra := work(domain.GPUWorkHarnessUltra, "running", "managed-prompt")
	training := work(domain.GPUWorkTraining, "dispatching", "")
	comfy := store.AdminGPUOwnerPermit{ID: "private-permit", Executor: "comfyui", State: "running"}
	bound := comfy
	bound.WorkID = managed.ID
	ollama := store.AdminGPUOwnerPermit{ID: "private-ollama", Executor: "ollama", State: "running", CurrentOllamaOwner: true}
	harness := ollama
	harness.HarnessTask = true
	staleOllama := ollama
	staleOllama.CurrentOllamaOwner = false
	none, noPermit := store.AdminGPUOwnerWork{}, store.AdminGPUOwnerPermit{}
	running := func(id string) adminGPUOwnerEvidence {
		return adminGPUOwnerEvidence{comfyRunning: []string{id}, guardedComfy: true}
	}
	for _, tc := range []struct {
		name        string
		work        store.AdminGPUOwnerWork
		permit      store.AdminGPUOwnerPermit
		evidence    adminGPUOwnerEvidence
		state, kind string
		claims      int
	}{
		{"no claim isn't idle", none, noPermit, adminGPUOwnerEvidence{}, "unknown", "", 0},
		{"claimed assistant is not Harness", assistant, noPermit, adminGPUOwnerEvidence{}, "running", "prompt_assistant", 1},
		{"expired lease", expired, noPermit, adminGPUOwnerEvidence{}, "unknown", "", 1},
		{"settled inference still holds reservation", settled, noPermit, adminGPUOwnerEvidence{}, "reserved", "prompt_assistant", 1},
		{"uncertain holder", uncertain, noPermit, adminGPUOwnerEvidence{}, "unknown", "", 1},
		{"unconfirmed inference", unconfirmedInference, noPermit, adminGPUOwnerEvidence{}, "unknown", "", 1},
		{"native Ollama started isn't execution", none, ollama, adminGPUOwnerEvidence{}, "reserved", "ollama", 1},
		{"Harness retained pool", none, harness, adminGPUOwnerEvidence{}, "reserved", "harness", 1},
		{"stale Ollama owner", none, staleOllama, adminGPUOwnerEvidence{}, "unknown", "", 1},
		{"bound permit during dispatch", managed, bound, adminGPUOwnerEvidence{}, "reserved", "generation", 1},
		{"bound permit and prompt deduplicate", managed, bound, running("managed-prompt"), "running", "generation", 1},
		{"bound early dispatch prompt deduplicates", dispatch, bound, running("early-prompt"), "running", "generation", 1},
		{"bound permit doesn't absorb another prompt", managed, bound, running("external-prompt"), "conflict", "", 2},
		{"Harness Ultra acknowledgement may be queued", ultra, bound, adminGPUOwnerEvidence{}, "reserved", "harness_ultra", 1},
		{"Harness Ultra queue running", ultra, bound, running("managed-prompt"), "running", "harness_ultra", 1},
		{"Comfy permit with no verified runner", none, comfy, adminGPUOwnerEvidence{}, "reserved", "comfyui", 1},
		{"direct Comfy permit and prompt deduplicate", none, comfy, running("direct-prompt"), "running", "comfyui", 1},
		{"unguarded Comfy with no permit", none, noPermit, adminGPUOwnerEvidence{comfyRunning: []string{"external"}}, "running", "comfyui", 1},
		{"unpermitted pending isn't ownership", none, noPermit, adminGPUOwnerEvidence{comfyPending: []string{"pending"}}, "unknown", "", 0},
		{"agent-verified training", training, noPermit, adminGPUOwnerEvidence{trainingRunning: true}, "running", "lora_training", 1},
		{"mining", none, noPermit, adminGPUOwnerEvidence{miningGroups: 1}, "running", "mining", 1},
		{"mining overlaps reservation", none, harness, adminGPUOwnerEvidence{miningGroups: 1}, "conflict", "", 2},
		{"independent mining groups", none, noPermit, adminGPUOwnerEvidence{miningGroups: 2}, "conflict", "", 2},
		{"independent assistant and native permit", assistant, ollama, adminGPUOwnerEvidence{}, "conflict", "", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveAdminGPUOwner(now, store.AdminGPUOwnerSnapshot{At: now, Work: tc.work, Permit: tc.permit}, tc.evidence)
			if got.State != tc.state || got.Kind != tc.kind || len(got.Claims) != tc.claims {
				t.Fatalf("owner=%+v, want %s/%s with %d claims", got, tc.state, tc.kind, tc.claims)
			}
		})
	}
	got := resolveAdminGPUOwner(now, store.AdminGPUOwnerSnapshot{At: now, Work: managed, Permit: bound}, running("managed-prompt"))
	body, err := json.Marshal(got)
	want := `{"state":"running","kind":"generation","observed_at":"` + now.Format(time.RFC3339Nano) + `","claims":[{"kind":"generation","state":"running"}]}`
	if err != nil || string(body) != want {
		t.Fatalf("JSON leaked private evidence or changed contract: %s (%v)", body, err)
	}
	if body, _ := json.Marshal(unknownAdminGPUOwner()); string(body) != `{"state":"unknown","claims":[]}` {
		t.Fatalf("unknown JSON: %s", body)
	}
}

func TestAdminGPUOwnerSnapshotsRejectTransitions(t *testing.T) {
	now := time.Now()
	before := store.AdminGPUOwnerSnapshot{At: now, Revision: 8,
		Work:   store.AdminGPUOwnerWork{ID: "same-work", LeaseUntil: now.Add(time.Minute)},
		Permit: store.AdminGPUOwnerPermit{ID: "same-permit", State: "running"}}
	after := before
	after.At = now.Add(time.Second)
	after.Work.LeaseUntil = now.Add(2 * time.Minute)
	if !sameAdminGPUOwnerSnapshot(before, after) {
		t.Fatal("lease heartbeat should not look like a new owner")
	}
	for _, mutate := range []func(*store.AdminGPUOwnerSnapshot){
		func(s *store.AdminGPUOwnerSnapshot) { s.Work.LeaseUntil = s.At },
		func(s *store.AdminGPUOwnerSnapshot) { s.Work.PromptID = "different-prompt" },
		func(s *store.AdminGPUOwnerSnapshot) { s.Permit.ID = "replacement" },
		func(s *store.AdminGPUOwnerSnapshot) { s.Revision++ },
	} {
		changed := after
		mutate(&changed)
		if sameAdminGPUOwnerSnapshot(before, changed) {
			t.Fatalf("transition accepted: %+v", changed)
		}
	}
}

func TestAdminGPUOwnerMiningFreshness(t *testing.T) {
	now := time.Now().UTC()
	inventory := mining.Inventory{CollectedAt: now, States: []mining.State{
		{CollectedAt: now.Add(-time.Second), Available: true, Running: true, PIDs: []int{10, 11}},
		{CollectedAt: now, Available: true, Running: false},
	}}
	if got, until := adminGPUOwnerMining(inventory, now); got != 1 || !until.Equal(now.Add(4*time.Second)) {
		t.Fatalf("one live miner group: %d %v", got, until)
	}
	for _, at := range []time.Time{{}, now.Add(-5 * time.Second), now.Add(6 * time.Second)} {
		inventory.CollectedAt = at
		if got, _ := adminGPUOwnerMining(inventory, now); got != 0 {
			t.Fatalf("accepted stale/missing/future inventory: %s", at)
		}
	}
	inventory.CollectedAt = now
	inventory.States[0].PIDs = nil
	if got, _ := adminGPUOwnerMining(inventory, now); got != 0 {
		t.Fatal("reported execution without an observed process")
	}
}

func TestAdminGPUOwnerComfyQueueReadOnly(t *testing.T) {
	base, err := url.Parse("http://comfy.test/comfy?ignored=true")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body   string
		status int
		ok     bool
	}{
		{`{"queue_running":[[1,"running-id"]],"queue_pending":[[2,"pending-id"]]}`, http.StatusOK, true},
		{`{"queue_running":[[1,"running-id"]]}`, http.StatusOK, false},
		{`{"queue_running":[[1,{}]],"queue_pending":[]}`, http.StatusOK, false},
		{`{"queue_running":[[1,"same"]],"queue_pending":[[1,"same"]]}`, http.StatusOK, false},
		{`{"queue_running":[[1,"running-id"]],"queue_pending":[]}`, http.StatusFound, false},
	} {
		transport := adminGPUOwnerTestTransport(func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodGet || r.URL.Path != "/comfy/queue" || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer synthetic" {
				t.Errorf("unexpected queue request: %s %s", r.Method, r.URL)
			}
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body)),
				Header: http.Header{"Location": {"/do-not-follow"}}}, nil
		})
		a := &App{cfg: Config{ComfyUIUpstream: base, ComfyUIUpstreamAuthHeader: "Bearer synthetic"}}
		running, pending := a.adminGPUOwnerComfyQueue(context.Background(), transport)
		if tc.ok && (!slices.Equal(running, []string{"running-id"}) || !slices.Equal(pending, []string{"pending-id"})) ||
			!tc.ok && (running != nil || pending != nil) {
			t.Fatalf("queue %s: running=%v pending=%v", tc.body, running, pending)
		}
	}
}

type adminGPUOwnerTestTransport func(*http.Request) (*http.Response, error)

func (f adminGPUOwnerTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAdminGPUOwnerCacheWaitsAfterDashboardPollGap(t *testing.T) {
	now := time.Now()
	c := adminGPUOwnerCache{next: now.Add(-8 * time.Second), result: adminGPUOwnerResult{
		owner: AdminGPUOwner{State: "reserved", Kind: "ollama"}, until: now.Add(-5 * time.Second),
	}}
	ctx := context.Background()
	started, release := make(chan struct{}), make(chan struct{})
	c.refresh(ctx, func(ctx context.Context) adminGPUOwnerResult {
		close(started)
		select {
		case <-release:
			at := time.Now().UTC()
			return adminGPUOwnerResult{owner: AdminGPUOwner{State: "running", Kind: "mining", ObservedAt: &at,
				Claims: []AdminGPUOwnerClaim{{Kind: "mining", State: "running"}}}, until: at.Add(adminGPUOwnerTTL)}
		case <-ctx.Done():
			return adminGPUOwnerResult{}
		}
	})
	<-started
	c.refresh(ctx, func(context.Context) adminGPUOwnerResult {
		t.Error("second refresh should not run in the same flight")
		return adminGPUOwnerResult{}
	})
	// A caller with a shorter deadline must not wait for the full probe.
	short, cancel := context.WithTimeout(ctx, 25*time.Millisecond)
	defer cancel()
	start := time.Now()
	if got := c.get(short); got.State != "unknown" || time.Since(start) > 500*time.Millisecond {
		t.Fatalf("slow refresh returned %+v after %s", got, time.Since(start))
	}
	timer := time.AfterFunc(150*time.Millisecond, func() { close(release) })
	defer timer.Stop()
	got := c.get(ctx)
	if got.State != "running" || got.Kind != "mining" || got.ObservedAt == nil {
		t.Fatalf("healthy in-flight probe wasn't returned on an expired cache: %+v", got)
	}
	got.Claims[0].Kind = "mutated"
	*got.ObservedAt = time.Time{}
	if cached := c.get(ctx); cached.Claims[0].Kind != "mining" || cached.ObservedAt.IsZero() {
		t.Fatalf("caller mutated shared snapshot: %+v", cached)
	}
}

func TestAdminGPUOwnerCacheCapsColdRead(t *testing.T) {
	ctx := context.Background()
	var c adminGPUOwnerCache
	finished := make(chan struct{})
	c.refresh(ctx, func(probe context.Context) adminGPUOwnerResult {
		defer close(finished)
		<-probe.Done()
		return adminGPUOwnerResult{}
	})
	start := time.Now()
	got := c.get(ctx)
	elapsed := time.Since(start)
	if got.State != "unknown" || elapsed > adminGPUOwnerReadBudget+350*time.Millisecond {
		t.Fatalf("cold read returned %+v after %s", got, elapsed)
	}
	<-finished
}
