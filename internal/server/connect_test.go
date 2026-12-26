package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/config"
	"github.com/quartermaster-labs/quartermaster/internal/link"
	"github.com/quartermaster-labs/quartermaster/internal/process"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// runningRouter says some models run, with the command they were started with.
type runningRouter struct {
	stubRouter
	cmds map[string]string
}

func (r *runningRouter) RunningModels() map[string]process.ProcessState {
	out := map[string]process.ProcessState{}
	for id := range r.cmds {
		out[id] = process.StateReady
	}
	return out
}

func (r *runningRouter) LaunchedCmd(id string) (string, bool) { c, ok := r.cmds[id]; return c, ok }

// loose has a name that is no alias, so asking for it by that name fails.
const connectYAML = `
models:
  coder:
    name: "Coder O'Neil"
    aliases: ["Coder O'Neil"]
    cmd: llama-server -m a.gguf --port ${PORT} -c 262144 -np 2
    listenPort: 1260
    capabilities: {in: [text, image], out: [text], tools: true, reasoningEffort: [low, high]}
  small: {cmd: "llama-server -m b.gguf --port ${PORT} -c 8192"}
  loose: {cmd: "llama-server -m b.gguf --port ${PORT}", name: "Loose name"}
  vec: {cmd: "llama-server -m c.gguf --port ${PORT} -c 2048", capabilities: {embedding: true}}
  voice: {cmd: "tts --port ${PORT}", capabilities: {in: [text], out: [audio]}}
  ears: {cmd: "stt --port ${PORT}", capabilities: {in: [audio], out: [text]}}
  hidden: {cmd: "x --port ${PORT}", unlisted: true}
`

func connectServer(t *testing.T, change ...func(*config.Config)) *Server {
	t.Helper()
	s := newTestServer(&runningRouter{cmds: map[string]string{"coder": "llama-server -m a.gguf -c 200000 -np 2"}}, &stubRouter{})
	s.SetAdminAccess(true, nil)
	cfg, err := config.LoadConfigFromReader(strings.NewReader(connectYAML))
	require.NoError(t, err)
	for _, c := range change {
		c(&cfg)
	}
	s.cfg.Store(&cfg)
	s.routes()
	return s
}

func withKeys(c *config.Config) {
	c.RequiredAPIKeys = []string{"k", "limited"}
	c.APIKeyModels = map[string][]string{"limited": {"small"}}
}

func connectOf(t *testing.T, s *Server, model string, change ...func(*http.Request)) (d connectDTO) {
	t.Helper()
	w := machineCall(s, "GET", "/api/connect?model="+model, "", change...)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &d))
	return d
}

func codeOf(t *testing.T, d connectDTO, app string, step, n int) string {
	t.Helper()
	for _, a := range d.Apps {
		if a.ID == app {
			return a.Steps[step].Codes[n].Code
		}
	}
	t.Fatalf("no app %s", app)
	return ""
}

func TestServer_Connect_Facts(t *testing.T) {
	d := connectOf(t, connectServer(t), "coder")
	assert.Equal(t, "http://127.0.0.1:1250/v1", d.Base)
	assert.Equal(t, "Coder O'Neil", d.ID, "the name /v1/models lists")
	assert.Equal(t, 100000, d.Ctx, "of one conversation, as it was started")
	assert.Equal(t, 2, d.Slots)
	assert.False(t, d.NeedsKey)
	assert.Equal(t, "http://127.0.0.1:1260/v1", d.Own)
	assert.Empty(t, d.Elsewhere, "nobody said where this server listens")
	assert.Equal(t, "ready", d.State)

	assert.Equal(t, 404, machineCall(connectServer(t), "GET", "/api/connect?model=nope", "").Code)
	assert.Equal(t, 403, machineCall(connectServer(t), "GET", "/api/connect?model=coder", "", from("192.168.1.9:4000")).Code)

	assert.Equal(t, "https://qm.lan/v1", connectOf(t, connectServer(t), "small", func(r *http.Request) {
		r.Host = "qm.lan"
		r.Header.Set("X-Forwarded-Proto", "https")
	}).Base)
	assert.Equal(t, "http://127.0.0.1:1250/v1", connectOf(t, connectServer(t), "small", func(r *http.Request) {
		r.Header.Set(callerBaseHeader, "http://evil")
	}).Base, "only a paired machine is believed")
}

