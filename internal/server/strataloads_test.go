package server

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/autogen"
	"github.com/quartermaster-labs/quartermaster/internal/config"
	"github.com/quartermaster-labs/quartermaster/internal/event"
	"github.com/quartermaster-labs/quartermaster/internal/logmon"
	"github.com/quartermaster-labs/quartermaster/internal/process"
	"github.com/quartermaster-labs/quartermaster/internal/shared"
)

// strataLoadServer is a server whose one Strata model's log holds a real
// 0.1.74 load (32K ctx, int8 KV, no MTP, 9173 expert slots).
func strataLoadServer(t *testing.T, modelID string) (*Server, config.ModelConfig, string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "autogen", "testdata", "strata-load-0.1.74.log"))
	if err != nil {
		t.Fatal(err)
	}
	lg := logmon.NewWriter(io.Discard)
	lg.Write(raw)
	stub := newStubRouter([]string{modelID}, "")
	stub.loggers = map[string]*logmon.Monitor{modelID: lg}
	s := newTestServer(stub, nil)
	mc := config.ModelConfig{Strata: config.StrataConfig{
		Source: filepath.Join("..", "autogen", "testdata", "strata-run-config.json"),
	}}
	gen := filepath.Join(t.TempDir(), "generate.yaml")
	return s, mc, gen
}

func TestServer_StrataLoadRecorded(t *testing.T) {
	s, mc, gen := strataLoadServer(t, "strata-demo")
	s.recordStrataLoad(context.Background(), gen, "strata-demo", mc, strataSpawnRecord{freeMiB: 22800})

	loads := autogen.StrataLoadsFor(gen, strataRunModel(mc))
	if len(loads) != 1 {
		t.Fatalf("loads = %d, want 1", len(loads))
	}
	l := loads[0]
	if l.FreeAtSpawnMiB != 22800 || l.Slots != 9173 || l.Ctx != 32768 || l.EndFreeMiB != 3091 {
		t.Fatalf("load = %+v", l)
	}
}

// A Ready event files the load only when QM noted the spawn itself.
func TestServer_StrataLoadWatchNeedsSpawnRecord(t *testing.T) {
	s, mc, gen := strataLoadServer(t, "strata-demo")
	s.autogen = &AutogenAdmin{GeneratePath: gen}
	s.cfg.Store(&config.Config{Models: map[string]config.ModelConfig{"strata-demo": mc}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.watchStrataLoads(ctx)

	ready := shared.ProcessStateChangeEvent{ProcessName: "strata-demo", NewState: string(process.StateReady)}
	event.Emit(ready)
	time.Sleep(200 * time.Millisecond)
	if n := len(autogen.StrataLoadsFor(gen, strataRunModel(mc))); n != 0 {
		t.Fatalf("recorded %d loads without a spawn record", n)
	}

	s.noteStrataSpawn("strata-demo", mc, 22800.0/1024, true)
	event.Emit(ready)
	deadline := time.Now().Add(5 * time.Second)
	for {
		loads := autogen.StrataLoadsFor(gen, strataRunModel(mc))
		if len(loads) == 1 {
			if loads[0].FreeAtSpawnMiB != 22800 {
				t.Fatalf("free at spawn = %v, want 22800", loads[0].FreeAtSpawnMiB)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the load was never recorded")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, ok := s.strataSpawns.Load("strata-demo"); ok {
		t.Fatal("the spawn record outlived its load")
	}
}
