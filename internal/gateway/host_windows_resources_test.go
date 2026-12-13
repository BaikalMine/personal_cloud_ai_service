package gateway

import (
	"testing"
	"time"

	"ai-access-gateway/internal/mining"
)

func TestWindowsHostResourcesOptionalAndStale(t *testing.T) {
	a := &App{}
	now := time.Now()
	a.captureWindowsHostResources(nil, now)
	if a.latestWindowsHostResources(now, false) != nil {
		t.Fatal("old agent without details should not produce a sample")
	}
	details := &mining.WindowsResourceDetails{Volumes: []mining.WindowsVolume{{Drive: "C:", TotalBytes: 2048, FreeBytes: 0}}}
	a.captureWindowsHostResources(details, now)
	a.captureWindowsHostResources(&mining.WindowsResourceDetails{Volumes: []mining.WindowsVolume{{Drive: "D:"}}}, now.Add(-time.Second))
	if last := a.latestWindowsHostResources(now, false); last == nil || last.Stale || last.Volumes[0].Drive != "C:" || last.Volumes[0].FreeBytes != 0 {
		t.Fatalf("unexpected latest sample: %+v", last)
	}
	if !a.latestWindowsHostResources(now, true).Stale || !a.latestWindowsHostResources(now.Add(2*time.Minute), false).Stale || a.latestWindowsHostResources(now, false).Stale {
		t.Fatal("stale state is missing or mutates the stored sample")
	}
}
