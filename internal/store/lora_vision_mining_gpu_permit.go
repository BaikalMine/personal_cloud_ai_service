package store

import (
	"context"
	"database/sql"
	"errors"

	"ai-access-gateway/internal/domain"
)

// VisionMiningPermit uses the same resource row and active-permit index as the
// real GPU coordinator. Release requires separate owned-process evidence.
type VisionMiningPermit struct { ID, InstanceID, Token, CommandSHA256 string }

func validVisionMiningPermit(p VisionMiningPermit) bool { return permitHex(p.ID,16) && permitHex(p.InstanceID,16) && permitHex(p.Token,32) && permitHex(p.CommandSHA256,32) }

// ReserveVisionMiningPermit requires callers to prove
// miner identity and all external executors idle before attempting reservation.
func (s *Store) ReserveVisionMiningPermit(ctx context.Context,p VisionMiningPermit) error {
	if !validVisionMiningPermit(p) { return ErrGPUWorkInput }
	tx,err:=s.db.BeginTx(ctx,nil); if err!=nil { return err }; defer tx.Rollback()
	resource,err:=scanGPUResource(tx.QueryRowContext(ctx,`SELECT `+gpuResourceColumns+` FROM gpu_resources WHERE id=$1 FOR UPDATE`,domain.GPUPrimaryResource)); if err!=nil { return err }
	var executor,instance,hash,state,resourceID,command string
	err=tx.QueryRowContext(ctx,`SELECT executor,instance_id,token_hash,state,resource_id,vision_mining_command_sha256 FROM gpu_executor_permits WHERE id=$1 FOR UPDATE`,p.ID).Scan(&executor,&instance,&hash,&state,&resourceID,&command)
	if err==nil {
		if executor!="vision_mining" || instance!=p.InstanceID || hash!=permitHash(p.Token) || command!=p.CommandSHA256 || state!="reserved" || resourceID!=resource.ID { return ErrGPUWorkConflict }
		return tx.Commit()
	}
	if !errors.Is(err,sql.ErrNoRows) { return err }
	var busy, idle bool
	if err=tx.QueryRowContext(ctx,`SELECT EXISTS(SELECT 1 FROM gpu_work WHERE resource_id=$1 AND state IN ('held','uncertain')) OR EXISTS(SELECT 1 FROM gpu_executor_permits WHERE resource_id=$1 AND state IN ('reserved','running')), $2::text='idle' AND $3::timestamptz>clock_timestamp()`,resource.ID,resource.Observation,resource.ValidUntil).Scan(&busy,&idle); err!=nil { return err }
	if busy || !idle { return ErrGPUExecutorBusy }
	if blocked,err:=trainingStorageAdmissionBlockedTx(ctx,tx,resource.ID); err!=nil { return err } else if blocked { return ErrGPUExecutorBusy }
	if _,err=tx.ExecContext(ctx,`INSERT INTO gpu_executor_permits(id,resource_id,executor,instance_id,token_hash,vision_mining_command_sha256) VALUES($1,$2,'vision_mining',$3,$4,$5)`,p.ID,resource.ID,p.InstanceID,permitHash(p.Token),p.CommandSHA256); err!=nil { return err }
	if err=invalidateGPUObservation(ctx,tx,resource.ID); err!=nil { return err }; return tx.Commit()
}

// ClaimVisionMiningPermit commits the sole start right. An unknown commit or
// a later agent/network failure leaves the durable permit occupied.
func (s *Store) ClaimVisionMiningPermit(ctx context.Context,p VisionMiningPermit) (bool,error) {
	if !validVisionMiningPermit(p) { return false,ErrGPUWorkInput }
	tx,err:=s.db.BeginTx(ctx,nil); if err!=nil { return false,err }; defer tx.Rollback()
	var resource string
	if err=tx.QueryRowContext(ctx,`SELECT id FROM gpu_resources WHERE id=$1 FOR UPDATE`,domain.GPUPrimaryResource).Scan(&resource); err!=nil { return false,err }
	result,err:=tx.ExecContext(ctx,`UPDATE gpu_executor_permits SET state='running',updated_at=now() WHERE id=$1 AND resource_id=$2 AND executor='vision_mining' AND instance_id=$3 AND token_hash=$4 AND vision_mining_command_sha256=$5 AND state='reserved' AND NOT EXISTS(SELECT 1 FROM gpu_work WHERE resource_id=$2 AND state IN ('held','uncertain'))`,p.ID,resource,p.InstanceID,permitHash(p.Token),p.CommandSHA256)
	if err!=nil { return false,err }; n,err:=result.RowsAffected(); if err!=nil { return false,err }; if n!=1 { return false,ErrGPUWorkConflict }; return true,tx.Commit()
}

// ReleaseVisionMiningPermit is only for the agent after owned-process stop
// has been physically confirmed under its command gate.
func (s *Store) ReleaseVisionMiningPermit(ctx context.Context, p VisionMiningPermit) error {
	if !validVisionMiningPermit(p) { return ErrGPUWorkInput }
	tx, err := s.db.BeginTx(ctx, nil); if err != nil { return err }; defer tx.Rollback()
	var resource string
	if err = tx.QueryRowContext(ctx, `SELECT id FROM gpu_resources WHERE id=$1 FOR UPDATE`, domain.GPUPrimaryResource).Scan(&resource); err != nil { return err }
	var state, code string
	err = tx.QueryRowContext(ctx, `SELECT state,completion_code FROM gpu_executor_permits WHERE id=$1 AND resource_id=$2 AND executor='vision_mining' AND instance_id=$3 AND token_hash=$4 AND vision_mining_command_sha256=$5 FOR UPDATE`, p.ID, resource, p.InstanceID, permitHash(p.Token), p.CommandSHA256).Scan(&state, &code)
	if errors.Is(err, sql.ErrNoRows) { return ErrGPUWorkConflict }; if err != nil { return err }
	if state == "closed" { if code != "quiesced" { return ErrGPUWorkConflict }; return tx.Commit() }
	if state != "reserved" && state != "running" { return ErrGPUWorkConflict }
	if _, err = tx.ExecContext(ctx, `UPDATE gpu_executor_permits SET state='closed',completion_code='quiesced',updated_at=now() WHERE id=$1`, p.ID); err != nil { return err }
	if err = invalidateGPUObservation(ctx, tx, resource); err != nil { return err }
	return tx.Commit()
}
