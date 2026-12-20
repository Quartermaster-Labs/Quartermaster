package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/config"
	"github.com/tidwall/gjson"
)

func stTool(name string) string {
	return fmt.Sprintf(`{"type":"function","function":{"name":%q,"description":"d","parameters":{"type":"object","properties":{}}}}`, name)
}

// stBody builds a chat body with the named tools and n alternating user/assistant
// messages (user first, so index n-1 is a user message when n is odd).
func stBody(tools []string, msgs ...string) []byte {
	var ts []string
	for _, t := range tools {
		ts = append(ts, stTool(t))
	}
	return []byte(`{"model":"m","tools":[` + strings.Join(ts, ",") + `],"messages":[` + strings.Join(msgs, ",") + `]}`)
}

func stMsg(role, text string) string {
	return fmt.Sprintf(`{"role":%q,"content":%q}`, role, text)
}

func stToolNames(body []byte) []string {
	var out []string
	for _, t := range gjson.GetBytes(body, "tools").Array() {
		n := t.Get("function.name").String()
		if t.Get("function.defer_loading").Bool() {
			n += "*"
		}
		out = append(out, n)
	}
	return out
}

func stRoles(body []byte) []string {
	var out []string
	for _, m := range gjson.GetBytes(body, "messages").Array() {
		out = append(out, m.Get("role").String())
	}
	return out
}

func stEq(a, b []string) bool { return strings.Join(a, ",") == strings.Join(b, ",") }

func TestStableToolPrefix_BaseUnchanged(t *testing.T) {
	st := newStableToolStore()
	b1 := stBody([]string{"a", "b"}, stMsg("user", "hi"))
	out, o := st.apply("k", b1)
	if o != "base" || string(out) != string(b1) {
		t.Fatalf("first sight must pass through: %q", o)
	}
	b2 := stBody([]string{"a", "b"}, stMsg("user", "hi"), stMsg("assistant", "yo"), stMsg("user", "more"))
	out, o = st.apply("k", b2)
	if o != "base" || string(out) != string(b2) {
		t.Fatalf("same tools must not be rewritten: %q", o)
	}
}

func TestStableToolPrefix_GrowthRewrites(t *testing.T) {
	st := newStableToolStore()
	st.apply("k", stBody([]string{"a", "b"}, stMsg("user", "hi")))
	b2 := stBody([]string{"a", "b", "c"}, stMsg("user", "hi"), stMsg("assistant", "calling"), stMsg("user", "result"))
	out, o := st.apply("k", b2)
	if o != "rewrite" {
		t.Fatalf("outcome %q", o)
	}
	if got := stToolNames(out); !stEq(got, []string{"a", "b", "c*"}) {
		t.Fatalf("tools %v", got)
	}
	// Declared after the newest message of the request that added the tool.
	if got := stRoles(out); !stEq(got, []string{"user", "assistant", "user", "system"}) {
		t.Fatalf("roles %v", got)
	}
	ref := gjson.GetBytes(out, "messages.3.content.0")
	if ref.Get("type").String() != "tool_reference" || ref.Get("name").String() != "c" {
		t.Fatalf("reference %s", ref.Raw)
	}
	// Later requests reuse the same anchor and keep the prefix.
	b3 := stBody([]string{"a", "b", "c"}, stMsg("user", "hi"), stMsg("assistant", "calling"), stMsg("user", "result"),
		stMsg("assistant", "x"), stMsg("user", "y"))
	out3, o := st.apply("k", b3)
	if o != "rewrite" || !stEq(stRoles(out3), []string{"user", "assistant", "user", "system", "assistant", "user"}) {
		t.Fatalf("outcome %q roles %v", o, stRoles(out3))
	}
	// Client order of the tools does not matter: base first, stable.
	b4 := stBody([]string{"c", "b", "a"}, stMsg("user", "hi"), stMsg("assistant", "calling"), stMsg("user", "result"),
		stMsg("assistant", "x"), stMsg("user", "y"), stMsg("assistant", "z"), stMsg("user", "w"))
	out4, _ := st.apply("k", b4)
	if got := stToolNames(out4); !stEq(got, []string{"a", "b", "c*"}) {
		t.Fatalf("tools %v", got)
	}
}

