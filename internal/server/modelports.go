package server

import (
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
)

// overridePortErr says why a port typed for a model, or for one of its variants,
// cannot be opened. A port that fails to bind after the save would only be a line
// in the log, and the model would look published when it is not.
func (s *Server) overridePortErr(body overrideDTO) string {
	ports := []int{body.ListenPort}
	for _, v := range body.Variants {
		ports = append(ports, v.ListenPort)
	}
	for _, p := range ports {
		if p == 0 {
			continue
		}
		if msg := s.modelPortErr(p); msg != "" {
			return msg
		}
	}
	return ""
}

func (s *Server) modelPortErr(port int) string {
	if port < 1 || port > 65535 {
		return fmt.Sprintf("%d is not a port number: use 1 to 65535.", port)
	}
	cfg := s.config()
	if slices.Contains(cfg.ModelPorts(), port) {
		return "" // open already, and models may share one
	}
	for _, addr := range []string{s.runningApp.Listen, s.runningApp.PlaygroundListen} {
		if _, p, err := net.SplitHostPort(addr); err == nil && p == strconv.Itoa(port) {
			return fmt.Sprintf("Port %d is Quartermaster's own address.", port)
		}
	}
	for id, mc := range cfg.Models {
		if u, err := url.Parse(mc.Proxy); err == nil && u.Port() == strconv.Itoa(port) {
			return fmt.Sprintf("Port %d is the one Quartermaster starts %s on. Pick one outside that range.", port, id)
		}
	}
	host, _, _ := net.SplitHostPort(s.runningApp.Listen)
	ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return fmt.Sprintf("Port %d cannot be opened, another program may be using it: %v", port, err)
	}
	ln.Close()
	return ""
}
