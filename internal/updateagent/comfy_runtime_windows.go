//go:build windows

package updateagent

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

type nativeComfyRuntimeBackend struct{}

const runtimeNoWindow = 0x08000000

func runtimeProcessHandle(p comfyProcess, access uint32) (windows.Handle, error) {
	h, err := windows.OpenProcess(access|windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(p.PID))
	if err != nil {
		return 0, err
	}
	var created, exited, kernel, user windows.Filetime
	if err = windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil || uint64(created.HighDateTime)<<32|uint64(created.LowDateTime) != p.Created {
		windows.CloseHandle(h)
		return 0, errors.New("ComfyUI process identity changed")
	}
	return h, nil
}
func (nativeComfyRuntimeBackend) Inspect(parent context.Context, t ComfyTarget) ([]comfyProcess, error) {
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	parameters, _ := json.Marshal(map[string]string{"python": t.PythonExecutable, "main": filepath.Join(t.WorkingDirectory, "main.py")})
	// Only server configuration enters this fixed script. No shell text is accepted from HTTP.
	script := `$ErrorActionPreference='Stop'; $p=[Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('` + base64.StdEncoding.EncodeToString(parameters) + `'))|ConvertFrom-Json; $pattern='(?i)(?:^|\s)"?'+[regex]::Escape($p.main)+'"?(?=\s|$)'; $items=@(Get-CimInstance Win32_Process -Filter "Name='python.exe' OR Name='pythonw.exe'"|Where-Object { $_.ExecutablePath -and $_.CommandLine -and [IO.Path]::GetFullPath($_.ExecutablePath).Equals([IO.Path]::GetFullPath($p.python),[StringComparison]::OrdinalIgnoreCase) -and $_.CommandLine -match $pattern }|ForEach-Object { @{pid=[int]$_.ProcessId;created=$_.CreationDate.ToFileTimeUtc().ToString()} }); ConvertTo-Json -InputObject $items -Compress`
	units := utf16.Encode([]rune(script))
	encoded := make([]byte, 2*len(units))
	for i, v := range units {
		binary.LittleEndian.PutUint16(encoded[i*2:], v)
	}
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-EncodedCommand", base64.StdEncoding.EncodeToString(encoded))
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: runtimeNoWindow, HideWindow: true}
	data, err := cmd.Output()
	if err != nil || len(data) > 16<<10 {
		return nil, errors.New("process inspection unavailable")
	}
	var values []struct {
		PID     int    `json:"pid"`
		Created string `json:"created"`
	}
	if json.Unmarshal(data, &values) != nil {
		return nil, errors.New("invalid process snapshot")
	}
	result := make([]comfyProcess, 0, len(values))
	for _, value := range values {
		created, err := strconv.ParseUint(value.Created, 10, 64)
		if err != nil || value.PID <= 0 || created == 0 {
			return nil, errors.New("invalid process identity")
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(value.PID))
		if err != nil {
			return nil, errors.New("process identity unavailable")
		}
		var native, exited, kernel, user windows.Filetime
		err = windows.GetProcessTimes(h, &native, &exited, &kernel, &user)
		windows.CloseHandle(h)
		ticks := uint64(native.HighDateTime)<<32 | uint64(native.LowDateTime)
		// CIM timestamps have microsecond precision; retain the exact native
		// timestamp after checking that this is still the inspected process.
		if err != nil || ticks < created || ticks-created >= 10 {
			return nil, errors.New("process identity changed during inspection")
		}
		result = append(result, comfyProcess{value.PID, ticks})
	}
	return result, nil
}
func (nativeComfyRuntimeBackend) Stop(ctx context.Context, _ ComfyTarget, p comfyProcess) error {
	return runtimeStopProcessTree(ctx, p, func(ctx context.Context, pid int) error {
		cmd := exec.CommandContext(ctx, "taskkill.exe", "/PID", strconv.Itoa(pid), "/T", "/F")
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: runtimeNoWindow, HideWindow: true}
		return cmd.Run()
	})
}

