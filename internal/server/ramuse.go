package server

import (
	"os"

	"github.com/quartermaster-labs/quartermaster/internal/autogen"
)

// ramUse is what one load takes of system memory, for the editor and the model
// lists. EstRamGB alone does not answer that: it is the sizer's figure for what
// it MOVED off the card, so a model that sits on the card whole reads 0 while its
// process holds a gigabyte or two.
type ramUse struct {
	// OffloadGB is EstRamGB: layers or experts placed on the CPU, with their KV.
	OffloadGB float64 `json:"offloadGB"`
	// KvGB is the whole KV cache under --no-kv-offload, which EstRamGB leaves out.
	KvGB float64 `json:"kvGB"`
	// MmprojGB is the projector's weights under --no-mmproj-offload or --mmproj-host-weights.
	MmprojGB float64 `json:"mmprojGB"`
	// HostGB is what llama.cpp keeps in host memory on any GPU placement: the
	// token embedding, the attention masks, staging. HostMeasured: taken from
	// this model's own healthy loads (pinnedbaseline.go) and not the formula,
	// which is an upper bound (4.8 GB against a measured 1.5 on a 1M window).
	HostGB       float64 `json:"hostGB"`
	HostMeasured bool    `json:"hostMeasured,omitempty"`
	TotalGB      float64 `json:"totalGB"`
}

// ramUseOf adds the parts up. mmprojGB is the projector file's size when the
// launch keeps it in RAM, learnedMB the host memory measured on earlier loads.
// The prompt cache (--cache-ram) is not in it: that is a limit it may grow to,
// not something the load takes.
func ramUseOf(res autogen.EstimateResult, in autogen.EstimateInput, meta autogen.Metadata, mmprojGB float64, learnedMB int, learned bool) *ramUse {
	u := &ramUse{OffloadGB: res.EstRamGB, MmprojGB: mmprojGB}
	if in.CpuDevice {
		// Everything is in OffloadGB already, and there is no GPU to pin for.
		u.TotalGB = u.OffloadGB + u.MmprojGB
		return u
	}
	if in.KvInRam {
		u.KvGB = res.KvReserveGB
	}
	u.HostGB = autogen.PinnedHostGB(meta, res.Ctx, res.Ub, res.Ngl)
	// Only whole-GPU loads are measured; a partial one's host share is its layers.
	if learned && res.EstRamGB < wholeGpuRamGB && !in.KvInRam {
		u.HostGB, u.HostMeasured = float64(learnedMB)/1024, true
	}
	u.TotalGB = u.OffloadGB + u.KvGB + u.MmprojGB + u.HostGB
	return u
}

// fileGB is a file's size, 0 when there is none.
func fileGB(path string) float64 {
	if path == "" {
		return 0
	}
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return float64(fi.Size()) / (1 << 30)
}
