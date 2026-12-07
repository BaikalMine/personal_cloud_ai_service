package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"sync"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/store"
)

const (
	gpuOwnerRunning  = "running"
	gpuOwnerReserved = "reserved"
	gpuOwnerUnknown  = "unknown"
	gpuOwnerConflict = "conflict"

	adminGPUOwnerTTL          = 5 * time.Second
	adminGPUOwnerRefreshAfter = 2 * time.Second
	adminGPUOwnerProbeBudget  = 1100 * time.Millisecond
	adminGPUOwnerBudget       = 2 * time.Second
	adminGPUOwnerReadBudget   = 1300 * time.Millisecond
)

// AdminGPUOwner describes observed claims, not GPU utilization or admission
// readiness. An unknown result does not mean the GPU is idle.
type AdminGPUOwner struct {
	State      string               `json:"state"`
	Kind       string               `json:"kind,omitempty"`
	ObservedAt *time.Time           `json:"observed_at,omitempty"`
	Claims     []AdminGPUOwnerClaim `json:"claims"`
}

type AdminGPUOwnerClaim struct {
	Kind  string `json:"kind"`
	State string `json:"state"`
}

type adminGPUOwnerResult struct {
	owner AdminGPUOwner
	until time.Time
}

type adminGPUOwnerCache struct {
	mu     sync.Mutex
	flight chan struct{}
	next   time.Time
	result adminGPUOwnerResult
}

// Kick before loading the rest of the dashboard so probes run in parallel.
func (a *App) refreshAdminGPUOwner(ctx context.Context) {
	if a != nil && a.store != nil {
		a.gpuOwnerCache.refresh(ctx, a.readAdminGPUOwner)
	}
}

func (a *App) adminGPUOwner(ctx context.Context) AdminGPUOwner {
	a.refreshAdminGPUOwner(ctx)
	if a == nil || a.store == nil {
		return unknownAdminGPUOwner()
	}
	return a.gpuOwnerCache.get(ctx)
}

func unknownAdminGPUOwner() AdminGPUOwner {
	return AdminGPUOwner{State: gpuOwnerUnknown, Claims: []AdminGPUOwnerClaim{}}
}

func (c *adminGPUOwnerCache) refresh(ctx context.Context, load func(context.Context) adminGPUOwnerResult) {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.flight != nil || now.Before(c.next) || ctx.Err() != nil {
		return
	}
	c.flight = make(chan struct{})
	c.next = now.Add(adminGPUOwnerRefreshAfter)
	go func() {
		// Dashboard responses may finish before the refresh does. Never keep
		// request credentials or hold the cache mutex during I/O.
		probe, cancel := context.WithTimeout(context.Background(), adminGPUOwnerBudget)
		defer cancel()
		result := load(probe)
		c.mu.Lock()
		c.result = result
		close(c.flight)
		c.flight = nil
		c.mu.Unlock()
	}()
}

func (c *adminGPUOwnerCache) get(ctx context.Context) AdminGPUOwner {
	c.mu.Lock()
	result, flight := c.result, c.flight
	c.mu.Unlock()
	if ctx.Err() != nil {
		return unknownAdminGPUOwner()
	}
	if !time.Now().Before(result.until) && flight != nil {
		wait, cancel := context.WithTimeout(ctx, adminGPUOwnerReadBudget)
		defer cancel()
		select {
		case <-wait.Done():
			return unknownAdminGPUOwner()
		case <-flight:
			c.mu.Lock()
			result = c.result
			c.mu.Unlock()
		}
	}
	if !time.Now().Before(result.until) || ctx.Err() != nil {
		return unknownAdminGPUOwner()
	}
	owner := result.owner
	owner.Claims = slices.Clone(owner.Claims)
	if owner.ObservedAt != nil {
		at := *owner.ObservedAt
		owner.ObservedAt = &at
	}
	return owner
}

type adminGPUOwnerEvidence struct {
	comfyRunning, comfyPending []string
	guardedComfy               bool
	miningGroups               int
	miningUntil                time.Time
	trainingRunning            bool
}

