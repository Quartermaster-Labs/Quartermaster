package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync"

	"github.com/quartermaster-labs/quartermaster/internal/config"
)

// modelPorts holds the extra addresses models ask for with listenPort. Unlike
// the main address they follow the config while the server runs: a port typed on
// a model's page opens on save.
//
// They are more doors into the ONE server, never servers of their own, so the
// scheduler still sees every request.
type modelPorts struct {
	// host is the main address's: a model is published as widely as the rest.
	host string
	// taken are the ports the main addresses already hold.
	taken []int
	// newServer builds the http.Server for one address key (config.ModelPortAddr).
	newServer func(key string) *http.Server
	serve     func(hs *http.Server, ln net.Listener) error
	info      func(format string, args ...any)
	warn      func(format string, args ...any)

	mu   sync.Mutex
	open map[int]*http.Server
}

// newModelPorts takes its host from the first main address.
func newModelPorts(mainAddrs []string) *modelPorts {
	m := &modelPorts{open: map[int]*http.Server{}}
	for i, addr := range mainAddrs {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			continue
		}
		if i == 0 {
			m.host = host
		}
		if p, err := strconv.Atoi(port); err == nil {
			m.taken = append(m.taken, p)
		}
	}
	return m
}

// closeUnused shuts the ports no model asks for any more. Called BEFORE the new
// config goes live: an address the config does not name is unrestricted
// (Server.ServeListener), so a dropped port must not outlive its entry.
// Running answers are cut with it.
func (m *modelPorts) closeUnused(want []int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for port, hs := range m.open {
		if !slices.Contains(want, port) {
			hs.Close()
			delete(m.open, port)
			m.info("closed port %d, no model uses it any more", port)
		}
	}
}

// openWanted binds the ports that are not open yet. One that cannot be bound is
// a warning: the model still answers on the main address.
func (m *modelPorts) openWanted(want []int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, port := range want {
		if m.open[port] != nil {
			continue
		}
		if slices.Contains(m.taken, port) {
			m.warn("listenPort %d is one of Quartermaster's own addresses, ignored", port)
			continue
		}
		ln, err := net.Listen("tcp", net.JoinHostPort(m.host, strconv.Itoa(port)))
		if err != nil {
			m.warn("listenPort %d could not be opened: %v", port, err)
			continue
		}
		hs := m.newServer(config.ModelPortAddr(port))
		m.open[port] = hs
		m.info("models with listenPort %d are listening on http://%s", port, ln.Addr())
		go func() {
			if err := m.serve(hs, ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				m.warn("port %d stopped: %v", port, err)
				m.mu.Lock()
				if m.open[port] == hs {
					delete(m.open, port)
				}
				m.mu.Unlock()
			}
		}()
	}
}

// shutdown drains every port, like the main addresses.
func (m *modelPorts) shutdown(ctx context.Context) {
	m.mu.Lock()
	servers := make([]*http.Server, 0, len(m.open))
	for port, hs := range m.open {
		servers = append(servers, hs)
		delete(m.open, port)
	}
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, hs := range servers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := hs.Shutdown(ctx); err != nil {
				m.warn("http server (%s) shutdown error: %v", hs.Addr, err)
			}
		}()
	}
	wg.Wait()
}