func TestServer_Connect_Elsewhere(t *testing.T) {
	s := connectServer(t)
	for addr, want := range map[string][]connectAddress{
		"127.0.0.1:1250":    nil,
		"localhost:1250":    nil,
		"[::1]:1250":        nil,
		"203.0.113.20:1250": {{URL: "http://203.0.113.20:1250/v1"}},
	} {
		s.SetListenAddr(addr)
		assert.Equal(t, want, connectOf(t, s, "small").Elsewhere, addr)
	}
	s.SetListenAddr(":1250")
	for _, a := range connectOf(t, s, "small").Elsewhere {
		assert.Regexp(t, `^http://[0-9.]+:1250/v1$`, a.URL)
		assert.NotEmpty(t, a.Via)
	}
}

// Every template has to come out as what it claims to be, with and without a key
// and with a name that needs quoting.
func TestServer_Connect_Settings(t *testing.T) {
	for name, s := range map[string]*Server{"open": connectServer(t), "keys": connectServer(t, withKeys)} {
		t.Run(name, func(t *testing.T) {
			d := connectOf(t, s, "coder")
			require.Equal(t, name == "keys", d.NeedsKey)

			var pi struct {
				Providers map[string]struct {
					BaseURL, API, APIKey string
					Models               []struct {
						ID                       string
						ContextWindow, MaxTokens int
						Input                    []string
						Reasoning                bool
					}
				}
			}
			require.NoError(t, json.Unmarshal([]byte(codeOf(t, d, "pi", 0, 0)), &pi))
			p := pi.Providers["quartermaster"]
			assert.Equal(t, d.Base, p.BaseURL)
			assert.NotEmpty(t, p.APIKey, "pi refuses a provider without one")
			assert.Equal(t, 100000, p.Models[0].ContextWindow)
			assert.Equal(t, []string{"text", "image"}, p.Models[0].Input)
			assert.True(t, p.Models[0].Reasoning)

			for i := range 2 {
				var oc map[string]any
				require.NoError(t, json.Unmarshal([]byte(codeOf(t, d, "opencode", 0, i)), &oc))
				assert.Equal(t, "quartermaster/Coder O'Neil", oc["model"])
			}
			var h struct{ Model map[string]any }
			require.NoError(t, yaml.Unmarshal([]byte(codeOf(t, d, "hermes", 0, 0)), &h))
			assert.Equal(t, "Coder O'Neil", h.Model["default"])
			assert.Equal(t, 100000, h.Model["context_length"])

			assert.Contains(t, codeOf(t, d, "claude", 0, 0), `ANTHROPIC_BASE_URL='http://127.0.0.1:1250'`)
			assert.Contains(t, codeOf(t, d, "claude", 0, 0), `ANTHROPIC_MODEL='Coder O'\''Neil'`)
			assert.Contains(t, codeOf(t, d, "claude", 0, 1), `$env:ANTHROPIC_MODEL = 'Coder O''Neil'`)
			assert.Contains(t, d.Test.Codes[0].Code, `'http://127.0.0.1:1250/v1/chat/completions'`)

			all, _ := json.Marshal(d)
			assert.Equal(t, d.NeedsKey, strings.Count(string(all), keyPlaceholder) > 1, "the key goes in where one is needed and nowhere else")
			for _, bad := range []string{"<no value>", "template:", "{{", "\n\n\n"} {
				for _, a := range d.Apps {
					for _, st := range a.Steps {
						for _, c := range st.Codes {
							assert.NotContains(t, c.Code, bad, a.ID)
						}
					}
				}
			}
		})
	}
}

func TestServer_Connect_OtherKinds(t *testing.T) {
	s := connectServer(t)
	d := connectOf(t, s, "vec")
	assert.Empty(t, d.Apps, "coding agents want a chat model")
	assert.Contains(t, d.Test.Codes[0].Code, "/v1/embeddings")
	assert.Contains(t, connectOf(t, s, "voice").Test.Codes[0].Code, "-o hello.wav")
	assert.Contains(t, connectOf(t, s, "ears").Test.Codes[0].Code, "-F file=@recording.wav")

	small := connectOf(t, s, "small")
	assert.Contains(t, codeOf(t, small, "pi", 0, 0), `"maxTokens": 2048`, "an answer must leave room for the question")
	for _, a := range small.Apps {
		assert.Equal(t, a.ID == "hermes" || a.ID == "claude", a.Note != "", a.ID)
	}
}

