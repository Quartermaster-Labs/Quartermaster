package server

// Wire types for the -generate config editor: the JSON shapes the cogwheel
// modal exchanges with the server, and the conversions between them and
// autogen's Override/VariantSpec. Sparse by design — a zero field means "not
// given, keep auto-computing it", which is why every apply* helper tests for
// the zero value before writing.

import (
	"strings"

	"github.com/quartermaster-labs/quartermaster/internal/autogen"
)

// variantDTO is the JSON shape of one named custom variant. It carries every
// VariantSpec field the UI can edit so a save round-trips them instead of
// dropping file-defined knobs (e.g. judge's ctxCheckpoints:0 / dry:false).
type variantDTO struct {
	Name string `json:"name"`
	// Backend is the registry entry id to launch with ("" => inherit / auto-pick).
	// Lets a script (e.g. a bench) render a one-off cmd against a specific backend
	// build without persisting a per-model override.
	Backend        string  `json:"backend"`
	Ctx            int     `json:"ctx"`
	VramTargetGB   float64 `json:"vramTargetGB"`
	KvK            string  `json:"kvK"`
	KvV            string  `json:"kvV"`
	Spec           string  `json:"spec"`
	ReasoningFmt   string  `json:"reasoningFmt"`
	Ub             int     `json:"ub"`
	Dry            *bool   `json:"dry"`
	CtxCheckpoints *int    `json:"ctxCheckpoints"`
	Unlisted       bool    `json:"unlisted"`
	// PreserveThinking: nil => on (Qwen3.6 default), false => disabled.
	PreserveThinking *bool `json:"preserveThinking"`
	// SlotCache: nil => inherit the model-wide flag, true/false => explicit.
	SlotCache *bool `json:"slotCache"`
	// 0 => the model's.
	ListenPort       int `json:"listenPort"`
	ConcurrencyLimit int `json:"concurrencyLimit"`
	// StripParams ("none" drops the model's list) and SetParams, laid over the
	// model's. SetParams is text, one `name: value` per line.
	StripParams string `json:"stripParams"`
	SetParams   string `json:"setParams"`
	// Engine knobs (variant carries the full launch shape; zero/empty => inherit).
	KvInRam    bool   `json:"kvInRam"`
	CpuOffload int    `json:"cpuOffload"`
	FlashAttn  string `json:"flashAttn"`
	Mmap       string `json:"mmap"`
	Mlock      bool   `json:"mlock"`
	Threads    int    `json:"threads"`
	Parallel   int    `json:"parallel"`
	CustomArgs string `json:"customArgs"`
	ExtraArgs  string `json:"extraArgs"`
	// Env is NAME=VALUE lines layered on top of the model's ("none" drops them).
	Env              string `json:"env"`
	ChatTemplateFile string `json:"chatTemplateFile"`
	// MmprojFile pins the projector path; empty inherits the model-wide value,
	// autogen.NoneSentinel falls back to discovery. See autogen.Override.
	MmprojFile string `json:"mmprojFile"`
	// NgramFile pins the n-gram table (--ple); empty inherits the model-wide
	// value, autogen.NoneSentinel emits no --ple. NgramIo is "" | "disk" | "ram".
	// See autogen.Override.
	NgramFile string `json:"ngramFile"`
	NgramIo   string `json:"ngramIo"`
	// Mmproj places this variant's image projector; see
	// autogen.VariantSpec.Mmproj.
	Mmproj string `json:"mmproj"`
	// Sampler / speculative sub-knobs (Dry on/off is the *bool field above).
	DryMultiplier    float64 `json:"dryMultiplier"`
	DryBase          float64 `json:"dryBase"`
	DryAllowedLength int     `json:"dryAllowedLength"`
	// Sampler defaults; null => inherit the model-wide value. Pointers because 0
	// is a real setting for each (greedy temp, min-p off), not "unset".
	Temp             *float64 `json:"temp"`
	TopK             *int     `json:"topK"`
	TopP             *float64 `json:"topP"`
	MinP             *float64 `json:"minP"`
	PresencePenalty  *float64 `json:"presencePenalty"`
	SpecDraftNMax    int      `json:"specDraftNMax"`
	SpecDefault      bool     `json:"specDefault"`
	SpecNgramSizeN   int      `json:"specNgramSizeN"`
	SpecNgramSizeM   int      `json:"specNgramSizeM"`
	SpecNgramMinHits int      `json:"specNgramMinHits"`
	// Advanced / power-user knobs; zero/empty => inherit the model-wide value.
	ThreadsBatch         int     `json:"threadsBatch"`
	Prio                 int     `json:"prio"`
	DirectIo             bool    `json:"directIo"`
	NoOpOffload          bool    `json:"noOpOffload"`
	NoRepack             bool    `json:"noRepack"`
	KvKDraft             string  `json:"kvKDraft"`
	KvVDraft             string  `json:"kvVDraft"`
	KvSwa                string  `json:"kvSwa"`
	CacheReuse           int     `json:"cacheReuse"`
	CacheRamMB           int     `json:"cacheRamMB"`
	CacheIdleSlots       string  `json:"cacheIdleSlots"`
	SwaFull              bool    `json:"swaFull"`
	CheckpointMinStep    int     `json:"checkpointMinStep"`
	ContextShift         string  `json:"contextShift"`
	SpecDraftNMin        int     `json:"specDraftNMin"`
	SlotPromptSimilarity float64 `json:"slotPromptSimilarity"`
	RopeScaling          string  `json:"ropeScaling"`
	RopeScale            float64 `json:"ropeScale"`
	RopeFreqBase         float64 `json:"ropeFreqBase"`
	YarnOrigCtx          int     `json:"yarnOrigCtx"`
	SplitMode            string  `json:"splitMode"`
	TensorSplit          string  `json:"tensorSplit"`
	MainGpu              int     `json:"mainGpu"`
	OverrideTensor       string  `json:"overrideTensor"`
	// Image (sd-server) knobs; empty => inherit the model-wide override.
	VaePath         string  `json:"vaePath"`
	ClipLPath       string  `json:"clipLPath"`
	ClipGPath       string  `json:"clipGPath"`
	T5Path          string  `json:"t5Path"`
	TextEncoderPath string  `json:"textEncoderPath"`
	AudioVaePath    string  `json:"audioVaePath"`
	OffloadToCpu    string  `json:"offloadToCpu"`
	TeOnCpu         string  `json:"teOnCpu"`
	VaeOnCpu        string  `json:"vaeOnCpu"`
	RefEdit         string  `json:"refEdit"`
	VaeTiling       string  `json:"vaeTiling"`
	TemporalTiling  string  `json:"temporalTiling"`
	StreamLayers    string  `json:"streamLayers"`
	DiffusionFa     string  `json:"diffusionFa"`
	DefaultSteps    int     `json:"defaultSteps"`
	DefaultCfg      float64 `json:"defaultCfg"`
	DefaultSampler  string  `json:"defaultSampler"`
	DefaultWidth    int     `json:"defaultWidth"`
	DefaultHeight   int     `json:"defaultHeight"`
	DefaultFrames   int     `json:"defaultFrames"` // video only, like fps
	DefaultFps      int     `json:"defaultFps"`
	// Strata knobs (a Strata model's variant); empty/0 => inherit the model's.
	StrataKv         string  `json:"strataKv,omitempty"`
	StrataMtp        string  `json:"strataMtp,omitempty"`
	StrataSpec       int     `json:"strataSpec,omitempty"`
	StrataPrefill    string  `json:"strataPrefill,omitempty"`
	StrataRamKeepGiB float64 `json:"strataRamKeepGiB,omitempty"`
	StrataKvResident int     `json:"strataKvResident,omitempty"`
}

