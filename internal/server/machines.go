package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/autogen"
	"github.com/quartermaster-labs/quartermaster/internal/link"
	"github.com/quartermaster-labs/quartermaster/internal/process"
	"github.com/quartermaster-labs/quartermaster/internal/shared"
)

// Connected machines: the server's half of internal/link.
//
// Coming in, a request from a paired machine enters through ServeLinked, which
// marks it with who sent it and what they may do. That mark, and never the
// address, is what the admin guard and the API-key check go by from then on.
//
// Going out there are two doors. /m/{machine}/v1/... is the other machine's model
// API under an address of its own. /api/machines/{id}/view/... replays a
// dashboard request there. The browser keeps talking to this one, so nothing about the
// other machine has to be reachable, or trusted, by the browser.
//
// One hop only: a request that came in over the link is never sent on over
// another one. Two machines that forward to each other would pass it back and
// forth. The `peers:` of the config are not links: their models are in this
// machine's own list, so whoever may use its models may use those.

// SetMachines hands the server its paired machines. Call once, before serving.
func (s *Server) SetMachines(m *link.Manager) { s.machines = m }

type linkedCtxKey struct{}

// linkedFrom returns the paired machine a request came from, if it came over the
// link at all.
func linkedFrom(r *http.Request) (link.Machine, bool) {
	m, ok := r.Context().Value(linkedCtxKey{}).(link.Machine)
	return m, ok
}

// linkedAddr stands in for the address of every paired machine. It is from the
// block reserved for documentation, so no check for loopback, a home network or an
// allowed range takes it for a caller of its own. Never put anything the other
// machine says here: one that calls itself 127.0.0.1 would pass for this computer.
const linkedAddr = "192.0.2.1:0"

const refusedLinked = "forbidden: this machine lets yours use its models, not its dashboard"

// ServeLinked answers a paired machine. link.Manager has checked its key and that
// it has some access here.
func (s *Server) ServeLinked(m link.Machine, w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case linkOutlookPath:
		s.serveLinkOutlook(w, r)
		return
	case linkModelsPath:
		writeJSON(w, linkModels{Models: s.sharedModels(), Metrics: s.backendMetrics.snapshot()})
		return
	}
	if m.Access != link.AccessFull && !inferencePath(r.URL.Path) {
		shared.SendResponse(w, r, http.StatusForbidden, refusedLinked)
		return
	}
	// Several routes act on this machine's own desktop when the caller is
	// loopback (open a file, show a folder dialog, quit). A forwarder in front of
	// the link port can make a remote machine arrive from 127.0.0.1, so the
	// address is replaced by one no such check accepts. The log shows the name.
	r.RemoteAddr = linkedAddr
	r.Header.Del("X-Forwarded-For")
	r.Header.Del("X-Real-Ip")
	r = r.WithContext(context.WithValue(r.Context(), linkedCtxKey{}, m))
	(*s.handler.Load()).ServeHTTP(w, r)
}

// inferencePath reports whether path belongs to the inference API: what a
// machine that may only use the models can reach.
func inferencePath(path string) bool {
	// "/v1/../api/x" starts like the model API and is something else.
	if strings.Contains(path, "//") || slices.Contains(strings.Split(path, "/"), "..") || slices.Contains(strings.Split(path, "/"), ".") {
		return false
	}
	if path == "/health" || path == "/llms.txt" || strings.HasPrefix(path, "/v1/") || strings.HasPrefix(path, "/v/") ||
		strings.HasPrefix(path, "/sdapi/") || strings.HasPrefix(path, "/sdcpp/") {
		return true
	}
	return siteExact[path] && path != "/" && path != "/ui" && path != "/favicon.ico" && path != "/wol-health"
}

// machineInfo is what paired machines tell each other beside the basics.
type machineInfo struct {
	GPUs       []machineGPU   `json:"gpus"`
	RamUsedMB  int            `json:"ramUsedMB"`
	RamTotalMB int            `json:"ramTotalMB"`
	Running    []machineModel `json:"running"`
}

type machineGPU struct {
	Name    string `json:"name"`
	UsedMB  int    `json:"usedMB"`
	TotalMB int    `json:"totalMB"`
}

