package server

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/link"
	"github.com/quartermaster-labs/quartermaster/internal/router"
	"github.com/quartermaster-labs/quartermaster/internal/router/scheduler"
	"github.com/quartermaster-labs/quartermaster/internal/shared"
)

// Auto: one address, /m/auto/v1, whose requests go to whichever of the user's
// machines can answer first. Off until it is turned on, because the point of the
// other addresses is that one knows where a request runs.
//
// Every machine keeps its own scheduler and nobody else's. Auto only asks each
// one what a request would meet there (scheduler.Outlook), at the moment there is
// one, and forwards it like any other. Being wrong costs a wait, never a clash.
//
// Three rules on top of "who is free":
//   - A conversation stays where it is. Its cache is on that machine, and reading
//     a long one again takes longer than most waits. It moves only when that
//     machine is busy and another could answer at once, or it is gone.
//   - A machine that refuses or fails is followed by the next one, as long as
//     nothing of an answer has gone out.
//   - One hop, as everywhere on the link.

const (
	autoSlug = "auto"

	// The two things paired machines ask each other beside the model API. They sit
	// outside /v1 because they are no part of what an app may use.
	linkOutlookPath = "/link/outlook"
	linkModelsPath  = "/link/models"

	outlookTimeout = 1500 * time.Millisecond
	// secondLook is how long a busy machine gets before its conversation is moved:
	// a client that cancels and asks again finds its old request still winding up.
	secondLook = time.Second
	// maxHeldError is how much of a refusal is kept while another machine is tried.
	maxHeldError = 1 << 20
	maxKept      = 4096

	// answeredBy names the machine that did the work.
	answeredBy    = "X-QM-Machine"
	thisMachineID = "this"
)

// modelOutlook is scheduler.Outlook as one machine tells it to another.
type modelOutlook struct {
	Ready   bool `json:"ready,omitempty"`
	Loading bool `json:"loading,omitempty"`
	Busy    int  `json:"busy,omitempty"`
	Waiting int  `json:"waiting,omitempty"`
	Slots   int  `json:"slots,omitempty"`
	Evicts  int  `json:"evicts,omitempty"`
	Blocked bool `json:"blocked,omitempty"`
	// Failed: it did not load the last time.
	Failed bool `json:"failed,omitempty"`
}

func (o modelOutlook) ahead() int { return o.Busy + o.Waiting }
func (o modelOutlook) free() bool { return o.ahead() < max(o.Slots, 1) }

// rank orders machines by how soon they would start on a request, best first.
func (o modelOutlook) rank() int {
	switch {
	case o.Failed:
		return 6
	case o.Blocked:
		return 5
	case !o.free():
		return 4
	case o.Ready:
		return 0
	case o.Loading:
		return 1
	case o.Evicts == 0:
		return 2
	}
	return 3 // has to make room first
}

// waits: the request would stand in a queue there.
func (o modelOutlook) waits() bool { return o.rank() >= 4 }

// outlook is what a request for a model would meet on this machine. False when it
// does not have the model.
func (s *Server) outlook(model string) (modelOutlook, bool) {
	cfg := s.config()
	id, ok := cfg.RealModelName(model)
	if !ok {
		id = model
	}
	if !s.local.Handles(id) {
		// A peer's: how busy that is cannot be seen from here.
		return modelOutlook{}, s.peer.Handles(id)
	}
	o, ok := s.local.Outlook(id)
	if !ok {
		return modelOutlook{}, false
	}
	_, failed := s.local.LastFailure(id)
	return outlookOf(o, failed && !o.Ready), true
}

func outlookOf(o scheduler.Outlook, failed bool) modelOutlook {
	return modelOutlook{Ready: o.Ready, Loading: o.Loading, Busy: o.Busy, Waiting: o.Waiting, Slots: o.Slots, Evicts: len(o.Evicts), Blocked: o.Blocked, Failed: failed}
}

func (s *Server) serveLinkOutlook(w http.ResponseWriter, r *http.Request) {
	o, ok := s.outlook(r.URL.Query().Get("model"))
	if !ok {
		http.Error(w, "no such model", http.StatusNotFound)
		return
	}
	writeJSON(w, o)
}

// askLink gets one of the link's own documents from a paired machine.
func (s *Server) askLink(ctx context.Context, id, path string, out any) error {
	rt, _, err := s.machines.Transport(id)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+link.Host+path, nil)
	if err != nil {
		return err
	}
	res, err := rt.RoundTrip(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4<<10))
		return errors.New(res.Status)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(out)
}

