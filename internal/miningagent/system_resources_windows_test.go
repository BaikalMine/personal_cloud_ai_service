package miningagent

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"ai-access-gateway/internal/mining"
)

func TestWindowsResourceOutputPartialAndAllowlisted(t *testing.T) {
	const output = `{"volumes":[
{"drive":"z:","label":"Data\u001b","total_bytes":9007199254740993,"free_bytes":0},
{"drive":"C:","label":null,"total_bytes":100,"free_bytes":10},
{"drive":"F:","total_bytes":100,"free_bytes":101},
{"drive":"G:","total_bytes":100,"free_bytes":null},
{"drive":"\\\\host\\share","total_bytes":100,"free_bytes":40}]}`
	const processes = `{"processes":[{"name":"Python","private_bytes":30,"working_set_bytes":40},
{"name":"python#1","private_bytes":10,"working_set_bytes":20},
{"name":"PYTHON#1","private_bytes":10,"working_set_bytes":20},
{"name":"vmmemWSL","private_bytes":5,"working_set_bytes":60},
{"name":"ollama","private_bytes":0,"working_set_bytes":10},
{"name":"ollama-proxy","private_bytes":null,"working_set_bytes":20},
{"name":"python#untrusted","private_bytes":5000,"working_set_bytes":6000},
{"name":"private-filename","private_bytes":2000,"working_set_bytes":3000}]}`
	raw := strings.ReplaceAll(output, "\n", "") + "\n" + strings.ReplaceAll(processes, "\n", "") + "\n" + `{"devices":[`
	var baselines diskReadBaselines
	details := parseWindowsResourceOutput([]byte(raw), &baselines)
	if details == nil || len(details.Volumes) != 2 || len(details.PhysicalDisks) != 0 || len(details.Workloads) != 3 {
		t.Fatalf("unexpected details: %+v", details)
	}
	if details.Volumes[0].Drive != "C:" || details.Volumes[1] != (mining.WindowsVolume{Drive: "Z:", Label: "Data", TotalBytes: 9007199254740993}) {
		t.Fatalf("unexpected volumes: %+v", details.Volumes)
	}
	ollama, python, vm := details.Workloads[0], details.Workloads[1], details.Workloads[2]
	if ollama.Group != "ollama" || ollama.ProcessCount != 2 || ollama.PrivateBytes != nil || *ollama.WorkingSetBytes != 30 {
		t.Fatalf("incomplete private counter should be omitted: %+v", ollama)
	}
	if python.Group != "python" || python.ProcessCount != 2 || *python.PrivateBytes != 40 || *python.WorkingSetBytes != 60 {
		t.Fatalf("incorrect Python totals: %+v", python)
	}
	if vm.Group != "vm" || vm.ProcessCount != 1 || *vm.PrivateBytes != 5 || *vm.WorkingSetBytes != 60 {
		t.Fatalf("VM process was not kept separate: %+v", vm)
	}
}

func TestWindowsResourcePhysicalDiskCounters(t *testing.T) {
	const raw = `{"devices":[{"number":0,"bus":17,"identity":"local-id"},
{"number":1,"bus":15},{"number":2,"bus":14},{"number":3,"bus":16},{"number":4,"bus":1},{"number":5,"bus":8},
{"number":6,"bus":11},{"number":7,"bus":11},{"number":7,"bus":14},{"number":8,"bus":10}],
"disk_counters":[{"name":"0 C: D:","read_bytes":9007199254740993,"ticks":9000,"tick_hz":1000},
{"name":"1 E:","read_bytes":1},{"name":"2 F:","read_bytes":1},{"name":"3 G:","read_bytes":1},
{"name":"4 H:","read_bytes":1},{"name":"5 I:","read_bytes":1},{"name":"6 J:","read_bytes":1},
{"name":"6 K:","read_bytes":1},{"name":"7","read_bytes":1},{"name":"8","read_bytes":0},
{"name":"_Total","read_bytes":19},{"name":"D:","read_bytes":19},{"name":"9","read_bytes":19}]}`
	var baselines diskReadBaselines
	data := strings.ReplaceAll(raw, "\n", "")
	first := parseWindowsResourceOutput([]byte(data), &baselines)
	if first == nil || len(first.PhysicalDisks) != 2 {
		t.Fatalf("unexpected details: %+v", first)
	}
	disk, idle := first.PhysicalDisks[0], first.PhysicalDisks[1]
	if disk.DiskNumber != 0 || disk.ReadBytesTotal != 9007199254740993 || disk.ReadBytesPerSecond != nil ||
		disk.ReadBytesDelta != nil || disk.ReadIntervalSeconds != nil || idle.DiskNumber != 8 || idle.ReadBytesTotal != 0 {
		t.Fatalf("unexpected cumulative counters: %+v", first.PhysicalDisks)
	}
	second := strings.NewReplacer("9007199254740993", "9007199254741293", "9000", "39000").Replace(data)
	disk = parseWindowsResourceOutput([]byte(second), &baselines).PhysicalDisks[0]
	if disk.ReadBytesDelta == nil || *disk.ReadBytesDelta != 300 ||
		disk.ReadIntervalSeconds == nil || *disk.ReadIntervalSeconds != 30 ||
		disk.ReadBytesPerSecond == nil || *disk.ReadBytesPerSecond != 10 {
		t.Fatalf("unexpected interval counters: %+v", disk)
	}
	third := strings.Replace(second, "39000", "69000", 1)
	disk = parseWindowsResourceOutput([]byte(third), &baselines).PhysicalDisks[0]
	body, err := json.Marshal(disk)
	if err != nil || !bytes.Contains(body, []byte(`"read_bytes_delta":0`)) || !bytes.Contains(body, []byte(`"read_bytes_per_second":0`)) ||
		!bytes.Contains(body, []byte(`"read_interval_seconds":30`)) {
		t.Fatalf("zero-read interval must be represented, got %s (%v)", body, err)
	}
}