type machineModel struct {
	ID    string `json:"id"`
	Name  string `json:"name,omitempty"`
	State string `json:"state"`
}

// MachineInfo describes this machine to a paired one (link.Options.Info).
func (s *Server) MachineInfo() any {
	out := machineInfo{GPUs: []machineGPU{}, Running: []machineModel{}}
	if s.perf != nil {
		sys, gpus := s.perf.Current()
		for _, g := range autogen.EligibleGpuStats(gpus, s.offloadSettingsVal().MultiGpuEnabled(), s.offloadSettingsVal().DevicePolicy()) {
			out.GPUs = append(out.GPUs, machineGPU{Name: g.Name, UsedMB: g.MemUsedMB, TotalMB: g.MemTotalMB})
		}
		if n := len(sys); n > 0 {
			out.RamUsedMB, out.RamTotalMB = sys[n-1].MemUsedMB, sys[n-1].MemTotalMB
		}
	}
	cfg := s.config()
	for id, state := range s.local.RunningModels() {
		if state != process.StateStopped {
			out.Running = append(out.Running, machineModel{ID: id, Name: cfg.Models[id].Name, State: string(state)})
		}
	}
	slices.SortFunc(out.Running, func(a, b machineModel) int { return strings.Compare(a.ID, b.ID) })
	return out
}

type machineDTO struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	Slug      string      `json:"slug"` // its address here: /m/<slug>/v1
	Addresses []string    `json:"addresses"`
	Access    link.Access `json:"access"` // what it may do here
	Auto      bool        `json:"auto"`   // Auto may choose it
	PairedAt  time.Time   `json:"pairedAt"`

	Online    bool   `json:"online"`
	Reachable bool   `json:"reachable"`
	Removed   bool   `json:"removed,omitempty"`
	Error     string `json:"error,omitempty"`
	LatencyMS int64  `json:"latencyMs,omitempty"`
	LastSeen  int64  `json:"lastSeen,omitempty"` // unix ms

	Host    string          `json:"host,omitempty"` // what it calls itself
	Version string          `json:"version,omitempty"`
	OS      string          `json:"os,omitempty"`
	Granted link.Access     `json:"granted"` // what this machine may do there
	Info    json.RawMessage `json:"info,omitempty"`
}

type offerDTO struct {
	Code    string      `json:"code"`
	Link    string      `json:"link"`
	Access  link.Access `json:"access"`
	Expires int64       `json:"expires"` // unix ms
}

type machinesDTO struct {
	Self struct {
		ID        string   `json:"id"`
		Name      string   `json:"name"`
		Version   string   `json:"version"`
		OS        string   `json:"os"`
		Addresses []string `json:"addresses"`
		Listening bool     `json:"listening"`
		Error     string   `json:"error,omitempty"`
		Info      any      `json:"info"`
	} `json:"self"`
	Machines []machineDTO `json:"machines"`
	Auto     bool         `json:"auto"`   // the Auto address is on
	Borrow   string       `json:"borrow"` // who answers for models this one does not have
	Offer    *offerDTO    `json:"offer,omitempty"`
}

func offerOf(o link.Offer) *offerDTO {
	return &offerDTO{Code: o.Code, Link: o.Link, Access: o.Access, Expires: o.Expires.UnixMilli()}
}

func machineOf(st link.State) machineDTO {
	d := machineDTO{
		ID: st.ID(), Name: st.Name, Addresses: st.Addresses, Access: st.Access, Auto: !st.NoAuto, PairedAt: st.PairedAt,
		Online: st.Online, Reachable: st.Reachable, Removed: st.Removed, Error: st.Error,
		LatencyMS: st.Latency.Milliseconds(),
		Host:      st.Status.Name, Version: st.Status.Version, OS: st.Status.OS, Granted: st.Status.Access, Info: st.Status.Info,
	}
	if d.Granted == "" {
		d.Granted = link.AccessNone
	}
	if !st.LastSeen.IsZero() {
		d.LastSeen = st.LastSeen.UnixMilli()
	}
	return d
}

func (s *Server) requireMachines(w http.ResponseWriter, r *http.Request) bool {
	if s.machines == nil {
		shared.SendResponse(w, r, http.StatusNotImplemented, "connecting machines is not available on this server")
		return false
	}
	return true
}

