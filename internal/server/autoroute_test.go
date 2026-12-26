package server

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/quartermaster-labs/quartermaster/internal/config"
	"github.com/quartermaster-labs/quartermaster/internal/link"
	"github.com/quartermaster-labs/quartermaster/internal/router/scheduler"
)

// autoPair is linkedPair with Auto on, both machines under the test's control.
func autoPair(t *testing.T) (near *Server, here, there *autoStub) {
	t.Helper()
	near, far, _ := linkedPair(t, link.AccessModels)
	stub := func(who string) *autoStub {
		a := &autoStub{echoRouter: newEchoRouter(who)}
		a.set(scheduler.Outlook{Slots: 1})
		return a
	}
	here, there = stub("near"), stub("far")
	near.local, far.local = here, there
	require.NoError(t, near.machines.SetAuto(true))
	// usable needs what the first status exchange says.
	require.Eventually(t, func() bool { return usable(near.machines.Machines()[0]) }, 10*time.Second, 20*time.Millisecond)
	return near, here, there
}

type autoStub struct {
	*echoRouter
	now    atomic.Pointer[scheduler.Outlook]
	status atomic.Int32
	refuse atomic.Pointer[string]
	served atomic.Int32
}

func (a *autoStub) set(o scheduler.Outlook) { a.now.Store(&o) }
func (a *autoStub) Outlook(id string) (scheduler.Outlook, bool) {
	return *a.now.Load(), a.models[id]
}
func (a *autoStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.served.Add(1)
	if st := a.status.Load(); st != 0 {
		w.WriteHeader(int(st))
		if s := a.refuse.Load(); s != nil {
			_, _ = io.WriteString(w, *s)
		}
		return
	}
	a.echoRouter.ServeHTTP(w, r)
}

func TestServer_AutoChooses(t *testing.T) {
	ready, full := scheduler.Outlook{Ready: true, Slots: 1}, scheduler.Outlook{Ready: true, Busy: 1, Slots: 1}
	idle := scheduler.Outlook{Slots: 1}
	evicts := scheduler.Outlook{Slots: 1, Evicts: []string{"x"}}
	blocked := scheduler.Outlook{Slots: 1, Evicts: []string{"x"}, Blocked: true}
	near, here, there := autoPair(t)
	for name, tc := range map[string]struct {
		here, there scheduler.Outlook
		want        string
	}{
		"this one when both can":       {ready, ready, "near"},
		"the one that has it loaded":   {idle, ready, "far"},
		"the one with a free slot":     {full, ready, "far"},
		"a load before a queue":        {full, idle, "far"},
		"free memory before eviction":  {evicts, idle, "far"},
		"eviction before other's work": {blocked, evicts, "far"},
		"the shorter queue":            {scheduler.Outlook{Ready: true, Busy: 1, Waiting: 2, Slots: 1}, full, "far"},
		"this one when all are full":   {full, full, "near"},
	} {
		t.Run(name, func(t *testing.T) {
			here.set(tc.here)
			there.set(tc.there)
			w := machineCall(near, "POST", "/m/auto/v1/embeddings", `{"model":"m1","input":"x"}`)
			require.Equal(t, 200, w.Code, w.Body.String())
			assert.True(t, strings.HasPrefix(w.Body.String(), tc.want+" /v1/embeddings"), w.Body.String())
			assert.Contains(t, w.Body.String(), `"input":"x"`)
			assert.Equal(t, map[string]string{"near": "this", "far": "living-room"}[tc.want], w.Header().Get("X-QM-Machine"))
		})
	}
	assert.Empty(t, near.auto.sent, "every request sent is counted out again")
}

func TestServer_AutoKeepsAConversation(t *testing.T) {
	near, here, there := autoPair(t)
	ask := func() string {
		w := machineCall(near, "POST", "/m/auto/v1/chat/completions", `{"model":"m1","messages":[{"role":"user","content":"hello"}]}`)
		require.Equal(t, 200, w.Code, w.Body.String())
		who, _, _ := strings.Cut(w.Body.String(), " ")
		return who
	}
	there.set(scheduler.Outlook{Ready: true, Slots: 1})
	assert.Equal(t, "far", ask())

	here.set(scheduler.Outlook{Ready: true, Slots: 1})
	assert.Equal(t, "far", ask(), "it is cached there")

	here.set(scheduler.Outlook{Slots: 1})
	there.set(scheduler.Outlook{Ready: true, Busy: 1, Slots: 1})
	assert.Equal(t, "far", ask(), "waiting beats a load and reading it all again")

	here.set(scheduler.Outlook{Ready: true, Slots: 1})
	assert.Equal(t, "near", ask(), "busy there, and this one could start at once")
	there.set(scheduler.Outlook{Ready: true, Slots: 1})
	assert.Equal(t, "near", ask(), "and then it stays here")

	require.NoError(t, near.machines.SetInAuto(near.machines.Machines()[0].ID(), false))
	here.set(scheduler.Outlook{Slots: 1, Evicts: []string{"x"}, Blocked: true})
	assert.Equal(t, "near", ask(), "the other one is not Auto's to choose")
}

