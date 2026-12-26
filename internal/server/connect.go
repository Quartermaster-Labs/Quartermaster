package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"text/template"

	"github.com/quartermaster-labs/quartermaster/internal/config"
	"github.com/quartermaster-labs/quartermaster/internal/link"
	"github.com/quartermaster-labs/quartermaster/internal/process"
	"github.com/quartermaster-labs/quartermaster/internal/shared"
)

// Connecting an app: what another program needs to use a model here.
//
// One set of facts, two readers. GET /api/connect feeds the dashboard's "Connect
// an app" dialog, GET /llms.txt tells an agent the same in plain text, so neither
// a person nor a program has to work it out from the source. The ready-made
// settings are templates in connect_apps.go.
//
// The address is taken from the request: whatever the caller reached us under is
// what works for it. For a connected machine the caller talks to the machine in
// between, which says so in callerBaseHeader.

// Set by forwardTo, believed only on a request that came over the link.
const (
	callerBaseHeader = "X-Quartermaster-Base" // the address of this machine as the caller has it, without /v1
	callerKeyHeader  = "X-Quartermaster-Key"  // "1" when that address wants an API key
)

// keyPlaceholder stands for the caller's API key in every snippet.
const keyPlaceholder = "YOUR_API_KEY"

// connectKind is what a model is for, and where it answers.
type connectKind struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Endpoint string `json:"endpoint"`
	on       func(config.ModelCapConfig) bool
}

func inOut(in, out string) func(config.ModelCapConfig) bool {
	return func(c config.ModelCapConfig) bool { return slices.Contains(c.In, in) && slices.Contains(c.Out, out) }
}

// In the order modelCategory (ui-svelte/src/lib/modelUtils.ts) asks. Chat last: it
// is what a model is when nothing says otherwise.
var connectKinds = []connectKind{
	{"segment", "image segmentation", "/v1/segment", func(c config.ModelCapConfig) bool { return c.Segmentation }},
	{"3d", "image to 3D", "/v1/3d/generations", inOut("image", "3d")},
	{"video", "video", "/sdcpp/v1/vid_gen", inOut("text", "video")},
	{"image", "images", "/v1/images/generations", inOut("text", "image")},
	{"image-edit", "image editing", "/v1/images/edits", inOut("image", "image")},
	{"music", "music", "/v1/music/generations", func(c config.ModelCapConfig) bool { return c.Music }},
	{"music-edit", "music editing", "/v1/music/edits", func(c config.ModelCapConfig) bool { return c.MusicEdit }},
	{"separation", "separating vocals and instruments", "/v1/audio/separations", func(c config.ModelCapConfig) bool { return c.Separation }},
	{"score", "music to written score", "/v1/music/transcriptions", func(c config.ModelCapConfig) bool { return c.MusicTranscribe != "" }},
	{"speech", "speech", "/v1/audio/speech", inOut("text", "audio")},
	{"transcribe", "transcription", "/v1/audio/transcriptions", inOut("audio", "text")},
	{"decision", "decisions", "/v1/systemone", func(c config.ModelCapConfig) bool { return c.Decision }},
	{"rerank", "reranking", "/v1/rerank", func(c config.ModelCapConfig) bool { return c.Reranker }},
	{"embed", "embeddings", "/v1/embeddings", func(c config.ModelCapConfig) bool { return c.Embedding }},
	{"chat", "chat", "/v1/chat/completions", func(config.ModelCapConfig) bool { return true }},
}

func kindOf(c config.ModelCapConfig) connectKind {
	return connectKinds[slices.IndexFunc(connectKinds, func(k connectKind) bool { return k.on(c) })]
}

// connectModel is one model as an app sees it.
type connectModel struct {
	ID     string      `json:"model"` // what goes in the `model` field, as /v1/models lists it
	Key    string      `json:"id"`    // its id in the config
	Name   string      `json:"name"`
	Kind   connectKind `json:"kind"`
	Ctx    int         `json:"ctx,omitempty"` // of one conversation
	Slots  int         `json:"slots,omitempty"`
	Images bool        `json:"images"`
	Tools  bool        `json:"tools"`
	Effort []string    `json:"effort,omitempty"`
	State  string      `json:"state"`
	port   int
}

func (m connectModel) facts() connectModel { return m }

func (m connectModel) running() bool { return m.State != string(process.StateStopped) }

