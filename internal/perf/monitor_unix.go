//go:build unix && !darwin

package perf

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/logmon"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	psnet "github.com/shirou/gopsutil/v4/net"
)

func getGpuStats(ctx context.Context, every time.Duration, logger *logmon.Monitor) (chan []GpuStat, error) {
	if ch, err := tryLACT(ctx, every, logger); err == nil {
		logger.Info("using LACT for GPU monitoring")
		return ch, nil
	} else {
		logger.Debugf("LACT: %s", err.Error())
	}

	if ch, err := tryNvidiaSmi(ctx, every, logger); err == nil {
		logger.Info("using nvidia-smi for GPU monitoring")
		return ch, nil
	} else {
		logger.Debugf("nvidia-smi: %s", err.Error())
	}

	if ch, err := tryRocmSmi(ctx, every, logger); err == nil {
		logger.Info("using rocm-smi for GPU monitoring")
		return ch, nil
	} else {
		logger.Debugf("rocm-smi: %s", err.Error())
	}

	if ch, err := trySysfs(ctx, every, logger); err == nil {
		logger.Info("using sysfs for GPU monitoring")
		return ch, nil
	} else {
		logger.Debugf("sysfs: %s", err.Error())
	}

	return nil, ErrNoGpuTool
}

func tryLACT(ctx context.Context, every time.Duration, logger *logmon.Monitor) (chan []GpuStat, error) {
	socketPath := lactSocketPath()
	if socketPath == "" {
		return nil, ErrNoGpuTool
	}

	conn, err := net.DialTimeout("unix", socketPath, 2*time.Second)
	if err != nil {
		return nil, fmt.Errorf("cannot connect to LACT socket: %w", err)
	}
	defer conn.Close()

	conn.SetDeadline(time.Now().Add(5 * time.Second))

	devices, err := lactListDevices(conn)
	if err != nil {
		return nil, fmt.Errorf("LACT ListDevices failed: %w", err)
	}

	if len(devices) == 0 {
		return nil, fmt.Errorf("LACT returned no devices")
	}

	ch := make(chan []GpuStat, 1)

	go func() {
		defer close(ch)
		ticker := time.NewTicker(every)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				socketPath := lactSocketPath()
				if socketPath == "" {
					continue
				}

				conn, err := net.DialTimeout("unix", socketPath, 2*time.Second)
				if err != nil {
					continue
				}
				conn.SetDeadline(time.Now().Add(5 * time.Second))

				devices, err := lactListDevices(conn)
				if err != nil {
					conn.Close()
					continue
				}

				stats := make([]GpuStat, 0, len(devices))
				for i, d := range devices {
					stat, err := lactGetDeviceStats(conn, d.ID, d.Name, i)
					if err != nil {
						continue
					}
					if stat.MemTotalMB == 0 {
						continue
					}
					stats = append(stats, stat)
				}
				conn.Close()

				if len(stats) > 0 {
					select {
					case ch <- stats:
					default:
					}
				}
			}
		}
	}()

	return ch, nil
}

func tryNvidiaSmi(ctx context.Context, every time.Duration, logger *logmon.Monitor) (chan []GpuStat, error) {
	if _, err := exec.LookPath("nvidia-smi"); err != nil {
		return nil, ErrNoGpuTool
	}

	sec := int(every.Seconds())
	if sec < 1 {
		sec = 1
	}

	cmd := exec.CommandContext(ctx, "nvidia-smi",
		"--query-gpu=index,name,uuid,temperature.gpu,utilization.gpu,memory.used,memory.total,fan.speed,power.draw",
		"--format=csv,noheader,nounits",
		"--loop", fmt.Sprintf("%d", sec),
	)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("nvidia-smi stdout pipe failed: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("nvidia-smi start failed: %w", err)
	}

	ch := make(chan []GpuStat, 1)

	go func() {
		defer close(ch)
		scanNvidiaSmi(stdout, func(stats []GpuStat) {
			select {
			case ch <- stats:
			default:
			}
		})
		cmd.Wait()
	}()

	return ch, nil
}

