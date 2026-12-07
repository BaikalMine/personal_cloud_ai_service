package store

import (
	"context"
	"database/sql"
	"errors"
)

type AutoVisionBarrierIntent struct { Evidence AutoVisionMiningEvidence; State string }

func validAutoVisionBarrier(e AutoVisionMiningEvidence) bool {
	return autoVisionMiningSession.MatchString(e.InitialSession) && e.InitialRevision>0 && e.BarrierRevision>e.InitialRevision && autoVerificationHash.MatchString(e.InitialSHA256) && autoVerificationHash.MatchString(e.BarrierSHA256) && ((e.OriginalRunning && autoVerificationHash.MatchString(e.StopSHA256)) || (!e.OriginalRunning && e.StopSHA256==""))
}

func readAutoVisionBarrier(ctx context.Context, tx *sql.Tx, workID string) (AutoVisionBarrierIntent,error) {
	var p AutoVisionBarrierIntent; e:=&p.Evidence
	err:=tx.QueryRowContext(ctx,`SELECT initial_session,initial_revision,initial_sha256,original_running,stop_sha256,barrier_revision,barrier_sha256,state FROM lora_auto_vision_barrier_intents WHERE work_id=$1 FOR UPDATE`,workID).Scan(&e.InitialSession,&e.InitialRevision,&e.InitialSHA256,&e.OriginalRunning,&e.StopSHA256,&e.BarrierRevision,&e.BarrierSHA256,&p.State)
	return p,err
}

func (s *Store) AutoVisionBarrierIntent(ctx context.Context,userID,verificationID int64,workID,token string,source AutoVerificationInferenceSource) (AutoVisionBarrierIntent,error) {
	tx,err:=s.db.BeginTx(ctx,nil); if err!=nil { return AutoVisionBarrierIntent{},err }; defer tx.Rollback()
	if _,err=lockAutoVisionMiningSource(ctx,tx,userID,verificationID,workID,token,source); err!=nil { return AutoVisionBarrierIntent{},err }
	p,err:=readAutoVisionBarrier(ctx,tx,workID); if err!=nil { return p,err }; return p,tx.Commit()
}

// PrepareAutoVisionBarrierIntent only records an identity; it does not send.
func (s *Store) PrepareAutoVisionBarrierIntent(ctx context.Context,userID,verificationID int64,workID,token string,source AutoVerificationInferenceSource,e AutoVisionMiningEvidence) (AutoVisionBarrierIntent,error) {
	if !validAutoVisionBarrier(e) { return AutoVisionBarrierIntent{},ErrGPUWorkInput }
	tx,err:=s.db.BeginTx(ctx,nil); if err!=nil { return AutoVisionBarrierIntent{},err }; defer tx.Rollback()
	bound,err:=lockAutoVisionMiningSource(ctx,tx,userID,verificationID,workID,token,source); if err!=nil { return AutoVisionBarrierIntent{},err }
	if bound.Pause.OriginalRunning!=e.OriginalRunning || (e.OriginalRunning && (bound.Pause.CommandSession!=e.InitialSession || bound.Pause.CommandRevision<=1 || bound.Pause.CommandRevision-1!=e.InitialRevision || bound.Pause.CommandRevision>=e.BarrierRevision)) { return AutoVisionBarrierIntent{},ErrGPUWorkConflict }
	previous,err:=readAutoVisionBarrier(ctx,tx,workID)
	if err==nil { if previous.Evidence!=e { return AutoVisionBarrierIntent{},ErrGPUWorkConflict }; return previous,tx.Commit() }
	if !errors.Is(err,sql.ErrNoRows) { return AutoVisionBarrierIntent{},err }
	result,err:=tx.ExecContext(ctx,`INSERT INTO lora_auto_vision_barrier_intents(work_id,initial_session,initial_revision,initial_sha256,original_running,stop_sha256,barrier_revision,barrier_sha256,state) SELECT $1,$2,$3,$4,$5,$6,$7,$8,'prepared' WHERE EXISTS(SELECT 1 FROM gpu_work w WHERE w.id=$1 AND w.state='held' AND w.phase='reserved' AND w.lease_token=$9 AND w.lease_until>clock_timestamp() AND NOT w.cancellation_requested)`,workID,e.InitialSession,e.InitialRevision,e.InitialSHA256,e.OriginalRunning,e.StopSHA256,e.BarrierRevision,e.BarrierSHA256,token)
	if err!=nil { return AutoVisionBarrierIntent{},err }; n,err:=result.RowsAffected(); if err!=nil { return AutoVisionBarrierIntent{},err }; if n!=1 { return AutoVisionBarrierIntent{},ErrGPUWorkConflict }
	return AutoVisionBarrierIntent{Evidence:e,State:"prepared"},tx.Commit()
}

