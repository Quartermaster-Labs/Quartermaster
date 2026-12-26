// Package scheduler contains the request-scheduling strategies used by the
// router's baseRouter. A Scheduler owns the queue, in-flight tracking, and the
// decision tree for when to start a swap versus queue a request. The baseRouter
// owns the channels, run loop, and process machinery, and exposes the
// side-effects a scheduler needs through the Effects interface.
//
// Splitting these apart lets the scheduling strategy be swapped out
// independently of both the process machinery (baseRouter) and the eviction
// policy (Swapper). FIFO is the first and currently only implementation.
package scheduler

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/config"
	"github.com/quartermaster-labs/quartermaster/internal/logmon"
	"github.com/quartermaster-labs/quartermaster/internal/process"
	"github.com/quartermaster-labs/quartermaster/internal/shared"
)

// ErrModelNotFound is granted to callers whose model is not handled by this
// router. It is an alias for shared.ErrNoLocalModelFound.
var ErrModelNotFound = shared.ErrNoLocalModelFound

// Swapper is the eviction policy: it decides which running models must be
// stopped before a target can serve. It is orthogonal to the scheduling
// strategy — any Scheduler works with any Swapper.
type Swapper interface {
	// EvictionFor returns running model IDs that must be stopped before
	// target can serve. running is the complete set the scheduler considers
	// live: every process that is not stopped, unioned with the targets of
	// in-flight swaps the scheduler has already committed to (which are not yet
	// visible in process state). The planner does not inspect process state
	// itself. Pure decision; must not log.
	EvictionFor(target string, running []string) []string

	// OnSwapStart runs once at the start of every swap, with the same running
	// set EvictionFor was given for this decision. Planners may log their
	// decision here at whatever verbosity they choose.
	OnSwapStart(target string, running []string)
}

// Scheduler decides what happens to each event the router's run loop receives.
// All methods run on that single run-loop goroutine, so implementations need no
// internal locking for their own state.
type Scheduler interface {
	// OnRequest handles one incoming ServeHTTP request.
	OnRequest(req HandlerReq)
	// OnCancel handles a request whose client has disconnected before it was
	// granted. The scheduler must remove the request from its queue and from
	// any in-flight swap's waiters so it never triggers a model load or grant
	// for a caller that is no longer there.
	OnCancel(req HandlerReq)
	// OnSwapDone handles a swap goroutine reporting completion.
	OnSwapDone(ev SwapDone)
	// OnServeDone handles a tracked ServeHTTP finishing (in-flight decrement).
	OnServeDone(ev ServeDoneEvent)
	// OnLease acquires or releases a job lease: an in-flight count held by work
	// that outlives the HTTP request which started it (sd-server's async video
	// jobs). While a lease is held the model counts as busy for eviction, for
	// co-resident spawns, and for the idle-grace hold, exactly as a served
	// request does. Every acquire MUST be matched by a release or the model is
	// pinned for the life of the process.
	OnLease(ev LeaseEvent)
	// OnWake handles a timer the scheduler asked for via Effects.Wake. It
	// exists so a decision that is deferred until a WALL-CLOCK moment (a hold
	// expiring, a waiter running out of patience) is re-examined even when no
	// other event happens to arrive.
	OnWake()
	// Outlook says what one more request for model would meet now, without
	// making one. False when this router does not handle the model.
	Outlook(model string) (Outlook, bool)
	// OnUnload reconciles scheduler state for an unload, stops the targeted
	// processes via Effects, and drains the queue. It must block until the
	// targeted processes have stopped.
	OnUnload(targets []string, timeout time.Duration, reason process.StopReason)
	// OnShutdown grants err to every waiter the scheduler still holds (active
	// swap waiters and queued requests). Process teardown is the baseRouter's
	// responsibility.
	OnShutdown(err error)

	// ApplyConfig live-swaps the config-derived inputs (eviction planner,
	// per-model concurrency limits, image-model set, and scheduler settings)
	// from a reloaded config, WITHOUT disturbing in-flight state (active swaps,
	// queued requests, in-flight counts). Runs on the router's single run
	// goroutine, so it needs no locking.
	ApplyConfig(conf config.Config, planner Swapper)
}

