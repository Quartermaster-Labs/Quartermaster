package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/quartermaster-labs/quartermaster/internal/docrender"
)

// Server-side dispatch for the create_file chat tool (advertised client-side in
// ui-svelte/src/lib/files.ts). The model hands over a filename and the content;
// the file lands in the user's media dir under media/doc/ and rides the turn as
// a "file" card (turnSearch.File), which the chat renders as an attachment row
// under the reply.
//
// Storage reuses the media pipeline on purpose: the ref "/api/media/doc/<hash>.<ext>"
// sits in chats.json, so gcMedia keeps the file exactly as long as a chat names
// it, and handlePlaygroundMedia serves it with the user's cookie. The doc
// extensions are deliberately NOT in extMime: inlineMedia must never turn a
// created file into a data: URL in the model's history.

// turnFile is what a "file" card carries. Name is the display/download name
// the model chose (sanitized); URL is the media ref the browser fetches.
type turnFile struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Format string `json:"format"`
	Mime   string `json:"mime"`
	Size   int    `json:"size"`
	// Pictures and sounds (turnsmedia.go).
	Width   int     `json:"width,omitempty"`
	Height  int     `json:"height,omitempty"`
	Shape   string  `json:"shape,omitempty"`
	Model   string  `json:"model,omitempty"`
	Voice   string  `json:"voice,omitempty"`
	Seconds float64 `json:"seconds,omitempty"` // picture: time taken; sound: length
}

const (
	maxFileContent  = 512 << 10 // per created file, before rendering
	maxFilesPerTurn = 8
	maxFileNameRune = 80
)

// docFormats is every format create_file writes, keyed by its canonical
// extension. The value is the served media type (also used by mediaMime).
var docFormats = map[string]string{
	"md":   "text/markdown; charset=utf-8",
	"html": "text/html; charset=utf-8",
	"pdf":  "application/pdf",
	"txt":  "text/plain; charset=utf-8",
	"csv":  "text/csv; charset=utf-8",
	"json": "application/json",
}

// normFormat folds the spellings a model uses onto docFormats' keys.
func normFormat(f string) string {
	f = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(f), "."))
	switch f {
	case "markdown":
		return "md"
	case "htm":
		return "html"
	case "text", "plain":
		return "txt"
	}
	if _, ok := docFormats[f]; ok {
		return f
	}
	return ""
}

type createFileArgs struct {
	Filename string `json:"filename"`
	Name     string `json:"name"`
	Title    string `json:"title"`
	Path     string `json:"path"`
	Content  string `json:"content"`
	Format   string `json:"format"`
}

// parseCreateFileArgs resolves (filename, format, content) or an error message
// written for the MODEL, so it can fix the call.
func parseCreateFileArgs(args string) (name, format, content, msg string) {
	var a createFileArgs
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return "", "", "", `create_file needs a JSON object like {"filename":"notes.md","content":"..."} (optional "format": md, html, pdf, txt, csv or json).`
	}
	raw := strings.TrimSpace(firstNonEmpty(a.Filename, a.Name, a.Title, a.Path))
	format = normFormat(a.Format)
	if format == "" && a.Format != "" {
		return "", "", "", fmt.Sprintf("create_file cannot write format %q. Use md, html, pdf, txt, csv or json.", a.Format)
	}
	if format == "" {
		format = normFormat(filepath.Ext(raw))
	}
	if format == "" {
		format = "md"
	}
	if strings.TrimSpace(a.Content) == "" {
		return "", "", "", "create_file needs non-empty `content`."
	}
	if len(a.Content) > maxFileContent {
		return "", "", "", fmt.Sprintf("That content is too large (%d KB, the limit is %d KB). Split it or shorten it.", len(a.Content)>>10, maxFileContent>>10)
	}
	if format == "json" && !json.Valid([]byte(a.Content)) {
		return "", "", "", "The content is not valid JSON. Fix it and call create_file again."
	}
	return sanitizeFilename(raw, format), format, a.Content, ""
}

