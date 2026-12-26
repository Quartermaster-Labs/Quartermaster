package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/apppaths"
	"github.com/quartermaster-labs/quartermaster/internal/autogen"
	"github.com/quartermaster-labs/quartermaster/internal/backends"
	"github.com/quartermaster-labs/quartermaster/internal/config"
	"github.com/quartermaster-labs/quartermaster/internal/event"
	"github.com/quartermaster-labs/quartermaster/internal/link"
	"github.com/quartermaster-labs/quartermaster/internal/logmon"
	"github.com/quartermaster-labs/quartermaster/internal/perf"
	"github.com/quartermaster-labs/quartermaster/internal/priority"
	"github.com/quartermaster-labs/quartermaster/internal/process"
	"github.com/quartermaster-labs/quartermaster/internal/server"
	"github.com/quartermaster-labs/quartermaster/internal/shared"
	"github.com/quartermaster-labs/quartermaster/internal/update"
	"github.com/quartermaster-labs/quartermaster/internal/watcher"
)

var (
	version = "0"
	commit  = "abcd1234"
	date    = "unknown"
)

const shutdownTimeout = 30 * time.Second

// logTimeFormats maps the cfg.LogTimeFormat value to a Go time layout.
// An unset value means "clock" (see logTimeFormat below) and "none" turns the
// timestamp off; an unrecognised value also yields "" — no timestamp prefix.
var logTimeFormats = map[string]string{
	"clock":       "15:04:05",
	"none":        "",
	"ansic":       time.ANSIC,
	"unixdate":    time.UnixDate,
	"rubydate":    time.RubyDate,
	"rfc822":      time.RFC822,
	"rfc822z":     time.RFC822Z,
	"rfc850":      time.RFC850,
	"rfc1123":     time.RFC1123,
	"rfc1123z":    time.RFC1123Z,
	"rfc3339":     time.RFC3339,
	"rfc3339nano": time.RFC3339Nano,
	"kitchen":     time.Kitchen,
	"stamp":       time.Stamp,
	"stampmilli":  time.StampMilli,
	"stampmicro":  time.StampMicro,
	"stampnano":   time.StampNano,
}

// logTimeFormat resolves the configured timestamp layout. A log without times
// can't answer "how long did that swap take" or "was that before or after I
// hit send", so an unset value gets a wall clock rather than nothing; set
// logTimeFormat to "none" for the old bare lines.
func logTimeFormat(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return logTimeFormats["clock"]
	}
	return logTimeFormats[name]
}

// listenerAddrsChanged reports whether two configs declare a different set of
// listen addresses. The bound sockets are fixed at startup, so a change means
// the operator must restart to (un)bind them; a live config apply can't.
func listenerAddrsChanged(a, b config.Config) bool {
	as, bs := a.ListenerAddrs(), b.ListenerAddrs()
	if len(as) != len(bs) {
		return true
	}
	set := make(map[string]bool, len(as))
	for _, x := range as {
		set[x] = true
	}
	for _, y := range bs {
		if !set[y] {
			return true
		}
	}
	return false
}