// Effects is implemented by the baseRouter. The scheduler calls back through it
// for every side-effect: inspecting process state, launching swaps, responding
// to callers, and stopping processes.
type Effects interface {
	// ModelState returns the current state of a model's process. ok is false
	// when the model is not handled by this router.
	ModelState(modelID string) (process.ProcessState, bool)
	// RunningModels returns the state of every process that is not stopped or
	// shut down, keyed by model ID. The scheduler uses it to build the running
	// set it hands the Swapper.
	RunningModels() map[string]process.ProcessState
	// StartSwap launches the swap goroutine for modelID, stopping evict first.
	StartSwap(modelID string, evict []string)
	// AbortSwap stops an in-flight swap's target process so its load does not
	// run to completion. Best-effort and asynchronous: it makes the swap
	// goroutine's WaitReady return an error, which arrives as a SwapDone. The
	// scheduler uses it to cancel an abandoned load (one whose waiters all left)
	// when a queued request needs that model's slot.
	AbortSwap(modelID string)
	// GrantError responds to a caller with an error.
	GrantError(req HandlerReq, err error)
	// GrantServe hands a caller the wrapped handler for modelID and reports
	// whether the caller was still there to receive it. The scheduler bumps
	// its in-flight count only when this returns true.
	GrantServe(req HandlerReq, modelID string) bool
	// StopProcesses stops the named processes in parallel and blocks until all
	// have stopped, passing reason to each process's pre-stop hook. Unknown IDs
	// are skipped.
	StopProcesses(timeout time.Duration, reason process.StopReason, ids []string)
	// Wake asks for an OnWake callback on the run loop after d. Must be
	// non-blocking (the scheduler calls it from the run loop itself) and may
	// coalesce overlapping requests into one callback.
	Wake(d time.Duration)
}

// New returns a Scheduler selected by conf.Routing.Scheduler.Use, configured
// from conf and bound to the given planner and effects. Currently only "fifo"
// (the default) is supported.
func New(conf config.Config, name string, logger *logmon.Monitor, planner Swapper, eff Effects) (Scheduler, error) {
	use := conf.Routing.Scheduler.Use
	if use == "" {
		use = "fifo"
	}
	switch use {
	case "fifo":
		return NewFIFO(name, logger, planner, conf.Routing.Scheduler.Settings.Fifo, conf.Models, eff), nil
	default:
		return nil, fmt.Errorf("unsupported scheduler type: %q", use)
	}
}

// HandlerReq is one in-flight ServeHTTP request waiting for a routing decision.
type HandlerReq struct {
	Model      string
	Ctx        context.Context
	Respond    chan HandlerResp
	PositionCh chan int

	// Arrived is when ServeHTTP received this request. Patience is measured
	// from here, so time spent queued for ANY reason counts against it.
	Arrived time.Time

	// Hold is the idle-grace window this caller wants applied to its model once
	// this request completes (X-QM-Hold-Ms). A client that knows it is mid-loop
	// can ask for exactly as long as its tool calls take. 0 = unset (use the
	// configured default), negative = explicitly none.
	Hold time.Duration

	// Patience is how long this caller tolerates waiting behind another model's
	// hold (X-QM-Patience-Ms). 0 = unset (configured default), negative = none,
	// i.e. this request ignores holds entirely. The playground sets a short one
	// so a background agent loop cannot make an interactive turn look hung.
	Patience time.Duration

	// Conv is the conversation this request belongs to (X-Conversation-Id), ""
	// when the client names none. A hold protects a conversation's next round
	// from OTHER callers, so a request of the very conversation that armed it
	// does not wait behind it: a chat that asks for a picture between two rounds
	// would otherwise queue behind its own reservation.
	Conv string
}

// Outlook is what one more request for a model would meet right now. It is how a
// request that several machines could take is given to the right one.
type Outlook struct {
	Ready   bool // loaded, and nothing in the way of using it
	Loading bool // a load of it has started
	Busy    int  // requests it is working on
	Waiting int  // requests waiting for it
	Slots   int  // how many its engine works on at once
	// Evicts are the running models a load would stop.
	Evicts []string
	// Blocked: a load would first have to wait for another model's work, or for
	// the time that model is held for its conversation.
	Blocked bool
}

// HandlerResp is the routing decision returned to a HandlerReq's caller: either
// a handler to serve with, or an error.
type HandlerResp struct {
	HandleFunc http.HandlerFunc
	Err        error
}

// SwapDone is reported by a swap goroutine when its target is ready (or failed).
type SwapDone struct {
	ModelID string
	Err     error
}

// ServeDoneEvent is reported when a tracked ServeHTTP handler returns.
type ServeDoneEvent struct {
	ModelID string
}

// LeaseEvent acquires (Acquire true) or releases a job lease on a model. See
// Scheduler.OnLease.
type LeaseEvent struct {
	ModelID string
	Acquire bool
}