func (s *Server) machineError(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusBadRequest
	if errors.Is(err, link.ErrUnknownMachine) {
		status = http.StatusNotFound
	}
	shared.SendResponse(w, r, status, err.Error())
}

// GET /api/machines
func (s *Server) handleMachines(w http.ResponseWriter, r *http.Request) {
	if !s.requireMachines(w, r) {
		return
	}
	var out machinesDTO
	out.Self.ID, out.Self.Name, out.Self.Version = s.machines.ID(), s.machines.Name(), s.build.Version
	out.Self.OS, out.Self.Addresses, out.Self.Info = runtime.GOOS, s.machines.Addresses(), s.MachineInfo()
	on, err := s.machines.Listening()
	out.Self.Listening = on
	if err != nil {
		out.Self.Error = err.Error()
	}
	out.Auto, out.Borrow = s.machines.Auto(), s.machines.Borrow()
	out.Machines = []machineDTO{}
	states := s.machines.Machines()
	for i, slug := range machineSlugs(states) {
		d := machineOf(states[i])
		d.Slug = slug
		out.Machines = append(out.Machines, d)
	}
	if o, ok := s.machines.Offered(); ok {
		out.Offer = offerOf(o)
	}
	writeJSON(w, out)
}

// POST /api/machines/offer {access}: a code for another machine to use.
func (s *Server) handleMachineOffer(w http.ResponseWriter, r *http.Request) {
	if !s.requireMachines(w, r) {
		return
	}
	var in struct {
		Access link.Access `json:"access"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		shared.SendResponse(w, r, http.StatusBadRequest, "invalid JSON")
		return
	}
	o, err := s.machines.Offer(in.Access)
	if err != nil {
		s.machineError(w, r, err)
		return
	}
	writeJSON(w, offerOf(o))
}

// DELETE /api/machines/offer
func (s *Server) handleMachineOfferCancel(w http.ResponseWriter, r *http.Request) {
	if s.requireMachines(w, r) {
		s.machines.CancelOffer()
		w.WriteHeader(http.StatusNoContent)
	}
}

// POST /api/machines/pair {code, address, access}: use a code shown elsewhere.
func (s *Server) handleMachinePair(w http.ResponseWriter, r *http.Request) {
	if !s.requireMachines(w, r) {
		return
	}
	var in struct {
		Code    string      `json:"code"`
		Address string      `json:"address"`
		Access  link.Access `json:"access"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		shared.SendResponse(w, r, http.StatusBadRequest, "invalid JSON")
		return
	}
	code, addrs, err := link.ParseLink(in.Code, in.Address)
	if err != nil {
		s.machineError(w, r, err)
		return
	}
	m, err := s.machines.Pair(r.Context(), code, addrs, in.Access)
	if err != nil {
		s.machineError(w, r, err)
		return
	}
	writeJSON(w, machineOf(link.State{Machine: m, Online: true}))
}

