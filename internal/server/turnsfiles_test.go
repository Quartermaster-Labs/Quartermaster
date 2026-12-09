package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCreateFile_SanitizeFilename(t *testing.T) {
	cases := []struct{ raw, format, want string }{
		{"Report.md", "md", "Report.md"},
		{"Report.md", "pdf", "Report.pdf"},               // a doc extension is replaced, not stacked
		{"notes", "html", "notes.html"},                  // none added
		{`..\..\Windows\evil.html`, "html", "evil.html"}, // base name only
		{"a/b/c:d*e?.txt", "txt", "cde.txt"},
		{"  ...  ", "md", "document.md"},
		{"CON", "txt", "document.txt"},              // Windows device name
		{"q3.v2 summary", "md", "q3.v2 summary.md"}, // a non-doc dot is content
		{"tab\there\x00.md", "md", "tabhere.md"},
		{strings.Repeat("x", 200) + ".md", "md", strings.Repeat("x", 80) + ".md"},
	}
	for _, c := range cases {
		if got := sanitizeFilename(c.raw, c.format); got != c.want {
			t.Errorf("sanitizeFilename(%q, %q) = %q, want %q", c.raw, c.format, got, c.want)
		}
	}
}

func TestCreateFile_ParseArgs(t *testing.T) {
	name, format, content, msg := parseCreateFileArgs(`{"filename":"plan.HTML","content":"<p>x</p>"}`)
	if msg != "" || name != "plan.html" || format != "html" || content != "<p>x</p>" {
		t.Fatalf("ext inference: %q %q %q %q", name, format, content, msg)
	}
	if _, format, _, _ = parseCreateFileArgs(`{"title":"Plan","content":"x","format":"Markdown"}`); format != "md" {
		t.Fatalf("format alias: %q", format)
	}
	if name, format, _, _ = parseCreateFileArgs(`{"content":"x"}`); name != "document.md" || format != "md" {
		t.Fatalf("defaults: %q %q", name, format)
	}
	for _, bad := range []string{
		`not json`,
		`{"filename":"a.md","content":"   "}`,
		`{"filename":"a","content":"x","format":"exe"}`,
		`{"filename":"a.json","content":"{oops"}`,
		`{"filename":"a.md","content":"` + strings.Repeat("y", maxFileContent+1) + `"}`,
	} {
		if _, _, _, msg := parseCreateFileArgs(bad); msg == "" {
			t.Errorf("expected a model-facing error for %.60q", bad)
		}
	}
}

func TestCreateFile_DispatchStoresAndCaps(t *testing.T) {
	p := testPlayground(t)
	tm := &turnManager{pg: p}
	at := &activeTurn{user: "bob"}
	label, result, f := tm.dispatchFile(context.Background(), at, toolCall{Name: "create_file", Args: `{"filename":"Notes.md","content":"# Hi"}`}, 0)
	if f == nil {
		t.Fatalf("no file: %s", result)
	}
	if label != "Notes.md" || f.Format != "md" || f.Size != 4 || !strings.HasPrefix(f.URL, "/api/media/doc/") {
		t.Fatalf("bad card: %q %+v", label, f)
	}
	if strings.Contains(result, f.URL) {
		t.Fatal("the model must not be shown the media URL")
	}
	got, err := os.ReadFile(filepath.Join(p.mediaDir("bob"), "doc", strings.TrimPrefix(f.URL, "/api/media/doc/")))
	if err != nil || string(got) != "# Hi" {
		t.Fatalf("stored %q, %v", got, err)
	}
	if _, _, f := tm.dispatchFile(context.Background(), at, toolCall{Args: `{"content":"x"}`}, maxFilesPerTurn); f != nil {
		t.Fatal("per-turn cap not enforced")
	}
	// HTML fragments are wrapped into a full page.
	_, _, f = tm.dispatchFile(context.Background(), at, toolCall{Args: `{"filename":"x.html","content":"<h1>T</h1>"}`}, 0)
	b, _ := os.ReadFile(filepath.Join(p.mediaDir("bob"), "doc", filepath.Base(f.URL)))
	if !strings.Contains(strings.ToLower(string(b)), "<!doctype html") {
		t.Fatalf("fragment not wrapped: %.80s", b)
	}
	// Doc refs must never be inlined into the model's history.
	if out := p.inlineMedia("bob", []byte(f.URL)); string(out) != f.URL {
		t.Fatalf("doc ref was inlined: %.60s", out)
	}
}

func docServer(t *testing.T) (*Server, *Playground, string) {
	t.Helper()
	p := testPlayground(t)
	ref, err := p.storeDoc("bob", []byte("# Title\n\n<script>x</script>"), "md")
	if err != nil {
		t.Fatal(err)
	}
	return &Server{playground: p}, p, ref
}

