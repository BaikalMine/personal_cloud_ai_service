package gateway

import (
	"bufio"
	"io"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type WSLMemorySample struct {
	RecordedAt      time.Time `json:"recorded_at"`
	TotalBytes      int64     `json:"total_bytes"`
	AvailableBytes  int64     `json:"available_bytes"`
	FileCacheBytes  int64     `json:"file_cache_bytes"`
	AnonymousBytes  int64     `json:"anonymous_bytes"`
	SharedBytes     int64     `json:"shared_bytes"`
	ReclaimableSlab *int64    `json:"reclaimable_slab_bytes,omitempty"`
	SwapUsedBytes   *int64    `json:"swap_used_bytes,omitempty"`
	SwapTotalBytes  *int64    `json:"swap_total_bytes,omitempty"`
}

func isWSLKernel(release string) bool {
	release = strings.ToLower(release)
	return strings.Contains(release, "-wsl") || strings.Contains(release, "-microsoft-standard")
}

// Read the already running guest's counters from procfs, never launch wsl.exe.
func readWSLMemory() *WSLMemorySample {
	if runtime.GOOS != "linux" {
		return nil
	}
	release, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil || !isWSLKernel(string(release)) {
		return nil
	}
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return nil
	}
	defer f.Close()
	return parseWSLMeminfo(f, time.Now().UTC())
}

func parseWSLMeminfo(input io.Reader, now time.Time) *WSLMemorySample {
	const maxKB = (1<<63 - 1) / 1024
	values := make(map[string]int64, 8)
	scanner := bufio.NewScanner(io.LimitReader(input, 16<<10))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 3 || fields[2] != "kB" {
			continue
		}
		key := strings.TrimSuffix(fields[0], ":")
		switch key {
		case "MemTotal", "MemAvailable", "Cached", "Shmem", "AnonPages", "SReclaimable", "SwapTotal", "SwapFree":
			if value, err := strconv.ParseInt(fields[1], 10, 64); err == nil && value >= 0 && value <= maxKB {
				values[key] = value * 1024
			}
		}
	}
	if scanner.Err() != nil {
		return nil
	}
	for _, key := range []string{"MemTotal", "MemAvailable", "Cached", "Shmem", "AnonPages"} {
		if _, present := values[key]; !present {
			return nil
		}
	}
	total := values["MemTotal"]
	if total <= 0 || values["MemAvailable"] > total {
		return nil
	}
	// Cached includes tmpfs/shared memory. Keep it out of the file-cache figure.
	metrics := &WSLMemorySample{
		RecordedAt: now, TotalBytes: total, AvailableBytes: values["MemAvailable"],
		FileCacheBytes: max(0, values["Cached"]-values["Shmem"]),
		AnonymousBytes: values["AnonPages"], SharedBytes: values["Shmem"],
	}
	if slab, present := values["SReclaimable"]; present {
		metrics.ReclaimableSlab = &slab
	}
	if swapTotal, hasTotal := values["SwapTotal"]; hasTotal {
		if swapFree, hasFree := values["SwapFree"]; hasFree && swapFree <= swapTotal {
			used := swapTotal - swapFree
			metrics.SwapTotalBytes, metrics.SwapUsedBytes = &swapTotal, &used
		}
	}
	return metrics
}
