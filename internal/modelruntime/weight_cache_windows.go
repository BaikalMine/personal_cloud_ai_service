//go:build windows

package modelruntime

import (
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	weightKernel    = windows.NewLazySystemDLL("kernel32.dll")
	weightMemStatus = weightKernel.NewProc("GlobalMemoryStatusEx")
	weightPrefetch  = weightKernel.NewProc("PrefetchVirtualMemory")
)

type weightMemoryStatus struct {
	length, load                                                                              uint32
	total, available, pageFile, availablePageFile, virtual, availableVirtual, extendedVirtual uint64
}

func weightRAMAvailable() uint64 {
	status := weightMemoryStatus{length: uint32(unsafe.Sizeof(weightMemoryStatus{}))}
	ok, _, _ := weightMemStatus.Call(uintptr(unsafe.Pointer(&status)))
	if ok == 0 {
		return 0
	}
	return status.available
}

type mappedWeight struct {
	addr uintptr
	size int
}

type mappedWeights struct {
	layers []weightLayer
	views  []mappedWeight
	sample byte
}

func (m *mappedWeights) Close() error {
	for _, view := range m.views {
		_ = windows.UnmapViewOfFile(view.addr)
	}
	m.views = nil
	return nil
}

type weightMemoryRange struct {
	address uintptr
	length  uintptr
}

// The address is an OS-owned file view, not a pointer into the Go heap.
//
//go:nocheckptr
func touchWeightRange(address uintptr, size, pageSize int) (value byte, err error) {
	previous := debug.SetPanicOnFault(true)
	defer func() {
		debug.SetPanicOnFault(previous)
		if recover() != nil {
			err = errWeightCache
		}
	}()
	data := unsafe.Slice((*byte)(unsafe.Pointer(address)), size)
	for i := 0; i < len(data); i += pageSize {
		value ^= data[i]
	}
	return value, nil
}

func warmWeightFiles(models, model string, current io.Closer, alive func() bool) (io.Closer, error) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		return nil, errWeightCache
	}
	root, err := os.OpenRoot(models)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	layers, bytes, err := readWeightLayers(root, model)
	if err != nil {
		return nil, err
	}
	if existing, ok := current.(*mappedWeights); ok {
		if slices.Equal(existing.layers, layers) {
			return existing, nil
		}
		// Do not retain both generations of a mutable model tag.
		_ = existing.Close()
	}
	if weightRAMAvailable() < weightRAMReserve+uint64(bytes) {
		return nil, errWeightCache
	}
	cache := &mappedWeights{layers: layers}
	success := false
	defer func() {
		if !success {
			_ = cache.Close()
		}
	}()
	pageSize := os.Getpagesize()
	const chunk = 32 << 20
	prefetch := weightPrefetch.Find() == nil
	for _, layer := range layers {
		if !alive() {
			return nil, errWeightCache
		}
		file, err := root.Open(filepath.Join("blobs", strings.Replace(layer.Digest, ":", "-", 1)))
		if err != nil {
			return nil, err
		}
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() != layer.Size {
			file.Close()
			return nil, errWeightCache
		}
		mapping, err := windows.CreateFileMapping(windows.Handle(file.Fd()), nil, windows.PAGE_READONLY, 0, 0, nil)
		file.Close()
		if err != nil {
			return nil, err
		}
		addr, err := windows.MapViewOfFile(mapping, windows.FILE_MAP_READ, 0, 0, uintptr(layer.Size))
		_ = windows.CloseHandle(mapping)
		if err != nil {
			return nil, err
		}
		view := mappedWeight{addr: addr, size: int(layer.Size)}
		cache.views = append(cache.views, view)
		for offset := 0; offset < view.size; offset += chunk {
			if !alive() || weightRAMAvailable() < weightRAMReserve {
				return nil, errWeightCache
			}
			size := min(chunk, view.size-offset)
			r := weightMemoryRange{address: addr + uintptr(offset), length: uintptr(size)}
			if prefetch {
				_, _, _ = weightPrefetch.Call(uintptr(windows.CurrentProcess()), 1, uintptr(unsafe.Pointer(&r)), 0)
			}
			sample, err := touchWeightRange(r.address, size, pageSize)
			if err != nil {
				return nil, err
			}
			cache.sample ^= sample
		}
	}
	success = true
	return cache, nil
}
