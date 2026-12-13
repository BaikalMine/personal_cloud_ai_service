package main

import (
	"strings"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/gateway"
	"ai-access-gateway/internal/mining"
)

func previewHostResources(now time.Time) (*gateway.WindowsHostSample, *gateway.WSLMemorySample, *gateway.AdminGPUOwner) {
	ptr := func(n uint64) *uint64 { return &n }
	rate, idle, interval := float64(256<<10), float64(0), float64(30)
	windows := &gateway.WindowsHostSample{
		RecordedAt: now.Add(-2 * time.Minute), Stale: true,
		WindowsResourceDetails: mining.WindowsResourceDetails{
			Volumes: []mining.WindowsVolume{{Drive: "C:", Label: "Windows", TotalBytes: 1850 << 30, FreeBytes: 342 << 30}, {Drive: "D:", Label: "Модели", TotalBytes: 3500 << 30, FreeBytes: 1560 << 30}},
			PhysicalDisks: []mining.WindowsPhysicalDisk{
				{DiskNumber: 0, Bus: "NVMe", ReadBytesTotal: 185 << 30, ReadBytesPerSecond: &rate, ReadBytesDelta: ptr(7680 << 10), ReadIntervalSeconds: &interval},
				{DiskNumber: 1, Bus: "NVMe", ReadBytesTotal: 256 << 30, ReadBytesPerSecond: &idle, ReadBytesDelta: ptr(0), ReadIntervalSeconds: &interval},
				{DiskNumber: 2, Bus: "SATA", ReadBytesTotal: 20 << 30},
			},
			Workloads: []mining.WindowsWorkloadMemory{
				{Group: "inference_worker", ProcessCount: 1, WorkingSetBytes: ptr(18 << 30), PrivateBytes: ptr(96 << 20)},
				{Group: "vm", ProcessCount: 1, WorkingSetBytes: ptr(29 << 30), PrivateBytes: nil},
				{Group: "ollama", ProcessCount: 2, WorkingSetBytes: ptr(1 << 30), PrivateBytes: ptr(840 << 20)},
			},
		},
	}
	wsl := &gateway.WSLMemorySample{RecordedAt: now, TotalBytes: 61 << 30, AvailableBytes: 38 << 30, FileCacheBytes: 23 << 30, AnonymousBytes: 1900 << 20, SharedBytes: 23 << 20, ReclaimableSlab: int64Pointer(400 << 20), SwapUsedBytes: int64Pointer(0), SwapTotalBytes: int64Pointer(16 << 30)}
	owner := &gateway.AdminGPUOwner{State: "reserved", Kind: "harness", ObservedAt: timePointer(now.Add(-time.Second)), Claims: []gateway.AdminGPUOwnerClaim{{Kind: "harness", State: "reserved"}}}
	return windows, wsl, owner
}

func previewOperationsData(source map[string]any, scenario string) map[string]any {
	data := make(map[string]any, len(source))
	for k, v := range source {
		data[k] = v
	}
	ops := make(map[string]any)
	for k, v := range source["Operations"].(map[string]any) {
		ops[k] = v
	}
	data["Operations"] = ops
	system := source["System"].(gateway.SystemOverview)
	if scenario == "empty" {
		ops["Attention"] = []map[string]any{}
		ops["ActiveJobs"] = []map[string]any{}
		ops["Failures"] = []domain.GenerationFailureSummary{}
		ops["ProblemWorkers"] = []gateway.MaintenanceWorkerState{}
		ops["BackgroundWorkers"] = []gateway.MaintenanceWorkerState{}
		ops["Generation"] = domain.GenerationObservabilitySummary{}
		ops["Leases"] = []domain.QuickGenerationMiningLease{}
		ops["OverallState"], ops["OverallLabel"], ops["OverallDetail"] = "healthy", "Отклонений нет", ""
		ops["Queue"] = map[string]any{"Available": true, "State": "idle", "StateLabel": "Свободна", "Detail": "Очередь ComfyUI пуста", "Running": 0, "Pending": 0, "EstimatedWaitSeconds": int64(0)}
		groups := []map[string]any{}
		for _, g := range ops["GPU"].([]map[string]any) {
			groups = append(groups, map[string]any{"Kind": g["Kind"], "Title": g["Title"], "Running": 0, "Reserved": 0, "Waiting": 0, "Unconfirmed": 0, "Paused": 0})
		}
		ops["GPU"] = groups
		system.Host, system.History, system.GenerationMarkers, system.OnlineUsers, system.Workers = nil, nil, nil, nil, nil
		system.WindowsResources, system.WSLMemory, system.GPUOwner = nil, nil, nil
	} else if scenario == "changed" {
		problem := append([]gateway.MaintenanceWorkerState{}, system.Workers...)
		problem[0].Status, problem[0].StatusLabel, problem[0].LastError = "retrying", "Повтор после ошибки", "Новая ошибка фонового процесса"
		ops["ProblemWorkers"] = []gateway.MaintenanceWorkerState{problem[0], problem[3]}
		ops["BackgroundWorkers"] = append(append([]gateway.MaintenanceWorkerState{}, problem[1:3]...), problem[4:]...)
		system.Workers = problem
		ops["ActiveJobs"] = ops["ActiveJobs"].([]map[string]any)[1:]
		system.GPUOwner = &gateway.AdminGPUOwner{State: "running", Kind: "comfyui"}
	} else if scenario == "gpu-mining" {
		system.GPUOwner = &gateway.AdminGPUOwner{State: "running", Kind: "mining"}
	} else if scenario == "gpu-conflict" {
		system.GPUOwner = &gateway.AdminGPUOwner{State: "conflict", Claims: []gateway.AdminGPUOwnerClaim{{Kind: "harness", State: "reserved"}, {Kind: "mining", State: "running"}}}
	} else if scenario == "long" {
		jobs := []map[string]any{}
		for _, job := range ops["ActiveJobs"].([]map[string]any) {
			copy := map[string]any{}
			for k, v := range job {
				copy[k] = v
			}
			copy["Workflow"] = "Workflow_" + strings.Repeat("длинноеимя", 15)
			copy["Username"] = strings.Repeat("пользователь", 12)
			copy["StatusMessage"] = strings.Repeat("Подтверждение завершения ещё не получено. ", 8)
			jobs = append(jobs, copy)
		}
		ops["ActiveJobs"] = jobs
	}
	data["System"] = system
	return data
}
