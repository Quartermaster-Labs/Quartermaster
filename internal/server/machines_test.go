package server

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/link"
	"github.com/quartermaster-labs/quartermaster/internal/router"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// echoRouter answers every model request with what arrived.
type echoRouter struct {
	stubRouter
	who string
}

func newEchoRouter(who string) *echoRouter {
	return &echoRouter{stubRouter: stubRouter{models: map[string]bool{"m1": true}}, who: who}
}

func (e *echoRouter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	w.Header().Set("Set-Cookie", "a=b")
	_, _ = io.WriteString(w, e.who+" "+r.URL.Path+" auth="+r.Header.Get("Authorization")+" cookie="+r.Header.Get("Cookie")+" "+string(body))
}

func freeTestPort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// linkedPair returns two servers that are paired: near may do access on far.
func linkedPair(t *testing.T, access link.Access) (near, far *Server, farID string) {
	t.Helper()
	return linkPair(t, access, newEchoRouter("near"), newEchoRouter("far"))
}

// linkPair takes the routers up front: once linked, the machines ask each other
// for their state in the background, and that reads them.
func linkPair(t *testing.T, access link.Access, here, there router.LocalRouter) (near, far *Server, farID string) {
	t.Helper()
	start := func(name string, local router.LocalRouter) (*Server, *link.Manager) {
		s := newTestServer(local, &stubRouter{})
		s.SetAdminAccess(true, nil)
		m, err := link.New(link.Options{Dir: t.TempDir(), Host: "127.0.0.1", Port: freeTestPort(t), Version: "1", Serve: s.ServeLinked, Info: s.MachineInfo})
		require.NoError(t, err)
		t.Cleanup(m.Close)
		s.SetMachines(m)
		return s, m
	}
	near, nm := start("near", here)
	far, fm := start("far", there)
	o, err := fm.Offer(access)
	require.NoError(t, err)
	code, addrs, err := link.ParseLink(o.Code, "127.0.0.1:"+strconv.Itoa(fm.Port()))
	require.NoError(t, err)
	mc, err := nm.Pair(t.Context(), code, addrs, link.AccessNone)
	require.NoError(t, err)
	name := "Living Room"
	require.NoError(t, nm.Change(mc.ID(), &name, nil))
	return near, far, mc.ID()
}

func machineCall(s *Server, method, path, body string, change ...func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host, r.RemoteAddr = "localhost:1250", "127.0.0.1:5000"
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for _, c := range change {
		c(r)
	}
	w := httptest.NewRecorder()
	(*s.handler.Load()).ServeHTTP(w, r)
	return w
}

func from(addr string) func(*http.Request) { return func(r *http.Request) { r.RemoteAddr = addr } }

func TestServer_MachineAddress(t *testing.T) {
	near, far, _ := linkedPair(t, link.AccessModels)

	w := machineCall(near, "POST", "/m/living-room/v1/chat/completions", `{"model":"m1"}`, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer mine")
		r.Header.Set("Cookie", "session=mine")
		r.Header.Set("Origin", "http://localhost:3000")
	})
	require.Equal(t, 200, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `far /v1/chat/completions auth= cookie= {"model":"m1"}`)
	assert.Empty(t, w.Header().Get("Set-Cookie"))
	assert.Equal(t, "*", w.Header().Get("Access-Control-Allow-Origin"))

	w = machineCall(near, "POST", "/v1/chat/completions", `{"model":"m1"}`)
	assert.Contains(t, w.Body.String(), "near /v1/chat/completions", "the plain address is this machine")

	for _, p := range []string{"/m/living-room/api/settings", "/m/living-room/", "/m/living-room/unload", "/m/living-room/v1/%2e%2e/api/settings", "/m/nobody/v1/models"} {
		assert.Equal(t, 404, machineCall(near, "GET", p, "").Code, p)
	}

	w = machineCall(near, "GET", "/m/living-room/v1/models", "", from("192.168.1.9:4000"))
	assert.Equal(t, 403, w.Code, "a neighbour of this machine was not let in over there")

	t.Run("this machine's keys guard it and are not needed over there", func(t *testing.T) {
		cfg := near.config()
		cfg.RequiredAPIKeys = []string{"k", "limited"}
		cfg.APIKeyModels = map[string][]string{"limited": {"m1"}}
		near.cfg.Store(&cfg)
		near.routes()
		farCfg := far.config()
		farCfg.RequiredAPIKeys = []string{"other"}
		far.cfg.Store(&farCfg)
		far.routes()
		key := func(k string) func(*http.Request) {
			return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+k) }
		}
		const p = "/m/living-room/v1/chat/completions"
		assert.Equal(t, 401, machineCall(near, "POST", p, `{"model":"m1"}`).Code)
		assert.Equal(t, 200, machineCall(near, "POST", p, `{"model":"m1"}`, key("k"), from("192.168.1.9:4000")).Code)
		assert.Equal(t, 403, machineCall(near, "POST", p, `{"model":"m1"}`, key("limited")).Code)
	})
}

