package autogen

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

// A chatTemplateFile override names a file outside the models tree, so nothing
// keeps it alive when its folder is cleaned up. llama-server treats a missing
// --chat-template-file as fatal ("failed to open file"), which turned a deleted
// .jinja into a model that would not start at all. The template is optional: the
// gguf carries its own baked one. So a missing file is dropped from the launch,
// the model runs its baked template, and the regen logs a warning naming it.
//
// Save-time validation (server/configapi.go chatTemplateErr) still rejects a
// path that does not exist when the user types it; this covers the file that
// existed then and was removed later.

// liveChatTemplate is the override's chat template path when it names an
// existing regular file, else "" (unset, or missing on disk).
func liveChatTemplate(ov *Override) string {
	if ov == nil {
		return ""
	}
	p := strings.TrimSpace(ov.ChatTemplateFile)
	if p == "" || !regularFile(p) {
		return ""
	}
	return p
}

func regularFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

// chatTemplateRefs lists every chatTemplateFile the generate file names (model
// rows, their variants, and the fleet default variants), deduplicated and
// sorted, with the owner each one is reported under.
func chatTemplateRefs(gf GenerateFile) []chatTemplateRef {
	seen := map[string]int{}
	var refs []chatTemplateRef
	add := func(owner, path string) {
		path = strings.TrimSpace(path)
		if path == "" || strings.EqualFold(path, NoneSentinel) {
			return
		}
		if i, ok := seen[path]; ok {
			refs[i].owners = append(refs[i].owners, owner)
			return
		}
		seen[path] = len(refs)
		refs = append(refs, chatTemplateRef{path: path, owners: []string{owner}})
	}
	for _, ov := range gf.Overrides {
		add(ov.Match, ov.ChatTemplateFile)
		for _, v := range ov.Variants {
			add(ov.Match+" ("+v.Name+")", v.ChatTemplateFile)
		}
	}
	for _, v := range gf.Settings.DefaultVariants {
		add("default variant "+v.Name, v.ChatTemplateFile)
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].path < refs[j].path })
	return refs
}

type chatTemplateRef struct {
	path   string
	owners []string
}

// chatTemplateHashInput folds whether each referenced template exists into the
// inputs hash: deleting (or restoring) one changes the emitted command, so it
// has to trigger a regen the same way a gguf appearing does. The file lives
// outside the models walk, which is why it needs its own term.
func chatTemplateHashInput(gf GenerateFile) []byte {
	var b strings.Builder
	for _, r := range chatTemplateRefs(gf) {
		fmt.Fprintf(&b, "%s\x00%t\n", r.path, regularFile(r.path))
	}
	return []byte(b.String())
}

// missingChatTemplateWarnings is one log line per referenced template that is
// not on disk, naming the models that fall back to their baked template.
func missingChatTemplateWarnings(gf GenerateFile) []string {
	var out []string
	for _, r := range chatTemplateRefs(gf) {
		if regularFile(r.path) {
			continue
		}
		out = append(out, fmt.Sprintf("chat template %s not found: %s launch with the gguf's built-in template instead",
			r.path, strings.Join(r.owners, ", ")))
	}
	return out
}

// StableToolTemplateMarker is the comment tag that identifies a chat template
// written for the stableToolPrefix feature (internal/server/templates).
const StableToolTemplateMarker = "qm:stable-tool-prefix"

// stableToolPrefixOn reports whether a model's stableToolPrefix should reach
// the config: the override asks for it AND its live chat template is one that
// knows defer_loading / tool_reference. Anything else would make the rewrite
// hide late tools from the model, so the switch is silently ignored there.
func stableToolPrefixOn(ov *Override) bool {
	if ov == nil || !ov.StableToolPrefix {
		return false
	}
	p := liveChatTemplate(ov)
	if p == "" {
		return false
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, 1<<20))
	return err == nil && strings.Contains(string(buf), StableToolTemplateMarker)
}
