package server

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/autogen"
	"github.com/quartermaster-labs/quartermaster/internal/config"
)

// The editor's kv and draft-token knobs land in the derived run config, and a
// draft count outranks the 3 QM sets for the MTP head.
func TestDeriveStrataConfig_KvAndSpec(t *testing.T) {
	raw, err := os.ReadFile(recordedStrataRunConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		sc   config.StrataConfig
		kv   string
		spec string
	}{
		{"mtp+spec", config.StrataConfig{Source: "x", MTP: "D:/m/mtp-rt", Spec: 5, Kv: "fp16"}, "fp16", "5"},
		{"no head", config.StrataConfig{Source: "x", Spec: 4, Kv: "q4_0"}, "q4_0", "4"},
		{"defaults", config.StrataConfig{Source: "x", MTP: "D:/m/mtp-rt"}, "int8", "3"},
	} {
		out, err := deriveStrataConfig(raw, tc.sc)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		args := engineArgs(t, decodeDerived(t, out))
		if v, _ := flagValue(args, "--kv"); v != tc.kv {
			t.Errorf("%s: --kv = %q, want %q in %v", tc.name, v, tc.kv, args)
		}
		if v, _ := flagValue(args, "--spec"); v != tc.spec {
			t.Errorf("%s: --spec = %q, want %q in %v", tc.name, v, tc.spec, args)
		}
		joined := strings.Join(args, " ") + " "
		if strings.Count(joined, "--kv ") != 1 || strings.Count(joined, "--spec ") != 1 {
			t.Errorf("%s: flag duplicated: %v", tc.name, args)
		}
	}
}

func TestEngineArgLines(t *testing.T) {
	got := engineArgLines([]string{"--kv", "int8", "--no-warmup", "--spec", "3", "--quiet"})
	want := []string{"--kv int8", "--no-warmup", "--spec 3", "--quiet"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// The preview tags each token: the serve line and every engine flag QM set are
// "generated", the form's text "custom", and a flag the run config already had
// "runconfig". The saved custom text is replaced by the form's, so the pane
// follows the typing.
func TestStrataPreviewOf_Provenance(t *testing.T) {
	saved := "E:/strata/strata.exe serve --host 127.0.0.1 --port 5800 --old-saved-flag"
	src := []byte(`{"args":["--kv","fp16","--no-warmup","--prefill","4096"]}`)
	der := []byte(`{"args":["--kv","fp16","--no-warmup","--prefill","auto:32768","--vram-reserve-mib","1152"]}`)
	p := strataPreviewOf(saved, " --log-level debug ", src, der)

	var got []string
	for _, tk := range p.Tokens {
		got = append(got, tk.Source+":"+tk.Text)
	}
	want := []string{
		"generated:E:/strata/strata.exe", "generated:serve", "generated:--host", "generated:127.0.0.1",
		"generated:--port", "generated:5800",
		"custom:--log-level", "custom:debug",
		"generated:--config <derived run config>",
		"runconfig:--kv fp16", "runconfig:--no-warmup",
		"generated:--prefill auto:32768", "generated:--vram-reserve-mib 1152",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tokens:\n got %q\nwant %q", got, want)
	}
	if p.Tokens[9].Section == "" || p.Tokens[10].Section != "" {
		t.Errorf("the section heading belongs on the first engine token only")
	}
	if p.Tokens[11].Knob != "--prefill" {
		t.Errorf("knob = %q, want --prefill", p.Tokens[11].Knob)
	}
	if strings.Contains(p.Effective, "--old-saved-flag") || !strings.Contains(p.Effective, "--log-level debug") {
		t.Errorf("effective must carry the form's text, not the saved one: %q", p.Effective)
	}
	if p.Custom != "--log-level debug" || strings.Contains(p.Generated, "--log-level") {
		t.Errorf("custom %q / generated %q", p.Custom, p.Generated)
	}
}

// Strata's custom text lands on the serve line and owns no knob, so a flag
// llama's table knows (-c) must not clear the context the editor set.
func TestApplyStrataOverrideDTO_CustomTextOwnsNothing(t *testing.T) {
	body := overrideDTO{Ctx: 131072, CustomArgs: "-c 4096"}
	var strata, llama autogen.Override
	applyStrataOverrideDTO(&strata, body)
	applyOverrideDTO(&llama, body)
	if strata.Ctx != 131072 || strata.CustomArgs != "-c 4096" {
		t.Errorf("strata: ctx %d, custom %q", strata.Ctx, strata.CustomArgs)
	}
	if llama.Ctx != 0 {
		t.Errorf("llama: -c must still own ctx, got %d", llama.Ctx)
	}
}
