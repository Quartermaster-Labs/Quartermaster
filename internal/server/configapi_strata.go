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
	resp := modelConfigResp{Id: realID, Gguf: mc.Strata.Source, Cmd: strings.TrimSpace(cmd), Class: "llm", HasOverride: existing != nil}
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
	if gf, err := autogen.LoadGenerateFile(s.autogen.GeneratePath, s.autogen.ModelsDir); err == nil {
		for _, e := range gf.Settings.Backends {
			resp.Backends = append(resp.Backends, backendEntryToDTO(e))
		}
	}
	mtpSpec, _ := strconv.Atoi(strataMTPSpec)
	// What each knob left on Auto launches with: the block an empty override
	// produces.
	auto := autogen.StrataBlock(m, nil)
	resp.Strata = &strataInfoDTO{
		Family: m.Family, BaseModel: m.BaseModel,
		HasMtp: m.MTP != "",
		Kv:     m.Kv, Spec: m.Spec, MaxContext: m.MaxContext, Prefill: auto.Prefill,
		MtpSpec: mtpSpec, RamKeepGiB: auto.RamKeepGiB,
		KvTypes:  autogen.StrataKvTypes,
		Profiled: autogen.StrataProfiled(m),
		Fit:      autogen.StrataFitInfo(m),
	}
	return resp
}

// strataCmdPreview renders what a candidate override launches: the serve
// command and the engine args of the run config the spawn would derive. The
// reserve shown is the floor; the spawn raises it to the free VRAM beyond the
// budget, which is only known then.
func (s *Server) strataCmdPreview(w http.ResponseWriter, r *http.Request, mc config.ModelConfig, body overrideDTO) {
	var ov autogen.Override
	applyOverrideDTO(&ov, body)
	if err := autogen.StrataKnobErr(ov); err != nil {
		shared.SendResponse(w, r, http.StatusBadRequest, err.Error())
		return
	}
	sc := autogen.StrataBlock(strataRunModel(mc), &ov)
	sc.HipOrdinal = mc.Strata.HipOrdinal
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
	var doc struct {
		Args []string `json:"args"`
	}
	_ = json.Unmarshal(derived, &doc)
	cmd := strings.TrimSpace(mc.Cmd) + "\n--config <derived run config>\n\n# engine args in the derived run config\n" + strings.Join(engineArgLines(doc.Args), "\n")
	writeJSON(w, map[string]string{"cmd": cmd})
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
// carries the editor's form (ctx, vram, strataKv, strataMtp, strataSpec,
// strataPrefill) on top of QM's defaults. The budget is the form's vram, else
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
	ov.StrataKv = q.Get("strataKv")
	ov.StrataMtp = q.Get("strataMtp")
	ov.StrataSpec, _ = strconv.Atoi(q.Get("strataSpec"))
	ov.StrataPrefill = q.Get("strataPrefill")
	if err := autogen.StrataKnobErr(ov); err != nil {
		shared.SendResponse(w, r, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, estimate(autogen.StrataBlock(m, &ov)))
}
