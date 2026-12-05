package admin_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// The SLA alert settings (#670) decide what staff are told, not who may sign
// in, so they need a session and no fresh proof. Like their siblings
// (sla_enabled, the staff_email_*_override keys) they are known to PATCH and
// session writes: since 1.3.0 no key may change them (C-04).
func TestSLASettings_KnownAndSessionWritten(t *testing.T) {
	require.Equal(t, "staff_email_sla_override", admin.KeyStaffEmailSLAOverride)
	for _, key := range []string{admin.KeySLAAlertsEnabled, admin.KeyStaffEmailSLAOverride} {
		require.True(t, admin.IsKnownKey(key), key)
		pol, _ := admin.Policy(key)
		require.Equal(t, admin.WriterSession, pol.Writer, key)
	}
	for _, key := range []string{admin.KeyStaffEmailAssignedOverride, admin.KeyStaffEmailActivityOverride, admin.KeyStaffEmailGroupOverride} {
		pol, _ := admin.Policy(key)
		require.Equal(t, admin.WriterSession, pol.Writer, "sibling %s", key)
	}
}

// The fourth staff-email override reads like the other three: unset,
// unrecognised or unreadable is "user", never a forced value.
func TestStaffEmailSLAOverride(t *testing.T) {
	cases := []struct {
		name string
		raw  []byte // nil: no row
		want notification.OverrideMode
	}{
		{"no row defers to the user", nil, notification.OverrideUser},
		{"user", []byte(`"user"`), notification.OverrideUser},
		{"on", []byte(`"on"`), notification.OverrideOn},
		{"off", []byte(`"off"`), notification.OverrideOff},
		{"uppercase is not a mode", []byte(`"ON"`), notification.OverrideUser},
		{"unknown is not a mode", []byte(`"always"`), notification.OverrideUser},
		{"not a string is not a mode", []byte(`42`), notification.OverrideUser},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeAdminStore()
			if tc.raw != nil {
				store.data[admin.KeyStaffEmailSLAOverride] = tc.raw
			}
			got := admin.NewService(store).StaffEmailSLAOverride(context.Background())
			require.Equal(t, tc.want, got)
		})
	}
}
