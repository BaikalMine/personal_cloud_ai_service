package store

import (
	"context"
	"database/sql"

	"ai-access-gateway/internal/domain"
)

// Serialize the last-lease decision with inserts across gateway instances.
// A separate statement after LOCK sees the latest committed rows at READ COMMITTED.
const lockMiningLeasePopulation = `LOCK TABLE quick_generation_mining_leases IN SHARE ROW EXCLUSIVE MODE`

const miningLeaseColumns = `id,correlation_id,COALESCE(prompt_id,''),COALESCE(generation_job_id,0),COALESCE(lora_training_job_id,0),user_id,miner_id,script_path,process_name,resume_mining,created_at,resume_ready,COALESCE(gpu_work_id,''),executor_permit_id,executor_owner_id,executor_generation,resume_start_claimed`

func insertMiningLease(ctx context.Context, executor *sql.Tx, lease domain.QuickGenerationMiningLease) error {
	if _, err := executor.ExecContext(ctx, lockMiningLeasePopulation); err != nil {
		return err
	}
	var pending bool
	if err := executor.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM quick_generation_mining_leases WHERE resume_start_claimed)`).Scan(&pending); err != nil {
		return err
	}
	if pending {
		return ErrGPUWorkConflict
	}
	_, err := executor.ExecContext(ctx, `INSERT INTO quick_generation_mining_leases
		(id,correlation_id,prompt_id,user_id,miner_id,script_path,process_name,resume_mining,generation_job_id,lora_training_job_id,resume_ready,gpu_work_id,executor_permit_id,executor_owner_id,executor_generation)
		VALUES($1,$2,NULLIF($3,''),$4,$5,$6,$7,$8,NULLIF($9,0),NULLIF($10,0),$11,NULLIF($12,''),$13,$14,$15)`,
		lease.ID, lease.CorrelationID, lease.PromptID, lease.UserID, lease.MinerID, lease.ScriptPath, lease.ProcessName,
		lease.ResumeMining, lease.GenerationJobID, lease.LoraTrainingJobID, lease.ResumeReady, lease.GPUWorkID, lease.ExecutorPermitID, lease.ExecutorOwnerID, lease.ExecutorGeneration)
	return err
}

func (s *Store) CreateQuickGenerationMiningLease(ctx context.Context, lease domain.QuickGenerationMiningLease) error {
	if lease.GPUWorkID != "" || lease.ExecutorPermitID != "" {
		return ErrGPUWorkInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := insertMiningLease(ctx, tx, lease); err != nil {
		return err
	}
	return tx.Commit()
}

// The linkage and ownership check are atomic with the insert. Reconciliation
// cannot fence an expired reservation and then receive a late mining lease.
func (s *Store) CreateGPUInferenceMiningLease(ctx context.Context, lease domain.QuickGenerationMiningLease, token string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, work, err := lockGPUWork(ctx, tx, lease.GPUWorkID)
	if err != nil {
		return err
	}
	if (work.Kind != domain.GPUWorkCaption && work.Kind != domain.GPUWorkAssistant && work.Kind != domain.GPUWorkHarnessUltra) ||
		work.State != domain.GPUWorkHeld || work.Phase != "preparing_resources" || work.LeaseToken != token ||
		work.CancellationRequested || work.UserID == nil || *work.UserID != lease.UserID ||
		lease.GenerationJobID != 0 || lease.LoraTrainingJobID != 0 || lease.ResumeReady {
		return ErrGPUWorkConflict
	}
	var live bool
	if err = tx.QueryRowContext(ctx, `SELECT $1::timestamptz>clock_timestamp()`, work.LeaseUntil).Scan(&live); err != nil {
		return err
	}
	if !live {
		return ErrGPUWorkConflict
	}
	if err = insertMiningLease(ctx, tx, lease); err != nil {
		return err
	}
	return tx.Commit()
}

// Persist completion separately from the attempt to restart the miner. A lost
// agent response or Gateway restart must not turn completed work into an
// anonymous lease that can only be released by an unsafe age-based timeout.
func (s *Store) MarkQuickGenerationMiningLeaseReady(ctx context.Context, leaseID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE quick_generation_mining_leases SET resume_ready=true WHERE id=$1`, leaseID)
	return err
}

