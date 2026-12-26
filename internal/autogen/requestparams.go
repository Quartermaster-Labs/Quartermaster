package autogen

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/quartermaster-labs/quartermaster/internal/config"
	"gopkg.in/yaml.v3"
)

// Request parameters: the model's `filters:` block (internal/config/filters.go),
// which the server applies to the JSON body of every request.

// ParseSetParams reads the editor's text for setParams: one `name: value` per
// line, the way config.yaml writes it. JSON is YAML, so a pasted object works too.
// It refuses what the config would silently ignore (the protected fields) or fail
// to load on (an unknown ${macro}, which takes every other model down with it).
func ParseSetParams(text string) (map[string]any, error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	if strings.Contains(text, "${") {
		return nil, errors.New("${...} macros are not available here")
	}
	var m map[string]any
	if err := yaml.Unmarshal([]byte(text), &m); err != nil {
		return nil, errors.New("write one `name: value` per line, or a JSON object")
	}
	for _, p := range config.ProtectedParams {
		if _, ok := m[p]; ok {
			return nil, fmt.Errorf("%q cannot be changed, it is what picks the model", p)
		}
	}
	return m, nil
}

// SetParamsText is the inverse, for showing stored parameters in the editor.
func SetParamsText(m map[string]any) string {
	if len(m) == 0 {
		return ""
	}
	out, err := yaml.Marshal(m)
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(string(out), "\n")
}

func writeRequestParams(b *strings.Builder, ov *Override) {
	strip := (config.Filters{StripParams: ov.StripParams}).SanitizedStripParams()
	if ov.StripParams == NoneSentinel {
		strip = nil
	}
	if len(strip) == 0 && len(ov.SetParams) == 0 {
		return
	}
	b.WriteString("    filters:\n")
	if len(strip) > 0 {
		fmt.Fprintf(b, "      stripParams: %q\n", strings.Join(strip, ", "))
	}
	if len(ov.SetParams) > 0 {
		b.WriteString("      setParams:\n")
		b.WriteString(indentYAML(SetParamsText(ov.SetParams), "        "))
	}
}

func mergeRequestParams(o *Override, v VariantSpec) {
	o.StripParams = inheritStr(v.StripParams, o.StripParams)
	if len(v.SetParams) == 0 {
		return
	}
	// A new map: o is a copy of the model's override, and shares its maps.
	merged := maps.Clone(o.SetParams)
	if merged == nil {
		merged = map[string]any{}
	}
	maps.Copy(merged, v.SetParams)
	o.SetParams = merged
}