// overrideDTO is the curated JSON shape of a per-model override (the cogwheel
// fields) plus its named variants.
type overrideDTO struct {
	// Backend is the registry entry id this model launches with ("" => auto-pick
	// the class default). Its kind selects which knobs below apply.
	Backend string `json:"backend"`
	// vllm knobs (kind "vllm"): gpu-memory-utilization, tensor-parallel-size, and
	// the base-model tokenizer. --max-model-len comes from Ctx when set, else it
	// is sized against the VRAM budget.
	VllmGpuUtil        float64 `json:"vllmGpuUtil"`
	VllmTensorParallel int     `json:"vllmTensorParallel"`
	VllmTokenizer      string  `json:"vllmTokenizer"`
	VllmToolParser     string  `json:"vllmToolParser"`
	Ctx                int     `json:"ctx"`
	KvK                string  `json:"kvK"`
	KvV                string  `json:"kvV"`
	KvInRam            bool    `json:"kvInRam"`
	VramTargetGB       float64 `json:"vramTargetGB"`
	CpuOffload         int     `json:"cpuOffload"`
	// CpuOffloadPinned: cpuOffload 0 means "every layer on GPU", not auto.
	CpuOffloadPinned bool `json:"cpuOffloadPinned"`
	// Device "" or "gpu" runs normally, "cpu" runs on the CPU only. SwapGroup picks the
	// admission pool: "" follows Device, "gpu" or "cpu". Model-wide, not per variant.
	Device    string `json:"device,omitempty"`
	SwapGroup string `json:"swapGroup,omitempty"`
	// Strata knobs (a Strata model; autogen.Override has the meanings). Ctx and
	// VramTargetGB apply to it as well.
	StrataKv         string  `json:"strataKv,omitempty"`
	StrataMtp        string  `json:"strataMtp,omitempty"`
	StrataSpec       int     `json:"strataSpec,omitempty"`
	StrataPrefill    string  `json:"strataPrefill,omitempty"`
	StrataRamKeepGiB float64 `json:"strataRamKeepGiB,omitempty"`
	StrataKvResident int     `json:"strataKvResident,omitempty"`
	// Mmproj places the vision twin's CLIP projector: "" auto | "gpu" | "ram"
	// (--no-mmproj-offload) | "hybrid" (--mmproj-host-weights, see
	// modelConfigResp.MmprojHybridSupported) | "none" (no twin at all).
	Mmproj          string `json:"mmproj"`
	Spec            string `json:"spec"`
	ReasoningFmt    string `json:"reasoningFmt"`
	ReasoningBudget int    `json:"reasoningBudget"`
	FlashAttn       string `json:"flashAttn"`
	Mmap            string `json:"mmap"`
	Mlock           bool   `json:"mlock"`
	Threads         int    `json:"threads"`
	Parallel        int    `json:"parallel"`
	Ub              int    `json:"ub"`
	// CustomArgs is the user's verbatim launch-argument text; CustomArgsOff keeps
	// it in the sidecar without applying it (the editor's enable toggle).
	CustomArgs    string `json:"customArgs"`
	CustomArgsOff bool   `json:"customArgsOff"`
	ExtraArgs     string `json:"extraArgs"`
	// Env is the model's launch environment, NAME=VALUE per line, merged over
	// the backend row's (see autogen/env.go).
	Env              string `json:"env"`
	ChatTemplateFile string `json:"chatTemplateFile"`
	MmprojFile       string `json:"mmprojFile"`
	// NgramFile / NgramIo: the Qwen4 n-gram table (--ple) and where it lives
	// while loaded. See autogen.Override.
	NgramFile string `json:"ngramFile"`
	NgramIo   string `json:"ngramIo"`
	// Loras are the LoRA adapters bound into this model at spawn, one
	// --lora/--lora-scaled each. Model-wide only, with no variantDTO twin:
	// variants inherit the list for free through the struct copy in the merge,
	// and a per-variant adapter set would mean a second llama-server process
	// holding a second copy of the same base weights, which is the arrangement
	// coexistence groups already cover better.
	Loras    []loraRefDTO `json:"loras"`
	Unlisted bool         `json:"unlisted"`
	Skip     bool         `json:"skip"`
	// ListenPort also serves the model on a port of its own; ConcurrencyLimit is
	// how many requests are passed on at once. 0 => unset.
	ListenPort       int `json:"listenPort"`
	ConcurrencyLimit int `json:"concurrencyLimit"`
	// Request parameters: fields removed from and set on every request.
	StripParams string `json:"stripParams"`
	SetParams   string `json:"setParams"`
	SlotCache   *bool  `json:"slotCache"` // opt this model into on-disk slot KV persistence; nil/absent => OFF (opt-in)
	// SlotCachePreamble opts the model out of the preamble (shared system+tools
	// seed) half only, keeping conversation snapshots. nil/absent => on.
	SlotCachePreamble *bool `json:"slotCachePreamble"`
	CtxVariants       []int `json:"ctxVariants"` // per-model ctx tiers (e.g. 32768, 65536)
	// PreserveThinking keeps prior-turn <think> in chat history (Qwen3.6+); only
	// meaningful when reasoning is on. null/absent => on (the generator default),
	// false => stripped. A plain bool here would have made every save of an
	// untouched modal stamp an explicit value, which is how the old default-off
	// got frozen onto 13 models.
	PreserveThinking *bool `json:"preserveThinking"`
	// CtxCheckpoints is the model-wide --ctx-checkpoints default. nil => omit
	// (auto); 0 disables. Variants inherit it unless they set their own.
	CtxCheckpoints *int         `json:"ctxCheckpoints"`
	Variants       []variantDTO `json:"variants"`
	// Dry sampler: nil => on with defaults, false => disabled. Values 0 => default.
	Dry              *bool   `json:"dry"`
	DryMultiplier    float64 `json:"dryMultiplier"`
	DryBase          float64 `json:"dryBase"`
	DryAllowedLength int     `json:"dryAllowedLength"`
	// Sampler defaults baked into the launch command (llama-server applies them
	// only when a request omits the field). null => omit the flag and take
	// llama's default, except where an arch baseline may still apply (TopK/MinP,
	// and Temp/TopP on Qwen4: autogen.defaultSamplerFor).
	Temp            *float64 `json:"temp"`
	TopK            *int     `json:"topK"`
	TopP            *float64 `json:"topP"`
	MinP            *float64 `json:"minP"`
	PresencePenalty *float64 `json:"presencePenalty"`
	// Speculative-decode sub-knobs, emitted per Spec backend; 0/false => omit.
	SpecDraftNMax    int  `json:"specDraftNMax"`
	SpecDefault      bool `json:"specDefault"`
	SpecNgramSizeN   int  `json:"specNgramSizeN"`
	SpecNgramSizeM   int  `json:"specNgramSizeM"`
	SpecNgramMinHits int  `json:"specNgramMinHits"`
	// Advanced / power-user knobs; zero/empty => omit the flag.
	ThreadsBatch         int     `json:"threadsBatch"`
	Prio                 int     `json:"prio"`
	DirectIo             bool    `json:"directIo"`
	NoOpOffload          bool    `json:"noOpOffload"`
	NoRepack             bool    `json:"noRepack"`
	KvKDraft             string  `json:"kvKDraft"`
	KvVDraft             string  `json:"kvVDraft"`
	KvSwa                string  `json:"kvSwa"`
	CacheReuse           int     `json:"cacheReuse"`
	CacheRamMB           int     `json:"cacheRamMB"`
	CacheIdleSlots       string  `json:"cacheIdleSlots"`
	LogVerbosity         int     `json:"logVerbosity"`
	SwaFull              bool    `json:"swaFull"`
	CheckpointMinStep    int     `json:"checkpointMinStep"`
	ContextShift         string  `json:"contextShift"`
	SpecDraftNMin        int     `json:"specDraftNMin"`
	SlotPromptSimilarity float64 `json:"slotPromptSimilarity"`
	RopeScaling          string  `json:"ropeScaling"`
	RopeScale            float64 `json:"ropeScale"`
	RopeFreqBase         float64 `json:"ropeFreqBase"`
	YarnOrigCtx          int     `json:"yarnOrigCtx"`
	SplitMode            string  `json:"splitMode"`
	TensorSplit          string  `json:"tensorSplit"`
	MainGpu              int     `json:"mainGpu"`
	OverrideTensor       string  `json:"overrideTensor"`
	// AudioDevice pins an audio.cpp model's adapter (--device N). nil => the
	// generator probes the backend and picks the first discrete GPU; a negative
	// value turns the flag off. Ignored by every other backend.
	AudioDevice *int `json:"audioDevice"`
	// AudioWeightType is "" (auto), "native" or "f16"; see
	// autogen.Override.AudioWeightType. Anything else saves as auto.
	AudioWeightType string `json:"audioWeightType"`
	// Image (sd-server) knobs; ignored for llama models.
	VaePath         string `json:"vaePath"`
	ClipLPath       string `json:"clipLPath"`
	ClipGPath       string `json:"clipGPath"`
	T5Path          string `json:"t5Path"`
	TextEncoderPath string `json:"textEncoderPath"`
	AudioVaePath    string `json:"audioVaePath"`
	OffloadToCpu    string `json:"offloadToCpu"`
	TeOnCpu         string `json:"teOnCpu"`
	VaeOnCpu        string `json:"vaeOnCpu"`
	RefEdit         string `json:"refEdit"`
	// PromptEnhancer is the settings.promptEnhancers model id this image model
	// rewrites its prompt through. "" => none.
	// "none" is a real value here and not the same as "": it means the user said
	// no, which has to outrank the auto-detected candidate autogen would
	// otherwise fill in (see autogen.PEDisabled).
	PromptEnhancer     string `json:"promptEnhancer"`
	PromptEnhancerEdit string `json:"promptEnhancerEdit"`
	// PromptEnhancerPrompt / PromptEnhancerEditPrompt are this model's own system
	// prompts for the two directions: the text pasted into the modal's prompt
	// dialog. NOT trimmed on save - leading whitespace can be part of a prompt's
	// formatting - only checked for being entirely blank.
	PromptEnhancerPrompt     string  `json:"promptEnhancerPrompt"`
	PromptEnhancerEditPrompt string  `json:"promptEnhancerEditPrompt"`
	VaeTiling                string  `json:"vaeTiling"`
	TemporalTiling           string  `json:"temporalTiling"`
	StreamLayers             string  `json:"streamLayers"`
	DiffusionFa              string  `json:"diffusionFa"`
	DefaultSteps             int     `json:"defaultSteps"`
	DefaultCfg               float64 `json:"defaultCfg"`
	DefaultSampler           string  `json:"defaultSampler"`
	DefaultWidth             int     `json:"defaultWidth"`
	DefaultHeight            int     `json:"defaultHeight"`
	DefaultFrames            int     `json:"defaultFrames"` // video only, like fps
	DefaultFps               int     `json:"defaultFps"`
}