type runtimeStopProcess struct {
	identity comfyProcess
	handle   windows.Handle
}

func runtimeSnapshotStopTree(ctx context.Context, root comfyProcess, openProcess func(uint32, bool, uint32) (windows.Handle, error)) (processes []runtimeStopProcess, err error) {
	h, err := runtimeProcessHandle(root, 0)
	if err != nil {
		return nil, err
	}
	processes = append(processes, runtimeStopProcess{root, h})
	defer func() {
		if err != nil {
			for _, process := range processes {
				windows.CloseHandle(process.handle)
			}
			processes = nil
		}
	}()
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return processes, errors.New("ComfyUI descendant snapshot unavailable")
	}
	defer windows.CloseHandle(snapshot)
	children := map[uint32][]uint32{}
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		children[entry.ParentProcessID] = append(children[entry.ParentProcessID], entry.ProcessID)
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return processes, errors.New("ComfyUI descendant snapshot incomplete")
	}
	err = nil
	seen := map[uint32]bool{uint32(root.PID): true}
	for i := 0; i < len(processes); i++ {
		parent := processes[i].identity
		for _, pid := range children[uint32(parent.PID)] {
			if err := ctx.Err(); err != nil {
				return processes, err
			}
			if seen[pid] {
				continue
			}
			seen[pid] = true
			h, openErr := openProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, pid)
			if errors.Is(openErr, windows.ERROR_INVALID_PARAMETER) {
				if len(children[pid]) > 0 {
					return processes, errors.New("ComfyUI descendant subtree identity unavailable")
				}
				continue // The snapshotted child has already disappeared.
			}
			if openErr != nil {
				return processes, errors.New("ComfyUI descendant identity unavailable")
			}
			var created, end, kernel, user windows.Filetime
			if windows.GetProcessTimes(h, &created, &end, &kernel, &user) != nil {
				windows.CloseHandle(h)
				return processes, errors.New("ComfyUI descendant identity unavailable")
			}
			identity := comfyProcess{PID: int(pid), Created: uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime)}
			if identity.Created < parent.Created {
				windows.CloseHandle(h)
				continue // This parent PID belonged to an older process.
			}
			processes = append(processes, runtimeStopProcess{identity, h})
		}
	}
	return processes, nil
}

