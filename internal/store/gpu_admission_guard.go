package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"time"
)

var ErrGPUAdmissionGuardUncertain = errors.New("GPU admission guard outcome is uncertain; durable fence remains closed")

type gpuAdmissionDefiniteError struct { cause error }
func (e *gpuAdmissionDefiniteError) Error() string { return e.cause.Error() }
func (e *gpuAdmissionDefiniteError) Unwrap() error { return e.cause }

// GPUAdmissionDefinite marks a callback error only when its caller has proved
// that no external mutation remains in flight or has an uncertain outcome.
func GPUAdmissionDefinite(err error) error {
	if err == nil { return nil }
	return &gpuAdmissionDefiniteError{cause:err}
}

type GPUAdmissionFenceStatus struct {
	OwnerToken string
	CreatedAt time.Time
}

// Inspection is not authority to clear the fence. Recovery must additionally
// prove the former owner cannot issue further requests and all external
// mutations are fenced or terminal; no automatic recovery is provided here.
func (s *Store) GPUAdmissionDurableFenceStatus(ctx context.Context) (GPUAdmissionFenceStatus, error) {
	var status GPUAdmissionFenceStatus
	if !s.gpuAdmissionDurableFence { return status, ErrGPUAdmissionGuardUncertain }
	err := s.db.QueryRowContext(ctx, `SELECT owner_token,created_at FROM gpu_admission_durable_fence WHERE singleton`).Scan(&status.OwnerToken,&status.CreatedAt)
	return status,err
}

// Serialize admission with the final mining resume check across Gateway
// instances. No transaction or row lock is held during executor network I/O.
func (s *Store) WithGPUAdmissionGuard(ctx context.Context, work func() error) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var acquired bool
	const key = "gateway_gpu_admission_and_mining_resume"
	if err = conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,0))`, key).Scan(&acquired); err != nil {
		return err
	}
	if !acquired {
		return ErrGPUWorkConflict
	}
	lockHeld := true
	defer func() {
		if !lockHeld { return }
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := conn.ExecContext(cleanup, `SELECT pg_advisory_unlock(hashtextextended($1,0))`, key); err != nil {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()
	if !s.gpuAdmissionDurableFence {
		workErr := work()
		if definite, ok := workErr.(*gpuAdmissionDefiniteError); ok { return definite.cause }
		return workErr
	}
	// The persistent fence is committed before the callback. It is intentionally
	// not leased: a lost session or process cannot grant another admission.
	var tokenBytes [32]byte
	if _, err = rand.Read(tokenBytes[:]); err != nil { return err }
	token := hex.EncodeToString(tokenBytes[:])
	var claimed bool
	err = conn.QueryRowContext(ctx, `INSERT INTO gpu_admission_durable_fence(singleton,owner_token) VALUES(true,$1) ON CONFLICT(singleton) DO NOTHING RETURNING true`, token).Scan(&claimed)
	if errors.Is(err, sql.ErrNoRows) { return ErrGPUWorkConflict }
	if err != nil { return errors.Join(ErrGPUAdmissionGuardUncertain, err) }
	if !claimed { return ErrGPUAdmissionGuardUncertain }
	workErr := work()
	if workErr != nil {
		// Do not infer safety from an error type: only an explicit outer marker
		// conveys the callback's proof that no mutation remains uncertain.
		if _, ok := workErr.(*gpuAdmissionDefiniteError); !ok { return errors.Join(ErrGPUAdmissionGuardUncertain, workErr) }
	}
	cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Unlock first while the durable fence still blocks competitors. A true
	// result proves this same PostgreSQL session still owned the advisory lock.
	var unlocked bool
	if err = conn.QueryRowContext(cleanup, `SELECT pg_advisory_unlock(hashtextextended($1,0))`, key).Scan(&unlocked); err != nil || !unlocked {
		if recoveryErr := s.clearCompletedGPUAdmissionFence(token, key); recoveryErr != nil {
			if err == nil { err = ErrGPUWorkConflict }
			return errors.Join(ErrGPUAdmissionGuardUncertain, workErr, err, recoveryErr)
		}
		return workErr
	}
	lockHeld = false
	var removed bool
	err = conn.QueryRowContext(cleanup, `DELETE FROM gpu_admission_durable_fence WHERE singleton AND owner_token=$1 RETURNING true`, token).Scan(&removed)
	if err != nil || !removed {
		if recoveryErr := s.clearCompletedGPUAdmissionFence(token, key); recoveryErr != nil {
			if err == nil { err = ErrGPUWorkConflict }
			return errors.Join(ErrGPUAdmissionGuardUncertain, workErr, err, recoveryErr)
		}
		return workErr
	}
	return workErr
}

// Only called after this process's callback has returned successfully or with
// an explicit definite outcome. The durable row remains present until a fresh
// connection has acquired the same guard and removed exactly this token.
func (s *Store) clearCompletedGPUAdmissionFence(token, key string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := s.db.Conn(ctx)
	if err != nil { return err }
	defer conn.Close()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil { return err }
	defer tx.Rollback()
	var acquired bool
	if err = tx.QueryRowContext(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended($1,0))`, key).Scan(&acquired); err != nil { return err }
	if !acquired { return ErrGPUWorkConflict }
	var removed bool
	err = tx.QueryRowContext(ctx, `DELETE FROM gpu_admission_durable_fence WHERE singleton AND owner_token=$1 RETURNING true`, token).Scan(&removed)
	if errors.Is(err, sql.ErrNoRows) {
		// The first DELETE may have committed despite a lost response. Do not
		// touch a replacement owner's fence.
		var exists bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM gpu_admission_durable_fence WHERE singleton)`).Scan(&exists); err != nil { return err }
		if exists { return ErrGPUWorkConflict }
	} else if err != nil { return err } else if !removed { return ErrGPUWorkConflict }
	return tx.Commit()
}

func (s *Store) UncoordinatedGPUWork(ctx context.Context) (bool, error) {
	var active bool
	err := s.db.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM generation_jobs j WHERE resources_released_at IS NULL AND dispatch_closed_at IS NULL
		 AND (prompt_id IS NOT NULL OR submission_started_at IS NOT NULL) AND submission_rejected_at IS NULL
		 AND state IN ('preparing','uploading','waiting_for_resources','queued','running','postprocessing','archiving'))
		OR EXISTS(SELECT 1 FROM lora_training_jobs WHERE state IN ('uploading','preparing','caching','running','installing')
		 AND (agent_submission_started_at IS NOT NULL OR agent_job_id<>''))`).Scan(&active)
	return active, err
}
