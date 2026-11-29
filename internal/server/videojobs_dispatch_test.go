package server

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/process"
)

// countingRouter records how many requests reached the local router, which is
// the thing that loads a model on demand.
type countingRouter struct {
	*stubRouter
	served atomic.Int32
}

func (c *countingRouter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.served.Add(1)
	c.stubRouter.ServeHTTP(w, r)
}

// The watcher's poll must never load the model it is watching. After a
// force-unload the job is gone with its process; forwarding the poll anyway
// made the router spawn a fresh sd-server (seen live: unload at 14:23:19, a new
// idle process "ready" at 14:23:20) that then sat on VRAM until its TTL.
func TestProxyManager_VideoJobPollDoesNotLoadModel(t *testing.T) {
	for _, tc := range []struct {
		name    string
		running map[string]process.ProcessState
		wantOK  bool
		served  int32
	}{
		{"ready", map[string]process.ProcessState{"h3": process.StateReady}, true, 1},
		{"unloaded", nil, false, 0},
		{"stopping", map[string]process.ProcessState{"h3": process.StateStopping}, false, 0},
		{"respawning", map[string]process.ProcessState{"h3": process.StateStarting}, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			local := &countingRouter{stubRouter: newStubRouter([]string{"h3"}, `{"id":"job_1","status":"generating"}`)}
			local.running = tc.running
			s := &Server{local: local, peer: newStubRouter(nil, ""), shutdownCtx: context.Background()}
			job := &videoJob{id: "job_1", modelID: "h3", model: "h3"}

			code, _, ok := s.pollVideoJob(job)
			if ok != tc.wantOK {
				t.Errorf("ok = %t (code %d), want %t", ok, code, tc.wantOK)
			}
			if got := local.served.Load(); got != tc.served {
				t.Errorf("requests reaching the router = %d, want %d", got, tc.served)
			}
		})
	}
}
