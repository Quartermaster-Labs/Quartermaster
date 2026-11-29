package autogen

import (
	"strconv"
	"strings"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/config"
)

// HyperFlow H3 Flash is found by the tensor sd.cpp keys its two_time path on,
// and only on an H3 layout: the same name on anything else must not switch on
// an H3 schedule. Tensor names are the real ones from the published
// minimax_h3_fl2va_hyperflow_flash_14b gguf.
func TestReadTensorScan_HyperflowTwoTime(t *testing.T) {
	h3 := func(extra ...[]byte) tensorScan {
		recs := [][]byte{
			tensorInfo("video_patch_proj.weight", []uint64{96, 5376}, 0),
			tensorInfo("audio_patch_proj.weight", []uint64{32, 5376}, 0),
			tensorInfo("time_embedder.proj_in.weight", []uint64{256, 5376}, 0),
		}
		return scanTensors(t, append(recs, extra...)...)
	}

	flash := h3(tensorInfo("endpoint_time_embedder.proj_in.weight", []uint64{256, 5376}, 0))
	if flash.videoKind != VideoFamilyMinimaxH3 || !flash.videoTwoTime {
		t.Errorf("hyperflow: kind=%q twoTime=%v, want minimax_h3 + twoTime", flash.videoKind, flash.videoTwoTime)
	}
	if base := h3(); base.videoTwoTime {
		t.Error("base H3 has no endpoint embedder and must not read as two-time")
	}
	stray := scanTensors(t,
		tensorInfo("patchify_proj.weight", []uint64{128, 4096}, 0),
		tensorInfo("endpoint_time_embedder.proj_in.weight", []uint64{256, 4096}, 0))
	if stray.videoTwoTime {
		t.Error("endpoint embedder on a non-H3 layout must not switch on the H3 schedule")
	}
}

func hyperflowLines(t *testing.T, ov *Override) string {
	t.Helper()
	s := Settings{SdServerExe: "sd-server", TargetVramGB: 24, VramOverheadGB: 1, Threads: 4}
	row := GgufRow{FullPath: `D:\models\minimax_h3_fl2va_hyperflow_flash_14b-Q4_K_M.gguf`, SizeGB: 9.0}
	vid := videoInfo{Kind: VideoFamilyMinimaxH3, AudioOut: true, TwoTime: true}
	lines, _, _, _, _ := imageCmdLines(s, row, ov, "", "hyperflow-h3", 5120, vid)
	return lines.Effective
}

// The distilled checkpoint launches on its trained grid. --steps rides along
// only so /api/models reports 6 to the Video tab; --sigmas is what sd-server
// samples. The framing stays base H3's, so the compute overhead it is priced
// with stays honest.
func TestHyperflow_LaunchesOnDistilledSchedule(t *testing.T) {
	got := hyperflowLines(t, &Override{})
	for _, want := range []string{
		"--steps 6",
		"--sampling-method euler",
		"--sigmas hyperflow-h3-flash-6",
		"--cfg-scale 1",
		"--width 640",
		"--height 384",
		"--video-frames 56",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in: %s", want, got)
		}
	}
	if strings.Contains(got, "--flow-shift") {
		t.Errorf("the presets already carry shift 12; no --flow-shift: %s", got)
	}
}

// A step override re-picks the trained grid, and a count with no grid drops the
// preset rather than letting it silently override the user's number.
func TestHyperflow_StepOverrideRepicksGrid(t *testing.T) {
	for _, tc := range []struct {
		steps int
		want  string
	}{
		{4, "--sigmas hyperflow-h3-flash-4"},
		{8, "--sigmas hyperflow-h3-flash-8"},
		{10, ""},
	} {
		got := hyperflowLines(t, &Override{DefaultSteps: tc.steps})
		if tc.want == "" {
			if strings.Contains(got, "--sigmas") {
				t.Errorf("steps %d has no trained grid, --sigmas must go: %s", tc.steps, got)
			}
		} else if !strings.Contains(got, tc.want) {
			t.Errorf("steps %d: missing %q in: %s", tc.steps, tc.want, got)
		}
		if !strings.Contains(got, "--steps "+strconv.Itoa(tc.steps)) {
			t.Errorf("steps %d not emitted: %s", tc.steps, got)
		}
	}
}

// A hand-written --sigmas owns the knob: exactly one copy, the user's.
func TestHyperflow_CustomSigmasReplaceThePreset(t *testing.T) {
	got := hyperflowLines(t, &Override{CustomArgs: "--sigmas 1.0,0.9,0.5,0.0"})
	argv, err := config.SanitizeCommand(got)
	if err != nil {
		t.Fatalf("composed command does not split: %v", err)
	}
	var vals []string
	for i, a := range argv {
		if a == "--sigmas" && i+1 < len(argv) {
			vals = append(vals, argv[i+1])
		}
	}
	if len(vals) != 1 || vals[0] != "1.0,0.9,0.5,0.0" {
		t.Errorf("--sigmas values = %v, want exactly the custom one", vals)
	}
}

// Base H3 is untouched: no schedule pinned, because its few-step mode is a
// per-request LoRA a launch flag cannot see.
func TestHyperflow_BaseH3Unchanged(t *testing.T) {
	s := Settings{SdServerExe: "sd-server", TargetVramGB: 24, VramOverheadGB: 1, Threads: 4}
	row := GgufRow{FullPath: `D:\models\minimax_h3-Q4_K_M.gguf`, SizeGB: 8.0}
	lines, _, _, _, _ := imageCmdLines(s, row, &Override{DefaultSteps: 4}, "", "h3", 5120, videoInfo{Kind: VideoFamilyMinimaxH3, AudioOut: true})
	if strings.Contains(lines.Effective, "--sigmas") {
		t.Errorf("base H3 must never get a HyperFlow grid: %s", lines.Effective)
	}
}
