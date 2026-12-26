package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestServer_AcceptsGzip(t *testing.T) {
	cases := map[string]bool{
		"":                      false,
		"gzip":                  true,
		"gzip, deflate, br":     true,
		"br;q=1.0, GZIP; q=0.8": true,
		"deflate":               false,
		"br":                    false,
		"gzip;q=0":              false,
		"gzip; q=0.0, br":       false,
	}
	for accept, want := range cases {
		if got := acceptsGzip(accept); got != want {
			t.Errorf("acceptsGzip(%q) = %v, want %v", accept, got, want)
		}
	}
}

func gzipped(t *testing.T, s string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// uiTestFS mirrors what the build embeds: a file is present as itself or as its
// .gz, never both.
func uiTestFS(t *testing.T) http.FileSystem {
	return http.FS(fstest.MapFS{
		"index.html":  {Data: []byte("<html>app</html>")},
		"app.js.gz":   {Data: gzipped(t, "plain")},
		"bad.js.gz":   {Data: []byte("not gzip")},
		"favicon.ico": {Data: []byte("icon")},
		"worker.mjs":  {Data: []byte("export{}")},
		"w.mjs.gz":    {Data: gzipped(t, "export{}")},
	})
}

func TestServer_UIPolicy(t *testing.T) {
	page := `<head><script>theme()</script><script type="module" src="/ui/a.js"></script></head>`
	for name, data := range map[string][]byte{"index.html": []byte(page), "index.html.gz": gzipped(t, page)} {
		got := uiPolicy(http.FS(fstest.MapFS{name: {Data: data}}))
		sum := sha256.Sum256([]byte("theme()"))
		if !strings.Contains(got, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'") || strings.Count(got, "sha256-") != 1 {
			t.Errorf("%s: the inline script is not allowed by its hash: %s", name, got)
		}
		if strings.Contains(got, "unsafe-inline") || strings.Contains(got, "'unsafe-eval'") {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func serveUIRequest(t *testing.T, path, acceptEncoding string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if acceptEncoding != "" {
		req.Header.Set("Accept-Encoding", acceptEncoding)
	}
	w := httptest.NewRecorder()
	serveUI(uiTestFS(t), w, req)
	return w
}

// The only embedded copy is the .gz, so a client that cannot take gzip must get
// it unpacked -- not the raw gzip bytes, and not a 404.
func TestServer_ServeUI_UnpacksForClientsWithoutGzip(t *testing.T) {
	for _, accept := range []string{"", "br", "gzip;q=0"} {
		w := serveUIRequest(t, "/ui/app.js", accept)
		if w.Code != http.StatusOK || w.Body.String() != "plain" {
			t.Errorf("accept %q: status = %d body = %q, want 200 plain", accept, w.Code, w.Body.String())
		}
		if got := w.Header().Get("Content-Encoding"); got != "" {
			t.Errorf("accept %q: Content-Encoding = %q, want none", accept, got)
		}
		if got := w.Header().Get("Vary"); got != "Accept-Encoding" {
			t.Errorf("accept %q: Vary = %q, want Accept-Encoding", accept, got)
		}
	}
}

func TestServer_ServeUI_Gzip(t *testing.T) {
	w := serveUIRequest(t, "/ui/app.js", "gzip, br")
	if got := w.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if got, err := gunzip(w.Body); err != nil || string(got) != "plain" {
		t.Errorf("body unpacks to %q (%v), want plain", got, err)
	}
}

// A file that never compressed has no .gz and is served as it is, whatever the
// client accepts.
func TestServer_ServeUI_PlainOnly(t *testing.T) {
	w := serveUIRequest(t, "/ui/favicon.ico", "gzip")
	if w.Code != http.StatusOK || w.Body.String() != "icon" {
		t.Errorf("status = %d body = %q, want 200 icon", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("Content-Encoding = %q, want none", got)
	}
}

func TestServer_ServeUI_CorruptGzip(t *testing.T) {
	w := serveUIRequest(t, "/ui/bad.js", "")
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
	if got := w.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("Content-Encoding = %q, want none", got)
	}
}

func TestServer_ServeUI_IndexAndRoot(t *testing.T) {
	for _, path := range []string{"/ui/", "/ui/index.html"} {
		w := serveUIRequest(t, path, "")
		if w.Code != http.StatusOK || w.Body.String() != "<html>app</html>" {
			t.Errorf("%s: status=%d body=%q", path, w.Code, w.Body.String())
		}
	}
}

func TestServer_ServeUI_SPAFallback(t *testing.T) {
	w := serveUIRequest(t, "/ui/models", "")
	if w.Code != http.StatusOK || w.Body.String() != "<html>app</html>" {
		t.Errorf("SPA fallback: status=%d body=%q", w.Code, w.Body.String())
	}
}

// A module served as text/plain is refused by the browser, which is exactly how
// the pdf.js worker ships (.mjs). Windows has no registry row for it, so the
// type must come from our own table — on both the plain and pre-compressed path.
func TestServer_ServeUI_ModuleContentType(t *testing.T) {
	for _, c := range []struct{ path, accept string }{
		{"/ui/worker.mjs", ""},
		{"/ui/w.mjs", "gzip"},
		{"/ui/w.mjs", ""},
	} {
		w := serveUIRequest(t, c.path, c.accept)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, want 200", c.path, w.Code)
		}
		if got := w.Header().Get("Content-Type"); got != "text/javascript; charset=utf-8" {
			t.Errorf("%s: Content-Type = %q, want text/javascript", c.path, got)
		}
	}
}

func TestServer_ServeUI_MissingFile(t *testing.T) {
	w := serveUIRequest(t, "/ui/missing.js", "")
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}
