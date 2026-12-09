// Package docrender turns model-written text into the documents the playground
// attaches to a chat reply: Markdown to a styled standalone HTML page, and HTML
// to PDF through a headless Chromium-family browser (Edge ships with Windows).
//
// A model cannot emit PDF bytes, and a hand-rolled PDF writer lays out tables
// and non-Latin text badly, so the PDF path prints the same HTML a browser
// would show. Everything model-written is treated as hostile: the HTML gets a
// Content-Security-Policy that blocks network access and form posts before it
// is opened anywhere, because a prompt-injected page running on this machine
// is one fetch away from the loopback-only admin API.
package docrender

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

// ErrNoBrowser means no headless-capable browser was found, so PDF output is
// unavailable on this host (typically a Linux/Docker install without Chromium).
var ErrNoBrowser = errors.New("PDF output needs Microsoft Edge, Google Chrome or Chromium installed on the server")

// ErrNoSandbox means the browser is installed but aborted because it could not
// build its sandbox. The usual cause is Ubuntu 24.04+ refusing unprivileged user
// namespaces to a Chromium that ships no AppArmor profile (a bare download, a
// CI image). PDF output stays off rather than retry with --no-sandbox: the page
// is model-written, and the sandbox is the layer under the CSP.
var ErrNoSandbox = errors.New("the browser could not start its sandbox on this system")

// md is GitHub-flavoured (tables, strikethrough, task lists, autolinks). Raw
// HTML inside Markdown stays escaped (goldmark's default, no WithUnsafe): a
// Markdown document that smuggles a <script> should read as text.
var md = goldmark.New(goldmark.WithExtensions(extension.GFM))

// MarkdownToHTML renders Markdown as a complete, styled HTML document.
func MarkdownToHTML(src, title string) (string, error) {
	var body bytes.Buffer
	if err := md.Convert([]byte(src), &body); err != nil {
		return "", err
	}
	return page(title, body.String()), nil
}

