package server

// The config editor's Strata model support: its form payload, its command
// preview and its VRAM estimate. A Strata model has no gguf: its override is
// keyed by its run config (resolveModelOverrideKey), its knobs are the typed
// `strata:` block (autogen.StrataBlock), and its estimate is the fitted VRAM
// model in autogen/strataknobs.go rather than the llama sizer.

import (
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/quartermaster-labs/quartermaster/internal/autogen"
	"github.com/quartermaster-labs/quartermaster/internal/config"
	"github.com/quartermaster-labs/quartermaster/internal/shared"
)

// strataRunModel reads a Strata model's run config. A run config that went
// missing still yields a model (named by its path) so the editor opens and the
// estimate degrades to an undivided total instead of failing.
func strataRunModel(mc config.ModelConfig) autogen.StrataModel {
	if m, ok := autogen.ReadStrataModel(mc.Strata.Source); ok {
		return m
	}
	return autogen.StrataModel{File: mc.Strata.Source, RamKeepGiB: -1}
}

// strataModelOf is the run config with the model's recorded loads attached,
// which its VRAM profile is fitted from (strataloads.go records them).
func (s *Server) strataModelOf(mc config.ModelConfig) autogen.StrataModel {
	m := strataRunModel(mc)
	if s.autogen != nil {
		m.Loads = autogen.StrataLoadsFor(s.autogen.GeneratePath, m)
	}
	return m
}

// strataModelConfig is the config GET payload for a Strata model.
func (s *Server) strataModelConfig(realID, cmd string, mc config.ModelConfig, existing *autogen.Override) modelConfigResp {
	m := s.strataModelOf(mc)
	resp := modelConfigResp{Id: realID, Gguf: mc.Strata.Source, Cmd: strings.TrimSpace(cmd), Class: "llm", HasOverride: existing != nil, MaxParallel: autogen.MaxParallelSlots()}
	if dn, err := autogen.LoadSidecarDisplayNames(s.autogen.GeneratePath); err == nil {
		resp.DisplayName = dn[realID]
	}
	if existing != nil {
		resp.Override = toOverrideDTO(*existing)
	}
	resp.MaxCtx = autogen.StrataTrainedCtx(m)
	if resp.MaxCtx == 0 {
		resp.MaxCtx = max(m.MaxContext, mc.Strata.MaxContext)
	}
	backendID := ""
	if gf, err := autogen.LoadGenerateFile(s.autogen.GeneratePath, s.autogen.ModelsDir); err == nil {
		for _, e := range gf.Settings.Backends {
			resp.Backends = append(resp.Backends, backendEntryToDTO(e))
		}
		backendID = autogen.StrataBackendID(gf.Settings, mc.Strata.Source)
	}
	mtpSpec, _ := strconv.Atoi(strataMTPSpec)
	// What each knob left on Auto launches with: the block an empty override
	// produces.
	auto := autogen.StrataBlock(m, nil)
	prefillLong, prefillLongCells := "", 0
	if auto.Prefill != "" {
		prefillLong, prefillLongCells = autogen.StrataLongPrefill, autogen.StrataLongPrefillCells
	}
	resp.Strata = &strataInfoDTO{
		Family: m.Family, BaseModel: m.BaseModel,
		HasMtp: m.MTP != "",
		Kv:     m.Kv, Spec: m.Spec, MaxContext: m.MaxContext, Prefill: auto.Prefill,
		PrefillLong: prefillLong, PrefillLongCells: prefillLongCells,
		MtpSpec: mtpSpec, RamKeepGiB: auto.RamKeepGiB,
		KvResident: m.KvResident, KvResidentDefault: autogen.StrataKvResidentDefault, KvResidentMin: autogen.StrataKvResidentMin,
		KvTypes:  autogen.StrataKvTypes,
		Profiled: autogen.StrataProfiled(m),
		Fit:      autogen.StrataFitInfo(m),
		Mmproj:   mc.Strata.Mmproj, OwnVision: m.HasVision,
		Parallel: m.Parallel, MaxParallel: autogen.StrataMaxParallel, Backend: backendID,
		PleGB: m.PleGB, PleIo: m.PleIo,
	}
	return resp
}

