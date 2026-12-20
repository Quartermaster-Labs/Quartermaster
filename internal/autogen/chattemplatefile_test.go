package autogen

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Deleting a referenced template has to change the inputs hash, or a running
// QM keeps the stale launch line (and the model keeps failing) until something
// unrelated forces a regen. Restoring it has to change it back.
func TestChatTemplateHashInput_TracksExistence(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sharp.jinja")
	if err := os.WriteFile(p, []byte("{{ messages }}"), 0o644); err != nil {
		t.Fatal(err)
	}
	gf := GenerateFile{Overrides: []Override{{Match: "m", ChatTemplateFile: p}}}

	present := chatTemplateHashInput(gf)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	missing := chatTemplateHashInput(gf)
	if bytes.Equal(present, missing) {
		t.Fatal("hash input must change when the template is deleted")
	}
	if err := os.WriteFile(p, []byte("{{ messages }}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(chatTemplateHashInput(gf), present) {
		t.Fatal("hash input must return to its old value when the template is restored")
	}
	if len(chatTemplateHashInput(GenerateFile{Overrides: []Override{{Match: "m"}}})) != 0 {
		t.Fatal("no template set => no hash term (a config without one is byte-identical)")
	}
}

// One warning per missing file, naming every model and variant that pointed
// at it; present files, "none" and unset fields say nothing.
func TestMissingChatTemplateWarnings(t *testing.T) {
	dir := t.TempDir()
	here := filepath.Join(dir, "here.jinja")
	if err := os.WriteFile(here, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(dir, "gone.jinja")
	gf := GenerateFile{Overrides: []Override{
		{Match: "a", ChatTemplateFile: gone, Variants: []VariantSpec{{Name: "vision", ChatTemplateFile: NoneSentinel}}},
		{Match: "b", ChatTemplateFile: here, Variants: []VariantSpec{{Name: "chat", ChatTemplateFile: gone}}},
		{Match: "c"},
	}}
	w := missingChatTemplateWarnings(gf)
	if len(w) != 1 {
		t.Fatalf("want 1 warning, got %q", w)
	}
	if !strings.Contains(w[0], gone) || !strings.Contains(w[0], "a, b (chat)") {
		t.Errorf("warning must name the file and both owners: %q", w[0])
	}
}

// A directory is not a template: llama-server cannot open it either.
func TestLiveChatTemplate_DirectoryIsMissing(t *testing.T) {
	if got := liveChatTemplate(&Override{ChatTemplateFile: t.TempDir()}); got != "" {
		t.Errorf("directory must not be emitted, got %q", got)
	}
}

func TestStableToolPrefixOn_gate(t *testing.T) {
	dir := t.TempDir()
	marked := filepath.Join(dir, "marked.jinja")
	plain := filepath.Join(dir, "plain.jinja")
	if err := os.WriteFile(marked, []byte("{#- "+StableToolTemplateMarker+" v1 -#}\nhi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plain, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		ov   *Override
		want bool
	}{
		{"nil", nil, false},
		{"on with marked template", &Override{StableToolPrefix: true, ChatTemplateFile: marked}, true},
		{"flag off", &Override{ChatTemplateFile: marked}, false},
		{"stock template", &Override{StableToolPrefix: true, ChatTemplateFile: plain}, false},
		{"no template", &Override{StableToolPrefix: true}, false},
		{"template missing", &Override{StableToolPrefix: true, ChatTemplateFile: filepath.Join(dir, "gone.jinja")}, false},
	}
	for _, c := range cases {
		if got := stableToolPrefixOn(c.ov); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}
