package server

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/docrender"
)

// Files the assistant created (turnsfiles.go) are served three ways:
//
//   - GET /api/media/doc/<hash>.<ext> (serveDoc): the browser path. A new tab
//     renders PDF and HTML itself; ?render=1 turns Markdown into a page,
//     ?name= names the file and ?download=1 makes it an attachment.
//   - POST /api/files/open: the app-window path. The file is copied out under
//     its real name and handed to the OS default app.
//   - POST /api/files/clipboard: puts that copy on the clipboard as a FILE
//     (CF_HDROP), so a PDF pastes into another chat or a folder as itself.
//
// The two POSTs act on the SERVER's desktop, so they answer loopback callers
// only, by RemoteAddr (never a forwarded header), and demand a JSON body: a
// cross-origin page cannot send one without a CORS preflight, which nothing
// here answers. Same gates as /api/app/quit.

// docSandboxCSP is served on every created document except PDF. `sandbox`
// gives the page an opaque origin: model-written HTML runs on the playground's
// own port, and without it a script in the file could call /api/* with the
// user's cookie. Scripts stay allowed (a chart in a report is the point of
// HTML output); connect-src 'none' keeps them from phoning out.
//
// Not on PDF: Chromium's PDF viewer is an extension frame that a sandboxed
// document cannot host, so the tab comes up blank. A PDF runs no page script.
const docSandboxCSP = "sandbox allow-scripts allow-popups allow-popups-to-escape-sandbox; " + docrender.LocalCSP

// serveDoc writes the headers a created document needs and, for a rendered
// Markdown view, the body. It returns true when it wrote the response; false
// means "headers set, let http.ServeFile send the bytes" (Range, ETag, 404).
func serveDoc(w http.ResponseWriter, r *http.Request, path, ext string) bool {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	if ext != "pdf" {
		h.Set("Content-Security-Policy", docSandboxCSP)
	}
	q := r.URL.Query()
	name := ""
	if n := strings.TrimSpace(q.Get("name")); n != "" {
		name = sanitizeFilename(n, ext)
	}
	disp := "inline"
	if q.Get("download") == "1" {
		disp = "attachment"
	}
	if name != "" || disp == "attachment" {
		params := map[string]string{}
		if name != "" {
			params["filename"] = name
		}
		h.Set("Content-Disposition", mime.FormatMediaType(disp, params))
	}
	if ext != "md" || q.Get("render") != "1" || disp == "attachment" {
		return false
	}
	src, err := os.ReadFile(path)
	if err != nil {
		h.Del("Content-Disposition")
		http.NotFound(w, r)
		return true
	}
	title := strings.TrimSuffix(name, ".md")
	page, err := docrender.MarkdownToHTML(string(src), title)
	if err != nil {
		http.Error(w, "could not render", http.StatusInternalServerError)
		return true
	}
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Del("Content-Disposition") // the .md name on an HTML body would save wrong
	_, _ = io.WriteString(w, page)
	return true
}

type fileActionReq struct {
	URL  string `json:"url"`
	Name string `json:"name"`
}

func (s *Server) handleFilesOpen(w http.ResponseWriter, r *http.Request) {
	s.fileAction(w, r, openOrRender)
}

// openOrRender opens a file in its default app. A stock Windows install has
// no app for .md, so Markdown that fails to open is rendered to an HTML copy
// beside it and that opens in the browser instead.
func openOrRender(path string) error {
	err := openWithDefaultApp(path)
	if err == nil || !strings.EqualFold(filepath.Ext(path), ".md") {
		return err
	}
	src, rerr := os.ReadFile(path)
	if rerr != nil {
		return err
	}
	title := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	page, rerr := docrender.MarkdownToHTML(string(src), title)
	if rerr != nil {
		return err
	}
	html := strings.TrimSuffix(path, filepath.Ext(path)) + ".html"
	if rerr = os.WriteFile(html, []byte(docrender.WithCSP(page, docrender.LocalCSP)), 0o644); rerr != nil {
		return err
	}
	return openWithDefaultApp(html)
}

func (s *Server) handleFilesClipboard(w http.ResponseWriter, r *http.Request) {
	s.fileAction(w, r, copyFileToClipboard)
}

// fileAction gates a desktop action on a created document, materializes the
// named copy and runs act on it.
func (s *Server) fileAction(w http.ResponseWriter, r *http.Request, act func(path string) error) {
	p := s.playground
	if p == nil {
		http.Error(w, "playground not enabled", http.StatusNotImplemented)
		return
	}
	user := p.userFromRequest(r)
	if user == "" {
		http.Error(w, "not logged in", http.StatusUnauthorized)
		return
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if !isLoopbackIP(strings.Trim(host, "[]")) {
		http.Error(w, "only available on this machine", http.StatusForbidden)
		return
	}
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		http.Error(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
		return
	}
	if !osFilesSupported {
		http.Error(w, "not supported on this platform", http.StatusNotImplemented)
		return
	}
	var req fileActionReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	m := mediaRefRe.FindStringSubmatch(req.URL)
	if m == nil || m[1] != "doc" || docFormats[m[3]] == "" || !strings.HasPrefix(req.URL, "/api/media/doc/") {
		http.Error(w, "not a created file", http.StatusBadRequest)
		return
	}
	// The regex already pins hash and ext and sanitizeFilename strips every
	// separator; IsLocal is the belt to those braces (no "..", no absolute
	// path, no reserved device name), and the check CodeQL recognizes.
	hash, stored, name := m[2], m[2]+"."+m[3], sanitizeFilename(req.Name, m[3])
	if !filepath.IsLocal(hash) || !filepath.IsLocal(stored) || !filepath.IsLocal(name) {
		http.Error(w, "not a created file", http.StatusBadRequest)
		return
	}
	src := filepath.Join(p.mediaDir(user), "doc", stored)
	path, err := materializeDoc(src, hash, name, m[3])
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err == nil {
		err = act(path)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// filesTempDir is where named copies go. Under the OS temp dir: they are
// throwaway, the media dir stays the only real copy.
func filesTempDir() string { return filepath.Join(os.TempDir(), "quartermaster", "files") }

// materializeDoc copies a stored document to <temp>/<hash>/<name>, so the app
// it opens in (or the chat it is pasted into) sees "Report.pdf", not a hash.
// HTML gets a CSP meta on the way out: from disk it runs at a file:// origin,
// outside the sandbox header the browser path relies on.
func materializeDoc(src, hash, name, ext string) (string, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	if ext == "html" {
		data = []byte(docrender.WithCSP(string(data), docrender.LocalCSP))
	}
	sweepFilesTemp()
	dir := filepath.Join(filesTempDir(), hash)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// sweepFilesTemp drops copies older than a day. A copy on the clipboard or open
// in a viewer has to outlive the request, so nothing is removed right away.
func sweepFilesTemp() {
	ents, err := os.ReadDir(filesTempDir())
	if err != nil {
		return
	}
	for _, e := range ents {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 24*time.Hour {
			_ = os.RemoveAll(filepath.Join(filesTempDir(), e.Name()))
		}
	}
}
