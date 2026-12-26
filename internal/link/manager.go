package link

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	statusPath = "/link/status"
	// How often a paired machine is asked how it is. Asking also tells it how
	// this one is, which is how a machine that cannot be reached still shows up.
	pollEvery   = 5 * time.Second
	pollOffline = 15 * time.Second
	pollTimeout = 8 * time.Second
	// heardFor is how long one word from a machine counts as being there.
	heardFor = 40 * time.Second
)

// ErrUnknownMachine is returned for an id that is not paired.
var ErrUnknownMachine = errors.New("no such machine")

// Options configures a Manager.
type Options struct {
	// Dir holds this machine's key and the list of paired ones.
	Dir string
	// Port pins the link port. 0 uses DefaultPort, or the next free one.
	Port    int
	Version string
	// Serve answers a request from a paired machine that has some access here.
	Serve func(m Machine, w http.ResponseWriter, r *http.Request)
	// Info is what a machine with access is told beside the basics: what is
	// loaded, how full the memory is.
	Info        func() any
	Infof, Warn func(format string, args ...any)

	// Host is the address to listen on, "" for all. Tests stay on loopback, where
	// a firewall has nothing to ask about.
	Host string
}

// Status is what two paired machines tell each other.
type Status struct {
	Proto   int    `json:"proto"`
	Name    string `json:"name"`
	Version string `json:"version"`
	OS      string `json:"os"`
	// Access is what the one being told may do on the one telling.
	Access    Access          `json:"access"`
	Addresses []string        `json:"addresses,omitempty"`
	Info      json.RawMessage `json:"info,omitempty"`
}

// State is a paired machine and how it is right now.
type State struct {
	Machine
	Online bool
	// Reachable: this machine can connect to it, rather than only the other way
	// round. Requests need it.
	Reachable bool
	// Removed: it answers, and no longer knows this machine.
	Removed  bool
	Error    string
	Latency  time.Duration
	LastSeen time.Time
	Status   Status
}

type peer struct {
	transport *http.Transport
	poke      chan struct{}
	stop      context.CancelFunc
	// under Manager.mu
	state State
	heard time.Time
	// live cancels the requests this machine is making here.
	live map[*context.CancelFunc]struct{}
}

// Manager owns the paired machines and the link port.
type Manager struct {
	opt   Options
	cert  tls.Certificate
	key   string
	store *store

	// listenMu serializes opening and closing the port.
	listenMu sync.Mutex

	mu        sync.Mutex
	offer     *offer
	peers     map[string]*peer
	server    *http.Server
	port      int
	listenErr error
	closed    bool

	// pairing holds a place for everyone trying a code right now.
	pairing chan struct{}
}

// New loads this machine's key and its paired machines, and starts talking to
// them.
func New(opt Options) (*Manager, error) {
	if opt.Infof == nil {
		opt.Infof = func(string, ...any) {}
	}
	if opt.Warn == nil {
		opt.Warn = func(string, ...any) {}
	}
	cert, key, err := loadIdentity(opt.Dir)
	if err != nil {
		return nil, err
	}
	st, err := openStore(opt.Dir)
	if err != nil {
		return nil, err
	}
	m := &Manager{opt: opt, cert: cert, key: key, store: st, peers: map[string]*peer{}, pairing: make(chan struct{}, maxPairing)}
	for _, mc := range st.snapshot().Machines {
		m.startPeer(mc.Key)
	}
	if err := m.syncListener(); err != nil {
		m.warnf("machines: %v", err)
	}
	return m, nil
}

func (m *Manager) warnf(format string, args ...any) { m.opt.Warn(format, args...) }

// ID is this machine's own.
func (m *Manager) ID() string { return shortID(m.key) }

// Name is what this machine calls itself.
func (m *Manager) Name() string {
	h, _ := os.Hostname()
	if h = cleanName(h); h == "" {
		h = "machine"
	}
	return h
}

// Addresses is where others can reach this machine's link port.
func (m *Manager) Addresses() []string {
	return LocalAddresses(m.Port())
}

// Port is the link port: the open one, or the one it would open.
func (m *Manager) Port() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.port != 0 {
		return m.port
	}
	return m.wantedPort()
}

func (m *Manager) wantedPort() int {
	if m.opt.Port != 0 {
		return m.opt.Port
	}
	if p := m.store.snapshot().Port; p != 0 {
		return p
	}
	return DefaultPort
}

// Listening reports whether the port is open, and why not when it should be.
func (m *Manager) Listening() (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.server != nil, m.listenErr
}