func runtimeStopProcessTree(ctx context.Context, root comfyProcess, taskkill func(context.Context, int) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	processes, err := runtimeSnapshotStopTree(ctx, root, windows.OpenProcess)
	if err != nil {
		return err
	}
	defer func() {
		for _, process := range processes {
			windows.CloseHandle(process.handle)
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	// Retained handles prevent PID reuse. A nonzero taskkill result is harmless
	// only when the root and every snapshotted descendant have actually exited.
	killErr := taskkill(ctx, root.PID)
	deadline := time.Now().Add(3 * time.Second)
	for _, process := range processes {
		for {
			state, waitErr := windows.WaitForSingleObject(process.handle, 0)
			if waitErr == nil && state == windows.WAIT_OBJECT_0 {
				break
			}
			if waitErr != nil || ctx.Err() != nil || !time.Now().Before(deadline) {
				if killErr != nil {
					return fmt.Errorf("ComfyUI process tree stop failed; termination unconfirmed: %w", killErr)
				}
				return errors.New("ComfyUI process tree termination unconfirmed")
			}
			select {
			case <-ctx.Done():
			case <-time.After(20 * time.Millisecond):
			}
		}
	}
	return nil
}
func (nativeComfyRuntimeBackend) Watch(p comfyProcess, callback func(uint32)) error {
	h, err := runtimeProcessHandle(p, 0)
	if err != nil {
		return err
	}
	go func() {
		defer windows.CloseHandle(h)
		state, err := windows.WaitForSingleObject(h, windows.INFINITE)
		if err == nil && state == windows.WAIT_OBJECT_0 {
			var code uint32
			if windows.GetExitCodeProcess(h, &code) == nil {
				callback(code)
			}
		}
	}()
	return nil
}
func (b nativeComfyRuntimeBackend) Start(ctx context.Context, t ComfyTarget, dir string, exited func(comfyProcess, uint32)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(t.LaunchArguments) == 0 || !strings.EqualFold(filepath.Clean(t.LaunchArguments[0]), filepath.Join(t.WorkingDirectory, "main.py")) {
		return errors.New("invalid ComfyUI entrypoint")
	}
	var session uint32
	if windows.ProcessIdToSessionId(uint32(os.Getpid()), &session) == nil && session != 0 {
		// Start-Process can open a new console without inheriting the agent's
		// standard handles. os/exec redirects nil standard handles to NUL.
		return b.startThroughWMI(ctx, t, dir, exited, true)
	}
	return b.startHeadless(ctx, t, dir, exited)
}

func (b nativeComfyRuntimeBackend) startHeadless(ctx context.Context, t ComfyTarget, dir string, exited func(comfyProcess, uint32)) error {
	logPath := filepath.Join(dir, "console.log")
	if info, err := os.Stat(logPath); err == nil && info.Size() > 10<<20 {
		_ = os.Remove(logPath + ".previous")
		if err := os.Rename(logPath, logPath+".previous"); err != nil {
			return err
		}
	}
	file, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	cmd := exec.Command(t.PythonExecutable, t.LaunchArguments...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = t.WorkingDirectory, file, file
	cmd.Env = append(os.Environ(), "PYTHONUNBUFFERED=1", "PYTHONFAULTHANDLER=1", "PYTHONIOENCODING=utf-8")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: runtimeNoWindow | windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_BREAKAWAY_FROM_JOB}
	if err := ctx.Err(); err != nil {
		file.Close()
		return err
	}
	if err := cmd.Start(); err != nil {
		file.Close()
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return b.startThroughWMI(ctx, t, dir, exited, false)
		}
		return fmt.Errorf("independent ComfyUI launch failed: %w", err)
	}
	p := comfyProcess{PID: cmd.Process.Pid}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(p.PID))
	if err == nil {
		var created, end, kernel, user windows.Filetime
		if windows.GetProcessTimes(h, &created, &end, &kernel, &user) == nil {
			p.Created = uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime)
		}
		windows.CloseHandle(h)
	}
	go func() {
		_ = cmd.Wait()
		file.Close()
		if p.Created != 0 {
			exited(p, uint32(cmd.ProcessState.ExitCode()))
		}
	}()
	return nil
}

// Task Scheduler can place the agent in a job that disallows breakaway. WMI
// launches the same configured command outside that job, without elevating it.
type runtimeWMISettings struct {
	Python      string   `json:"python"`
	Arguments   []string `json:"args"`
	Directory   string   `json:"cwd"`
	Environment []string `json:"environment"`
	ExpiresAt   int64    `json:"expires_at"`
	Receipt     string   `json:"receipt"`
	Stdout      string   `json:"stdout"`
	Stderr      string   `json:"stderr"`
	Console     bool     `json:"console"`
}

type runtimeWMILaunchReceipt struct {
	PID     int    `json:"pid"`
	Created string `json:"created"`
	Error   string `json:"error"`
	Stdout  string `json:"stdout"`
	Stderr  string `json:"stderr"`
}

var errRuntimeLaunchUnconfirmed = errors.New("independent ComfyUI launch unconfirmed; do not replay")

func runtimeLaunchDeadline(ctx context.Context) time.Time {
	deadline := time.Now().Add(20 * time.Second)
	if requested, ok := ctx.Deadline(); ok && requested.Before(deadline) {
		deadline = requested
	}
	return deadline
}