// strataCmdToken is one token of a Strata preview. Source is "generated" (QM
// wrote it: the serve line, or an engine flag the spawn sets), "custom" (the
// form's extra serve args) or "runconfig" (an engine flag the run config already
// carried, passed through untouched). Section starts a new block in the pane.
type strataCmdToken struct {
	Text    string `json:"text"`
	Source  string `json:"source"`
	Knob    string `json:"knob,omitempty"`
	Section string `json:"section,omitempty"`
}

// strataPreview is the Strata shape of the launch-args panes' preview: the
// same fields the llama composer returns, minus the flag check (Strata has no
// flag table) and ownership (custom text cannot replace anything: it lands on
// the serve line, and the engine's flags come from the knobs).
type strataPreview struct {
	Cmd       string           `json:"cmd"`
	Effective string           `json:"effective"`
	Generated string           `json:"generated"`
	Custom    string           `json:"custom,omitempty"`
	Tokens    []strataCmdToken `json:"tokens"`
}

// strataCmdPreview renders what a candidate override launches: the serve
// command and the engine args of the run config the spawn would derive. The
// reserve shown is the floor; the spawn raises it to the free VRAM beyond the
// budget, which is only known then.
func (s *Server) strataCmdPreview(w http.ResponseWriter, r *http.Request, mc config.ModelConfig, body overrideDTO) {
	var ov autogen.Override
	applyStrataOverrideDTO(&ov, body)
	if err := autogen.StrataKnobErr(ov); err != nil {
		shared.SendResponse(w, r, http.StatusBadRequest, err.Error())
		return
	}
	sc := autogen.StrataBlock(strataRunModel(mc), &ov)
	sc.HipOrdinal = mc.Strata.HipOrdinal
	sc.Mmproj = mc.Strata.Mmproj
	sc.MmprojGpu = sc.Mmproj != "" && autogen.StrataVisionOnGPU(&ov)
	if strings.EqualFold(strings.TrimSpace(ov.Mmproj), "none") {
		sc.Mmproj, sc.MmprojGpu = "", false
	}
	// The unsaved toggle, shown the way the emitter will write it.
	if c := s.config().SlotCache; c.Enable && ov.SlotCache != nil && *ov.SlotCache {
		sc.SlotSavePath = c.Path
		if sc.SlotSavePath == "" {
			sc.SlotSavePath = config.DefaultSlotCachePath()
		}
	}
	raw, err := os.ReadFile(sc.Source)
	if err != nil {
		shared.SendResponse(w, r, http.StatusInternalServerError, "reading the run config: "+err.Error())
		return
	}
	derived, err := deriveStrataConfig(raw, sc)
	if err != nil {
		shared.SendResponse(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, strataPreviewOf(mc.Cmd, ov.CustomArgsText(), raw, derived))
}

// strataPreviewOf lays out the preview. The serve line is the saved command's
// generated part (everything through `--port <n>`, which strataCmdLines always
// ends on) followed by the FORM's custom text, so the pane follows the typing
// rather than the last save.
func strataPreviewOf(savedCmd, custom string, source, derived []byte) strataPreview {
	fields := strings.Fields(savedCmd)
	gen := fields
	for i, f := range fields {
		if f == "--port" && i+1 < len(fields) {
			gen = fields[:i+2]
			break
		}
	}
	var toks []strataCmdToken
	for _, f := range gen {
		toks = append(toks, strataCmdToken{Text: f, Source: "generated"})
	}
	custom = strings.TrimSpace(custom)
	for _, f := range strings.Fields(custom) {
		toks = append(toks, strataCmdToken{Text: f, Source: "custom"})
	}
	toks = append(toks, strataCmdToken{Text: "--config <derived run config>", Source: "generated"})

	var src, der struct {
		Args []string `json:"args"`
	}
	_ = json.Unmarshal(source, &src)
	_ = json.Unmarshal(derived, &der)
	own := map[string]bool{}
	for _, l := range engineArgLines(src.Args) {
		own[l] = true
	}
	lines := engineArgLines(der.Args)
	for i, l := range lines {
		t := strataCmdToken{Text: l, Source: "runconfig"}
		if !own[l] {
			t.Source = "generated"
			t.Knob = strings.Fields(l)[0]
		}
		if i == 0 {
			t.Section = "engine args, in the derived run config"
		}
		toks = append(toks, t)
	}

	serve := strings.Join(gen, " ")
	effective := serve
	if custom != "" {
		effective += " " + custom
	}
	effective += " --config <derived run config>"
	engine := "\n\n# engine args in the derived run config\n" + strings.Join(lines, "\n")
	return strataPreview{
		Cmd:       effective + engine,
		Effective: effective + engine,
		Generated: serve + " --config <derived run config>" + engine,
		Custom:    custom,
		Tokens:    toks,
	}
}

// engineArgLines puts each `--flag value` pair of an engine argv on one line.
func engineArgLines(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "--") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
			a += " " + args[i+1]
			i++
		}
		out = append(out, a)
	}
	return out
}

