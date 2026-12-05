package autogen

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The fixture tensors are F32 (4 bytes/elem): a {128, 1<<21} table is 1 GiB,
// a {512, 1<<19} expert block 1 GiB. Shards are padded to size with Truncate,
// which stays sparse (CI ran out of memory once on writing real bytes).
const hostTableTestGiB = 1 << 30

func padGguf(t *testing.T, path string, size int64) {
	t.Helper()
	if err := os.Truncate(path, size); err != nil {
		t.Fatal(err)
	}
}

func closeTo(a, b float64) bool { return math.Abs(a-b) < 0.01 }

var hostTableKVs = [][2]any{
	{"general.architecture", "qwen4exp"},
	{"qwen4exp.block_count", 4},
	{"qwen4exp.embedding_length", 128},
	{"qwen4exp.expert_count", 8},
}

// unsloth's Qwen4-35B-A3B keeps the n-gram table alone in the last shard of a
// split set. Reading shard 1 must still find it, keep it out of the device
// size and count it as host weights.
func TestReadGgufMetadata_HostTableInLaterShard(t *testing.T) {
	dir := t.TempDir()
	s1 := filepath.Join(dir, "Qwen4-35B-A3B-IQ4_XS-00001-of-00002.gguf")
	s2 := filepath.Join(dir, "Qwen4-35B-A3B-IQ4_XS-00002-of-00002.gguf")
	writeGgufKVsTensors(t, s1, hostTableKVs, []ggufTensor{
		{"token_embd.weight", []uint64{128, 1024}},
		{"blk.0.ffn_up_exps.weight", []uint64{512, 1 << 19}},
	})
	writeGgufKVsTensors(t, s2, nil, []ggufTensor{{hostTableTensor, []uint64{128, 1 << 21}}})
	padGguf(t, s1, 2*hostTableTestGiB)
	padGguf(t, s2, hostTableTestGiB)

	m, err := ReadGgufMetadata(s1)
	if err != nil {
		t.Fatal(err)
	}
	if !closeTo(m.HostWeightsGB, 1) || !closeTo(m.FileSizeGB, 2) {
		t.Fatalf("host=%g size=%g, want host 1 and size 2 (3 GiB set minus the table)", m.HostWeightsGB, m.FileSizeGB)
	}

	// Mid-download the second shard does not exist under its final name yet:
	// nothing to subtract, and the set is shard 1 alone.
	if err := os.Rename(s2, s2+".part"); err != nil {
		t.Fatal(err)
	}
	m, err = ReadGgufMetadata(s1)
	if err != nil {
		t.Fatal(err)
	}
	if m.HostWeightsGB != 0 || !closeTo(m.FileSizeGB, 2) {
		t.Fatalf("mid-download host=%g size=%g, want 0 and 2", m.HostWeightsGB, m.FileSizeGB)
	}
}

// In a single file the table comes out of the size AND out of the expert
// share's denominator: the share has to describe the bytes it is multiplied
// against (FileSizeGB), or the sizer under-charges the experts.
func TestReadGgufMetadata_HostTableSameFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "gemma-3n-E4B-Q8_0.gguf")
	writeGgufKVsTensors(t, p, hostTableKVs, []ggufTensor{
		{"blk.0.attn_q.weight", []uint64{512, 1 << 19}},
		{"blk.0.ffn_up_exps.weight", []uint64{512, 1 << 19}},
		{hostTableTensor, []uint64{128, 1 << 21}},
	})
	padGguf(t, p, 3*hostTableTestGiB)

	m, err := ReadGgufMetadata(p)
	if err != nil {
		t.Fatal(err)
	}
	if !closeTo(m.HostWeightsGB, 1) || !closeTo(m.FileSizeGB, 2) {
		t.Fatalf("host=%g size=%g, want 1 and 2", m.HostWeightsGB, m.FileSizeGB)
	}
	if !closeTo(m.ExpertWeightShare, 0.5) {
		t.Fatalf("expert share %g, want 0.5 (table excluded from the denominator)", m.ExpertWeightShare)
	}
}

// A shard finishing its download must invalidate the cached metadata even
// though shard 1 is untouched.
func TestReadGgufMetadataCached_LaterShardInvalidates(t *testing.T) {
	dir := t.TempDir()
	s1 := filepath.Join(dir, "Cache-Probe-Q4_K-00001-of-00002.gguf")
	s2 := filepath.Join(dir, "Cache-Probe-Q4_K-00002-of-00002.gguf")
	writeGgufKVsTensors(t, s1, hostTableKVs, []ggufTensor{{"token_embd.weight", []uint64{128, 1024}}})
	padGguf(t, s1, hostTableTestGiB)
	if m, err := ReadGgufMetadataCached(s1); err != nil || m.HostWeightsGB != 0 {
		t.Fatalf("before: host=%g err=%v", m.HostWeightsGB, err)
	}
	writeGgufKVsTensors(t, s2, nil, []ggufTensor{{hostTableTensor, []uint64{128, 1 << 21}}})
	padGguf(t, s2, hostTableTestGiB)
	m, err := ReadGgufMetadataCached(s1)
	if err != nil || !closeTo(m.HostWeightsGB, 1) {
		t.Fatalf("after the shard landed: host=%g err=%v, want 1", m.HostWeightsGB, err)
	}
}

// A whole-GPU placement normally drops mmap (--load-mode none). With a host
// table it must not: llama's --lazy-mode needs mmap to leave the table on disk.
func TestBuildCmdLines_HostTableKeepsMmap(t *testing.T) {
	base := Metadata{Architecture: "qwen4exp", BlockCount: 41}
	if got := joinCmdMeta(Settings{}, base, nil); !strings.Contains(got, "--load-mode none") {
		t.Fatalf("fixture: a whole-GPU load without a table should drop mmap: %s", got)
	}
	withTable := base
	withTable.HostWeightsGB = 10.7
	if got := joinCmdMeta(Settings{}, withTable, nil); strings.Contains(got, "--load-mode") {
		t.Fatalf("a host table must keep mmap (load-mode auto): %s", got)
	}
	if got := joinCmdMeta(Settings{}, withTable, &Override{Mmap: "off"}); !strings.Contains(got, "--load-mode none") {
		t.Fatalf("an explicit mmap off still wins: %s", got)
	}
}

// The planner never charges the table to VRAM; RAM carries it only when llama
// keeps it resident (at or below the 4 GiB lazy threshold).
func TestGetLoadPlan_HostTable(t *testing.T) {
	meta := Metadata{Path: "/m.gguf", FileSizeGB: 19.1, BlockCount: 41, IsMoE: true, ExpertWeightShare: 0.9}
	opt := PlanOptions{TargetVramGB: 23, KvCacheReserveGB: 1, CudaOverheadGB: 0.5, kvReserveSet: true, cudaSet: true}

	meta.HostWeightsGB = 10.7
	p, err := GetLoadPlan(meta, opt)
	if err != nil {
		t.Fatal(err)
	}
	if p.Ngl != 99 || p.NCpuMoe != 0 || p.EstRamGB != 0 {
		t.Fatalf("lazy table: ngl=%d ncpumoe=%d ram=%g, want a whole-GPU plan with no resident RAM", p.Ngl, p.NCpuMoe, p.EstRamGB)
	}

	meta.HostWeightsGB = 2
	p, err = GetLoadPlan(meta, opt)
	if err != nil {
		t.Fatal(err)
	}
	if p.NCpuMoe != 0 || !closeTo(p.EstRamGB, 2) {
		t.Fatalf("resident table: ncpumoe=%d ram=%g, want 0 and 2", p.NCpuMoe, p.EstRamGB)
	}
}
