package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestModelPorts_FollowConfig(t *testing.T) {
	var ports []int
	for range 2 {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		ports = append(ports, ln.Addr().(*net.TCPAddr).Port)
		ln.Close()
	}
	m := newModelPorts([]string{"127.0.0.1:1250", "127.0.0.1:1260"})
	m.newServer = func(key string) *http.Server {
		return &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, key) })}
	}
	m.serve = func(hs *http.Server, ln net.Listener) error { return hs.Serve(ln) }
	warned := 0
	m.info, m.warn = t.Logf, func(f string, a ...any) { warned++; t.Logf(f, a...) }
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	answers := func(port int) string {
		res, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/", port))
		if err != nil {
			return ""
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}

	m.openWanted([]int{ports[0], 1250})
	if warned != 1 {
		t.Errorf("a main address asked for as a model port: %d warnings, want 1", warned)
	}
	if got, want := answers(ports[0]), fmt.Sprintf(":%d", ports[0]); got != want {
		t.Fatalf("port %d answered %q, want its key %q", ports[0], got, want)
	}
	m.closeUnused(ports[1:])
	m.openWanted(ports[1:])
	if got := answers(ports[0]); got != "" {
		t.Errorf("dropped port still answers %q", got)
	}
	if answers(ports[1]) == "" {
		t.Error("new port does not answer")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m.shutdown(ctx)
	if answers(ports[1]) != "" {
		t.Error("port still answers after shutdown")
	}
}
