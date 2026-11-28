package perf

import "testing"

func TestTopHolders_SortsTrimsAndNamesOnlyTheKept(t *testing.T) {
	byPid := map[int]int{10: 226, 20: 3156, 30: 0, 40: 226, 50: 101}
	var named []int
	got := topHolders(byPid, 3, func(pid int) string {
		named = append(named, pid)
		return map[int]string{20: "dwm.exe", 10: "explorer.exe"}[pid]
	})
	want := []GpuProc{{PID: 20, Name: "dwm.exe", MemMB: 3156}, {PID: 10, Name: "explorer.exe", MemMB: 226}, {PID: 40, MemMB: 226}}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
	if len(named) != 3 {
		t.Fatalf("resolved %d names, want only the 3 kept", len(named))
	}
	if n := len(topHolders(byPid, 0, func(int) string { return "" })); n != 0 {
		t.Fatalf("topN 0 kept %d", n)
	}
}

func TestResidencySnapshot_String(t *testing.T) {
	r := ResidencySnapshot{AdapterUsedMB: 1955, ProcSumMB: 5098, Top: []GpuProc{{PID: 1, Name: "dwm.exe", MemMB: 3156}, {PID: 7, MemMB: 90}}}
	if got, want := r.String(), "adapter 1955 MB used, processes 5098 MB (dwm 3156, pid 7 90)"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got, want := (ResidencySnapshot{AdapterUsedMB: 1, ProcSumMB: 2}).String(), "adapter 1 MB used, processes 2 MB"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