func main() {
	// First, so that every child this process ever starts inherits the result.
	// Reported further down, once the log file is open.
	raised, raiseErr := priority.Raise()

	flagConfig := flag.String("config", "", "path to config file (required)")
	flagListen := flag.String("listen", "", "listen address (default :8080 or :8443 for TLS)")
	flagCertFile := flag.String("tls-cert-file", "", "TLS certificate file")
	flagKeyFile := flag.String("tls-key-file", "", "TLS key file")
	flagVersion := flag.Bool("version", false, "show version and exit")
	flagWatchConfig := flag.Bool("watch-config", false, "reload config on file change")
	flagGenerate := flag.String("generate", "", "path to autogen control file (settings + overrides); generates -config from local GGUFs on startup (hash-gated)")
	flagNoGenerate := flag.Bool("no-generate", false, "never (re)generate the -config file from -generate; load whatever config is already on disk")
	flagModelsDir := flag.String("models-dir", "", "models root for -generate (overrides settings.modelsRoot)")
	flagWatchModels := flag.Bool("watch-models", true, "periodically re-scan the models folder and hot-reload when it changes (requires -generate); on by default, pass -watch-models=false to disable")
	flagWatchModelsInterval := flag.Duration("watch-models-interval", 5*time.Second, "poll interval for -watch-models")
	flagPlaygroundPort := flag.String("playground-port", "", "serve the standalone playground app (per-user login + chat history) on this extra address, e.g. :8081")
	flagNoUpdateCheck := flag.Bool("no-update-check", false, "disable checking GitHub for new releases (release builds only)")
	flagTray := flag.Bool("tray", false, "start minimised to the system tray: no window until one is asked for, via the tray icon or a second launch (Windows and Linux; no-op elsewhere)")
	flagQuit := flag.Bool("quit", false, "ask a Quartermaster already running on this port to shut down, wait for it, and exit (what the installer and uninstaller run before touching the files)")
	flagApp := flag.Bool("app", false, "open the dashboard in a native desktop window instead of a browser tab (implies -tray; Windows and Linux, falls back to the browser elsewhere or when WebView2 or WebKitGTK is missing)")
	flagLogFile := flag.String("log-file", filepath.Join(apppaths.DataDir(), "logs", "quartermaster.log"), "persistent log file: the app log, the proxy/upstream logs and, on Windows, the runtime fatal-error dump all land here (pass an empty string to disable)")
	flagAdminAllow := flag.String("admin-allow", "", "extra IPs/CIDRs (comma separated) allowed to reach the dashboard/admin endpoints when listening beyond loopback, e.g. 100.64.0.0/10 for a tailnet")
	flagAdminHost := flag.String("admin-host", "", "extra host names (comma separated) the dashboard may be opened under, for a reverse proxy on this machine, e.g. qm.example.com")
	flagLinkPort := flag.Int("link-port", 0, "port paired machines connect to; open only while a pairing code is shown or a machine has access (default 1252, or the next free one)")
	flagAdminOpen := flag.Bool("admin-open", false, "serve the unauthenticated dashboard/admin endpoints to every remote host (legacy behaviour; the inference API is unaffected)")
	flag.Parse()

	// Captured BEFORE anything sets a flag programmatically: flag.Visit reports
	// "has been set", not "came from argv", and the precedence below (argv >
	// stored app settings > bundle default) hinges on telling those apart.
	argvGiven := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { argvGiven[f.Name] = true })

	// Persistent log file, opened before the first log line is worth keeping
	// (the checks below already emit errors). A GUI launch has no console, so
	// without this a panic or a `fatal error:` exits into the void and the
	// crash is undiagnosable: the slog stream and the log monitors are routed
	// here, and on Windows the runtime's own fatal dump is re-pointed here too
	// (it writes fd 2 directly, past the os.Stderr reassignment).
	console := os.Stderr
	var logFile *fileLog
	if *flagLogFile != "" {
		if fl, err := newFileLog(*flagLogFile, defaultLogMaxBytes); err != nil {
			slog.Error("file logging disabled: could not open the log file", "path", *flagLogFile, "error", err)
		} else {
			logFile = fl
		}
	}
	if logFile != nil {
		os.Stderr = logFile.f
		redirectStderr(logFile.f)
		slog.SetDefault(slog.New(slog.NewTextHandler(io.MultiWriter(logFile, console), nil)))
		defer logFile.Close()
	}

	// Go's flag package stops parsing at the first NON-flag argument and hands
	// the rest back as positionals, which this program has none of. Left
	// unchecked that turns a typo into a silent half-configured start: a
	// launcher written as
	//
	//	quartermaster -config -models-dir /models /etc/config.yaml -generate ...
	//
	// gives -config the literal value "-models-dir" (a String flag eats the
	// next argv entry whatever it looks like), then stops at /etc/config.yaml,
	// so -generate, -listen and -admin-allow are quietly dropped. The server
	// still comes up, serves a stale config and never regenerates -- a failure
	// that reads as "the new build changed nothing" (issue #4). Refuse instead,
	// and name both halves: the token that ended parsing, and the flag whose
	// value swallowed a flag.
	// The swallowed-value check comes first: it names the CAUSE, while NArg only
	// names the token where parsing gave up, which is one argument too late.
	var swallowed []string
	flag.Visit(func(f *flag.Flag) {
		if v := f.Value.String(); strings.HasPrefix(v, "-") {
			swallowed = append(swallowed, "-"+f.Name+" "+v)
		}
	})
	if len(swallowed) > 0 {
		slog.Error("a flag was given a value that is itself a flag, so it ate the next argument: check the argument order",
			"flags", strings.Join(swallowed, ", "))
		os.Exit(2)
	}
	if flag.NArg() > 0 {
		slog.Error("unexpected argument: flags after it were ignored, so this start would be half-configured",
			"argument", flag.Arg(0), "ignored", strings.Join(flag.Args()[1:], " "))
		os.Exit(2)
	}

	if *flagVersion {
		fmt.Printf("version: %s (%s), built at %s\n", version, commit, date)
		os.Exit(0)
	}

	// A packaged install carries its own argv: double-clicking the exe is the
	// supported way to start it, and the launcher script that used to supply
	// these flags is gone. No-op outside an install -- see bundle.go.
	//
	// Two stages, with the stored settings in between: stage one resolves the
	// paths (including -generate, without which the settings cannot be read at
	// all), then the dashboard's process-level settings fill in the ports and
	// access policy, then stage two supplies the packaged listen addresses for
	// whatever is still unset.
	bundleDir := applyBundleDefaults()

	// Third tier, for the shape neither of the others covers: a binary outside a
	// packaged install, run with no -config. It defaults both paths into the
	// per-user config directory and seeds a control file there, so a clean
	// system boots to the dashboard instead of to "-config is required".
	// Under -quit it resolves paths without creating any: see the create
	// argument.
	var userConfigDir string
	if bundleDir == "" {
		root := apppaths.ConfigDir()
		if dir, err := applyUserConfigDefaults(flag.CommandLine, argvGiven, root, !*flagQuit); err != nil {
			slog.Warn("could not prepare the per-user config directory; pass -config", "dir", root, "error", err)
		} else {
			userConfigDir = dir
		}
	}

	if appCfg, err := autogen.LoadAppSettings(*flagGenerate); err != nil {
		// Not fatal: a malformed app block must not make the server unstartable,
		// because that block controls the very port you would use to fix it.
		slog.Warn("ignoring stored app settings", "error", err)
	} else {
		applyAppSettings(flag.CommandLine, argvGiven, appCfg)
		applyHfToken(appCfg)
	}
	if bundleDir != "" {
		applyBundleNetDefaults(flag.CommandLine, bundleDir)
	}

	// Read after the flags are settled, not before: the stored update-check
	// setting reaches this through -no-update-check.
	if *flagNoUpdateCheck {
		os.Setenv("LQ_NO_UPDATE_CHECK", "1")
	}

	// Only reachable when the per-user default above could not be applied: the
	// home directory is unreadable, its config dir is not writable, or -generate
	// was given on its own (which claims one half of the pair, so the other half
	// has to be named too -- see applyUserConfigDefaults).
	// Not under -quit: stopping an instance needs a listen address, not a
	// config, and demanding one here is what used to make -quit unusable from a
	// binary that was never installed.
	if *flagConfig == "" && !*flagQuit {
		slog.Error("-config is required: it could not be defaulted because -generate was given without it, or the per-user config directory is unavailable")
		os.Exit(1)
	}

	// -generate names the INPUT control file (settings + overrides); -config is
	// the config generated FROM it. Pointing both at one path is quietly
	// destructive in two ways at once, and neither is recoverable downstream:
	//
	//   - EnsureConfig reads the settings and then writes the generated config
	//     over the file it read them from, so targetVramGB and everything else
	//     the dashboard saves is erased on the next regen. The Settings page
	//     appears to work and forgets on restart.
	//   - the generate file is also a hash INPUT, so writing it invalidates the
	//     hash that gated the write. With -watch-models that is a regen loop:
	//     one full model scan and config rewrite per poll, forever.
	//
	// Both were reported as "the new build changed nothing" (issue #4), because
	// the only visible symptom is settings that never take. Refuse instead.
	if *flagGenerate != "" && samePath(*flagConfig, *flagGenerate) {
		slog.Error("-config and -generate name the same file: -generate is the control file that -config is generated FROM, so every regen would overwrite it",
			"path", *flagConfig)
		os.Exit(2)
	}

	useTLS := *flagCertFile != "" || *flagKeyFile != ""
	if (*flagCertFile != "" && *flagKeyFile == "") || (*flagCertFile == "" && *flagKeyFile != "") {
		slog.Error("both -tls-cert-file and -tls-key-file must be provided for TLS")
		os.Exit(1)
	}

	listenAddr := *flagListen
	if listenAddr == "" {
		if useTLS {
			listenAddr = ":8443"
		} else {
			listenAddr = ":8080"
		}
	}

	// Before the single-instance check and before anything expensive: -quit is
	// not a way to start the server, it is a way to stop one. It has to run
	// after the settings above, though, and only after them -- the stored
	// listen address is how it finds the instance it is being asked to stop.
	if *flagQuit {
		os.Exit(quitRunningInstance(listenAddr, useTLS))
	}

	// Single instance, before anything expensive: a second -app launch hands
	// off to the one already running and exits. Only under -app -- a headless
	// or CLI start has no window to raise, and its port conflict is a real
	// error the operator should see.
	if *flagApp && handOffToRunningInstance(listenAddr, useTLS) {
		os.Exit(0)
	}

	configPath := *flagConfig

	// -no-generate makes the config file read-only to this process, and this is
	// the single switch that enforces it: every path that WRITES config.yaml --
	// the startup regen, the -watch-models loop, and the dashboard's model and
	// settings editors, which all funnel through autogen.EnsureConfig -- keys off
	// autogenPath rather than -generate. Reads keep using -generate: the app
	// settings and the offload knobs still come out of the control file, they
	// just cannot cause a write.
	//
	// The cost is deliberate and worth knowing: -no-generate also greys out
	// config editing in the UI, because "edit a model, regenerate, hot-reload" IS
	// how that editor works. A launch that wanted the editor should drop the flag
	// and let the generator own the file.
	autogenPath := *flagGenerate
	if *flagNoGenerate {
		autogenPath = ""
	}

	// Autogen: when -generate is set, (re)generate -config from the local GGUF
	// tree before loading. Hash-gated, so an unchanged models folder + control
	// file skips the scan. -config is the output path here.
	// Detect the GPU class once, before anything sizes a model. It gates both the
	// CUDA-context overhead and the default ComputeBufFactor, and the spawn-time
	// guard (LiveOffloadArgs) re-estimates on every load — so this has to run even
	// without -generate, or a serve-only start sizes a Vulkan box as if it were CUDA.
	// Best-effort; on no reading the CUDA default stands.
	// GPU detection and autogen run BEFORE the config is loaded, and the log
	// monitors do not exist until it is - so everything they reported used to go
	// to stderr only, and the dashboard log pane began mid-story at "listening
	// on". Buffer those lines and replay them into the proxy log below.
	var startupLines []string
	startupNote := func(m string) {
		slog.Info(m)
		startupLines = append(startupLines, m)
	}
	if bundleDir != "" {
		startupNote("packaged install detected at " + bundleDir + "; unset flags defaulted (pass any flag to override)")
	}
	if userConfigDir != "" {
		startupNote("no -config given; using the per-user config directory " + userConfigDir)
	}
	if *flagNoGenerate && *flagGenerate != "" {
		startupNote("-no-generate: " + configPath + " is loaded as it is on disk, never regenerated (config editing in the UI is off)")
	}
	if raised != "" {
		startupNote(raised)
	}
	if raiseErr != nil {
		startupNote("could not raise to normal priority, disk reads may stay throttled: " + raiseErr.Error())
	}
	autogen.DetectGpuCompute(startupNote)

	if autogenPath != "" {
		// Reconcile the backend registry with what is actually on disk BEFORE
		// generating: a build that arrived without going through an install --
		// baked into a container image, restored from a backup, copied between
		// machines -- is otherwise listed as installed and never launched. The
		// sidecar feeds autogen's inputs hash, so writing it first means the
		// config generated below already points at the adopted build.
		if n, err := server.AdoptInstalledBackends(autogenPath, backends.NewManager("", startupNote), startupNote); err != nil {
			startupNote("backend adoption failed: " + err.Error())
		} else if n > 0 {
			startupNote(fmt.Sprintf("registered %d backend(s) already installed on disk", n))
		}
		if _, err := autogen.EnsureConfig(autogenPath, configPath, *flagModelsDir, startupNote); err != nil {
			slog.Error("autogen failed", "error", err)
			os.Exit(1)
		}
	}

	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		slog.Error("failed to load config", "path", configPath, "error", err)
		os.Exit(1)
	}

	// Loggers are wired per cfg.LogToStdout: proxy/upstream feed muxLog, which
	// owns the combined history served by /logs. They outlive config reloads,
	// so a LogToStdout change requires a restart to take effect. logFile
	// mirrors the console stream into the persistent log (nil when disabled).
	muxLog, proxyLog, upstreamLog := server.NewLoggers(cfg.LogToStdout, logFile.writer())

	if len(cfg.Profiles) > 0 {
		proxyLog.Warn("Profile functionality has been removed in favor of Groups. See the README for more information.")
	}

	applyLogSettings := func(cfg config.Config) {
		level := logmon.LevelInfo
		switch strings.ToLower(strings.TrimSpace(cfg.LogLevel)) {
		case "debug":
			level = logmon.LevelDebug
		case "warn":
			level = logmon.LevelWarn
		case "error":
			level = logmon.LevelError
		}
		timeFormat := logTimeFormat(cfg.LogTimeFormat)
		for _, lg := range []*logmon.Monitor{proxyLog, upstreamLog} {
			lg.SetLogLevel(level)
			lg.SetLogTimeFormat(timeFormat)
		}
	}

	applyLogSettings(cfg)

	// The first lines anyone reads. Which build is running and which config it
	// loaded are the two facts every bug report needs; neither was logged.
	proxyLog.Infof("Quartermaster %s (commit %s, built %s) starting", version, commit, date)
	proxyLog.Infof("config: %s - %d model(s)", configPath, len(cfg.Models))
	for _, m := range startupLines {
		proxyLog.Info(m)
	}
	proxyLog.Debugf("PID: %d", os.Getpid())

	// On Windows, bind the process tree to a Job Object so every upstream
	// process is reaped when quartermaster exits — even on a forced kill. No-op
	// elsewhere. Non-fatal: a failure just falls back to per-process teardown.
	if err := process.SetupTreeCleanup(); err != nil {
		proxyLog.Warnf("failed to set up process tree cleanup: %v", err)
	}

	// perfMon outlives config reloads; its config is updated in place.
	var perfMon *perf.Monitor
	if !cfg.Performance.Disabled {
		perfMon, err = perf.New(cfg.Performance, proxyLog)
		if err != nil {
			slog.Error("failed to create performance monitor", "error", err)
			os.Exit(1)
		}
		perfMon.Start()
	} else {
		proxyLog.Info("performance monitoring is disabled")
	}

	buildInfo := server.BuildInfo{Version: version, Commit: commit, Date: date}

	initialSrv, err := server.New(cfg, muxLog, proxyLog, upstreamLog, perfMon, buildInfo)
	if err != nil {
		slog.Error("failed to create server", "error", err)
		os.Exit(1)
	}

	// wireDynOffload installs spawn-time live-VRAM offload recompute on a server.
	// Only in -generate mode: the placement flags are autogen's to re-derive, and
	// settings (overhead/compute-buffer) come from the control file. Off for a
	// hand-written -config, where the operator owns the flags.
	wireDynOffload := func(srv *server.Server) {
		if *flagGenerate == "" {
			return
		}
		gf, gerr := autogen.LoadGenerateFile(*flagGenerate, *flagModelsDir)
		if gerr != nil {
			proxyLog.Warnf("dynamic offload disabled: %v", gerr)
			return
		}
		srv.WireDynamicOffload(gf.Settings)
	}
	wireDynOffload(initialSrv)

	// activeSrv is swapped atomically during hot reload.
	var activeMu sync.RWMutex
	activeSrv := initialSrv

	// listenAddrs is the set of addresses to bind. When the config declares a
	// `listeners:` block we bind one server per address, all sharing the single
	// activeSrv (and therefore one router/scheduler) — the invariant that keeps
	// cross-listener VRAM accounting and eviction correct. Otherwise we fall
	// back to the single --listen address.
	var listenAddrs []string
	if len(cfg.Listeners) > 0 {
		if *flagListen != "" {
			proxyLog.Warn("ignoring --listen because the config file declares a 'listeners' block")
		}
		listenAddrs = cfg.ListenerAddrs()
	} else {
		listenAddrs = []string{listenAddr}
		initialSrv.SetListenAddr(listenAddr)
	}

	// Standalone playground: serve it on an extra listen address. It shares the
	// single activeSrv (one router/scheduler — the invariant), it's just another
	// bound address that the server tags as the playground app.
	var playground *server.Playground
	if *flagPlaygroundPort != "" {
		pgAddr := *flagPlaygroundPort
		if !strings.Contains(pgAddr, ":") {
			pgAddr = ":" + pgAddr
		}
		// Anchor user data to the bundle root (exe dir), NOT the config path:
		// config now lives in a config/ subfolder, and playground-data must not
		// follow it there. os.Executable failure falls back to CWD ("."), which
		// applyBundle's chdir (or NSSM) already set to the bundle root.
		exePath, _ := os.Executable()
		dataDir := filepath.Join(filepath.Dir(exePath), "playground-data")
		playground = &server.Playground{Addr: pgAddr, DataDir: dataDir, SelfBase: server.LoopbackBase(listenAddr)}
		playground.Migrate() // flat inline-base64 layout -> per-user folders + media files
		playground.InitTurns(proxyLog)
		initialSrv.SetPlayground(playground)
		listenAddrs = append(listenAddrs, pgAddr)
		proxyLog.Infof("playground app enabled on %s (data dir: %s)", pgAddr, dataDir)
	}

	// Admin surface gating. The dashboard / ops / config-editor endpoints carry
	// no auth on purpose (API keys must never lock the operator out of their own
	// UI), so a non-loopback bind — which is how the inference API is published to
	// the LAN or a tailnet — would otherwise hand model control to every host that
	// can reach the port. Those endpoints answer to this host only, plus whatever
	// -admin-allow adds; -admin-open restores the old wide-open behaviour. The
	// playground app gets the few routes it needs behind its own login (admin.go).
	adminAllow, err := server.ParseAdminAllow(*flagAdminAllow)
	if err != nil {
		slog.Error("invalid -admin-allow", "error", err)
		os.Exit(1)
	}
	adminHosts, err := server.ParseAdminHosts(*flagAdminHost)
	if err != nil {
		slog.Error("invalid -admin-host", "error", err)
		os.Exit(1)
	}
	initialSrv.SetAdminHosts(adminHosts)
	// Restricted whatever the bind address is. A loopback API still shares its
	// mux with the playground listener, which may be on the network, and a page in
	// a local browser reaches loopback too.
	initialSrv.SetAdminAccess(!*flagAdminOpen, adminAllow)
	beyondLoopback := slices.ContainsFunc(listenAddrs, func(addr string) bool { return !shared.IsLoopbackAddr(addr) })
	if !*flagAdminOpen && beyondLoopback {
		msg := "listening beyond loopback: dashboard and admin endpoints are restricted to this host"
		if len(adminAllow) > 0 {
			msg += fmt.Sprintf(" (plus %s)", *flagAdminAllow)
		}
		proxyLog.Info(msg + "; the inference API stays reachable (gate it with apiKeys)")
	}

	// Hand the settings page what this process actually resolved, so it can say
	// which saved values are still waiting on a restart. Taken from the flags
	// AFTER every source has had its turn (argv > stored settings > bundle
	// defaults), which is why it is computed here and not next to server.New.
	pgListen := ""
	if playground != nil {
		pgListen = playground.Addr
	}
	initialSrv.SetRunningApp(server.RunningApp{
		Listen:                 listenAddr,
		PlaygroundListen:       pgListen,
		AdminAllow:             *flagAdminAllow,
		AdminOpen:              *flagAdminOpen,
		AdminHosts:             *flagAdminHost,
		WatchModels:            *flagWatchModels && autogenPath != "",
		WatchModelsIntervalSec: int(flagWatchModelsInterval.Seconds()),
		UpdateCheck:            !*flagNoUpdateCheck,
	})

	// The user's other machines (internal/link). Not fatal: without it everything on
	// this machine works as before.
	machines, err := link.New(link.Options{
		Dir:     filepath.Join(apppaths.DataDir(), "machines"),
		Port:    *flagLinkPort,
		Version: version,
		Serve: func(m link.Machine, w http.ResponseWriter, r *http.Request) {
			activeMu.RLock()
			srv := activeSrv
			activeMu.RUnlock()
			srv.ServeLinked(m, w, r)
		},
		Info:  initialSrv.MachineInfo,
		Infof: proxyLog.Infof,
		Warn:  proxyLog.Warnf,
	})
	if err != nil {
		proxyLog.Warnf("connecting machines is off: %v", err)
	} else {
		initialSrv.SetMachines(machines)
	}

	newHTTPServer := func(addr string) *http.Server {
		return &http.Server{
			Addr: addr,
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				activeMu.RLock()
				srv := activeSrv
				activeMu.RUnlock()
				srv.ServeListener(addr, w, r)
			}),
			// ReadHeaderTimeout bounds how long a connection may dribble out its
			// request headers (Slowloris); IdleTimeout reaps parked keep-alives.
			// Deliberately NOT set: ReadTimeout (a large multipart upload — image
			// edits, audio transcription — is a legitimately slow body) and
			// WriteTimeout (streaming completions and SSE run for minutes, and
			// WriteTimeout is an absolute deadline from the start of the request,
			// so any non-zero value would sever long generations).
			ReadHeaderTimeout: 20 * time.Second,
			IdleTimeout:       120 * time.Second,
			MaxHeaderBytes:    1 << 20,
		}
	}
	httpServers := make([]*http.Server, 0, len(listenAddrs))
	for _, addr := range listenAddrs {
		httpServers = append(httpServers, newHTTPServer(addr))
	}

	// Ports single models ask for, beside the addresses above (modelports.go).
	livePorts := cfg.ModelPorts()
	extraPorts := newModelPorts(listenAddrs)
	extraPorts.newServer = newHTTPServer
	extraPorts.info, extraPorts.warn = proxyLog.Infof, proxyLog.Warnf
	extraPorts.serve = func(hs *http.Server, ln net.Listener) error {
		if useTLS {
			return hs.ServeTLS(ln, *flagCertFile, *flagKeyFile)
		}
		return hs.Serve(ln)
	}

	// autogenAdmin enables the UI per-model config editor endpoints. Declared
	// before reload so the closure can re-attach it to each rebuilt server;
	// constructed after reload (it captures the reload func). nil unless
	// -generate is in use.
	var autogenAdmin *server.AutogenAdmin

	// triggerShutdown initiates a graceful shutdown from outside the signal
	// handler (used by the auto-updater after it launches the installer). It is
	// assigned once sigChan exists; reusing the signal path avoids duplicating
	// the teardown sequence.
	var triggerShutdown func()

	// reload guards against overlapping reloads triggered by concurrent signals
	// or file-watcher callbacks.
	var reloading bool
	var reloadMu sync.Mutex

	reload := func() {
		reloadMu.Lock()
		if reloading {
			reloadMu.Unlock()
			return
		}
		reloading = true
		reloadMu.Unlock()
		defer func() {
			reloadMu.Lock()
			reloading = false
			reloadMu.Unlock()
		}()

		proxyLog.Info("applying configuration")

		newCfg, err := config.LoadConfig(configPath)
		if err != nil {
			proxyLog.Warnf("failed to reload config: %v", err)
			return
		}

		if len(newCfg.Profiles) > 0 {
			proxyLog.Warn("Profile functionality has been removed in favor of Groups. See the README for more information.")
		}

		if perfMon != nil {
			perfMon.UpdateConfig(newCfg.Performance)
		}

		// Live-patch the ONE long-lived server in place: keep every running model
		// process alive AND keep the server itself (SSE streams, metrics history,
		// slotCache, background goroutines) running — only the config pointer and
		// the cfg-derived handler swap. No reconnect, no state reset, no eviction.
		// A changed model's new launch args take effect on its next load. An
		// invalid config leaves the running config fully intact.
		activeMu.RLock()
		srv := activeSrv
		activeMu.RUnlock()
		extraPorts.closeUnused(newCfg.ModelPorts())
		if err := srv.ApplyConfig(newCfg); err != nil {
			extraPorts.openWanted(livePorts)
			proxyLog.Warnf("failed to apply config (keeping running config): %v", err)
			return
		}
		livePorts = newCfg.ModelPorts()
		extraPorts.openWanted(livePorts)

		applyLogSettings(newCfg)

		// Re-publish the generate-file settings (targetVramGB, headroom, OOM guard
		// knobs) to the spawn-time offload guard. The dashboard's settings form
		// writes the sidecar, regenerates config.yaml and lands here; without this
		// the guard kept sizing every load against the settings this process
		// STARTED with, so raising the VRAM target changed the baked plans but not
		// the live re-plan — and a model that fit was cut to a fraction of its
		// layers and refused on the minGpuFraction floor until a restart.
		if *flagGenerate != "" {
			if gf, gerr := autogen.LoadGenerateFile(*flagGenerate, *flagModelsDir); gerr != nil {
				proxyLog.Warnf("offload settings not refreshed: %v", gerr)
			} else {
				srv.UpdateOffloadSettings(gf.Settings)
			}
		}

		// Per-listener catalog scoping refreshed live via ApplyConfig, but binding/
		// unbinding a physical listen socket still needs a restart. Warn if the
		// declared listener set changed (rare for a settings edit).
		if listenerAddrsChanged(cfg, newCfg) {
			proxyLog.Warn("listener addresses changed in config; restart to bind/unbind listen sockets (per-listener model scoping already updated live)")
		}

		// Refresh the UI catalog so a live model add/remove shows up. Cheap and
		// idempotent: on a plain settings edit the payload is identical to what the
		// UI already holds (same models/states/launch args), so it repaints nothing.
		event.Emit(shared.ConfigFileChangedEvent{State: shared.ReloadingStateEnd})

		proxyLog.Info("configuration applied")
	}

	// Enable the UI model-config editor only when generating from a control
	// file: it edits the sidecar next to -generate, regenerates -config, and
	// hot-reloads via the closure above.
	if autogenPath != "" {
		autogenAdmin = &server.AutogenAdmin{
			GeneratePath: autogenPath,
			ConfigPath:   configPath,
			ModelsDir:    *flagModelsDir,
			Reload:       reload,
		}
		initialSrv.SetAutogenAdmin(autogenAdmin)
		// The hub's boot tasks - restoring downloads interrupted by the last
		// shutdown, then sweeping dead partials - need the models root, which only
		// exists now that the admin is attached. Run from server.New() they would
		// see the empty string and quietly do nothing.
		initialSrv.StartHubDownloads()
	}
	if playground != nil {
		// Lets the turn runner find the backend registry (and with it the CPU
		// title model) without reaching into the per-reload Server. Read-only, so
		// it is keyed to -generate rather than autogenPath: -no-generate should
		// cost the title model nothing.
		playground.GeneratePath = *flagGenerate
	}

	watcherCtx, watcherCancel := context.WithCancel(context.Background())
	defer watcherCancel()

	if *flagWatchConfig {
		absConfigPath, err := filepath.Abs(configPath)
		if err != nil {
			slog.Error("watch-config: failed to resolve config path", "error", err)
			os.Exit(1)
		}
		proxyLog.Info("watching configuration for changes (poll-based, 2s interval)")
		go func() {
			(&configwatcher.Watcher{
				Path:     absConfigPath,
				Interval: configwatcher.DefaultInterval,
				OnChange: reload,
			}).Run(watcherCtx)
		}()
	}

	// Periodically re-scan the models folder: when a GGUF is added/removed (or the
	// generate file / sidecar changes), regenerate -config and hot-reload. Gated on
	// the autogen inputs hash (same one EnsureConfig caches), so unchanged models —
	// and AutoVram's VRAM drift, which the hash ignores — never trigger a needless
	// reload that would evict the loaded model. Requires -generate.
	if *flagWatchModels {
		// watch-models defaults on, so only nag about the -generate requirement when
		// the user explicitly asked for it; a plain -config launch stays quiet.
		watchModelsSet := false
		flag.Visit(func(f *flag.Flag) {
			if f.Name == "watch-models" {
				watchModelsSet = true
			}
		})
		switch {
		case autogenPath == "":
			if watchModelsSet {
				if *flagNoGenerate {
					proxyLog.Warn("-watch-models ignored: -no-generate forbids the regen it would trigger")
				} else {
					proxyLog.Warn("-watch-models ignored: it requires -generate")
				}
			}
		default:
			if *flagWatchConfig {
				proxyLog.Warn("-watch-models and -watch-config are both set: a models-triggered regen will reload twice (once per watcher)")
			}
			interval := *flagWatchModelsInterval
			if interval < time.Second {
				interval = time.Second
			}
			proxyLog.Infof("watching models folder for changes (poll-based, %s interval)", interval)
			go func() {
				ticker := time.NewTicker(interval)
				defer ticker.Stop()
				// Seed from the hash EnsureConfig wrote at startup so the first
				// tick doesn't regen an already-current config.
				last := autogen.CachedConfigHash(configPath)
				for {
					select {
					case <-watcherCtx.Done():
						return
					case <-ticker.C:
						cur, err := autogen.CurrentInputsHash(autogenPath, *flagModelsDir)
						if err != nil {
							proxyLog.Warnf("watch-models: hashing inputs failed: %v", err)
							continue
						}
						if cur == last {
							continue
						}
						proxyLog.Info("watch-models: inputs changed, regenerating config")
						if _, err := autogen.EnsureConfig(autogenPath, configPath, *flagModelsDir, server.NoticeLogger(proxyLog)); err != nil {
							proxyLog.Warnf("watch-models: regen failed: %v", err)
							continue
						}
						last = cur
						reload()
					}
				}
			}()
		}
	}

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)

	// Route the updater's shutdown request through the same signal path the OS
	// uses, so the full graceful teardown runs. Non-blocking: a shutdown already
	// in flight makes the send a no-op.
	triggerShutdown = func() {
		select {
		case sigChan <- syscall.SIGTERM:
		default:
		}
	}
	activeSrv.SetShutdownHook(triggerShutdown)

	for _, hs := range httpServers {
		hs := hs
		go func() {
			var startErr error
			if useTLS {
				proxyLog.Infof("Quartermaster listening with TLS on https://%s", hs.Addr)
				startErr = hs.ListenAndServeTLS(*flagCertFile, *flagKeyFile)
			} else {
				proxyLog.Infof("Quartermaster listening on http://%s", hs.Addr)
				startErr = hs.ListenAndServe()
			}
			if startErr != nil && !errors.Is(startErr, http.ErrServerClosed) {
				slog.Error("http server error", "addr", hs.Addr, "error", startErr)
				os.Exit(1)
			}
		}()

		if !shared.IsLoopbackAddr(hs.Addr) {
			_, port, _ := net.SplitHostPort(hs.Addr)
			proxyLog.Infof("Quartermaster is reachable by all hosts on the network, use loopback (e.g. localhost:%s) to restrict to this host only", port)
		}
	}

	extraPorts.openWanted(livePorts)

	exitChan := make(chan struct{})

	go func() {
		for {
			sig := <-sigChan
			switch sig {
			case syscall.SIGHUP:
				proxyLog.Info("received SIGHUP, reloading config")
				go reload()
			case syscall.SIGINT, syscall.SIGTERM:
				proxyLog.Infof("received signal %v, shutting down", sig)
				watcherCancel()

				// Backstop against a stalled shutdown: force the process to
				// exit once the whole graceful sequence has had its full budget.
				// On Windows the Job Object reaps upstream processes on exit, so
				// a forced exit still cleans up rather than orphaning children.
				go func() {
					time.Sleep(shutdownTimeout + 5*time.Second)
					proxyLog.Warnf("graceful shutdown exceeded %v, forcing exit", shutdownTimeout)
					os.Exit(1)
				}()

				activeMu.RLock()
				srv := activeSrv
				activeMu.RUnlock()

				// Close long-lived SSE streams first so httpServer.Shutdown can
				// drain without blocking on them for the full timeout.
				srv.CloseStreams()
				if machines != nil {
					machines.Close()
				}

				// Both phases share a single deadline so total shutdown is
				// bounded by shutdownTimeout rather than 2x it.
				deadline := time.Now().Add(shutdownTimeout)
				shutdownCtx, cancel := context.WithDeadline(context.Background(), deadline)
				defer cancel()
				var hsWG sync.WaitGroup
				for _, hs := range httpServers {
					hsWG.Add(1)
					go func(hs *http.Server) {
						defer hsWG.Done()
						if err := hs.Shutdown(shutdownCtx); err != nil {
							proxyLog.Warnf("http server (%s) shutdown error: %v", hs.Addr, err)
						}
					}(hs)
				}
				hsWG.Add(1)
				go func() {
					defer hsWG.Done()
					extraPorts.shutdown(shutdownCtx)
				}()
				hsWG.Wait()

				// Clamp the remaining budget to a small positive value: a
				// non-positive timeout makes the router fall back to its own
				// healthCheckTimeout, which would defeat the shared deadline.
				remaining := time.Until(deadline)
				if remaining <= 0 {
					remaining = time.Millisecond
				}
				if err := srv.Shutdown(remaining); err != nil {
					proxyLog.Warnf("router shutdown error: %v", err)
				}

				if perfMon != nil {
					perfMon.Stop()
				}

				close(exitChan)
				return
			}
		}
	}()

	// Desktop mode: hold the main thread with a system-tray icon (Open/Exit)
	// until shutdown. Without -tray, just wait for exitChan. The tray's "Exit"
	// routes through triggerShutdown, so teardown is identical either way.
	if *flagTray || *flagApp {
		scheme := "http"
		if useTLS {
			scheme = "https"
		}
		host := "localhost"
		if _, port, err := net.SplitHostPort(listenAddrs[0]); err == nil && port != "" {
			host = "localhost:" + port
		}
		url := scheme + "://" + host

		// The window is just another HTTP client of the server that is already
		// running, so it is built here rather than at boot. The listeners above
		// are started in goroutines, so "already running" is not something this
		// point in the code can promise: the launcher waits for the socket to
		// accept before it navigates, and does not assume.
		// A window that fails to appear is a warning, not a fatal -- the same
		// dashboard is one browser tab away, and the server has models loaded.
		//
		// The launcher exists in BOTH modes, and the only difference between
		// them is whether it is opened now. -tray (the autostart launch) starts
		// minimised, but it still has a window to go back to; wiring the tray
		// item and the hand-off hook only under -app is what used to leave an
		// autostarted instance browser-only for the rest of its life.
		app := &appLauncher{
			url: url,
			onFail: func(err error) {
				proxyLog.Warnf("native window unavailable, use the browser instead (%s): %v", url, err)
			},
			browser: func() { openInBrowser(url) },
		}
		// Lets a second launch raise this window instead of dying on the bound
		// port. Set once, unlocked, like the shutdown hook above it: reload
		// applies a new config to this same Server rather than building
		// another, so there is nothing to re-wire.
		activeSrv.SetShowAppHook(app.Open)
		// Closing the window only hides it, so one that was opened has to be
		// destroyed explicitly or its thread outlives teardown.
		defer app.Close()

		// Before the window opens, which takes its taskbar icon from the same file.
		refreshMenuIcon()
		if *flagApp {
			app.Open()
		}

		runTray(url, app.Open, triggerShutdown, exitChan)
	} else {
		<-exitChan
	}

	// An applied update swapped the binary at our own path while we ran. Now
	// that teardown is done and the listen sockets are free, hand off to it:
	// same argv, same cwd, detached. Only a self-managed (non-supervised)
	// install gets here — under systemd or a Windows service the swap is left
	// staged for the supervisor's own restart. See internal/update.
	activeMu.RLock()
	relaunch := activeSrv.RelaunchPending()
	activeMu.RUnlock()
	if relaunch {
		if err := update.Spawn(); err != nil {
			proxyLog.Warnf("update applied but relaunch failed (start Quartermaster again to run the new version): %v", err)
		} else {
			proxyLog.Info("restarting into the updated build")
		}
	}

	proxyLog.Info("shutdown complete")
}

// samePath reports whether two path flags name one file. Lexical comparison
// first (it works for a path that does not exist yet, which -config routinely
// is on a first run), then a stat identity check so a symlink, a "." segment or
// a Windows case difference is not read as two separate files.
func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ap, aerr := filepath.Abs(a)
	bp, berr := filepath.Abs(b)
	if aerr == nil && berr == nil && filepath.Clean(ap) == filepath.Clean(bp) {
		return true
	}
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(ai, bi)
}
