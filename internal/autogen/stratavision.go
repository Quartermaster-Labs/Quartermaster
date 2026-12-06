package autogen

// Pictures for a Strata model, read on the CPU.
//
// Strata reads an image with a separate program beside its engine
// (strata-vision), configured by the run config's "vision" section; the server
// appends --vision to the engine itself. Setup writes that section only when it
// was run with pictures on, so a model installed without them has none, even
// when the projector sits in the models folder. QM then authors the section in
// the run config copy it launches (internal/server/strataconfig.go): the CPU
// reader, which takes RAM and no VRAM, the way Strata's own setup configures
// it for a GGUF model. The GPU reader is not offered: the expert cache already
// takes every MiB QM grants a Strata model.

import (
	"os"
	"strings"
)

// strataVisionOverheadGB is the CPU reader's RAM beyond the projector file:
// Strata puts the resident reader at about 1.05 GB with a 0.84 GiB projector.
const strataVisionOverheadGB = 0.25

// strataVisionGpuMiB is the GPU reader's whole need of the card at its default
// image limit (1024 tokens): Strata's own planning figure (READER_NEEDS_MIB,
// strata_control/reader_room.py; 1,342 MiB measured on an R9700 and an A6000).
const strataVisionGpuMiB = 1536.0

// StrataVisionOnGPU is whether an override puts a Strata model's picture
// reader on the GPU: the same mmproj: gpu pin a llama model's projector takes.
// Blank and "ram" keep the CPU reader.
func StrataVisionOnGPU(ov *Override) bool {
	return ov != nil && strings.EqualFold(strings.TrimSpace(ov.Mmproj), "gpu")
}

// strataProjector is the projector QM wires into a Strata model's derived run
// config, "" when none. Nothing is authored when the run config has its own
// "vision" section (setup's choice stands), when the model's override sets
// mmproj: none, or when the run config names no --native gguf (the reader
// loads it beside the projector). An override's mmprojFile names the file
// outright; otherwise the projector is borrowed from a discovered gguf row of
// the same model: same arch, embedding width and (when both carry one) vocab,
// with the projector's output width equal to that embedding width. Block count
// is not compared: Strata's native trunk drops the MTP block (40 of Qwen4's 41).
func strataProjector(m StrataModel, ov *Override, rows []GgufRow) string {
	if m.HasVision || m.Native == "" {
		return ""
	}
	if ov != nil {
		if strings.EqualFold(strings.TrimSpace(ov.Mmproj), NoneSentinel) {
			return ""
		}
		if f := strings.TrimSpace(ov.MmprojFile); f != "" && !strings.EqualFold(f, NoneSentinel) {
			return f
		}
	}
	return strataProjectorFrom(m.Native, rows, ReadGgufMetadataCached)
}

// strataProjectorFrom is the row search of strataProjector over an injectable
// header reader, so it can be tested without real gguf headers.
func strataProjectorFrom(native string, rows []GgufRow, readMeta func(string) (Metadata, error)) string {
	nm, err := readMeta(native)
	if err != nil || nm.Architecture == "" || nm.EmbeddingLength <= 0 {
		return ""
	}
	for _, r := range rows {
		if r.MmprojPath == "" || r.skipsGgufPipeline() {
			continue
		}
		rm, err := readMeta(r.FullPath)
		if err != nil || !strings.EqualFold(rm.Architecture, nm.Architecture) || rm.EmbeddingLength != nm.EmbeddingLength {
			continue
		}
		if rm.VocabSize > 0 && nm.VocabSize > 0 && rm.VocabSize != nm.VocabSize {
			continue
		}
		pm, err := readMeta(r.MmprojPath)
		if err != nil || pm.VisionProjectionDim != nm.EmbeddingLength {
			continue
		}
		return r.MmprojPath
	}
	return ""
}

// strataVisionRamGB is the RAM the reader adds to a Strata model's estimate:
// on the CPU the projector file plus the reader's own overhead, on the GPU the
// overhead alone (the projector lives in VRAM). 0 when the file cannot be
// read, which also means the reader would not start.
func strataVisionRamGB(mmproj string, gpu bool) float64 {
	st, err := os.Stat(mmproj)
	if err != nil {
		return 0
	}
	if gpu {
		return strataVisionOverheadGB
	}
	return float64(st.Size())/gib + strataVisionOverheadGB
}
