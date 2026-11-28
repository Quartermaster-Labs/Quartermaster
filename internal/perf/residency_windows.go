//go:build windows

package perf

import (
	"context"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ReadResidency reads the adapter-wide and per-process dedicated VRAM of the
// adapter with the most dedicated memory in use, which on a box with one
// discrete card and an iGPU is the discrete card. ok is false when PDH or
// either counter is unavailable. See ResidencySnapshot.
func ReadResidency(ctx context.Context, topN int) (ResidencySnapshot, bool) {
	aq, err := initPdhGpuMem()
	if err != nil {
		return ResidencySnapshot{}, false
	}
	adapters := aq.collect()
	aq.close()
	var luid LUID
	best := -1.0
	for l, v := range adapters {
		if v > best {
			luid, best = l, v
		}
	}
	if best < 0 {
		return ResidencySnapshot{}, false
	}

	pq, err := initPdhProcMem()
	if err != nil {
		return ResidencySnapshot{}, false
	}
	defer pq.close()
	bytesByPid := map[int]float64{}
	for _, it := range pq.collectRaw() {
		if it.Val <= 0 {
			continue
		}
		if l, ok := parsePdhLuid(it.Name); !ok || l != luid {
			continue
		}
		if pid, ok := parsePdhPid(it.Name); ok {
			bytesByPid[pid] += it.Val
		}
	}
	byPid := make(map[int]int, len(bytesByPid))
	var sum float64
	for pid, b := range bytesByPid {
		byPid[pid] = int(b / (1 << 20))
		sum += b
	}
	return ResidencySnapshot{
		AdapterUsedMB: int(best / (1 << 20)),
		ProcSumMB:     int(sum / (1 << 20)),
		Top:           topHolders(byPid, topN, exeNames(ctx)),
	}, true
}

// exeNames resolves pids from one toolhelp snapshot, which lists every process
// without opening any. gopsutil opens the process, and the desktop compositor
// (dwm, the largest holder this exists to name) is protected and refuses it.
// Falls back to gopsutil per pid when the snapshot cannot be taken.
func exeNames(ctx context.Context) func(pid int) string {
	names := map[int]string{}
	if snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0); err == nil {
		defer windows.CloseHandle(snap)
		var e windows.ProcessEntry32
		e.Size = uint32(unsafe.Sizeof(e))
		for err := windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
			names[int(e.ProcessID)] = windows.UTF16ToString(e.ExeFile[:])
		}
	}
	return func(pid int) string {
		if n, ok := names[pid]; ok {
			return n
		}
		return procName(ctx, pid)
	}
}