// LooksLikeHTML reports whether s is HTML markup rather than Markdown/prose.
// Used for a PDF request, whose content may be either.
func LooksLikeHTML(s string) bool {
	t := strings.ToLower(strings.TrimSpace(s))
	for _, p := range []string{"<!doctype html", "<html", "<head", "<body", "<div", "<section", "<article", "<h1", "<p>", "<table", "<style"} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

// EnsureDocument wraps an HTML fragment in the styled page; a full document
// (has its own <html> or doctype) is returned as written.
func EnsureDocument(src, title string) string {
	t := strings.ToLower(strings.TrimSpace(src))
	if strings.HasPrefix(t, "<!doctype") || strings.HasPrefix(t, "<html") {
		return src
	}
	return page(title, src)
}

func page(title, body string) string {
	return "<!DOCTYPE html>\n<html><head><meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n<title>" +
		html.EscapeString(title) + "</title>\n<style>" + pageCSS + "</style>\n</head><body>\n" + body + "\n</body></html>\n"
}

// pageCSS is a print-friendly reading style. It sets a page size and margins
// for the PDF path and reads well in a browser tab too.
const pageCSS = `
@page { size: A4; margin: 18mm 16mm; }
:root { color-scheme: light; }
body { font: 11pt/1.55 "Segoe UI", -apple-system, "Helvetica Neue", Arial, sans-serif; color: #1d1d1f; max-width: 46rem; margin: 2rem auto; padding: 0 1rem; }
@media print { body { margin: 0; max-width: none; padding: 0; } }
h1, h2, h3, h4 { line-height: 1.25; margin: 1.4em 0 .5em; break-after: avoid; }
h1 { font-size: 1.9em; border-bottom: 1px solid #ddd; padding-bottom: .25em; }
h2 { font-size: 1.45em; border-bottom: 1px solid #eee; padding-bottom: .2em; }
h3 { font-size: 1.2em; }
p, ul, ol, table, pre, blockquote { margin: 0 0 .9em; }
a { color: #0a5bd3; }
code { font: .9em/1.4 Consolas, "SF Mono", Menlo, monospace; background: #f3f3f5; padding: .1em .3em; border-radius: 3px; }
pre { background: #f6f6f8; border: 1px solid #e4e4e8; border-radius: 6px; padding: .75em 1em; overflow-x: auto; white-space: pre-wrap; break-inside: avoid; }
pre code { background: none; padding: 0; }
blockquote { border-left: 3px solid #ccc; color: #555; padding: .1em 1em; margin-left: 0; }
table { border-collapse: collapse; width: 100%; break-inside: auto; }
th, td { border: 1px solid #d8d8dc; padding: .4em .6em; text-align: left; vertical-align: top; }
th { background: #f3f3f5; }
tr { break-inside: avoid; }
img { max-width: 100%; }
hr { border: 0; border-top: 1px solid #ddd; margin: 1.5em 0; }
`

// LocalCSP is the policy put on model-written HTML before it is opened from
// disk or printed: no fetch/XHR/websocket, no form posts, no plugins, and
// subresources only from data: or https. Inline script stays allowed so an
// interactive page (a chart, a calculator) still works when the user opens it.
const LocalCSP = "default-src 'none'; style-src 'unsafe-inline' data: https:; img-src data: https:; font-src data: https:; script-src 'unsafe-inline' https:; connect-src 'none'; form-action 'none'; object-src 'none'; base-uri 'none'"

// printCSP is LocalCSP minus scripts and remote fetches: the PDF render runs
// on the server, and nothing it loads should leave the file.
const printCSP = "default-src 'none'; style-src 'unsafe-inline' data:; img-src data:; font-src data:; script-src 'none'; connect-src 'none'; form-action 'none'; object-src 'none'; base-uri 'none'"

var headOpenRe = regexp.MustCompile(`(?i)<head(\s[^>]*)?>`)
var htmlOpenRe = regexp.MustCompile(`(?i)<html(\s[^>]*)?>`)

// WithCSP returns doc with a CSP <meta> inserted as early as it can go: right
// after <head>, else after <html>, else at the very top. A meta policy governs
// only what parses after it, which is why it cannot simply be appended.
func WithCSP(doc, policy string) string {
	meta := `<meta http-equiv="Content-Security-Policy" content="` + html.EscapeString(policy) + `">`
	if loc := headOpenRe.FindStringIndex(doc); loc != nil {
		return doc[:loc[1]] + meta + doc[loc[1]:]
	}
	if loc := htmlOpenRe.FindStringIndex(doc); loc != nil {
		return doc[:loc[1]] + "<head>" + meta + "</head>" + doc[loc[1]:]
	}
	return meta + doc
}

var (
	browserOnce sync.Once
	browserPath string
)

// Browser returns the path of a headless-capable browser, or "" when none is
// installed. Well-known install locations are tried before PATH, so on Windows
// the answer is the system Edge rather than whatever a PATH entry names.
func Browser() string {
	browserOnce.Do(func() { browserPath = findBrowser() })
	return browserPath
}

func findBrowser() string {
	var cands []string
	switch runtime.GOOS {
	case "windows":
		for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
			base := os.Getenv(env)
			if base == "" {
				continue
			}
			cands = append(cands,
				filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe"),
				filepath.Join(base, "Google", "Chrome", "Application", "chrome.exe"),
			)
		}
	case "darwin":
		cands = append(cands,
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
		)
	}
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	// Vendor packages first: on Ubuntu they ship the AppArmor profile that lets
	// the sandbox start, where a bare chromium on PATH often has none.
	for _, name := range []string{"google-chrome-stable", "google-chrome", "microsoft-edge", "chromium", "chromium-browser"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

// pdfTimeout bounds one print. A cold Edge start is 1-3 s; a long document
// with many tables a few more.
const pdfTimeout = 60 * time.Second

// PDF prints an HTML document to PDF bytes with the headless browser.
//
// Isolation, in depth: a CSP <meta> forbids every script and network fetch,
// the proxy points at a dead port with the loopback bypass removed (so even a
// CSP gap cannot reach localhost), and a throwaway profile keeps it from
// attaching to the user's running browser, which would hand the job off and
// exit before printing. NOT --blink-settings=scriptEnabled=false: it makes
// headless print-to-pdf exit 0 without writing a file (Edge, 2026-12).
func PDF(ctx context.Context, doc string) ([]byte, error) {
	bin := Browser()
	if bin == "" {
		return nil, ErrNoBrowser
	}
	dir, err := os.MkdirTemp("", "qm-pdf-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	in := filepath.Join(dir, "doc.html")
	out := filepath.Join(dir, "doc.pdf")
	if err := os.WriteFile(in, []byte(WithCSP(doc, printCSP)), 0o600); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, pdfTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin,
		"--headless=new",
		"--disable-gpu",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-extensions",
		"--disable-sync",
		"--mute-audio",
		"--user-data-dir="+filepath.Join(dir, "profile"),
		"--proxy-server=127.0.0.1:9",
		"--proxy-bypass-list=<-loopback>",
		"--no-pdf-header-footer",
		"--print-to-pdf-no-header",
		"--print-to-pdf="+out,
		fileURL(in),
	)
	hideWindow(cmd)
	combined, runErr := cmd.CombinedOutput()
	data, readErr := os.ReadFile(out)
	if readErr == nil && len(data) > 0 {
		return data, nil
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("PDF render timed out after %s", pdfTimeout)
	}
	if runErr != nil {
		why := failureLine(string(combined))
		if strings.Contains(strings.ToLower(why), "sandbox") {
			return nil, fmt.Errorf("%w: %s", ErrNoSandbox, why)
		}
		return nil, fmt.Errorf("PDF render failed: %v: %s", runErr, why)
	}
	return nil, errors.New("PDF render produced no file")
}

func fileURL(p string) string {
	p = filepath.ToSlash(p)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // C:/x -> /C:/x
	}
	return "file://" + p
}

// failureLine picks the line that says why the browser died: its first FATAL
// log line when there is one (an abort prints a stack trace after it, so the
// last line is only "[end of stack trace]"), else the last line.
func failureLine(out string) string {
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, ":FATAL:") {
			l = strings.TrimSpace(l)
			if len(l) > 300 {
				l = l[:300]
			}
			return l
		}
	}
	return strings.TrimSpace(lastLine(out))
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}
