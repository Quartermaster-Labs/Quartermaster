package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tidwall/gjson"
)

// The files under testdata/strata were recorded from a live `strata serve
// --engine mock` behind QM (the mock engine fabricates its tokens, but the
// envelope is the real server's). A real engine adds `timings` (llama-shaped,
// read from the v0.2.26 source, not yet recorded live: see strata.md), and
// buildMetrics already reads that, so only the usage envelope is pinned here.

func readStrataShape(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "strata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestStrataMetrics_ChatUsage(t *testing.T) {
	parsed := gjson.ParseBytes(readStrataShape(t, "chat.json"))
	entry, err := parseMetrics("strata-m", time.Now(), parsed.Get("usage"), parsed.Get("timings"))
	if err != nil {
		t.Fatal(err)
	}
	tk := entry.Tokens
	if tk.InputTokens != 24 || tk.OutputTokens != 13 || tk.CachedTokens != 0 {
		t.Errorf("tokens = %+v, want 24 in / 13 out / 0 cached", tk)
	}
	// No timings in this shape: rates stay unknown rather than being invented.
	if tk.TokensPerSecond != -1 || tk.PromptPerSecond != -1 {
		t.Errorf("rates invented without timings: %+v", tk)
	}
}

func TestStrataMetrics_StreamUsageChunk(t *testing.T) {
	// The usage rides a final chunk with an EMPTY choices array, after the
	// finish_reason chunk and before [DONE].
	entry, err := processStreamingResponse("strata-m", time.Now(), readStrataShape(t, "chat_stream.txt"))
	if err != nil {
		t.Fatal(err)
	}
	tk := entry.Tokens
	if tk.InputTokens != 24 || tk.OutputTokens != 13 || tk.CachedTokens != 0 {
		t.Errorf("tokens = %+v, want 24 in / 13 out / 0 cached", tk)
	}
}

func TestStrataMetrics_RealTimingsShape(t *testing.T) {
	// Strata's timings object, as the llama-shaped keys buildMetrics reads. A
	// value written from the source, not a recording: it pins that the keys we
	// consume are the ones the engine documents.
	body := `{"usage":{"prompt_tokens":24,"completion_tokens":13},
	"timings":{"prompt_n":24,"predicted_n":13,"prompt_ms":120.0,"predicted_ms":260.0,"prompt_per_second":200.0,"predicted_per_second":50.0}}`
	parsed := gjson.Parse(body)
	entry, err := parseMetrics("strata-m", time.Now(), parsed.Get("usage"), parsed.Get("timings"))
	if err != nil {
		t.Fatal(err)
	}
	if entry.Tokens.TokensPerSecond != 50 || entry.Tokens.PromptPerSecond != 200 || entry.DurationMs != 380 {
		t.Errorf("timings not read: %+v dur=%d", entry.Tokens, entry.DurationMs)
	}
}

// Strata reports an unmeasured figure as null. It must neither zero the usage
// counts nor invent a rate.
func TestStrataMetrics_NullTimingsKeepUsage(t *testing.T) {
	body := `{"usage":{"prompt_tokens":24,"completion_tokens":13,"prompt_tokens_details":{"cached_tokens":7}},"timings":{"prompt_n":null,"predicted_n":null,"prompt_per_second":null,"predicted_per_second":null,"prompt_ms":null,"predicted_ms":null,"cache_n":null}}`
	parsed := gjson.Parse(body)
	entry, err := parseMetrics("strata-m", time.Now(), parsed.Get("usage"), parsed.Get("timings"))
	if err != nil {
		t.Fatal(err)
	}
	tk := entry.Tokens
	if tk.InputTokens != 24 || tk.OutputTokens != 13 || tk.CachedTokens != 7 {
		t.Errorf("null timings zeroed the usage: %+v", tk)
	}
	if tk.TokensPerSecond != -1 || tk.PromptPerSecond != -1 || tk.PromptMs != -1 {
		t.Errorf("rates invented from null: %+v", tk)
	}
}
