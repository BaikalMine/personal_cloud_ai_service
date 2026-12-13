package miningagent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"ai-access-gateway/internal/mining"
	"golang.org/x/sys/windows"
)

const (
	windowsResourceTimeout   = 3 * time.Second
	maxWindowsResourceOutput = 64 << 10
)

// One optional collection at a time bounds overhead and serializes disk
// baselines. A concurrent request still gets the original CPU/RAM/GPU sample.
var windowsResourceSlot = make(chan struct{}, 1)
var windowsDiskBaselines diskReadBaselines

// ReadWindowsSystemMonitorMetrics adds optional details only for system-monitor.
func ReadWindowsSystemMonitorMetrics(ctx context.Context) (mining.SystemMetrics, error) {
	return readWindowsSystemMonitorMetrics(ctx, ReadWindowsSystemMetrics, startWindowsResourceProbe)
}

func readWindowsSystemMonitorMetrics(
	ctx context.Context,
	readBase func(context.Context) (mining.SystemMetrics, error),
	startDetails func(context.Context) <-chan *mining.WindowsResourceDetails,
) (mining.SystemMetrics, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	details := startDetails(ctx)
	metrics, err := readBase(ctx)
	if err == nil && details != nil {
		select {
		case metrics.Windows = <-details:
		case <-ctx.Done():
		}
	}
	return metrics, err
}

func startWindowsResourceProbe(ctx context.Context) <-chan *mining.WindowsResourceDetails {
	select {
	case windowsResourceSlot <- struct{}{}:
	case <-ctx.Done():
		return nil
	default:
		return nil
	}
	result := make(chan *mining.WindowsResourceDetails, 1)
	go func() {
		defer func() { <-windowsResourceSlot }()
		probeCtx, cancel := context.WithTimeout(ctx, windowsResourceTimeout)
		defer cancel()
		result <- probeWindowsResources(probeCtx)
	}()
	return result
}

func probeWindowsResources(ctx context.Context) *mining.WindowsResourceDetails {
	systemDir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil
	}
	powershell := filepath.Join(systemDir, "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.CommandContext(ctx, powershell, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", windowsResourceScript())
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow, HideWindow: true}
	cmd.WaitDelay = 100 * time.Millisecond
	var out boundedWindowsOutput
	cmd.Stdout = &out
	// Each probe writes its own JSON line, so successful earlier probes survive
	// failure or timeout of a later one. Nothing from stderr is reported.
	_ = cmd.Run()
	return parseWindowsResourceOutput(out.buffer.Bytes(), &windowsDiskBaselines)
}

type boundedWindowsOutput struct{ buffer bytes.Buffer }

func (b *boundedWindowsOutput) Write(p []byte) (int, error) {
	if len(p) > maxWindowsResourceOutput-b.buffer.Len() {
		n, _ := b.buffer.Write(p[:maxWindowsResourceOutput-b.buffer.Len()])
		return n, errors.New("Windows resource output limit exceeded")
	}
	return b.buffer.Write(p)
}

func windowsResourceScript() string {
	// The only interpolation is a filter generated from the compiled-in
	// workload allowlist. None of the queries accept request or config input.
	filters := make([]string, 0, len(windowsWorkloadGroups))
	for name := range windowsWorkloadGroups {
		filters = append(filters, fmt.Sprintf("(Name = '%[1]s' OR Name LIKE '%[1]s#%%')", name))
	}
	sort.Strings(filters)
	return fmt.Sprintf(windowsResourceProbeScript, strings.Join(filters, " OR "))
}

const windowsResourceProbeScript = `
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)

try {
    $rows = @(Get-CimInstance -Query 'SELECT DriveLetter, Label, Capacity, FreeSpace FROM Win32_Volume WHERE DriveType = 3 AND DriveLetter IS NOT NULL' |
        Select-Object -First 26 | ForEach-Object {
            @{ drive = $_.DriveLetter; label = $_.Label; total_bytes = $_.Capacity; free_bytes = $_.FreeSpace }
        })
    ConvertTo-Json -Compress -Depth 4 -InputObject @{ volumes = $rows }
} catch {}

try {
    $rows = @(Get-CimInstance -Query "SELECT Name, PrivateBytes, WorkingSet FROM Win32_PerfRawData_PerfProc_Process WHERE %s" |
        Select-Object -First 128 | ForEach-Object {
            @{ name = $_.Name; private_bytes = $_.PrivateBytes; working_set_bytes = $_.WorkingSet }
        })
    ConvertTo-Json -Compress -Depth 4 -InputObject @{ processes = $rows }
} catch {}

try {
    $devices = @(Get-CimInstance -Namespace 'root/Microsoft/Windows/Storage' -Query 'SELECT Number, BusType, UniqueId FROM MSFT_Disk WHERE IsOffline = FALSE' |
        Select-Object -First 64 | ForEach-Object {
            @{ number = $_.Number; bus = $_.BusType; identity = $_.UniqueId }
        })
    $rows = @(Get-CimInstance -Query "SELECT Name, DiskReadBytesPerSec, Timestamp_PerfTime, Frequency_PerfTime FROM Win32_PerfRawData_PerfDisk_PhysicalDisk WHERE Name <> '_Total'" |
        Select-Object -First 64 | ForEach-Object {
            @{ name = $_.Name; read_bytes = $_.DiskReadBytesPerSec; ticks = $_.Timestamp_PerfTime; tick_hz = $_.Frequency_PerfTime }
        })
    ConvertTo-Json -Compress -Depth 4 -InputObject @{ devices = $devices; disk_counters = $rows }
} catch {}
`
