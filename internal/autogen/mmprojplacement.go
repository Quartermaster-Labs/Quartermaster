package autogen

// mmprojplacement.go covers the "hybrid" vision-projector placement: the
// projector's weights stay in (pinned) host RAM while the GPU does the encode.
// The other placements are "gpu" (weights and compute in VRAM), "ram"
// (--no-mmproj-offload, the CPU encodes) and "none" (no projector).
//
// --mmproj-host-weights exists only in patched llama.cpp builds, so hybrid is
// emitted only for a backend whose --help lists it.

import (
	"slices"

	"github.com/quartermaster-labs/quartermaster/internal/config"
)

const (
	// MmprojHybrid is the Override.Mmproj / VariantSpec.Mmproj value.
	MmprojHybrid = "hybrid"

	mmprojOffloadFlag   = "--mmproj-offload"
	mmprojNoOffloadFlag = "--no-mmproj-offload"
	// MmprojHostWeightsFlag only takes effect together with GPU offload.
	MmprojHostWeightsFlag = "--mmproj-host-weights"

	// mmprojHybridGB is the VRAM charged for a hybrid projector: its compute
	// buffer plus up to ~160 MiB of staging buffers, the weights staying on the
	// host. Flat on purpose. Engine-reported need, full GPU then hybrid without
	// staging, in MiB (RX 7900 XTX):
	//
	//	Glimmer 1.5    1902/329    Qwen2.5-VL 7B    1871/611
	//	Qwen4 35B      1147/301    Ministral 3 3B   1819/211
	//	Qwen3.8 27B    1202/326    Gemma 4 E2B      1105/163
	//	Qwen3-VL 8B    1647/540    Gemma 4 12B       377/168
	//
	// 800 MiB covers the largest (611 + 160 = 771). clipComputeBufferGB is not
	// used: it overshoots some projectors by more than a gigabyte.
	mmprojHybridGB = 800.0 / 1024
)

// SupportsMmprojHostWeights reports whether exe's --help lists
// --mmproj-host-weights. A --help that cannot be read is "no": the official
// builds do not have the flag, and an unknown flag kills llama-server at start.
func SupportsMmprojHostWeights(exe string) bool {
	return backendHasFlag(exe, MmprojHostWeightsFlag)
}

// MmprojPlacement applies the projector flags in toks on top of base ("gpu",
// "ram" or "hybrid") and returns the placement llama-server would run: the last
// of --mmproj-offload / --no-mmproj-offload wins, and --mmproj-host-weights
// turns a GPU placement into hybrid. For a whole argv pass "gpu" as base, which
// is llama-server's own default.
func MmprojPlacement(base string, toks []string) string {
	offload := base != "ram"
	host := base == MmprojHybrid
	for _, t := range toks {
		switch t {
		case mmprojOffloadFlag:
			offload = true
		case mmprojNoOffloadFlag:
			offload = false
		case MmprojHostWeightsFlag:
			host = true
		}
	}
	switch {
	case !offload:
		return "ram"
	case host:
		return MmprojHybrid
	}
	return "gpu"
}

// MmprojHybridVramGB is the VRAM a hybrid projector is charged.
func MmprojHybridVramGB() float64 { return mmprojHybridGB }

// placeMmproj gives a profile its projector at an already resolved pin, charging
// what that placement costs in VRAM. gpuGB is the charge for a GPU-resident one.
func (p *profile) placeMmproj(pin string, gpuGB float64) {
	p.Vision = true
	p.MmprojPin = pin
	switch pin {
	case "ram":
		p.CpuMmproj = true
	case MmprojHybrid:
		p.HybridMmproj = true
		p.MmprojGB = mmprojHybridGB
		p.Overhead += mmprojHybridGB
	default:
		p.MmprojGB = gpuGB
		p.Overhead += gpuGB
	}
}

// resolveMmprojPin turns a profile's requested placement into the one to size
// and emit. ov is the model override and v the profile's variant (nil for
// none), whose custom launch text decides together with the pin. Only a hybrid
// request, or text that itself carries --mmproj-host-weights, can change the
// pin, so every other launch is emitted as before. unsupported is called when a
// hybrid request falls back to "ram" (never to "gpu", which could overrun VRAM).
func resolveMmprojPin(pin string, ov Override, v *VariantSpec, exe string, unsupported func()) string {
	if pin == "none" {
		return pin
	}
	if v != nil {
		mergeInheritStrings(&ov, v)
	}
	toks, _ := config.SanitizeCommand(ov.CustomArgsText())
	// The user's own flag launches as typed, whatever --help says.
	own := slices.Contains(toks, MmprojHostWeightsFlag)
	if !own {
		if pin != MmprojHybrid {
			return pin
		}
		if !SupportsMmprojHostWeights(exe) {
			unsupported()
			pin = "ram"
		}
	}
	return MmprojPlacement(pin, toks)
}