// syncListener opens the port while someone may come in and closes it otherwise.
func (m *Manager) syncListener() error {
	m.listenMu.Lock()
	defer m.listenMu.Unlock()

	want := slices.ContainsFunc(m.store.snapshot().Machines, func(mc Machine) bool { return mc.Access != AccessNone })
	m.mu.Lock()
	want = (want || m.offer.open(time.Now())) && !m.closed
	srv := m.server
	port := m.wantedPort()
	m.mu.Unlock()

	switch {
	case want && srv == nil:
		return m.listen(port)
	case !want && srv != nil:
		srv.Close()
		m.mu.Lock()
		m.server, m.port = nil, 0
		m.mu.Unlock()
		m.opt.Infof("machines: link port closed, no machine may come in")
	}
	return nil
}

func (m *Manager) listen(port int) error {
	ln, err := net.Listen("tcp", net.JoinHostPort(m.opt.Host, strconv.Itoa(port)))
	// Any port will do: the addresses given to other machines carry it. Unless it
	// was asked for by number, as in a container that publishes just that one.
	for next := port + 1; err != nil && m.opt.Port == 0 && next <= port+10; next++ {
		ln, err = net.Listen("tcp", net.JoinHostPort(m.opt.Host, strconv.Itoa(next)))
	}
	if err != nil {
		err = fmt.Errorf("the link port %d could not be opened: %w", port, err)
		m.mu.Lock()
		m.listenErr = err
		m.mu.Unlock()
		return err
	}
	got := ln.Addr().(*net.TCPAddr).Port
	srv := &http.Server{
		Handler:           http.HandlerFunc(m.serveLink),
		ReadHeaderTimeout: 20 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
		// A port scan is not worth a line in the log.
		ErrorLog: log.New(io.Discard, "", 0),
		TLSConfig: &tls.Config{
			MinVersion:   tls.VersionTLS13,
			Certificates: []tls.Certificate{m.cert},
			// The handshake proves the caller holds the key it shows. serveLink
			// decides whether that key means anything here.
			ClientAuth: tls.RequireAnyClientCert,
		},
	}
	m.mu.Lock()
	m.server, m.port, m.listenErr = srv, got, nil
	m.mu.Unlock()
	if m.opt.Port == 0 && got != m.store.snapshot().Port {
		if err := m.store.update(func(d *storeData) error { d.Port = got; return nil }); err != nil {
			m.warnf("machines: the link port was not saved: %v", err)
		}
	}
	go func() { _ = srv.ServeTLS(ln, "", "") }()
	m.opt.Infof("machines: listening for paired machines on port %d", got)
	return nil
}

// serveLink is the front door: who is it, and may it come in.
func (m *Manager) serveLink(w http.ResponseWriter, r *http.Request) {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	key := keyOf(r.TLS.PeerCertificates[0])
	if r.URL.Path == pairPath || r.URL.Path == statusPath {
		// Both are a small message sent in one go.
		_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(pollTimeout))
	}
	if r.URL.Path == pairPath {
		select {
		case m.pairing <- struct{}{}:
			defer func() { <-m.pairing }()
			m.servePair(w, r, key)
		default:
			http.Error(w, "too many machines are trying codes", http.StatusServiceUnavailable)
		}
		return
	}
	mc, ok := m.store.byKey(key)
	if !ok {
		w.Header().Set(notPairedHeader, "1")
		w.Header().Set("Connection", "close")
		http.Error(w, "this machine is not paired", http.StatusForbidden)
		return
	}
	if r.URL.Path == statusPath {
		m.serveStatus(w, r, mc)
		return
	}
	if mc.Access == AccessNone || m.opt.Serve == nil {
		http.Error(w, m.Name()+" shares nothing with this machine", http.StatusForbidden)
		return
	}

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	if !m.track(key, &cancel) {
		http.Error(w, "this machine is not paired", http.StatusForbidden)
		return
	}
	defer m.untrack(key, &cancel)
	// Read again now that cut can find this request: its access may have been
	// taken away since the first look.
	if mc, ok = m.store.byKey(key); !ok || mc.Access == AccessNone {
		http.Error(w, "this machine is not paired", http.StatusForbidden)
		return
	}
	m.opt.Serve(mc, w, r.WithContext(ctx))
}

const notPairedHeader = "X-QM-Not-Paired"

func (m *Manager) track(key string, cancel *context.CancelFunc) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.peers[key]
	if p == nil {
		return false
	}
	p.live[cancel] = struct{}{}
	return true
}

func (m *Manager) untrack(key string, cancel *context.CancelFunc) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p := m.peers[key]; p != nil {
		delete(p.live, cancel)
	}
}

// cut ends what a machine is doing here.
func (m *Manager) cut(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p := m.peers[key]; p != nil {
		for cancel := range p.live {
			(*cancel)()
		}
	}
}