// PATCH /api/machines/{id} {name?, access?, auto?}
func (s *Server) handleMachineChange(w http.ResponseWriter, r *http.Request) {
	if !s.requireMachines(w, r) {
		return
	}
	var in struct {
		Name   *string      `json:"name"`
		Access *link.Access `json:"access"`
		Auto   *bool        `json:"auto"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		shared.SendResponse(w, r, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := s.machines.Change(r.PathValue("id"), in.Name, in.Access); err != nil {
		s.machineError(w, r, err)
		return
	}
	if in.Auto != nil {
		if err := s.machines.SetInAuto(r.PathValue("id"), *in.Auto); err != nil {
			s.machineError(w, r, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/machines/{id}
func (s *Server) handleMachineRemove(w http.ResponseWriter, r *http.Request) {
	if !s.requireMachines(w, r) {
		return
	}
	if err := s.machines.Remove(r.PathValue("id")); err != nil {
		s.machineError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleMachineView replays a dashboard request on a paired machine.
func (s *Server) handleMachineView(w http.ResponseWriter, r *http.Request) {
	if !s.requireMachines(w, r) {
		return
	}
	id := r.PathValue("id")
	s.forwardTo(w, r, id, "/api/machines/"+url.PathEscape(id)+"/view")
}

// /m/{machine}/v1/...: a paired machine's inference API under an address of its
// own on this one. The plain paths always mean this machine, so nobody has to
// wonder where a request ran.
//
// Who may use it is machineDoor's to say.
func (s *Server) handleMachineAPI(w http.ResponseWriter, r *http.Request) {
	if !s.requireMachines(w, r) {
		return
	}
	name := r.PathValue("machine")
	prefix := "/m/" + name
	path := strings.TrimPrefix(r.URL.Path, prefix)
	if !inferencePath(path) {
		shared.SendResponse(w, r, http.StatusNotFound, "only the model API is served under "+prefix+": use "+prefix+"/v1/...")
		return
	}
	if why := s.machineDoor(r); why != "" {
		shared.SendResponse(w, r, http.StatusForbidden, "forbidden: "+why)
		return
	}
	if strings.EqualFold(name, autoSlug) {
		s.handleAuto(w, r, path)
		return
	}
	machines := s.machines.Machines()
	i := slices.Index(machineSlugs(machines), strings.ToLower(name))
	if i < 0 {
		i = slices.IndexFunc(machines, func(st link.State) bool { return st.ID() == name })
	}
	if i < 0 {
		shared.SendResponse(w, r, http.StatusNotFound, "no connected machine is called "+name)
		return
	}
	s.forwardTo(w, r, machines[i].ID(), "/m/"+url.PathEscape(name))
}

// machineDoor says why a caller may not use the models of connected machines, ""
// when it may.
//
// Whoever may use the models here is not thereby welcome on the other machine,
// which has let in this one and not its neighbours. Without an API key it is
// therefore open only to those who may use the dashboard, who could open the
// other machine there anyway: this computer, and what -admin-allow or -admin-open
// adds. A key that is limited to some models here says nothing about the models
// there.
func (s *Server) machineDoor(r *http.Request) string {
	if _, limited := listenerModelSet(r); limited {
		return "this address serves some models of this machine only"
	}
	if _, limited := apiKeyModelSet(r); limited {
		return "this API key is limited to some models of this machine"
	}
	if len(s.config().RequiredAPIKeys) == 0 && !s.adminAllowed(r) &&
		!(isPlaygroundRequest(r) && s.playground != nil && s.playground.userFromRequest(r) != "") {
		return "create an API key to use connected machines from another computer"
	}
	return ""
}

// machineSlugs names each machine in its address: its name in lower case with
// dashes, or its id where that is empty, taken or reserved.
func machineSlugs(machines []link.State) []string {
	out := make([]string, 0, len(machines))
	for _, m := range machines {
		slug := strings.Trim(strings.Map(func(r rune) rune {
			switch {
			case r >= 'A' && r <= 'Z':
				return r + 'a' - 'A'
			case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
				return r
			}
			return '-'
		}, m.Name), "-")
		if slug == "" || slug == autoSlug || slices.Contains(out, slug) {
			slug = m.ID()
		}
		out = append(out, slug)
	}
	return out
}

// forwardTo sends the request on to a paired machine, with prefix cut off its path.
func (s *Server) forwardTo(w http.ResponseWriter, r *http.Request, id, prefix string) {
	if from, ok := linkedFrom(r); ok {
		shared.SendResponse(w, r, http.StatusForbidden, "forbidden: "+from.Name+" can use this machine, not the ones connected to it")
		return
	}
	rt, st, err := s.machines.Transport(id)
	if err != nil {
		s.machineError(w, r, err)
		return
	}
	// The escaped form is cut and parsed again, so a model id with an escaped
	// slash in it arrives as it was sent.
	to, err := url.Parse(strings.TrimPrefix(r.URL.EscapedPath(), prefix))
	if err != nil || !strings.HasPrefix(to.Path, "/") {
		shared.SendResponse(w, r, http.StatusBadRequest, "invalid path")
		return
	}
	slug := st.ID()
	machines := s.machines.Machines()
	if i := slices.IndexFunc(machines, func(m link.State) bool { return m.ID() == slug }); i >= 0 {
		slug = machineSlugs(machines)[i]
	}
	base := requestBase(r) + "/m/" + slug
	needsKey := len(s.config().RequiredAPIKeys) > 0
	(&httputil.ReverseProxy{
		Transport: rt,
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Scheme, p.Out.URL.Host = "https", link.Host
			p.Out.URL.Path, p.Out.URL.RawPath = to.Path, to.RawPath
			p.Out.Host = link.Host
			// What the caller holds for this machine is none of the other's business,
			// and a browser's marks describe a page that is not the other's either:
			// the cross-site check was made here, on the way in.
			for h := range p.Out.Header {
				if h == "Cookie" || h == "Authorization" || h == "X-Api-Key" || h == "Origin" || h == "Referer" || strings.HasPrefix(h, "Sec-") {
					p.Out.Header.Del(h)
				}
			}
			// So the other machine can say under which address it was asked (connect.go).
			p.Out.Header.Set(callerBaseHeader, base)
			p.Out.Header.Del(callerKeyHeader)
			if needsKey {
				p.Out.Header.Set(callerKeyHeader, "1")
			}
		},
		ModifyResponse: func(res *http.Response) error {
			// What acts on this origin in the browser, or would have it ask for a password.
			for _, h := range []string{"Set-Cookie", "Clear-Site-Data", "Www-Authenticate", "Strict-Transport-Security", "Service-Worker-Allowed", "Refresh"} {
				res.Header.Del(h)
			}
			res.Header.Set(answeredBy, slug)
			if loc := res.Header.Get("Location"); strings.HasPrefix(loc, "/") {
				res.Header.Set("Location", prefix+loc)
			}
			if r.Header.Get("Origin") != "" && openToSites(r.URL.Path) {
				res.Header.Set("Access-Control-Allow-Origin", "*")
			}
			// The answer is another machine's, served under this one's name. Opened as
			// a page it must not be able to run scripts with this dashboard's rights.
			res.Header.Set("Content-Security-Policy", "sandbox")
			res.Header.Set("X-Content-Type-Options", "nosniff")
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() == nil {
				s.proxylog.Warnf("machines: %s %s on %s: %v", r.Method, to.Path, st.Name, err)
			}
			why := ": " + err.Error()
			if op := (*net.OpError)(nil); errors.As(err, &op) && op.Op == "dial" {
				why = ". Is it on, and is Quartermaster running there?"
			}
			shared.SendResponse(w, r, http.StatusBadGateway, st.Name+" does not answer"+why)
		},
	}).ServeHTTP(w, r)
}

type tailnetDTO struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	OS      string `json:"os"`
}

// GET /api/machines/tailnet: the machines Tailscale knows and sees, so an
// address need not be typed. Only a suggestion: being listed grants nothing.
func (s *Server) handleMachineTailnet(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	exe, err := exec.LookPath("tailscale")
	if err != nil && runtime.GOOS == "windows" {
		exe = filepath.Join(`C:\Program Files\Tailscale`, "tailscale.exe")
	}
	out := []tailnetDTO{}
	if exe != "" { // a missing file just fails to run
		cmd := exec.CommandContext(ctx, exe, "status", "--json")
		hideConsole(cmd)
		if raw, err := cmd.Output(); err == nil {
			out = tailnetPeers(raw)
		}
	}
	writeJSON(w, out)
}

// tailnetPeers reads `tailscale status --json`. Phones are left out: they cannot
// run a Quartermaster.
func tailnetPeers(raw []byte) []tailnetDTO {
	var st struct {
		Peer map[string]struct {
			HostName     string
			DNSName      string
			OS           string
			TailscaleIPs []string
			Online       bool
		}
	}
	out := []tailnetDTO{}
	if json.Unmarshal(raw, &st) != nil {
		return out
	}
	for _, p := range st.Peer {
		if !p.Online || len(p.TailscaleIPs) == 0 || p.OS == "android" || p.OS == "iOS" || p.OS == "tvOS" {
			continue
		}
		name, _, _ := strings.Cut(p.DNSName, ".")
		if name == "" {
			name = p.HostName
		}
		out = append(out, tailnetDTO{Name: name, Address: p.TailscaleIPs[0], OS: p.OS})
	}
	slices.SortFunc(out, func(a, b tailnetDTO) int { return strings.Compare(a.Name, b.Name) })
	return out
}
