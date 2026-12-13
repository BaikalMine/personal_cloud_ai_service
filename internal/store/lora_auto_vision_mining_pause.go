package store

import (
	"context"
	"database/sql"
	"errors"
	"regexp"

	"ai-access-gateway/internal/domain"
)

var autoVisionMiningSession = regexp.MustCompile(`^[a-f0-9]{32}$`)

// AutoVisionMiningPause is a pre-command intent. It is not proof of a stop,
// and cannot authorize model dispatch or a miner restart.
type AutoVisionMiningPause struct {
	WorkID, LeaseID string
	UserID, MinerID int64
	OriginalRunning bool
	CommandSession  string
	CommandRevision int64
	State           string
}

// PrepareAutoVisionMiningPause durably records the observed initial state and
// exact intended command before any stop can be sent. No caller is registered:
// protocol 2 has no durable command lookup or fixed-session send operation.
func (s *Store) PrepareAutoVisionMiningPause(ctx context.Context, p AutoVisionMiningPause, token string, verificationID int64, source AutoVerificationInferenceSource) (AutoVisionMiningPause, error) {
	if p.WorkID == "" || p.LeaseID == "" || !gpuTextValid(p.WorkID, 96) || !gpuTextValid(p.LeaseID, 128) || p.UserID <= 0 || p.MinerID <= 0 || verificationID <= 0 || token == "" || p.State != "" || (p.OriginalRunning && (!autoVisionMiningSession.MatchString(p.CommandSession) || p.CommandRevision <= 0)) || (!p.OriginalRunning && (p.CommandSession != "" || p.CommandRevision != 0)) {
		return AutoVisionMiningPause{}, ErrGPUWorkInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AutoVisionMiningPause{}, err
	}
	defer tx.Rollback()
	_, work, err := lockGPUWork(ctx, tx, p.WorkID)
	if err != nil {
		return AutoVisionMiningPause{}, err
	}
	if work.Kind != AutoVerificationGPUKind || work.UserID == nil || *work.UserID != p.UserID || work.JobKey != autoVerificationGPUKey(verificationID) || work.State != domain.GPUWorkHeld || work.Phase != "reserved" || work.LeaseToken != token || work.LeaseUntil == nil || work.CancellationRequested || work.ExternalID != "" || work.InferenceCompletion != "" {
		return AutoVisionMiningPause{}, ErrGPUWorkConflict
	}
	var live bool
	if err = tx.QueryRowContext(ctx, `SELECT $1::timestamptz>clock_timestamp()`, work.LeaseUntil).Scan(&live); err != nil {
		return AutoVisionMiningPause{}, err
	}
	if !live {
		return AutoVisionMiningPause{}, ErrGPUWorkConflict
	}
	if err = checkAutoVerificationInferenceSource(ctx, tx, verificationID, p.UserID, source); err != nil {
		return AutoVisionMiningPause{}, err
	}
	var script, process string
	var allowed bool
	if err = tx.QueryRowContext(ctx, `SELECT m.script_path,m.process_name,u.pause_mining_for_quick_generation AND m.enabled FROM miners m JOIN users u ON u.id=$2 WHERE m.id=$1 FOR SHARE OF m,u`, p.MinerID, p.UserID).Scan(&script, &process, &allowed); err != nil {
		return AutoVisionMiningPause{}, err
	}
	if !allowed {
		return AutoVisionMiningPause{}, ErrGPUWorkConflict
	}
	var existing AutoVisionMiningPause
	var session sql.NullString
	var revision sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT work_id,mining_lease_id,user_id,miner_id,original_running,command_session,command_revision,state FROM lora_auto_vision_mining_pauses WHERE work_id=$1 FOR UPDATE`, p.WorkID).Scan(&existing.WorkID, &existing.LeaseID, &existing.UserID, &existing.MinerID, &existing.OriginalRunning, &session, &revision, &existing.State)
	if err == nil {
		existing.CommandSession, existing.CommandRevision = session.String, revision.Int64
		p.State = existing.State
		if existing != p {
			return AutoVisionMiningPause{}, ErrGPUWorkConflict
		}
		return existing, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return AutoVisionMiningPause{}, err
	}
	lease := domain.QuickGenerationMiningLease{ID: p.LeaseID, UserID: p.UserID, MinerID: p.MinerID, ScriptPath: script, ProcessName: process, ResumeMining: p.OriginalRunning, GPUWorkID: p.WorkID}
	if err = insertMiningLease(ctx, tx, lease); err != nil {
		return AutoVisionMiningPause{}, err
	}
	var cmdSession, cmdRevision any
	p.State = "not_required"
	if p.OriginalRunning {
		p.State = "prepared"
		cmdSession, cmdRevision = p.CommandSession, p.CommandRevision
	}
	inserted, err := tx.ExecContext(ctx, `INSERT INTO lora_auto_vision_mining_pauses(work_id,user_id,miner_id,mining_lease_id,original_running,command_session,command_revision,state) SELECT $1,$2,$3,$4,$5,$6,$7,$8 WHERE EXISTS(SELECT 1 FROM gpu_work w WHERE w.id=$1 AND w.state='held' AND w.phase='reserved' AND w.lease_token=$9 AND w.lease_until>clock_timestamp() AND NOT w.cancellation_requested)`, p.WorkID, p.UserID, p.MinerID, p.LeaseID, p.OriginalRunning, cmdSession, cmdRevision, p.State, token)
	if err != nil {
		return AutoVisionMiningPause{}, err
	}
	n, err := inserted.RowsAffected()
	if err != nil {
		return AutoVisionMiningPause{}, err
	}
	if n != 1 {
		return AutoVisionMiningPause{}, ErrGPUWorkConflict
	}
	return p, tx.Commit()
}
