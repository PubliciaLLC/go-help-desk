package capability_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability/captest"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// The four capabilities of MCP connections and what each says to each
// persona. The matrix reads the same cells; these pin them where a person can
// read them.

const connectionsGate = "mcp_connections_enabled"

func TestConnectionCaps_Cells(t *testing.T) {
	type cell struct {
		cell capability.Cell
		gate string
	}
	gated, none := func(c capability.Cell) cell { return cell{c, connectionsGate} }, func(c capability.Cell) cell { return cell{c, ""} }
	for _, tc := range []struct {
		c    capability.Cap
		want [6]cell // anonymous, guest, requester, cc, staff, admin
	}{
		// Reading a request and cancelling it: an error request needs no sign-in, so
		// every cell is open while the switch is on. (A key is refused by the handler,
		// and the Exceptions say so: a public route has no cell that does.)
		{capability.MCPConnectRequest, [6]cell{
			gated(capability.Gated), gated(capability.Gated), gated(capability.Gated), gated(capability.Gated), gated(capability.Gated), gated(capability.Gated)}},
		// Approving needs a session, for every role, and the switch.
		{capability.MCPConnect, [6]cell{
			none(capability.Refused), none(capability.Refused),
			gated(capability.SessionOnly), gated(capability.SessionOnly), gated(capability.SessionOnly), gated(capability.SessionOnly)}},
		// A person's own list works whatever the switch says: ending access.
		{capability.AccountConnections, [6]cell{
			none(capability.Refused), none(capability.Refused),
			none(capability.SessionOnly), none(capability.SessionOnly), none(capability.SessionOnly), none(capability.SessionOnly)}},
		// Only an administrator's session sees or ends everybody's.
		{capability.AdminConnections, [6]cell{
			none(capability.Refused), none(capability.Refused), none(capability.Refused), none(capability.Refused), none(capability.Refused),
			none(capability.SessionOnly)}},
	} {
		for i, p := range []capability.Persona{capability.Anonymous, capability.Guest, capability.Requester, capability.CC, capability.Staff, capability.Admin} {
			r, ok := capability.Lookup(tc.c, p)
			require.True(t, ok, "%s is a row of the table", tc.c)
			require.Equal(t, tc.want[i].cell, r.Cell, "%s / %s", tc.c, p)
			require.Equal(t, tc.want[i].gate, r.Gate, "%s / %s", tc.c, p)
			require.Empty(t, r.MCP, "%s / %s: connecting is a person's act in a browser, there is no tool", tc.c, p)
		}
	}
}

// A key is told to use a session where the cell says so.
func TestConnectionCaps_MachineIsToldToUseASession(t *testing.T) {
	requester := viewer.Viewer{Kind: viewer.Requester}
	key := viewer.Viewer{Kind: viewer.Admin, Machine: true}

	require.ErrorIs(t, capability.Require(key, capability.MCPConnect), capability.ErrSessionRequired)
	require.ErrorIs(t, capability.Require(key, capability.AdminConnections), capability.ErrSessionRequired)
	require.ErrorIs(t, capability.Require(key, capability.AccountConnections), capability.ErrSessionRequired)
	require.NoError(t, capability.Require(requester, capability.AccountConnections))
	require.ErrorIs(t, capability.Require(requester, capability.AdminConnections), capability.ErrForbidden)
	require.NoError(t, capability.Require(requester, capability.MCPConnect))
}

// The profile is real, flips the one setting, and the gate reads it.
func TestConnectionCaps_ProfileOpensTheGate(t *testing.T) {
	for _, p := range []capability.Persona{capability.Anonymous, capability.Guest, capability.Requester, capability.Staff, capability.Admin} {
		require.False(t, captest.GateOpen(captest.BaseProfile, connectionsGate, p), "absent is off: the matrix database never went through /setup")
		require.True(t, captest.GateOpen("connections_on", connectionsGate, p), p.String())
		require.False(t, captest.GateOpen("mcp_off", connectionsGate, p), "MCP off is mcp_enabled's gate, not this one")
	}
	v, ok := captest.SettingValue("connections_on", connectionsGate)
	require.True(t, ok)
	require.Equal(t, "true", v)
}
