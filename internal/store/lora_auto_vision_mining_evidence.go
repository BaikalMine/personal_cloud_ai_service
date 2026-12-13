package store

import (
	"context"
	"database/sql"
	"errors"

	"ai-access-gateway/internal/domain"
)

type AutoVisionMiningEvidence struct {
	InitialSession string
	InitialRevision int64
	InitialSHA256 string
	OriginalRunning bool
	StopSHA256 string
	BarrierRevision int64
	BarrierSHA256 string
}

type AutoVisionMiningSource struct {
	Pause AutoVisionMiningPause
	ScriptPath, ProcessName string
}

func lockAutoVisionMiningSource(ctx context.Context, tx *sql.Tx, userID, verificationID int64, workID, token string, source AutoVerificationInferenceSource) (AutoVisionMiningSource,error) {
	var out AutoVisionMiningSource
	_,work,err := lockGPUWork(ctx,tx,workID); if err != nil { return out,err }
	if work.Kind != AutoVerificationGPUKind || work.UserID == nil || *work.UserID != userID || work.JobKey != autoVerificationGPUKey(verificationID) || work.State != domain.GPUWorkHeld || work.Phase != "reserved" || work.LeaseToken != token || work.LeaseUntil == nil || work.CancellationRequested || work.ExternalID != "" || work.InferenceCompletion != "" { return out,ErrGPUWorkConflict }
	var live bool
	if err = tx.QueryRowContext(ctx,`SELECT $1::timestamptz>clock_timestamp()`,work.LeaseUntil).Scan(&live); err != nil { return out,err }; if !live { return out,ErrGPUWorkConflict }
	if err = checkAutoVerificationInferenceSource(ctx,tx,verificationID,userID,source); err != nil { return out,err }
	var session sql.NullString; var revision sql.NullInt64
	err = tx.QueryRowContext(ctx,`SELECT p.work_id,p.mining_lease_id,p.user_id,p.miner_id,p.original_running,p.command_session,p.command_revision,p.state,l.script_path,l.process_name
	 FROM lora_auto_vision_mining_pauses p JOIN quick_generation_mining_leases l ON l.id=p.mining_lease_id AND l.user_id=p.user_id AND l.gpu_work_id=p.work_id AND l.miner_id=p.miner_id AND l.resume_mining=p.original_running AND NOT l.resume_ready
	 JOIN miners m ON m.id=p.miner_id AND m.enabled AND m.script_path=l.script_path AND m.process_name=l.process_name
	 JOIN users u ON u.id=p.user_id AND u.pause_mining_for_quick_generation
	 WHERE p.work_id=$1 AND p.user_id=$2 FOR SHARE OF p,l,m,u`,workID,userID).Scan(&out.Pause.WorkID,&out.Pause.LeaseID,&out.Pause.UserID,&out.Pause.MinerID,&out.Pause.OriginalRunning,&session,&revision,&out.Pause.State,&out.ScriptPath,&out.ProcessName)
	if err != nil { return out,err }; out.Pause.CommandSession,out.Pause.CommandRevision = session.String,revision.Int64
	return out,nil
}

func (s *Store) AutoVisionMiningSource(ctx context.Context, userID, verificationID int64, workID, token string, source AutoVerificationInferenceSource) (AutoVisionMiningSource,error) {
	tx,err := s.db.BeginTx(ctx,nil); if err != nil { return AutoVisionMiningSource{},err }; defer tx.Rollback()
	result,err := lockAutoVisionMiningSource(ctx,tx,userID,verificationID,workID,token,source); if err != nil { return result,err }
	return result,tx.Commit()
}

// RecordAutoVisionMiningEvidence records authenticated observations only. The
// caller must obtain them from the agent while holding the admission guard.
// This historical record never grants a dispatch or a resume.
func (s *Store) RecordAutoVisionMiningEvidence(ctx context.Context, userID, verificationID int64, workID, token string, source AutoVerificationInferenceSource, e AutoVisionMiningEvidence) error {
	if !autoVisionMiningSession.MatchString(e.InitialSession) || e.InitialRevision<=0 || e.BarrierRevision<=e.InitialRevision || !autoVerificationHash.MatchString(e.InitialSHA256) || !autoVerificationHash.MatchString(e.BarrierSHA256) || (e.OriginalRunning && !autoVerificationHash.MatchString(e.StopSHA256)) || (!e.OriginalRunning && e.StopSHA256!="") { return ErrGPUWorkInput }
	tx,err := s.db.BeginTx(ctx,nil); if err != nil { return err }; defer tx.Rollback()
	bound,err := lockAutoVisionMiningSource(ctx,tx,userID,verificationID,workID,token,source); if err != nil { return err }
	if bound.Pause.OriginalRunning != e.OriginalRunning || (e.OriginalRunning && (bound.Pause.CommandSession != e.InitialSession || bound.Pause.CommandRevision <= 1 || bound.Pause.CommandRevision-1 != e.InitialRevision || bound.Pause.CommandRevision >= e.BarrierRevision)) { return ErrGPUWorkConflict }
	var previous AutoVisionMiningEvidence
	err = tx.QueryRowContext(ctx,`SELECT initial_session,initial_revision,initial_sha256,original_running,stop_sha256,barrier_revision,barrier_sha256 FROM lora_auto_vision_mining_evidence WHERE work_id=$1 FOR UPDATE`,workID).Scan(&previous.InitialSession,&previous.InitialRevision,&previous.InitialSHA256,&previous.OriginalRunning,&previous.StopSHA256,&previous.BarrierRevision,&previous.BarrierSHA256)
	if err == nil {
		if previous.InitialSession!=e.InitialSession || previous.InitialRevision!=e.InitialRevision || previous.InitialSHA256!=e.InitialSHA256 || previous.OriginalRunning!=e.OriginalRunning || previous.StopSHA256!=e.StopSHA256 || previous.BarrierRevision>e.BarrierRevision || (previous.BarrierRevision==e.BarrierRevision && previous.BarrierSHA256!=e.BarrierSHA256) { return ErrGPUWorkConflict }
	} else if !errors.Is(err,sql.ErrNoRows) { return err }
	result,err := tx.ExecContext(ctx,`INSERT INTO lora_auto_vision_mining_evidence(work_id,initial_session,initial_revision,initial_sha256,original_running,stop_sha256,barrier_revision,barrier_sha256) SELECT $1,$2,$3,$4,$5,$6,$7,$8 WHERE EXISTS(SELECT 1 FROM gpu_work w WHERE w.id=$1 AND w.state='held' AND w.phase='reserved' AND w.lease_token=$9 AND w.lease_until>clock_timestamp() AND NOT w.cancellation_requested) ON CONFLICT(work_id) DO UPDATE SET barrier_revision=EXCLUDED.barrier_revision,barrier_sha256=EXCLUDED.barrier_sha256,updated_at=now()`,workID,e.InitialSession,e.InitialRevision,e.InitialSHA256,e.OriginalRunning,e.StopSHA256,e.BarrierRevision,e.BarrierSHA256,token)
	if err != nil { return err }; n,err := result.RowsAffected(); if err != nil { return err }; if n!=1 { return ErrGPUWorkConflict }; return tx.Commit()
}