func (b nativeComfyRuntimeBackend) startThroughWMI(ctx context.Context, t ComfyTarget, dir string, exited func(comfyProcess, uint32), console bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	deadline := runtimeLaunchDeadline(ctx)
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	// Retain at most eight launch groups. Pruning inspects names/timestamps only,
	// never console contents, arguments, or environment values.
	runtimePruneLaunchLogs(dir, 7)
	base := filepath.Join(dir, "launch-"+hex.EncodeToString(nonce[:]))
	receipt, settingsPath := base+".json", base+".settings.json"
	settings := runtimeWMISettings{
		Python: t.PythonExecutable, Arguments: t.LaunchArguments, Directory: t.WorkingDirectory,
		Environment: os.Environ(), ExpiresAt: deadline.UnixMilli(), Receipt: receipt,
		Stdout: base + ".stdout.log", Stderr: base + ".stderr.log", Console: console,
	}
	if err := runtimeWriteWMISettings(settingsPath, settings); err != nil {
		return err
	}
	defer os.Remove(settingsPath)
	powerShell, err := exec.LookPath("powershell.exe")
	if err != nil {
		return errors.New("independent launcher unavailable")
	}
	command := `"` + powerShell + `" -NoLogo -NoProfile -NonInteractive -EncodedCommand ` + runtimeEncodedPowerShell(runtimeWMIWorker(settingsPath))
	outerSettings, _ := json.Marshal(map[string]string{"command": command, "cwd": t.WorkingDirectory})
	flags := runtimeNoWindow | windows.CREATE_BREAKAWAY_FROM_JOB | windows.CREATE_NEW_PROCESS_GROUP
	outer := `$ErrorActionPreference='Stop'; $p=[Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('` + base64.StdEncoding.EncodeToString(outerSettings) + `'))|ConvertFrom-Json; $startup=New-CimInstance -ClassName Win32_ProcessStartup -ClientOnly -Property @{ShowWindow=[uint16]0;CreateFlags=[uint32]` + strconv.Itoa(flags) + `}; $r=Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{CommandLine=$p.command;CurrentDirectory=$p.cwd;ProcessStartupInformation=$startup}; if($r.ReturnValue -ne 0){throw 'Independent launcher unavailable'}`
	outerCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(outerCtx, powerShell, "-NoLogo", "-NoProfile", "-NonInteractive", "-EncodedCommand", runtimeEncodedPowerShell(outer))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: runtimeNoWindow}
	if err := cmd.Run(); err != nil {
		return errRuntimeLaunchUnconfirmed
	}
	waitCtx, stopWaiting := context.WithDeadline(ctx, deadline)
	defer stopWaiting()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		data, readErr := os.ReadFile(receipt)
		if readErr == nil {
			var result runtimeWMILaunchReceipt
			if len(data) > 4096 || json.Unmarshal(data, &result) != nil {
				return errRuntimeLaunchUnconfirmed
			}
			if result.Error == "expired" {
				return context.DeadlineExceeded
			}
			if result.Error != "" || result.PID <= 0 {
				return errRuntimeLaunchUnconfirmed
			}
			expected, parseErr := strconv.ParseUint(result.Created, 10, 64)
			if parseErr != nil || expected == 0 {
				return errRuntimeLaunchUnconfirmed
			}
			h, openErr := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(result.PID))
			if openErr != nil {
				return errRuntimeLaunchUnconfirmed
			}
			var created, end, kernel, user windows.Filetime
			identityErr := windows.GetProcessTimes(h, &created, &end, &kernel, &user)
			windows.CloseHandle(h)
			p := comfyProcess{PID: result.PID, Created: uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime)}
			if identityErr != nil || p.Created != expected {
				return errRuntimeLaunchUnconfirmed
			}
			if err := b.Watch(p, func(code uint32) { exited(p, code) }); err != nil {
				return errRuntimeLaunchUnconfirmed
			}
			return nil
		}
		if !errors.Is(readErr, os.ErrNotExist) {
			return errRuntimeLaunchUnconfirmed
		}
		select {
		case <-waitCtx.Done():
			return errRuntimeLaunchUnconfirmed
		case <-ticker.C:
		}
	}
}