// ClaimAutoVisionBarrierSend transfers the sole send right before network I/O.
// Once it returns true, all recovery attempts are lookup-only, even on error.
func (s *Store) ClaimAutoVisionBarrierSend(ctx context.Context,userID,verificationID int64,workID,token string,source AutoVerificationInferenceSource,e AutoVisionMiningEvidence) (bool,error) {
	tx,err:=s.db.BeginTx(ctx,nil); if err!=nil { return false,err }; defer tx.Rollback()
	if _,err=lockAutoVisionMiningSource(ctx,tx,userID,verificationID,workID,token,source); err!=nil { return false,err }
	p,err:=readAutoVisionBarrier(ctx,tx,workID); if err!=nil { return false,err }; if p.Evidence!=e { return false,ErrGPUWorkConflict }
	if p.State!="prepared" { if p.State=="sent" || p.State=="confirmed" { return false,tx.Commit() }; return false,ErrGPUWorkConflict }
	result,err:=tx.ExecContext(ctx,`UPDATE lora_auto_vision_barrier_intents SET state='sent',updated_at=now() WHERE work_id=$1 AND state='prepared' AND EXISTS(SELECT 1 FROM gpu_work w WHERE w.id=$1 AND w.state='held' AND w.phase='reserved' AND w.lease_token=$2 AND w.lease_until>clock_timestamp() AND NOT w.cancellation_requested)`,workID,token)
	if err!=nil { return false,err }; n,err:=result.RowsAffected(); if err!=nil { return false,err }; if n!=1 { return false,ErrGPUWorkConflict }; return true,tx.Commit()
}

func (s *Store) ConfirmAutoVisionBarrier(ctx context.Context,userID,verificationID int64,workID,token string,source AutoVerificationInferenceSource,e AutoVisionMiningEvidence) error {
	tx,err:=s.db.BeginTx(ctx,nil); if err!=nil { return err }; defer tx.Rollback()
	if _,err=lockAutoVisionMiningSource(ctx,tx,userID,verificationID,workID,token,source); err!=nil { return err }
	p,err:=readAutoVisionBarrier(ctx,tx,workID); if err!=nil { return err }; if p.Evidence!=e || (p.State!="sent" && p.State!="confirmed") { return ErrGPUWorkConflict }
	var matched bool
	if err=tx.QueryRowContext(ctx,`SELECT EXISTS(SELECT 1 FROM lora_auto_vision_mining_evidence WHERE work_id=$1 AND initial_session=$2 AND initial_revision=$3 AND initial_sha256=$4 AND original_running=$5 AND stop_sha256=$6 AND barrier_revision=$7 AND barrier_sha256=$8)`,workID,e.InitialSession,e.InitialRevision,e.InitialSHA256,e.OriginalRunning,e.StopSHA256,e.BarrierRevision,e.BarrierSHA256).Scan(&matched); err!=nil { return err }; if !matched { return ErrGPUWorkConflict }
	result,err:=tx.ExecContext(ctx,`UPDATE lora_auto_vision_barrier_intents SET state='confirmed',updated_at=now() WHERE work_id=$1 AND EXISTS(SELECT 1 FROM gpu_work w WHERE w.id=$1 AND w.state='held' AND w.phase='reserved' AND w.lease_token=$2 AND w.lease_until>clock_timestamp() AND NOT w.cancellation_requested)`,workID,token)
	if err!=nil { return err }; n,err:=result.RowsAffected(); if err!=nil { return err }; if n!=1 { return ErrGPUWorkConflict }; return tx.Commit()
}
