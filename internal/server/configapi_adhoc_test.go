package server

import (
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/config"
)

// An ad-hoc load must not be calibratable: its key names the generated profile,
// but the post-load check would measure the ad-hoc command and file the result
// as that profile's VRAM credit.
func TestServer_AdhocModelConfig_DropsCalibration(t *testing.T) {
	mc := config.ModelConfig{
		Cmd:            "llama-server -m a.gguf -c 503808",
		CalibrationKey: "25ccc7d8bf354ac2",
		VramCreditGB:   1.25,
		Env:            []string{"A=1"},
	}
	got := adhocModelConfig(mc, "llama-server -m a.gguf -c 131072")
	if got.Cmd != "llama-server -m a.gguf -c 131072" {
		t.Errorf("Cmd = %q, want the ad-hoc command", got.Cmd)
	}
	if got.CalibrationKey != "" || got.VramCreditGB != 0 {
		t.Errorf("calibration kept: key %q credit %.2f", got.CalibrationKey, got.VramCreditGB)
	}
	if len(got.Env) != 1 || got.Env[0] != "A=1" {
		t.Errorf("Env = %v, want it untouched", got.Env)
	}
}