// scanNvidiaSmi reads --loop output and calls send once per PASS, with every
// adapter of that pass in one slice.
//
// This used to send one slice per LINE, which made every snapshot describe a
// single adapter. The live Monitor hid it, because it accumulates messages into
// a ring and so eventually holds them all; the one-shot probes did not. They
// take a single receive (SampleFreeVramGB, SampleGpuSet, SampleTotalVramGB), so
// on a two-card box they saw whichever adapter nvidia-smi happened to list
// first and budgeted the whole machine against it: a 12 GB + 16 GB pair seeded
// targetVramGB from the 12 GB card and left half the VRAM unreachable, on a
// build whose pooling arithmetic was correct and was simply never handed the
// second device (issue #4). The LACT and rocm-smi readers already send whole
// snapshots; this is the odd one out.
//
// nvidia-smi marks no pass boundary, so the boundary is inferred from the index
// column: a line whose index does not increase is the next pass starting. That
// costs one poll interval of latency on the FIRST snapshot only (a pass is
// published when the next one begins) and nothing thereafter, which is well
// inside every probe's timeout. Reading a device count up front would remove
// even that, but only by adding a query field an older driver could reject, and
// the failure there is silent loss of all GPU telemetry.
func scanNvidiaSmi(r io.Reader, send func([]GpuStat)) {
	flush := func(batch []GpuStat) {
		if len(batch) > 0 {
			send(batch)
		}
	}

	var batch []GpuStat
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		stat := ParseNvidiaSmiLine(line)
		if stat == nil {
			continue
		}
		if len(batch) > 0 && stat.ID <= batch[0].ID {
			flush(batch)
			batch = nil
		}
		batch = append(batch, *stat)
	}
	// The last pass has no successor to close it, so a bounded run (no --loop)
	// still reports.
	flush(batch)
}

// rocmSmiMemArgs picks the --showmeminfo types for this rocm-smi build. It
// always wants vram; gtt is the SHARED pool (system RAM the GPU can address),
// which on an APU is the memory the GPU actually allocates from while vram is
// only the BIOS carve-out. The two are separate argv entries because the option
// is nargs='+' (--showmeminfo TYPE [TYPE ...]).
//
// The extra type is PROBED, not assumed. An older rocm-smi that rejects "gtt"
// fails the whole invocation, and on a box where this is the only working
// backend that means losing GPU telemetry outright — a worse regression than
// the missing pool. A build that refuses it keeps the pre-#37 vram-only
// behaviour.
// Memoized for the process: the CLI surface cannot change while we run, and the
// probe is a full rocm-smi invocation, which must not be charged to a caller's
// sample timeout on every monitor start. A failed probe sticks to vram-only,
// which is conservative — the sample still arrives.
var (
	rocmMemArgsOnce sync.Once
	rocmMemArgsVal  []string
)

func rocmSmiMemArgs(ctx context.Context, logger *logmon.Monitor) []string {
	rocmMemArgsOnce.Do(func() {
		probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := exec.CommandContext(probeCtx, "rocm-smi", "-i", "--showmeminfo", "vram", "gtt", "--csv").Run(); err == nil {
			rocmMemArgsVal = []string{"vram", "gtt"}
			return
		}
		logger.Debug("rocm-smi does not accept --showmeminfo gtt; shared memory will not be reported")
		rocmMemArgsVal = []string{"vram"}
	})
	return rocmMemArgsVal
}

