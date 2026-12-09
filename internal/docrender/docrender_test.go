package docrender

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestMarkdownToHTML(t *testing.T) {
	out, err := MarkdownToHTML("# Title\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n<script>alert(1)</script>\n", "My <doc>")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<h1", "<table>", "<td>1</td>", "<title>My &lt;doc&gt;</title>"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output", want)
		}
	}
	if strings.Contains(out, "<script>alert") {
		t.Error("raw HTML in Markdown must stay escaped")
	}
}

func TestWithCSP(t *testing.T) {
	cases := map[string]string{
		"<!DOCTYPE html><html><head><title>x</title></head><body></body></html>": `<head><meta http-equiv="Content-Security-Policy"`,
		"<html lang=en><body>x</body></html>":                                    `<html lang=en><head><meta http-equiv="Content-Security-Policy"`,
		"<p>fragment</p>":                                                        `<meta http-equiv="Content-Security-Policy"`,
	}
	for in, want := range cases {
		got := WithCSP(in, "default-src 'none'")
		if !strings.Contains(got, want) {
			t.Errorf("WithCSP(%q) = %q, want it to contain %q", in, got, want)
		}
		if !strings.Contains(got, "default-src &#39;none&#39;") {
			t.Errorf("policy not escaped into the attribute: %q", got)
		}
	}
}

func TestLooksLikeHTML(t *testing.T) {
	if !LooksLikeHTML("  <!DOCTYPE html><html>") || !LooksLikeHTML("<h1>Hi</h1>") {
		t.Error("HTML not detected")
	}
	if LooksLikeHTML("# Heading\n\ntext with <b>tag</b>") {
		t.Error("Markdown detected as HTML")
	}
}

func TestEnsureDocument(t *testing.T) {
	full := "<!doctype html><html><body>x</body></html>"
	if EnsureDocument(full, "t") != full {
		t.Error("full document should pass through")
	}
	if !strings.Contains(EnsureDocument("<p>x</p>", "t"), "<style>") {
		t.Error("fragment should be wrapped in the styled page")
	}
}

// TestPDF exercises the real browser when one is installed; CI without one
// checks the sentinel instead.
func TestPDF(t *testing.T) {
	if testing.Short() {
		t.Skip("spawns a browser")
	}
	doc, _ := MarkdownToHTML("# Hello\n\nA PDF.", "Hello")
	data, err := PDF(context.Background(), doc)
	if Browser() == "" {
		if err != ErrNoBrowser {
			t.Fatalf("no browser: got %v, want ErrNoBrowser", err)
		}
		return
	}
	if errors.Is(err, ErrNoSandbox) {
		t.Skipf("browser present but unsandboxable here: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), "%PDF-") {
		t.Fatalf("not a PDF: %q", string(data[:min(20, len(data))]))
	}
}

// An abort prints a stack trace after the FATAL line, so the last line says
// nothing. failureLine must surface the FATAL one, which PDF then classifies.
func TestFailureLine(t *testing.T) {
	out := "[1:1:1209/101024.1:ERROR:bus.cc(407)] Failed to connect\n" +
		"[1:1:1209/101024.2:FATAL:zygote_host_impl_linux.cc(128)] No usable sandbox! Ubuntu 23.10+ ...\n" +
		"#0 0x55d4 base::debug::CollectStackTrace()\n" +
		"[end of stack trace]\n"
	got := failureLine(out)
	if !strings.Contains(got, "No usable sandbox!") {
		t.Fatalf("failureLine = %q, want the FATAL line", got)
	}
	if got := failureLine("one\nlast words\n"); got != "last words" {
		t.Fatalf("no FATAL: got %q, want the last line", got)
	}
}
