//go:build windows

package updateagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const runtimeFixtureFlag = "--gateway-runtime-fixture"

type nativeRuntimeSnapshot struct {
	Process          comfyProcess
	Args             []string
	Directory        string
	Sentinel         string
	LargeEnvironment int
	Unbuffered       string
	FaultHandler     string
	Encoding         string
	ConsoleOutput    bool
}

func TestMain(m *testing.M) {
	if strings.EqualFold(filepath.Base(os.Args[0]), "python.exe") {
		// A copied helper must never fall through into the package test suite.
		if len(os.Args) < 4 || filepath.Base(os.Args[1]) != "main.py" || os.Args[2] != runtimeFixtureFlag {
			os.Exit(9)
		}
		os.Exit(runNativeRuntimeFixture())
	}
	os.Exit(m.Run())
}

func runNativeRuntimeFixture() int {
	fmt.Println("runtime fixture started")
	dir := filepath.Dir(os.Args[1])
	if os.Args[3] == "probe" {
		return 0
	}
	if os.Args[3] == "job-launcher" {
		job, err := windows.CreateJobObject(nil, nil)
		if err != nil {
			return 20
		}
		defer windows.CloseHandle(job)
		var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
		if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
			return 21
		}
		if err = windows.AssignProcessToJobObject(job, windows.CurrentProcess()); err != nil {
			return 22
		}
		probe := exec.Command(os.Args[0], os.Args[1], runtimeFixtureFlag, "probe")
		probe.SysProcAttr = &syscall.SysProcAttr{CreationFlags: runtimeNoWindow | windows.CREATE_BREAKAWAY_FROM_JOB, HideWindow: true}
		if err = probe.Run(); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return 23
		}
		if os.WriteFile(filepath.Join(dir, "breakaway-denied"), []byte("confirmed"), 0600) != nil {
			return 24
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		target := ComfyTarget{WorkingDirectory: dir, PythonExecutable: os.Args[0], LaunchArguments: []string{os.Args[1], runtimeFixtureFlag, "record"}}
		if err = (nativeComfyRuntimeBackend{}).Start(ctx, target, dir, func(comfyProcess, uint32) {}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 25
		}
		return 0
	}
	if os.Args[3] == "crash" {
		time.Sleep(2 * time.Second)
		return 7
	}
	if os.Args[3] == "record" {
		fmt.Fprintln(os.Stderr, "runtime fixture stderr")
		var created, end, kernel, user windows.Filetime
		if windows.GetProcessTimes(windows.CurrentProcess(), &created, &end, &kernel, &user) != nil {
			return 10
		}
		cwd, err := os.Getwd()
		if err != nil {
			return 10
		}
		snapshot := nativeRuntimeSnapshot{Process: comfyProcess{PID: os.Getpid(), Created: uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime)}, Args: os.Args[4:], Directory: cwd, Sentinel: os.Getenv("GATEWAY_RUNTIME_SENTINEL"), LargeEnvironment: len(os.Getenv("GATEWAY_RUNTIME_LARGE")), Unbuffered: os.Getenv("PYTHONUNBUFFERED"), FaultHandler: os.Getenv("PYTHONFAULTHANDLER"), Encoding: os.Getenv("PYTHONIOENCODING")}
		var mode uint32
		stdout, _ := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE)
		stderr, _ := windows.GetStdHandle(windows.STD_ERROR_HANDLE)
		snapshot.ConsoleOutput = windows.GetConsoleMode(stdout, &mode) == nil && windows.GetConsoleMode(stderr, &mode) == nil
		file, err := os.OpenFile(filepath.Join(dir, "fixture-launches"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return 11
		}
		_, err = fmt.Fprintln(file, os.Getpid())
		file.Close()
		if err != nil {
			return 11
		}
		data, _ := json.Marshal(snapshot)
		if os.WriteFile(filepath.Join(dir, "fixture.json"), data, 0600) != nil {
			return 11
		}
		deadline := time.Now().Add(45 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(filepath.Join(dir, "release")); err == nil {
				fmt.Println("runtime fixture late stdout")
				fmt.Fprintln(os.Stderr, "runtime fixture late stderr")
				return 7
			}
			time.Sleep(20 * time.Millisecond)
		}
		return 12
	}
	if os.Args[3] == "parent" || os.Args[3] == "grandparent" {
		mode := "child"
		if os.Args[3] == "grandparent" {
			mode = "parent"
		}
		child := exec.Command(os.Args[0], os.Args[1], runtimeFixtureFlag, mode)
		if child.Start() != nil {
			return 8
		}
		_ = os.WriteFile(filepath.Join(filepath.Dir(os.Args[1]), "child.pid"), []byte(strconv.Itoa(child.Process.Pid)), 0600)
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("child-%d.pid", os.Getpid())), []byte(strconv.Itoa(child.Process.Pid)), 0600)
	}
	time.Sleep(45 * time.Second)
	return 0
}