type modelConfigResp struct {
	Id     string `json:"id"`
	Gguf   string `json:"gguf"`
	Cmd    string `json:"cmd"`
	MaxCtx int    `json:"maxCtx"` // trained context length (slider ceiling); 0 if unknown
	// MaxParallel is settings.maxParallelSlots: the editor's slot input max and
	// the clamp its estimate readout applies, so both match what emit will run.
	MaxParallel int  `json:"maxParallel"`
	BlockCount  int  `json:"blockCount"` // transformer layers (denominator for -ngl); 0 if unknown
	IsMTP       bool `json:"isMTP"`      // model has nextn/MTP layers, or an mtp-* sidecar => draft-mtp usable
	IsDflash    bool `json:"isDflash"`   // paired *-dflash-*.gguf sidecar => draft-dflash usable
	// DraftInherited marks a drafter that is NOT in this model's folder: it was
	// borrowed from a header-compatible family member (autogen/family.go). Without
	// it the editor offers draft-mtp/draft-dflash for a folder that visibly holds
	// no drafter, which reads as a bug. DraftPath is the file, so the UI can name it.
	DraftInherited bool   `json:"draftInherited"`
	DraftPath      string `json:"draftPath,omitempty"`
	// DraftVariant names a DFlash-family drafter ("dspark", "dflash2",
	// "lilicorr", "dflash"). They all run under --spec-type draft-dflash, so
	// without it the editor offers a chip that never says DSpark.
	DraftVariant string `json:"draftVariant,omitempty"`
	// Same for the vision projector behind the auto-generated "-vision" twin: it
	// too can come from a family member rather than from this model's folder.
	MmprojInherited bool   `json:"mmprojInherited"`
	MmprojPath      string `json:"mmprojPath,omitempty"`
	// MmprojHybridSupported reports that the backend in this model's saved
	// command lists --mmproj-host-weights, so mmproj "hybrid" will be honoured.
	MmprojHybridSupported bool `json:"mmprojHybridSupported,omitempty"`

	// N-gram table (Qwen4): NgramRelevant says whether the editor should show
	// the knobs, NgramPath is the table discovery pairs for --ple (empty when the
	// set is complete), NgramSizeGB its size, i.e. the RAM it takes when kept
	// resident. NgramInherited marks a table borrowed from a family sibling
	// (autogen/family.go) rather than found beside the model.
	NgramRelevant bool `json:"ngramRelevant,omitempty"`
	// VisionCtx is the "-vision" twin's window when nothing pins one (0 = automatic).
	VisionCtx int `json:"visionCtx,omitempty"`
	// SlotCacheOff: Settings switched the disk slot cache off for every model.
	SlotCacheOff   bool    `json:"slotCacheOff,omitempty"`
	NgramPath      string  `json:"ngramPath,omitempty"`
	NgramSizeGB    float64 `json:"ngramSizeGB,omitempty"`
	NgramInherited bool    `json:"ngramInherited,omitempty"`

	IsImage bool `json:"isImage"` // diffusion model (sd-server) => image config form
	// IsVideo narrows IsImage: a video DiT runs on sd-server and takes the same
	// config form, but a handful of its knobs (--stream-layers, --temporal-tiling)
	// are emitted for video ONLY, so the form needs to know which it is or it
	// renders inert toggles. out:[video] is the discriminator (autogen writes it
	// from the tensor table, which is the only reliable tell: MiniMax-H3 carries
	// no metadata and the arch that does say "wan" belongs to an image model).
	IsVideo bool `json:"isVideo"`
	IsAudio bool `json:"isAudio"` // TTS or ASR model => audio config form
	IsSam   bool `json:"isSam"`   // SAM segmentation (sam3_server) => minimal segment form
	Is3D    bool `json:"is3d"`    // TRELLIS.2 image-to-mesh (trellis2-server) => minimal 3D form
	// Class is the backend class this model resolves against (autogen kindClass):
	// llm / image / tts / asr / segment / 3d. The UI filters the backend picker by it —
	// TTS and ASR share one config form but not their engines, so the form flags
	// above cannot stand in for it.
	Class string `json:"class"`
	// IsAudioCpp splits the tts/asr classes one level finer than Class can.
	// audio.cpp serves both of them, but its weights are its own format: nothing
	// else can read an audio.cpp gguf and it cannot read Kokoro's. A class-only
	// filter therefore offers every speech model every speech engine, and picking
	// the wrong one is a silent no-op (autogen resolves audio.cpp models among
	// audio.cpp rows only, and the others through withoutAudioCpp). This flag lets
	// the picker show only the engines that could actually run THIS file.
	IsAudioCpp bool `json:"isAudioCpp"`
	// AudioWeightTypeAuto is set only for a family the editor offers a weight
	// storage choice for (autogen.AudioCppWeightTypeFamilies): what a blank
	// pin resolves to here, "native" or "f16". The UI shows the control when
	// it is non-empty and labels its Auto option with it.
	AudioWeightTypeAuto string `json:"audioWeightTypeAuto,omitempty"`
	HasOverride         bool   `json:"hasOverride"`
	// DisplayName is the UI-chosen advertised name for this base id ("" => none;
	// the model advertises its real id). Renaming cascades to variant ids.
	DisplayName string       `json:"displayName"`
	Override    *overrideDTO `json:"override"`
	// DefaultVariants are the fleet-wide settings.defaultVariants (e.g. game),
	// shared by every model. Editable here but saved globally (PUT /api/default-variants).
	DefaultVariants []variantDTO `json:"defaultVariants"`
	// Backends is the registry so the editor can offer a per-model backend picker
	// (filtered client-side to the model's class). Empty => no configured registry,
	// the editor shows only the default backend.
	Backends []backendEntryDTO `json:"backends"`
	// Strata is set for a Strata model (it gets the Strata form, not the llama
	// one): the run config's own values and QM's defaults, so each knob can say
	// what leaving it on Auto launches with.
	Strata *strataInfoDTO `json:"strata,omitempty"`
}

