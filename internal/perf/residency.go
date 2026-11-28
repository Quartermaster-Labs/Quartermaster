package perf

import (
	"fmt"
	"sort"
	"strings"
)

// ResidencySnapshot is two readings of how much VRAM is held on the main
// adapter, taken together so they can be compared.
//
// They disagree, and that gap is the reason this exists. On an idle RX 7900 XTX
// (2026-11-28) the adapter-wide counter read 1955 MB in use while the
// per-process counters on the same adapter summed to 5098 MB, 3156 MB of it the
// desktop compositor (dwm, which also captures the screen for a streaming
// host). The free figure every placement is made against comes from the
// adapter-wide number, and loads planned to fit it were demoted into system
// memory (vramdemotion.go). Whether the per-process sum predicts those
// demotions is an open question; logging both at every spawn and every
// post-load check is how it gets answered. Nothing places against this yet.
//
// Per-process counters can count a surface shared between processes once per
// process (a window's buffers under both the app and dwm), so the sum is an
// upper bound on what is held, not a measurement of it.
type ResidencySnapshot struct {
	AdapterUsedMB int       // \GPU Adapter Memory\Dedicated Usage
	ProcSumMB     int       // \GPU Process Memory\Dedicated Usage, summed over every process
	Top           []GpuProc // largest holders, descending
}

// String renders the snapshot for a log line, e.g.
// "adapter 1955 MB used, processes 5098 MB (dwm 3156, explorer 226)".
func (r ResidencySnapshot) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "adapter %d MB used, processes %d MB", r.AdapterUsedMB, r.ProcSumMB)
	if len(r.Top) > 0 {
		b.WriteString(" (")
		for i, p := range r.Top {
			if i > 0 {
				b.WriteString(", ")
			}
			name := strings.TrimSuffix(p.Name, ".exe")
			if name == "" {
				name = fmt.Sprintf("pid %d", p.PID)
			}
			fmt.Fprintf(&b, "%s %d", name, p.MemMB)
		}
		b.WriteString(")")
	}
	return b.String()
}

// topHolders returns the n largest entries of byPid (MB), descending, ties by
// pid so the log line is stable. name resolves a pid and is called only for the
// n returned, since resolving every process on the desktop costs real time.
func topHolders(byPid map[int]int, n int, name func(pid int) string) []GpuProc {
	procs := make([]GpuProc, 0, len(byPid))
	for pid, mb := range byPid {
		if mb > 0 {
			procs = append(procs, GpuProc{PID: pid, MemMB: mb})
		}
	}
	sort.Slice(procs, func(i, j int) bool {
		if procs[i].MemMB != procs[j].MemMB {
			return procs[i].MemMB > procs[j].MemMB
		}
		return procs[i].PID < procs[j].PID
	})
	if len(procs) > n {
		procs = procs[:max(n, 0)]
	}
	for i := range procs {
		procs[i].Name = name(procs[i].PID)
	}
	return procs
}
