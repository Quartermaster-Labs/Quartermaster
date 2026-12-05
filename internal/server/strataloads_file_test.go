package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/autogen"
	"github.com/quartermaster-labs/quartermaster/internal/config"
)

// A run config with a "log" is measured from that file, and only from what
// was written after the spawn: the file holds every earlier run too.
func TestServer_StrataLoadFromEngineLogFile(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "strata-demo.log")
	older, err := os.ReadFile(filepath.Join("..", "autogen", "testdata", "strata-load-0.1.74.log"))
	if err != nil {
		t.Fatal(err)
	}
	newer, err := os.ReadFile(filepath.Join("..", "autogen", "testdata", "strata-load-0.1.74-mtp.log"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath, older, 0o644); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join("..", "autogen", "testdata", "strata-run-config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	doc["log"] = "strata-demo.log" // relative: resolved against the run config's folder
	rc, _ := json.Marshal(doc)
	source := filepath.Join(dir, "strata-demo.json")
	if err := os.WriteFile(source, rc, 0o644); err != nil {
		t.Fatal(err)
	}
	mc := config.ModelConfig{Strata: config.StrataConfig{Source: source}}

	// No process logger at all: the file is the only source.
	s := newTestServer(newStubRouter([]string{"strata-demo"}, ""), nil)
	s.noteStrataSpawn("strata-demo", mc, 21.0, true)
	v, _ := s.strataSpawns.Load("strata-demo")
	rec := v.(strataSpawnRecord)
	if rec.logPath != logPath || rec.logFrom != int64(len(older)) {
		t.Fatalf("spawn record = %+v", rec)
	}

	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.Write(newer)
	f.Close()

	gen := filepath.Join(dir, "generate.yaml")
	s.recordStrataLoad(context.Background(), gen, "strata-demo", mc, rec)
	loads := autogen.StrataLoadsFor(gen, strataRunModel(mc))
	if len(loads) != 1 || loads[0].Slots != 7593 || loads[0].FreeAtSpawnMiB != 21.0*1024 || !loads[0].MTP {
		t.Fatalf("loads = %+v", loads)
	}
}