// strataInfoDTO describes a Strata model to the editor.
type strataInfoDTO struct {
	Family    string `json:"family"`
	BaseModel string `json:"baseModel"`
	// HasMtp is whether the model has an MTP draft head to launch with.
	HasMtp bool `json:"hasMtp"`
	// Kv, Spec, MaxContext and Prefill are the run config's own values ("" / 0
	// when it sets none). Prefill here is what Auto launches with.
	Kv         string `json:"kv"`
	Spec       int    `json:"spec"`
	MaxContext int    `json:"maxContext"`
	Prefill    string `json:"prefill"`
	// PrefillLong is what Auto launches with instead once the window times the
	// slots exceeds PrefillLongCells, so the form can follow its own context
	// field. Both are empty when Auto leaves the run config's --prefill alone.
	PrefillLong      string `json:"prefillLong,omitempty"`
	PrefillLongCells int    `json:"prefillLongCells,omitempty"`
	// MtpSpec is the --spec QM uses with the MTP head; RamKeepGiB what Auto
	// keeps free.
	MtpSpec    int     `json:"mtpSpec"`
	RamKeepGiB float64 `json:"ramKeepGiB"`
	// KvResident is the run config's own --kv-resident (0: the K/V stays in
	// VRAM); KvResidentDefault the window "on" asks for, KvResidentMin the
	// engine's smallest.
	KvResident        int `json:"kvResident"`
	KvResidentDefault int `json:"kvResidentDefault"`
	KvResidentMin     int `json:"kvResidentMin"`
	// KvTypes are the --kv choices. Profiled is whether QM has a VRAM model for
	// it (otherwise the estimate is one undivided total); Fit says where that
	// model came from (built in, or fitted from N recorded loads) and how the
	// last load compared with its prediction.
	KvTypes  []string          `json:"kvTypes"`
	Profiled bool              `json:"profiled"`
	Fit      autogen.StrataFit `json:"fit"`
	// Mmproj is the projector QM paired for the picture reader ("" none);
	// OwnVision is whether the run config has its own vision section (setup's
	// choice of reader, which QM leaves alone).
	Mmproj    string `json:"mmproj"`
	OwnVision bool   `json:"ownVision"`
	// Parallel is the run config's own batch slot count (what Auto launches
	// with, 0 = one at a time), MaxParallel the most the engine takes. Backend is
	// the registry row whose install serves the run config.
	Parallel    int    `json:"parallel"`
	MaxParallel int    `json:"maxParallel"`
	Backend     string `json:"backend"`
	// PleGB is the size of the run config's n-gram (PLE) table (0 = none),
	// PleIo its own --ple-io ("" = the engine's residency policy decides).
	PleGB float64 `json:"pleGB"`
	PleIo string  `json:"pleIo"`
}

func variantToDTO(v autogen.VariantSpec) variantDTO {
	return variantDTO{
		Name: v.Name, Ctx: v.Ctx, VramTargetGB: v.VramTargetGB,
		KvK: v.KvK, KvV: v.KvV, Spec: v.Spec, ReasoningFmt: v.ReasoningFmt,
		Ub: v.Ub, Dry: v.Dry, CtxCheckpoints: v.CtxCheckpoints,
		Unlisted: v.Unlisted, PreserveThinking: v.PreserveThinking, SlotCache: v.SlotCache,
		ListenPort: v.ListenPort, ConcurrencyLimit: v.ConcurrencyLimit,
		StripParams: v.StripParams, SetParams: autogen.SetParamsText(v.SetParams),
		KvInRam: v.KvInRam, CpuOffload: v.CpuOffload,
		FlashAttn: v.FlashAttn, Mmap: v.Mmap, Mlock: v.Mlock,
		Threads: v.Threads, Parallel: v.Parallel, CustomArgs: v.CustomArgs, ExtraArgs: v.ExtraArgs, Env: v.Env,
		ChatTemplateFile: v.ChatTemplateFile, MmprojFile: v.MmprojFile, NgramFile: v.NgramFile, NgramIo: v.NgramIo, Mmproj: v.Mmproj,
		DryMultiplier: v.DryMultiplier, DryBase: v.DryBase, DryAllowedLength: v.DryAllowedLength,
		Temp: v.Temp, TopK: v.TopK, TopP: v.TopP, MinP: v.MinP, PresencePenalty: v.PresencePenalty,
		SpecDraftNMax: v.SpecDraftNMax, SpecDefault: v.SpecDefault,
		SpecNgramSizeN: v.SpecNgramSizeN, SpecNgramSizeM: v.SpecNgramSizeM, SpecNgramMinHits: v.SpecNgramMinHits,
		ThreadsBatch: v.ThreadsBatch, Prio: v.Prio, DirectIo: v.DirectIo, NoOpOffload: v.NoOpOffload, NoRepack: v.NoRepack,
		KvKDraft: v.KvKDraft, KvVDraft: v.KvVDraft, KvSwa: v.KvSwa, CacheReuse: v.CacheReuse, CacheRamMB: v.CacheRamMB, CacheIdleSlots: v.CacheIdleSlots,
		SwaFull: v.SwaFull, CheckpointMinStep: v.CheckpointMinStep, ContextShift: v.ContextShift,
		SpecDraftNMin: v.SpecDraftNMin, SlotPromptSimilarity: v.SlotPromptSimilarity,
		RopeScaling: v.RopeScaling, RopeScale: v.RopeScale, RopeFreqBase: v.RopeFreqBase, YarnOrigCtx: v.YarnOrigCtx,
		SplitMode: v.SplitMode, TensorSplit: v.TensorSplit, MainGpu: v.MainGpu, OverrideTensor: v.OverrideTensor,
		VaePath: v.VaePath, ClipLPath: v.ClipLPath, ClipGPath: v.ClipGPath,
		T5Path: v.T5Path, TextEncoderPath: v.TextEncoderPath, AudioVaePath: v.AudioVaePath,
		OffloadToCpu: v.OffloadToCpu, TeOnCpu: v.TeOnCpu, VaeOnCpu: v.VaeOnCpu, VaeTiling: v.VaeTiling, TemporalTiling: v.TemporalTiling, StreamLayers: v.StreamLayers, DiffusionFa: v.DiffusionFa, RefEdit: v.RefEdit,
		DefaultSteps: v.DefaultSteps, DefaultCfg: v.DefaultCfg, DefaultSampler: v.DefaultSampler,
		DefaultWidth: v.DefaultWidth, DefaultHeight: v.DefaultHeight, DefaultFrames: v.DefaultFrames, DefaultFps: v.DefaultFps,
		StrataKv: v.StrataKv, StrataMtp: v.StrataMtp, StrataSpec: v.StrataSpec,
		StrataPrefill: v.StrataPrefill, StrataRamKeepGiB: v.StrataRamKeepGiB, StrataKvResident: v.StrataKvResident,
	}
}

