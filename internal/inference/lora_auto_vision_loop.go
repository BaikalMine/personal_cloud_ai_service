package inference

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"ai-access-gateway/internal/store"
)

// RunAutoVisionLoop is separately opt-in and requires an owned executor.
// It shares the owned executor's run mutex with ordinary requests and never
// changes an already claimed request back to queued.
func (w *Worker) RunAutoVisionLoop(ctx context.Context) error {
	if w == nil || w.store == nil || w.owned == nil || w.journal == nil { return errors.New("automatic vision requires an owned durable executor") }
	if !w.autoVisionRunning.CompareAndSwap(false, true) { return errors.New("automatic vision loop already running") }
	defer w.autoVisionRunning.Store(false)
	for {
		if err := ctx.Err(); err != nil { return err }
		id, err := w.store.NextAutoVisionInference(ctx)
		if err != nil && !errors.Is(err, sql.ErrNoRows) { return err }
		if err == nil {
			worked, runErr := w.RunOneAutoVerification(ctx, id)
			if runErr != nil && !errors.Is(runErr, store.ErrGPUWorkConflict) { return runErr }
			if worked { continue }
		}
		select { case <-ctx.Done(): return ctx.Err(); case <-time.After(time.Second): }
	}
}