// strataEstimate answers the estimate route for a Strata model. actual=true
// describes the loaded block (the dashboard's VRAM band); otherwise the query
// carries the editor's form (ctx, vram, parallel, strataKv, strataMtp,
// strataSpec, strataPrefill, ngramIo) on top of QM's defaults. The budget is the form's vram, else
// the model's estVramGB: the spawn's reserve leaves the engine exactly that.
func (s *Server) strataEstimate(w http.ResponseWriter, r *http.Request, mc config.ModelConfig) {
	m := s.strataModelOf(mc)
	q := r.URL.Query()
	budget := mc.EstVramGB
	if v, err := strconv.ParseFloat(q.Get("vram"), 64); err == nil && v > 0 {
		budget = v
	}
	// The engine fills what the reserve floor leaves of the free VRAM, which can
	// be less than the budget; TargetVramGB keeps the budget so the gap shows.
	estimate := func(sc config.StrataConfig) autogen.EstimateResult {
		res := autogen.StrataEstimate(m, sc, autogen.StrataFillGB(m, mc.Strata.ReserveMiB, budget))
		res.TargetVramGB = budget
		return res
	}
	if q.Get("actual") == "true" {
		writeJSON(w, estimate(mc.Strata))
		return
	}
	var ov autogen.Override
	ov.Ctx, _ = strconv.Atoi(q.Get("ctx"))
	ov.Parallel, _ = strconv.Atoi(q.Get("parallel"))
	ov.StrataKv = q.Get("strataKv")
	ov.StrataMtp = q.Get("strataMtp")
	ov.StrataSpec, _ = strconv.Atoi(q.Get("strataSpec"))
	ov.StrataPrefill = q.Get("strataPrefill")
	ov.StrataKvResident, _ = strconv.Atoi(q.Get("strataKvResident"))
	ov.Mmproj = q.Get("mmproj")
	if msg := ngramIoErr(q.Get("ngramIo")); msg != "" {
		shared.SendResponse(w, r, http.StatusBadRequest, msg)
		return
	}
	ov.NgramIo = strings.ToLower(strings.TrimSpace(q.Get("ngramIo")))
	if err := autogen.StrataKnobErr(ov); err != nil {
		shared.SendResponse(w, r, http.StatusBadRequest, err.Error())
		return
	}
	sc := autogen.StrataBlock(m, &ov)
	// The form's unsaved reader pick, on the projector the saved config paired.
	sc.Mmproj = mc.Strata.Mmproj
	sc.MmprojGpu = sc.Mmproj != "" && autogen.StrataVisionOnGPU(&ov)
	if strings.EqualFold(strings.TrimSpace(ov.Mmproj), "none") {
		sc.Mmproj, sc.MmprojGpu = "", false
	}
	writeJSON(w, estimate(sc))
}
