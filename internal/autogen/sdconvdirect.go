package autogen

import (
	"path/filepath"
	"strings"
)

// sd-server's --conv-direct (master-1106 and later) picks, per module, between
// ggml's im2col convolution and a direct/implicit-GEMM kernel, and defaults to
// auto. What auto MEANS depends on the backend (src/core/probe/conv_direct.cpp,
// sd_probe_conv_direct): on Vulkan it runs a timing AND output-correctness probe
// and turns the kernel off when the check fails, but on CUDA and ROCm it turns
// the kernel on whenever ggml reports implicit-GEMM support, with no check.
//
// On ROCm that unchecked kernel is wrong in the VAE decoder. Measured on an
// RX 7900 XTX (gfx1100), sd-server master-1154-3d0df00-rocm, HyperFlow H3 Flash,
// 1376x768x56: auto rendered a grid on the 16 px latent cell over the whole clip
// (periodic-grid score 5.37, where 1.0 is none). vae=off brought it to 1.78 and
// decoded FASTER (about 70 s against 96 s). Turning the diffusion module off as
// well changed nothing: the output was bit-identical, so only the VAE is touched.
// The Vulkan build's own probe reached the same verdict, turning conv3d off.
//
// CUDA is left alone: it takes the same unchecked branch upstream, but nothing
// has been measured wrong there, and the kernel is a speed win where it works.
const sdRocmConvDirect = "--conv-direct auto,vae=off"

// sdConvDirectLine is the --conv-direct line for an sd-server binary, or "" for
// none. Only a ROCm build that advertises the flag gets one: an older build
// rejects the unknown flag and exits at startup, and a Vulkan build already
// gets the right answer from its own probe. A user's own --conv-direct (or a
// legacy --vae-conv-direct / --diffusion-conv-direct) replaces this through the
// shared sdConvDirect knob in sdFlagTable.
func sdConvDirectLine(exe string) string {
	if !sdBackendIsRocm(exe) {
		return ""
	}
	if !backendHasFlag(exe, "--conv-direct") {
		return ""
	}
	return sdRocmConvDirect
}

// sdBackendIsRocm reads the binary's directories from the DEEPEST up, and the
// first one that names a runtime decides. classifyBackendRuntime on the whole
// path checks its ROCm markers first, anywhere in it, so a Vulkan build
// installed under a folder that happens to say "rocm" would read as ROCm. The
// installer names each build's own directory after its variant
// ("master-1154-3d0df00-vulkan"), and a hand-built tree names a parent
// ("build-hip/bin"), so nearest-first gets both right.
func sdBackendIsRocm(exe string) bool {
	dir := filepath.Dir(filepath.Clean(strings.TrimSpace(exe)))
	for {
		if rocm, known := classifyBackendRuntime("/" + filepath.Base(dir)); known {
			return rocm
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}
