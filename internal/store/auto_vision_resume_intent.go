package store

import (
	"context"
	"database/sql"
	"errors"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/mining"
)

type AutoVisionResumeIntent struct {
	WorkID, PermitID, Session, CommandSHA256, State string
	Revision                                        int64
}

// A confirmed start fulfils the resume obligation; it is not a claim that
// the process remains alive forever. Keep command tombstones after retirement.
func (s *Store) CompleteAutoVisionResume(ctx context.Context, userID int64, workID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, work, err := lockGPUWork(ctx, tx, workID)
	if err != nil {
		return err
	}
	if work.Kind != AutoVerificationGPUKind || work.UserID == nil || *work.UserID != userID || (work.State != domain.GPUWorkReleased && work.State != domain.GPUWorkCancelled) {
		return ErrGPUWorkConflict
	}
	var lease sql.NullString
	var completed sql.NullTime
	var state string
	err = tx.QueryRowContext(ctx, `SELECT p.mining_lease_id,p.completed_at,r.state FROM gpu_mining_preparations p JOIN auto_vision_resume_intents r ON r.work_id=p.work_id WHERE p.work_id=$1 FOR UPDATE OF p,r`, workID).Scan(&lease, &completed, &state)
	if err != nil {
		return err
	}
	if state != "confirmed" {
		return ErrGPUWorkConflict
	}
	if completed.Valid {
		return tx.Commit()
	}
	if !lease.Valid {
		return ErrGPUWorkConflict
	}
	var ready bool
	if err = tx.QueryRowContext(ctx, `SELECT resume_ready AND resume_mining FROM quick_generation_mining_leases WHERE id=$1 AND gpu_work_id=$2 AND user_id=$3 FOR UPDATE`, lease.String, workID, userID).Scan(&ready); err != nil {
		return err
	}
	if !ready {
		return ErrGPUWorkConflict
	}
	if _, err = tx.ExecContext(ctx, `UPDATE gpu_mining_preparations SET mining_lease_id=NULL,completed_at=clock_timestamp() WHERE work_id=$1`, workID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM quick_generation_mining_leases WHERE id=$1`, lease.String); err != nil {
		return err
	}
	return tx.Commit()
}

// AutoVisionResumeForRecovery exposes no permit token and grants no send right.
func (s *Store) AutoVisionResumeForRecovery(ctx context.Context, userID int64, workID string) (AutoVisionResumeIntent, int64, error) {
	if userID <= 0 || workID == "" {
		return AutoVisionResumeIntent{}, 0, ErrGPUWorkInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AutoVisionResumeIntent{}, 0, err
	}
	defer tx.Rollback()
	var verificationID int64
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(verification_id,0) FROM gpu_mining_preparations WHERE work_id=$1`, workID).Scan(&verificationID); err != nil {
		return AutoVisionResumeIntent{}, 0, err
	}
	if verificationID <= 0 {
		return AutoVisionResumeIntent{}, 0, ErrGPUWorkConflict
	}
	if _, _, _, _, err = lockAutoVisionResume(ctx, tx, userID, verificationID, workID); err != nil {
		return AutoVisionResumeIntent{}, 0, err
	}
	i, err := readAutoVisionResumeIntent(ctx, tx, workID)
	if err != nil {
		return i, verificationID, err
	}
	return i, verificationID, tx.Commit()
}

func readAutoVisionResumeIntent(ctx context.Context, tx *sql.Tx, workID string) (AutoVisionResumeIntent, error) {
	i := AutoVisionResumeIntent{WorkID: workID}
	err := tx.QueryRowContext(ctx, `SELECT permit_id,agent_session,command_revision,command_sha256,state FROM auto_vision_resume_intents WHERE work_id=$1 FOR UPDATE`, workID).Scan(&i.PermitID, &i.Session, &i.Revision, &i.CommandSHA256, &i.State)
	return i, err
}

