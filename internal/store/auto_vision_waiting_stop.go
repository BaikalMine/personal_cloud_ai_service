package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/mining"
)

type AutoVisionWaitingStop struct {
	Session       string
	Revision      int64
	CommandSHA256 string
	State         string
	Miner         mining.Request
}

// AutoVisionPreparedStopConfirmed is evidence only of the prepared miner's
// quiescence; inference termination is independently checked by the caller.
func (s *Store) AutoVisionPreparedStopConfirmed(ctx context.Context, workID string) (bool, error) {
	if workID == "" || !gpuTextValid(workID, 96) {
		return false, ErrGPUWorkInput
	}
	var confirmed bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM gpu_mining_preparations prep
	 JOIN auto_vision_waiting_stops st ON st.work_id=prep.work_id AND st.state='confirmed'
	 JOIN gpu_executor_permits p ON p.id=prep.permit_id AND p.executor='vision_mining' AND p.instance_id=st.agent_session AND p.state='closed' AND p.completion_code='quiesced'
	 WHERE prep.work_id=$1 AND prep.verification_id IS NOT NULL)`, workID).Scan(&confirmed)
	return confirmed, err
}

// AutoVisionWaitingPreparation reads an existing bound preparation without
// creating a new stop command or granting a send right.
func (s *Store) AutoVisionWaitingPreparation(ctx context.Context, userID, verificationID int64, workID string, source AutoVerificationInferenceSource) (AutoVisionWaitingStop, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AutoVisionWaitingStop{}, err
	}
	defer tx.Rollback()
	work, sourceHash, owner, miner, permitState, err := lockWaitingStopBinding(ctx, tx, userID, verificationID, workID)
	if err != nil {
		return AutoVisionWaitingStop{}, err
	}
	if err = checkWaitingStopSource(ctx, tx, work, userID, verificationID, source, sourceHash); err != nil {
		return AutoVisionWaitingStop{}, err
	}
	intent, err := readWaitingStop(ctx, tx, workID, miner)
	if errors.Is(err, sql.ErrNoRows) {
		if permitState != "running" {
			return AutoVisionWaitingStop{}, ErrGPUWorkConflict
		}
		return AutoVisionWaitingStop{Session: owner, Miner: miner}, tx.Commit()
	}
	if err != nil {
		return AutoVisionWaitingStop{}, err
	}
	if intent.Session != owner {
		return AutoVisionWaitingStop{}, ErrGPUWorkConflict
	}
	return intent, tx.Commit()
}

func checkPreparedAutoVisionAdmission(ctx context.Context, tx *sql.Tx, work domain.GPUWork, token string, input preparedAutoVisionAdmission) error {
	if (work.State != domain.GPUWorkWaiting && (work.State != domain.GPUWorkHeld || work.LeaseToken != token)) || work.CancellationRequested || work.UserID == nil || *work.UserID != input.userID || work.JobKey != autoVerificationGPUKey(input.verificationID) {
		return ErrGPUWorkConflict
	}
	encoded, err := json.Marshal(input.source)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(encoded)
	if err = checkAutoVerificationInferenceSource(ctx, tx, input.verificationID, input.userID, input.source); err != nil {
		return err
	}
	var confirmed bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM gpu_mining_preparations prep
	 JOIN quick_generation_mining_leases l ON l.id=prep.mining_lease_id AND l.gpu_work_id=prep.work_id AND l.user_id=$2 AND NOT l.resume_ready AND l.resume_mining
	 JOIN auto_vision_waiting_stops stop ON stop.work_id=prep.work_id AND stop.state='confirmed'
	 JOIN gpu_executor_permits p ON p.id=prep.permit_id AND p.resource_id=$3 AND p.executor='vision_mining' AND p.instance_id=stop.agent_session AND p.state='closed' AND p.completion_code='quiesced'
	 WHERE prep.work_id=$1 AND prep.verification_id=$4 AND prep.source_sha256=$5)`, work.ID, input.userID, work.ResourceID, input.verificationID, hex.EncodeToString(sum[:])).Scan(&confirmed)
	if err != nil {
		return err
	}
	if !confirmed {
		return ErrGPUWorkConflict
	}
	return nil
}