func (s *Server) connectModelOf(cfg *config.Config, id string, running map[string]process.ProcessState) connectModel {
	mc := cfg.Models[id]
	m := connectModel{
		ID: publicModelID(cfg, id), Key: id, Name: id, Kind: kindOf(mc.Capabilities), port: mc.ListenPort,
		Images: slices.Contains(mc.Capabilities.In, "image"), Tools: mc.Capabilities.Tools,
		Effort: mc.Capabilities.ReasoningEffort, State: string(process.StateStopped),
	}
	if n := strings.TrimSpace(mc.Name); n != "" {
		m.Name = n
	}
	// A running model is described as it was started: the config may have changed
	// since, and the spawn guards may have given it less.
	cmd := mc.Cmd
	if st, ok := running[id]; ok {
		m.State = string(st)
		if c, _ := s.local.LaunchedCmd(id); c != "" {
			cmd = c
		}
	}
	m.Ctx, m.Slots = perSlotCtx(config.ParseCmd(cmd))
	if m.Ctx == 0 {
		m.Ctx = mc.Capabilities.Context
	}
	return m
}

// connectModels lists what this caller may use, running ones first. It is the
// selection /v1/models makes.
func (s *Server) connectModels(r *http.Request, keyScope map[string]bool) []connectModel {
	cfg := s.config()
	allowed, scoped := listenerModelSet(r)
	running := s.local.RunningModels()
	var out []connectModel
	for id, mc := range cfg.Models {
		if mc.Unlisted || (scoped && !allowed[id]) || (keyScope != nil && !keyScope[id]) {
			continue
		}
		out = append(out, s.connectModelOf(&cfg, id, running))
	}
	slices.SortFunc(out, func(a, b connectModel) int {
		if a.running() != b.running() {
			if a.running() {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// callerBase is this machine's address as the caller has it, without /v1, and
// whether that address wants an API key.
func (s *Server) callerBase(r *http.Request) (base string, needsKey bool) {
	if _, ok := linkedFrom(r); ok {
		if b := r.Header.Get(callerBaseHeader); b != "" {
			return b, r.Header.Get(callerKeyHeader) == "1"
		}
	}
	return requestBase(r), len(s.config().RequiredAPIKeys) > 0
}

func requestBase(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	host := r.Host
	// Some runtimes (Node among them) try localhost as ::1 first, where a server
	// bound to IPv4 is not.
	if h, port, err := net.SplitHostPort(host); err == nil && strings.EqualFold(h, "localhost") {
		host = net.JoinHostPort("127.0.0.1", port)
	} else if strings.EqualFold(host, "localhost") {
		host = "127.0.0.1"
	}
	return scheme + "://" + host
}

// SetListenAddr tells the server the main address it is bound to, so it can say
// where other computers reach it. Call once, before serving.
func (s *Server) SetListenAddr(addr string) { s.listenAddr = addr }

// connectAddress is a base URL for other computers, and the network adapter it is
// on: a machine with a VPN has several that look alike.
type connectAddress struct {
	URL string `json:"url"`
	Via string `json:"via,omitempty"`
}

// elsewhere lists the base URLs other computers can use, none when the server
// only listens on this one.
func (s *Server) elsewhere(r *http.Request) []connectAddress {
	host, port, err := net.SplitHostPort(s.listenAddr)
	if err != nil {
		return nil
	}
	p, _ := strconv.Atoi(port)
	addrs := []string{s.listenAddr}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		addrs = link.LocalAddresses(p)
	} else if strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback()) {
		return nil
	}
	scheme, _, _ := strings.Cut(requestBase(r), "://")
	out := make([]connectAddress, len(addrs))
	for i, a := range addrs {
		h, _, _ := net.SplitHostPort(a)
		out[i] = connectAddress{URL: scheme + "://" + a + "/v1", Via: link.Adapter(h)}
	}
	return out
}

type connectDTO struct {
	connectModel
	Base      string           `json:"base"` // with /v1
	Root      string           `json:"root"` // without: what Anthropic clients want
	NeedsKey  bool             `json:"needsKey"`
	Key       string           `json:"keyPlaceholder"`
	Elsewhere []connectAddress `json:"elsewhere,omitempty"`
	Own       string           `json:"own,omitempty"` // an address that serves this model alone
	Test      *connectStep     `json:"test,omitempty"`
	Apps      []connectApp     `json:"apps"`
}

func (s *Server) connectFor(r *http.Request, m connectModel) connectDTO {
	base, needsKey := s.callerBase(r)
	d := connectDTO{connectModel: m, Base: base + "/v1", Root: base, NeedsKey: needsKey, Key: keyPlaceholder}
	if _, linked := linkedFrom(r); !linked {
		d.Elsewhere = s.elsewhere(r)
		if m.port > 0 {
			scheme, host, _ := strings.Cut(base, "://")
			if h, _, err := net.SplitHostPort(host); err == nil {
				host = h
			}
			d.Own = scheme + "://" + net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(m.port)) + "/v1"
		}
	}
	d.Test, d.Apps = connectSetups(d)
	return d
}

// connectLookup finds a model by the names a request may use, among those the
// caller may see.
func (s *Server) connectLookup(r *http.Request, keyScope map[string]bool, name string) (connectModel, bool) {
	cfg := s.config()
	id, ok := cfg.RealModelName(name)
	if !ok {
		return connectModel{}, false
	}
	if allowed, scoped := listenerModelSet(r); (scoped && !allowed[id]) || (keyScope != nil && !keyScope[id]) {
		return connectModel{}, false
	}
	return s.connectModelOf(&cfg, id, s.local.RunningModels()), true
}

// GET /api/connect?model=<id>
func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	m, ok := s.connectLookup(r, nil, r.URL.Query().Get("model"))
	if !ok {
		shared.SendResponse(w, r, http.StatusNotFound, "model not found")
		return
	}
	writeJSON(w, s.connectFor(r, m))
}

// GET /llms.txt[?model=<id>]: how to use this server, for an agent to read.
//
// Anyone may ask, like /health. With API keys in use the models are named only to
// a caller who sent one, or who may open the dashboard anyway.
func (s *Server) handleLLMsTxt(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	base, needsKey := s.callerBase(r)
	admin := s.adminAllowed(r)
	provided := shared.ExtractAPIKey(r)
	valid := keyValid(cfg.RequiredAPIKeys, provided)
	_, linked := linkedFrom(r)
	var scope map[string]bool
	if valid {
		scope = buildKeyScopes(cfg)[provided]
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")

	view := llmsView{Base: base, NeedsKey: needsKey, Key: keyPlaceholder, Hidden: len(cfg.RequiredAPIKeys) > 0 && !admin && !valid && !linked}
	if name := r.URL.Query().Get("model"); name != "" && !view.Hidden {
		m, ok := s.connectLookup(r, scope, name)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprintf(w, "There is no model called %q here. %s/llms.txt lists them.\n", name, base)
			return
		}
		d := s.connectFor(r, m)
		view.One = &d
	} else if !view.Hidden {
		for _, m := range s.connectModels(r, scope) {
			if m.running() {
				view.Running = append(view.Running, m)
			} else {
				view.Others = append(view.Others, m)
			}
			if !slices.ContainsFunc(view.Kinds, func(k connectKind) bool { return k.ID == m.Kind.ID }) {
				view.Kinds = append(view.Kinds, m.Kind)
			}
		}
		if _, scoped := listenerModelSet(r); !scoped && scope == nil && !linked && s.machines != nil && (admin || valid) {
			borrow := s.machines.Borrow()
			if s.machines.Auto() {
				view.Auto = base + "/m/" + autoSlug
			}
			states := s.machines.Machines()
			for i, slug := range machineSlugs(states) {
				if states[i].ID() == borrow {
					view.Lender = states[i].Name
				}
				if states[i].Online && states[i].Status.Access != link.AccessNone {
					view.Machines = append(view.Machines, llmsMachine{Name: states[i].Name, Base: base + "/m/" + slug})
				}
			}
		}
	}
	var buf bytes.Buffer
	if err := llmsText.Execute(&buf, view); err != nil {
		s.proxylog.Errorf("llms.txt: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	_, _ = w.Write(buf.Bytes())
}

type llmsMachine struct{ Name, Base string }

type llmsView struct {
	Base, Key       string
	NeedsKey        bool
	Hidden          bool // the models are not for this caller
	Running, Others []connectModel
	Kinds           []connectKind
	Machines        []llmsMachine
	Auto            string // the Auto address, when it is on
	Lender          string // who answers for models that are not here
	One             *connectDTO
}

var connectFuncs = template.FuncMap{
	// A JSON string: also a valid double-quoted string in YAML and TOML.
	"q": func(v string) string {
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		_ = e.Encode(v)
		return strings.TrimSpace(b.String())
	},
	"sh":  func(v string) string { return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'" },
	"ps":  func(v string) string { return "'" + strings.ReplaceAll(v, "'", "''") + "'" },
	"num": grouped,
	"about": func(of interface{ facts() connectModel }) string {
		m := of.facts()
		parts := []string{m.Kind.Label}
		if m.Ctx > 0 {
			parts = append(parts, grouped(m.Ctx)+" tokens of context")
		}
		if m.Slots > 1 {
			parts = append(parts, strconv.Itoa(m.Slots)+" conversations at once")
		}
		if m.Kind.ID == "chat" && m.Images {
			parts = append(parts, "reads images")
		}
		if m.Tools {
			parts = append(parts, "calls tools")
		}
		if len(m.Effort) > 0 {
			parts = append(parts, "reasoning_effort "+strings.Join(m.Effort, "/"))
		}
		if m.running() && m.State != string(process.StateReady) {
			parts = append(parts, m.State)
		}
		return strings.Join(parts, ", ")
	},
}

// grouped writes 524288 as 524,288.
func grouped(n int) string {
	t := strconv.Itoa(n)
	for i := len(t) - 3; i > 0; i -= 3 {
		t = t[:i] + "," + t[i:]
	}
	return t
}