func nativeRuntimeFixture(t *testing.T, mode string) ComfyTarget {
	t.Helper()
	dir := t.TempDir()
	source, err := os.Open(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	python := filepath.Join(dir, "python.exe")
	target, err := os.Create(python)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(target, source)
	target.Close()
	if err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(dir, "main.py")
	if err := os.WriteFile(main, nil, 0600); err != nil {
		t.Fatal(err)
	}
	return ComfyTarget{WorkingDirectory: dir, PythonExecutable: python, LaunchArguments: []string{main, runtimeFixtureFlag, mode}}
}

func TestNativeComfyRuntimeIdentityTreeAndExit(t *testing.T) {
	target := nativeRuntimeFixture(t, "parent")
	b := nativeComfyRuntimeBackend{}
	exited := make(chan uint32, 2)
	if err := b.Start(context.Background(), target, target.WorkingDirectory, func(_ comfyProcess, code uint32) { exited <- code }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		values, _ := b.Inspect(context.Background(), target)
		for _, p := range values {
			_ = b.Stop(context.Background(), target, p)
		}
	})
	var processes []comfyProcess
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		var err error
		processes, err = b.Inspect(context.Background(), target)
		if err == nil && len(processes) == 2 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(processes) != 2 {
		t.Fatalf("expected parent and child, got %v", processes)
	}
	childData, err := os.ReadFile(filepath.Join(target.WorkingDirectory, "child.pid"))
	if err != nil {
		t.Fatal(err)
	}
	childID, _ := strconv.Atoi(string(childData))
	var parent, child comfyProcess
	for _, process := range processes {
		if process.PID == childID {
			child = process
		} else {
			parent = process
		}
	}
	t.Cleanup(func() { _ = b.Stop(context.Background(), target, parent) })
	stale := parent
	stale.Created++
	if b.Stop(context.Background(), target, stale) == nil {
		t.Fatal("stale identity accepted")
	}
	watch := make(chan uint32, 1)
	if err := b.Watch(parent, func(code uint32) { watch <- code }); err != nil {
		t.Fatal(err)
	}
	if err := b.Stop(context.Background(), target, parent); err != nil {
		t.Fatal(err)
	}
	select {
	case <-watch:
	case <-time.After(5 * time.Second):
		t.Fatal("exit observation missing")
	}
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("managed exit missing")
	}
	if h, err := runtimeProcessHandle(child, 0); err == nil {
		// A lingering handle can keep the terminated process object alive; inspect
		// its exit state rather than treating a valid handle as a running child.
		defer windows.CloseHandle(h)
		state, err := windows.WaitForSingleObject(h, 3000)
		if err != nil || state != windows.WAIT_OBJECT_0 {
			t.Fatal("child still running", err)
		}
	}
}