// Claim commits before network I/O; no timeout, gateway restart or empty inventory clears it.
func (s *Store) ClaimMiningResumeStart(ctx context.Context, id string) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, lockMiningLeasePopulation); err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE quick_generation_mining_leases SET resume_start_claimed=true WHERE id=$1 AND resume_ready AND resume_mining AND NOT resume_start_claimed AND NOT EXISTS (SELECT 1 FROM quick_generation_mining_leases WHERE id <> $1)`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return n == 1, nil
}

func (s *Store) AttachQuickGenerationMiningLease(ctx context.Context, leaseID, promptID string) (bool, error) {
	result, err := s.db.ExecContext(ctx, `
		UPDATE quick_generation_mining_leases SET prompt_id = $2
		WHERE id = $1 AND prompt_id IS NULL
	`, leaseID, promptID)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected > 0, err
}

func (s *Store) ActiveQuickGenerationMiningLease(ctx context.Context) (domain.QuickGenerationMiningLease, error) {
	return scanQuickGenerationMiningLease(s.db.QueryRowContext(ctx, `
		SELECT `+miningLeaseColumns+`
		FROM quick_generation_mining_leases
		ORDER BY created_at ASC LIMIT 1
	`))
}

func (s *Store) QuickGenerationMiningLeaseByPrompt(ctx context.Context, promptID string) (domain.QuickGenerationMiningLease, error) {
	return scanQuickGenerationMiningLease(s.db.QueryRowContext(ctx, `
		SELECT `+miningLeaseColumns+`
		FROM quick_generation_mining_leases WHERE prompt_id = $1
	`, promptID))
}

func (s *Store) QuickGenerationMiningLeaseByJobID(ctx context.Context, jobID int64) (domain.QuickGenerationMiningLease, error) {
	return scanQuickGenerationMiningLease(s.db.QueryRowContext(ctx, `
		SELECT `+miningLeaseColumns+`
		FROM quick_generation_mining_leases WHERE generation_job_id = $1
	`, jobID))
}

func (s *Store) QuickGenerationMiningLeaseByLoraTrainingJobID(ctx context.Context, jobID int64) (domain.QuickGenerationMiningLease, error) {
	return scanQuickGenerationMiningLease(s.db.QueryRowContext(ctx, `
		SELECT `+miningLeaseColumns+`
		FROM quick_generation_mining_leases WHERE lora_training_job_id = $1
	`, jobID))
}

func (s *Store) ListQuickGenerationMiningLeases(ctx context.Context) ([]domain.QuickGenerationMiningLease, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+miningLeaseColumns+`
		FROM quick_generation_mining_leases ORDER BY created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	leases := []domain.QuickGenerationMiningLease{}
	for rows.Next() {
		lease, err := scanQuickGenerationMiningLease(rows)
		if err != nil {
			return nil, err
		}
		leases = append(leases, lease)
	}
	return leases, rows.Err()
}

func (s *Store) DeleteQuickGenerationMiningLease(ctx context.Context, leaseID string) (domain.QuickGenerationMiningLease, int, error) {
	return s.deleteMiningLease(ctx, leaseID, false, false)
}

// CompleteSharedMiningPause must recheck the population in the transaction;
// two workers may have independently observed two leases before either deleted one.
func (s *Store) CompleteSharedMiningPause(ctx context.Context, leaseID string) (domain.QuickGenerationMiningLease, int, error) {
	return s.deleteMiningLease(ctx, leaseID, false, true)
}

func (s *Store) CompleteConfirmedMiningResume(ctx context.Context, leaseID string, expectedClaim bool) (domain.QuickGenerationMiningLease, int, error) {
	return s.deleteMiningLease(ctx, leaseID, expectedClaim, false)
}

func (s *Store) deleteMiningLease(ctx context.Context, leaseID string, expectedClaim, shared bool) (domain.QuickGenerationMiningLease, int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.QuickGenerationMiningLease{}, 0, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, lockMiningLeasePopulation); err != nil {
		return domain.QuickGenerationMiningLease{}, 0, err
	}
	lease, err := scanQuickGenerationMiningLease(tx.QueryRowContext(ctx, `
 DELETE FROM quick_generation_mining_leases WHERE id = $1 AND resume_start_claimed = $2
            AND (NOT $3 OR NOT resume_mining OR EXISTS (SELECT 1 FROM quick_generation_mining_leases WHERE id <> $1))
		RETURNING `+miningLeaseColumns+`
	`, leaseID, expectedClaim, shared))
	if err != nil {
		return domain.QuickGenerationMiningLease{}, 0, err
	}
	var remaining int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM quick_generation_mining_leases`).Scan(&remaining); err != nil {
		return domain.QuickGenerationMiningLease{}, 0, err
	}
	if err := tx.Commit(); err != nil {
		return domain.QuickGenerationMiningLease{}, 0, err
	}
	return lease, remaining, nil
}

type quickGenerationMiningLeaseScanner interface {
	Scan(...any) error
}

func scanQuickGenerationMiningLease(row quickGenerationMiningLeaseScanner) (domain.QuickGenerationMiningLease, error) {
	var lease domain.QuickGenerationMiningLease
	err := row.Scan(&lease.ID, &lease.CorrelationID, &lease.PromptID, &lease.GenerationJobID, &lease.LoraTrainingJobID, &lease.UserID, &lease.MinerID, &lease.ScriptPath, &lease.ProcessName, &lease.ResumeMining, &lease.CreatedAt, &lease.ResumeReady, &lease.GPUWorkID, &lease.ExecutorPermitID, &lease.ExecutorOwnerID, &lease.ExecutorGeneration, &lease.ResumeStartClaimed)
	if err != nil && err != sql.ErrNoRows {
		return domain.QuickGenerationMiningLease{}, err
	}
	return lease, err
}
