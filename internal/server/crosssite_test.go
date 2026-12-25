package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// siteReq is a request from a browser on this machine. site is Sec-Fetch-Site,
// "" for a client that sends none.
func siteReq(method, path, site, origin string) *http.Request {
	r := httptest.NewRequest(method, path, nil)
	r.Host = "localhost:1250"
	r.RemoteAddr = "127.0.0.1:5555"
	if site != "" {
		r.Header.Set("Sec-Fetch-Site", site)
	}
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	return r
}

func TestServer_SiteGuard(t *testing.T) {
	s := newTestServer(&stubRouter{}, &stubRouter{})
	s.SetAdminAccess(true, nil)
	code := func(r *http.Request) int {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w.Code
	}

	for _, tc := range []struct {
		name, method, path, site, origin string
		denied                           bool
	}{
		{"another website posts", "POST", "/api/models/unload", "cross-site", "https://evil.example", true},
		{"another website navigates to an acting GET", "GET", "/unload", "cross-site", "", true},
		{"another port on localhost", "POST", "/api/models/unload", "same-site", "http://localhost:3000", true},
		{"upstream passthrough", "GET", "/upstream/m/health", "cross-site", "", true},
		{"playground account routes", "POST", "/auth/signup", "cross-site", "https://evil.example", true},
		{"no metadata, foreign origin", "POST", "/api/models/unload", "", "https://evil.example", true},
		{"opaque origin", "POST", "/api/models/unload", "", "null", true},

		{"the dashboard itself", "GET", "/running", "same-origin", "", false},
		{"typed into the address bar", "GET", "/running", "none", "", false},
		{"curl", "GET", "/running", "", "", false},
		{"no metadata, own origin", "GET", "/running", "", "http://localhost:1250", false},
		{"inference from a web app", "GET", "/v1/models", "cross-site", "https://app.example", false},
		{"link to the dashboard", "GET", "/health", "cross-site", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := code(siteReq(tc.method, tc.path, tc.site, tc.origin))
			if tc.denied {
				assert.Equal(t, http.StatusForbidden, got)
			} else {
				assert.Equal(t, http.StatusOK, got)
			}
		})
	}
}

// Every registered model route must stay open: a web app calling /completion is
// as legitimate as one calling /v1/completions.
func TestServer_SiteGuard_ModelRoutesOpen(t *testing.T) {
	for _, list := range [][]string{modelPostJSONRoutes, modelPostFormRoutes, modelPostRawRoutes, modelGetRoutes} {
		for _, p := range list {
			assert.True(t, openToSites(p), p)
		}
	}
	for _, p := range []string{"/api/settings", "/auth/login", "/logs", "/unload", "/running", "/upstream/x", "/metrics", "/v1x", "/apix"} {
		assert.False(t, openToSites(p), p)
	}
}

func TestServer_SiteGuard_Preflight(t *testing.T) {
	s := newTestServer(&stubRouter{}, &stubRouter{})
	preflight := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, siteReq("OPTIONS", path, "cross-site", "https://evil.example"))
		return w
	}
	open := preflight("/v1/chat/completions")
	assert.Equal(t, http.StatusNoContent, open.Code)
	assert.Equal(t, "*", open.Header().Get("Access-Control-Allow-Origin"))

	admin := preflight("/api/settings")
	assert.Equal(t, http.StatusForbidden, admin.Code)
	assert.Empty(t, admin.Header().Get("Access-Control-Allow-Origin"))
}

// A website that points its own name at 127.0.0.1 looks same-origin to the
// browser, so the name is the only thing left to judge it by.
func TestServer_AdminHostNames(t *testing.T) {
	s := &Server{}
	s.SetAdminAccess(true, nil)
	s.SetAdminHosts([]string{"qm.example.com"})
	allowed := func(host string) bool {
		r := siteReq("GET", "/api/settings", "same-origin", "")
		r.Host = host
		return s.adminAllowed(r)
	}
	for _, h := range []string{"localhost:1250", "127.0.0.1:1250", "[::1]:1250", "::1", "100.70.1.2:1250", "desktop:1250",
		"desktop.local", "t14.tail1234.ts.net:1250", "QM.Example.com", "qm.example.com.", ""} {
		assert.True(t, allowed(h), h)
	}
	for _, h := range []string{"evil.example:1250", "localhost.evil.example", "qm.example.com.evil.example", "xts.net"} {
		assert.False(t, allowed(h), h)
	}

	s.SetAdminAccess(false, nil)
	assert.True(t, allowed("evil.example"), "-admin-open trusts everyone")
}

func TestParseAdminHosts(t *testing.T) {
	got, err := ParseAdminHosts(" QM.example.com. ,, box.example.org")
	require.NoError(t, err)
	assert.Equal(t, []string{"qm.example.com", "box.example.org"}, got)
	for _, bad := range []string{"https://qm.example.com", "qm.example.com:1250", "*.example.com"} {
		_, err := ParseAdminHosts(bad)
		assert.Error(t, err, bad)
	}
}