func lockWaitingStopBinding(ctx context.Context, tx *sql.Tx, userID, verificationID int64, workID string) (domain.GPUWork, string, string, mining.Request, string, error) {
	_, work, err := lockGPUWork(ctx, tx, workID)
	if err != nil {
		return work, "", "", mining.Request{}, "", err
	}
	if userID <= 0 || verificationID <= 0 || work.Kind != AutoVerificationGPUKind || work.UserID == nil || *work.UserID != userID || work.JobKey != autoVerificationGPUKey(verificationID) {
		return work, "", "", mining.Request{}, "", ErrGPUWorkConflict
	}
	var sourceHash, owner, permitState string
	var miner mining.Request
	err = tx.QueryRowContext(ctx, `SELECT prep.source_sha256,p.instance_id,p.state,l.script_path,l.process_name
	 FROM gpu_mining_preparations prep JOIN quick_generation_mining_leases l ON l.id=prep.mining_lease_id AND l.gpu_work_id=prep.work_id
	 JOIN gpu_work w ON w.id=prep.work_id
	 JOIN gpu_executor_permits p ON p.id=prep.permit_id AND p.resource_id=w.resource_id AND p.executor='vision_mining'
	 WHERE prep.work_id=$1 AND prep.verification_id=$2 AND l.user_id=$3 AND NOT l.resume_ready
	 FOR UPDATE OF prep,l,p`, workID, verificationID, userID).Scan(&sourceHash, &owner, &permitState, &miner.ScriptPath, &miner.ProcessName)
	return work, sourceHash, owner, miner, permitState, err
}

func readWaitingStop(ctx context.Context, tx *sql.Tx, workID string, miner mining.Request) (AutoVisionWaitingStop, error) {
	result := AutoVisionWaitingStop{Miner: miner}
	err := tx.QueryRowContext(ctx, `SELECT agent_session,command_revision,command_sha256,state FROM auto_vision_waiting_stops WHERE work_id=$1 FOR UPDATE`, workID).Scan(&result.Session, &result.Revision, &result.CommandSHA256, &result.State)
	return result, err
}

func checkWaitingStopSource(ctx context.Context, tx *sql.Tx, work domain.GPUWork, userID, verificationID int64, source AutoVerificationInferenceSource, hash string) error {
	if work.State != domain.GPUWorkWaiting || work.CancellationRequested || work.ReadyUntil.IsZero() {
		return ErrGPUWorkConflict
	}
	encoded, err := json.Marshal(source)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(encoded)
	if hex.EncodeToString(sum[:]) != hash {
		return ErrGPUWorkConflict
	}
	if err = checkAutoVerificationInferenceSource(ctx, tx, verificationID, userID, source); err != nil {
		return err
	}
	var live bool
	err = tx.QueryRowContext(ctx, `SELECT $1::timestamptz>clock_timestamp() AND EXISTS(SELECT 1 FROM users WHERE id=$2 AND pause_mining_for_quick_generation AND NOT disabled)`, work.ReadyUntil, userID).Scan(&live)
	if err != nil {
		return err
	}
	if !live {
		return ErrGPUWorkConflict
	}
	return nil
}