// loraRefDTO is one attached LoRA adapter. Scale is a pointer for the same
// reason autogen.LoraRef's is: 0 means "loaded but inert", which a request can
// then raise, so it is a real value and not an absent one.
type loraRefDTO struct {
	Path  string   `json:"path"`
	Scale *float64 `json:"scale"`
}

// toLoraRefDTOs / toLoraRefs are the two halves of the adapter-list mapping.
// Both drop blank paths, so a row the editor left half-typed never reaches the
// generate file (and never becomes a --lora with no filename).
func toLoraRefDTOs(in []autogen.LoraRef) []loraRefDTO {
	if len(in) == 0 {
		return nil
	}
	out := make([]loraRefDTO, 0, len(in))
	for _, l := range in {
		if strings.TrimSpace(l.Path) == "" {
			continue
		}
		out = append(out, loraRefDTO{Path: l.Path, Scale: l.Scale})
	}
	return out
}

func toLoraRefs(in []loraRefDTO) []autogen.LoraRef {
	if len(in) == 0 {
		return nil
	}
	out := make([]autogen.LoraRef, 0, len(in))
	for _, l := range in {
		p := strings.TrimSpace(l.Path)
		if p == "" {
			continue
		}
		out = append(out, autogen.LoraRef{Path: p, Scale: l.Scale})
	}
	return out
}

func toOverrideDTO(o autogen.Override) *overrideDTO {
	dto := &overrideDTO{
		Backend: o.Backend, VllmGpuUtil: o.VllmGpuUtil, VllmTensorParallel: o.VllmTensorParallel,
		VllmTokenizer: o.VllmTokenizer, VllmToolParser: o.VllmToolParser,
		Ctx: o.Ctx, KvK: o.KvK, KvV: o.KvV, KvInRam: o.KvInRam,
		VramTargetGB: o.VramTargetGB, CpuOffload: o.CpuOffload, CpuOffloadPinned: o.CpuOffloadPinned, Mmproj: o.Mmproj,
		Device: o.Device, SwapGroup: o.SwapGroup,
		StrataKv: o.StrataKv, StrataMtp: o.StrataMtp, StrataSpec: o.StrataSpec,
		StrataPrefill: o.StrataPrefill, StrataRamKeepGiB: o.StrataRamKeepGiB, StrataKvResident: o.StrataKvResident,
		Spec: o.Spec, ReasoningFmt: o.ReasoningFmt, ReasoningBudget: o.ReasoningBudget,
		FlashAttn: o.FlashAttn, Mmap: o.Mmap, Mlock: o.Mlock,
		Threads: o.Threads, Parallel: o.Parallel, Ub: o.Ub,
		CustomArgs:       o.CustomArgs,
		CustomArgsOff:    o.CustomArgsOff,
		ExtraArgs:        o.ExtraArgs,
		Env:              o.Env,
		ChatTemplateFile: o.ChatTemplateFile,
		MmprojFile:       o.MmprojFile,
		NgramFile:        o.NgramFile,
		NgramIo:          o.NgramIo,
		Loras:            toLoraRefDTOs(o.Loras),
		Unlisted:         o.Unlisted, Skip: o.Skip, SlotCache: o.SlotCache,
		ListenPort: o.ListenPort, ConcurrencyLimit: o.ConcurrencyLimit,
		StripParams: o.StripParams, SetParams: autogen.SetParamsText(o.SetParams),
		SlotCachePreamble: o.SlotCachePreamble,
		CtxVariants:       o.CtxVariants, CtxCheckpoints: o.CtxCheckpoints,
		PreserveThinking: o.PreserveThinking,
		Dry:              o.Dry,
		DryMultiplier:    o.DryMultiplier, DryBase: o.DryBase, DryAllowedLength: o.DryAllowedLength,
		Temp: o.Temp, TopK: o.TopK, TopP: o.TopP, MinP: o.MinP, PresencePenalty: o.PresencePenalty,
		SpecDraftNMax: o.SpecDraftNMax, SpecDefault: o.SpecDefault,
		SpecNgramSizeN: o.SpecNgramSizeN, SpecNgramSizeM: o.SpecNgramSizeM, SpecNgramMinHits: o.SpecNgramMinHits,
		ThreadsBatch: o.ThreadsBatch, Prio: o.Prio, DirectIo: o.DirectIo, NoOpOffload: o.NoOpOffload, NoRepack: o.NoRepack,
		KvKDraft: o.KvKDraft, KvVDraft: o.KvVDraft, KvSwa: o.KvSwa, CacheReuse: o.CacheReuse, CacheRamMB: o.CacheRamMB, CacheIdleSlots: o.CacheIdleSlots,
		LogVerbosity: o.LogVerbosity,
		SwaFull:      o.SwaFull, CheckpointMinStep: o.CheckpointMinStep, ContextShift: o.ContextShift,
		SpecDraftNMin: o.SpecDraftNMin, SlotPromptSimilarity: o.SlotPromptSimilarity,
		RopeScaling: o.RopeScaling, RopeScale: o.RopeScale, RopeFreqBase: o.RopeFreqBase, YarnOrigCtx: o.YarnOrigCtx,
		SplitMode: o.SplitMode, TensorSplit: o.TensorSplit, MainGpu: o.MainGpu, OverrideTensor: o.OverrideTensor,
		AudioDevice: o.AudioDevice, AudioWeightType: o.AudioWeightType,
		VaePath: o.VaePath, ClipLPath: o.ClipLPath, ClipGPath: o.ClipGPath,
		T5Path: o.T5Path, TextEncoderPath: o.TextEncoderPath, AudioVaePath: o.AudioVaePath,
		OffloadToCpu: o.OffloadToCpu, TeOnCpu: o.TeOnCpu, VaeOnCpu: o.VaeOnCpu, VaeTiling: o.VaeTiling, TemporalTiling: o.TemporalTiling, StreamLayers: o.StreamLayers, DiffusionFa: o.DiffusionFa, RefEdit: o.RefEdit,
		PromptEnhancer:           o.PromptEnhancer,
		PromptEnhancerEdit:       o.PromptEnhancerEdit,
		PromptEnhancerPrompt:     o.PromptEnhancerPrompt,
		PromptEnhancerEditPrompt: o.PromptEnhancerEditPrompt,
		DefaultSteps:             o.DefaultSteps, DefaultCfg: o.DefaultCfg, DefaultSampler: o.DefaultSampler,
		DefaultWidth: o.DefaultWidth, DefaultHeight: o.DefaultHeight, DefaultFrames: o.DefaultFrames, DefaultFps: o.DefaultFps,
	}
	for _, v := range o.Variants {
		dto.Variants = append(dto.Variants, variantToDTO(v))
	}
	return dto
}