func TestCreateFile_ServeHeaders(t *testing.T) {
	s, p, ref := docServer(t)
	get := func(q string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", ref+q, nil)
		r.SetPathValue("file", strings.TrimPrefix(ref, "/api/media/"))
		r.AddCookie(&http.Cookie{Name: pgCookie, Value: p.cookieValue("bob")})
		w := httptest.NewRecorder()
		s.handlePlaygroundMedia(w, r)
		return w
	}
	w := get("?name=My%20Notes.md")
	if w.Code != 200 || w.Header().Get("Content-Type") != "text/markdown; charset=utf-8" {
		t.Fatalf("raw md: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	if !strings.HasPrefix(w.Header().Get("Content-Security-Policy"), "sandbox") || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing isolation headers: %v", w.Header())
	}
	if cd := w.Header().Get("Content-Disposition"); cd != `inline; filename="My Notes.md"` {
		t.Fatalf("disposition %q", cd)
	}
	w = get("?render=1&name=My%20Notes.md")
	body := w.Body.String()
	if w.Header().Get("Content-Type") != "text/html; charset=utf-8" || !strings.Contains(body, "<h1") || strings.Contains(body, "<script>x") {
		t.Fatalf("render: %q %.200s", w.Header().Get("Content-Type"), body)
	}
	if !strings.HasPrefix(w.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatal("rendered page must be sandboxed")
	}
	if cd := get("?download=1").Header().Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment") {
		t.Fatalf("download disposition %q", cd)
	}
}

func TestCreateFile_ActionGates(t *testing.T) {
	s, p, ref := docServer(t)
	post := func(remote, ctype, body string) int {
		r := httptest.NewRequest("POST", "/api/files/open", strings.NewReader(body))
		r.RemoteAddr = remote
		r.Header.Set("Content-Type", ctype)
		r.AddCookie(&http.Cookie{Name: pgCookie, Value: p.cookieValue("bob")})
		w := httptest.NewRecorder()
		s.fileAction(w, r, func(string) error { return nil })
		return w.Code
	}
	okBody := `{"url":"` + ref + `","name":"n.md"}`
	if c := post("192.168.1.5:5000", "application/json", okBody); c != http.StatusForbidden {
		t.Errorf("remote caller: %d", c)
	}
	if c := post("127.0.0.1:5000", "text/plain", okBody); c != http.StatusUnsupportedMediaType {
		t.Errorf("simple (preflight-free) request: %d", c)
	}
	if !osFilesSupported {
		return
	}
	for _, bad := range []string{
		`{"url":"/api/media/image/0123456789abcdef.png"}`,
		`{"url":"/api/media/doc/0123456789abcdef.exe"}`,
		`{"url":"https://evil/api/media/doc/0123456789abcdef.md"}`,
	} {
		if c := post("127.0.0.1:5000", "application/json", bad); c != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, c)
		}
	}
	if c := post("127.0.0.1:5000", "application/json", `{"url":"/api/media/doc/0123456789abcdef.md"}`); c != http.StatusNotFound {
		t.Errorf("missing file: %d", c)
	}
	if c := post("[::1]:5000", "application/json", okBody); c != http.StatusOK {
		t.Errorf("good call: %d", c)
	}
}

// The named copy lives in the user's files/ dir beside media/, is reused (not
// rewritten) on a second click, and goes when gcMedia drops its source.
func TestCreateFile_CopyLifetime(t *testing.T) {
	p := testPlayground(t)
	ref, err := p.storeDoc("bob", []byte("# Hi\n"), "md")
	if err != nil {
		t.Fatal(err)
	}
	stored := strings.TrimPrefix(ref, "/api/media/doc/")
	hash := strings.TrimSuffix(stored, ".md")
	src := filepath.Join(p.mediaDir("bob"), "doc", stored)
	dir := filepath.Join(p.filesDir("bob"), hash)

	path, err := materializeDoc(src, dir, "Notes.md", "md")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(p.userDir("bob"), "files", hash, "Notes.md"); path != want {
		t.Fatalf("copy at %s, want %s", path, want)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := materializeDoc(src, dir, "Notes.md", "md"); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(path); !st.ModTime().Equal(old) {
		t.Error("identical copy was rewritten; a locked open file would fail here")
	}

	defer func(g time.Duration) { mediaGCGrace = g }(mediaGCGrace)
	mediaGCGrace = 0
	p.mu.Lock()
	p.gcMedia("bob") // no chat references the doc
	p.mu.Unlock()
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatalf("source should be collected, stat err %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("copy dir should go with its source, stat err %v", err)
	}
}
