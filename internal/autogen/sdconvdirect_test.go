package autogen

import (
	"path/filepath"
	"strings"
	"testing"
)

// fakeSdBackend is fakeBackend with a chosen install directory, because the
// conv-direct default keys on the path naming the ROCm or Vulkan build.
func fakeSdBackend(t *testing.T, dir string, flags ...string) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), dir, "sd-server.exe")
	backendHelpMu.Lock()
	backendHelpCache[exe] = flags
	backendHelpMu.Unlock()
	return exe
}

// ROCm's direct-conv VAE kernel is unchecked upstream and renders a latent-cell
// grid, so a ROCm build that knows the flag turns it off for the VAE. Vulkan
// probes its own kernels and an older build would refuse the flag, so neither
// gets it.
func TestSdConvDirect_RocmOnlyWhenAdvertised(t *testing.T) {
	rocm := fakeSdBackend(t, "master-1154-3d0df00-rocm", "--conv-direct")
	cases := []struct {
		name string
		exe  string
		want bool
	}{
		{"rocm, advertised", rocm, true},
		{"rocm, older build", fakeSdBackend(t, "master-1000-rocm"), false},
		{"vulkan, advertised", fakeSdBackend(t, "master-1154-3d0df00-vulkan", "--conv-direct"), false},
		{"cuda, advertised", fakeSdBackend(t, "master-1154-cuda", "--conv-direct"), false},
	}
	row := GgufRow{FullPath: `D:\models\flux.gguf`, SizeGB: 6.0}
	for _, c := range cases {
		s := Settings{SdServerExe: c.exe, TargetVramGB: 24, VramOverheadGB: 1, Threads: 4,
			Encoders: EncoderSet{FluxVae: "ae.safetensors", ClipL: "cl.safetensors", T5: "t5.gguf"}}
		cmd, _, _, _, _ := imageCmdLines(s, row, &Override{}, "flux", "flux1-dev", 0, videoInfo{})
		if got := strings.Contains(cmd.Effective, sdRocmConvDirect); got != c.want {
			t.Errorf("%s: emitted=%t want %t: %s", c.name, got, c.want, cmd.Effective)
		}
	}

	extra := extraImageCmdLines(Settings{SdServerExe: rocm, Threads: 4}, ExtraImageModel{
		Name: "h3-st", ModelPath: `D:\models\h3.safetensors`, ModelFlag: "--diffusion-model",
	})
	if !strings.Contains(extra.Effective, sdRocmConvDirect) {
		t.Errorf("hand-declared model on ROCm must get the default too: %s", extra.Effective)
	}
}

// A user's own conv choice, in the new spelling or either legacy one, replaces
// the generated default instead of sitting beside it: --conv-direct overrides
// the legacy flags inside sd-server, so leaving ours in would silently undo a
// --vae-conv-direct the user asked for.
func TestSdConvDirect_UserFlagReplacesDefault(t *testing.T) {
	s := Settings{SdServerExe: fakeSdBackend(t, "sd-rocm", "--conv-direct"), TargetVramGB: 24, VramOverheadGB: 1, Threads: 4,
		Encoders: EncoderSet{FluxVae: "ae.safetensors", ClipL: "cl.safetensors", T5: "t5.gguf"}}
	row := GgufRow{FullPath: `D:\models\flux.gguf`, SizeGB: 6.0}
	for _, custom := range []string{"--conv-direct off", "--vae-conv-direct", "--diffusion-conv-direct"} {
		cmd, _, _, _, _ := imageCmdLines(s, row, &Override{ExtraArgs: custom}, "flux", "flux1-dev", 0, videoInfo{})
		if strings.Contains(cmd.Effective, sdRocmConvDirect) {
			t.Errorf("custom %q: generated default must be suppressed: %s", custom, cmd.Effective)
		}
		if !strings.Contains(cmd.Effective, custom) {
			t.Errorf("custom %q missing from the command: %s", custom, cmd.Effective)
		}
	}
}

// The nearest directory that names a runtime decides, so a Vulkan build inside a
// "rocm"-named workspace stays Vulkan and a hand-built build-hip/bin is ROCm.
func TestSdBackendIsRocm_NearestDirectoryWins(t *testing.T) {
	for _, c := range []struct {
		exe  string
		want bool
	}{
		{`E:\qm\bin\sd-server\master-1154-3d0df00-rocm\sd-server.exe`, true},
		{`E:\qm\bin\sd-server\master-1154-3d0df00-vulkan\sd-server.exe`, false},
		{`E:\rocm-experiments\qm\bin\sd-server\master-1154-vulkan\sd-server.exe`, false},
		{`E:\src\stable-diffusion.cpp\build-hip\bin\sd-server.exe`, true},
		{`E:\src\stable-diffusion.cpp\build\bin\sd-server.exe`, false},
		{`sd-server`, false},
		{``, false},
	} {
		if got := sdBackendIsRocm(c.exe); got != c.want {
			t.Errorf("sdBackendIsRocm(%q) = %t, want %t", c.exe, got, c.want)
		}
	}
}
