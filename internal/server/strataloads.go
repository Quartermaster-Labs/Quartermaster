package server

// strataloads.go records each Strata load's VRAM measurement so autogen can
// fit the model's VRAM profile from it (autogen/strataload.go). The spawn hook
// notes QM's free-VRAM reading, the one figure the engine's log lacks; once the
// model is ready, the engine's log is read for the rest and the pair is filed
// in strata-loads.json beside the generate file. Recording only reads logs: it
// never loads anything itself.
//
// The figures are in the engine's own log FILE (the run config's "log"), not on
// the process's stdout: `strata serve` prints progress lines there ("filling
// the GPU's expert cache (7593 experts, ...)") and none of the lines the fit
// needs. The file is appended across every run, so the spawn notes its size and
// only what was written after that is read; otherwise a slow start would be
// filed with the previous run's figures. A run config with no "log" falls back
// to the process log.

import (
	"context"
	"fmt"
	"io"
	"os"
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
	// logPath is the engine's log file ("" when the run config names none) and
	// logFrom its size at spawn: this load's lines start there.
	logPath string
	logFrom int64
}

// noteStrataSpawn keeps the spawn-time reading for the load's recorder.
func (s *Server) noteStrataSpawn(modelID string, mc config.ModelConfig, freeGB float64, ok bool) {
	rec := strataSpawnRecord{logPath: strataRunModel(mc).Log}
	if ok {
		rec.freeMiB = freeGB * 1024
	}
	if rec.logPath != "" {
		if st, err := os.Stat(rec.logPath); err == nil {
			rec.logFrom = st.Size()
		}
	}
	s.strataSpawns.Store(modelID, rec)
}

// parseLoad reads this load's figures: from the engine log file past the
// spawn's offset, else from the process log. The file is tried first and loses
// to the process log whenever its new bytes hold no load, which covers a run
// config whose "log" is not where this engine writes. A file that shrank was
// rotated or truncated, so it is read from the start.
func (s *Server) parseLoad(modelID string, rec strataSpawnRecord) (autogen.StrataLoad, bool) {
	if rec.logPath != "" {
		if f, err := os.Open(rec.logPath); err == nil {
			from := rec.logFrom
			if st, err := f.Stat(); err == nil && st.Size() < from {
				from = 0
			}
			var raw []byte
			if _, err = f.Seek(from, io.SeekStart); err == nil {
				raw, err = io.ReadAll(f)
			}
			f.Close()
			if err == nil {
				if l, ok := autogen.ParseStrataLoadLog(string(raw)); ok {
					return l, true
				}
			}
		}
	}
	if logger, ok := s.local.ProcessLogger(modelID); ok {
		// The per-model log spans respawns; the parser reads the newest run.
		return autogen.ParseStrataLoadLog(string(logger.GetHistory()))
	}
	return autogen.StrataLoad{}, false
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
	deadline := time.Now().Add(strataLoadWait)
	var l autogen.StrataLoad
	for {
		var parsed bool
		l, parsed = s.parseLoad(modelID, rec)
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
