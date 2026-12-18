package admin_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// An upgrade from 1.2 has no row for mcp_connections_enabled, and "absent" has
// to read as off: people cannot connect assistants until an administrator turns
// it on.
func TestMCPConnectionsEnabled_AbsentIsOff(t *testing.T) {
	svc := admin.NewService(newFakeAdminStore())
	require.False(t, svc.MCPConnectionsEnabled(context.Background()))
}

func TestMCPConnectionsEnabled_Stored(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{"on", "true", true},
		{"off", "false", false},
		// A damaged row must not switch a feature on.
		{"a string", `"true"`, false},
		{"null", "null", false},
		{"garbage", "{", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := newFakeAdminStore()
			st.data[admin.KeyMCPConnectionsEnabled] = []byte(tc.raw)
			require.Equal(t, tc.want, admin.NewService(st).MCPConnectionsEnabled(context.Background()))
		})
	}
}

func TestMCPConnectionsEnabled_ReadFaultIsOff(t *testing.T) {
	svc := admin.NewService(failingGetStore{newFakeAdminStore(), errors.New("database is down")})
	require.False(t, svc.MCPConnectionsEnabled(context.Background()))
}

// ReadMCPConnectionsEnabled is the same answer with the fault kept: absent is
// off with no error, a stored boolean is itself, and a read fault or a value
// that is not a boolean is an error, so the /mcp path can answer it as one.
func TestReadMCPConnectionsEnabled(t *testing.T) {
	ctx := context.Background()
	fault := errors.New("database is down")
	cases := []struct {
		name    string
		store   admin.Store
		want    bool
		wantErr bool
	}{
		{"absent is off, no error", newFakeAdminStore(), false, false},
		{"stored true", &fakeAdminStore{data: map[string][]byte{admin.KeyMCPConnectionsEnabled: []byte("true")}}, true, false},
		{"stored false", &fakeAdminStore{data: map[string][]byte{admin.KeyMCPConnectionsEnabled: []byte("false")}}, false, false},
		{"not a boolean", &fakeAdminStore{data: map[string][]byte{admin.KeyMCPConnectionsEnabled: []byte(`"yes"`)}}, false, true},
		{"database fault", failingGetStore{newFakeAdminStore(), fault}, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := admin.NewService(tc.store).ReadMCPConnectionsEnabled(ctx)
			require.Equal(t, tc.want, got)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

// The reader hands the allow-list's raw JSON over untouched: parsing it, and
// failing closed when it cannot be parsed, belongs to connection.ParseAllowList.
func TestMCPConnectionRedirectHosts(t *testing.T) {
	ctx := context.Background()

	t.Run("absent is not present and not an error", func(t *testing.T) {
		raw, present, err := admin.NewService(newFakeAdminStore()).MCPConnectionRedirectHosts(ctx)
		require.NoError(t, err)
		require.False(t, present)
		require.Nil(t, raw)
	})

	t.Run("stored value comes back as written", func(t *testing.T) {
		st := newFakeAdminStore()
		st.data[admin.KeyMCPConnectionRedirectHosts] = []byte(`["claude.ai", "localhost"]`)
		raw, present, err := admin.NewService(st).MCPConnectionRedirectHosts(ctx)
		require.NoError(t, err)
		require.True(t, present)
		require.JSONEq(t, `["claude.ai","localhost"]`, string(raw))
	})

	t.Run("a stored value that is not an array is still handed over", func(t *testing.T) {
		st := newFakeAdminStore()
		st.data[admin.KeyMCPConnectionRedirectHosts] = []byte(`{"x":1}`)
		raw, present, err := admin.NewService(st).MCPConnectionRedirectHosts(ctx)
		require.NoError(t, err)
		require.True(t, present)
		require.Equal(t, `{"x":1}`, string(raw))
	})

	// A fault is not "absent": absent means no restriction, so a read that
	// failed must say so and let the caller refuse.
	t.Run("a read fault is an error, never absent", func(t *testing.T) {
		raw, present, err := admin.NewService(failingGetStore{newFakeAdminStore(), errors.New("database is down")}).MCPConnectionRedirectHosts(ctx)
		require.Error(t, err)
		require.False(t, errors.Is(err, admin.ErrSettingNotFound))
		require.False(t, present)
		require.Nil(t, raw)
	})
}

// Both settings widen who may hold a credential or where a code is sent, so a
// leaked API key must not change them, and a stale session must not either:
// step-up, and shown in the dump.
func TestMCPConnectionKeys_AreKnownAndStepUp(t *testing.T) {
	for _, k := range []string{admin.KeyMCPConnectionsEnabled, admin.KeyMCPConnectionRedirectHosts} {
		require.True(t, admin.IsKnownKey(k), k)
		p, ok := admin.Policy(k)
		require.True(t, ok, k)
		require.Equal(t, admin.WriterStepUp, p.Writer, k)
		require.Equal(t, admin.DumpShown, p.Dump, k)
	}
	require.Equal(t, "mcp_connections_enabled", admin.KeyMCPConnectionsEnabled)
	require.Equal(t, "mcp_connection_redirect_hosts", admin.KeyMCPConnectionRedirectHosts)
}
