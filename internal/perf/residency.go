package perf

import (
	"fmt"
	"sort"
	"strings"
)

// ResidencySnapshot is the adapter-wide VRAM in use on the main adapter plus
// the processes holding the most of it, logged beside every spawn and every
// post-load demotion check (vramdemotion.go) so a demoted load can be read
// against what else was on the card. Nothing places against it.
//
// It deliberately carries no per-process SUM. The per-process counters count a
// surface shared between processes once per process (a window's buffers under
// both the app and dwm): on an RX 7900 XTX (2026-11-28) they summed to 26172 MB
// on a 24516 MB card with a model loaded, and 5098 MB against an adapter-wide
// 1955 MB at idle. The sum is no reading of what is held, so it cannot say how
// much of the card is really usable; the top holders are still worth naming.
type ResidencySnapshot struct {
	AdapterUsedMB int       // \GPU Adapter Memory\Dedicated Usage
	Top           []GpuProc // largest holders by \GPU Process Memory\Dedicated Usage, descending
}

// String renders the snapshot for a log line, e.g.
// "adapter 1955 MB used (dwm 3156, explorer 226)".
func (r ResidencySnapshot) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "adapter %d MB used", r.AdapterUsedMB)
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