func TestNativeComfyRuntimeCapturesCrash(t *testing.T) {
	target := nativeRuntimeFixture(t, "crash")
	exited := make(chan uint32, 1)
	b := nativeComfyRuntimeBackend{}
	if err := b.startHeadless(context.Background(), target, target.WorkingDirectory, func(_ comfyProcess, code uint32) { exited <- code }); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-exited:
		if code != 7 {
			t.Fatalf("exit code %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("crash missing")
	}
	data, err := os.ReadFile(filepath.Join(target.WorkingDirectory, "console.log"))
	if err != nil || !strings.Contains(string(data), "runtime fixture started") {
		t.Fatal("console capture missing", err)
	}
}

func nativeRuntimeReadSnapshot(t *testing.T, target ComfyTarget) nativeRuntimeSnapshot {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(filepath.Join(target.WorkingDirectory, "fixture.json"))
		var snapshot nativeRuntimeSnapshot
		if err == nil && json.Unmarshal(data, &snapshot) == nil {
			return snapshot
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("standalone fixture snapshot unavailable")
	return nativeRuntimeSnapshot{}
}

func nativeRuntimeCleanup(t *testing.T, target ComfyTarget) {
	t.Helper()
	t.Cleanup(func() {
		// Only this test's copied executable/main.py identity can be stopped.
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		processes, err := (nativeComfyRuntimeBackend{}).Inspect(ctx, target)
		if err != nil {
			t.Errorf("fixture cleanup inspection: %v", err)
			return
		}
		for _, p := range processes {
			_ = (nativeComfyRuntimeBackend{}).Stop(ctx, target, p)
		}
	})
}

func nativeRuntimeAssertSingleLaunch(t *testing.T, target ComfyTarget) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(target.WorkingDirectory, "fixture-launches"))
	if err != nil || len(strings.Fields(string(data))) != 1 {
		t.Fatalf("expected exactly one fixture launch: %q, %v", data, err)
	}
}