func lockAutoVisionResume(ctx context.Context, tx *sql.Tx, userID, verificationID int64, workID string) (domain.GPUResource, domain.GPUWork, string, mining.Request, error) {
	resource, work, err := lockGPUWork(ctx, tx, workID)
	if err != nil {
		return resource, work, "", mining.Request{}, err
	}
	if resource.ID != domain.GPUPrimaryResource || work.Kind != AutoVerificationGPUKind || work.UserID == nil || *work.UserID != userID || work.JobKey != autoVerificationGPUKey(verificationID) || (work.State != domain.GPUWorkReleased && work.State != domain.GPUWorkCancelled) {
		return resource, work, "", mining.Request{}, ErrGPUWorkConflict
	}
	var leaseID string
	var request mining.Request
	var valid bool
	err = tx.QueryRowContext(ctx, `SELECT l.id,l.script_path,l.process_name,l.resume_ready AND l.resume_mining AND stop.state='confirmed' AND p.state='closed' AND p.completion_code='quiesced'
	 FROM gpu_mining_preparations prep JOIN quick_generation_mining_leases l ON l.id=prep.mining_lease_id AND l.gpu_work_id=prep.work_id AND l.user_id=$3
	 JOIN auto_vision_waiting_stops stop ON stop.work_id=prep.work_id
	 JOIN gpu_executor_permits p ON p.id=prep.permit_id AND p.executor='vision_mining'
	 WHERE prep.work_id=$1 AND prep.verification_id=$2 FOR UPDATE OF prep,l,stop,p`, workID, verificationID, userID).Scan(&leaseID, &request.ScriptPath, &request.ProcessName, &valid)
	if err != nil {
		return resource, work, "", request, err
	}
	if !valid {
		return resource, work, "", request, ErrGPUWorkConflict
	}
	return resource, work, leaseID, request, nil
}

// PrepareAutoVisionResume reserves the new permit and persists the command
// identity atomically. The caller must hold the coordinated admission guard.
// This staged API deliberately does not send or release a mining lease.
func (s *Store) PrepareAutoVisionResume(ctx context.Context, userID, verificationID int64, workID string, command mining.DurableGPUStartCommand) (AutoVisionResumeIntent, error) {
	if userID <= 0 || verificationID <= 0 || workID == "" {
		return AutoVisionResumeIntent{}, ErrGPUWorkInput
	}
	digest, err := mining.DurableGPUStartDigest(command)
	if err != nil {
		return AutoVisionResumeIntent{}, ErrGPUWorkInput
	}
	p := VisionMiningPermit{ID: command.Permit.ID, InstanceID: command.Permit.InstanceID, Token: command.Permit.Token, CommandSHA256: command.Permit.CommandSHA256}
	if !validVisionMiningPermit(p) {
		return AutoVisionResumeIntent{}, ErrGPUWorkInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AutoVisionResumeIntent{}, err
	}
	defer tx.Rollback()
	resource, _, leaseID, request, err := lockAutoVisionResume(ctx, tx, userID, verificationID, workID)
	if err != nil {
		return AutoVisionResumeIntent{}, err
	}
	if request != command.Miner {
		return AutoVisionResumeIntent{}, ErrGPUWorkConflict
	}
	previous, err := readAutoVisionResumeIntent(ctx, tx, workID)
	if err == nil {
		if previous.PermitID != p.ID || previous.Session != p.InstanceID || previous.Revision != command.Revision || previous.CommandSHA256 != digest {
			return AutoVisionResumeIntent{}, ErrGPUWorkConflict
		}
		return previous, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return AutoVisionResumeIntent{}, err
	}
	var allowed bool
	err = tx.QueryRowContext(ctx, `SELECT $1::text='idle' AND $2::timestamptz>clock_timestamp()
	 AND EXISTS(SELECT 1 FROM users WHERE id=$3 AND NOT disabled AND (account_expires_at IS NULL OR account_expires_at>clock_timestamp()))
	 AND EXISTS(SELECT 1 FROM quick_generation_mining_leases l JOIN miners m ON m.id=l.miner_id WHERE l.id=$4 AND m.enabled AND m.script_path=l.script_path AND m.process_name=l.process_name)
	 AND NOT EXISTS(SELECT 1 FROM quick_generation_mining_leases WHERE id<>$4)
	 AND NOT EXISTS(SELECT 1 FROM gpu_work WHERE resource_id=$5 AND state IN ('held','uncertain'))
	 AND NOT EXISTS(SELECT 1 FROM gpu_executor_permits WHERE resource_id=$5 AND state IN ('reserved','running'))
	 AND EXISTS(SELECT 1 FROM gpu_mining_preparations WHERE work_id=$6 AND command_sha256=$7)`, resource.Observation, resource.ValidUntil, userID, leaseID, resource.ID, workID, p.CommandSHA256).Scan(&allowed)
	if err != nil {
		return AutoVisionResumeIntent{}, err
	}
	if !allowed {
		return AutoVisionResumeIntent{}, ErrGPUExecutorBusy
	}
	if blocked, err := trainingStorageAdmissionBlockedTx(ctx, tx, resource.ID); err != nil {
		return AutoVisionResumeIntent{}, err
	} else if blocked {
		return AutoVisionResumeIntent{}, ErrGPUExecutorBusy
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO gpu_executor_permits(id,resource_id,executor,instance_id,token_hash,vision_mining_command_sha256) VALUES($1,$2,'vision_mining',$3,$4,$5)`, p.ID, resource.ID, p.InstanceID, permitHash(p.Token), p.CommandSHA256); err != nil {
		return AutoVisionResumeIntent{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO auto_vision_resume_intents(work_id,permit_id,agent_session,command_revision,command_sha256,state) VALUES($1,$2,$3,$4,$5,'prepared')`, workID, p.ID, p.InstanceID, command.Revision, digest); err != nil {
		return AutoVisionResumeIntent{}, err
	}
	if err = invalidateGPUObservation(ctx, tx, resource.ID); err != nil {
		return AutoVisionResumeIntent{}, err
	}
	return AutoVisionResumeIntent{WorkID: workID, PermitID: p.ID, Session: p.InstanceID, Revision: command.Revision, CommandSHA256: digest, State: "prepared"}, tx.Commit()
}

