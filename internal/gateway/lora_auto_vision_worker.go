package gateway

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/inference"
	"ai-access-gateway/internal/store"
)

var errAutoVisionPending = errors.New("automatic vision execution is pending or requires recovery")
var errAutoVisionSchema = errors.New("automatic vision schema is not installed")

type autoVisionCursor struct {
	trainingID  int64
	modelSHA256 string
}

func (a *App) refreshAutoVisionWorker(ctx context.Context) (int64, error) {
	if a == nil || !a.cfg.LoraAutoVisionWorkerEnabled {
		return 0, nil
	}
	if a.store == nil {
		return 0, errAutoVisionSchema
	}
	ready, err := a.store.AutoVisionSchemaReady(ctx)
	if err != nil {
		return 0, err
	}
	if !ready {
		return 0, errAutoVisionSchema
	}
	a.loraAutoVisionWorkerMu.Lock()
	defer a.loraAutoVisionWorkerMu.Unlock()
	count, err := a.runAutoVisionCycle(ctx, &a.loraAutoVisionCursor)
	var waiting *gpuAdmissionWait
	if errors.Is(err, errAutoVisionPending) || errors.Is(err, errAutoVisionPlanUnavailable) || errors.As(err, &waiting) {
		return count, nil
	}
	return count, err
}

func autoVisionBoundReady(state string) (bool, error) {
	switch state {
	case "completed":
		return true, nil
	case "queued", "running", "uncertain":
		return false, errAutoVisionPending
	default:
		return false, store.ErrAutoVerificationConflict
	}
}

// RunOptInAutoVisionWorker requires explicit invocation and configuration.
func (a *App) RunOptInAutoVisionWorker(ctx context.Context, report func(error)) error {
	return a.runAutoVisionWorker(ctx, report)
}

// runAutoVisionWorker is an alternate explicit loop. Calling it is an
// explicit opt-in; the required callback reports model errors while the cursor
// continues to other models. It must not expose sensitive request contents.
func (a *App) runAutoVisionWorker(ctx context.Context, report func(error)) error {
	if a == nil || !a.cfg.LoraAutoVisionGPUEnabled || report == nil {
		return errAutoVisionGPUDisabled
	}
	if a.store == nil {
		return errAutoVisionSchema
	}
	ready, err := a.store.AutoVisionSchemaReady(ctx)
	if err != nil {
		return err
	}
	if !ready {
		return errAutoVisionSchema
	}
	cursor := autoVisionCursor{}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, err := a.runAutoVisionCycle(ctx, &cursor)
		var waiting *gpuAdmissionWait
		if err != nil && !errors.Is(err, errAutoVisionPending) && !errors.Is(err, errAutoVisionPlanUnavailable) && !errors.As(err, &waiting) {
			report(err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func autoVisionWorkID(userID, verificationID int64) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("lora-auto-vision-work:v1:%d:%d", userID, verificationID)))
	return "avvision_" + hex.EncodeToString(sum[:])
}

// runAutoVisionCycle is opt-in. The
// shared session lock and source revision fence prevent an old gateway from
// submitting after a replacement gateway begins a later cycle.
func (a *App) runAutoVisionCycle(ctx context.Context, cursor *autoVisionCursor) (int64, error) {
	if a == nil || a.store == nil || a.contentCipher == nil || a.gpuCoordinator == nil || cursor == nil || !a.cfg.LoraAutoVisionGPUEnabled {
		return 0, errAutoVisionGPUDisabled
	}
	var count int64
	_, err := a.store.WithAutoVisionWorker(ctx, func(conn *sql.Conn) error {
		candidate, err := a.store.NextAutoVisionCandidate(ctx, cursor.trainingID, cursor.modelSHA256)
		if errors.Is(err, sql.ErrNoRows) && cursor.trainingID != 0 {
			*cursor = autoVisionCursor{}
			candidate, err = a.store.NextAutoVisionCandidate(ctx, 0, "")
		}
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		*cursor = autoVisionCursor{candidate.TrainingID, candidate.ModelSHA256}
		count = 1
		run, cancel := context.WithCancel(ctx)
		stop, done := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					return
				case <-run.Done():
					return
				case <-ticker.C:
					probe, release := context.WithTimeout(run, 3*time.Second)
					err := conn.PingContext(probe)
					release()
					if err != nil {
						cancel()
						return
					}
				}
			}
		}()
		err = a.runAutoVisionCandidate(run, candidate)
		close(stop)
		cancel()
		<-done
		if err != nil {
			return fmt.Errorf("automatic vision model %s: %w", candidate.ModelID, err)
		}
		return nil
	})
	return count, err
}

