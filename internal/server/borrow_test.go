package server

import (
	"strings"
	"testing"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/config"
	"github.com/quartermaster-labs/quartermaster/internal/link"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServer_Borrow(t *testing.T) {
	here, there := newEchoRouter("near"), newEchoRouter("far")
	there.models["big"] = true
	near, far, id := linkPair(t, link.AccessModels, here, there)
	cfg := far.config()
	cfg.Models = map[string]config.ModelConfig{"m1": {}, "big": {}}
	far.cfg.Store(&cfg)
	require.Eventually(t, func() bool { return usable(near.machines.Machines()[0]) }, 10*time.Second, 20*time.Millisecond)

	const chat, big = "/v1/chat/completions", `{"model":"big"}`
	assert.Equal(t, 404, machineCall(near, "POST", chat, big).Code, "off until a machine is chosen")
	assert.NotContains(t, machineCall(near, "GET", "/v1/models", "").Body.String(), `"big"`)

	assert.Equal(t, 404, machineCall(near, "PUT", "/api/machines/borrow", `{"machine":"nobody"}`).Code)
	assert.Equal(t, 400, machineCall(near, "PUT", "/api/machines/borrow", `{}`).Code)
	require.Equal(t, 204, machineCall(near, "PUT", "/api/machines/borrow", `{"machine":"`+id+`"}`).Code)

	w := machineCall(near, "POST", chat, big)
	assert.Equal(t, 200, w.Code)
	assert.True(t, strings.HasPrefix(w.Body.String(), "far "+chat), w.Body.String())
	assert.Contains(t, w.Body.String(), big, "the request arrives as it was sent")
	assert.Equal(t, "living-room", w.Header().Get(answeredBy))
	assert.Contains(t, machineCall(near, "GET", "/v1/models", "").Body.String(), `"big"`)
	assert.Contains(t, machineCall(near, "GET", "/llms.txt", "").Body.String(), "also takes the models of Living Room")

	// A model that is here runs here, and a neighbour gets no further than before.
	assert.True(t, strings.HasPrefix(machineCall(near, "POST", chat, `{"model":"m1"}`).Body.String(), "near "))
	assert.Equal(t, 404, machineCall(near, "POST", chat, big, from("192.168.1.9:1")).Code)
	assert.NotContains(t, machineCall(near, "GET", "/v1/models", "", from("192.168.1.9:1")).Body.String(), `"big"`)
	assert.Equal(t, 404, machineCall(near, "POST", chat, `{"model":"nowhere"}`).Code)

	// The other direction does not lead back: one hop only.
	require.NoError(t, far.machines.SetBorrow(far.machines.Machines()[0].ID()))
	assert.Equal(t, 404, machineCall(near, "POST", chat, `{"model":"nowhere"}`).Code)

	require.NoError(t, near.machines.Remove(id))
	assert.Empty(t, near.machines.Borrow())
	assert.Equal(t, 404, machineCall(near, "POST", chat, big).Code)
}
