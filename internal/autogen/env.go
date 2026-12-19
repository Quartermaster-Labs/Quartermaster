package autogen

import (
	"fmt"
	"regexp"
	"runtime"
	"strings"
)

// Launch environment.
//
// The config layer has always accepted a per-model `env:` list (it came with the
// llama-swap fork and the process layer appends it to the spawn environment), but
// autogen writes that file, so the only env a generated model ever had was the
// device pin autogen derives itself. Backend builds with env-only knobs (a llama.cpp
// fork's GGML_* switches, a HIP/CUDA runtime toggle) could not be configured at all
// short of wrapping the exe in a script.
//
// Env now comes from three layers, merged by variable name with the later layer
// winning, over QM's own build defaults (faStageDefaultEnv: the rdna-boosts FA
// staging arena off, which any layer below replaces to opt back in):
//
//  1. the pins autogen derives (CUDA_DEVICE_ORDER, *_VISIBLE_DEVICES);
//  2. the backend registry row (BackendEntry.Env): what a BUILD needs, applied to
//     every model launched with it;
//  3. the model (Override.Env), with a variant's own lines layered on top (see
//     inheritEnv): what one model needs.
//
// The user layers win over the derived pins on purpose: someone writing
// HIP_VISIBLE_DEVICES by hand knows something the probe does not.
//
// Each layer is free text, one NAME=VALUE per line, so it reads and edits like the
// custom-args box. Blank lines and #comments are ignored. A malformed line is
// rejected when the setting is saved (ValidateEnvText); generation has no error
// path, so a line that slipped past is dropped there rather than emitted.

var envNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ParseEnvText splits an env text box into NAME=VALUE entries. The value is kept
// verbatim after the first '=' (it may itself contain '=' or spaces); the name is
// trimmed and must be a plain identifier. Returns the good entries and one error
// per bad line, so the caller can choose between rejecting and dropping.
func ParseEnvText(text string) ([]string, []error) {
	var out []string
	var errs []error
	for i, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		name = strings.TrimSpace(name)
		if !ok || !envNameRe.MatchString(name) {
			errs = append(errs, fmt.Errorf("env line %d: %q is not NAME=VALUE", i+1, line))
			continue
		}
		out = append(out, name+"="+value)
	}
	return out, errs
}

// ValidateEnvText is the save-time check for an env text box: nil when every
// non-blank, non-comment line is NAME=VALUE. The sentinel "none" is accepted (a
// variant uses it to drop the model's env).
func ValidateEnvText(text string) error {
	if isNone(text) {
		return nil
	}
	if _, errs := ParseEnvText(text); len(errs) > 0 {
		return errs[0]
	}
	return nil
}

// envKey is the name part of NAME=VALUE, folded the way the OS compares it:
// Windows environment names are case-insensitive, POSIX ones are not.
func envKey(kv string) string {
	name, _, _ := strings.Cut(kv, "=")
	if runtime.GOOS == "windows" {
		return strings.ToUpper(name)
	}
	return name
}

// mergeEnv layers NAME=VALUE lists: a later layer's value replaces an earlier
// one's, at the earlier one's position, so the emitted order stays stable as a
// value changes.
func mergeEnv(layers ...[]string) []string {
	var out []string
	at := map[string]int{}
	for _, layer := range layers {
		for _, kv := range layer {
			k := envKey(kv)
			if i, ok := at[k]; ok {
				out[i] = kv
				continue
			}
			at[k] = len(out)
			out = append(out, kv)
		}
	}
	return out
}

// inheritEnv resolves a variant's env against the model's: empty inherits the
// model's lines, the sentinel drops them, and anything else is layered ON TOP of
// them (not instead of them, unlike the other free-form knobs), because env is a
// set of named values and a variant almost always means "these as well".
func inheritEnv(variant, model string) string {
	switch v := strings.TrimSpace(variant); {
	case v == "":
		return model
	case isNone(v):
		return ""
	case strings.TrimSpace(model) == "":
		return variant
	default:
		return model + "\n" + variant
	}
}

// backendEnv returns the env of the registry row a model launches with. The row
// is the model's explicit backend id when it names one, else the row whose path
// is the exe the emitter resolved (the auto-pick). A derived build row (Build,
// hidden in the editor) carries no env of its own and inherits its managed row's.
func backendEnv(s Settings, ov *Override, exe string) []string {
	var row *BackendEntry
	if ov != nil {
		if id := strings.TrimSpace(ov.Backend); id != "" {
			for i := range s.Backends {
				if s.Backends[i].ID == id {
					row = &s.Backends[i]
					break
				}
			}
		}
	}
	if row == nil && strings.TrimSpace(exe) != "" {
		exe = strings.TrimSpace(exe)
		for i := range s.Backends {
			e := &s.Backends[i]
			if strings.TrimSpace(e.Path) != exe {
				continue
			}
			// a managed or manual row beats a build row on the same path: that
			// is the one the editor shows, so it is where env is written
			if row == nil || (row.Build && !e.Build) {
				row = e
			}
		}
	}
	if row == nil {
		return nil
	}
	text := row.Env
	if strings.TrimSpace(text) == "" && row.Build && row.Component != "" {
		for _, e := range s.Backends {
			if e.Managed && !e.Build && e.Component == row.Component {
				text = e.Env
				break
			}
		}
	}
	env, _ := ParseEnvText(text)
	return env
}

// launchEnv is the merged env a model entry is emitted with.
func launchEnv(s Settings, ov *Override, exe string, pins []string) []string {
	var model []string
	if ov != nil {
		model, _ = ParseEnvText(ov.Env)
	}
	return mergeEnv(faStageDefaultEnv(exe), pins, backendEnv(s, ov, exe), model)
}

// writeLaunchEnv emits the model entry's env block, or nothing when every layer
// is empty (so a config without env settings is byte-identical to before).
func writeLaunchEnv(b *strings.Builder, s Settings, ov *Override, exe string, pins []string) {
	env := launchEnv(s, ov, exe, pins)
	if len(env) == 0 {
		return
	}
	b.WriteString("    env:\n")
	for _, kv := range env {
		fmt.Fprintf(b, "      - %q\n", kv)
	}
}