func (a *App) readAdminGPUOwner(ctx context.Context) adminGPUOwnerResult {
	started := time.Now()
	before, err := a.store.AdminGPUOwnerSnapshot(ctx)
	if err != nil {
		return adminGPUOwnerResult{}
	}
	evidence := adminGPUOwnerEvidence{guardedComfy: a.cfg.ComfyGPUGuardRequired}
	var probes sync.WaitGroup
	if a.mining.Configured() {
		probes.Go(func() {
			probe, cancel := context.WithTimeout(ctx, adminGPUOwnerProbeBudget)
			defer cancel()
			if inventory, err := a.mining.Inventory(probe); err == nil {
				evidence.miningGroups, evidence.miningUntil = adminGPUOwnerMining(inventory, time.Now())
			}
		})
	}
	if a.cfg.ComfyUIUpstream != nil {
		probes.Go(func() {
			probe, cancel := context.WithTimeout(ctx, adminGPUOwnerProbeBudget)
			defer cancel()
			evidence.comfyRunning, evidence.comfyPending = a.adminGPUOwnerComfyQueue(probe, nil)
		})
	}
	if w := before.Work; w.TrainingID != "" && a.loraTraining.Configured() {
		probes.Go(func() {
			probe, cancel := context.WithTimeout(ctx, adminGPUOwnerProbeBudget)
			defer cancel()
			status, err := a.loraTraining.Status(probe, w.TrainingID)
			evidence.trainingRunning = err == nil && status.ID == w.TrainingID && status.GatewayJobID == w.TrainingKey &&
				status.State == gpuOwnerRunning && !status.ExecutionUnconfirmed
		})
	}
	probes.Wait()
	// Don't join a queue/miner response from one workload with a permit or
	// holder from another. A heartbeat extension alone isn't an owner change.
	checkedAt := time.Now()
	after, err := a.store.AdminGPUOwnerSnapshot(ctx)
	if err != nil || !sameAdminGPUOwnerSnapshot(before, after) {
		return adminGPUOwnerResult{}
	}
	until := started.Add(adminGPUOwnerTTL)
	if n := after.Work.LeaseUntil.Sub(after.At); after.Work.State == domain.GPUWorkHeld && n > 0 {
		until = earlierAdminGPUOwnerTime(until, checkedAt.Add(n))
	}
	if evidence.miningGroups > 0 {
		until = earlierAdminGPUOwnerTime(until, evidence.miningUntil)
	}
	return adminGPUOwnerResult{owner: resolveAdminGPUOwner(started.UTC(), after, evidence), until: until}
}

func sameAdminGPUOwnerSnapshot(before, after store.AdminGPUOwnerSnapshot) bool {
	if before.Revision != after.Revision || before.Work.LeaseUntil.After(before.At) != after.Work.LeaseUntil.After(after.At) {
		return false
	}
	before.Work.LeaseUntil, after.Work.LeaseUntil = time.Time{}, time.Time{}
	return before.Work == after.Work && before.Permit == after.Permit
}

func earlierAdminGPUOwnerTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func adminGPUOwnerMining(inventory mining.Inventory, now time.Time) (int, time.Time) {
	// Inventory checks agent clock skew. Ownership needs a shorter, five-second
	// window than the mining page's general status display.
	fresh := func(at time.Time) bool {
		return !at.IsZero() && !at.After(now.Add(adminGPUOwnerTTL)) && now.Before(at.Add(adminGPUOwnerTTL))
	}
	if !fresh(inventory.CollectedAt) {
		return 0, time.Time{}
	}
	until := inventory.CollectedAt.Add(adminGPUOwnerTTL)
	groups := 0
	for _, state := range inventory.States {
		if state.Available && state.Running && len(state.PIDs) > 0 && fresh(state.CollectedAt) {
			groups++ // Inventory has already validated unique PIDs across groups.
			until = earlierAdminGPUOwnerTime(until, state.CollectedAt.Add(adminGPUOwnerTTL))
		}
	}
	return groups, until
}

func (a *App) adminGPUOwnerComfyQueue(ctx context.Context, transport http.RoundTripper) ([]string, []string) {
	// The regular queue reader also persists service observations. This probe
	// must not write observations or change dashboard dependency health.
	endpoint := *a.cfg.ComfyUIUpstream
	endpoint.Path = singleJoiningSlash(endpoint.Path, "/queue")
	endpoint.RawPath, endpoint.RawQuery, endpoint.Fragment = "", "", ""
	endpoint.ForceQuery = false
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, nil
	}
	req.Header.Set("Cache-Control", "no-cache")
	if a.cfg.ComfyUIUpstreamAuthHeader != "" {
		req.Header.Set("Authorization", a.cfg.ComfyUIUpstreamAuthHeader)
	}
	resp, err := (&http.Client{Transport: transport, CheckRedirect: rejectUpstreamRedirect}).Do(req)
	if err != nil {
		return nil, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCapturedContent+1))
	var queue comfyQueueSnapshot
	if err != nil || len(body) > maxCapturedContent || json.Unmarshal(body, &queue) != nil || queue.Running == nil || queue.Pending == nil {
		return nil, nil
	}
	seen := make(map[string]bool)
	parse := func(items []json.RawMessage) []string {
		ids := make([]string, 0, len(items))
		for _, item := range items {
			id := comfyQueueItemPromptID(item)
			if id == "" || seen[id] {
				return nil
			}
			seen[id] = true
			ids = append(ids, id)
		}
		return ids
	}
	running, pending := parse(queue.Running), parse(queue.Pending)
	if running == nil || pending == nil {
		return nil, nil
	}
	return running, pending
}

