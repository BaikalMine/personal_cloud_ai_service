package miningagent

import (
	"context"
	"errors"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ai-access-gateway/internal/mining"
)

func durablePermitTestCommand(cmd permitStartCommand) mining.DurableGPUStartCommand {
	return mining.DurableGPUStartCommand{Session: cmd.Session, Revision: cmd.Revision, Miner: cmd.Miner, Permit: mining.GPUStartPermit{ID: cmd.Permit.ID, InstanceID: cmd.Permit.InstanceID, Token: cmd.Permit.Token, CommandSHA256: cmd.Permit.CommandSHA256}}
}

func TestDurableGPUStartReceiptReplayAndRestart(t *testing.T) {
	s, c, _, cmd := permitFixture(t)
	dir := t.TempDir()
	if err := s.EnableDurableReceipts(dir); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(s.Handler())
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := mining.NewClient(base, fenceTestToken)
	capability, err := client.GPUStartCapability(context.Background())
	if err != nil || !capability.DurableStartReceipts {
		t.Fatalf("capability=%+v err=%v", capability, err)
	}
	command := durablePermitTestCommand(cmd)
	receipt, err := client.SendDurableGPUStart(context.Background(), command)
	if err != nil || receipt.State != "started" || c.starts.Load() != 1 {
		t.Fatalf("receipt=%+v starts=%d err=%v", receipt, c.starts.Load(), err)
	}
	journal, err := os.ReadFile(filepath.Join(dir, stopReceiptName(command.Session, command.Revision)))
	if err != nil || strings.Contains(string(journal), command.Permit.Token) {
		t.Fatal("receipt exposed permit token", err)
	}
	if _, err = client.SendDurableGPUStart(context.Background(), command); err != nil || c.starts.Load() != 1 {
		t.Fatalf("replay starts=%d err=%v", c.starts.Load(), err)
	}
	changed := command
	changed.Permit.Token = strings.Repeat("c", 64)
	if _, err = client.SendDurableGPUStart(context.Background(), changed); err == nil || c.starts.Load() != 1 {
		t.Fatal("changed identity accepted")
	}
	server.Close()
	if err = s.CloseDurableReceipts(); err != nil {
		t.Fatal(err)
	}
	restarted, err := NewFencedServer(fenceTestToken, c)
	if err != nil {
		t.Fatal(err)
	}
	if err = restarted.EnableDurableReceipts(dir); err != nil {
		t.Fatal(err)
	}
	defer restarted.CloseDurableReceipts()
	restartedServer := httptest.NewServer(restarted.Handler())
	defer restartedServer.Close()
	base, err = url.Parse(restartedServer.URL)
	if err != nil {
		t.Fatal(err)
	}
	client = mining.NewClient(base, fenceTestToken)
	if got, err := client.LookupDurableGPUStart(context.Background(), command); err != nil || got.State != "started" {
		t.Fatalf("lookup=%+v err=%v", got, err)
	}
	digest, err := mining.DurableGPUStartDigest(command)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := client.LookupDurableGPUStartReceipt(context.Background(), command.Session, command.Revision, digest); err != nil || got.State != "started" {
		t.Fatalf("tokenless lookup=%+v err=%v", got, err)
	}
	if _, err := client.LookupDurableGPUStartReceipt(context.Background(), command.Session, command.Revision, strings.Repeat("f", 64)); !errors.Is(err, mining.ErrCommandReceiptUnknown) {
		t.Fatalf("foreign digest=%v", err)
	}
	if _, err = client.SendDurableGPUStart(context.Background(), command); err == nil || c.starts.Load() != 1 {
		t.Fatal("old session started again")
	}
}

func TestDurableGPUStartUnknownFailsClosed(t *testing.T) {
	s, c, claimer, cmd := permitFixture(t)
	claimer.err = errors.New("synthetic claim unavailable")
	dir := t.TempDir()
	if err := s.EnableDurableReceipts(dir); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(s.Handler())
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := mining.NewClient(base, fenceTestToken)
	command := durablePermitTestCommand(cmd)
	if _, err = client.SendDurableGPUStart(context.Background(), command); !errors.Is(err, mining.ErrCommandReceiptUnknown) {
		t.Fatalf("send=%v", err)
	}
	if _, err = client.LookupDurableGPUStart(context.Background(), command); !errors.Is(err, mining.ErrCommandReceiptUnknown) {
		t.Fatalf("lookup=%v", err)
	}
	if _, err = client.SendDurableGPUStart(context.Background(), command); !errors.Is(err, mining.ErrCommandReceiptUnknown) || c.starts.Load() != 0 {
		t.Fatalf("replay=%v starts=%d", err, c.starts.Load())
	}
	server.Close()
	if err = s.CloseDurableReceipts(); err != nil {
		t.Fatal(err)
	}
	restarted, err := NewFencedServer(fenceTestToken, c)
	if err != nil {
		t.Fatal(err)
	}
	if err = restarted.EnableDurableReceipts(dir); err != nil {
		t.Fatal(err)
	}
	defer restarted.CloseDurableReceipts()
	server = httptest.NewServer(restarted.Handler())
	defer server.Close()
	base, err = url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client = mining.NewClient(base, fenceTestToken)
	if _, err = client.LookupDurableGPUStart(context.Background(), command); !errors.Is(err, mining.ErrCommandReceiptUnknown) {
		t.Fatalf("restart lookup=%v", err)
	}
}
