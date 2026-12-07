package server

import (
	"fmt"
	"net/http/httptest"
	"runtime"
	"testing"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/event"
	"github.com/quartermaster-labs/quartermaster/internal/shared"
)

// TestLiveTokenCounter_CountsContentChunks verifies that content-bearing SSE
// chunks each count as one token, that lines split across feeds are reassembled,
// and that a streamed usage object overrides the running estimate.
func TestLiveTokenCounter_CountsContentChunks(t *testing.T) {
	// Event delivery is async (each subscriber runs its own goroutine), so capture
	// into a buffered channel and wait for it rather than racing the handler.
	events := make(chan shared.LiveTokensEvent, 16)
	off := event.On(func(e shared.LiveTokensEvent) {
		select {
		case events <- e:
		default:
		}
	})
	defer off()

	c := newLiveTokenCounter("m", time.Now().Add(-time.Second))

	// Two content chunks; one empty (role-only) chunk that must not count.
	c.feed([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"He\"}}]}\n"))
	c.feed([]byte("data: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n"))
	// A chunk delivered in two writes — must be joined before parsing.
	c.feed([]byte("data: {\"choices\":[{\"delta\":{\"content\""))
	c.feed([]byte(":\"llo\"}}]}\n"))

	if c.tokens != 2 {
		t.Fatalf("tokens = %d, want 2", c.tokens)
	}

	// A streamed usage object is authoritative and overrides the estimate.
	c.feed([]byte("data: {\"usage\":{\"completion_tokens\":42}}\n"))
	if c.tokens != 42 {
		t.Fatalf("tokens after usage = %d, want 42", c.tokens)
	}

	// At least one throttled event fired for this model with a real elapsed time.
	select {
	case last := <-events:
		if last.Model != "m" || last.ElapsedMs <= 0 {
			t.Fatalf("unexpected event: %+v", last)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no LiveTokensEvent delivered")
	}
}

// TestLiveTokenCounter_CountsToolCallChunks verifies that streamed tool-call
// argument deltas (which carry no `content`) and legacy completion `text` chunks
// each count as one token — without them the live rate decays to zero while the
// model is writing a tool call.
func TestLiveTokenCounter_CountsToolCallChunks(t *testing.T) {
	c := newLiveTokenCounter("m", time.Now().Add(-time.Second))

	// Tool-call argument deltas: no `content`, args stream under tool_calls.
	c.feed([]byte("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"{\\\"path\\\":\"}}]}}]}\n"))
	c.feed([]byte("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"\\\"a.txt\\\"}\"}}]}}]}\n"))
	// Legacy completions API streams generated text at choices.0.text.
	c.feed([]byte("data: {\"choices\":[{\"text\":\"hi\"}]}\n"))
	// Empty text must not count.
	c.feed([]byte("data: {\"choices\":[{\"text\":\"\"}]}\n"))

	if c.tokens != 3 {
		t.Fatalf("tokens = %d, want 3", c.tokens)
	}
}

// TestLiveTokenCounter_PromptProgress: every prompt_progress frame is emitted at
// once, throttle or not (a fast prefill sends only a handful), and the frame's
// role-only delta never counts as a generated token.
func TestLiveTokenCounter_PromptProgress(t *testing.T) {
	events := make(chan shared.LiveTokensEvent, 16)
	off := event.On(func(e shared.LiveTokensEvent) {
		if e.Model == "pp" {
			select {
			case events <- e:
			default:
			}
		}
	})
	defer off()

	c := newLiveTokenCounter("pp", time.Now())
	frame := func(done, ms int) string {
		return fmt.Sprintf(`data: {"choices":[{"delta":{"role":"assistant","content":null}}],"prompt_progress":{"total":8673,"cache":1000,"processed":%d,"time_ms":%d}}`+"\n", done, ms)
	}
	c.feed([]byte(frame(3048, 520)))
	c.feed([]byte(frame(5096, 1030))) // within liveEmitInterval of the first
	if c.tokens != 0 {
		t.Fatalf("progress frames counted as tokens: %d", c.tokens)
	}
	want := []int{3048, 5096}
	for _, w := range want {
		select {
		case e := <-events:
			if e.PromptProcessed != w || e.PromptTotal != 8673 || e.PromptCache != 1000 {
				t.Fatalf("event %+v, want processed %d of 8673, cache 1000", e, w)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("no event for processed=%d (throttled away?)", w)
		}
	}
}

// TestApplyReturnProgress: added to a stream only, and never overrides the
// caller's own choice.
func TestApplyReturnProgress(t *testing.T) {
	cases := []struct{ in, want string }{
		{`{"stream":true}`, `{"stream":true,"return_progress":true}`},
		{`{"stream":false}`, `{"stream":false}`},
		{`{}`, `{}`},
		{`{"stream":true,"return_progress":false}`, `{"stream":true,"return_progress":false}`},
	}
	for _, c := range cases {
		got, err := applyReturnProgress([]byte(c.in))
		if err != nil || string(got) != c.want {
			t.Errorf("applyReturnProgress(%s) = %s, %v; want %s", c.in, got, err, c.want)
		}
	}
	// Forward slashes: the POSIX command parser reads `\` as an escape, so a
	// backslash path only ever reaches this on Windows (covered below).
	llama := []string{`/opt/llama/llama-server -m a.gguf`, `E:/x/bin/llama-server.exe -m a.gguf`}
	if runtime.GOOS == "windows" {
		llama = append(llama, `E:\x\bin\llama-server.exe -m a.gguf`)
	}
	for _, cmd := range llama {
		if !isLlamaServerCmd(cmd) {
			t.Errorf("isLlamaServerCmd(%q) = false, want true", cmd)
		}
	}
	if isLlamaServerCmd(`strata-server --config x`) {
		t.Error("isLlamaServerCmd(strata-server) = true, want false")
	}
}

// TestLiveLane_StartAndDone: every request gets a start event and exactly one
// Done event under the same RequestID, streamed or not, and a streamed reply's
// Done carries the final token count even when the throttle held the last ones
// back. The dashboard's per-slot lanes open and close on these.
func TestLiveLane_StartAndDone(t *testing.T) {
	events := make(chan shared.LiveTokensEvent, 64)
	off := event.On(func(e shared.LiveTokensEvent) {
		if e.Model == "lane" {
			events <- e
		}
	})
	defer off()

	run := func(stream bool) []shared.LiveTokensEvent {
		rec := newBodyCopier(httptest.NewRecorder())
		rec.liveModel = "lane"
		rec.liveID = nextLiveRequestID()
		emitLiveStart(rec.liveModel, rec.liveID)
		if stream {
			rec.Header().Set("Content-Type", "text/event-stream")
			for range 3 {
				rec.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n"))
			}
		} else {
			rec.Header().Set("Content-Type", "application/json")
			rec.Write([]byte(`{"choices":[]}`))
		}
		rec.finishLive()
		var got []shared.LiveTokensEvent
		for {
			select {
			case e := <-events:
				if e.RequestID != rec.liveID {
					t.Fatalf("event for request %d, want %d: %+v", e.RequestID, rec.liveID, e)
				}
				got = append(got, e)
				if e.Done {
					return got
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("stream=%v: no Done event; got %+v", stream, got)
			}
		}
	}

	for _, stream := range []bool{false, true} {
		got := run(stream)
		if got[0].Done || got[0].OutputTokens != 0 || got[0].FirstTokenMs != -1 {
			t.Errorf("stream=%v: first event is not a start: %+v", stream, got[0])
		}
		last := got[len(got)-1]
		want := 0
		if stream {
			want = 3
		}
		if last.OutputTokens != want {
			t.Errorf("stream=%v: Done carries %d tokens, want %d", stream, last.OutputTokens, want)
		}
	}
}