func tryRocmSmi(ctx context.Context, every time.Duration, logger *logmon.Monitor) (chan []GpuStat, error) {
	if _, err := exec.LookPath("rocm-smi"); err != nil {
		return nil, ErrNoGpuTool
	}
	if every < time.Second {
		every = time.Second
	}
	const pollTimeout = 5 * time.Second

	ch := make(chan []GpuStat, 1)

	go func() {
		defer close(ch)
		ticker := time.NewTicker(every)
		defer ticker.Stop()

		// Resolved on the first poll, not here: the probe costs one rocm-smi
		// invocation, and doing it before the ticker starts would delay the first
		// sample that a one-shot caller is waiting on.
		var args []string

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if args == nil {
					args = []string{"-i", "-P", "-t", "-f", "-u", "--showmemuse", "--showmeminfo"}
					args = append(args, rocmSmiMemArgs(ctx, logger)...)
					args = append(args, "--showproductname", "--csv")
				}
				pollCtx, cancel := context.WithTimeout(ctx, pollTimeout)
				cmd := exec.CommandContext(pollCtx, "rocm-smi", args...)
				out, err := cmd.Output()
				timedOut := pollCtx.Err() == context.DeadlineExceeded
				cancel()
				if err != nil {
					if timedOut {
						logger.Debug("rocm-smi timed out")
					} else {
						// ExitError carries the tool's stderr (Output captures it when
						// the command fails), which is the only way to tell an unsupported
						// flag from a driver/permission problem on a remote box.
						detail := ""
						var ee *exec.ExitError
						if errors.As(err, &ee) && len(ee.Stderr) > 0 {
							detail = ": " + strings.TrimSpace(string(ee.Stderr))
						}
						logger.Debug("rocm-smi failed: " + err.Error() + detail)
					}
					continue
				}

				stats := parseRocmSmiCSV(out)
				applyKFDIntegration(stats)

				if len(stats) > 0 {
					select {
					case ch <- stats:
					default:
					}
				}
			}
		}
	}()

	return ch, nil
}

// trySysfs is the no-tool backend: it reads the kernel's own DRM counters, so
// it is the only one that works in a container with neither rocm-smi nor ROCm
// userspace (issue #37). It sits last in the chain because a CLI still reports a
// marketing name and a few fields sysfs has not got; it is what runs when
// nothing is installed.
func trySysfs(ctx context.Context, every time.Duration, logger *logmon.Monitor) (chan []GpuStat, error) {
	stats, err := readSysfs()
	if err != nil {
		return nil, err
	}
	if len(stats) == 0 {
		return nil, ErrNoGpuTool
	}
	if every < time.Second {
		every = time.Second
	}

	ch := make(chan []GpuStat, 1)
	go func() {
		defer close(ch)
		ticker := time.NewTicker(every)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				stats, err := readSysfs()
				if err != nil || len(stats) == 0 {
					continue
				}
				select {
				case ch <- stats:
				default:
				}
			}
		}
	}()
	return ch, nil
}

// applyKFDIntegration marks the stats whose KFD node carries an APU's graphics
// IP. That is the kernel's own APU verdict, and it is what catches the APUs neither a
// name nor a size ratio can: a Strix Halo whose carve-out is large enough to
// look like a discrete card's VRAM.
func applyKFDIntegration(stats []GpuStat) {
	for i := range stats {
		if apu, known := kfdIsAPU(stats[i].NodeID); known && apu {
			stats[i].Integrated = true
		}
	}
}

// sysfsRoots is where the Linux reader looks. The real call uses the kernel's
// own mount points; a test passes a fixture tree, which is the only way to cover
// the walk on a machine without an AMD card (CI included).
type sysfsRoots struct {
	DRM    string
	KFD    string
	DevDRI string
}

// defaultSysfsRoots are the kernel's own paths.
func defaultSysfsRoots() sysfsRoots {
	return sysfsRoots{DRM: "/sys/class/drm", KFD: "/sys/class/kfd/kfd", DevDRI: "/dev/dri"}
}

// kfdIsAPU asks KFD whether the topology node rocm-smi numbered is an APU's
// iGPU (see kfdNodeProps for why that is the graphics IP). The second return says whether KFD could answer at all (no KFD, no
// such node, an older kernel): "this is not an APU" and "no idea" must not be
// conflated, or a missing file would look like a discrete card.
func kfdIsAPU(nodeID int) (bool, bool) {
	return kfdIsAPUIn(defaultSysfsRoots().KFD, nodeID)
}

func kfdIsAPUIn(kfdRoot string, nodeID int) (bool, bool) {
	if nodeID < 0 {
		return false, false
	}
	b, err := os.ReadFile(filepath.Join(kfdRoot, "topology", "nodes", strconv.Itoa(nodeID), "properties"))
	if err != nil {
		return false, false
	}
	p := parseKFDProps(string(b))
	if !p.Known() {
		return false, false
	}
	return p.IsAPU(), true
}

