package autogen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/config"
)

func TestWriteAccess(t *testing.T) {
	var b strings.Builder
	writeAccess(&b, nil)
	writeAccess(&b, &Override{})
	if b.Len() != 0 {
		t.Fatalf("an untouched model must emit nothing, got %q", b.String())
	}
	base := Override{ListenPort: 1251, ConcurrencyLimit: 4}
	mergeAccess(&base, VariantSpec{ConcurrencyLimit: 2})
	writeAccess(&b, &base)
	if got, want := b.String(), "    listenPort: 1251\n    concurrencyLimit: 2\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	// audio.cpp writes a limit of its own; two would be a duplicate YAML key.
	b.Reset()
	writeAccess(&b, audioCppAccess(&base))
	if got := b.String(); strings.Contains(got, "concurrencyLimit") || !strings.Contains(got, "listenPort: 1251") {
		t.Fatalf("audio.cpp access = %q", got)
	}
}

// One switch, on the model, is enough; an explicit off in Settings still wins.
func TestSlotCache_OneSwitch(t *testing.T) {
	on, off := true, false
	meta := moeMtpMeta()
	row := GgufRow{ID: "m", BaseID: "m", FullPath: "/m/m.gguf"}
	for _, c := range []struct {
		master *bool
		want   bool
	}{{nil, true}, {&on, true}, {&off, false}} {
		s := Settings{TargetVramGB: 14, SlotCache: SlotCacheSettings{Enable: c.master}}
		s.applyDefaults()
		cmd, err := RenderSoloCmd(s, meta, row, Override{Ctx: 65536, SlotCache: &on})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(cmd, "--slot-save-path"); got != c.want {
			t.Errorf("master %v: --slot-save-path present = %v, want %v", c.master, got, c.want)
		}
		var b strings.Builder
		emitSlotCache(&b, s.SlotCache)
		if got := strings.Contains(b.String(), "enable: true"); got != c.want {
			t.Errorf("master %v: slotCache block enabled = %v, want %v", c.master, got, c.want)
		}
	}
}

// The preview is what the page calls "Final launch arguments", so it has to carry
// the files discovery pairs with the model.
func TestRenderSoloCmd_PairedFiles(t *testing.T) {
	s := Settings{TargetVramGB: 20}
	s.applyDefaults()
	row := GgufRow{ID: "m", BaseID: "m", FullPath: "/m/m.gguf", MmprojPath: "/m/mmproj.gguf", MmprojSizeGB: 1, NgramPath: "/m/ngram.gguf", NgramSizeGB: 38}
	render := func(ov Override) string {
		ov.Ctx = 32768
		cmd, err := RenderSoloCmd(s, moeMtpMeta(), row, ov)
		if err != nil {
			t.Fatal(err)
		}
		return cmd
	}
	cmd := render(Override{})
	for _, want := range []string{"--mmproj /m/mmproj.gguf", "--no-mmproj-offload", "--ple /m/ngram.gguf"} {
		if !strings.Contains(cmd, want) {
			t.Errorf("preview has no %q:\n%s", want, cmd)
		}
	}
	if strings.Contains(cmd, "--load-mode none") {
		t.Errorf("a streamed n-gram table needs mmap:\n%s", cmd)
	}
	if cmd := render(Override{Mmproj: "gpu"}); !strings.Contains(cmd, "--mmproj ") || strings.Contains(cmd, "--no-mmproj-offload") {
		t.Errorf("mmproj gpu:\n%s", cmd)
	}
	if cmd := render(Override{Mmproj: "none"}); strings.Contains(cmd, "--mmproj") {
		t.Errorf("mmproj none:\n%s", cmd)
	}
}

// The emitted keys have to load: config.LoadConfig is what reads them.
func TestWriteAccess_LoadsAsConfig(t *testing.T) {
	var b strings.Builder
	b.WriteString("models:\n  m:\n    cmd: llama-server --port ${PORT}\n")
	writeAccess(&b, &Override{ListenPort: 1251, ConcurrencyLimit: 3})
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if m := cfg.Models["m"]; m.ListenPort != 1251 || m.ConcurrencyLimit != 3 {
		t.Fatalf("listenPort %d, concurrencyLimit %d", m.ListenPort, m.ConcurrencyLimit)
	}
}