func runtimeWriteWMISettings(path string, settings runtimeWMISettings) error {
	data, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return errors.New("launch settings owner unavailable")
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;SY)(A;;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return errors.New("launch settings protection unavailable")
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attributes := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	h, err := windows.CreateFile(name, windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_DELETE, &attributes, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return errors.New("launch settings creation failed")
	}
	file := os.NewFile(uintptr(h), path)
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(path)
		return errors.New("launch settings write failed")
	}
	return nil
}

func runtimeWMIWorker(settingsPath string) string {
	return `$ErrorActionPreference='Stop'
$settingsPath=[Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('` + base64.StdEncoding.EncodeToString([]byte(settingsPath)) + `'))
$p=Get-Content -LiteralPath $settingsPath -Raw -Encoding UTF8|ConvertFrom-Json
Remove-Item -LiteralPath $settingsPath -Force
try {
    foreach($name in @([Environment]::GetEnvironmentVariables('Process').Keys)) { [Environment]::SetEnvironmentVariable($name,$null,'Process') }
    foreach($entry in $p.environment) {
        $separator=$entry.IndexOf('=',1)
        if($separator -gt 0) { [Environment]::SetEnvironmentVariable($entry.Substring(0,$separator),$entry.Substring($separator+1),'Process') }
    }
    $env:PYTHONUNBUFFERED='1'; $env:PYTHONFAULTHANDLER='1'; $env:PYTHONIOENCODING='utf-8'
    $arguments=(@($p.args)|ForEach-Object { '"'+($_ -replace '(\\*)"','$1$1\"' -replace '(\\+)$','$1$1')+'"' }) -join ' '
    if([DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds() -ge $p.expires_at) {
        $result=@{error='expired'}
    } else {
        $start=@{FilePath=$p.python;ArgumentList=$arguments;WorkingDirectory=$p.cwd;PassThru=$true}
        if($p.console -and [Diagnostics.Process]::GetCurrentProcess().SessionId -ne 0) {
            $start.WindowStyle='Normal'
        } else {
            $start.WindowStyle='Hidden'; $start.RedirectStandardOutput=$p.stdout; $start.RedirectStandardError=$p.stderr
        }
        $child=Start-Process @start
        $handle=$child.Handle
        $result=@{pid=$child.Id;created=$child.StartTime.ToFileTimeUtc().ToString()}
        if($start.RedirectStandardOutput) {
            $result.stdout=[IO.Path]::GetFileName($p.stdout); $result.stderr=[IO.Path]::GetFileName($p.stderr)
        }
    }
} catch { $result=@{error='launch_failed'} }
$temporary=$p.receipt+'.tmp'
[IO.File]::WriteAllText($temporary,($result|ConvertTo-Json -Compress),[Text.UTF8Encoding]::new($false))
[IO.File]::Move($temporary,$p.receipt)
if($child) { $child.WaitForExit() }
`
}

func runtimePruneLaunchLogs(dir string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type group struct {
		names []string
		at    time.Time
	}
	groups := map[string]*group{}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || !strings.HasPrefix(name, "launch-") || len(name) < 39 {
			continue
		}
		id := name[7:39]
		if _, err := hex.DecodeString(id); err != nil {
			continue
		}
		switch name[39:] {
		case ".json", ".json.tmp", ".stdout.log", ".stderr.log":
		default:
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if groups[id] == nil {
			groups[id] = &group{}
		}
		g := groups[id]
		g.names = append(g.names, name)
		if info.ModTime().After(g.at) {
			g.at = info.ModTime()
		}
	}
	ordered := make([]*group, 0, len(groups))
	for _, g := range groups {
		ordered = append(ordered, g)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].at.After(ordered[j].at) })
	for i := keep; i < len(ordered); i++ {
		for _, name := range ordered[i].names {
			// Windows refuses deletion of logs still held by a running child.
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

func runtimeEncodedPowerShell(script string) string {
	units := utf16.Encode([]rune(script))
	encoded := make([]byte, 2*len(units))
	for i, value := range units {
		binary.LittleEndian.PutUint16(encoded[i*2:], value)
	}
	return base64.StdEncoding.EncodeToString(encoded)
}
