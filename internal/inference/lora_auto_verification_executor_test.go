package inference

import (
	"context"
	"testing"
)

func TestAutoVerificationExecutorRequiresOwnedJournal(t *testing.T) {
	w := &Worker{}
	worked, err := w.RunOneAutoVerification(context.Background(), "synthetic-work")
	if err == nil || worked {
		t.Fatal("unowned executor accepted")
	}
}

func TestAutoVisionLoopRequiresOwnedJournal(t *testing.T) {
	w := &Worker{}
	if err := w.RunAutoVisionLoop(context.Background()); err == nil {
		t.Fatal("unowned executor loop accepted")
	}
}
