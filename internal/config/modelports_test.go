package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestListenerModelSets_ModelPorts(t *testing.T) {
	cfg, err := LoadConfigFromReader(strings.NewReader(`
models:
  a: {cmd: "srv --port ${PORT}", listenPort: 1252}
  b: {cmd: "srv --port ${PORT}", listenPort: 1251}
  c: {cmd: "srv --port ${PORT}", listenPort: 1251}
  d: {cmd: "srv --port ${PORT}"}
`))
	require.NoError(t, err)
	assert.Equal(t, []int{1251, 1252}, cfg.ModelPorts())
	assert.Equal(t, map[string]map[string]bool{
		":1251": {"b": true, "c": true},
		":1252": {"a": true},
	}, cfg.ListenerModelSets())
	assert.Empty(t, cfg.ListenerAddrs(), "a model's port must not replace the main address")

	_, err = LoadConfigFromReader(strings.NewReader(`
models:
  a: {cmd: "srv --port ${PORT}", listenPort: 70000}
`))
	assert.ErrorContains(t, err, "not a port number")
}