func (a *App) runAutoVisionCandidate(ctx context.Context, candidate store.AutoVisionCandidate) error {
	plan, err := a.preflightSingleAutoVision(ctx, candidate.UserID, candidate.TrainingPublicID, candidate.ModelID)
	if err != nil {
		return err
	}
	if len(plan.Items) != 1 {
		return errAutoVisionLegacyPlan
	}
	user, err := a.store.UserByID(ctx, candidate.UserID)
	if err != nil {
		return err
	}
	verification, _, err := a.store.CreateAutoVerification(ctx, candidate.UserID, candidate.TrainingPublicID, candidate.ModelID, candidate.PlanSHA256)
	if err != nil {
		return err
	}
	if verification.State == "needs_review" {
		return nil
	}
	if verification.State != "queued" && verification.State != "running" {
		return store.ErrAutoVerificationConflict
	}
	workID := autoVisionWorkID(candidate.UserID, verification.ID)
	client := inference.NewClient(a.store, a.contentCipher)
	binding, err := a.store.AutoVerificationInference(ctx, candidate.UserID, verification.ID)
	if err == nil {
		if binding.WorkID != workID {
			return store.ErrAutoVerificationConflict
		}
		request, err := a.store.GPUInference(ctx, workID)
		if err != nil {
			return errAutoVisionPending
		}
		ready, err := autoVisionBoundReady(request.State)
		if err != nil || !ready {
			return err
		}
		_, err = a.finalizeAutoVision(ctx, candidate.UserID, verification.ID, workID, request.LeaseToken)
		return err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	work, workErr := a.store.GPUWorkBySource(ctx, store.AutoVerificationGPUKind, fmt.Sprintf("lora-auto-verification:%d", verification.ID))
	if workErr != nil && !errors.Is(workErr, sql.ErrNoRows) {
		return workErr
	}
	if workErr == nil && (work.ID != workID || work.ExternalID != "" || work.State == domain.GPUWorkUncertain) {
		return errAutoVisionPending
	}
	revision, err := a.store.FenceAutoVisionRun(ctx, candidate.UserID, verification.ID, verification.Revision)
	if err != nil {
		return err
	}
	verification.Revision = revision
	item := plan.Items[0]
	sources, err := a.loadAutoVisionSources(ctx, candidate.UserID, candidate.TrainingPublicID, candidate.ModelID, plan.BatchPublicID, item.GenerationJobID, item.MediaID, plan.ReferenceAssetIDs)
	if err != nil {
		return err
	}
	defer sources.clear()
	prepared, err := a.prepareAutoVisionBinding(candidate.UserID, verification.ID, sources)
	if err != nil {
		return err
	}
	defer prepared.clear()
	if err = a.store.CheckAutoVisionSource(ctx, verification.ID, candidate.UserID, prepared.Source); err != nil {
		return err
	}
	if user.PauseMiningForQuickGeneration && !a.cfg.MiningGPUStartPermitEnabled {
		// Preserve the legacy lookup-only barrier path while permit mode is off.
		if workErr != nil || work.State != domain.GPUWorkHeld || work.LeaseToken == "" {
			return errAutoVisionPending
		}
		intent, intentErr := a.store.AutoVisionBarrierIntent(ctx, candidate.UserID, verification.ID, workID, work.LeaseToken, prepared.Source)
		if intentErr != nil {
			return errAutoVisionPending
		}
		if err = a.recordAutoVisionMiningEvidence(ctx, candidate.UserID, verification.ID, workID, work.LeaseToken, prepared.Source, intent.Evidence.InitialSession, intent.Evidence.InitialRevision); err != nil {
			return errAutoVisionPending
		}
		return errAutoVisionPending
	}
	metadata, err := client.EncryptAutoVerificationMetadata(prepared.Request, candidate.UserID, verification.ID)
	if err != nil {
		return err
	}
	defer clear(metadata)
	token := newRequestID()
	if workErr == nil && work.State == domain.GPUWorkHeld {
		token = work.LeaseToken
	}
	if user.PauseMiningForQuickGeneration {
		if workErr != nil || work.State == domain.GPUWorkWaiting {
			work, err = a.prepareAutoVisionWaitingStop(ctx, &user, verification.ID, workID, verification.CreatedAt, prepared.Source)
			if err != nil {
				return err
			}
			if err = a.advanceAutoVisionWaitingStop(ctx, candidate.UserID, verification.ID, workID, prepared.Source); err != nil {
				return errAutoVisionPending
			}
		}
		work, err = a.acquireStoppedAutoVision(ctx, &user, verification.ID, work, token, prepared.Source)
	} else {
		work, err = a.gpuCoordinator.admitAutoVision(ctx, verification.ID, workID, token, &user, verification.CreatedAt)
	}
	if err != nil {
		return err
	}
	heartbeat, stop := a.gpuCoordinator.maintain(ctx, work)
	defer stop()
	_, err = client.SubmitAutoVerification(heartbeat, work, prepared.Request, verification.ID, candidate.UserID, verification.Revision, metadata, prepared.MetadataCipher, prepared.Source)
	if err != nil {
		return errAutoVisionPending
	}
	return errAutoVisionPending
}
