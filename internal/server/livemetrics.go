package server

import (
	"bytes"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/config"
	"github.com/quartermaster-labs/quartermaster/internal/event"
	"github.com/quartermaster-labs/quartermaster/internal/shared"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// liveEmitInterval throttles how often a LiveTokensEvent is published while a
// stream is in flight. Fast enough to read as "live", slow enough to avoid
// flooding the event bus on high token rates.
const liveEmitInterval = 200 * time.Millisecond

// liveTokenCounter scans streaming SSE chunks as they pass through the response
// copier and emits throttled LiveTokensEvents so the UI can show a running
// tokens/sec readout before the final metrics are parsed. It is best-effort:
// each content-bearing chunk counts as one token (llama-server emits one token
// per chunk), and a streamed usage object, if present, overrides the estimate.
type liveTokenCounter struct {
	model      string
	id         uint64 // the request's RequestID; 0 in tests that never set one
	start      time.Time
	buf        []byte // carry partial trailing line between Write calls
	tokens     int
	firstToken time.Time // zero until the first generated token lands
	lastEmit   time.Time
	// The latest prompt_progress frame. llama-server sends one per batch, so
	// a fresh one is emitted at once: on a fast prefill there are only a
	// handful, and the throttle would swallow most of them.
	progTotal, progCache, progDone, progMs int
	progDirty                              bool
}

func newLiveTokenCounter(model string, start time.Time) *liveTokenCounter {
	return &liveTokenCounter{model: model, start: start}
}

// noteToken records the first-token timestamp the first time a token is seen,
// so emit can report a measured time-to-first-token.
func (c *liveTokenCounter) noteToken() {
	if c.firstToken.IsZero() {
		c.firstToken = time.Now()
	}
}

// feed consumes a chunk of raw SSE body, updating the token count for any
// complete lines and emitting a throttled progress event.
func (c *liveTokenCounter) feed(b []byte) {
	c.buf = append(c.buf, b...)

	for {
		nl := bytes.IndexByte(c.buf, '\n')
		if nl == -1 {
			break // wait for the rest of this line
		}
		line := bytes.TrimSpace(c.buf[:nl])
		c.buf = c.buf[nl+1:]
		c.consumeLine(line)
	}

	if c.progDirty || time.Since(c.lastEmit) >= liveEmitInterval {
		c.emit()
	}
}

func (c *liveTokenCounter) consumeLine(line []byte) {
	const prefix = "data:"
	if !bytes.HasPrefix(line, []byte(prefix)) {
		return
	}
	data := bytes.TrimSpace(line[len(prefix):])
	if len(data) == 0 || bytes.Equal(data, []byte("[DONE]")) || !gjson.ValidBytes(data) {
		return
	}
	parsed := gjson.ParseBytes(data)

	// llama-server's per-batch prefill progress. Its frame carries a role-only
	// delta, so nothing below counts it as a token.
	if p := parsed.Get("prompt_progress"); p.Exists() {
		c.progTotal = int(p.Get("total").Int())
		c.progCache = int(p.Get("cache").Int())
		c.progDone = int(p.Get("processed").Int())
		c.progMs = int(p.Get("time_ms").Int())
		c.progDirty = true
	}

	// A streamed usage object is authoritative — prefer it over the estimate.
	for _, p := range usagePaths {
		if u := parsed.Get(p); u.Exists() {
			if _, out, _, ok := extractUsageTokens(u); ok && int(out) > c.tokens {
				c.tokens = int(out)
				c.noteToken()
			}
		}
	}

	// Otherwise count any chunk that carried generated output as one token.
	// Chat deltas: visible content, reasoning, OR streamed tool-call arguments
	// (agentic tool calls emit arguments here, not in `content` — without this
	// the rate decays to zero while the model is writing a tool call).
	if d := parsed.Get("choices.0.delta"); d.Exists() {
		if d.Get("content").String() != "" ||
			d.Get("reasoning_content").String() != "" ||
			d.Get("tool_calls").Exists() {
			c.tokens++
			c.noteToken()
			return
		}
	}
	// Legacy completions API streams generated text at choices.0.text.
	if t := parsed.Get("choices.0.text"); t.Exists() && t.String() != "" {
		c.tokens++
		c.noteToken()
	}
}

func (c *liveTokenCounter) emit() { c.emitDone(false) }

// emitDone publishes the current counts; done marks the request's last event.
// The final event carries the true totals even when the throttle swallowed the
// last few tokens.
func (c *liveTokenCounter) emitDone(done bool) {
	c.lastEmit = time.Now()
	c.progDirty = false
	ttft := -1
	if !c.firstToken.IsZero() {
		ttft = int(c.firstToken.Sub(c.start).Milliseconds())
	}
	event.Emit(shared.LiveTokensEvent{
		Model:        c.model,
		RequestID:    c.id,
		Done:         done,
		OutputTokens: c.tokens,
		ElapsedMs:    int(time.Since(c.start).Milliseconds()),
		FirstTokenMs: ttft,

		PromptTotal:     c.progTotal,
		PromptCache:     c.progCache,
		PromptProcessed: c.progDone,
		PromptMs:        c.progMs,
	})
}

// liveRequestSeq hands out LiveTokensEvent.RequestID. Starts at 1: 0 = none.
var liveRequestSeq atomic.Uint64

func nextLiveRequestID() uint64 { return liveRequestSeq.Add(1) }

// emitLiveStart announces a request the moment it is dispatched, before any
// byte comes back. A non-streamed request has no other live event until it
// ends, and a streamed one can wait a long prefill for its first frame, so
// without this the lane would only appear once the work was half done.
func emitLiveStart(model string, id uint64) {
	event.Emit(shared.LiveTokensEvent{Model: model, RequestID: id, FirstTokenMs: -1})
}

// applyReturnProgress asks llama-server for its per-batch prompt_progress frames
// on a streaming chat request, so the dashboard's prefill rate is live for every
// client and not only the playground (whose turn runner asks for them itself).
// Without them the only prefill signal is llama-server's "prompt processing" log
// line, which comes at irregular points and often not at all: an 8.7k-token
// prefill at ~4000 t/s logged none, so the readout sat on "-" and then jumped.
//
// Safe to add to a client's stream: each frame is an ordinary chunk whose delta
// is {"role":"assistant","content":null}, the same shape as the chunk every
// stream opens with, plus one extra top-level field. A non-streaming request is
// left alone (llama-server only sends progress on a stream), and an explicit
// return_progress, either way, is the caller's to keep.
func applyReturnProgress(body []byte) ([]byte, error) {
	if !gjson.GetBytes(body, "stream").Bool() || gjson.GetBytes(body, "return_progress").Exists() {
		return body, nil
	}
	return sjson.SetBytes(body, "return_progress", true)
}

// isLlamaServerCmd reports whether a launch command runs llama-server, the
// backend that understands return_progress. A peer or another engine (Strata,
// vLLM) might reject or echo an unknown field, so it is never sent there.
func isLlamaServerCmd(cmd string) bool {
	argv := config.ParseCmd(cmd).Argv
	if len(argv) == 0 {
		return false
	}
	exe := strings.ToLower(filepath.Base(filepath.ToSlash(argv[0])))
	return strings.HasPrefix(exe, "llama-server")
}
