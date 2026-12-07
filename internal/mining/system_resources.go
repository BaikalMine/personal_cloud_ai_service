package mining

// WindowsResourceDetails contains independent, best-effort Windows observations.
// An absent section means no rows were reported, not that usage was zero.
type WindowsResourceDetails struct {
	Volumes       []WindowsVolume         `json:"volumes,omitempty"`
	PhysicalDisks []WindowsPhysicalDisk   `json:"physical_disks,omitempty"`
	Workloads     []WindowsWorkloadMemory `json:"workloads,omitempty"`
}

// WindowsVolume is a fixed local volume with a drive letter (e.g. "C:").
type WindowsVolume struct {
	Drive      string `json:"drive"`
	Label      string `json:"label"`
	TotalBytes uint64 `json:"total_bytes"`
	FreeBytes  uint64 `json:"free_bytes"`
}

// WindowsPhysicalDisk is a Windows disk device, not a volume or process.
// DiskNumber is host-local and may be reassigned. The cumulative Windows
// counter can reset. The rate, delta and duration are present together only
// when computed from two valid samples of the same device.
type WindowsPhysicalDisk struct {
	DiskNumber          uint32   `json:"disk_number"`
	Bus                 string   `json:"bus,omitempty"`
	ReadBytesTotal      uint64   `json:"read_bytes_total"`
	ReadBytesPerSecond  *float64 `json:"read_bytes_per_second,omitempty"`
	ReadBytesDelta      *uint64  `json:"read_bytes_delta,omitempty"`
	ReadIntervalSeconds *float64 `json:"read_interval_seconds,omitempty"`
}

// WindowsWorkloadMemory sums measured processes in a fixed workload group.
// PrivateBytes is private commit, not resident RAM. WorkingSetBytes includes
// shared resident pages and can count them more than once. Neither is a share
// of host RAM to add across groups. The vm group is a host-side observation,
// not a measurement inside a guest.
type WindowsWorkloadMemory struct {
	Group           string  `json:"group"`
	ProcessCount    int     `json:"process_count"`
	PrivateBytes    *uint64 `json:"private_bytes,omitempty"`
	WorkingSetBytes *uint64 `json:"working_set_bytes,omitempty"`
}
