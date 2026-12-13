package gateway

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestWSLMemoryProbeOnTestGuest(t *testing.T) {
	if os.Getenv("TEST_WSL_MONITOR_PROBE") != "1" {
		t.Skip("requires an isolated test process in an existing WSL guest")
	}
	got := readWSLMemory()
	if got == nil || got.TotalBytes <= 0 || got.AvailableBytes > got.TotalBytes || got.RecordedAt.IsZero() {
		t.Fatal("no valid WSL /proc/meminfo sample")
	}
}

func TestWSLMemorySeparatesCacheAnonymousAndShared(t *testing.T) {
	const KiB = 1024
	now := time.Now()
	got := parseWSLMeminfo(strings.NewReader(`MemTotal: 65536 kB
MemAvailable: 50000 kB
Cached: 30000 kB
Shmem: 6000 kB
AnonPages: 12000 kB
SReclaimable: 5500 kB
SwapTotal: 8000 kB
SwapFree: 4500 kB
`), now)
	if got == nil || got.RecordedAt != now || got.TotalBytes != 65536*KiB || got.AvailableBytes != 50000*KiB ||
		got.FileCacheBytes != 24000*KiB || got.AnonymousBytes != 12000*KiB || got.SharedBytes != 6000*KiB ||
		got.ReclaimableSlab == nil || *got.ReclaimableSlab != 5500*KiB || got.SwapUsedBytes == nil || *got.SwapUsedBytes != 3500*KiB {
		t.Fatalf("unexpected WSL sample: %+v", got)
	}
}

func TestWSLMemoryMissingIsNotZero(t *testing.T) {
	const sample = "MemTotal: 65536 kB\nMemAvailable: 50000 kB\nCached: 1000 kB\nShmem: 1500 kB\nAnonPages: 0 kB\n"
	if got := parseWSLMeminfo(strings.NewReader(sample), time.Now()); got == nil || got.FileCacheBytes != 0 || got.SwapUsedBytes != nil {
		t.Fatalf("unexpected optional or empty values: %+v", got)
	}
	if got := parseWSLMeminfo(strings.NewReader(strings.Replace(sample, "AnonPages: 0 kB", "AnonPages: invalid kB", 1)), time.Now()); got != nil {
		t.Fatalf("invalid process data was presented as a valid sample: %+v", got)
	}
	if isWSLKernel("6.8.0-ubuntu-generic") || !isWSLKernel("6.6.87.2-microsoft-standard-WSL2") {
		t.Fatal("guest scope misclassified")
	}
}