// ClaimAutoVisionResumeSend is one-shot. An ambiguous response is lookup-only.
func (s *Store) ClaimAutoVisionResumeSend(ctx context.Context, userID, verificationID int64, workID string, command mining.DurableGPUStartCommand) (AutoVisionResumeIntent, bool, error) {
	digest, err := mining.DurableGPUStartDigest(command)
	if err != nil {
		return AutoVisionResumeIntent{}, false, ErrGPUWorkInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AutoVisionResumeIntent{}, false, err
	}
	defer tx.Rollback()
	resource, _, leaseID, request, err := lockAutoVisionResume(ctx, tx, userID, verificationID, workID)
	if err != nil {
		return AutoVisionResumeIntent{}, false, err
	}
	i, err := readAutoVisionResumeIntent(ctx, tx, workID)
	if err != nil {
		return i, false, err
	}
	if i.PermitID != command.Permit.ID || i.Session != command.Session || i.Revision != command.Revision || i.CommandSHA256 != digest || request != command.Miner {
		return i, false, ErrGPUWorkConflict
	}
	if i.State != "prepared" {
		return i, false, tx.Commit()
	}
	var valid bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM gpu_executor_permits WHERE id=$1 AND resource_id=$2 AND executor='vision_mining' AND instance_id=$3 AND token_hash=$4 AND vision_mining_command_sha256=$5 AND state='reserved')
	 AND NOT EXISTS(SELECT 1 FROM quick_generation_mining_leases WHERE id<>$6)
	 AND NOT EXISTS(SELECT 1 FROM gpu_work WHERE resource_id=$2 AND state IN ('held','uncertain'))
	 AND EXISTS(SELECT 1 FROM quick_generation_mining_leases l JOIN users u ON u.id=l.user_id JOIN miners m ON m.id=l.miner_id WHERE l.id=$6 AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>clock_timestamp()) AND m.enabled AND m.script_path=l.script_path AND m.process_name=l.process_name)`, i.PermitID, resource.ID, i.Session, permitHash(command.Permit.Token), command.Permit.CommandSHA256, leaseID).Scan(&valid)
	if err != nil {
		return i, false, err
	}
	if !valid {
		return i, false, ErrGPUWorkConflict
	}
	if _, err = tx.ExecContext(ctx, `UPDATE auto_vision_resume_intents SET state='sent',updated_at=now() WHERE work_id=$1 AND state='prepared'`, workID); err != nil {
		return i, false, err
	}
	i.State = "sent"
	return i, true, tx.Commit()
}

// ConfirmAutoVisionResume records a historical authenticated receipt, never
// proof that the miner is currently running or permission to delete the lease.
func (s *Store) ConfirmAutoVisionResume(ctx context.Context, userID, verificationID int64, workID string, receipt mining.DurableStartReceipt) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	resource, _, _, _, err := lockAutoVisionResume(ctx, tx, userID, verificationID, workID)
	if err != nil {
		return err
	}
	i, err := readAutoVisionResumeIntent(ctx, tx, workID)
	if err != nil {
		return err
	}
	if (i.State != "sent" && i.State != "confirmed") || receipt.Session != i.Session || receipt.Revision != i.Revision || receipt.CommandSHA256 != i.CommandSHA256 || receipt.State != "started" {
		return ErrGPUWorkConflict
	}
	var claimed bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM gpu_executor_permits WHERE id=$1 AND resource_id=$2 AND executor='vision_mining' AND instance_id=$3 AND state='running')`, i.PermitID, resource.ID, i.Session).Scan(&claimed); err != nil {
		return err
	}
	if !claimed {
		return ErrGPUWorkConflict
	}
	if _, err = tx.ExecContext(ctx, `UPDATE auto_vision_resume_intents SET state='confirmed',updated_at=now() WHERE work_id=$1`, workID); err != nil {
		return err
	}
	return tx.Commit()
}
