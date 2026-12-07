package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/mining"
)

// A preparation has no completed recovery protocol yet. Its existence means
// automatic work release must wait, including after cancellation or restart.
func (s *Store) HasGPUMiningPreparation(ctx context.Context, workID string) (bool, error) {
	if workID == "" || !gpuTextValid(workID, 96) {
		return false, ErrGPUWorkInput
	}
	var present bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM gpu_mining_preparations WHERE work_id=$1 AND completed_at IS NULL)`, workID).Scan(&present)
	return present, err
}

// PrepareWaitingInferenceMiningLease is an admission primitive, not a stop
// authorization. Until its caller has durable cancellation and recovery, it
// must not be connected to the production dispatch path.
func (s *Store) PrepareWaitingInferenceMiningLease(ctx context.Context, lease domain.QuickGenerationMiningLease, permitID, commandHash string) (domain.QuickGenerationMiningLease, error) {
	return s.prepareWaitingMiningLease(ctx, lease, permitID, commandHash, 0, nil)
}

// PrepareWaitingAutoVisionMiningLease also binds the preparation to the
// verified auto-vision source. It does not authorize stop or inference.
func (s *Store) PrepareWaitingAutoVisionMiningLease(ctx context.Context, lease domain.QuickGenerationMiningLease, permitID, commandHash string, verificationID int64, source AutoVerificationInferenceSource) (domain.QuickGenerationMiningLease, error) {
	if verificationID <= 0 || !validAutoVerificationSource(source) {
		return domain.QuickGenerationMiningLease{}, ErrGPUWorkInput
	}
	return s.prepareWaitingMiningLease(ctx, lease, permitID, commandHash, verificationID, &source)
}

func (s *Store) prepareWaitingMiningLease(ctx context.Context, lease domain.QuickGenerationMiningLease, permitID, commandHash string, verificationID int64, source *AutoVerificationInferenceSource) (domain.QuickGenerationMiningLease, error) {
	if lease.ID == "" || lease.GPUWorkID == "" || lease.UserID <= 0 || lease.MinerID <= 0 || lease.ScriptPath == "" || lease.ProcessName == "" || !lease.ResumeMining || lease.ResumeReady || lease.GenerationJobID != 0 || lease.LoraTrainingJobID != 0 || lease.PromptID != "" || lease.ExecutorPermitID != "" || !permitHex(permitID, 16) || !permitHex(commandHash, 32) {
		return domain.QuickGenerationMiningLease{}, ErrGPUWorkInput
	}
	encoded, err := json.Marshal(mining.Request{ScriptPath: strings.TrimSpace(lease.ScriptPath), ProcessName: strings.TrimSpace(lease.ProcessName)})
	if err != nil {
		return domain.QuickGenerationMiningLease{}, err
	}
	sum := sha256.Sum256(encoded)
	if hex.EncodeToString(sum[:]) != commandHash {
		return domain.QuickGenerationMiningLease{}, ErrGPUWorkConflict
	}
	sourceHash := ""
	if source != nil {
		encoded, err = json.Marshal(source)
		if err != nil {
			return domain.QuickGenerationMiningLease{}, err
		}
		sum = sha256.Sum256(encoded)
		sourceHash = hex.EncodeToString(sum[:])
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.QuickGenerationMiningLease{}, err
	}
	defer tx.Rollback()
	resource, work, err := lockGPUWork(ctx, tx, lease.GPUWorkID)
	if err != nil {
		return domain.QuickGenerationMiningLease{}, err
	}
	validKind := source == nil && (work.Kind == domain.GPUWorkAssistant || work.Kind == domain.GPUWorkCaption)
	if source != nil {
		validKind = work.Kind == AutoVerificationGPUKind && work.JobKey == autoVerificationGPUKey(verificationID)
	}
	if resource.ID != domain.GPUPrimaryResource || !validKind || work.State != domain.GPUWorkWaiting || work.CancellationRequested || work.UserID == nil || *work.UserID != lease.UserID {
		return domain.QuickGenerationMiningLease{}, ErrGPUWorkConflict
	}
	if source != nil {
		if err = checkAutoVerificationInferenceSource(ctx, tx, verificationID, lease.UserID, *source); err != nil {
			return domain.QuickGenerationMiningLease{}, err
		}
	}
	var eligible bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users u WHERE u.id=$1 AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>clock_timestamp()) AND u.pause_mining_for_quick_generation)
		AND $2::timestamptz>clock_timestamp()
		AND COALESCE($3=(SELECT w.id FROM gpu_work w JOIN users u ON u.id=w.user_id WHERE w.resource_id=$4 AND w.state='waiting' AND w.ready_until>now() AND NOT w.cancellation_requested AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>now()) ORDER BY w.queued_at-CASE WHEN w.priority THEN ($5::bigint*interval '1 second') ELSE interval '0 seconds' END,w.id LIMIT 1),false)`, lease.UserID, work.ReadyUntil, work.ID, resource.ID, int64(domain.GPUPriorityHeadStart.Seconds())).Scan(&eligible)
	if err != nil {
		return domain.QuickGenerationMiningLease{}, err
	}
	if !eligible {
		return domain.QuickGenerationMiningLease{}, ErrGPUWorkConflict
	}
	existing, err := scanQuickGenerationMiningLease(tx.QueryRowContext(ctx, `SELECT `+miningLeaseColumns+` FROM quick_generation_mining_leases WHERE gpu_work_id=$1 FOR UPDATE`, work.ID))
	if err == nil {
		if existing.ID != lease.ID || existing.UserID != lease.UserID || existing.MinerID != lease.MinerID || existing.ScriptPath != lease.ScriptPath || existing.ProcessName != lease.ProcessName || !existing.ResumeMining || existing.ResumeReady {
			return domain.QuickGenerationMiningLease{}, ErrGPUWorkConflict
		}
		var bound bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM gpu_mining_preparations WHERE work_id=$1 AND mining_lease_id=$2 AND permit_id=$3 AND command_sha256=$4 AND COALESCE(verification_id,0)=$5 AND source_sha256=$6)`, work.ID, lease.ID, permitID, commandHash, verificationID, sourceHash).Scan(&bound); err != nil {
			return domain.QuickGenerationMiningLease{}, err
		}
		if !bound {
			return domain.QuickGenerationMiningLease{}, ErrGPUWorkConflict
		}
		return existing, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return domain.QuickGenerationMiningLease{}, err
	}
	var allowed bool
	err = tx.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM miners m WHERE m.id=$1 AND m.script_path=$2 AND m.process_name=$3)
		AND EXISTS(SELECT 1 FROM gpu_executor_permits p WHERE p.id=$4 AND p.resource_id=$5 AND p.executor='vision_mining' AND p.state='running' AND p.vision_mining_command_sha256=$6)
		AND NOT EXISTS(SELECT 1 FROM gpu_work w WHERE w.resource_id=$5 AND w.state IN ('held','uncertain'))
		`, lease.MinerID, lease.ScriptPath, lease.ProcessName, permitID, resource.ID, commandHash).Scan(&allowed)
	if err != nil {
		return domain.QuickGenerationMiningLease{}, err
	}
	if !allowed {
		return domain.QuickGenerationMiningLease{}, ErrGPUWorkConflict
	}
	if err = insertMiningLease(ctx, tx, lease); err != nil {
		return domain.QuickGenerationMiningLease{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO gpu_mining_preparations(work_id,mining_lease_id,permit_id,command_sha256,verification_id,source_sha256) VALUES($1,$2,$3,$4,NULLIF($5,0),$6)`, work.ID, lease.ID, permitID, commandHash, verificationID, sourceHash); err != nil {
		return domain.QuickGenerationMiningLease{}, err
	}
	created, err := scanQuickGenerationMiningLease(tx.QueryRowContext(ctx, `SELECT `+miningLeaseColumns+` FROM quick_generation_mining_leases WHERE id=$1`, lease.ID))
	if err != nil {
		return domain.QuickGenerationMiningLease{}, err
	}
	return created, tx.Commit()
}
