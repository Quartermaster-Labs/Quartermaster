package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"io"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// uiStaticFS holds the embedded UI build. The build is copied into ui_dist by
// the Makefile's `ui` target; placeholder.txt keeps the embed valid before a
// build has run.
//
//go:embed ui_dist
var uiStaticFS embed.FS

// uiFS is the embedded UI rooted at ui_dist.
var uiFS = func() http.FileSystem {
	sub, err := fs.Sub(uiStaticFS, "ui_dist")
	if err != nil {
		panic(err)
	}
	return http.FS(sub)
}()

// uiMimeTypes pins the Content-Type of every extension the UI build emits.
//
// http.ServeContent falls back to mime.TypeByExtension, which on Windows is
// driven by the registry — and the registry has no ".mjs" row, so the pdf.js
// worker (pdf.worker.min-<hash>.mjs) is served as text/plain and the browser
// refuses to start it. ".js" is registry-provided too, so any of these can be
// wrong on someone else's machine; serving our own assets from our own table
// removes the whole class of failure.
var uiMimeTypes = map[string]string{
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".html":  "text/html; charset=utf-8",
	".json":  "application/json",
	".map":   "application/json",
	".svg":   "image/svg+xml",
	".wasm":  "application/wasm",
	".ico":   "image/x-icon",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".gif":   "image/gif",
	".webp":  "image/webp",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".ttf":   "font/ttf",
	".txt":   "text/plain; charset=utf-8",
}

// setUIContentType pins the response type for a known UI asset extension.
// Unknown extensions are left to http.ServeContent's own detection.
func setUIContentType(w http.ResponseWriter, name string) {
	if ct := uiMimeTypes[strings.ToLower(path.Ext(name))]; ct != "" {
		w.Header().Set("Content-Type", ct)
	}
}

// acceptsGzip reports whether an Accept-Encoding header allows a gzip response.
// An explicit q=0 is a refusal, not a mention.
func acceptsGzip(acceptEncoding string) bool {
	for _, part := range strings.Split(acceptEncoding, ",") {
		coding, params, _ := strings.Cut(part, ";")
		if !strings.EqualFold(strings.TrimSpace(coding), "gzip") {
			continue
		}
		q, ok := strings.CutPrefix(strings.ReplaceAll(strings.ToLower(params), " ", ""), "q=")
		if !ok {
			return true
		}
		v, err := strconv.ParseFloat(q, 64)
		return err != nil || v > 0
	}
	return false
}

// serveCompressedFile serves name from fsys. It returns an error without
// writing a response when name cannot be served, so callers can fall back
// (e.g. SPA routing).
//
// Each asset is embedded ONCE: as name+".gz" when it compresses, as name when it
// does not (ui-svelte/scripts/compress-assets.mjs decides). Embedding the plain,
// gzip and brotli forms side by side made the UI over 40% of the binary. gzip is
// the form to keep because browsers offer brotli only to a secure context, so a
// phone on plain http over the LAN never asks for it, and because the standard
// library can unpack it for the rare client that accepts no encoding at all.
func serveCompressedFile(fsys http.FileSystem, w http.ResponseWriter, r *http.Request, name string) error {
	if gz, stat, err := openUIFile(fsys, name+".gz"); err == nil {
		defer gz.Close()

		var body io.ReadSeeker = gz
		gzipOK := acceptsGzip(r.Header.Get("Accept-Encoding"))
		if !gzipOK {
			plain, err := gunzip(gz)
			if err != nil {
				return err
			}
			body = bytes.NewReader(plain)
		}

		// Vary on both forms: a cache holding either one must not hand it to a
		// client that needs the other.
		w.Header().Add("Vary", "Accept-Encoding")
		if gzipOK {
			w.Header().Set("Content-Encoding", "gzip")
		}
		setUIContentType(w, name)
		http.ServeContent(w, r, name, stat.ModTime(), body)
		return nil
	}

	file, stat, err := openUIFile(fsys, name)
	if err != nil {
		return err
	}
	defer file.Close()

	setUIContentType(w, name)
	http.ServeContent(w, r, name, stat.ModTime(), file)
	return nil
}

// openUIFile opens a regular file from fsys; a directory reads as not found.
func openUIFile(fsys http.FileSystem, name string) (http.File, fs.FileInfo, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, nil, err
	}
	stat, err := f.Stat()
	if err == nil && stat.IsDir() {
		err = fs.ErrNotExist
	}
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, stat, nil
}

func gunzip(r io.Reader) ([]byte, error) {
	zr, err := gzip.NewReader(r)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return io.ReadAll(zr)
}

var inlineScriptRe = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

// uiPolicy is the page's Content-Security-Policy: scripts come from this build and
// nowhere else. The page shows text that models, web pages and other machines
// wrote, and on it runs what may change launch commands; the renderer takes script
// out of that text, and this is what holds if it ever misses some. The one inline
// script (the theme, before the first paint) is allowed by its hash.
//
// Only scripts are ruled: pictures, sound and frames come from many places.
func uiPolicy(fsys http.FileSystem) string {
	scripts := "'self' 'wasm-unsafe-eval'"
	for _, m := range inlineScriptRe.FindAllSubmatch(readUIFile(fsys, "index.html"), -1) {
		sum := sha256.Sum256(m[1])
		scripts += " 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	return "script-src " + scripts + "; worker-src 'self' blob:; object-src 'none'; base-uri 'self'"
}

// readUIFile returns name unpacked, or nothing.
func readUIFile(fsys http.FileSystem, name string) []byte {
	if f, _, err := openUIFile(fsys, name+".gz"); err == nil {
		defer f.Close()
		raw, _ := gunzip(f)
		return raw
	}
	f, _, err := openUIFile(fsys, name)
	if err != nil {
		return nil
	}
	defer f.Close()
	raw, _ := io.ReadAll(f)
	return raw
}

var embeddedUIPolicy = sync.OnceValue(func() string { return uiPolicy(uiFS) })

// handleUI serves the embedded SPA under /ui/.
func (s *Server) handleUI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", embeddedUIPolicy())
	serveUI(uiFS, w, r)
}

// serveUI serves the SPA from fsys. Real files are served with compression
// support; unknown paths without a file extension fall back to index.html so
// client-side routing works.
func serveUI(fsys http.FileSystem, w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/ui/")
	if name == "" {
		name = "index.html"
	}

	// The HTML shell references hash-named asset bundles, so it MUST be
	// revalidated every load — otherwise a browser (or an open SPA tab) keeps
	// serving a stale index.html that points at the previous build's bundle, and
	// a server restart never reaches the client. no-cache = "always revalidate",
	// cheap for a 774-byte file. Hashed assets under /assets/ stay implicitly
	// cacheable (their name changes on every build, so they can't go stale).
	if name == "index.html" {
		w.Header().Set("Cache-Control", "no-cache")
	}

	if err := serveCompressedFile(fsys, w, r, name); err != nil {
		if strings.Contains(path.Base(name), ".") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache") // SPA fallback also serves index.html
		if err := serveCompressedFile(fsys, w, r, "index.html"); err != nil {
			http.NotFound(w, r)
		}
	}
}

// handleFavicon serves /favicon.ico from the embedded UI build.
func (s *Server) handleFavicon(w http.ResponseWriter, r *http.Request) {
	if err := serveCompressedFile(uiFS, w, r, "favicon.ico"); err != nil {
		http.NotFound(w, r)
	}
}
