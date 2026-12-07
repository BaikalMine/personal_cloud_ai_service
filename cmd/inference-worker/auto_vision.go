package main

import (
	"context"
	"errors"
	"log"
	"time"
)

// startAutoVisionExecutor is called only after owned-runtime and schema checks.
func startAutoVisionExecutor(ctx context.Context, enabled bool, run func(context.Context) error) <-chan struct{} {
	done := make(chan struct{})
	if !enabled { close(done); return done }
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			err := run(ctx)
			if err != nil && !errors.Is(err, context.Canceled) {
				log.Print("automatic vision executor recovery/storage error; retrying without resubmitting running requests")
			}
			select { case <-ctx.Done(): case <-time.After(5*time.Second): }
		}
	}()
	return done
}
