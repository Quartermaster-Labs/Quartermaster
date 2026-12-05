package server

import (
	"os"
	"reflect"
	"strings"
	"testing"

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
