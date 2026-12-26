package setup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A client install takes no models folder and no engines, and over an existing
// install it leaves the folder that is set there alone.
func TestWizard_Client(t *testing.T) {
	c := Choices{Client: true, ModelsRoot: "D:/m", Components: []string{"llama-server", "yt-dlp", "sd-server"}}
	c.forClient()
	if c.ModelsRoot != "" || strings.Join(c.Components, ",") != "yt-dlp" {
		t.Fatalf("got %q, %v", c.ModelsRoot, c.Components)
	}

	dir := t.TempDir()
	install := func(c Choices) string {
		t.Helper()
		c.Dir = dir
		w := New(Options{})
		if err := w.Start(context.Background(), c); err != nil {
			t.Fatal(err)
		}
		for end := time.Now().Add(30 * time.Second); w.Status().Phase != PhaseDone; time.Sleep(5 * time.Millisecond) {
			if st := w.Status(); st.Phase == PhaseError || time.Now().After(end) {
				t.Fatalf("install: %+v", st)
			}
		}
		b, err := os.ReadFile(filepath.Join(dir, "config", "quartermaster-generate.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	models := filepath.ToSlash(filepath.Join(dir, "models"))
	if got := install(Choices{Client: true, ModelsRoot: models}); strings.Contains(got, models) {
		t.Errorf("a client got a models folder:\n%s", got)
	}
	install(Choices{ModelsRoot: models})
	if got := install(Choices{Client: true}); !strings.Contains(got, models) {
		t.Errorf("the models folder of the existing install is gone:\n%s", got)
	}
}
