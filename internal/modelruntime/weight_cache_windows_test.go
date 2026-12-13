//go:build windows

package modelruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func readPhysicalDiskBytes(t *testing.T) uint64 {
	t.Helper()
	command := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		"(Get-CimInstance Win32_PerfRawData_PerfDisk_PhysicalDisk | Where-Object Name -eq '_Total').DiskReadBytesPersec")
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW, HideWindow: true}
	value, err := command.Output()
	if err != nil {
		t.Fatal("physical disk counter unavailable:", err)
	}
	bytes, err := strconv.ParseUint(strings.TrimSpace(string(value)), 10, 64)
	if err != nil {
		t.Fatal("invalid physical disk counter:", err)
	}
	return bytes
}

func residentWeightSamples(weights *mappedWeights) (int, int) {
	type page struct{ address, flags uintptr }
	var samples []page
	for _, view := range weights.views {
		for off := 0; off < view.size; off += 32 << 20 {
			samples = append(samples, page{address: view.addr + uintptr(off)})
		}
	}
	if len(samples) == 0 {
		return 0, 0
	}
	proc := weightKernel.NewProc("K32QueryWorkingSetEx")
	ok, _, _ := proc.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&samples[0])),
		uintptr(len(samples))*unsafe.Sizeof(samples[0]))
	if ok == 0 {
		return 0, len(samples)
	}
	var resident int
	for _, sample := range samples {
		if sample.flags&1 != 0 {
			resident++
		}
	}
	return resident, len(samples)
}

// Opt-in, loopback-only test chat. No connection to the production GPU coordinator.
func TestWeightCacheRealChatCPU(t *testing.T) {
	executable := os.Getenv("WEIGHT_CACHE_TEST_OLLAMA")
	models := os.Getenv("WEIGHT_CACHE_TEST_MODELS")
	model := os.Getenv("WEIGHT_CACHE_TEST_MODEL")
	if executable == "" || models == "" || model == "" {
		t.Skip("set WEIGHT_CACHE_TEST_OLLAMA, WEIGHT_CACHE_TEST_MODELS and WEIGHT_CACHE_TEST_MODEL")
	}
	root, err := os.OpenRoot(models)
	if err != nil {
		t.Fatal(err)
	}
	_, weightBytes, err := readWeightLayers(root, model)
	root.Close()
	if err != nil || weightRAMAvailable() < weightRAMReserve+uint64(weightBytes) {
		t.Fatalf("weights unavailable or insufficient available RAM: %v", err)
	}
	config := fixtureConfig(t, t.TempDir())
	config.Executable, config.ModelsDirectory, config.ContextLength = executable, models, 4096
	config.StartupTimeout = 30 * time.Second
	r, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	baseCommand := r.command
	testHome := t.TempDir()
	r.command = func() *exec.Cmd {
		command := baseCommand()
		command.Env = append(command.Env, "CUDA_VISIBLE_DEVICES=-1", "ROCR_VISIBLE_DEVICES=-1",
			"GGML_VK_VISIBLE_DEVICES=-1", "OLLAMA_VULKAN=false", "OLLAMA_DEBUG=false",
			"OLLAMA_NOPRUNE=true", "USERPROFILE="+testHome, "HOME="+testHome)
		command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW, HideWindow: true}
		return command
	}
	r.weights.close()
	warmed := make(chan [2]int, 1)
	r.weights = newWeightCache(harnessWeightTTL, 5*time.Second, func(model string, old io.Closer, alive func() bool) (io.Closer, error) {
		next, err := warmWeightFiles(models, model, old, alive)
		if err == nil && old == nil {
			// Report from the cache goroutine before another event can release the view.
			resident, pages := residentWeightSamples(next.(*mappedWeights))
			select {
			case warmed <- [2]int{resident, pages}:
			default:
			}
		}
		return next, err
	}, func() bool { return weightRAMAvailable() >= weightRAMReserve }, nil)
	messages := []map[string]string{{"role": "user", "content": "Reply with the single word ALPHA."}}
	turn := func(n int) {
		t.Helper()
		before := readPhysicalDiskBytes(t)
		started := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		body, _ := json.Marshal(map[string]any{"model": model, "messages": messages,
			"max_tokens": 32, "temperature": 0, "reasoning_effort": "none"})
		var answer struct {
			Choices []struct{ Message struct{ Content string } }
		}
		result, err := r.ExecuteHTTP(ctx, HTTPRequest{Method: http.MethodPost, Path: "/v1/chat/completions",
			Body: body, ResponseLimit: 1 << 20, Retain: true}, func(status int, _ http.Header, data io.Reader) error {
			if status != 200 {
				_, _ = io.Copy(io.Discard, data)
				return fmt.Errorf("Ollama status %d", status)
			}
			payload, err := io.ReadAll(data)
			if err != nil {
				return err
			}
			return json.Unmarshal(payload, &answer)
		})
		var ps struct {
			Models []struct {
				VRAM int64 `json:"size_vram"`
			}
		}
		if err == nil {
			client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
			response, psErr := client.Get("http://" + config.Address + "/api/ps")
			if psErr != nil {
				t.Fatal(psErr)
			}
			psErr = json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&ps)
			response.Body.Close()
			if psErr != nil || len(ps.Models) != 1 || ps.Models[0].VRAM != 0 {
				t.Fatalf("test model did not stay CPU-only: %+v, %v", ps, psErr)
			}
		}
		stop, stopCancel := context.WithTimeout(context.Background(), 15*time.Second)
		stopped, stopErr := r.StopRetained(stop)
		stopCancel()
		elapsed := time.Since(started)
		after := readPhysicalDiskBytes(t)
		if err != nil || stopErr != nil || !stopped || !result.Retained || len(answer.Choices) != 1 {
			t.Fatalf("turn %d failed: result=%+v request=%v stop=%v confirmed=%v", n, result, err, stopErr, stopped)
		}
		if conn, err := net.DialTimeout("tcp4", config.Address, time.Second); err == nil {
			conn.Close()
			t.Fatal("the first Ollama process was not shut down")
		}
		if after < before {
			t.Fatal("physical read counter was reset")
		}
		diskRead := after - before
		t.Logf("turn %d: whole-host physical reads %.2f MiB; model %.2f GiB; request + stop %s",
			n, float64(diskRead)/(1<<20), float64(weightBytes)/(1<<30), elapsed.Round(time.Millisecond))
		if n == 2 && diskRead >= uint64(weightBytes)/20 {
			t.Fatalf("repeat used too much physical disk I/O to verify a RAM-backed reload: %d bytes", diskRead)
		}
		messages = append(messages, map[string]string{"role": "assistant", "content": answer.Choices[0].Message.Content})
	}
	turn(1)
	select {
	case counts := <-warmed:
		t.Logf("weight pages resident: %d of %d sampled", counts[0], counts[1])
		if counts[1] == 0 || counts[0] != counts[1] {
			t.Fatal("mapped weights were not fully resident at sampled offsets")
		}
	case <-time.After(2 * time.Minute):
		t.Fatal("weights were not cached")
	}
	messages = append(messages, map[string]string{"role": "user", "content": "Now reply with the single word BETA."})
	turn(2)
}