func toVariantSpec(v variantDTO) autogen.VariantSpec {
	return autogen.VariantSpec{
		Name: v.Name, Ctx: v.Ctx, VramTargetGB: v.VramTargetGB,
		KvK: v.KvK, KvV: v.KvV, Spec: v.Spec, ReasoningFmt: v.ReasoningFmt,
		Ub: v.Ub, Dry: v.Dry, CtxCheckpoints: v.CtxCheckpoints,
		Unlisted: v.Unlisted, PreserveThinking: v.PreserveThinking, SlotCache: v.SlotCache,
		ListenPort: v.ListenPort, ConcurrencyLimit: v.ConcurrencyLimit,
		StripParams: strings.TrimSpace(v.StripParams), SetParams: setParamsOf(v.SetParams),
		KvInRam: v.KvInRam, CpuOffload: v.CpuOffload,
		FlashAttn: v.FlashAttn, Mmap: v.Mmap, Mlock: v.Mlock,
		Threads: v.Threads, Parallel: v.Parallel, CustomArgs: v.CustomArgs, ExtraArgs: v.ExtraArgs, Env: v.Env,
		ChatTemplateFile: v.ChatTemplateFile, MmprojFile: v.MmprojFile, NgramFile: v.NgramFile, NgramIo: v.NgramIo, Mmproj: v.Mmproj,
		DryMultiplier: v.DryMultiplier, DryBase: v.DryBase, DryAllowedLength: v.DryAllowedLength,
		Temp: v.Temp, TopK: v.TopK, TopP: v.TopP, MinP: v.MinP, PresencePenalty: v.PresencePenalty,
		SpecDraftNMax: v.SpecDraftNMax, SpecDefault: v.SpecDefault,
		SpecNgramSizeN: v.SpecNgramSizeN, SpecNgramSizeM: v.SpecNgramSizeM, SpecNgramMinHits: v.SpecNgramMinHits,
		ThreadsBatch: v.ThreadsBatch, Prio: v.Prio, DirectIo: v.DirectIo, NoOpOffload: v.NoOpOffload, NoRepack: v.NoRepack,
		KvKDraft: v.KvKDraft, KvVDraft: v.KvVDraft, KvSwa: v.KvSwa, CacheReuse: v.CacheReuse, CacheRamMB: v.CacheRamMB, CacheIdleSlots: v.CacheIdleSlots,
		SwaFull: v.SwaFull, CheckpointMinStep: v.CheckpointMinStep, ContextShift: v.ContextShift,
		SpecDraftNMin: v.SpecDraftNMin, SlotPromptSimilarity: v.SlotPromptSimilarity,
		RopeScaling: v.RopeScaling, RopeScale: v.RopeScale, RopeFreqBase: v.RopeFreqBase, YarnOrigCtx: v.YarnOrigCtx,
		SplitMode: v.SplitMode, TensorSplit: v.TensorSplit, MainGpu: v.MainGpu, OverrideTensor: v.OverrideTensor,
		VaePath: v.VaePath, ClipLPath: v.ClipLPath, ClipGPath: v.ClipGPath,
		T5Path: v.T5Path, TextEncoderPath: v.TextEncoderPath, AudioVaePath: v.AudioVaePath,
		OffloadToCpu: v.OffloadToCpu, TeOnCpu: v.TeOnCpu, VaeOnCpu: v.VaeOnCpu, VaeTiling: v.VaeTiling, TemporalTiling: v.TemporalTiling, StreamLayers: v.StreamLayers, DiffusionFa: v.DiffusionFa, RefEdit: v.RefEdit,
		DefaultSteps: v.DefaultSteps, DefaultCfg: v.DefaultCfg, DefaultSampler: v.DefaultSampler,
		DefaultWidth: v.DefaultWidth, DefaultHeight: v.DefaultHeight, DefaultFrames: v.DefaultFrames, DefaultFps: v.DefaultFps,
		StrataKv: v.StrataKv, StrataMtp: v.StrataMtp, StrataSpec: v.StrataSpec,
		StrataPrefill: v.StrataPrefill, StrataRamKeepGiB: v.StrataRamKeepGiB, StrataKvResident: v.StrataKvResident,
	}
}

// applyOverrideDTO copies the editor's curated fields (and variants) from the
// JSON body onto an Override, leaving Match untouched, then lets the custom text
// own the knobs it sets. Shared by the override PUT and the command-preview
// endpoint.
func applyOverrideDTO(ov *autogen.Override, body overrideDTO) {
	applyOverrideFields(ov, body)
	// A custom flag owns its knob: zero the structured field it shadows, in the
	// one place every save and preview goes through. Dropping the generated flag
	// at emit time is not enough, since the stale pin would resurface the moment
	// the user deletes the flag from the text (issue #38's mmap reset).
	autogen.ClearOwnedFieldsFromText(ov)
}

// applyStrataOverrideDTO is applyOverrideDTO for a Strata model, minus the
// ownership step. Strata's custom text is appended to `strata serve` and
// replaces nothing (the engine's flags come from the knobs, written into the
// derived run config), so reading it against llama's flag table would let a
// serve flag such as -c silently clear the context knob.
func applyStrataOverrideDTO(ov *autogen.Override, body overrideDTO) {
	applyOverrideFields(ov, body)
}

