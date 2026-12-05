package server

// strataloads.go records each Strata load's VRAM measurement so autogen can
// fit the model's VRAM profile from it (autogen/strataload.go). The spawn hook
// notes QM's free-VRAM reading, the one figure the engine's log lacks; once the
// model is ready, the engine's log is read for the rest and the pair is filed
// in strata-loads.json beside the generate file. Recording only reads logs: it
// never loads anything itself.

import (
	"context"
	"fmt"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/autogen"
	"github.com/quartermaster-labs/quartermaster/internal/config"
	"github.com/quartermaster-labs/quartermaster/internal/event"
	"github.com/quartermaster-labs/quartermaster/internal/process"
	"github.com/quartermaster-labs/quartermaster/internal/shared"
)

const (
	// The engine logs its last VRAM figure ("N MiB of VRAM free with everything
	// loaded") around readiness, so the log is re-read until it shows. A load
	// that never prints it is filed without it after strataLoadWait.
	strataLoadPoll = 3 * time.Second
	strataLoadWait = 3 * time.Minute
)

// strataSpawnRecord is what QM knew when it spawned a Strata model.
type strataSpawnRecord struct {
	// freeMiB is the free VRAM it read, 0 when the perf monitor had none.
	freeMiB float64
}

// noteStrataSpawn keeps the spawn-time reading for the load's recorder.
func (s *Server) noteStrataSpawn(modelID string, freeGB float64, ok bool) {
	rec := strataSpawnRecord{}
	if ok {
		rec.freeMiB = freeGB * 1024
	}
	s.strataSpawns.Store(modelID, rec)
}

// watchStrataLoads records every Strata model that becomes ready after QM
// spawned it with a derived run config. It runs for the server's lifetime.
func (s *Server) watchStrataLoads(ctx context.Context) {
	unsub := event.On(func(e shared.ProcessStateChangeEvent) {
		if e.NewState != string(process.StateReady) {
			return
		}
		gen := s.autogen
		mc, ok := s.config().Models[e.ProcessName]
		if gen == nil || !ok || mc.Strata.Empty() {
			return
		}
		// No record: the argv named its own --config, so the launch is not ours
		// to measure.
		v, ok := s.strataSpawns.LoadAndDelete(e.ProcessName)
		if !ok {
			return
		}
		go s.recordStrataLoad(ctx, gen.GeneratePath, e.ProcessName, mc, v.(strataSpawnRecord))
	})
	go func() {
		<-ctx.Done()
		unsub()
	}()
}

func (s *Server) recordStrataLoad(ctx context.Context, generatePath, modelID string, mc config.ModelConfig, rec strataSpawnRecord) {
	logger, ok := s.local.ProcessLogger(modelID)
	if !ok {
		return
	}
	deadline := time.Now().Add(strataLoadWait)
	var l autogen.StrataLoad
	for {
		// The per-model log spans respawns; the parser reads the newest run.
		var parsed bool
		l, parsed = autogen.ParseStrataLoadLog(string(logger.GetHistory()))
		if parsed && l.EndFreeMiB > 0 {
			break
		}
		if time.Now().After(deadline) {
			if !parsed {
				s.proxylog.Debugf("<%s> strata: no expert cache figures in the log, load not measured", modelID)
				return
			}
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(strataLoadPoll):
		}
	}
	l.FreeAtSpawnMiB = rec.freeMiB
	got, err := autogen.RecordStrataLoad(generatePath, strataRunModel(mc), l)
	if err != nil {
		s.proxylog.Warnf("<%s> strata: saving the load measurement: %v", modelID, err)
		return
	}
	pred := "no prediction yet"
	if got.PredictedSlots > 0 {
		pred = fmt.Sprintf("predicted %d", got.PredictedSlots)
	}
	s.proxylog.Infof("<%s> strata: load measured: %d expert slots at %d ctx, kv %s, mtp %v (%s)",
		modelID, got.Slots, got.Ctx, got.Kv, got.MTP, pred)
}
