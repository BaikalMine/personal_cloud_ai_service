package store

import (
	"context"
	"database/sql"
	"errors"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/mining"
)

type TrainingMiningStop struct {
	Command   mining.FencedCommand
	Digest    string
	Confirmed bool
}

func (s *Store) TrainingMiningStop(ctx context.Context, jobID int64) (TrainingMiningStop, error) {
	stop := TrainingMiningStop{Command: mining.FencedCommand{Action: "stop"}}
	err := s.db.QueryRowContext(ctx, `SELECT t.agent_session,t.command_revision,t.command_sha256,t.confirmed,l.script_path,l.process_name
	 FROM lora_training_mining_stops t JOIN quick_generation_mining_leases l ON l.id=t.lease_id WHERE t.job_id=$1`, jobID).
		Scan(&stop.Command.Session, &stop.Command.Revision, &stop.Digest, &stop.Confirmed, &stop.Command.Miner.ScriptPath, &stop.Command.Miner.ProcessName)
	return stop, err
}

// Commit the one send right and the obligation to restart mining together.
// Even on a failed commit response, the caller must not issue a replacement stop.
func (s *Store) ClaimTrainingMiningStop(ctx context.Context, job domain.LoraTrainingJob, workID, permitID, minerDigest string, lease domain.QuickGenerationMiningLease, command mining.FencedCommand) error {
	digest, err := mining.DurableStopDigest(command)
	if err != nil || job.ID <= 0 || job.DispatchToken == "" || job.UserID == nil || lease.UserID != *job.UserID || lease.LoraTrainingJobID != job.ID || !lease.ResumeMining || lease.ResumeReady || lease.GPUWorkID != "" || command.Miner.ScriptPath != lease.ScriptPath || command.Miner.ProcessName != lease.ProcessName {
		return ErrGPUWorkInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	resource, work, err := lockGPUWork(ctx, tx, workID)
	if err != nil {
		return err
	}
	if resource.ID != domain.GPUPrimaryResource || work.Kind != domain.GPUWorkTraining || work.JobKey != job.PublicID || work.UserID == nil || *work.UserID != lease.UserID || work.State != domain.GPUWorkWaiting || work.CancellationRequested {
		return ErrGPUWorkConflict
	}
	var id int64
	err = tx.QueryRowContext(ctx, `SELECT j.id FROM lora_training_jobs j JOIN users u ON u.id=j.user_id
	 WHERE j.id=$1 AND j.public_id=$2 AND u.id=$3 AND j.dispatch_token=$4 AND j.state='uploading' AND j.agent_submission_started_at IS NULL AND j.cancellation_requested_at IS NULL
	 AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>now()) FOR UPDATE OF j`, job.ID, job.PublicID, lease.UserID, job.DispatchToken).Scan(&id)
	if err != nil {
		return err
	}
	var allowed bool
	err = tx.QueryRowContext(ctx, `SELECT
	 EXISTS(SELECT 1 FROM gpu_executor_permits p WHERE p.id=$1 AND p.resource_id=$2 AND p.state='running' AND p.executor='vision_mining' AND p.instance_id=$3 AND p.vision_mining_command_sha256=$4)
	 AND EXISTS(SELECT 1 FROM miners WHERE id=$5 AND enabled AND script_path=$6 AND process_name=$7)
	 AND NOT EXISTS(SELECT 1 FROM gpu_work WHERE resource_id=$2 AND state IN ('held','uncertain'))
	 AND $8=COALESCE((SELECT w.id FROM gpu_work w JOIN users u ON u.id=w.user_id WHERE w.resource_id=$2 AND w.state='waiting' AND w.ready_until>now() AND NOT w.cancellation_requested AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>now()) ORDER BY w.queued_at-CASE WHEN w.priority THEN ($9::bigint*interval '1 second') ELSE interval '0 seconds' END,w.id LIMIT 1),'')`, permitID, resource.ID, command.Session, minerDigest, lease.MinerID, lease.ScriptPath, lease.ProcessName, work.ID, int64(domain.GPUPriorityHeadStart.Seconds())).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrGPUWorkConflict
	}
	if err = insertMiningLease(ctx, tx, lease); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO lora_training_mining_stops(job_id,lease_id,permit_id,agent_session,command_revision,command_sha256) VALUES($1,$2,$3,$4,$5,$6)`, job.ID, lease.ID, permitID, command.Session, command.Revision, digest); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ConfirmTrainingMiningStop(ctx context.Context, jobID int64, receipt mining.DurableStopReceipt) error {
	if receipt.State != "stopped" {
		return ErrGPUWorkConflict
	}
	var id int64
	err := s.db.QueryRowContext(ctx, `UPDATE lora_training_mining_stops t SET confirmed=true FROM gpu_executor_permits p
	 WHERE t.job_id=$1 AND t.agent_session=$2 AND t.command_revision=$3 AND t.command_sha256=$4
	 AND p.id=t.permit_id AND p.instance_id=t.agent_session AND p.executor='vision_mining' AND p.state='closed' AND p.completion_code='quiesced'
	 RETURNING t.job_id`, jobID, receipt.Session, receipt.Revision, receipt.CommandSHA256).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrGPUWorkConflict
	}
	return err
}

type TrainingMiningResume struct {
	Session  string
	Revision int64
	Digest   string
}

func (s *Store) TrainingMiningResume(ctx context.Context, jobID int64) (TrainingMiningResume, error) {
	var resume TrainingMiningResume
	err := s.db.QueryRowContext(ctx, `SELECT agent_session,command_revision,command_sha256 FROM lora_training_mining_resumes WHERE job_id=$1`, jobID).Scan(&resume.Session, &resume.Revision, &resume.Digest)
	return resume, err
}

// Reserve the executor permit and the sole send right in one transaction.
func (s *Store) ClaimTrainingMiningResume(ctx context.Context, lease domain.QuickGenerationMiningLease, command mining.DurableGPUStartCommand) error {
	digest, err := mining.DurableGPUStartDigest(command)
	p := VisionMiningPermit{ID: command.Permit.ID, InstanceID: command.Permit.InstanceID, Token: command.Permit.Token, CommandSHA256: command.Permit.CommandSHA256}
	if err != nil || !validVisionMiningPermit(p) || p.InstanceID != command.Session || command.Miner.ScriptPath != lease.ScriptPath || command.Miner.ProcessName != lease.ProcessName {
		return ErrGPUWorkInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	resource, err := scanGPUResource(tx.QueryRowContext(ctx, `SELECT `+gpuResourceColumns+` FROM gpu_resources WHERE id=$1 FOR UPDATE`, domain.GPUPrimaryResource))
	if err != nil {
		return err
	}
	if blocked, err := trainingStorageAdmissionBlockedTx(ctx, tx, resource.ID); err != nil {
		return err
	} else if blocked {
		return ErrGPUExecutorBusy
	}
	var ready bool
	err = tx.QueryRowContext(ctx, `SELECT $1::text='idle' AND $2::timestamptz>clock_timestamp()
	 AND EXISTS(SELECT 1 FROM lora_training_mining_stops t JOIN quick_generation_mining_leases l ON l.id=t.lease_id
	 JOIN lora_training_jobs j ON j.id=t.job_id JOIN miners m ON m.id=l.miner_id JOIN gpu_executor_permits old ON old.id=t.permit_id
	 WHERE t.job_id=$3 AND t.confirmed AND l.id=$4 AND l.resume_ready AND l.resume_mining
	 AND j.state IN ('completed','failed','cancelled') AND m.enabled AND m.script_path=l.script_path AND m.process_name=l.process_name
	 AND l.script_path=$5 AND l.process_name=$6 AND old.vision_mining_command_sha256=$7)
	 AND NOT EXISTS(SELECT 1 FROM quick_generation_mining_leases WHERE id<>$4)
	 AND NOT EXISTS(SELECT 1 FROM gpu_work WHERE resource_id=$8 AND state IN ('held','uncertain'))
	 AND NOT EXISTS(SELECT 1 FROM gpu_executor_permits WHERE resource_id=$8 AND state IN ('reserved','running'))`, resource.Observation, resource.ValidUntil, lease.LoraTrainingJobID, lease.ID, lease.ScriptPath, lease.ProcessName, p.CommandSHA256, resource.ID).Scan(&ready)
	if err != nil {
		return err
	}
	if !ready {
		return ErrGPUExecutorBusy
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO gpu_executor_permits(id,resource_id,executor,instance_id,token_hash,vision_mining_command_sha256) VALUES($1,$2,'vision_mining',$3,$4,$5)`, p.ID, resource.ID, p.InstanceID, permitHash(p.Token), p.CommandSHA256); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO lora_training_mining_resumes(job_id,permit_id,agent_session,command_revision,command_sha256) VALUES($1,$2,$3,$4,$5)`, lease.LoraTrainingJobID, p.ID, p.InstanceID, command.Revision, digest); err != nil {
		return err
	}
	if err = invalidateGPUObservation(ctx, tx, resource.ID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) CompleteTrainingMiningResume(ctx context.Context, lease domain.QuickGenerationMiningLease, receipt mining.DurableStartReceipt) error {
	if receipt.State != "started" {
		return ErrGPUWorkConflict
	}
	var id string
	err := s.db.QueryRowContext(ctx, `DELETE FROM quick_generation_mining_leases l USING lora_training_mining_resumes r,gpu_executor_permits p
	 WHERE l.id=$1 AND l.lora_training_job_id=$2 AND l.resume_ready AND r.job_id=$2
	 AND r.agent_session=$3 AND r.command_revision=$4 AND r.command_sha256=$5 AND p.id=r.permit_id
	 AND p.executor='vision_mining' AND p.instance_id=r.agent_session AND (p.state='running' OR (p.state='closed' AND p.completion_code='quiesced')) RETURNING l.id`, lease.ID, lease.LoraTrainingJobID, receipt.Session, receipt.Revision, receipt.CommandSHA256).Scan(&id)
	return err
}