func TestServer_MachineView(t *testing.T) {
	near, far, id := linkedPair(t, link.AccessModels)
	view := "/api/machines/" + id + "/view"

	for _, p := range []string{"/running", "/api/machines", "/logs", "/api/version", "/ui/", "/upstream/m1/", "/api/chats", "/auth/accounts"} {
		assert.Equal(t, 403, machineCall(near, "GET", view+p, "").Code, "models only: "+p)
	}

	full := link.AccessFull
	back := far.machines.Machines()[0].ID()
	require.NoError(t, far.machines.Change(back, nil, &full))

	w := machineCall(near, "GET", view+"/api/machines", "")
	require.Equal(t, 200, w.Code, w.Body.String())
	assert.Equal(t, "sandbox", w.Header().Get("Content-Security-Policy"))
	var got machinesDTO
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, id, got.Self.ID, "the answer is the other machine's")

	assert.Equal(t, 403, machineCall(near, "GET", view+"/api/machines/"+back+"/view/running", "").Code, "one hop only")
	assert.Equal(t, 403, machineCall(near, "GET", view+"/m/"+back+"/v1/models", "").Code, "one hop only")
	assert.Equal(t, 403, machineCall(near, "GET", view+"/running", "", from("192.168.1.9:4000")).Code, "the view is the operator's")
	assert.NotEqual(t, 200, machineCall(near, "POST", view+appQuitPath, "").Code, "quitting is for whoever sits there")
	assert.Equal(t, 403, machineCall(near, "GET", view+"/running", "", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }).Code)
}

// The other machine picks its name, so a name must never pass for an address.
func TestServer_MachineCalledLocalhost(t *testing.T) {
	for _, name := range []string{"127.0.0.1", "localhost", "::1", "[::1]"} {
		var addr string
		s := newTestServer(newEchoRouter("far"), &stubRouter{})
		h := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			addr = r.RemoteAddr
			assert.Equal(t, "machine:"+name, clientIP(r))
		}))
		s.handler.Store(&h)
		s.ServeLinked(link.Machine{Name: name, Access: link.AccessFull}, httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
		host, _, err := net.SplitHostPort(addr)
		require.NoError(t, err)
		assert.False(t, isLoopbackIP(host), name)
		assert.False(t, net.ParseIP(host).IsPrivate(), name)
	}
}

func TestServer_MachinesAPI(t *testing.T) {
	near, _, id := linkedPair(t, link.AccessFull)
	var got machinesDTO
	require.Eventually(t, func() bool {
		w := machineCall(near, "GET", "/api/machines", "")
		got = machinesDTO{}
		return json.Unmarshal(w.Body.Bytes(), &got) == nil && len(got.Machines) == 1 && got.Machines[0].Online && got.Machines[0].Granted == link.AccessFull
	}, 5*time.Second, 20*time.Millisecond)
	assert.Equal(t, "living-room", got.Machines[0].Slug)
	assert.Equal(t, "Living Room", got.Machines[0].Name)

	w := machineCall(near, "POST", "/api/machines/offer", `{"access":"full"}`)
	require.Equal(t, 200, w.Code)
	assert.Contains(t, w.Body.String(), "qm://")
	assert.Equal(t, 204, machineCall(near, "DELETE", "/api/machines/offer", "").Code)
	assert.Equal(t, 400, machineCall(near, "POST", "/api/machines/offer", `{"access":"all"}`).Code)
	assert.Equal(t, 400, machineCall(near, "POST", "/api/machines/pair", `{"code":"x"}`).Code)
	assert.Equal(t, 204, machineCall(near, "PATCH", "/api/machines/"+id, `{"access":"models"}`).Code)
	assert.Equal(t, 204, machineCall(near, "DELETE", "/api/machines/"+id, "").Code)
	assert.Equal(t, 404, machineCall(near, "DELETE", "/api/machines/"+id, "").Code)
	assert.Equal(t, 403, machineCall(near, "GET", "/api/machines", "", from("192.168.1.9:4000")).Code)

	assert.Equal(t, 501, machineCall(newTestServer(&stubRouter{}, &stubRouter{}), "GET", "/api/machines", "").Code)
}

func TestMachineSlugs(t *testing.T) {
	var in []link.State
	for i, n := range []string{"Desktop", "desk top", "auto", "Größe", "客厅", "desk-top"} {
		in = append(in, link.State{Machine: link.Machine{Key: strings.Repeat(string(rune('a'+i)), 64), Name: n}})
	}
	assert.Equal(t, []string{"desktop", "desk-top", "cccccccccccc", "gr--e", "eeeeeeeeeeee", "ffffffffffff"}, machineSlugs(in))
}

func TestTailnetPeers(t *testing.T) {
	got := tailnetPeers([]byte(`{"Self":{"HostName":"me"},"Peer":{
		"a":{"HostName":"T14","DNSName":"t14.x.ts.net.","OS":"linux","TailscaleIPs":["100.64.0.2","fd7a::2"],"Online":true},
		"b":{"HostName":"phone","DNSName":"phone.x.ts.net.","OS":"android","TailscaleIPs":["100.64.0.3"],"Online":true},
		"c":{"HostName":"off","DNSName":"off.x.ts.net.","OS":"windows","TailscaleIPs":["100.64.0.4"]}}}`))
	assert.Equal(t, []tailnetDTO{{Name: "t14", Address: "100.64.0.2", OS: "linux"}}, got)
	assert.Empty(t, tailnetPeers([]byte("not json")))
}
