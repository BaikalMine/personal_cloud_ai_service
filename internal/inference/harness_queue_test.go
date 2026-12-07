package inference

import (
	"context"
	"errors"
	"testing"
	"time"
)

func queueFixture(t *testing.T) (*OllamaAPI, *harnessTaskPool) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	p := &harnessTaskPool{ctx: ctx, cancel: cancel, calls: make(chan struct{}, 1), done: make(chan struct{}), refs: map[string]harnessTaskRef{
		"parent": {"parent", time.Now().Add(time.Hour)},
		"child":  {"child", time.Now().Add(time.Hour)},
	}}
	return &OllamaAPI{taskPool: p}, p
}

func waitQueue(t *testing.T, a *OllamaAPI, p *harnessTaskPool, count int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		a.tasksMu.Lock()
		n := p.waiting
		a.tasksMu.Unlock()
		if n == count {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("queue did not reach expected size")
}

func queueResult(t *testing.T, result <-chan error) error {
	t.Helper()
	select {
	case err := <-result:
		return err
	case <-time.After(3 * time.Second):
		t.Fatal("queued call did not settle")
		return nil
	}
}

func TestHarnessQueueWaitsWithoutBusy(t *testing.T) {
	a, p := queueFixture(t)
	if _, err := a.acquireHarnessCall(context.Background(), "parent"); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := a.acquireHarnessCall(context.Background(), "child")
		result <- err
	}()
	waitQueue(t, a, p, 1)
	select {
	case err := <-result:
		t.Fatalf("child did not wait: %v", err)
	default:
	}
	// Lifecycle heartbeats can take tasksMu while a stream is queued.
	a.tasksMu.Lock()
	p.refs["child"] = harnessTaskRef{"child", time.Now().Add(time.Hour)}
	a.tasksMu.Unlock()
	<-p.calls
	if err := queueResult(t, result); err != nil {
		t.Fatal(err)
	}
	<-p.calls
	waitQueue(t, a, p, 0)
}

func TestHarnessQueueCancelledWaiterDoesNotStealSlot(t *testing.T) {
	a, p := queueFixture(t)
	p.calls <- struct{}{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := a.acquireHarnessCall(ctx, "child")
		result <- err
	}()
	waitQueue(t, a, p, 1)
	cancel()
	if err := queueResult(t, result); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
	if len(p.calls) != 1 {
		t.Fatal("cancelled waiter released active call")
	}
	<-p.calls
	if _, err := a.acquireHarnessCall(context.Background(), "parent"); err != nil {
		t.Fatal(err)
	}
	<-p.calls
}

func TestHarnessQueueRevalidatesAdmission(t *testing.T) {
	for _, mutation := range []string{"expiry", "ended", "closed", "replaced"} {
		t.Run(mutation, func(t *testing.T) {
			a, p := queueFixture(t)
			p.calls <- struct{}{}
			result := make(chan error, 1)
			go func() {
				_, err := a.acquireHarnessCall(context.Background(), "child")
				result <- err
			}()
			waitQueue(t, a, p, 1)
			a.tasksMu.Lock()
			switch mutation {
			case "expiry":
				p.refs["child"] = harnessTaskRef{"child", time.Now().Add(-time.Second)}
			case "ended":
				delete(p.refs, "child")
			case "closed":
				p.closing = true
				p.cancel()
			case "replaced":
				a.taskPool = nil
			}
			a.tasksMu.Unlock()
			if mutation == "closed" {
				if err := queueResult(t, result); err == nil {
					t.Fatal("closed pool admitted queued call")
				}
				<-p.calls
			} else {
				<-p.calls
				if err := queueResult(t, result); err == nil {
					t.Fatal("stale admission dispatched")
				}
			}
			if len(p.calls) != 0 {
				t.Fatal("stale call leaked slot")
			}
		})
	}
}

func TestHarnessQueueBoundsAndIdentity(t *testing.T) {
	a, p := queueFixture(t)
	if _, err := a.acquireHarnessCall(context.Background(), "unknown"); err == nil {
		t.Fatal("unknown session admitted")
	}
	p.waiting = 64
	if _, err := a.acquireHarnessCall(context.Background(), "parent"); !errors.Is(err, errOllamaAdmissionBusy) {
		t.Fatalf("queue not bounded: %v", err)
	}
	p.waiting = 0
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := a.acquireHarnessCall(ctx, "parent"); err == nil || len(p.calls) != 0 {
		t.Fatal("pre-cancelled call dispatched or leaked slot")
	}
}