func TestNativeComfyRuntimeWMIEnvironmentArgumentsAndExit(t *testing.T) {
	target := nativeRuntimeFixture(t, "record")
	longDirectory := filepath.Join(target.WorkingDirectory, strings.TrimSpace(strings.Repeat("long path ", 4)))
	if err := os.Mkdir(longDirectory, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"python.exe", "main.py"} {
		if err := os.Rename(filepath.Join(target.WorkingDirectory, name), filepath.Join(longDirectory, name)); err != nil {
			t.Fatal(err)
		}
	}
	target.WorkingDirectory = longDirectory
	target.PythonExecutable = filepath.Join(longDirectory, "python.exe")
	target.LaunchArguments[0] = filepath.Join(longDirectory, "main.py")
	nativeRuntimeCleanup(t, target)
	t.Setenv("GATEWAY_RUNTIME_FIXTURE", "")
	t.Setenv("GATEWAY_RUNTIME_SENTINEL", "process-local-value")
	t.Setenv("GATEWAY_RUNTIME_LARGE", strings.Repeat("x", 20<<10))
	arguments := []string{"", "with spaces", `quote"here`, `C:\folder path\`, "\u0442\u0435\u0441\u0442", strings.Repeat("long-argument", 500)}
	target.LaunchArguments = append(target.LaunchArguments, arguments...)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	exited := make(chan uint32, 2)
	if err := (nativeComfyRuntimeBackend{}).startThroughWMI(ctx, target, target.WorkingDirectory, func(_ comfyProcess, code uint32) { exited <- code }, false); err != nil {
		t.Fatal(err)
	}
	snapshot := nativeRuntimeReadSnapshot(t, target)
	if !reflect.DeepEqual(snapshot.Args, arguments) || !strings.EqualFold(snapshot.Directory, target.WorkingDirectory) || snapshot.Sentinel != "process-local-value" || snapshot.LargeEnvironment != 20<<10 || snapshot.Unbuffered != "1" || snapshot.FaultHandler != "1" || snapshot.Encoding != "utf-8" || snapshot.ConsoleOutput {
		t.Fatal("fixture argument/environment/directory mismatch")
	}
	nativeRuntimeAssertSingleLaunch(t, target)
	settings, _ := filepath.Glob(filepath.Join(target.WorkingDirectory, "launch-*.settings.json"))
	if len(settings) != 0 {
		t.Fatal("environment settings retained after launch")
	}
	if err := os.WriteFile(filepath.Join(target.WorkingDirectory, "release"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-exited:
		if code != 7 {
			t.Fatalf("exit code %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("WMI exit callback missing")
	}
	select {
	case <-exited:
		t.Fatal("duplicate exit callback")
	default:
	}
	receipts, _ := filepath.Glob(filepath.Join(target.WorkingDirectory, "launch-*.json"))
	if len(receipts) != 1 {
		t.Fatalf("launch receipts: %d", len(receipts))
	}
	data, err := os.ReadFile(receipts[0])
	var receipt runtimeWMILaunchReceipt
	if err != nil || json.Unmarshal(data, &receipt) != nil || receipt.PID != snapshot.Process.PID || receipt.Created != strconv.FormatUint(snapshot.Process.Created, 10) {
		t.Fatal("invalid atomic identity receipt", err)
	}
	for _, item := range []struct{ name, want string }{{receipt.Stdout, "runtime fixture late stdout"}, {receipt.Stderr, "runtime fixture late stderr"}} {
		if filepath.Base(item.name) != item.name {
			t.Fatal("log metadata must be a basename")
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			data, err := os.ReadFile(filepath.Join(target.WorkingDirectory, item.name))
			if err == nil && strings.Contains(string(data), item.want) {
				break
			}
			if !time.Now().Before(deadline) {
				t.Fatal("late per-launch fixture log missing", err)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if _, err := os.Stat(receipts[0] + ".tmp"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("receipt temporary file retained", err)
	}
}

func TestNativeComfyRuntimeInteractiveLaunchOpensConsole(t *testing.T) {
	var session uint32
	if windows.ProcessIdToSessionId(uint32(os.Getpid()), &session) != nil || session == 0 {
		t.Skip("requires a Windows desktop session")
	}
	target := nativeRuntimeFixture(t, "record")
	nativeRuntimeCleanup(t, target)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	exited := make(chan uint32, 1)
	if err := (nativeComfyRuntimeBackend{}).Start(ctx, target, target.WorkingDirectory, func(_ comfyProcess, code uint32) { exited <- code }); err != nil {
		t.Fatal(err)
	}
	snapshot := nativeRuntimeReadSnapshot(t, target)
	if !snapshot.ConsoleOutput {
		t.Fatal("interactive stdout and stderr are not attached to a console")
	}
	nativeRuntimeAssertSingleLaunch(t, target)
	if err := os.WriteFile(filepath.Join(target.WorkingDirectory, "release"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-exited:
		if code != 7 {
			t.Fatalf("exit code %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("interactive exit callback missing")
	}
}

func TestNativeComfyRuntimeWMIForcedBreakawayDenied(t *testing.T) {
	target := nativeRuntimeFixture(t, "job-launcher")
	nativeRuntimeCleanup(t, target)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	launcher := exec.CommandContext(ctx, target.PythonExecutable, target.LaunchArguments...)
	launcher.Dir = target.WorkingDirectory
	launcher.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: runtimeNoWindow}
	if output, err := launcher.CombinedOutput(); err != nil {
		t.Fatalf("restricted-job launcher failed: %v; %s", err, output)
	}
	if _, err := os.Stat(filepath.Join(target.WorkingDirectory, "breakaway-denied")); err != nil {
		t.Fatal("direct ERROR_ACCESS_DENIED not proven", err)
	}
	snapshot := nativeRuntimeReadSnapshot(t, target)
	h, err := runtimeProcessHandle(snapshot.Process, 0)
	if err != nil {
		t.Fatal("WMI child did not survive restricted launcher", err)
	}
	defer windows.CloseHandle(h)
	state, err := windows.WaitForSingleObject(h, 0)
	if err != nil || state != uint32(windows.WAIT_TIMEOUT) {
		t.Fatal("WMI child exited with launcher", state, err)
	}
	var inJob uint32
	result, _, queryErr := windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob").Call(uintptr(h), 0, uintptr(unsafe.Pointer(&inJob)))
	if result == 0 || inJob != 0 {
		t.Fatal("WMI child remains job-limited", inJob, queryErr)
	}
	nativeRuntimeAssertSingleLaunch(t, target)
}

func TestNativeComfyRuntimeWMIExpiredWorkerNeverLaunches(t *testing.T) {
	target := nativeRuntimeFixture(t, "record")
	base := filepath.Join(target.WorkingDirectory, "launch-"+strings.Repeat("a", 32))
	settingsPath := base + ".settings.json"
	settings := runtimeWMISettings{Python: target.PythonExecutable, Arguments: target.LaunchArguments, Directory: target.WorkingDirectory, Environment: os.Environ(), ExpiresAt: time.Now().Add(-time.Second).UnixMilli(), Receipt: base + ".json", Stdout: base + ".stdout.log", Stderr: base + ".stderr.log"}
	if err := runtimeWriteWMISettings(settingsPath, settings); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-EncodedCommand", runtimeEncodedPowerShell(runtimeWMIWorker(settingsPath)))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: runtimeNoWindow}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("expired worker: %v; %s", err, output)
	}
	data, err := os.ReadFile(settings.Receipt)
	var receipt runtimeWMILaunchReceipt
	if err != nil || json.Unmarshal(data, &receipt) != nil || receipt.Error != "expired" || receipt.PID != 0 {
		t.Fatal("expired worker receipt", err)
	}
	for _, name := range []string{settingsPath, settings.Receipt + ".tmp", settings.Stdout, settings.Stderr, filepath.Join(target.WorkingDirectory, "fixture-launches")} {
		if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("expired worker mutated launch artifacts", filepath.Base(name), err)
		}
	}
}

func TestNativeComfyRuntimeExpiredContextPreventsLaunch(t *testing.T) {
	target := nativeRuntimeFixture(t, "record")
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	b := nativeComfyRuntimeBackend{}
	startWMI := func(ctx context.Context, target ComfyTarget, dir string, exited func(comfyProcess, uint32)) error {
		return b.startThroughWMI(ctx, target, dir, exited, false)
	}
	for _, start := range []func(context.Context, ComfyTarget, string, func(comfyProcess, uint32)) error{b.Start, startWMI} {
		if err := start(ctx, target, target.WorkingDirectory, func(comfyProcess, uint32) { t.Error("unexpected exit callback") }); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("expired launch not rejected", err)
		}
	}
	entries, err := os.ReadDir(target.WorkingDirectory)
	if err != nil || len(entries) != 2 {
		t.Fatal("expired context created artifacts", err)
	}
}

func TestNativeComfyRuntimeLaunchRetentionAndDeadline(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 10; i++ {
		base := filepath.Join(dir, fmt.Sprintf("launch-%032x", i))
		for _, suffix := range []string{".json", ".stdout.log", ".stderr.log"} {
			if err := os.WriteFile(base+suffix, []byte("fixture"), 0600); err != nil {
				t.Fatal(err)
			}
			at := time.Unix(int64(i+1), 0)
			if err := os.Chtimes(base+suffix, at, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	unrelated := filepath.Join(dir, "console.log")
	if err := os.WriteFile(unrelated, nil, 0600); err != nil {
		t.Fatal(err)
	}
	runtimePruneLaunchLogs(dir, 8)
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 25 {
		t.Fatal("retention did not preserve eight launch groups", len(entries), err)
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatal("unrelated file pruned", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := os.Stat(filepath.Join(dir, fmt.Sprintf("launch-%032x.json", i))); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("old launch retained")
		}
	}
	before := time.Now()
	deadline := runtimeLaunchDeadline(context.Background())
	if deadline.Before(before.Add(20*time.Second)) || deadline.After(time.Now().Add(20*time.Second)) {
		t.Fatal("fallback deadline not bounded")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	want, _ := ctx.Deadline()
	if !runtimeLaunchDeadline(ctx).Equal(want) {
		t.Fatal("request deadline not preserved")
	}
}

func nativeRuntimeProcessIdentity(t *testing.T, pid int) comfyProcess {
	t.Helper()
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	var created, end, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &end, &kernel, &user); err != nil {
		t.Fatal(err)
	}
	return comfyProcess{PID: pid, Created: uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime)}
}

func nativeRuntimeTerminateFixture(p comfyProcess) error {
	h, err := runtimeProcessHandle(p, windows.PROCESS_TERMINATE)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	if state, err := windows.WaitForSingleObject(h, 0); err == nil && state == windows.WAIT_OBJECT_0 {
		return nil
	}
	return windows.TerminateProcess(h, 0)
}

func nativeRuntimeStopFixture(t *testing.T, mode ...string) (comfyProcess, comfyProcess) {
	t.Helper()
	target := nativeRuntimeFixture(t, "parent")
	if len(mode) > 0 {
		target.LaunchArguments[2] = mode[0]
	}
	cmd := exec.Command(target.PythonExecutable, target.LaunchArguments...)
	cmd.Dir = target.WorkingDirectory
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: runtimeNoWindow}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	root := nativeRuntimeProcessIdentity(t, cmd.Process.Pid)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(filepath.Join(target.WorkingDirectory, fmt.Sprintf("child-%d.pid", root.PID)))
		if err == nil {
			pid, err := strconv.Atoi(string(data))
			if err == nil && pid > 0 {
				child := nativeRuntimeProcessIdentity(t, pid)
				t.Cleanup(func() { _ = nativeRuntimeTerminateFixture(child); _ = nativeRuntimeTerminateFixture(root) })
				return root, child
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("stop fixture child not ready")
	return comfyProcess{}, comfyProcess{}
}

func TestNativeComfyRuntimeStopTaskkillPartialRace(t *testing.T) {
	for _, test := range []struct {
		name                                           string
		killRoot, killChild, commandFails, wantSuccess bool
	}{
		{"nonzero_but_entire_tree_exited", true, true, true, true},
		{"nonzero_root_exited_child_alive", true, false, true, false},
		{"zero_root_exited_child_alive", true, false, false, false},
		{"nonzero_root_still_alive", false, true, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			root, child := nativeRuntimeStopFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			defer cancel()
			calls := 0
			err := runtimeStopProcessTree(ctx, root, func(_ context.Context, pid int) error {
				calls++
				if pid != root.PID {
					t.Fatal("wrong taskkill root")
				}
				if test.killChild {
					if err := nativeRuntimeTerminateFixture(child); err != nil {
						t.Fatal(err)
					}
				}
				if test.killRoot {
					if err := nativeRuntimeTerminateFixture(root); err != nil {
						t.Fatal(err)
					}
				}
				if test.commandFails {
					return errors.New("simulated taskkill partial-race exit status 128")
				}
				return nil
			})
			if (err == nil) != test.wantSuccess || calls != 1 {
				t.Fatalf("stop result=%v calls=%d wantSuccess=%v", err, calls, test.wantSuccess)
			}
		})
	}
}

func TestNativeComfyRuntimeStopStaleIdentityNeverTaskkills(t *testing.T) {
	root, _ := nativeRuntimeStopFixture(t)
	root.Created++
	err := runtimeStopProcessTree(context.Background(), root, func(context.Context, int) error { t.Fatal("taskkill invoked for stale identity"); return nil })
	if err == nil {
		t.Fatal("stale root accepted")
	}
}

func TestNativeComfyRuntimeStopVanishedIntermediateFailsClosed(t *testing.T) {
	root, intermediate := nativeRuntimeStopFixture(t, "grandparent")
	h, err := runtimeProcessHandle(root, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	var executable [windows.MAX_PATH]uint16
	size := uint32(len(executable))
	if err := windows.QueryFullProcessImageName(h, 0, &executable[0], &size); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(windows.UTF16ToString(executable[:size]))
	var grandchild comfyProcess
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("child-%d.pid", intermediate.PID)))
		if err == nil {
			pid, err := strconv.Atoi(string(data))
			if err == nil && pid > 0 {
				grandchild = nativeRuntimeProcessIdentity(t, pid)
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if grandchild.PID == 0 {
		t.Fatal("grandchild fixture not ready")
	}
	t.Cleanup(func() { _ = nativeRuntimeTerminateFixture(grandchild) })
	visitedIntermediate := false
	processes, err := runtimeSnapshotStopTree(context.Background(), root, func(access uint32, inherit bool, pid uint32) (windows.Handle, error) {
		if pid == uint32(intermediate.PID) {
			visitedIntermediate = true
			if err := nativeRuntimeTerminateFixture(intermediate); err != nil {
				t.Fatal(err)
			}
			return 0, windows.ERROR_INVALID_PARAMETER
		}
		return windows.OpenProcess(access, inherit, pid)
	})
	if !visitedIntermediate || err == nil || len(processes) != 0 {
		t.Fatalf("vanished intermediate did not fail closed: visited=%v processes=%d err=%v", visitedIntermediate, len(processes), err)
	}
	grandchildHandle, err := runtimeProcessHandle(grandchild, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(grandchildHandle)
	if state, err := windows.WaitForSingleObject(grandchildHandle, 0); err != nil || state != uint32(windows.WAIT_TIMEOUT) {
		t.Fatal("grandchild must remain alive to exercise the race", state, err)
	}
}