// The pi shape: the model calls tool_search, the harness answers with a tool
// result and grows tools on the same request. The declaration must follow the
// result, never split the model's call from it, and the next generated turn
// must land after the declaration on every later request.
func TestStableToolPrefix_DeclaredAfterToolResult(t *testing.T) {
	st := newStableToolStore()
	call := `{"role":"assistant","content":"","tool_calls":[{"id":"c1","type":"function","function":{"name":"tool_search","arguments":"{}"}}]}`
	res := `{"role":"tool","tool_call_id":"c1","content":"loaded x"}`
	st.apply("k", stBody([]string{"tool_search"}, stMsg("user", "go")))
	out, o := st.apply("k", stBody([]string{"tool_search", "x"}, stMsg("user", "go"), call, res))
	if o != "rewrite" || !stEq(stRoles(out), []string{"user", "assistant", "tool", "system"}) {
		t.Fatalf("outcome %q roles %v", o, stRoles(out))
	}
	out, o = st.apply("k", stBody([]string{"tool_search", "x"}, stMsg("user", "go"), call, res, stMsg("assistant", "used x"), stMsg("user", "thanks")))
	if o != "rewrite" || !stEq(stRoles(out), []string{"user", "assistant", "tool", "system", "assistant", "user"}) {
		t.Fatalf("outcome %q roles %v", o, stRoles(out))
	}
}

func TestStableToolPrefix_SecondGrowthTwoAnchors(t *testing.T) {
	st := newStableToolStore()
	st.apply("k", stBody([]string{"a"}, stMsg("user", "1")))
	m := []string{stMsg("user", "1"), stMsg("assistant", "2"), stMsg("user", "3")}
	st.apply("k", stBody([]string{"a", "b"}, m...))
	m = append(m, stMsg("assistant", "4"), stMsg("user", "5"))
	out, o := st.apply("k", stBody([]string{"a", "b", "c", "d"}, m...))
	if o != "rewrite" {
		t.Fatalf("outcome %q", o)
	}
	if got := stToolNames(out); !stEq(got, []string{"a", "b*", "c*", "d*"}) {
		t.Fatalf("tools %v", got)
	}
	want := []string{"user", "assistant", "user", "system", "assistant", "user", "system"}
	if got := stRoles(out); !stEq(got, want) {
		t.Fatalf("roles %v want %v", got, want)
	}
	if n := gjson.GetBytes(out, "messages.3.content.#").Int(); n != 1 {
		t.Fatalf("first batch size %d", n)
	}
	if n := gjson.GetBytes(out, "messages.6.content.#").Int(); n != 2 {
		t.Fatalf("second batch size %d", n)
	}
}

func TestStableToolPrefix_PrefixMismatchResets(t *testing.T) {
	st := newStableToolStore()
	st.apply("k", stBody([]string{"a"}, stMsg("user", "1")))
	m := []string{stMsg("user", "1"), stMsg("assistant", "2"), stMsg("user", "3")}
	_, o := st.apply("k", stBody([]string{"a", "b"}, m...))
	if o != "rewrite" {
		t.Fatalf("outcome %q", o)
	}
	// Compaction: the history before the anchor changed.
	b := stBody([]string{"a", "b"}, stMsg("user", "summary"), stMsg("assistant", "2"), stMsg("user", "3"), stMsg("assistant", "4"), stMsg("user", "5"))
	out, o := st.apply("k", b)
	if o != "reset" || string(out) != string(b) {
		t.Fatalf("mismatch must reset and pass through: %q", o)
	}
	// The reset request is the new base: tools b is no longer late.
	b2 := stBody([]string{"a", "b"}, stMsg("user", "summary"), stMsg("assistant", "2"), stMsg("user", "3"), stMsg("assistant", "4"), stMsg("user", "5"), stMsg("assistant", "6"), stMsg("user", "7"))
	if out, o = st.apply("k", b2); o != "base" || string(out) != string(b2) {
		t.Fatalf("after reset: %q", o)
	}
}

func TestStableToolPrefix_RemovedOrEditedToolResets(t *testing.T) {
	st := newStableToolStore()
	st.apply("k", stBody([]string{"a", "b"}, stMsg("user", "1")))
	_, o := st.apply("k", stBody([]string{"a"}, stMsg("user", "1"), stMsg("assistant", "2"), stMsg("user", "3")))
	if o != "reset" {
		t.Fatalf("removed tool: %q", o)
	}
	st = newStableToolStore()
	st.apply("k", stBody([]string{"a"}, stMsg("user", "1")))
	b := strings.Replace(string(stBody([]string{"a"}, stMsg("user", "1"), stMsg("assistant", "2"), stMsg("user", "3"))), `"d"`, `"changed"`, 1)
	if _, o = st.apply("k", []byte(b)); o != "reset" {
		t.Fatalf("edited tool: %q", o)
	}
}

func TestStableToolPrefix_NoSessionHeaderUntouched(t *testing.T) {
	if id := stableToolSessionID(http.Header{}); id != "" {
		t.Fatalf("id %q", id)
	}
	h := http.Header{}
	h.Set("x-client-request-id", "req-1")
	if id := stableToolSessionID(h); id != "" {
		t.Fatalf("per-request id must not be a session: %q", id)
	}
	h.Set("x-session-affinity", "aff")
	if id := stableToolSessionID(h); id != "aff" {
		t.Fatalf("id %q", id)
	}
	h.Set("session_id", "sid")
	if id := stableToolSessionID(h); id != "sid" {
		t.Fatalf("id %q", id)
	}
}

