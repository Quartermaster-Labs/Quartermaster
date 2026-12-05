package autogen

// Which HIP device a Strata model runs on, when its run config does not say.
//
// Strata's serve exports HIP_VISIBLE_DEVICES from the run config: hip_ordinal
// when setup recorded one, else the config's "gpu", which setup numbers in
// DISPLAY-ADAPTER order. On a Windows box with an integrated Radeon that order
// puts the iGPU at 0 and the card at 1 (Strata's own issue #325), while HIP
// lists only the card, as device 0. A run config from a setup that recorded no
// hip_ordinal then starts the engine with HIP_VISIBLE_DEVICES=1, it finds "no
// ROCm-capable device", and exits before it is ready. Strata's own fallback
// (hip_auto_devices) never fires for it either: it skips a config whose exe is
// a component reference, which is every setup-written config.
//
// So QM asks HIP itself, through the strata-device lister every HIP engine
// package ships: the numbering is the driver's, so any installed HIP package
// answers for all of them. Exactly one device pins that device; anything else
// (none, several, a failed probe) leaves the run config alone, and the
// strataHipOrdinal setting remains the manual answer. QM's own GPU telemetry is
// deliberately not consulted: it numbers adapters in DXGI order, which is the
// order that caused this.

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// strataHipDevice is one row of `strata-device --list-devices`.
type strataHipDevice struct {
	Index int
	Name  string
}

// strataDeviceLineRe matches "device 0: AMD Radeon RX 7900 XTX".
var strataDeviceLineRe = regexp.MustCompile(`^\s*device\s+(\d+)\s*:\s*(.+?)\s*$`)

func parseStrataHipDevices(out string) []strataHipDevice {
	var devs []strataHipDevice
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		m := strataDeviceLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		i, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		devs = append(devs, strataHipDevice{Index: i, Name: m[2]})
	}
	return devs
}

// strataDeviceExe finds a strata-device lister inside a HIP engine package under
// the data dir's components folder ("<...>/engine/<ver>-<os>-<arch>-hip-<gpu>/").
// The last one in path order is taken, which is the newest version of the
// usual layout; any of them would do (see the file comment).
func strataDeviceExe(dataDir string) string {
	name := "strata-device"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	var found []string
	root := filepath.Join(dataDir, "components")
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if rel, _ := filepath.Rel(root, p); strings.Count(filepath.ToSlash(rel), "/") > 5 {
				return fs.SkipDir
			}
			return nil
		}
		if strings.EqualFold(d.Name(), name) && strings.Contains(strings.ToLower(filepath.Base(filepath.Dir(p))), "-hip") {
			found = append(found, p)
		}
		return nil
	})
	if len(found) == 0 {
		return ""
	}
	sort.Strings(found)
	return found[len(found)-1]
}

var (
	strataHipMu    sync.Mutex
	strataHipCache = map[string][]strataHipDevice{}
)

// listStrataHipDevices is a variable so tests answer without an engine.
var listStrataHipDevices = func(dataDir string) []strataHipDevice {
	exe := strataDeviceExe(dataDir)
	if exe == "" {
		return nil
	}
	key := exe
	if st, err := os.Stat(exe); err == nil {
		key = fmt.Sprintf("%s|%d|%d", exe, st.Size(), st.ModTime().UnixNano())
	}
	strataHipMu.Lock()
	cached, hit := strataHipCache[key]
	strataHipMu.Unlock()
	if hit {
		return cached
	}
	var devs []strataHipDevice
	if budget := takeProbeBudget(); budget > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), budget)
		cmd := exec.CommandContext(ctx, exe, "--list-devices")
		cmd.Dir = filepath.Dir(exe)
		hideConsole(cmd)
		if out, err := cmd.CombinedOutput(); err == nil || len(out) > 0 {
			devs = parseStrataHipDevices(string(out))
		}
		cancel()
	}
	// A failed probe is cached too: it is a property of this install, and
	// re-running it once per model would dominate a regen.
	strataHipMu.Lock()
	strataHipCache[key] = devs
	strataHipMu.Unlock()
	return devs
}

// strataHipOrdinal is the hipOrdinal to emit for a model: the setting when it is
// set, else HIP's only device when the run config is a HIP one that names no
// ordinal, else none.
func strataHipOrdinal(s Settings, dataDir string, m StrataModel) *int {
	if s.StrataHipOrdinal != nil {
		return s.StrataHipOrdinal
	}
	if m.Backend != "hip" || m.HasHipOrdinal {
		return nil
	}
	if devs := listStrataHipDevices(dataDir); len(devs) == 1 {
		i := devs[0].Index
		return &i
	}
	return nil
}