// kfdIsAPUByBDF is kfdIsAPU for a card known only by its PCI address, which is
// all the sysfs reader has to go on.
func kfdIsAPUByBDF(kfdRoot, bdf string) (bool, bool) {
	want, ok := kfdLocationID(bdf)
	if !ok {
		return false, false
	}
	paths, _ := filepath.Glob(filepath.Join(kfdRoot, "topology", "nodes", "*", "properties"))
	for _, path := range paths {
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		p := parseKFDProps(string(b))
		if !p.Known() || p.LocationID != want {
			continue
		}
		return p.IsAPU(), true
	}
	return false, false
}

// kfdProcBytes totals KFD's per-process memory across the box. KFD's proc view
// is system-wide (it is sysfs, which is not namespaced), the same scope as the
// DRM counters it is reconciled against.
func kfdProcBytes(kfdRoot string) int64 {
	procs, err := os.ReadDir(filepath.Join(kfdRoot, "proc"))
	if err != nil {
		return 0
	}
	var total int64
	for _, p := range procs {
		if !p.IsDir() {
			continue
		}
		paths, _ := filepath.Glob(filepath.Join(kfdRoot, "proc", p.Name(), "vram_*"))
		for _, path := range paths {
			if v, ok := sysfsReadInt64(path); ok {
				total += v
			}
		}
	}
	return total
}

// sysfsReadInt64 reads one integer from a sysfs file. ok is false when the
// kernel, the driver, or the permissions do not offer it: a normal answer, not
// an error worth propagating.
func sysfsReadInt64(path string) (int64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	return v, err == nil
}

// sysfsReadHwmon reads a hwmon attribute for a card ("temp1_input",
// "power1_average"). The instance number is not fixed, so it is globbed.
func sysfsReadHwmon(cardDir, attr string) (int64, bool) {
	matches, _ := filepath.Glob(filepath.Join(cardDir, "hwmon", "hwmon*", attr))
	if len(matches) == 0 {
		return 0, false
	}
	return sysfsReadInt64(matches[0])
}

// drmNodeAvailable reports whether this process may actually open the card.
// /sys/class/drm lists every card the HOST has, while /dev/dri lists what a
// container was given, so without this check a container would budget GPUs it
// cannot touch (the host's iGPU beside a passthrough card is the usual case).
func drmNodeAvailable(devDRIRoot, cardDir string) bool {
	cardName := filepath.Base(filepath.Dir(cardDir))
	if _, err := os.Stat(filepath.Join(devDRIRoot, cardName)); err == nil {
		return true
	}
	// A container given only --device=/dev/dri/renderD128 has no control node.
	matches, _ := filepath.Glob(filepath.Join(cardDir, "drm", "renderD*"))
	for _, m := range matches {
		if _, err := os.Stat(filepath.Join(devDRIRoot, filepath.Base(m))); err == nil {
			return true
		}
	}
	return false
}

// drmCardName names a sysfs card. product_name is the kernel's marketing string
// where the ASIC has one (most discrete cards); an APU has none, and the PCI id
// stands in. It is deliberately not shaped like a product name, so the sizer's
// name heuristics cannot match a string this function made up.
func drmCardName(cardDir, pciID string) string {
	if b, err := os.ReadFile(filepath.Join(cardDir, "product_name")); err == nil {
		if name := strings.TrimSpace(string(b)); name != "" {
			return name
		}
	}
	if pciID != "" {
		return "amdgpu [" + pciID + "]"
	}
	return "amdgpu"
}

func lactSocketPath() string {
	if p := os.Getenv("LACT_DAEMON_SOCKET_PATH"); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}

	rootPath := "/run/lactd.sock"
	if _, err := os.Stat(rootPath); err == nil {
		return rootPath
	}

	u, err := user.Current()
	if err != nil {
		return ""
	}
	userPath := filepath.Join("/run/user", u.Uid, "lactd.sock")
	if _, err := os.Stat(userPath); err == nil {
		return userPath
	}

	return ""
}

type lactRequest struct {
	Command string      `json:"command"`
	Args    interface{} `json:"args,omitempty"`
}

type lactResponse struct {
	Status string          `json:"status"`
	Data   json.RawMessage `json:"data"`
}

type lactDeviceEntry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type lactDeviceStats struct {
	Fan struct {
		PwmCurrent *uint8 `json:"pwm_current"`
	} `json:"fan"`
	Vram struct {
		Total *uint64 `json:"total"`
		Used  *uint64 `json:"used"`
	} `json:"vram"`
	Power struct {
		Average *float64 `json:"average"`
		Current *float64 `json:"current"`
	} `json:"power"`
	Temps       map[string]lactTempEntry `json:"temps"`
	BusyPercent *uint8                   `json:"busy_percent"`
}

