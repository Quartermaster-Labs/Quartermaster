package server

import (
	"encoding/json"
	"hash/maphash"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// stableToolPrefix keeps a long conversation's rendered prompt prefix
// byte-identical when an agent harness loads tools mid-session.
//
// The problem: a chat template renders the tool list at the TOP of the prompt,
// so adding one tool changes the first tokens and llama-server's prompt cache
// reuses nothing (61k tokens = 78 s of re-read, minutes at 300k). The fix: each
// session remembers the tool set it started with (the "base"). When a later
// request carries more tools, the base stays at the top and each batch of new
// tools is declared at an ANCHOR, the message position where the batch first
// appeared, so only text after the anchor is new to llama-server.
//
// Mechanism (see internal/server/CLAUDE.md for the llama.cpp findings behind it):
//
//   - `tools` keeps the FULL set, so llama-server's call grammar and parser still
//     know every tool. Sending only the base set would make a late tool
//     uncallable: the grammar rejects any name it was not built with.
//   - Late tools are marked `function.defer_loading: true`. llama.cpp parses that
//     flag natively and passes it to the template, but only a template written for
//     it (templates/muse-glimmer-stable-tools.jinja) leaves them out of the system
//     block; the stock one prints a stub line there.
//   - A synthetic `system` message holding `tool_reference` content parts is
//     inserted at the anchor. The same template renders the named tools' full
//     definitions there, in the format the system block uses.
//
// It is OPT-IN per model (`stableToolPrefix: true`) because it changes what the
// model sees against its training format: late tools sit mid-conversation, not
// in the system block.
//
// Failure policy: whatever cannot be verified is passed through untouched. A
// session only gets rewritten while its message prefix and tool definitions
// still match what was stored; anything else (compaction, a branch, an edited
// tool, a removed tool) resets the session to "this request is the new base",
// which costs one ordinary full re-read and nothing else.

const (
	stableToolMaxSessions = 256
	stableToolTTL         = 2 * time.Hour

	// stableToolHeader reports what the feature did to a request, for debugging:
	// base (first sight or nothing added), rewrite, or reset. Absent when the
	// request was not eligible at all.
	stableToolHeader = "X-Stable-Tool-Prefix"
)

var stableToolSeed = maphash.MakeSeed()

func stableToolHash(b []byte) uint64 { return maphash.Bytes(stableToolSeed, b) }

// stableToolBatch is one growth of the tool list: the names that appeared and
// the ORIGINAL (client-side) message index the declaration is inserted before
// (equal to the message count of the request that added them, so on that
// request it is appended at the end).
type stableToolBatch struct {
	anchor int
	names  []string
}

type stableToolSession struct {
	base    []string          // first request's tool names, in its order
	batches []stableToolBatch // growths, anchors strictly increasing
	defs    map[string]uint64 // name -> hash of its definition (base and late)
	msgs    []uint64          // per-message hashes of the last request seen
	seen    time.Time
}

// stableToolStore is the bounded session table. State is in memory only: a
// restart loses it, which costs one ordinary full re-read per session.
type stableToolStore struct {
	mu       sync.Mutex
	sessions map[string]*stableToolSession
	max      int
	ttl      time.Duration
	now      func() time.Time
}

func newStableToolStore() *stableToolStore {
	return &stableToolStore{
		sessions: map[string]*stableToolSession{},
		max:      stableToolMaxSessions,
		ttl:      stableToolTTL,
		now:      time.Now,
	}
}

// defaultStableToolStore is shared by every filter middleware instance, so state
// survives an in-place config reload (which rebuilds the middleware).
var defaultStableToolStore = newStableToolStore()

// stableToolSessionID is the harness's session identity, or "". pi sends
// `session_id` and `x-session-affinity`; `x-client-request-id` is deliberately
// not used, since by name it is a per-request id and would put every request in
// its own session.
func stableToolSessionID(h http.Header) string {
	for _, k := range []string{"session_id", "X-Session-Affinity"} {
		if v := strings.TrimSpace(h.Get(k)); v != "" {
			return v
		}
	}
	return ""
}

// stableToolRequest is the part of a chat request the feature reads.
type stableToolRequest struct {
	names   []string
	raws    map[string]string // name -> tool JSON
	hashes  map[string]uint64
	msgRaws []string
	msgs    []uint64
	roles   []string
}

// parseStableToolRequest returns ok=false for anything the feature does not
// handle: no tools, non-function tools, duplicate or empty names, a client that
// already uses defer_loading itself, or no messages.
func parseStableToolRequest(body []byte) (stableToolRequest, bool) {
	var r stableToolRequest
	tools := gjson.GetBytes(body, "tools")
	msgs := gjson.GetBytes(body, "messages")
	if !tools.IsArray() || !msgs.IsArray() {
		return r, false
	}
	r.raws = map[string]string{}
	r.hashes = map[string]uint64{}
	ok := true
	tools.ForEach(func(_, t gjson.Result) bool {
		name := t.Get("function.name").String()
		if t.Get("type").String() != "function" || name == "" || !t.Get("function").IsObject() ||
			t.Get("function.defer_loading").Exists() || t.Get("defer_loading").Exists() {
			ok = false
			return false
		}
		if _, dup := r.raws[name]; dup {
			ok = false
			return false
		}
		r.names = append(r.names, name)
		r.raws[name] = t.Raw
		r.hashes[name] = stableToolHash([]byte(t.Raw))
		return true
	})
	if !ok || len(r.names) == 0 {
		return r, false
	}
	msgs.ForEach(func(_, m gjson.Result) bool {
		r.msgRaws = append(r.msgRaws, m.Raw)
		r.msgs = append(r.msgs, stableToolHash([]byte(m.Raw)))
		r.roles = append(r.roles, m.Get("role").String())
		return true
	})
	if len(r.msgs) == 0 {
		return r, false
	}
	return r, true
}

func newStableToolSession(cur stableToolRequest, now time.Time) *stableToolSession {
	s := &stableToolSession{
		base: append([]string(nil), cur.names...),
		defs: make(map[string]uint64, len(cur.names)),
		msgs: cur.msgs,
		seen: now,
	}
	for n, h := range cur.hashes {
		s.defs[n] = h
	}
	return s
}

// commonPrefix counts the leading messages the two requests share.
func commonPrefix(a, b []uint64) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return n
}

