package autogen

import (
	"strings"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/config"
)

func TestParseSetParams(t *testing.T) {
	for _, text := range []string{
		"top_k: 20\nchat_template_kwargs:\n  enable_thinking: false",
		`{"top_k": 20, "chat_template_kwargs": {"enable_thinking": false}}`,
	} {
		m, err := ParseSetParams(text)
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		back, err := ParseSetParams(SetParamsText(m))
		if err != nil || SetParamsText(back) != SetParamsText(m) || m["top_k"] != 20 {
			t.Fatalf("%q does not round-trip: %v, %v", text, back, err)
		}
	}
	if m, err := ParseSetParams("  \n"); m != nil || err != nil {
		t.Fatalf("blank text = %v, %v", m, err)
	}
	for _, text := range []string{"temperature 0.7", "- a\n- b", "model: other", "x: ${NOPE}", "{"} {
		if m, err := ParseSetParams(text); err == nil {
			t.Errorf("%q accepted as %v", text, m)
		}
	}
}

// What a variant sends is its own list over the model's, and the config loads it.
func TestRequestParams_EmittedAndMerged(t *testing.T) {
	base := Override{StripParams: "top_p, temperature,top_p", SetParams: map[string]any{"top_k": 20, "stop": []any{"a: b"}}}
	load := func(ov *Override) config.Filters {
		t.Helper()
		var b strings.Builder
		b.WriteString("models:\n  m:\n    cmd: x --port ${PORT}\n    proxy: http://127.0.0.1:${PORT}\n")
		writeAccess(&b, ov)
		cfg, err := config.LoadConfigFromReader(strings.NewReader(b.String()))
		if err != nil {
			t.Fatalf("%v\n%s", err, b.String())
		}
		return cfg.Models["m"].Filters.Filters
	}
	f := load(&base)
	if strings.Join(f.SanitizedStripParams(), " ") != "temperature top_p" || f.SetParams["top_k"] != 20 {
		t.Fatalf("model filters = %+v", f)
	}

	v := base
	mergeAccess(&v, VariantSpec{StripParams: "none", SetParams: map[string]any{"top_k": 5, "seed": 1}})
	f = load(&v)
	if f.StripParams != "" || f.SetParams["top_k"] != 5 || f.SetParams["seed"] != 1 || f.SetParams["stop"] == nil {
		t.Fatalf("variant filters = %+v", f)
	}
	if base.SetParams["top_k"] != 20 || len(base.SetParams) != 2 {
		t.Fatalf("the variant changed the model's own: %v", base.SetParams)
	}

	var b strings.Builder
	writeRequestParams(&b, &Override{StripParams: "model"})
	if b.Len() != 0 {
		t.Fatalf("a protected field alone wrote %q", b.String())
	}
}