// status is what mc is told about this machine.
func (m *Manager) status(mc Machine) Status {
	st := Status{Proto: Proto, Name: m.Name(), Version: m.opt.Version, OS: runtime.GOOS, Access: mc.Access}
	if on, _ := m.Listening(); on {
		st.Addresses = m.Addresses()
	}
	if mc.Access != AccessNone && m.opt.Info != nil {
		st.Info, _ = json.Marshal(m.opt.Info())
	}
	return st
}

func (m *Manager) serveStatus(w http.ResponseWriter, r *http.Request, mc Machine) {
	var in Status
	if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, maxStatus)).Decode(&in) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	m.hear(mc.Key, in)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(m.status(mc))
}

const maxStatus = 1 << 20

// hear takes in what a machine said about itself.
func (m *Manager) hear(key string, st Status) {
	m.mu.Lock()
	if p := m.peers[key]; p != nil {
		p.heard = time.Now()
		p.state.Status = st
		p.state.Removed = false
	}
	m.mu.Unlock()
	mc, ok := m.store.byKey(key)
	if !ok || len(st.Addresses) == 0 {
		return
	}
	// The address in use stays first, then what it says now, then the old ones.
	var first []string
	if len(mc.Addresses) > 0 {
		first = mc.Addresses[:1]
	}
	m.setAddresses(mc, mergeAddresses(slices.Concat(first, st.Addresses), mc.Addresses))
}

func (m *Manager) workedAt(key, addr string) {
	if mc, ok := m.store.byKey(key); ok {
		m.setAddresses(mc, mergeAddresses([]string{addr}, mc.Addresses))
	}
}

func (m *Manager) setAddresses(mc Machine, addrs []string) {
	if slices.Equal(addrs, mc.Addresses) {
		return
	}
	err := m.store.update(func(d *storeData) error {
		if i := d.index(mc.Key); i >= 0 {
			d.Machines[i].Addresses = addrs
		}
		return nil
	})
	if err != nil {
		m.warnf("machines: the addresses of %s were not saved: %v", mc.Name, err)
	}
}

// startPeer begins asking a machine how it is.
func (m *Manager) startPeer(key string) {
	ctx, cancel := context.WithCancel(context.Background())
	p := &peer{
		transport: newTransport(func(ctx context.Context) (net.Conn, error) { return m.dialMachine(ctx, key) }),
		poke:      make(chan struct{}, 1),
		stop:      cancel,
		live:      map[*context.CancelFunc]struct{}{},
	}
	m.mu.Lock()
	_, known := m.store.byKey(key) // it may have been removed a moment ago
	if m.peers[key] != nil || m.closed || !known {
		m.mu.Unlock()
		cancel()
		m.Refresh()
		return
	}
	m.peers[key] = p
	m.mu.Unlock()
	go func() {
		for {
			wait := pollEvery
			if !m.poll(ctx, key, p) {
				wait = pollOffline
			}
			select {
			case <-ctx.Done():
				return
			case <-p.poke:
			case <-time.After(wait):
			}
		}
	}()
}

func (m *Manager) poll(ctx context.Context, key string, p *peer) bool {
	mc, ok := m.store.byKey(key)
	if !ok {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, pollTimeout)
	defer cancel()
	// Only an open connection tells how far away it is: opening one takes several
	// round trips.
	reused := false
	start := time.Now()
	st, removed, err := m.askStatus(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(i httptrace.GotConnInfo) { reused = i.Reused; start = time.Now() },
	}), p, mc)
	took := time.Since(start)

	m.mu.Lock()
	p.state.Reachable = err == nil
	p.state.Removed = removed
	if err != nil {
		p.state.Error = err.Error()
	} else {
		p.state.Error = ""
		if reused {
			p.state.Latency = took
		}
	}
	m.mu.Unlock()
	if err != nil {
		// Whatever is parked was opened on a network that may be gone.
		p.transport.CloseIdleConnections()
		return false
	}
	m.hear(key, st)
	return true
}

func (m *Manager) askStatus(ctx context.Context, p *peer, mc Machine) (st Status, removed bool, err error) {
	body, err := json.Marshal(m.status(mc))
	if err != nil {
		return st, false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+machineHost+statusPath, bytes.NewReader(body))
	if err != nil {
		return st, false, err
	}
	res, err := p.transport.RoundTrip(req)
	if err != nil {
		return st, false, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxStatus))
	if err != nil {
		return st, false, err
	}
	if res.StatusCode != http.StatusOK {
		return st, res.Header.Get(notPairedHeader) != "", errors.New(strings.TrimSpace(string(data)))
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return st, false, err
	}
	if !st.Access.Valid() {
		st.Access = AccessNone
	}
	return st, false, nil
}

// Refresh asks every machine now instead of at its next turn.
func (m *Manager) Refresh() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.peers {
		select {
		case p.poke <- struct{}{}:
		default:
		}
	}
}

