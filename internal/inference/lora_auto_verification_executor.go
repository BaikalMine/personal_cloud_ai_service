package inference

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"ai-access-gateway/internal/domain"
)

// RunOneAutoVerification is deliberately not called by Run or any scheduler.
// It accepts only an owned, journaled executor and a specific durable work ID.
func (w *Worker) RunOneAutoVerification(ctx context.Context, id string) (bool, error) {
	if w.owned == nil || w.journal == nil {
		return false, errors.New("automatic verification requires an owned durable executor")
	}
	if !w.runMu.TryLock() {
		return false, nil
	}
	defer w.runMu.Unlock()
	if err := w.prepareExecution(ctx); err != nil {
		return false, err
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return false, err
	}
	job, verificationID, userID, err := w.store.ClaimOwnedAutoVerification(ctx, id, hex.EncodeToString(token[:]), w.owned.executor)
	if err != nil {
		return false, err
	}
	if job.Settled() {
		return true, nil
	}
	return w.runClaimedJob(ctx, job, func(ctx context.Context, job domain.GPUInference) (int, []byte, string) {
		if w.validateAutoVerificationClaim(ctx, job, userID, verificationID) != nil {
			return 0, nil, "request_not_dispatched"
		}
		return w.executeAutoVerificationCancellable(ctx, job, userID, verificationID)
	})
}

func (w *Worker) validateAutoVerificationClaim(ctx context.Context, job domain.GPUInference, userID, verificationID int64) error {
	client := NewClient(w.store, w.cipher)
	binding, err := w.store.AutoVerificationInference(ctx, userID, verificationID)
	if err != nil || binding.WorkID != job.ID {
		return errors.New("automatic verification source unavailable")
	}
	cancelled, err := w.store.GPUInferenceCancellation(ctx, job.ID, job.RunToken)
	if err != nil || cancelled {
		return errors.New("automatic verification cancelled")
	}
	metadata, err := client.decodeAutoVerificationMetadata(binding.MetadataCipher, userID, verificationID)
	if err != nil || metadata.BodySHA256 != job.RequestHash {
		return errors.New("invalid assessment metadata")
	}
	if err = client.validateAutoVisionReceipt(binding.ReceiptCipher, userID, verificationID, job.RequestHash, metadata.Request.Model, binding.Source); err != nil {
		return err
	}
	plain, err := w.cipher.DecryptBytesWithAAD(job.RequestCipher, requestAAD(job.ID))
	if err != nil {
		return errors.New("invalid assessment request")
	}
	defer clear(plain)
	sum := sha256.Sum256(plain)
	if hex.EncodeToString(sum[:]) != job.RequestHash {
		return errors.New("invalid assessment request")
	}
	live, err := w.store.AutoVisionExecutionLeaseLive(ctx, job.ID, job.LeaseToken, job.RunToken)
	if err != nil || !live { return errors.New("automatic verification lease unavailable") }
	return nil
}

func (w *Worker) executeAutoVerificationCancellable(ctx context.Context, job domain.GPUInference, userID, verificationID int64) (int, []byte, string) {
	if w.validateAutoVerificationClaim(ctx, job, userID, verificationID) != nil {
		return 0, nil, "request_not_dispatched"
	}
	execution, cancelExecution := context.WithCancel(ctx)
	defer cancelExecution()
	watch, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(executionCancellationInterval)
		defer ticker.Stop()
		for {
			select {
			case <-watch.Done():
				return
			case <-ticker.C:
				probe, cancel := context.WithTimeout(watch, time.Second)
				binding, err := w.store.AutoVerificationInference(probe, userID, verificationID)
				if err == nil {
					client := NewClient(w.store, w.cipher)
					metadata, metadataErr := client.decodeAutoVerificationMetadata(binding.MetadataCipher, userID, verificationID)
					if metadataErr != nil || binding.WorkID != job.ID || metadata.BodySHA256 != job.RequestHash {
						err = errors.New("invalid assessment binding")
					} else {
						err = client.validateAutoVisionReceipt(binding.ReceiptCipher, userID, verificationID, job.RequestHash, metadata.Request.Model, binding.Source)
					}
				}
				cancelled, cancelErr := w.store.GPUInferenceCancellation(probe, job.ID, job.RunToken)
				live, leaseErr := w.store.AutoVisionExecutionLeaseLive(probe, job.ID, job.LeaseToken, job.RunToken)
				cancel()
				if err != nil || cancelErr != nil || cancelled || leaseErr != nil || !live {
					cancelExecution()
					return
				}
			}
		}
	}()
	defer func() { stop(); <-done }()
	return w.execute(execution, job)
}