func applyOverrideFields(ov *autogen.Override, body overrideDTO) {
	ov.Backend = strings.TrimSpace(body.Backend)
	ov.VllmGpuUtil = body.VllmGpuUtil
	ov.VllmTensorParallel = body.VllmTensorParallel
	ov.VllmTokenizer = strings.TrimSpace(body.VllmTokenizer)
	// One bare parser name. It lands on a command line, so a pasted "hermes --foo"
	// must not smuggle in a second flag; extra args already have their own field.
	ov.VllmToolParser = ""
	if f := strings.Fields(body.VllmToolParser); len(f) > 0 {
		ov.VllmToolParser = f[0]
	}
	ov.Ctx = body.Ctx
	ov.KvK = body.KvK
	ov.KvV = body.KvV
	ov.KvInRam = body.KvInRam
	ov.VramTargetGB = body.VramTargetGB
	ov.CpuOffload = body.CpuOffload
	ov.CpuOffloadPinned = body.CpuOffloadPinned && body.CpuOffload == 0
	ov.Device = body.Device
	ov.SwapGroup = body.SwapGroup
	ov.StrataKv = strings.TrimSpace(body.StrataKv)
	ov.StrataMtp = strings.TrimSpace(body.StrataMtp)
	ov.StrataSpec = body.StrataSpec
	ov.StrataPrefill = strings.TrimSpace(body.StrataPrefill)
	ov.StrataRamKeepGiB = body.StrataRamKeepGiB
	ov.StrataKvResident = body.StrataKvResident
	ov.Mmproj = body.Mmproj
	ov.Spec = body.Spec
	ov.ReasoningFmt = body.ReasoningFmt
	ov.ReasoningBudget = body.ReasoningBudget
	ov.FlashAttn = body.FlashAttn
	ov.Mmap = body.Mmap
	ov.Mlock = body.Mlock
	ov.Threads = body.Threads
	ov.Parallel = body.Parallel
	ov.Ub = body.Ub
	// Verbatim: the whole point of the field is that the app never rewrites it.
	ov.CustomArgs = body.CustomArgs
	ov.CustomArgsOff = body.CustomArgsOff
	ov.ExtraArgs = strings.TrimSpace(body.ExtraArgs)
	ov.Env = body.Env
	ov.ChatTemplateFile = strings.TrimSpace(body.ChatTemplateFile)
	ov.MmprojFile = strings.TrimSpace(body.MmprojFile)
	ov.NgramFile = strings.TrimSpace(body.NgramFile)
	ov.NgramIo = strings.ToLower(strings.TrimSpace(body.NgramIo))
	ov.Loras = toLoraRefs(body.Loras)
	ov.Unlisted = body.Unlisted
	ov.Skip = body.Skip
	ov.SlotCache = body.SlotCache
	ov.SlotCachePreamble = body.SlotCachePreamble
	ov.ListenPort = body.ListenPort
	ov.ConcurrencyLimit = body.ConcurrencyLimit
	ov.StripParams = strings.TrimSpace(body.StripParams)
	ov.SetParams = setParamsOf(body.SetParams)
	ov.CtxVariants = body.CtxVariants
	ov.CtxCheckpoints = body.CtxCheckpoints
	ov.AudioDevice = body.AudioDevice
	switch w := strings.ToLower(strings.TrimSpace(body.AudioWeightType)); w {
	case autogen.AudioWeightNative, autogen.AudioWeightF16:
		ov.AudioWeightType = w
	default:
		ov.AudioWeightType = ""
	}
	ov.PreserveThinking = body.PreserveThinking
	ov.Dry = body.Dry
	ov.DryMultiplier = body.DryMultiplier
	ov.DryBase = body.DryBase
	ov.DryAllowedLength = body.DryAllowedLength
	ov.Temp = body.Temp
	ov.TopK = body.TopK
	ov.TopP = body.TopP
	ov.MinP = body.MinP
	ov.PresencePenalty = body.PresencePenalty
	ov.SpecDraftNMax = body.SpecDraftNMax
	ov.SpecDefault = body.SpecDefault
	ov.SpecNgramSizeN = body.SpecNgramSizeN
	ov.SpecNgramSizeM = body.SpecNgramSizeM
	ov.SpecNgramMinHits = body.SpecNgramMinHits
	ov.ThreadsBatch = body.ThreadsBatch
	ov.Prio = body.Prio
	ov.DirectIo = body.DirectIo
	ov.NoOpOffload = body.NoOpOffload
	ov.NoRepack = body.NoRepack
	ov.KvKDraft = body.KvKDraft
	ov.KvVDraft = body.KvVDraft
	ov.KvSwa = body.KvSwa
	ov.CacheReuse = body.CacheReuse
	ov.CacheRamMB = body.CacheRamMB
	ov.CacheIdleSlots = body.CacheIdleSlots
	ov.LogVerbosity = body.LogVerbosity
	ov.SwaFull = body.SwaFull
	ov.CheckpointMinStep = body.CheckpointMinStep
	ov.ContextShift = body.ContextShift
	ov.SpecDraftNMin = body.SpecDraftNMin
	ov.SlotPromptSimilarity = body.SlotPromptSimilarity
	ov.RopeScaling = body.RopeScaling
	ov.RopeScale = body.RopeScale
	ov.RopeFreqBase = body.RopeFreqBase
	ov.YarnOrigCtx = body.YarnOrigCtx
	ov.SplitMode = body.SplitMode
	ov.TensorSplit = strings.TrimSpace(body.TensorSplit)
	ov.MainGpu = body.MainGpu
	ov.OverrideTensor = strings.TrimSpace(body.OverrideTensor)
	ov.VaePath = strings.TrimSpace(body.VaePath)
	ov.ClipLPath = strings.TrimSpace(body.ClipLPath)
	ov.ClipGPath = strings.TrimSpace(body.ClipGPath)
	ov.T5Path = strings.TrimSpace(body.T5Path)
	ov.TextEncoderPath = strings.TrimSpace(body.TextEncoderPath)
	ov.AudioVaePath = strings.TrimSpace(body.AudioVaePath)
	ov.OffloadToCpu = body.OffloadToCpu
	ov.TeOnCpu = body.TeOnCpu
	ov.VaeOnCpu = body.VaeOnCpu
	ov.RefEdit = body.RefEdit
	ov.PromptEnhancer = strings.TrimSpace(body.PromptEnhancer)
	ov.PromptEnhancerEdit = strings.TrimSpace(body.PromptEnhancerEdit)
	ov.PromptEnhancerPrompt = blankToEmpty(body.PromptEnhancerPrompt)
	ov.PromptEnhancerEditPrompt = blankToEmpty(body.PromptEnhancerEditPrompt)
	ov.VaeTiling = body.VaeTiling
	ov.TemporalTiling = body.TemporalTiling
	ov.StreamLayers = body.StreamLayers
	ov.DiffusionFa = body.DiffusionFa
	ov.DefaultSteps = body.DefaultSteps
	ov.DefaultCfg = body.DefaultCfg
	ov.DefaultSampler = strings.TrimSpace(body.DefaultSampler)
	ov.DefaultWidth = body.DefaultWidth
	ov.DefaultHeight = body.DefaultHeight
	ov.DefaultFrames = max(body.DefaultFrames, 0)
	ov.DefaultFps = max(body.DefaultFps, 0)
	ov.Variants = ov.Variants[:0]
	for _, v := range body.Variants {
		ov.Variants = append(ov.Variants, toVariantSpec(v))
	}
	// Resolve a model-level "none" here rather than only at config load: this DTO
	// also feeds the launch-command preview, which renders without ever reading
	// the config file. The variants above are deliberately left alone - on a
	// variant the sentinel is meaningful, not redundant.
	autogen.NormalizeNone(ov)
}

