package scheduler

import (
	"io"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/config"
	"github.com/quartermaster-labs/quartermaster/internal/logmon"
	"github.com/quartermaster-labs/quartermaster/internal/process"
)

// What Outlook says has to be what OnRequest then does: Auto sends a request to a
// machine on the strength of it.
func TestFIFO_OutlookAgreesWithOnRequest(t *testing.T) {
	models := map[string]config.ModelConfig{
		"a": {Cmd: "llama-server -np 2"}, "b": {Cmd: "llama-server"},
		"pic": {Capabilities: config.ModelCapConfig{Out: []string{"image"}}},
	}
	evictA := map[string][]string{"b": {"a"}}
	for name, tc := range map[string]struct {
		states map[string]process.ProcessState
		evict  map[string][]string
		before func(*FIFO)
		want   Outlook // for b
	}{
		"nothing running":     {want: Outlook{Slots: 1}},
		"ready":               {states: map[string]process.ProcessState{"b": process.StateReady}, want: Outlook{Ready: true, Slots: 1}},
		"evicts an idle one":  {states: map[string]process.ProcessState{"a": process.StateReady}, evict: evictA, want: Outlook{Slots: 1, Evicts: []string{"a"}}},
		"loading":             {before: func(s *FIFO) { s.OnRequest(req("b")) }, want: Outlook{Loading: true, Waiting: 1, Slots: 1}},
		"another one is busy": {states: map[string]process.ProcessState{"a": process.StateReady}, evict: evictA, before: func(s *FIFO) { s.OnRequest(req("a")) }, want: Outlook{Slots: 1, Evicts: []string{"a"}, Blocked: true}},
		"another one is held": {states: map[string]process.ProcessState{"a": process.StateReady}, evict: evictA, before: func(s *FIFO) {
			s.OnRequest(req("a"))
			s.OnServeDone(ServeDoneEvent{ModelID: "a"})
		}, want: Outlook{Slots: 1, Evicts: []string{"a"}, Blocked: true}},
		"a picture is painting": {states: map[string]process.ProcessState{"pic": process.StateReady}, before: func(s *FIFO) { s.OnRequest(req("pic")) }, want: Outlook{Slots: 1, Blocked: true}},
	} {
		t.Run(name, func(t *testing.T) {
			eff := newFakeEffects()
			for id := range models {
				eff.states[id] = process.StateStopped
			}
			for id, st := range tc.states {
				eff.states[id] = st
			}
			s := NewFIFO("test", logmon.NewWriter(io.Discard), &stubPlanner{evict: tc.evict},
				config.FifoConfig{HoldMs: intp(10_000), PatienceMs: intp(300_000)}, models, eff)
			if tc.before != nil {
				tc.before(s)
			}
			got, ok := s.Outlook("b")
			if !ok || got.Ready != tc.want.Ready || got.Loading != tc.want.Loading || got.Blocked != tc.want.Blocked ||
				got.Waiting != tc.want.Waiting || got.Slots != tc.want.Slots || len(got.Evicts) != len(tc.want.Evicts) {
				t.Fatalf("Outlook = %+v, want %+v", got, tc.want)
			}
			queued := len(s.queued)
			s.OnRequest(req("b"))
			if waits := len(s.queued) > queued; waits != got.Blocked {
				t.Fatalf("OnRequest queued it: %v, Outlook said blocked: %v", waits, got.Blocked)
			}
		})
	}

	eff := newFakeEffects()
	eff.states["a"] = process.StateReady
	s := NewFIFO("test", logmon.NewWriter(io.Discard), &stubPlanner{}, config.FifoConfig{}, models, eff)
	s.OnRequest(req("a"))
	if o, _ := s.Outlook("a"); o.Busy != 1 || o.Slots != 2 {
		t.Fatalf("one of two slots in use, got %+v", o)
	}
	if _, ok := s.Outlook("nobody"); ok {
		t.Fatal("an unknown model has no outlook")
	}
}