// PrepareAutoVisionWaitingStop records an immutable command before any send.
func (s *Store) PrepareAutoVisionWaitingStop(ctx context.Context, userID, verificationID int64, workID string, source AutoVerificationInferenceSource, command mining.FencedCommand) (AutoVisionWaitingStop, error) {
	digest, err := mining.DurableStopDigest(command)
	if err != nil {
		return AutoVisionWaitingStop{}, ErrGPUWorkInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AutoVisionWaitingStop{}, err
	}
	defer tx.Rollback()
	work, sourceHash, owner, miner, permitState, err := lockWaitingStopBinding(ctx, tx, userID, verificationID, workID)
	if err != nil {
		return AutoVisionWaitingStop{}, err
	}
	if owner != command.Session || miner != command.Miner {
		return AutoVisionWaitingStop{}, ErrGPUWorkConflict
	}
	previous, err := readWaitingStop(ctx, tx, workID, miner)
	if err == nil {
		if previous.Session != command.Session || previous.Revision != command.Revision || previous.CommandSHA256 != digest {
			return AutoVisionWaitingStop{}, ErrGPUWorkConflict
		}
		return previous, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return AutoVisionWaitingStop{}, err
	}
	if permitState != "running" {
		return AutoVisionWaitingStop{}, ErrGPUWorkConflict
	}
	if err = checkWaitingStopSource(ctx, tx, work, userID, verificationID, source, sourceHash); err != nil {
		return AutoVisionWaitingStop{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO auto_vision_waiting_stops(work_id,agent_session,command_revision,command_sha256,state) VALUES($1,$2,$3,$4,'prepared')`, workID, command.Session, command.Revision, digest); err != nil {
		return AutoVisionWaitingStop{}, err
	}
	return AutoVisionWaitingStop{Session: command.Session, Revision: command.Revision, CommandSHA256: digest, State: "prepared", Miner: miner}, tx.Commit()
}

// ClaimAutoVisionWaitingStop grants one send right. Once claimed, recovery
// must look up the durable receipt and must not resend the stop command.
func (s *Store) ClaimAutoVisionWaitingStop(ctx context.Context, userID, verificationID int64, workID string, source AutoVerificationInferenceSource) (AutoVisionWaitingStop, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AutoVisionWaitingStop{}, false, err
	}
	defer tx.Rollback()
	work, sourceHash, _, miner, permitState, err := lockWaitingStopBinding(ctx, tx, userID, verificationID, workID)
	if err != nil {
		return AutoVisionWaitingStop{}, false, err
	}
	intent, err := readWaitingStop(ctx, tx, workID, miner)
	if err != nil {
		return intent, false, err
	}
	if intent.State != "prepared" {
		return intent, false, tx.Commit()
	}
	if permitState != "running" {
		return intent, false, ErrGPUWorkConflict
	}
	if err = checkWaitingStopSource(ctx, tx, work, userID, verificationID, source, sourceHash); err != nil {
		return intent, false, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE auto_vision_waiting_stops SET state='claimed',updated_at=now() WHERE work_id=$1 AND state='prepared'`, workID); err != nil {
		return intent, false, err
	}
	intent.State = "claimed"
	return intent, true, tx.Commit()
}

// ConfirmAutoVisionWaitingStop accepts only an authenticated durable receipt
// supplied by the caller and a permit closed by the agent's physical-stop path.
// Cancellation does not discard a claimed or confirmed stop.
func (s *Store) ConfirmAutoVisionWaitingStop(ctx context.Context, userID, verificationID int64, workID string, receipt mining.DurableStopReceipt) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, _, _, miner, permitState, err := lockWaitingStopBinding(ctx, tx, userID, verificationID, workID)
	if err != nil {
		return err
	}
	intent, err := readWaitingStop(ctx, tx, workID, miner)
	if err != nil {
		return err
	}
	if (intent.State != "claimed" && intent.State != "confirmed") || permitState != "closed" || receipt.Session != intent.Session || receipt.Revision != intent.Revision || receipt.CommandSHA256 != intent.CommandSHA256 || receipt.State != "stopped" {
		return ErrGPUWorkConflict
	}
	var physical bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM gpu_mining_preparations x JOIN gpu_executor_permits p ON p.id=x.permit_id WHERE x.work_id=$1 AND p.state='closed' AND p.completion_code='quiesced')`, workID).Scan(&physical); err != nil {
		return err
	}
	if !physical {
		return ErrGPUWorkConflict
	}
	if _, err = tx.ExecContext(ctx, `UPDATE auto_vision_waiting_stops SET state='confirmed',updated_at=now() WHERE work_id=$1`, workID); err != nil {
		return err
	}
	return tx.Commit()
}
