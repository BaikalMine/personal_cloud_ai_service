package miningagent

import (
	"bufio"
	"bytes"
	"encoding/json"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"ai-access-gateway/internal/mining"
)

var windowsWorkloadGroups = map[string]string{
	"ai-access-gateway":  "gateway",
	"ai-gateway":         "gateway",
	"com.docker.backend": "docker",
	"comfyui":            "comfyui",
	"gateway":            "gateway",
	"inference-worker":   "inference_worker",
	"ollama":             "ollama",
	"ollama-proxy":       "ollama",
	"postgres":           "postgres",
	"python":             "python",
	"pythonw":            "python",
	"vmmem":              "vm",
	"vmmemwsl":           "vm",
}

type windowsVolumeSample struct {
	Drive string  `json:"drive"`
	Label string  `json:"label"`
	Total *uint64 `json:"total_bytes"`
	Free  *uint64 `json:"free_bytes"`
}

type windowsProcessSample struct {
	Name       string  `json:"name"`
	Private    *uint64 `json:"private_bytes"`
	WorkingSet *uint64 `json:"working_set_bytes"`
}

type windowsDiskDevice struct {
	Number   *uint32 `json:"number"`
	Bus      uint16  `json:"bus"`
	Identity string  `json:"identity"`
}

type windowsDiskCounter struct {
	Name      string  `json:"name"`
	ReadBytes *uint64 `json:"read_bytes"`
	Ticks     uint64  `json:"ticks"`
	TickHz    uint64  `json:"tick_hz"`
}

type windowsResourceOutput struct {
	Volumes  []windowsVolumeSample  `json:"volumes"`
	Workload []windowsProcessSample `json:"processes"`
	Devices  []windowsDiskDevice    `json:"devices"`
	Counters []windowsDiskCounter   `json:"disk_counters"`
}

func parseWindowsResourceOutput(out []byte, baselines *diskReadBaselines) *mining.WindowsResourceDetails {
	var details mining.WindowsResourceDetails
	scan := bufio.NewScanner(bytes.NewReader(out))
	scan.Buffer(make([]byte, 4096), maxWindowsResourceOutput)
	for scan.Scan() {
		var row windowsResourceOutput
		if json.Unmarshal(scan.Bytes(), &row) != nil {
			continue
		}
		if row.Volumes != nil {
			details.Volumes = parseWindowsVolumes(row.Volumes)
		}
		if row.Workload != nil {
			details.Workloads = parseWindowsWorkloads(row.Workload)
		}
		if row.Devices != nil && row.Counters != nil {
			details.PhysicalDisks = baselines.sample(row.Devices, row.Counters)
		}
	}
	if len(details.Volumes)+len(details.Workloads)+len(details.PhysicalDisks) == 0 {
		return nil
	}
	return &details
}

func parseWindowsVolumes(samples []windowsVolumeSample) []mining.WindowsVolume {
	var volumes []mining.WindowsVolume
	seen := make(map[string]bool)
	for _, sample := range samples {
		drive := strings.ToUpper(sample.Drive)
		if len(drive) != 2 || drive[0] < 'A' || drive[0] > 'Z' || drive[1] != ':' ||
			seen[drive] || sample.Total == nil || sample.Free == nil || *sample.Total == 0 || *sample.Free > *sample.Total {
			continue
		}
		seen[drive] = true
		label := strings.Map(func(r rune) rune {
			if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
				return -1
			}
			return r
		}, sample.Label)
		runes := []rune(label)
		if len(runes) > 64 {
			label = string(runes[:64])
		}
		volumes = append(volumes, mining.WindowsVolume{Drive: drive, Label: label, TotalBytes: *sample.Total, FreeBytes: *sample.Free})
	}
	sort.Slice(volumes, func(i, j int) bool { return volumes[i].Drive < volumes[j].Drive })
	return volumes
}

func parseWindowsWorkloads(samples []windowsProcessSample) []mining.WindowsWorkloadMemory {
	groups := make(map[string]mining.WindowsWorkloadMemory)
	seen := make(map[string]bool)
	for _, sample := range samples {
		instance := strings.ToLower(sample.Name)
		name, suffix, indexed := strings.Cut(instance, "#")
		if indexed {
			if _, err := strconv.ParseUint(suffix, 10, 32); err != nil {
				continue
			}
		}
		group, ok := windowsWorkloadGroups[name]
		if !ok || seen[instance] || (sample.Private == nil && sample.WorkingSet == nil) {
			continue
		}
		seen[instance] = true
		workload, found := groups[group]
		if !found {
			workload = mining.WindowsWorkloadMemory{Group: group, PrivateBytes: sample.Private, WorkingSetBytes: sample.WorkingSet}
		} else {
			workload.PrivateBytes = sumWindowsMemory(workload.PrivateBytes, sample.Private)
			workload.WorkingSetBytes = sumWindowsMemory(workload.WorkingSetBytes, sample.WorkingSet)
		}
		workload.ProcessCount++
		groups[group] = workload
	}
	workloads := make([]mining.WindowsWorkloadMemory, 0, len(groups))
	for _, workload := range groups {
		if workload.PrivateBytes != nil || workload.WorkingSetBytes != nil {
			workloads = append(workloads, workload)
		}
	}
	sort.Slice(workloads, func(i, j int) bool { return workloads[i].Group < workloads[j].Group })
	return workloads
}