func TestServer_AutoTriesTheNextMachine(t *testing.T) {
	near, here, there := autoPair(t)
	call := func() (int, string) {
		w := machineCall(near, "POST", "/m/auto/v1/chat/completions", `{"model":"m1","messages":[{"role":"user","content":"hi"}]}`)
		return w.Code, w.Body.String()
	}
	here.set(scheduler.Outlook{Ready: true, Slots: 1})

	here.status.Store(502)
	code, body := call()
	assert.Equal(t, 200, code)
	assert.Contains(t, body, "far /v1/chat/completions")

	near.auto.kept = nil
	here.status.Store(400)
	long, bad := `{"error":{"type":"exceed_context_size_error"}}`, `{"error":{"message":"no such parameter"}}`
	here.refuse.Store(&long)
	code, _ = call()
	assert.Equal(t, 200, code, "too long for this one, not for the other")

	near.auto.kept = nil
	here.refuse.Store(&bad)
	there.served.Store(0)
	code, body = call()
	assert.Equal(t, 400, code)
	assert.Equal(t, bad, body)
	assert.Zero(t, there.served.Load(), "a wrong request is wrong everywhere")

	near.auto.kept = nil
	here.status.Store(503)
	there.status.Store(500)
	code, _ = call()
	assert.Equal(t, 500, code, "both failed: the caller hears why")
}

func TestServer_AutoDoor(t *testing.T) {
	near, here, _ := autoPair(t)
	const chat, body = "/m/auto/v1/chat/completions", `{"model":"m1"}`
	assert.Equal(t, 404, machineCall(near, "POST", chat, `{"model":"other"}`).Code)
	assert.Equal(t, 400, machineCall(near, "POST", chat, `{}`).Code)
	assert.Equal(t, 404, machineCall(near, "POST", "/m/auto/sdcpp/v1/vid_gen", body).Code, "a job stays on one machine")
	assert.Equal(t, 404, machineCall(near, "POST", "/m/auto/v1/audio/voices", body).Code)
	assert.Equal(t, 403, machineCall(near, "POST", chat, body, from("192.168.1.9:1")).Code)

	w := machineCall(near, "GET", "/llms.txt", "")
	assert.Contains(t, w.Body.String(), "/m/auto/v1 is all of them")

	assert.Equal(t, 204, machineCall(near, "PUT", "/api/machines/auto", `{"on":false}`).Code)
	served := here.served.Load()
	w = machineCall(near, "POST", chat, body)
	assert.Equal(t, 404, w.Code)
	assert.Contains(t, w.Body.String(), "Auto is off")
	assert.Equal(t, served, here.served.Load())
	assert.NotContains(t, machineCall(near, "GET", "/llms.txt", "").Body.String(), "/m/auto")
	assert.Equal(t, 400, machineCall(near, "PUT", "/api/machines/auto", `{}`).Code)
}

func TestServer_AutoCatalogs(t *testing.T) {
	near, _, _ := autoPair(t)
	id := near.machines.Machines()[0].ID()
	cfg := near.config()
	cfg.Models = map[string]config.ModelConfig{"m1": {}, "only-near": {}}
	near.cfg.Store(&cfg)

	w := machineCall(near, "GET", "/m/auto/v1/models", "")
	assert.Equal(t, 200, w.Code)
	assert.Equal(t, 1, strings.Count(w.Body.String(), `"id":"m1"`))
	assert.Contains(t, w.Body.String(), `"id":"only-near"`)

	w = machineCall(near, "GET", "/api/machine-models", "")
	var got struct {
		Auto     bool
		Machines []machineModelsDTO
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got), w.Body.String())
	require.Len(t, got.Machines, 1)
	assert.True(t, got.Auto && got.Machines[0].Auto)
	assert.Equal(t, id, got.Machines[0].ID)

	assert.Equal(t, 204, machineCall(near, "PATCH", "/api/machines/"+id, `{"auto":false}`).Code)
	assert.Contains(t, machineCall(near, "GET", "/api/machines", "").Body.String(), `"auto":false`)
}

func TestSharedModelsTellNoPaths(t *testing.T) {
	s := newTestServer(&stubRouter{}, &stubRouter{})
	cfg := s.config()
	cfg.Models = map[string]config.ModelConfig{"m": {Cmd: `llama-server -m C:/Users/someone/models/m-Q4_K_M.gguf`}}
	s.cfg.Store(&cfg)
	raw, _ := json.Marshal(s.sharedModels())
	assert.NotContains(t, string(raw), "someone")
	assert.Contains(t, string(raw), "Q4_K_M")
}

func TestFarModel(t *testing.T) {
	for in, want := range map[string][2]string{
		"qwen": {"", "qwen"}, "@abc/qwen": {"/m/abc", "qwen"}, "@auto/org/qwen": {"/m/auto", "org/qwen"},
		"@abc": {"", "@abc"}, "@/x": {"", "@/x"}, "@a?b/x": {"/m/a%3Fb", "x"},
	} {
		prefix, model := farModel(in)
		assert.Equal(t, want, [2]string{prefix, model}, in)
	}
}