// applyVariantPatch layers only the NON-ZERO fields of a variantDTO patch onto
// an Override, leaving everything else (already seeded from the model's
// effective override) untouched. Unlike applyOverrideDTO (a full-snapshot
// replace), this treats the body as a sparse diff — the same "zero/empty =
// inherit" convention VariantSpec already uses for named variants.
func applyVariantPatch(ov *autogen.Override, p variantDTO) {
	if strings.TrimSpace(p.Backend) != "" {
		ov.Backend = strings.TrimSpace(p.Backend)
	}
	if p.Ctx != 0 {
		ov.Ctx = p.Ctx
	}
	if p.VramTargetGB != 0 {
		ov.VramTargetGB = p.VramTargetGB
	}
	if p.KvK != "" {
		ov.KvK = p.KvK
	}
	if p.KvV != "" {
		ov.KvV = p.KvV
	}
	if p.Spec != "" {
		ov.Spec = p.Spec
	}
	if p.ReasoningFmt != "" {
		ov.ReasoningFmt = p.ReasoningFmt
	}
	if p.Ub != 0 {
		ov.Ub = p.Ub
	}
	if p.Dry != nil {
		ov.Dry = p.Dry
	}
	if p.CtxCheckpoints != nil {
		ov.CtxCheckpoints = p.CtxCheckpoints
	}
	if p.PreserveThinking != nil {
		ov.PreserveThinking = p.PreserveThinking
	}
	if p.SlotCache != nil {
		ov.SlotCache = p.SlotCache
	}
	if p.ListenPort > 0 {
		ov.ListenPort = p.ListenPort
	}
	if p.ConcurrencyLimit > 0 {
		ov.ConcurrencyLimit = p.ConcurrencyLimit
	}
	if strings.TrimSpace(p.StripParams) != "" {
		ov.StripParams = strings.TrimSpace(p.StripParams)
	}
	if m := setParamsOf(p.SetParams); m != nil {
		ov.SetParams = m
	}
	if p.KvInRam {
		ov.KvInRam = true
	}
	if p.CpuOffload != 0 {
		ov.CpuOffload = p.CpuOffload
	}
	if p.FlashAttn != "" {
		ov.FlashAttn = p.FlashAttn
	}
	if p.Mmap != "" {
		ov.Mmap = p.Mmap
	}
	if p.Mlock {
		ov.Mlock = true
	}
	if p.Threads != 0 {
		ov.Threads = p.Threads
	}
	if p.Parallel != 0 {
		ov.Parallel = p.Parallel
	}
	if strings.TrimSpace(p.CustomArgs) != "" {
		ov.CustomArgs = p.CustomArgs
	}
	if strings.TrimSpace(p.ExtraArgs) != "" {
		ov.ExtraArgs = strings.TrimSpace(p.ExtraArgs)
	}
	if strings.TrimSpace(p.Env) != "" {
		ov.Env = p.Env
	}
	if strings.TrimSpace(p.ChatTemplateFile) != "" {
		ov.ChatTemplateFile = strings.TrimSpace(p.ChatTemplateFile)
	}
	if strings.TrimSpace(p.MmprojFile) != "" {
		ov.MmprojFile = strings.TrimSpace(p.MmprojFile)
	}
	if strings.TrimSpace(p.NgramFile) != "" {
		ov.NgramFile = strings.TrimSpace(p.NgramFile)
	}
	if strings.TrimSpace(p.NgramIo) != "" {
		ov.NgramIo = strings.ToLower(strings.TrimSpace(p.NgramIo))
	}
	if p.DryMultiplier != 0 {
		ov.DryMultiplier = p.DryMultiplier
	}
	if p.DryBase != 0 {
		ov.DryBase = p.DryBase
	}
	// Sampler defaults are pointers, so the sparse patch keys on non-nil rather
	// than non-zero — 0 is a value the user can legitimately mean here.
	if p.Temp != nil {
		ov.Temp = p.Temp
	}
	if p.TopK != nil {
		ov.TopK = p.TopK
	}
	if p.TopP != nil {
		ov.TopP = p.TopP
	}
	if p.MinP != nil {
		ov.MinP = p.MinP
	}
	if p.PresencePenalty != nil {
		ov.PresencePenalty = p.PresencePenalty
	}
	if p.DryAllowedLength != 0 {
		ov.DryAllowedLength = p.DryAllowedLength
	}
	if p.SpecDraftNMax != 0 {
		ov.SpecDraftNMax = p.SpecDraftNMax
	}
	if p.SpecDefault {
		ov.SpecDefault = true
	}
	if p.SpecNgramSizeN != 0 {
		ov.SpecNgramSizeN = p.SpecNgramSizeN
	}
	if p.SpecNgramSizeM != 0 {
		ov.SpecNgramSizeM = p.SpecNgramSizeM
	}
	if p.SpecNgramMinHits != 0 {
		ov.SpecNgramMinHits = p.SpecNgramMinHits
	}
	if p.ThreadsBatch != 0 {
		ov.ThreadsBatch = p.ThreadsBatch
	}
	if p.Prio != 0 {
		ov.Prio = p.Prio
	}
	if p.DirectIo {
		ov.DirectIo = true
	}
	if p.NoOpOffload {
		ov.NoOpOffload = true
	}
	if p.NoRepack {
		ov.NoRepack = true
	}
	if p.KvKDraft != "" {
		ov.KvKDraft = p.KvKDraft
	}
	if p.KvVDraft != "" {
		ov.KvVDraft = p.KvVDraft
	}
	if p.KvSwa != "" {
		ov.KvSwa = p.KvSwa
	}
	if p.CacheReuse != 0 {
		ov.CacheReuse = p.CacheReuse
	}
	if p.CacheRamMB != 0 {
		ov.CacheRamMB = p.CacheRamMB
	}
	if p.CacheIdleSlots != "" {
		ov.CacheIdleSlots = p.CacheIdleSlots
	}
	if p.SwaFull {
		ov.SwaFull = true
	}
	if p.CheckpointMinStep != 0 {
		ov.CheckpointMinStep = p.CheckpointMinStep
	}
	if p.ContextShift != "" {
		ov.ContextShift = p.ContextShift
	}
	if p.SpecDraftNMin != 0 {
		ov.SpecDraftNMin = p.SpecDraftNMin
	}
	if p.SlotPromptSimilarity != 0 {
		ov.SlotPromptSimilarity = p.SlotPromptSimilarity
	}
	if p.RopeScaling != "" {
		ov.RopeScaling = p.RopeScaling
	}
	if p.RopeScale != 0 {
		ov.RopeScale = p.RopeScale
	}
	if p.RopeFreqBase != 0 {
		ov.RopeFreqBase = p.RopeFreqBase
	}
	if p.YarnOrigCtx != 0 {
		ov.YarnOrigCtx = p.YarnOrigCtx
	}
	if p.SplitMode != "" {
		ov.SplitMode = p.SplitMode
	}
	if strings.TrimSpace(p.TensorSplit) != "" {
		ov.TensorSplit = strings.TrimSpace(p.TensorSplit)
	}
	if p.MainGpu != 0 {
		ov.MainGpu = p.MainGpu
	}
	if strings.TrimSpace(p.OverrideTensor) != "" {
		ov.OverrideTensor = strings.TrimSpace(p.OverrideTensor)
	}
	if strings.TrimSpace(p.VaePath) != "" {
		ov.VaePath = strings.TrimSpace(p.VaePath)
	}
	if strings.TrimSpace(p.ClipLPath) != "" {
		ov.ClipLPath = strings.TrimSpace(p.ClipLPath)
	}
	if strings.TrimSpace(p.ClipGPath) != "" {
		ov.ClipGPath = strings.TrimSpace(p.ClipGPath)
	}
	if strings.TrimSpace(p.T5Path) != "" {
		ov.T5Path = strings.TrimSpace(p.T5Path)
	}
	if strings.TrimSpace(p.TextEncoderPath) != "" {
		ov.TextEncoderPath = strings.TrimSpace(p.TextEncoderPath)
	}
	if strings.TrimSpace(p.AudioVaePath) != "" {
		ov.AudioVaePath = strings.TrimSpace(p.AudioVaePath)
	}
	if p.OffloadToCpu != "" {
		ov.OffloadToCpu = p.OffloadToCpu
	}
	if p.TeOnCpu != "" {
		ov.TeOnCpu = p.TeOnCpu
	}
	if p.RefEdit != "" {
		ov.RefEdit = p.RefEdit
	}
	if p.VaeOnCpu != "" {
		ov.VaeOnCpu = p.VaeOnCpu
	}
	if p.VaeTiling != "" {
		ov.VaeTiling = p.VaeTiling
	}
	if p.TemporalTiling != "" {
		ov.TemporalTiling = p.TemporalTiling
	}
	if p.StreamLayers != "" {
		ov.StreamLayers = p.StreamLayers
	}
	if p.DiffusionFa != "" {
		ov.DiffusionFa = p.DiffusionFa
	}
	if p.DefaultSteps != 0 {
		ov.DefaultSteps = p.DefaultSteps
	}
	if p.DefaultCfg != 0 {
		ov.DefaultCfg = p.DefaultCfg
	}
	if strings.TrimSpace(p.DefaultSampler) != "" {
		ov.DefaultSampler = strings.TrimSpace(p.DefaultSampler)
	}
	if p.DefaultWidth != 0 {
		ov.DefaultWidth = p.DefaultWidth
	}
	if p.DefaultHeight != 0 {
		ov.DefaultHeight = p.DefaultHeight
	}
	if p.DefaultFrames > 0 {
		ov.DefaultFrames = p.DefaultFrames
	}
	if p.DefaultFps > 0 {
		ov.DefaultFps = p.DefaultFps
	}
}

// setParamsOf reads the setParams text. A save has refused bad text already
// (requestParamsErr); a preview of half-typed text just goes without.
func setParamsOf(text string) map[string]any {
	m, _ := autogen.ParseSetParams(text)
	return m
}

// blankToEmpty collapses an all-whitespace string to "", leaving anything else
// byte for byte. Used for the per-model enhancer prompts: a prompt that is only
// spaces is a cleared field, but a prompt that HAS content keeps its own leading
// and trailing whitespace, which in a rewriter prompt is often deliberate (a
// trailing newline before the user's instruction is appended).
func blankToEmpty(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return s
}
