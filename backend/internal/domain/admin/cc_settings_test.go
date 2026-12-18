package admin_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// The guest position is the one place that says what a guest may do on the
// help desk: the public form (guest submission), copy recipients only, or off.
// Guest submission implies CC links; the third position is guest_cc_enabled on
// its own.
func TestGuestPosition_Table(t *testing.T) {
	cases := []struct {
		name       string
		submission bool
		guestCC    bool
		want       admin.GuestPosition
		linksOK    bool
	}{
		{"both off", false, false, admin.GuestPositionOff, false},
		{"copy recipients only", false, true, admin.GuestPositionCopyOnly, true},
		{"submission alone", true, false, admin.GuestPositionSubmission, true},
		{"submission and copy recipients", true, true, admin.GuestPositionSubmission, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			svc := admin.NewService(newFakeAdminStore())
			require.NoError(t, svc.SetBool(ctx, admin.KeyGuestSubmissionEnabled, tc.submission))
			require.NoError(t, svc.SetBool(ctx, admin.KeyGuestCCEnabled, tc.guestCC))

			sw, err := svc.ReadGuestSwitches(ctx)
			require.NoError(t, err)
			require.Equal(t, tc.want, sw.Position())
			require.Equal(t, tc.linksOK, sw.Position() != admin.GuestPositionOff)
		})
	}
}

// Both switches are absent on an upgrade and read as off. An unreadable value
// is off too: a switch that cannot be read never opens anything.
func TestCCSwitches_AbsentAndUnreadableAreOff(t *testing.T) {
	ctx := context.Background()
	store := newFakeAdminStore()
	svc := admin.NewService(store)
	require.False(t, svc.TicketCCEnabled(ctx))
	require.False(t, svc.GuestCCEnabled(ctx))

	store.data[admin.KeyTicketCCEnabled] = []byte(`"yes"`)
	store.data[admin.KeyGuestCCEnabled] = []byte(`null`)
	require.False(t, svc.TicketCCEnabled(ctx))
	require.False(t, svc.GuestCCEnabled(ctx))
}

// The three CC limits read their defaults when absent, and fall back to the
// default, not to the stored value, when stored out of range.
func TestCCLimits_DefaultsAndRanges(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		key  string
		read func(*admin.Service, context.Context) int
		def  int
		bad  int
		good int
	}{
		{"max per ticket", admin.KeyTicketCCMaxPerTicket, (*admin.Service).TicketCCMaxPerTicket, 10, 26, 25},
		{"adds per hour", admin.KeyTicketCCAddsPerHour, (*admin.Service).TicketCCAddsPerHour, 10, 51, 50},
		{"new per address per day", admin.KeyTicketCCNewPerAddressPerDay, (*admin.Service).TicketCCNewPerAddressPerDay, 3, 21, 20},
		{"guest adds per day", admin.KeyTicketCCGuestAddsPerDay, (*admin.Service).TicketCCGuestAddsPerDay, 100, 3, 1000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := admin.NewService(newFakeAdminStore())
			require.Equal(t, tc.def, tc.read(svc, ctx), "absent reads the default")

			require.NoError(t, svc.SetInt(ctx, tc.key, tc.bad))
			require.Equal(t, tc.def, tc.read(svc, ctx), "out of range reads the default")

			require.NoError(t, svc.SetInt(ctx, tc.key, tc.good))
			require.Equal(t, tc.good, tc.read(svc, ctx))
		})
	}
}