func TestServer_LLMsTxt(t *testing.T) {
	get := func(s *Server, path string, change ...func(*http.Request)) string {
		w := machineCall(s, "GET", path, "", change...)
		require.Contains(t, w.Header().Get("Content-Type"), "text/plain")
		return w.Body.String()
	}
	lan := from("192.168.1.9:4000")
	key := func(k string) func(*http.Request) {
		return func(r *http.Request) { r.RemoteAddr = "192.168.1.9:4000"; r.Header.Set("Authorization", "Bearer "+k) }
	}

	text := get(connectServer(t), "/llms.txt", lan)
	assert.Contains(t, text, "OpenAI base URL: http://127.0.0.1:1250/v1")
	assert.Contains(t, text, "## Running now\n\n- Coder O'Neil: chat, 100,000 tokens of context, 2 conversations at once, reads images, calls tools, reasoning_effort low/high\n")
	assert.Contains(t, text, "- small: chat, 8,192 tokens of context\n")
	assert.NotContains(t, text, "hidden")
	assert.Contains(t, text, "API key: not needed")

	assert.Contains(t, text, "- loose: chat\n", "listed under what can be asked for")
	assert.NotContains(t, machineCall(connectServer(t), "GET", "/v1/models", "").Body.String(), `"id":"Loose name"`)

	keyed := connectServer(t, withKeys)
	text = get(keyed, "/llms.txt", lan)
	assert.Contains(t, text, "API key: required")
	assert.NotContains(t, text, "small", "no model names without a key")
	assert.NotContains(t, get(keyed, "/llms.txt?model=small", lan), "small")
	assert.NotContains(t, get(keyed, "/llms.txt", key("wrong")), "small")
	assert.Contains(t, get(keyed, "/llms.txt", key("k")), "Coder O'Neil")
	text = get(keyed, "/llms.txt", key("limited"))
	assert.Contains(t, text, "- small:")
	assert.NotContains(t, text, "Coder", "a limited key sees its own models")
	assert.Contains(t, get(keyed, "/llms.txt?model=coder", key("limited")), "There is no model called")
	assert.Contains(t, get(keyed, "/llms.txt"), "Coder O'Neil", "who may open the dashboard sees them there anyway")

	text = get(connectServer(t), "/llms.txt?model=coder")
	for _, want := range []string{"### pi", "### OpenCode", "### Codex", "~/.hermes/config.yaml", "### Test"} {
		assert.Contains(t, text, want)
	}
}

func TestServer_PointsToLLMsTxt(t *testing.T) {
	s := connectServer(t)
	curl := func(r *http.Request) { r.Header.Set("Accept", "*/*") }
	browser := func(r *http.Request) { r.Header.Set("Accept", "text/html,*/*;q=0.8") }
	assert.Contains(t, machineCall(s, "GET", "/", "", curl).Body.String(), "# Quartermaster")
	assert.Equal(t, 302, machineCall(s, "GET", "/", "", browser).Code)

	for _, p := range []string{"/v1/nope", "/api/nope", "/nope"} {
		w := machineCall(s, "GET", p, "")
		assert.Equal(t, 404, w.Code)
		assert.Contains(t, w.Body.String(), "/llms.txt", p)
		assert.True(t, json.Valid(w.Body.Bytes()), p)
	}
	w := machineCall(s, "DELETE", "/v1/chat/completions", "")
	assert.Equal(t, 405, w.Code)
	assert.Equal(t, "POST", w.Header().Get("Allow"))
	w = machineCall(s, "POST", "/v1/chat/completions", `{"model":"nope"}`)
	assert.Equal(t, 404, w.Code)
	assert.Contains(t, w.Body.String(), "/llms.txt")
}

func TestServer_Connect_OtherMachine(t *testing.T) {
	near, far, id := linkedPair(t, link.AccessFull)
	cfg := far.config()
	cfg.Models = map[string]config.ModelConfig{"m1": {Cmd: "llama-server -m a.gguf -c 131072", ListenPort: 1260}}
	far.cfg.Store(&cfg)

	d := connectOf(t, near, "m1", func(r *http.Request) { r.URL.Path = "/api/machines/" + id + "/view/api/connect" })
	assert.Equal(t, "http://127.0.0.1:1250/m/living-room/v1", d.Base, "as the caller reaches it")
	assert.False(t, d.NeedsKey)
	assert.Empty(t, d.Own, "that port is on the other machine")

	w := machineCall(near, "GET", "/m/living-room/llms.txt", "")
	assert.Contains(t, w.Body.String(), "http://127.0.0.1:1250/m/living-room/v1")
	assert.Contains(t, w.Body.String(), "- m1:")
	require.Eventually(t, func() bool {
		return strings.Contains(machineCall(near, "GET", "/llms.txt", "").Body.String(), "- Living Room: http://127.0.0.1:1250/m/living-room/v1")
	}, 5*time.Second, 20*time.Millisecond)

	keyed := near.config()
	keyed.RequiredAPIKeys = []string{"k"}
	near.cfg.Store(&keyed)
	d = connectOf(t, near, "m1", func(r *http.Request) { r.URL.Path = "/api/machines/" + id + "/view/api/connect" })
	assert.True(t, d.NeedsKey, "the key is this machine's to ask for")
}
