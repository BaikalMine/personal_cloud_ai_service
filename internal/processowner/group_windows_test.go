//go:build windows

package processowner

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestQueryDeniedProcessHelper(t *testing.T) {
	path := os.Getenv("PROCESSOWNER_QUERY_DENIED_FIXTURE")
	if path == "" {
		t.Skip("subprocess fixture")
	}
	sd, err := windows.SecurityDescriptorFromString("D:(D;;0x1000;;;WD)(A;;GA;;;WD)")
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err = windows.SetSecurityInfo(windows.CurrentProcess(), windows.SE_KERNEL_OBJECT,
		windows.DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("ready"), 0600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Second)
}

func TestStopDoesNotRequireProcessQueryRights(t *testing.T) {
	directory := t.TempDir()
	group, err := Open(filepath.Join(directory, "owner.lock"), "TestQueryDenied")
	if err != nil {
		t.Fatal(err)
	}
	defer group.Close()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ready := filepath.Join(directory, "ready")
	command := exec.Command(executable, "-test.run=^TestQueryDeniedProcessHelper$")
	command.Env = append(os.Environ(), "PROCESSOWNER_QUERY_DENIED_FIXTURE="+ready)
	process, err := group.Start(context.Background(), command, false)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- process.Wait() }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fixture did not become ready")
		}
		time.Sleep(20 * time.Millisecond)
	}
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(process.PID))
	if err == nil {
		windows.CloseHandle(handle)
		t.Fatal("fixture did not deny the previous stop access mask")
	}
	if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := group.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if active, err := group.Active(); err != nil || active != 0 {
		t.Fatal("owned process stop not confirmed", active, err)
	}
}