type lactTempEntry struct {
	Current *float64 `json:"current"`
}

func lactSendRequest(conn net.Conn, req lactRequest) (json.RawMessage, error) {
	data, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	data = append(data, '\n')

	if _, err := conn.Write(data); err != nil {
		return nil, err
	}

	reader := bufio.NewReader(conn)
	line, err := reader.ReadBytes('\n')
	if err != nil {
		return nil, err
	}

	var resp lactResponse
	if err := json.Unmarshal(line, &resp); err != nil {
		return nil, err
	}

	if resp.Status != "ok" {
		return nil, fmt.Errorf("LACT error: %s", string(resp.Data))
	}

	return resp.Data, nil
}

func lactListDevices(conn net.Conn) ([]lactDeviceEntry, error) {
	data, err := lactSendRequest(conn, lactRequest{Command: "list_devices"})
	if err != nil {
		return nil, err
	}

	var devices []lactDeviceEntry
	if err := json.Unmarshal(data, &devices); err != nil {
		return nil, err
	}

	return devices, nil
}

func lactGetDeviceStats(conn net.Conn, id string, name string, index int) (GpuStat, error) {
	data, err := lactSendRequest(conn, lactRequest{
		Command: "device_stats",
		Args: struct {
			ID string `json:"id"`
		}{ID: id},
	})
	if err != nil {
		return GpuStat{}, err
	}

	var stats lactDeviceStats
	if err := json.Unmarshal(data, &stats); err != nil {
		return GpuStat{}, err
	}

	var memUsedMB, memTotalMB int
	if stats.Vram.Used != nil {
		memUsedMB = int(*stats.Vram.Used / 1024 / 1024)
	}
	if stats.Vram.Total != nil {
		memTotalMB = int(*stats.Vram.Total / 1024 / 1024)
	}

	var memUtil float64
	if memTotalMB > 0 {
		memUtil = float64(memUsedMB) / float64(memTotalMB) * 100
	}

	var gpuUtil float64
	if stats.BusyPercent != nil {
		gpuUtil = float64(*stats.BusyPercent)
	}

	var fanSpeed float64
	if stats.Fan.PwmCurrent != nil {
		fanSpeed = float64(*stats.Fan.PwmCurrent) / 255.0 * 100.0
	}

	var powerDraw float64
	if stats.Power.Average != nil && *stats.Power.Average > 0 {
		powerDraw = *stats.Power.Average
	} else if stats.Power.Current != nil {
		powerDraw = *stats.Power.Current
	}

	var tempC int
	if t, ok := stats.Temps["edge"]; ok && t.Current != nil {
		tempC = int(*t.Current)
	} else if t, ok := stats.Temps["junction"]; ok && t.Current != nil {
		tempC = int(*t.Current)
	} else {
		for _, t := range stats.Temps {
			if t.Current != nil {
				tempC = int(*t.Current)
				break
			}
		}
	}

	var vramTempC int
	// nvidia uses "VRAM", amd "mem"
	for _, key := range []string{"mem", "VRAM"} {
		if t, ok := stats.Temps[key]; ok && t.Current != nil && *t.Current > 0 {
			vramTempC = int(*t.Current)
			break
		}
	}

	return GpuStat{
		Timestamp:   time.Now(),
		ID:          index,
		Name:        name,
		UUID:        id,
		TempC:       tempC,
		VramTempC:   vramTempC,
		GpuUtilPct:  gpuUtil,
		MemUtilPct:  memUtil,
		MemUsedMB:   memUsedMB,
		MemTotalMB:  memTotalMB,
		FanSpeedPct: fanSpeed,
		PowerDrawW:  powerDraw,
	}, nil
}

// readSysfs reads every amdgpu card the kernel exposes: the dedicated counters,
// the GTT pool, and the little else sysfs has (util, temperature, power). No
// external tool is involved, which is the entire point of this backend.
func readSysfs() ([]GpuStat, error) {
	return readSysfsFrom(defaultSysfsRoots())
}