func resolveAdminGPUOwner(at time.Time, snapshot store.AdminGPUOwnerSnapshot, evidence adminGPUOwnerEvidence) AdminGPUOwner {
	owner := unknownAdminGPUOwner()
	owner.ObservedAt = &at
	w, p := snapshot.Work, snapshot.Permit
	workClaim, permitClaim := -1, -1
	if w.ID != "" {
		workClaim = len(owner.Claims)
		owner.Claims = append(owner.Claims, adminGPUOwnerWorkClaim(snapshot, evidence.trainingRunning))
	}
	if p.ID != "" {
		if p.Executor == domain.GPUExecutorComfyUI && w.ID != "" && w.ID == p.WorkID && adminGPUOwnerComfyWork(w.Kind) {
			permitClaim = workClaim
		} else {
			permitClaim = len(owner.Claims)
			claim := AdminGPUOwnerClaim{Kind: "unconfirmed", State: gpuOwnerUnknown}
			switch p.Executor {
			case domain.GPUExecutorOllama:
				claim.Kind = domain.GPUExecutorOllama
				if p.CurrentOllamaOwner {
					// Both native paths mark a permit started before inference;
					// the task pool can retain it even with no call in progress.
					claim.State = gpuOwnerReserved
					if p.HarnessTask {
						claim.Kind = "harness"
					}
				}
			case domain.GPUExecutorComfyUI:
				claim.Kind = domain.GPUExecutorComfyUI
				if p.WorkID == "" {
					claim.State = gpuOwnerReserved
				}
			}
			owner.Claims = append(owner.Claims, claim)
		}
	}
	for _, prompt := range evidence.comfyRunning {
		switch {
		case workClaim >= 0 && adminGPUOwnerComfyWork(w.Kind) && prompt == w.PromptID:
			owner.Claims[workClaim].State = gpuOwnerRunning
		case permitClaim >= 0 && p.Executor == domain.GPUExecutorComfyUI && p.State == gpuOwnerRunning &&
			evidence.guardedComfy && len(evidence.comfyRunning)+len(evidence.comfyPending) == 1 &&
			(p.WorkID == "" || (permitClaim == workClaim && w.PromptID == "")):
			// A guarded instance can have only its one admitted prompt in
			// the queue. This also covers dispatch before prompt ID is saved.
			owner.Claims[permitClaim].State = gpuOwnerRunning
		default:
			owner.Claims = append(owner.Claims, AdminGPUOwnerClaim{Kind: domain.GPUExecutorComfyUI, State: gpuOwnerRunning})
		}
	}
	for range evidence.miningGroups {
		owner.Claims = append(owner.Claims, AdminGPUOwnerClaim{Kind: "mining", State: gpuOwnerRunning})
	}
	switch len(owner.Claims) {
	case 0:
	case 1:
		claim := owner.Claims[0]
		if claim.State != gpuOwnerUnknown {
			owner.State, owner.Kind = claim.State, claim.Kind
		}
	default:
		owner.State = gpuOwnerConflict
	}
	return owner
}

func adminGPUOwnerComfyWork(kind domain.GPUWorkKind) bool {
	return kind == domain.GPUWorkGeneration || kind == domain.GPUWorkHarnessUltra
}

func adminGPUOwnerWorkClaim(snapshot store.AdminGPUOwnerSnapshot, trainingRunning bool) AdminGPUOwnerClaim {
	w := snapshot.Work
	claim := AdminGPUOwnerClaim{Kind: string(w.Kind), State: gpuOwnerUnknown}
	if !w.Kind.Valid() && w.Kind != store.AutoVerificationGPUKind {
		claim.Kind = "unconfirmed"
		return claim
	}
	if w.Kind == domain.GPUWorkTraining && trainingRunning {
		claim.State = gpuOwnerRunning
		return claim
	}
	if w.State != domain.GPUWorkHeld || !w.LeaseUntil.After(snapshot.At) || w.InferenceState == "uncertain" {
		return claim
	}
	claim.State = gpuOwnerReserved
	if w.Phase == gpuOwnerRunning && w.InferenceState == gpuOwnerRunning {
		claim.State = gpuOwnerRunning
	}
	return claim
}