func (m *Manager) remember(mc Machine) error {
	if err := m.store.update(func(d *storeData) error { d.remember(mc); return nil }); err != nil {
		return err
	}
	return m.met(mc.Key, mc.Name)
}

// met starts dealing with a machine that was just added to the store.
func (m *Manager) met(key, name string) error {
	m.startPeer(key)
	m.opt.Infof("machines: paired with %s", cleanName(name))
	return m.syncListener()
}

// Change renames a machine or changes what it may do here.
func (m *Manager) Change(id string, name *string, access *Access) error {
	if access != nil && !access.Valid() {
		return fmt.Errorf("unknown access %q", *access)
	}
	var key string
	var less bool
	err := m.store.update(func(d *storeData) error {
		i := d.index(id)
		if i < 0 {
			return ErrUnknownMachine
		}
		mc := &d.Machines[i]
		key = mc.Key
		if name != nil {
			clean := cleanName(*name)
			if clean == "" {
				return errors.New("a machine needs a name")
			}
			if d.freeName(clean, mc.Key) != clean {
				return fmt.Errorf("another machine is called %s", clean)
			}
			mc.Name = clean
		}
		if access != nil {
			less = *access != mc.Access && *access != AccessFull
			mc.Access = *access
		}
		return nil
	})
	if err != nil {
		return err
	}
	if less {
		m.cut(key)
	}
	m.Refresh()
	return m.syncListener()
}

// Auto reports whether the Auto address is on.
func (m *Manager) Auto() bool { return m.store.snapshot().Auto }

// SetAuto turns the Auto address on or off.
func (m *Manager) SetAuto(on bool) error {
	return m.store.update(func(d *storeData) error { d.Auto = on; return nil })
}

// Borrow is the machine that answers for models this one does not have, "" for none.
func (m *Manager) Borrow() string { return m.store.snapshot().Borrow }

// SetBorrow chooses it.
func (m *Manager) SetBorrow(id string) error {
	return m.store.update(func(d *storeData) error {
		if id != "" && d.index(id) < 0 {
			return ErrUnknownMachine
		}
		d.Borrow = id
		return nil
	})
}

// SetInAuto says whether Auto may choose a machine.
func (m *Manager) SetInAuto(id string, on bool) error {
	return m.store.update(func(d *storeData) error {
		i := d.index(id)
		if i < 0 {
			return ErrUnknownMachine
		}
		d.Machines[i].NoAuto = !on
		return nil
	})
}

// Remove forgets a machine. It is refused from this moment on; what it was doing
// here is ended.
func (m *Manager) Remove(id string) error {
	var key string
	err := m.store.update(func(d *storeData) error {
		i := d.index(id)
		if i < 0 {
			return ErrUnknownMachine
		}
		key = d.Machines[i].Key
		d.Machines = slices.Delete(d.Machines, i, i+1)
		if d.Borrow == id {
			d.Borrow = ""
		}
		return nil
	})
	if err != nil {
		return err
	}
	m.cut(key)
	m.mu.Lock()
	p := m.peers[key]
	delete(m.peers, key)
	// Its code must not let it straight back in.
	if m.offer != nil && m.offer.usedBy == key {
		m.offer = nil
	}
	m.mu.Unlock()
	if p != nil {
		p.stop()
		p.transport.CloseIdleConnections()
	}
	return m.syncListener()
}

// Machines lists the paired machines and how they are.
func (m *Manager) Machines() []State {
	list := m.store.snapshot().Machines
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]State, 0, len(list))
	for _, mc := range list {
		out = append(out, m.stateLocked(mc))
	}
	return out
}

func (m *Manager) stateLocked(mc Machine) State {
	st := State{Machine: mc}
	if p := m.peers[mc.Key]; p != nil {
		st = p.state
		st.Machine = mc
		st.LastSeen = p.heard
		st.Online = !st.Removed && (st.Reachable || time.Since(p.heard) < heardFor)
	}
	return st
}

// Offered is the code waiting to be used, if any.
func (m *Manager) Offered() (Offer, bool) { return m.currentOffer() }

// Transport reaches a paired machine. Requests go to URL(path).
func (m *Manager) Transport(id string) (http.RoundTripper, State, error) {
	d := m.store.snapshot()
	i := d.index(id)
	if i < 0 {
		return nil, State{}, ErrUnknownMachine
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.peers[d.Machines[i].Key]
	if p == nil {
		return nil, State{}, ErrUnknownMachine
	}
	return p.transport, m.stateLocked(d.Machines[i]), nil
}

// Host is the host part of every URL sent through a Transport.
const Host = machineHost

// Close shuts the port and stops asking.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	for _, p := range m.peers {
		p.stop()
	}
	m.mu.Unlock()
	_ = m.syncListener()
}