func TestStableToolPrefix_UnsupportedShapesPassThrough(t *testing.T) {
	st := newStableToolStore()
	for name, body := range map[string]string{
		"no tools":      `{"messages":[{"role":"user","content":"x"}]}`,
		"no messages":   `{"tools":[` + stTool("a") + `]}`,
		"own deferral":  `{"tools":[{"type":"function","function":{"name":"a","defer_loading":true}}],"messages":[{"role":"user","content":"x"}]}`,
		"duplicate":     `{"tools":[` + stTool("a") + `,` + stTool("a") + `],"messages":[{"role":"user","content":"x"}]}`,
		"non-function":  `{"tools":[{"type":"custom","name":"a"}],"messages":[{"role":"user","content":"x"}]}`,
		"empty history": `{"tools":[` + stTool("a") + `],"messages":[]}`,
	} {
		out, o := st.apply("k", []byte(body))
		if o != "" || string(out) != body {
			t.Fatalf("%s: outcome %q", name, o)
		}
	}
}

func TestStableToolPrefix_SessionsAreIsolatedAndBounded(t *testing.T) {
	st := newStableToolStore()
	st.max = 2
	now := time.Now()
	st.now = func() time.Time { now = now.Add(time.Second); return now }
	st.apply("s1", stBody([]string{"a"}, stMsg("user", "1")))
	st.apply("s2", stBody([]string{"a", "b"}, stMsg("user", "1")))
	st.apply("s3", stBody([]string{"a"}, stMsg("user", "1")))
	if len(st.sessions) != 2 || st.sessions["s1"] != nil {
		t.Fatalf("LRU eviction failed: %d sessions", len(st.sessions))
	}
	// s2 has base {a,b}: a request with only {a} is a removal for it, not for s3.
	if _, o := st.apply("s3", stBody([]string{"a"}, stMsg("user", "1"), stMsg("assistant", "2"), stMsg("user", "3"))); o != "base" {
		t.Fatalf("isolation: %q", o)
	}
	now = now.Add(3 * time.Hour)
	st.apply("s4", stBody([]string{"a"}, stMsg("user", "1")))
	if len(st.sessions) != 1 {
		t.Fatalf("TTL sweep left %d sessions", len(st.sessions))
	}
}

// The middleware only acts when the model opts in and the request names a session.
func TestStableToolPrefix_MiddlewareGating(t *testing.T) {
	defaultStableToolStore = newStableToolStore()
	mk := func(on bool) http.Handler {
		cfg := config.Config{Models: map[string]config.ModelConfig{
			"m": {Cmd: "llama-server --port 1", StableToolPrefix: on},
		}}
		return CreateRequestContextMiddleware(cfg)(CreateFilterMiddleware(cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			buf := make([]byte, 1<<16)
			n, _ := r.Body.Read(buf)
			w.Write(buf[:n])
		})))
	}
	send := func(h http.Handler, session string, body []byte) (*httptest.ResponseRecorder, []byte) {
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		if session != "" {
			req.Header.Set("session_id", session)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec, rec.Body.Bytes()
	}
	first := stBody([]string{"a"}, stMsg("user", "1"))
	grown := stBody([]string{"a", "b"}, stMsg("user", "1"), stMsg("assistant", "2"), stMsg("user", "3"))

	for name, tc := range map[string]struct {
		on      bool
		session string
	}{"feature off": {false, "s"}, "no session header": {true, ""}} {
		defaultStableToolStore = newStableToolStore()
		h := mk(tc.on)
		send(h, tc.session, first)
		rec, out := send(h, tc.session, grown)
		if string(out) != string(grown) || rec.Header().Get(stableToolHeader) != "" {
			t.Fatalf("%s: body or header changed", name)
		}
	}

	defaultStableToolStore = newStableToolStore()
	h := mk(true)
	send(h, "s", first)
	rec, out := send(h, "s", grown)
	if rec.Header().Get(stableToolHeader) != "rewrite" || !stEq(stToolNames(out), []string{"a", "b*"}) {
		t.Fatalf("not rewritten: header %q tools %v", rec.Header().Get(stableToolHeader), stToolNames(out))
	}
}

// The shipped template is the contract between this rewrite and llama.cpp: it
// must carry the marker autogen gates on and handle both new constructs.
func TestStableToolPrefix_TemplateContract(t *testing.T) {
	b, err := os.ReadFile("templates/muse-glimmer-stable-tools.jinja")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{"qm:stable-tool-prefix", "defer_loading", "tool_reference", "<atem:function_calls>", "to=commentary", "<|eom|>"} {
		if !strings.Contains(s, want) {
			t.Errorf("template lost %q", want)
		}
	}
}
