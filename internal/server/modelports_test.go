package server

import (
	"net"
	"strings"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/config"
)

func TestServer_ModelPortErr(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	taken := busy.Addr().(*net.TCPAddr).Port
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	unused := free.Addr().(*net.TCPAddr).Port
	free.Close()

	s := &Server{runningApp: RunningApp{Listen: "127.0.0.1:1250", PlaygroundListen: ":1260"}}
	s.cfg.Store(&config.Config{Models: map[string]config.ModelConfig{
		"m":    {Proxy: "http://localhost:5800"},
		"open": {ListenPort: taken},
	}})
	for port, want := range map[int]string{
		70000: "not a port number", 1250: "own address", 1260: "own address", 5800: "starts m on",
		unused: "", taken: "", // held by our own listener for "open"
	} {
		got := s.modelPortErr(port)
		if (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("port %d: got %q, want %q", port, got, want)
		}
	}
	s.cfg.Store(&config.Config{})
	if got := s.overridePortErr(overrideDTO{Variants: []variantDTO{{ListenPort: taken}}}); !strings.Contains(got, "cannot be opened") {
		t.Errorf("a variant's port held by another program: got %q", got)
	}
	if got := s.overridePortErr(overrideDTO{}); got != "" {
		t.Errorf("no port set: got %q", got)
	}
}
