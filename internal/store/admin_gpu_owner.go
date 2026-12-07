package store

import (
	"context"
	"database/sql"
	"time"

	"ai-access-gateway/internal/domain"
)

type AdminGPUOwnerSnapshot struct {
	At       time.Time
	Revision int64
	Work     AdminGPUOwnerWork
	Permit   AdminGPUOwnerPermit
}

type AdminGPUOwnerWork struct {
	ID, PromptID            string
	TrainingID, TrainingKey string
	Kind                    domain.GPUWorkKind
	State                   domain.GPUWorkState
	Phase, InferenceState   string
	LeaseUntil              time.Time
}

type AdminGPUOwnerPermit struct {
	ID, WorkID, Executor, State     string
	CurrentOllamaOwner, HarnessTask bool
}

// AdminGPUOwnerSnapshot reads the primary holder and its executor permit in one
// MVCC snapshot. It doesn't acquire admission locks or return lease credentials.
func (s *Store) AdminGPUOwnerSnapshot(ctx context.Context) (snapshot AdminGPUOwnerSnapshot, err error) {
	w, p := &snapshot.Work, &snapshot.Permit
	var lease sql.NullTime
	var instance, owner string
	var generation int64
	err = s.db.QueryRowContext(ctx, `SELECT statement_timestamp(), COALESCE(g.revision,0),
		COALESCE(w.id,''), COALESCE(w.kind,''), COALESCE(w.state,''), COALESCE(w.phase,''), w.lease_until,
		COALESCE(CASE WHEN w.kind='harness_ultra' THEN w.external_id WHEN w.kind='generation' THEN j.prompt_id END,''),
		COALESCE(t.agent_job_id,''), COALESCE(t.public_id,''),
		CASE WHEN r.state='running' AND r.executor_id<>'' AND re.generation IS DISTINCT FROM r.executor_generation
			THEN 'uncertain' ELSE COALESCE(r.state,'') END,
		COALESCE(p.id,''), COALESCE(p.work_id,''), COALESCE(p.executor,''), COALESCE(p.state,''),
		COALESCE(p.owner_generation=pe.generation,false), COALESCE(p.instance_id,''),
		COALESCE(p.owner_id,''), COALESCE(p.owner_generation,0)
	FROM (SELECT $1::text AS resource_id) primary_gpu
	LEFT JOIN gpu_resources g ON g.id=primary_gpu.resource_id
	LEFT JOIN gpu_work w ON w.resource_id=primary_gpu.resource_id AND w.state IN ('held','uncertain')
	LEFT JOIN generation_jobs j ON w.kind='generation' AND j.public_id=w.job_key
	LEFT JOIN lora_training_jobs t ON w.kind='lora_training' AND t.public_id=w.job_key
	LEFT JOIN gpu_inference_requests r ON r.id=w.id
	LEFT JOIN gpu_inference_executors re ON re.id=r.executor_id
	LEFT JOIN gpu_executor_permits p ON p.resource_id=primary_gpu.resource_id AND p.state IN ('reserved','running')
	LEFT JOIN gpu_inference_executors pe ON pe.id=p.owner_id`, domain.GPUPrimaryResource).Scan(
		&snapshot.At, &snapshot.Revision, &w.ID, &w.Kind, &w.State, &w.Phase, &lease,
		&w.PromptID, &w.TrainingID, &w.TrainingKey, &w.InferenceState,
		&p.ID, &p.WorkID, &p.Executor, &p.State, &p.CurrentOllamaOwner, &instance, &owner, &generation)
	if err != nil {
		return AdminGPUOwnerSnapshot{}, err
	}
	w.LeaseUntil = lease.Time
	p.HarnessTask = p.Executor == domain.GPUExecutorOllama && p.CurrentOllamaOwner && owner != "" && generation > 0 &&
		instance == domain.HarnessGPUInstanceID(owner, generation)
	return
}