// apply rewrites body for the session `key` (model + session id), returning the
// body to forward and the outcome for the response header. It never fails a
// request: anything it cannot do leaves the body as it came.
func (st *stableToolStore) apply(key string, body []byte) ([]byte, string) {
	cur, ok := parseStableToolRequest(body)
	if !ok {
		return body, ""
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	now := st.now()
	st.sweepLocked(now)

	sess := st.sessions[key]
	reset := func() ([]byte, string) {
		st.putLocked(key, newStableToolSession(cur, now))
		return body, "reset"
	}
	if sess == nil {
		st.putLocked(key, newStableToolSession(cur, now))
		return body, "base"
	}

	// Every stored tool must still be present with an identical definition: a
	// removed or edited tool changes the prompt wherever it was declared.
	for n, h := range sess.defs {
		if cur.hashes[n] != h {
			return reset()
		}
	}
	// The conversation must still start the way it did, at least up to the
	// latest anchor; otherwise the declaration would land in a different history
	// (compaction, an edited message, a branch).
	shared := commonPrefix(sess.msgs, cur.msgs)
	if n := len(sess.batches); n > 0 && shared < sess.batches[n-1].anchor {
		return reset()
	}

	var added []string
	for _, n := range cur.names {
		if _, known := sess.defs[n]; !known {
			added = append(added, n)
		}
	}
	if len(added) > 0 {
		// The new batch is declared AFTER the newest message: the model reads the
		// turn that loaded the tools (its tool_search call and the result naming
		// them), then their definitions, then generates. Declaring it before the
		// tool result would split the model's call from its result, a sequence it
		// never saw in training. Every later request inserts the declaration at
		// this same original index, so the generated turn follows it as cached.
		anchor := len(cur.roles)
		if n := len(sess.batches); n > 0 && anchor <= sess.batches[n-1].anchor {
			return reset()
		}
		sess.batches = append(sess.batches, stableToolBatch{anchor: anchor, names: added})
		for _, n := range added {
			sess.defs[n] = cur.hashes[n]
		}
	}
	sess.msgs = cur.msgs
	sess.seen = now

	if len(sess.batches) == 0 {
		return body, "base"
	}
	out, err := sess.rewrite(body, cur)
	if err != nil {
		return reset()
	}
	return out, "rewrite"
}

// rewrite puts the request into its stable shape: base tools first and
// unmarked, each batch's tools after them marked deferred, and one synthetic
// system message per batch inserted before its anchor.
func (s *stableToolSession) rewrite(body []byte, cur stableToolRequest) ([]byte, error) {
	var tools []string
	for _, n := range s.base {
		tools = append(tools, cur.raws[n])
	}
	for _, b := range s.batches {
		for _, n := range b.names {
			marked, err := sjson.SetBytes([]byte(cur.raws[n]), "function.defer_loading", true)
			if err != nil {
				return nil, err
			}
			tools = append(tools, string(marked))
		}
	}
	body, err := sjson.SetRawBytes(body, "tools", []byte("["+strings.Join(tools, ",")+"]"))
	if err != nil {
		return nil, err
	}

	var msgs []string
	next := 0
	for i, raw := range cur.msgRaws {
		if next < len(s.batches) && s.batches[next].anchor == i {
			ref, err := stableToolReference(s.batches[next].names)
			if err != nil {
				return nil, err
			}
			msgs = append(msgs, ref)
			next++
		}
		msgs = append(msgs, raw)
	}
	// The newest batch sits after the last message on the request that added it.
	for next < len(s.batches) && s.batches[next].anchor == len(cur.msgRaws) {
		ref, err := stableToolReference(s.batches[next].names)
		if err != nil {
			return nil, err
		}
		msgs = append(msgs, ref)
		next++
	}
	if next != len(s.batches) {
		return nil, errStableToolAnchor
	}
	return sjson.SetRawBytes(body, "messages", []byte("["+strings.Join(msgs, ",")+"]"))
}

var errStableToolAnchor = &stableToolError{"anchor beyond the message list"}

type stableToolError struct{ msg string }

func (e *stableToolError) Error() string { return e.msg }

// stableToolReference is the synthetic system message that declares a batch.
func stableToolReference(names []string) (string, error) {
	parts := make([]map[string]string, 0, len(names))
	for _, n := range names {
		parts = append(parts, map[string]string{"type": "tool_reference", "name": n})
	}
	b, err := json.Marshal(map[string]any{"role": "system", "content": parts})
	return string(b), err
}

func (st *stableToolStore) sweepLocked(now time.Time) {
	for k, s := range st.sessions {
		if now.Sub(s.seen) > st.ttl {
			delete(st.sessions, k)
		}
	}
}

func (st *stableToolStore) putLocked(key string, s *stableToolSession) {
	if _, exists := st.sessions[key]; !exists && len(st.sessions) >= st.max {
		oldestKey, oldest := "", time.Time{}
		for k, v := range st.sessions {
			if oldestKey == "" || v.seen.Before(oldest) {
				oldestKey, oldest = k, v.seen
			}
		}
		delete(st.sessions, oldestKey)
	}
	st.sessions[key] = s
}
