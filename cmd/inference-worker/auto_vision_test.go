package main

import (
	"context"
	"testing"
	"time"
)

func TestAutoVisionExecutorOptIn(t *testing.T) {
	for _, tc := range []struct{ mode, raw string; enabled, invalid bool }{
		{"direct", "", false, false}, {"windows-owned", "false", false, false}, {"windows-owned", "true", true, false}, {"direct", "true", false, true}, {"windows-owned", "invalid", false, true},
	} {
		got, err := autoVisionExecutorEnabled(tc.mode, func(string) string { return tc.raw })
		if got != tc.enabled || (err != nil) != tc.invalid { t.Fatalf("mode=%q raw=%q enabled=%v error=%v", tc.mode, tc.raw, got, err) }
	}
}

func TestAutoVisionExecutorStartIsExplicit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background()); defer cancel()
	called := make(chan struct{}, 1)
	run := func(ctx context.Context) error { called <- struct{}{}; <-ctx.Done(); return ctx.Err() }
	disabled := startAutoVisionExecutor(ctx, false, run)
	<-disabled
	select { case <-called: t.Fatal("disabled loop started"); case <-time.After(30*time.Millisecond): }
	done := startAutoVisionExecutor(ctx, true, run)
	select { case <-called: case <-time.After(time.Second): t.Fatal("enabled loop did not start") }
	cancel()
	select { case <-done: case <-time.After(time.Second): t.Fatal("enabled loop did not stop") }
}