func sumWindowsMemory(a, b *uint64) *uint64 {
	if a == nil || b == nil || *a > math.MaxUint64-*b {
		return nil
	}
	sum := *a + *b
	return &sum
}

var physicalDiskInstance = regexp.MustCompile(`^([0-9]{1,10})(?: [A-Za-z]:)*$`)

type diskReadBaseline struct {
	identity string
	counter  windowsDiskCounter
}

type diskReadBaselines map[uint32]diskReadBaseline

func (previous *diskReadBaselines) sample(devices []windowsDiskDevice, counters []windowsDiskCounter) []mining.WindowsPhysicalDisk {
	byNumber := make(map[uint32]windowsDiskDevice)
	ambiguous := make(map[uint32]bool)
	for _, device := range devices {
		if device.Number == nil {
			continue
		}
		if _, exists := byNumber[*device.Number]; exists {
			ambiguous[*device.Number] = true
		}
		byNumber[*device.Number] = device
	}

	next := make(diskReadBaselines)
	for _, counter := range counters {
		// A PhysicalDisk instance starts with the Windows disk number, with
		// optional drive letters. Never attribute disk bytes to those letters.
		match := physicalDiskInstance.FindStringSubmatch(counter.Name)
		if match == nil || counter.ReadBytes == nil {
			continue
		}
		number, err := strconv.ParseUint(match[1], 10, 32)
		if err != nil {
			continue
		}
		disk := uint32(number)
		device, ok := byNumber[disk]
		if !ok || !isNativeDiskBus(device.Bus) {
			continue
		}
		if _, exists := next[disk]; exists {
			ambiguous[disk] = true
		}
		next[disk] = diskReadBaseline{identity: strings.TrimSpace(device.Identity), counter: counter}
	}

	var disks []mining.WindowsPhysicalDisk
	for disk, current := range next {
		if ambiguous[disk] {
			delete(next, disk)
			continue
		}
		entry := mining.WindowsPhysicalDisk{DiskNumber: disk, Bus: nativeDiskBusLabel(byNumber[disk].Bus), ReadBytesTotal: *current.counter.ReadBytes}
		if delta, seconds, ok := diskReadInterval((*previous)[disk], current); ok {
			rate := float64(delta) / seconds
			entry.ReadBytesPerSecond = &rate
			entry.ReadBytesDelta = &delta
			entry.ReadIntervalSeconds = &seconds
		}
		disks = append(disks, entry)
	}
	*previous = next
	sort.Slice(disks, func(i, j int) bool { return disks[i].DiskNumber < disks[j].DiskNumber })
	return disks
}

func isNativeDiskBus(bus uint16) bool {
	// ATA, SAS, SATA, NVMe, SCM and UFS. Skip ambiguous buses (e.g. SCSI,
	// RAID) rather than counting virtual disks or aggregates as hardware.
	return nativeDiskBusLabel(bus) != ""
}

func nativeDiskBusLabel(bus uint16) string {
	switch bus {
	case 3:
		return "ATA"
	case 10:
		return "SAS"
	case 11:
		return "SATA"
	case 17:
		return "NVMe"
	case 18:
		return "SCM"
	case 19:
		return "UFS"
	default:
		return ""
	}
}

func diskReadInterval(previous, current diskReadBaseline) (uint64, float64, bool) {
	a, b := previous.counter, current.counter
	if current.identity == "" || current.identity != previous.identity || a.ReadBytes == nil || b.ReadBytes == nil ||
		*b.ReadBytes < *a.ReadBytes || a.Ticks == 0 || b.Ticks <= a.Ticks || a.TickHz == 0 || a.TickHz != b.TickHz {
		return 0, 0, false
	}
	// PERF_COUNTER_BULK_COUNT: (N1-N0) / ((T1-T0)/F).
	seconds := float64(b.Ticks-a.Ticks) / float64(b.TickHz)
	if seconds > (10 * time.Minute).Seconds() {
		return 0, 0, false
	}
	return *b.ReadBytes - *a.ReadBytes, seconds, true
}
