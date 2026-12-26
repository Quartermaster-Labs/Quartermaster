package server

import (
	"testing"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/config"
	"github.com/quartermaster-labs/quartermaster/internal/process"
)

func TestModelStatus_Failure(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_123)
	local := newStubRouter([]string{"bad", "good"}, "")
	local.failures = map[string]process.Failure{"bad": {Reason: "cudaMalloc failed: out of memory", At: at, Crashed: true}}
	s := newTestServer(local, newStubRouter(nil, ""))
	s.cfg.Store(&config.Config{Models: map[string]config.ModelConfig{"bad": {}, "good": {}}})

	models := s.modelStatus()
	got := map[string]*apiFailure{}
	for _, m := range models {
		got[m.Id] = m.Failure
	}
	want := apiFailure{Reason: "cudaMalloc failed: out of memory", At: 1_700_000_000_123, Crashed: true}
	if got["bad"] == nil || *got["bad"] != want {
		t.Fatalf("bad: failure = %+v, want %+v", got["bad"], want)
	}
	if got["good"] != nil {
		t.Fatalf("good: failure = %+v, want none", got["good"])
	}

	hideFailures(models)
	for _, m := range models {
		if m.Failure != nil {
			t.Fatalf("%s: failure still there for a caller that is not an admin", m.Id)
		}
	}
}
