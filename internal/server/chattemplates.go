package server

import (
	"bytes"
	_ "embed"
	"os"
	"path/filepath"
)

// The chat templates quartermaster ships are embedded and written to disk at
// startup, because llama-server takes a template only as --chat-template-file.
// Before this the file lived only in the source tree, so enabling
// stableToolPrefix meant pointing a model at a repo or worktree path that a
// clean-up could delete.
//
// A model opts in with `chatTemplateFile: <InstallChatTemplates dir>/<name>`.
// The file is overwritten whenever the embedded copy differs, so it always
// matches the rewrite in this binary: a template that drifted from it could
// hide late tools from the model. Customize a COPY under another name, never
// this one.

//go:embed templates/muse-glimmer-stable-tools.jinja
var stableToolTemplate []byte

// StableToolTemplateName is the file name InstallChatTemplates writes the
// Muse Glimmer stable-tool-prefix template under.
const StableToolTemplateName = "muse-glimmer-stable-tools.jinja"

// InstallChatTemplates writes the embedded chat templates into dir, creating it
// when needed. A file already identical to the embedded copy is left untouched,
// so its mtime does not move on every start.
func InstallChatTemplates(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	p := filepath.Join(dir, StableToolTemplateName)
	if cur, err := os.ReadFile(p); err == nil && bytes.Equal(cur, stableToolTemplate) {
		return nil
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, stableToolTemplate, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