func TestWindowsResourceDiskIntervalRequiresComparableSamples(t *testing.T) {
	const (
		id = "one"
		hz = 10
	)
	makeBaseline := func(identity string, total, ticks, tickHz uint64) diskReadBaseline {
		return diskReadBaseline{identity: identity, counter: windowsDiskCounter{ReadBytes: &total, Ticks: ticks, TickHz: tickHz}}
	}
	previous := makeBaseline(id, 120, 100, hz)
	for _, current := range []diskReadBaseline{
		makeBaseline(id, 119, 110, hz),  // counter reset
		makeBaseline(id, 200, 100, hz),  // cached duplicate timestamp
		makeBaseline(id, 200, 99, hz),   // clock reset
		makeBaseline(id, 200, 110, 20),  // clock frequency changed
		makeBaseline("", 200, 110, hz),  // unidentified disk
		makeBaseline("2", 200, 110, hz), // device changed
		makeBaseline(id, 200, 6101, hz), // older than ten minutes
	} {
		if _, _, ok := diskReadInterval(previous, current); ok {
			t.Errorf("accepted incomparable sample: %+v", current)
		}
	}
}

func TestWindowsResourceCollectorKeepsBaseSample(t *testing.T) {
	base := mining.SystemMetrics{CPUPercent: 8, MemoryTotalBytes: 1024, GPUAvailable: true}
	readBase := func(context.Context) (mining.SystemMetrics, error) { return base, nil }
	failedProbe := func(context.Context) <-chan *mining.WindowsResourceDetails {
		result := make(chan *mining.WindowsResourceDetails, 1)
		result <- nil
		return result
	}
	sample, err := readWindowsSystemMonitorMetrics(context.Background(), readBase, failedProbe)
	if err != nil || sample != base {
		t.Fatalf("optional probe changed base sample: %+v, %v", sample, err)
	}
	data, err := json.Marshal(sample)
	if err != nil || bytes.Contains(data, []byte(`"windows"`)) {
		t.Fatalf("old payload shape changed: %s, %v", data, err)
	}

	unavailableGPU := mining.SystemMetrics{CPUPercent: 8, Message: "GPU unavailable"}
	result := make(chan *mining.WindowsResourceDetails, 1)
	details := &mining.WindowsResourceDetails{Volumes: []mining.WindowsVolume{{Drive: "C:", TotalBytes: 1024}}}
	result <- details
	sample, err = readWindowsSystemMonitorMetrics(context.Background(),
		func(context.Context) (mining.SystemMetrics, error) { return unavailableGPU, nil },
		func(context.Context) <-chan *mining.WindowsResourceDetails { return result },
	)
	if err != nil || sample.Windows != details || sample.Message != unavailableGPU.Message {
		t.Fatalf("missing GPU should not affect Windows detail: %+v, %v", sample, err)
	}
}

func TestWindowsResourceOutputLimit(t *testing.T) {
	var output boundedWindowsOutput
	_, err := io.Copy(&output, strings.NewReader(strings.Repeat("x", maxWindowsResourceOutput+1)))
	if err == nil || output.buffer.Len() != maxWindowsResourceOutput {
		t.Fatalf("expected capped output, got %d bytes, %v", output.buffer.Len(), err)
	}
}
