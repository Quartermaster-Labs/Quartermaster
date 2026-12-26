package server

import (
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/quartermaster-labs/quartermaster/internal/shared"
)

// Requests made by other websites (fork).
//
// The admin surface trusts an ADDRESS: whoever connects from this machine is the
// operator. A browser on this machine breaks that rule, because any page it has
// open can make it send a request to localhost, and that request arrives from
// loopback like the operator's own. Two checks close it:
//
//   - createSiteGuardMiddleware refuses a request a browser marks as coming from
//     another site. Every path is guarded unless openToSites names it, so a new
//     route is covered without its author thinking about this file.
//   - trustedAdminHost (used by adminRefusal) refuses loopback trust under a
//     public host name. A page on evil.example can re-point its own name at
//     127.0.0.1, after which the browser calls it same-origin.
//
// Neither touches a client that is not a browser: curl, SDKs and agents send no
// Sec-Fetch-Site and no Origin.

// sitePrefixes are the subtrees any website may call: the inference API, which is
// CORS-enabled on purpose (web apps use it, API keys gate it), and the UI bundle,
// which is static files that other pages may link to or frame.
var sitePrefixes = []string{"/v1/", "/v/", "/sdapi/", "/sdcpp/", "/ui/"}

// siteExact holds the open paths outside those prefixes, including the model
// routes that have no version prefix (/completion, /rerank, ...).
var siteExact = func() map[string]bool {
	m := map[string]bool{"/": true, "/ui": true, "/health": true, "/wol-health": true, "/favicon.ico": true}
	for _, list := range [][]string{modelPostJSONRoutes, modelPostFormRoutes, modelPostRawRoutes, modelGetRoutes, modelDeleteRoutes} {
		for _, p := range list {
			m[p] = true
		}
	}
	return m
}()

func openToSites(path string) bool {
	if siteExact[path] {
		return true
	}
	// Another machine's model API (machines.go) is as open as the one here.
	if rest, ok := strings.CutPrefix(path, "/m/"); ok {
		_, rest, _ = strings.Cut(rest, "/")
		return inferencePath("/" + rest)
	}
	for _, p := range sitePrefixes {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// fromOtherSite reports whether a browser sent r on behalf of a page that is not
// this server's own. "same-site" counts as another site: a different port on
// localhost is a different program.
//
// Navigations are not excused. Several GET routes act (/unload, /upstream loads
// a model), and a page can navigate a window as easily as it can fetch.
func fromOtherSite(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return false
	case "":
		// No fetch metadata: not a browser, or a browser on a plain-http address
		// that is not localhost. Those still send Origin with every request that
		// can carry a body.
		origin := r.Header.Get("Origin")
		if origin == "" {
			return false
		}
		u, err := url.Parse(origin)
		return err != nil || !strings.EqualFold(u.Host, r.Host)
	default:
		return true
	}
}

// createSiteGuardMiddleware refuses other websites everywhere openToSites does
// not let them in.
func (s *Server) createSiteGuardMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !openToSites(r.URL.Path) && fromOtherSite(r) {
				s.proxylog.Warnf("denied %s %s from %s: sent by another website (origin %q)",
					r.Method, r.URL.Path, r.RemoteAddr, r.Header.Get("Origin"))
				shared.SendResponse(w, r, http.StatusForbidden, "forbidden: this request was sent by another website")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// privateSuffixes are names that public DNS cannot point at this machine: they
// only resolve on a private network, or (ts.net) are issued by Tailscale.
var privateSuffixes = []string{".localhost", ".local", ".localdomain", ".lan", ".home", ".internal", ".home.arpa", ".ts.net"}

// trustedAdminHost reports whether the address the browser used can belong to
// this machine rather than to a website that re-pointed its own name here.
// An IP and a name without a dot cannot be claimed by one; anything else has to
// be a private suffix or listed in -admin-host.
func trustedAdminHost(hostport string, extra []string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if host == "" || !strings.Contains(host, ".") || net.ParseIP(host) != nil {
		return true
	}
	for _, s := range privateSuffixes {
		if strings.HasSuffix(host, s) {
			return true
		}
	}
	for _, e := range extra {
		if host == e {
			return true
		}
	}
	return false
}

// ParseAdminHosts splits a comma-separated list of host names. Names only: a
// port or a scheme would never match, so both are refused instead of ignored.
func ParseAdminHosts(list string) ([]string, error) {
	var out []string
	for _, part := range strings.Split(list, ",") {
		h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(part), "."))
		if h == "" {
			continue
		}
		if strings.ContainsAny(h, ":/ *") {
			return nil, &net.ParseError{Type: "host name", Text: h}
		}
		out = append(out, h)
	}
	return out, nil
}