// sanitizeFilename keeps a model-chosen name safe to show, to put in a
// Content-Disposition header and to write to disk on Windows: base name only,
// no reserved or control characters, bounded length, and an extension that
// matches what the bytes are.
func sanitizeFilename(raw, format string) string {
	raw = strings.ReplaceAll(raw, "\\", "/")
	if i := strings.LastIndex(raw, "/"); i >= 0 {
		raw = raw[i+1:]
	}
	var b strings.Builder
	for _, r := range raw {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) || r == utf8.RuneError {
			continue
		}
		b.WriteRune(r)
	}
	name := b.String()
	// Drop the model's extension (whatever it was); the format's goes back on.
	if ext := filepath.Ext(name); normFormat(ext) != "" {
		name = strings.TrimSuffix(name, ext)
	}
	name = strings.Trim(name, " .")
	if r := []rune(name); len(r) > maxFileNameRune {
		name = strings.TrimRight(string(r[:maxFileNameRune]), " .")
	}
	// Windows reserves these device names whatever the extension.
	switch strings.ToUpper(name) {
	case "", "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		name = "document"
	}
	return name + "." + format
}

// storeDoc writes a created file into the user's media/doc dir and returns its
// ref. Same locking and naming rule as handlePlaygroundMediaUpload: content-hash
// name, written under p.mu so gcMedia never sees the gap.
func (p *Playground) storeDoc(user string, data []byte, ext string) (string, error) {
	return p.storeMedia(user, "doc", data, ext)
}

// storeMedia is storeDoc for any bucket under media/.
func (p *Playground) storeMedia(user, kind string, data []byte, ext string) (string, error) {
	sum := sha256.Sum256(data)
	name := hex.EncodeToString(sum[:8]) + "." + ext
	if !pgUserRe.MatchString(user) || !mediaNameRe.MatchString(name) {
		return "", errors.New("bad media name")
	}
	dir := filepath.Join(p.mediaDir(user), kind)
	path := filepath.Join(dir, name)
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, err := os.Stat(path); err == nil {
		now := time.Now()
		return "/api/media/" + kind + "/" + name, os.Chtimes(path, now, now)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", err
	}
	return "/api/media/" + kind + "/" + name, nil
}

// createFileName pulls the display name out of a create_file call for the busy
// label, before the call runs.
func createFileName(args string) string {
	var a createFileArgs
	_ = json.Unmarshal([]byte(args), &a)
	return strings.TrimSpace(firstNonEmpty(a.Filename, a.Name, a.Title, a.Path))
}

// dispatchFile runs one create_file call: (card label, result for the model,
// the file or nil). filesMade is this turn's count so far, for the cap.
func (tm *turnManager) dispatchFile(ctx context.Context, at *activeTurn, tc toolCall, filesMade int) (string, string, *turnFile) {
	if at.user == "" {
		return "file", "Files cannot be created in this turn (no signed-in user).", nil
	}
	if filesMade >= maxFilesPerTurn {
		return "file", fmt.Sprintf("File limit reached (%d per turn). Answer with the files already created.", maxFilesPerTurn), nil
	}
	name, format, content, msg := parseCreateFileArgs(tc.Args)
	if msg != "" {
		return "file", msg, nil
	}
	title := strings.TrimSuffix(name, filepath.Ext(name))
	var data []byte
	switch format {
	case "html":
		data = []byte(docrender.EnsureDocument(content, title))
	case "pdf":
		doc := content
		if !docrender.LooksLikeHTML(content) {
			var err error
			if doc, err = docrender.MarkdownToHTML(content, title); err != nil {
				return name, "Could not render the PDF: " + err.Error(), nil
			}
		} else {
			doc = docrender.EnsureDocument(content, title)
		}
		pdf, err := docrender.PDF(ctx, doc)
		if errors.Is(err, docrender.ErrNoBrowser) {
			return name, "PDF output is unavailable on this server (no Chromium-based browser installed). Create the file as html or md instead.", nil
		}
		if errors.Is(err, docrender.ErrNoSandbox) {
			return name, "PDF output is unavailable on this server (the browser cannot run sandboxed here). Create the file as html or md instead.", nil
		}
		if err != nil {
			// The caller checks ctx.Err() and abandons the turn; this text is
			// only ever read when the render itself failed.
			return name, "Could not render the PDF: " + err.Error(), nil
		}
		data = pdf
	default:
		data = []byte(content)
	}
	ref, err := tm.pg.storeDoc(at.user, data, format)
	if err != nil {
		return name, "Could not save the file: " + err.Error(), nil
	}
	f := &turnFile{Name: name, URL: ref, Format: format, Mime: docFormats[format], Size: len(data)}
	return name, fmt.Sprintf(
		"Created %s (%s, %s). It is attached under your reply, where the user can open or copy it. Do not paste its contents again; say in a sentence what it contains.",
		name, strings.ToUpper(format), humanSize(len(data))), f
}

func humanSize(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}
