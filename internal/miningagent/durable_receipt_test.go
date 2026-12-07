package miningagent

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"ai-access-gateway/internal/mining"
)

type durableStopController struct {
	fakeController
	calls atomic.Int32
	fail  bool
}

func (c *durableStopController) Stop(context.Context, mining.Request) (mining.State, error) {
	c.calls.Add(1)
	if c.fail {
		return mining.State{}, errors.New("synthetic unknown")
	}
	return mining.State{Available: true, Running: false}, nil
}

func TestDurableStopLostResponseSynthetic(t *testing.T) {
	controller := &durableStopController{}
	agent, err := NewFencedServer(fenceTestToken, controller)
	if err != nil {
		t.Fatal(err)
	}
	if err = agent.EnableDurableReceipts(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer agent.CloseDurableReceipts()
	handler := agent.Handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v3/stop" {
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, r)
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = conn.Close()
			}
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	endpoint, _ := url.Parse(server.URL)
	client := mining.NewClient(endpoint, fenceTestToken)
	session, err := client.DurableCommandSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	command := mining.FencedCommand{Session: session.Session, Revision: 9, Action: "stop", Miner: mining.Request{ScriptPath: `C:\synthetic\miner.bat`, ProcessName: "synthetic.exe"}}
	if _, err = client.SendDurableStop(context.Background(), command); !errors.Is(err, mining.ErrCommandReceiptUnknown) {
		t.Fatalf("lost response=%v", err)
	}
	receipt, err := client.LookupDurableStop(context.Background(), command)
	if err != nil || receipt.State != "stopped" || controller.calls.Load() != 1 {
		t.Fatalf("recovered=%+v calls=%d err=%v", receipt, controller.calls.Load(), err)
	}
}

func TestDurableStopDisabledSynthetic(t *testing.T) {
	controller := &durableStopController{}
	agent, err := NewFencedServer(fenceTestToken, controller)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(agent.Handler())
	defer server.Close()
	endpoint, _ := url.Parse(server.URL)
	client := mining.NewClient(endpoint, fenceTestToken)
	session, err := client.DurableCommandSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	command := mining.FencedCommand{Session: session.Session, Revision: 1, Action: "stop", Miner: mining.Request{ScriptPath: `C:\synthetic\miner.bat`, ProcessName: "synthetic.exe"}}
	if _, err := client.SendDurableStop(context.Background(), command); !errors.Is(err, mining.ErrCommandReceiptUnknown) || controller.calls.Load() != 0 {
		t.Fatalf("disabled=%v calls=%d", err, controller.calls.Load())
	}
}

func TestDurableStopReceiptsSynthetic(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "confirmed", true: "unknown"}[fail], func(t *testing.T) {
			dir := t.TempDir()
			controller := &durableStopController{fail: fail}
			agent, err := NewFencedServer(fenceTestToken, controller)
			if err != nil {
				t.Fatal(err)
			}
			if err = agent.EnableDurableReceipts(dir); err != nil {
				t.Fatal(err)
			}
			other, _ := NewFencedServer(fenceTestToken, &durableStopController{})
			if err = other.EnableDurableReceipts(dir); err == nil {
				other.CloseDurableReceipts()
				t.Fatal("journal accepted a second owner")
			}
			server := httptest.NewServer(agent.Handler())
			endpoint, _ := url.Parse(server.URL)
			client := mining.NewClient(endpoint, fenceTestToken)
			session, err := client.DurableCommandSession(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			command := mining.FencedCommand{Session: session.Session, Revision: 7, Action: "stop", Miner: mining.Request{ScriptPath: `C:\synthetic\miner.bat`, ProcessName: "synthetic.exe"}}
			if _, err = client.LookupDurableStop(context.Background(), command); !errors.Is(err, mining.ErrCommandReceiptUnknown) {
				t.Fatalf("missing receipt=%v", err)
			}
			var wg sync.WaitGroup
			results := make(chan error, 2)
			for i := 0; i < 2; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					_, err := client.SendDurableStop(context.Background(), command)
					results <- err
				}()
			}
			wg.Wait()
			close(results)
			for err := range results {
				if fail && !errors.Is(err, mining.ErrCommandReceiptUnknown) || !fail && err != nil {
					t.Fatalf("result=%v", err)
				}
			}
			if controller.calls.Load() != 1 {
				t.Fatalf("stop calls=%d", controller.calls.Load())
			}
			changed := command
			changed.Miner.ScriptPath = `C:\synthetic\other.bat`
			if _, err = client.LookupDurableStop(context.Background(), changed); !errors.Is(err, mining.ErrCommandReceiptUnknown) {
				t.Fatalf("identity changed=%v", err)
			}
			if _, err = client.SendDurableStop(context.Background(), changed); !errors.Is(err, mining.ErrCommandReceiptUnknown) {
				t.Fatalf("replay changed=%v", err)
			}
			server.Close()
			if err = agent.CloseDurableReceipts(); err != nil {
				t.Fatal(err)
			}
			restartedController := &durableStopController{}
			restarted, _ := NewFencedServer(fenceTestToken, restartedController)
			if err = restarted.EnableDurableReceipts(dir); err != nil {
				t.Fatal(err)
			}
			defer restarted.CloseDurableReceipts()
			newServer := httptest.NewServer(restarted.Handler())
			defer newServer.Close()
			newURL, _ := url.Parse(newServer.URL)
			after := mining.NewClient(newURL, fenceTestToken)
			receipt, err := after.LookupDurableStop(context.Background(), command)
			if fail && !errors.Is(err, mining.ErrCommandReceiptUnknown) || !fail && (err != nil || receipt.State != "stopped") {
				t.Fatalf("restart receipt=%+v err=%v", receipt, err)
			}
			if _, err := after.SendDurableStop(context.Background(), command); !errors.Is(err, mining.ErrCommandReceiptUnknown) || restartedController.calls.Load() != 0 {
				t.Fatalf("old session replay=%v calls=%d", err, restartedController.calls.Load())
			}
			if fail {
				newSession, err := after.DurableCommandSession(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				newCommand := command
				newCommand.Session = newSession.Session
				newCommand.Revision++
				if _, err := after.SendDurableStop(context.Background(), newCommand); !errors.Is(err, mining.ErrCommandReceiptUnknown) || restartedController.calls.Load() != 0 {
					t.Fatalf("unknown allowed new stop=%v calls=%d", err, restartedController.calls.Load())
				}
			}
			if !fail {
				if err := os.WriteFile(filepath.Join(dir, stopReceiptName(command.Session, command.Revision)), []byte(`{"receipt":{},"mac":"forged"}`), 0600); err != nil {
					t.Fatal(err)
				}
				if _, err := after.LookupDurableStop(context.Background(), command); !errors.Is(err, mining.ErrCommandReceiptUnknown) {
					t.Fatalf("forged receipt=%v", err)
				}
				newSession, err := after.DurableCommandSession(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				newCommand := command
				newCommand.Session = newSession.Session
				newCommand.Revision++
				if _, err := after.SendDurableStop(context.Background(), newCommand); !errors.Is(err, mining.ErrCommandReceiptUnknown) || restartedController.calls.Load() != 0 {
					t.Fatalf("corrupt journal allowed stop=%v calls=%d", err, restartedController.calls.Load())
				}
			}
		})
	}
}
