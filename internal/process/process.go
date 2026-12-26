package process

import (
	"context"
	"net/http"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/config"
	"github.com/quartermaster-labs/quartermaster/internal/logmon"
)

type ProcessState string

const (
	StateStopped  ProcessState = ProcessState("stopped")
	StateStarting ProcessState = ProcessState("starting")
	StateReady    ProcessState = ProcessState("ready")
	StateStopping ProcessState = ProcessState("stopping")

	// process is shutdown and will not be restarted
	StateShutdown ProcessState = ProcessState("shutdown")
)

type Process interface {
	// Run starts the process blocks until the process is terminated.
	// The timeout parameter controls how long to wait for the process to get
	// to a ready state to process traffic
	Run(timeout time.Duration) error

	// WaitReady blocks until the process is ready to serve requests
	// or the context is cancelled. It returns nil when the process is ready
	WaitReady(context.Context) error

	// Stop blocks until the process has terminated. It returns nil when
	// the process terminated as expected (exit 0). Equivalent to
	// StopWithReason(StopManual, timeout).
	Stop(timeout time.Duration) error

	// StopWithReason is Stop, tagged with WHY the teardown is happening. The
	// reason is handed to the pre-stop hook, which uses it to decide whether
	// the shutdown is worth spending time on (see StopReason).
	StopWithReason(reason StopReason, timeout time.Duration) error

	// State returns the current state of the process
	// Note: this is a snapshot of the state at the time of the call
	// and may change at any time after the call returns.
	State() ProcessState

	// PID returns the OS pid of the live upstream process, or 0 when it is
	// not running. Used to tell our own llama-server children apart from
	// foreign ones when accounting GPU memory.
	PID() int

	// Inflight returns the current number of in-flight ServeHTTP calls this
	// process is handling. Cheap atomic read -- lets callers (e.g. the backend
	// metrics monitor) know a model's live request count without asking the
	// upstream itself.
	Inflight() int64

	// ServeHTTP forwards requests to the underlying process
	// Calling it when the process is not ready will result in a
	// 503 response with a body indicating it is a quartermaster-error
	ServeHTTP(http.ResponseWriter, *http.Request)

	// Logger returns the monitor that captures this process's stdout/stderr.
	Logger() *logmon.Monitor

	// SetPreStop installs a hook run once just before the process is torn down
	// (by TTL, eviction, or explicit Stop), while it is still serving. Used to
	// snapshot live state — e.g. persist the slot KV — before the upstream dies.
	// It is passed the reason for the teardown so it can skip work that is not
	// worth the delay (a hand-unloaded model nobody is waiting for).
	// Call once before serving; safe for concurrent set via atomic store.
	SetPreStop(fn func(StopReason))

	// SetPostStart installs a hook run once each time the process becomes Ready,
	// before any queued request is granted. Used to prime live state — e.g.
	// restore a saved slot KV — so the first forwarded request reuses it instead
	// of reprefilling. Call once before serving; safe for concurrent set.
	SetPostStart(fn func())

	// SetSpawnArgs installs a hook that rewrites the upstream argv at each spawn,
	// after sanitization and before exec. Used to re-derive GPU/CPU placement
	// from live free VRAM so a stale baked plan can't OOM. Returning an error
	// aborts the start (the caller refuses rather than crashing). nil hook = the
	// argv is used verbatim. Call once before serving; safe for concurrent set.
	SetSpawnArgs(fn func(args []string) ([]string, error))

	// SetConfig swaps the model config live (config reload). A running upstream
	// keeps serving under the config it spawned with; the new command/flags take
	// effect on the next spawn. Safe for concurrent set via atomic store.
	SetConfig(config.ModelConfig)

	// LaunchedCmd returns the actual argv the running upstream spawned with
	// (post argv-rewrite), joined by spaces, or "" when not running. This is what
	// the process is REALLY serving under — which, after a live SetConfig or a
	// spawn-time offload rewrite, differs from the current config command.
	LaunchedCmd() string

	// LastFailure says why the upstream last failed to load or quit on its own,
	// and is false once a later start has begun. A stop somebody asked for is
	// never a failure.
	LastFailure() (Failure, bool)
}

// Failure is one load that did not work, or one running upstream that quit.
type Failure struct {
	// Reason is the backend's own words where it left any.
	Reason string
	At     time.Time
	// Crashed: it had loaded and was serving when it quit.
	Crashed bool
}

// StopReason says why a process is being torn down. It exists so the pre-stop
// hook can tell a teardown the user is WAITING ON from one they will come back
// from: persisting a multi-gigabyte slot KV is worth a few seconds when the
// model is going to be needed again, and is pure dead time when the operator
// just pressed Unload.
type StopReason uint8

const (
	// StopManual is an operator-initiated unload (the Unload button / API), and
	// the zero value, so any caller that does not care gets the conservative
	// "somebody is watching this, don't dawdle" behaviour.
	StopManual StopReason = iota
	// StopTTL is the idle timer expiring on a model that was left loaded.
	StopTTL
	// StopEvict is an eviction to make room for a different model. The evicted
	// model did not choose to go: whoever was using it will be back, and will
	// pay a cold prefill for it.
	StopEvict
	// StopShutdown is the whole app going away.
	StopShutdown
	// StopConfig is a config reload dropping a model that no longer exists.
	StopConfig
)