func readSysfsFrom(roots sysfsRoots) ([]GpuStat, error) {
	ueventPaths, _ := filepath.Glob(filepath.Join(roots.DRM, "card*/device/uevent"))
	if len(ueventPaths) == 0 {
		return nil, ErrNoGpuTool
	}

	var stats []GpuStat
	for _, ueventPath := range ueventPaths {
		b, err := os.ReadFile(ueventPath)
		if err != nil {
			continue
		}
		uevent := parseDrmUevent(string(b))
		if uevent.Driver != "amdgpu" {
			continue
		}
		cardDir := filepath.Dir(ueventPath)
		if !drmNodeAvailable(roots.DevDRI, cardDir) {
			continue
		}

		var mem sysfsMem
		mem.VramTotalB, _ = sysfsReadInt64(filepath.Join(cardDir, "mem_info_vram_total"))
		mem.VramUsedB, _ = sysfsReadInt64(filepath.Join(cardDir, "mem_info_vram_used"))
		mem.GttTotalB, _ = sysfsReadInt64(filepath.Join(cardDir, "mem_info_gtt_total"))
		mem.GttUsedB, _ = sysfsReadInt64(filepath.Join(cardDir, "mem_info_gtt_used"))
		if mem.VramTotalB == 0 && mem.GttTotalB == 0 {
			continue
		}

		integrated, _ := kfdIsAPUByBDF(roots.KFD, uevent.PCISlot)
		var kfdBytes int64
		if integrated {
			kfdBytes = kfdProcBytes(roots.KFD)
		}

		cardIndex, _ := strconv.Atoi(strings.TrimPrefix(filepath.Base(filepath.Dir(cardDir)), "card"))
		stat := sysfsGpuStat(cardIndex, drmCardName(cardDir, uevent.PCIID), mem, integrated, kfdBytes)
		if v, ok := sysfsReadInt64(filepath.Join(cardDir, "gpu_busy_percent")); ok {
			stat.GpuUtilPct = float64(v)
		}
		if v, ok := sysfsReadHwmon(cardDir, "temp1_input"); ok {
			stat.TempC = int(v / 1000)
		}
		if v, ok := sysfsReadHwmon(cardDir, "power1_average"); ok {
			stat.PowerDrawW = float64(v) / 1_000_000
		}
		stats = append(stats, stat)
	}

	if len(stats) == 0 {
		return nil, ErrNoGpuTool
	}
	return stats, nil
}

func readSysStats() (SysStat, error) {
	cpuPcts, err := cpu.Percent(0, true)
	if err != nil {
		return SysStat{}, err
	}

	vmStat, err := mem.VirtualMemory()
	if err != nil {
		return SysStat{}, err
	}

	const toMB = 1024 * 1024

	var swapTotalMB, swapUsedMB int
	if swapStat, err := mem.SwapMemory(); err == nil {
		swapTotalMB = int(swapStat.Total / toMB)
		swapUsedMB = int(swapStat.Used / toMB)
	}

	var loadAvg1, loadAvg5, loadAvg15 float64
	if loadStat, err := load.Avg(); err == nil {
		loadAvg1 = loadStat.Load1
		loadAvg5 = loadStat.Load5
		loadAvg15 = loadStat.Load15
	}

	netIO := make([]NetIOStat, 0)
	if ioCounters, err := psnet.IOCounters(true); err == nil {
		for _, ioc := range ioCounters {
			if ioc.Name == "lo" {
				continue
			}
			netIO = append(netIO, NetIOStat{
				Name:      ioc.Name,
				BytesRecv: ioc.BytesRecv,
				BytesSent: ioc.BytesSent,
			})
		}
	}

	return SysStat{
		Timestamp:      time.Now(),
		CpuUtilPerCore: cpuPcts,
		MemTotalMB:     int(vmStat.Total / toMB),
		MemUsedMB:      int(vmStat.Used / toMB),
		MemFreeMB:      int(vmStat.Free / toMB),
		SwapTotalMB:    swapTotalMB,
		SwapUsedMB:     swapUsedMB,
		LoadAvg1:       loadAvg1,
		LoadAvg5:       loadAvg5,
		LoadAvg15:      loadAvg15,
		NetIO:          netIO,
	}, nil
}
