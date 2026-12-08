package autogen

import "testing"

// The editor's offload slider at 0 (Auto off) must launch every expert on the
// GPU. cpuOffload 0 alone means auto, so before CpuOffloadPinned existed the
// saved pin read back as auto and the sizer put its own --n-cpu-moe back.
func TestRenderSoloCmd_CpuOffloadPinnedZero(t *testing.T) {
	meta := moeMtpMeta()
	s := Settings{TargetVramGB: 14, VramOverheadGB: 0.5, ComputeBufFactor: 1}
	s.applyDefaults()
	row := GgufRow{ID: "qwen4-35b-a3b-iq4_xs", BaseID: "qwen4-35b-a3b", FullPath: "/m/qwen4.gguf"}

	auto, err := RenderSoloCmd(s, meta, row, Override{Ctx: 65536})
	if err != nil {
		t.Fatal(err)
	}
	m := nCpuMoeRe.FindStringSubmatch(auto)
	if m == nil || m[1] == "0" {
		t.Fatalf("precondition: a 14 GB budget should make auto offload experts, got:\n%s", auto)
	}

	pinned, err := RenderSoloCmd(s, meta, row, Override{Ctx: 65536, CpuOffloadPinned: true})
	if err != nil {
		t.Fatal(err)
	}
	if m := nCpuMoeRe.FindStringSubmatch(pinned); m != nil && m[1] != "0" {
		t.Fatalf("cpuOffload 0 pinned still emitted --n-cpu-moe %s:\n%s", m[1], pinned)
	}
}
