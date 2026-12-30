package database_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// The settings and the entry that records them commit together, or neither does.
func TestSetMany_AuditEntry(t *testing.T) {
	f := newSPPairFx(t)
	require.NoError(t, f.svc.SetString(f.ctx, admin.KeySiteName, "Old"))
	e := f.entry("security_settings_changed")

	require.NoError(t, f.store.SetMany(f.ctx, map[string][]byte{admin.KeySiteName: []byte(`"New"`)}, &e))
	require.Equal(t, 1, f.audited(t))

	// The same id again cannot be stored.
	err := f.store.SetMany(f.ctx, map[string][]byte{admin.KeySiteName: []byte(`"Newer"`)}, &e)
	require.ErrorContains(t, err, "writing audit entry")
	got, err := f.svc.GetString(f.ctx, admin.KeySiteName)
	require.NoError(t, err)
	require.Equal(t, "New", got)
	require.Equal(t, 1, f.audited(t))
}
