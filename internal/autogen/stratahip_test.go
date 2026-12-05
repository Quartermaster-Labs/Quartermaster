package autogen

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/config"
)

func TestParseStrataHipDevices(t *testing.T) {
	// Recorded from strata-device.exe 0.1.74 on the RX 7900 XTX box.
	out := "device 0: AMD Radeon RX 7900 XTX\r\n  arch gfx1100, 24.0 GiB, wave32\r\n"
	devs := parseStrataHipDevices(out)
	if len(devs) != 1 || devs[0].Index != 0 || devs[0].Name != "AMD Radeon RX 7900 XTX" {
		t.Errorf("devices = %+v", devs)
	}
	if got := parseStrataHipDevices("no ROCm-capable device is detected\n"); len(got) != 0 {
		t.Errorf("error text parsed as devices: %+v", got)
	}
}

func stubStrataHip(t *testing.T, devs []strataHipDevice) *int {
	t.Helper()
	calls := 0
	old := listStrataHipDevices
	listStrataHipDevices = func(string) []strataHipDevice { calls++; return devs }
	t.Cleanup(func() { listStrataHipDevices = old })
	return &calls
}

func strataHipOf(t *testing.T, s Settings) *int {
	t.Helper()
	out, err := Generate(GenerateFile{Settings: s}, "test")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfigFromReader(strings.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Models["strata-demo"].Strata.HipOrdinal
}

// The recorded run config is a HIP one with "gpu": 1 and no hip_ordinal, the
// exact shape that started the engine on a device HIP does not have.
func TestGenerate_StrataHipOrdinalFromHip(t *testing.T) {
	withCard(t, 24, true)
	_, launcher := strataFixture(t, map[string]string{"strata-demo.json": "demo"})

	stubStrataHip(t, []strataHipDevice{{Index: 0, Name: "AMD Radeon RX 7900 XTX"}})
	if got := strataHipOf(t, strataSettings(t, launcher)); got == nil || *got != 0 {
		t.Errorf("one HIP device: hipOrdinal = %v, want 0", got)
	}

	stubStrataHip(t, []strataHipDevice{{Index: 0, Name: "a"}, {Index: 1, Name: "b"}})
	if got := strataHipOf(t, strataSettings(t, launcher)); got != nil {
		t.Errorf("two HIP devices: hipOrdinal = %d, want none (ambiguous)", *got)
	}

	stubStrataHip(t, []strataHipDevice{{Index: 0, Name: "a"}, {Index: 1, Name: "b"}})
	s := strataSettings(t, launcher)
	pin := 1
	s.StrataHipOrdinal = &pin
	if got := strataHipOf(t, s); got == nil || *got != 1 {
		t.Errorf("setting: hipOrdinal = %v, want 1", got)
	}
}

func TestGenerate_StrataHipOrdinalKeepsRecordedOne(t *testing.T) {
	withCard(t, 24, true)
	dataDir, launcher := strataFixture(t, map[string]string{"strata-demo.json": "demo"})
	file := filepath.Join(dataDir, "install", "strata-demo.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(string(raw), `"backend": "hip",`, `"backend": "hip", "hip_ordinal": 2,`, 1)
	if body == string(raw) {
		t.Fatal("fixture has no backend line")
	}
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	calls := stubStrataHip(t, []strataHipDevice{{Index: 0, Name: "x"}})
	if got := strataHipOf(t, strataSettings(t, launcher)); got != nil {
		t.Errorf("recorded hip_ordinal overridden: hipOrdinal = %d", *got)
	}
	if *calls != 0 {
		t.Errorf("probed %d times for a run config that records its ordinal", *calls)
	}
}

func TestStrataDeviceExe_FindsHipPackage(t *testing.T) {
	dataDir := t.TempDir()
	name := "strata-device"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for _, d := range []string{
		filepath.Join("shapes", "q4_lite", "engine", "0.1.74-windows-x86_64-hip-rdna3"),
		filepath.Join("shapes", "q4_lite", "engine", "0.1.74-windows-x86_64-cuda"),
	} {
		dir := filepath.Join(dataDir, "components", d)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got := strataDeviceExe(dataDir)
	if !strings.Contains(got, "-hip-rdna3") {
		t.Errorf("strataDeviceExe = %q, want the HIP package's lister", got)
	}
	if strataDeviceExe(t.TempDir()) != "" {
		t.Error("found a lister in an empty data dir")
	}
}