// usable: requests can be sent there now.
func usable(st link.State) bool {
	return st.Online && st.Reachable && st.Status.Access != link.AccessNone && st.Status.Access != ""
}

// autoMachine is one machine that has the model. id "" is this one.
type autoMachine struct {
	id, slug string
	latency  time.Duration
	outlook  modelOutlook
}

// autoRouter remembers which machine has which conversation, and what Auto itself
// has given each machine: a request sent a moment ago is not in the answer to a
// question asked at the same time.
type autoRouter struct {
	mu   sync.Mutex
	kept map[string]keptConv
	sent map[string]int // machine id + "\x00" + model
	ctx  map[string]int // context size by far model, as last told
}

type keptConv struct {
	machine string
	at      time.Time
}

func (a *autoRouter) machineOf(conv string) (string, bool) {
	if conv == "" {
		return "", false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	k, ok := a.kept[conv]
	return k.machine, ok
}

func (a *autoRouter) keep(conv, machine string) {
	if conv == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.kept == nil {
		a.kept = map[string]keptConv{}
	}
	if _, known := a.kept[conv]; !known && len(a.kept) >= maxKept {
		oldest := ""
		for c, k := range a.kept {
			if oldest == "" || k.at.Before(a.kept[oldest].at) {
				oldest = c
			}
		}
		delete(a.kept, oldest)
	}
	a.kept[conv] = keptConv{machine, time.Now()}
}

// take picks the machine that would start soonest and counts the request there.
// Choosing and counting are one step, so two requests at once do not both take the
// last free place.
func (a *autoRouter) take(model string, from []autoMachine) (autoMachine, func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sent == nil {
		a.sent = map[string]int{}
	}
	from = slices.Clone(from)
	for i := range from {
		o := &from[i].outlook
		if mine := a.sent[from[i].id+"\x00"+model]; mine > o.ahead() {
			o.Busy, o.Waiting = mine, 0
		}
	}
	slices.SortStableFunc(from, func(x, y autoMachine) int {
		return cmp.Or(
			cmp.Compare(x.outlook.rank(), y.outlook.rank()),
			// How far down the queue, in rounds of what the machine does at once.
			cmp.Compare(x.outlook.ahead()/max(x.outlook.Slots, 1), y.outlook.ahead()/max(y.outlook.Slots, 1)),
			cmp.Compare(btoi(x.id != ""), btoi(y.id != "")),
			cmp.Compare(x.latency, y.latency),
		)
	})
	key := from[0].id + "\x00" + model
	a.sent[key]++
	return from[0], func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.sent[key]--; a.sent[key] <= 0 {
			delete(a.sent, key)
		}
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// autoAsk returns the machines that have the model, asked just now, without those
// in skip. only, when set, limits it to that one.
func (s *Server) autoAsk(ctx context.Context, model string, skip map[string]bool, only *string) []autoMachine {
	wanted := func(id string) bool { return !skip[id] && (only == nil || *only == id) }
	var out []autoMachine
	if wanted("") {
		if o, ok := s.outlook(model); ok {
			out = append(out, autoMachine{slug: thisMachineID, outlook: o})
		}
	}
	ctx, cancel := context.WithTimeout(ctx, outlookTimeout)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	states := s.machines.Machines()
	for i, slug := range machineSlugs(states) {
		st := states[i]
		if st.NoAuto || !usable(st) || !wanted(st.ID()) {
			continue
		}
		wg.Go(func() {
			m := autoMachine{id: st.ID(), slug: slug, latency: st.Latency}
			if s.askLink(ctx, m.id, linkOutlookPath+"?model="+url.QueryEscape(model), &m.outlook) != nil {
				return // it does not have the model, or does not answer
			}
			mu.Lock()
			defer mu.Unlock()
			out = append(out, m)
		})
	}
	wg.Wait()
	return out
}

// autoCandidates is who may take the next attempt: one machine where the choice
// is clear, all of them otherwise.
func (s *Server) autoCandidates(ctx context.Context, model, conv string, tried map[string]bool) []autoMachine {
	home, has := s.auto.machineOf(conv)
	if !has || tried[home] {
		// Nobody is ahead of this machine when it can start at once.
		here := ""
		if m := s.autoAsk(ctx, model, tried, &here); len(m) == 1 && m[0].outlook.rank() == 0 {
			return m
		}
		return s.autoAsk(ctx, model, tried, nil)
	}
	kept := s.autoAsk(ctx, model, tried, &home)
	if len(kept) == 1 && kept[0].outlook.waits() {
		select {
		case <-time.After(secondLook):
		case <-ctx.Done():
			return nil
		}
		kept = s.autoAsk(ctx, model, tried, &home)
	}
	if len(kept) == 1 && !kept[0].outlook.waits() {
		return kept
	}
	all := s.autoAsk(ctx, model, tried, nil)
	if len(kept) == 1 && !kept[0].outlook.Failed && !slices.ContainsFunc(all, func(m autoMachine) bool { return m.outlook.rank() == 0 }) {
		return kept
	}
	return all
}

// autoPaths are the requests Auto takes: they name a model and are finished when
// they are answered. Video jobs and stored voices are not on it, what they leave
// behind is on one machine only.
var autoPaths = func() map[string]bool {
	m := map[string]bool{}
	for _, p := range slices.Concat(modelPostJSONRoutes, modelPostFormRoutes) {
		m[p] = p != "/v1/audio/voices"
	}
	return m
}()

func (s *Server) handleAuto(w http.ResponseWriter, r *http.Request, path string) {
	if from, ok := linkedFrom(r); ok {
		shared.SendResponse(w, r, http.StatusForbidden, "forbidden: "+from.Name+" can use this machine, not the ones connected to it")
		return
	}
	if !s.machines.Auto() {
		shared.SendResponse(w, r, http.StatusNotFound, "Auto is off. Turn it on on the Machines page of the dashboard, or use the address of one machine: /v1 is this one, /m/<name>/v1 a connected one")
		return
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		switch path {
		case "/v1/models":
			s.handleAutoModels(w, r)
			return
		case "/health", "/llms.txt":
			s.serveHere(w, r, path, nil)
			return
		}
	}
	if r.Method != http.MethodPost || !autoPaths[path] {
		shared.SendResponse(w, r, http.StatusNotFound, "Auto does not take this request, because its result stays on one machine or it names no model. Use the address of a machine: /v1 is this one, /m/<name>/v1 a connected one")
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		shared.SendResponse(w, r, http.StatusBadRequest, "reading the request: "+err.Error())
		return
	}
	probe := r.Clone(r.Context())
	probe.Body = io.NopCloser(bytes.NewReader(body))
	data, err := shared.FetchContext(probe, s.config())
	if err != nil {
		shared.SendResponse(w, r, http.StatusBadRequest, "the request names no model")
		return
	}
	model := data.Model
	conv := ""
	probe.Body = io.NopCloser(bytes.NewReader(body))
	if key, _, ok := sessionAnchor(probe); ok {
		conv = key + "\x00" + model
	}

	tried := map[string]bool{}
	var refusal *triedWriter
	for {
		from := s.autoCandidates(r.Context(), model, conv, tried)
		if r.Context().Err() != nil {
			return
		}
		if len(from) == 0 {
			break
		}
		m, done := s.auto.take(model, from)
		tried[m.id] = true
		tw := &triedWriter{to: w, by: m.slug, header: http.Header{}}
		func() {
			defer done()
			if m.id == "" {
				s.serveHere(tw, r, path, body)
			} else {
				s.serveThere(tw, r, path, body, m.id)
			}
		}()
		if !tw.failed() {
			tw.release()
			s.auto.keep(conv, m.id)
			s.proxylog.Debugf("auto: %s answered by %s", model, m.slug)
			return
		}
		if r.Context().Err() != nil {
			return
		}
		s.proxylog.Warnf("auto: %s on %s: status %d, trying another machine", model, m.slug, tw.status)
		refusal = tw
	}
	if refusal != nil {
		refusal.release()
		return
	}
	shared.SendResponse(w, r, http.StatusNotFound, "none of the machines Auto can reach has a model called "+model+". GET /m/auto/v1/models lists what they have")
}

func autoRequest(r *http.Request, path string, body []byte) *http.Request {
	out := r.Clone(r.Context())
	out.URL.Path, out.URL.RawPath = path, ""
	out.RequestURI = out.URL.RequestURI()
	if body != nil {
		out.Body, out.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
		out.TransferEncoding = nil
		// A failed load has to arrive as a failure, not behind a first line of 200.
		out.Header.Set(router.NoLoadingStateHeader, "1")
	}
	return out
}

func (s *Server) serveHere(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	(*s.handler.Load()).ServeHTTP(w, autoRequest(r, path, body))
}

func (s *Server) serveThere(w http.ResponseWriter, r *http.Request, path string, body []byte, id string) {
	s.forwardTo(w, autoRequest(r, path, body), id, "")
}

// triedWriter passes an answer on and holds a refusal back, so the request can be
// taken to another machine as if this one had not been asked.
type triedWriter struct {
	to     http.ResponseWriter
	by     string
	header http.Header
	status int
	sent   bool // the header is out: from here on everything is passed on
	held   bytes.Buffer
}

func (t *triedWriter) Header() http.Header { return t.header }

func (t *triedWriter) WriteHeader(status int) {
	if status < 200 || t.status != 0 {
		return
	}
	t.status = status
	if status < 400 {
		t.send()
	}
}

func (t *triedWriter) Write(p []byte) (int, error) {
	t.WriteHeader(http.StatusOK)
	if !t.sent && t.held.Len()+len(p) <= maxHeldError {
		return t.held.Write(p)
	}
	t.release()
	return t.to.Write(p)
}

func (t *triedWriter) Flush() {
	if t.status == 0 {
		t.WriteHeader(http.StatusOK)
	}
	if t.sent {
		_ = http.NewResponseController(t.to).Flush()
	}
}

func (t *triedWriter) send() {
	if !t.sent {
		t.sent = true
		maps.Copy(t.to.Header(), t.header)
		t.to.Header().Set(answeredBy, t.by)
		t.to.Header().Set("X-Content-Type-Options", "nosniff")
		t.to.WriteHeader(t.status)
	}
}

// release sends what was held back.
func (t *triedWriter) release() {
	if t.status == 0 || t.sent {
		return
	}
	t.send()
	_, _ = t.held.WriteTo(t.to)
}

// failed: another machine may do better. A request that is wrong in itself is
// wrong everywhere, except one that is too long for this machine's context.
func (t *triedWriter) failed() bool {
	if t.sent {
		return false
	}
	switch t.status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusTooManyRequests:
		return true
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge:
		return bytes.Contains(t.held.Bytes(), []byte("exceed_context_size"))
	}
	return t.status >= 500
}

// handleAutoModels lists what the machines Auto can reach have between them.
func (s *Server) handleAutoModels(w http.ResponseWriter, r *http.Request) {
	type list struct {
		Data []json.RawMessage `json:"data"`
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*outlookTimeout)
	defer cancel()
	here := &bufferedAnswer{header: http.Header{}}
	s.serveHere(here, r, "/v1/models", nil)
	var states []link.State
	for _, st := range s.machines.Machines() {
		if !st.NoAuto && usable(st) {
			states = append(states, st)
		}
	}
	lists := make([]list, len(states)+1)
	_ = json.Unmarshal(here.body.Bytes(), &lists[0])
	var wg sync.WaitGroup
	for i, st := range states {
		wg.Go(func() { _ = s.askLink(ctx, st.ID(), "/v1/models", &lists[i+1]) })
	}
	wg.Wait()

	models := map[string]json.RawMessage{}
	for _, l := range lists {
		for _, m := range l.Data {
			var id struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(m, &id) == nil && models[id.ID] == nil {
				models[id.ID] = m
			}
		}
	}
	data := make([]json.RawMessage, 0, len(models))
	for _, id := range slices.Sorted(maps.Keys(models)) {
		data = append(data, models[id])
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		w.Header().Set("Access-Control-Allow-Origin", origin)
	}
	writeJSON(w, map[string]any{"object": "list", "data": data})
}

type bufferedAnswer struct {
	header http.Header
	body   bytes.Buffer
}

func (b *bufferedAnswer) Header() http.Header         { return b.header }
func (b *bufferedAnswer) WriteHeader(int)             {}
func (b *bufferedAnswer) Write(p []byte) (int, error) { return b.body.Write(p) }

// PUT /api/machines/auto {on}
func (s *Server) handleMachineAuto(w http.ResponseWriter, r *http.Request) {
	if !s.requireMachines(w, r) {
		return
	}
	var in struct {
		On *bool `json:"on"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.On == nil {
		shared.SendResponse(w, r, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := s.machines.SetAuto(*in.On); err != nil {
		s.machineError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sharedModels is this machine's catalog as a paired one sees it: without the
// paths and command lines that only its own dashboard has a use for.
func (s *Server) sharedModels() []apiModel {
	models := s.modelStatus()
	hideFailures(models)
	for i := range models {
		m := &models[i]
		m.RunningCmd, m.Listeners = "", nil
		if m.Family != "" { // a path; it only has to tell families apart
			sum := sha256.Sum256([]byte(m.Family))
			m.Family = hex.EncodeToString(sum[:8])
		}
	}
	return models
}

type linkModels struct {
	Models []apiModel `json:"models"`
	// Metrics are of its running models: the playground shows how full the context
	// is, and folds a long chat before it no longer fits.
	Metrics []BackendMetrics `json:"metrics,omitempty"`
}

type machineModelsDTO struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Auto bool   `json:"auto"` // Auto may choose it
	// Online: its models can be used now, and are listed.
	Online bool `json:"online"`
	linkModels
}

// GET /api/machine-models: what the connected machines have, for the picker of
// the playground. One that cannot be used now is there by name only.
func (s *Server) handleMachineModels(w http.ResponseWriter, r *http.Request) {
	out := struct {
		Auto     bool               `json:"auto"`
		Machines []machineModelsDTO `json:"machines"`
	}{Machines: []machineModelsDTO{}}
	if _, linked := linkedFrom(r); s.machines == nil || linked {
		writeJSON(w, out)
		return
	}
	out.Auto = s.machines.Auto()
	ctx, cancel := context.WithTimeout(r.Context(), 2*outlookTimeout)
	defer cancel()
	states := s.machines.Machines()
	out.Machines = make([]machineModelsDTO, len(states))
	var wg sync.WaitGroup
	for i, st := range states {
		m := &out.Machines[i]
		m.ID, m.Name, m.Auto, m.Models = st.ID(), st.Name, !st.NoAuto, []apiModel{}
		if usable(st) {
			wg.Go(func() { m.Online = s.askLink(ctx, m.ID, linkModelsPath, &m.linkModels) == nil })
		}
	}
	wg.Wait()
	s.auto.learn(out.Machines)
	writeJSON(w, out)
}

// learn keeps the context sizes of what the playground can pick.
func (a *autoRouter) learn(machines []machineModelsDTO) {
	ctx := map[string]int{}
	for _, m := range machines {
		for _, x := range m.Models {
			ctx["@"+m.ID+"/"+x.Id] = x.Ctx
			// A conversation under Auto may land on the smallest.
			if auto := "@" + autoSlug + "/" + x.Id; m.Auto && (ctx[auto] == 0 || x.Ctx < ctx[auto]) {
				ctx[auto] = x.Ctx
			}
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ctx = ctx
}

// farCtx is conversationCtx for a model of another machine, 0 when unknown.
func (s *Server) farCtx(name string) int {
	s.auto.mu.Lock()
	ctx := s.auto.ctx[name]
	s.auto.mu.Unlock()
	if model, ok := strings.CutPrefix(name, "@"+autoSlug+"/"); ok {
		if here := s.conversationCtx(model); here > 0 && (ctx == 0 || here < ctx) {
			return here
		}
	}
	return ctx
}

// machineName is what the user calls the machine with this address here.
func (s *Server) machineName(slug string) string {
	if s.machines == nil {
		return ""
	}
	if slug == thisMachineID {
		return s.machines.Name()
	}
	states := s.machines.Machines()
	if i := slices.Index(machineSlugs(states), slug); i >= 0 {
		return states[i].Name
	}
	return ""
}

// selfTarget says where a loopback request for the playground goes: "" for a model
// of this machine, the other machine's address and the model's own name for a far
// one. body is copied before it is changed, its caller sends it again.
func selfTarget(body map[string]any) (string, map[string]any) {
	name, _ := body["model"].(string)
	prefix, model := farModel(name)
	if prefix == "" {
		return "", body
	}
	body = maps.Clone(body)
	body["model"] = model
	return prefix, body
}

// farModel splits the name the playground gives a model of another machine,
// "@<machine>/<model>", into that machine's address here and the model's own name.
// The prefix is "" for a model of this machine.
func farModel(name string) (prefix, model string) {
	if rest, ok := strings.CutPrefix(name, "@"); ok {
		if machine, model, ok := strings.Cut(rest, "/"); ok && machine != "" && model != "" {
			return "/m/" + url.PathEscape(machine), model
		}
	}
	return "", name
}
