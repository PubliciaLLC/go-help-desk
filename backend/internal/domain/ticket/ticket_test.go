package ticket_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/stretchr/testify/require"
)

func TestGenerateTrackingNumber(t *testing.T) {
	cases := []struct {
		name   string
		prefix string
		year   int
		seq    int64
		want   ticket.TrackingNumber
	}{
		{name: "default prefix", prefix: "GHD", year: 2026, seq: 1, want: "GHD-2026-000001"},
		{name: "sequence is zero-padded to six", prefix: "GHD", year: 2026, seq: 42, want: "GHD-2026-000042"},
		{name: "six digits is not truncated", prefix: "GHD", year: 2026, seq: 999999, want: "GHD-2026-999999"},
		{name: "beyond six digits keeps growing", prefix: "GHD", year: 2026, seq: 1000000, want: "GHD-2026-1000000"},

		// An instance that predates the rename sets this back, so its series
		// stays consistent with tracking numbers already in customers' inboxes.
		{name: "a configured prefix is used", prefix: "OHD", year: 2025, seq: 7, want: "OHD-2025-000007"},
		{name: "digits are allowed", prefix: "IT2", year: 2026, seq: 3, want: "IT2-2026-000003"},
		{name: "eight characters is the limit", prefix: "ABCDEFGH", year: 2026, seq: 3, want: "ABCDEFGH-2026-000003"},

		// Falling back rather than refusing: this runs when a customer is
		// opening a ticket, and an admin's typo must not stop them.
		{name: "empty falls back to the default", prefix: "", year: 2026, seq: 5, want: "GHD-2026-000005"},
		{name: "lowercase falls back", prefix: "ghd", year: 2026, seq: 5, want: "GHD-2026-000005"},
		{name: "a hyphen falls back", prefix: "GH-D", year: 2026, seq: 5, want: "GHD-2026-000005"},
		{name: "too long falls back", prefix: "ABCDEFGHI", year: 2026, seq: 5, want: "GHD-2026-000005"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, ticket.GenerateTrackingNumber(tc.prefix, tc.year, tc.seq))
		})
	}
}

func TestValidateTrackingPrefix(t *testing.T) {
	for _, ok := range []string{"GHD", "OHD", "A", "IT2", "ABCDEFGH", "12345678"} {
		require.NoError(t, ticket.ValidateTrackingPrefix(ok), "%q should be accepted", ok)
	}

	// A hyphen is rejected because it is the field separator: "GH-D-2026-000001"
	// cannot be split back into prefix, year and sequence unambiguously.
	for _, bad := range []string{"", " ", "ghd", "GH D", "GH-D", "GHD!", "ABCDEFGHI", "GHD\n"} {
		require.ErrorIs(t, ticket.ValidateTrackingPrefix(bad), ticket.ErrInvalidTrackingPrefix,
			"%q should be rejected", bad)
	}
}

// TestDefaultTrackingPrefix pins the value itself. Changing it changes what
// every new instance mints, which is a product decision rather than a tidy-up.
func TestDefaultTrackingPrefix(t *testing.T) {
	require.Equal(t, "GHD", ticket.DefaultTrackingPrefix)
	require.NoError(t, ticket.ValidateTrackingPrefix(ticket.DefaultTrackingPrefix),
		"the default must itself be valid, or every fallback produces a malformed number")
}

func TestCanTransitionStatus(t *testing.T) {
	statusClosed := ticket.Status{Name: ticket.StatusNameClosed, Kind: ticket.StatusKindSystem}
	statusResolved := ticket.Status{Name: ticket.StatusNameResolved, Kind: ticket.StatusKindSystem}
	statusCustom := ticket.Status{Name: "In Progress", Kind: ticket.StatusKindCustom}

	cases := []struct {
		name    string
		to      ticket.Status
		role    user.Role
		wantErr bool
	}{
		// Admins can do anything
		{name: "admin → closed", to: statusClosed, role: user.RoleAdmin, wantErr: false},
		{name: "admin → resolved", to: statusResolved, role: user.RoleAdmin, wantErr: false},
		{name: "admin → custom", to: statusCustom, role: user.RoleAdmin, wantErr: false},

		// Staff can go anywhere except Closed
		{name: "staff → resolved", to: statusResolved, role: user.RoleStaff, wantErr: false},
		{name: "staff → custom", to: statusCustom, role: user.RoleStaff, wantErr: false},
		{name: "staff → closed", to: statusClosed, role: user.RoleStaff, wantErr: true},

		// Users cannot set status
		{name: "user → new", to: ticket.Status{Name: ticket.StatusNameNew}, role: user.RoleUser, wantErr: true},
		{name: "user → custom", to: statusCustom, role: user.RoleUser, wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ticket.CanTransitionStatus(tc.to, tc.role)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

// Priority reaching the database unvalidated failed the CHECK constraint after
// NextSeq had already consumed a tracking number, so a typo cost a 500 and a
// permanent gap in the sequence. Empty is not a typo — it is "unspecified", and
// both callers were defaulting it to medium themselves.
func TestCreate_PriorityValidation(t *testing.T) {
	cases := []struct {
		name     string
		priority ticket.Priority
		wantErr  bool
		want     ticket.Priority
	}{
		{name: "empty defaults to medium", priority: "", want: ticket.PriorityMedium},
		{name: "critical", priority: ticket.PriorityCritical, want: ticket.PriorityCritical},
		{name: "low", priority: ticket.PriorityLow, want: ticket.PriorityLow},
		{name: "unknown word", priority: "urgent", wantErr: true},
		{name: "wrong case", priority: "HIGH", wantErr: true},
		{name: "whitespace", priority: " high", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			reporter := uuid.New()
			got, err := h.svc.Create(context.Background(), ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
				Subject: "Printer offline", Description: "d",
				CategoryID:     uuid.New(),
				Priority:       tc.priority,
				ReporterUserID: &reporter,
			})
			if tc.wantErr {
				require.ErrorIs(t, err, ticket.ErrValidation)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got.Priority)
		})
	}
}

// The wire format is a contract with the frontend (#183 reads sla_paused_seconds
// as a plain number, not nanoseconds). pending_since is nil on most tickets, so
// it must be absent rather than rendered as null; sla_paused_seconds has no
// such "unset" state — a ticket that has never paused legitimately holds 0 —
// so it is always present.
func TestTicket_JSONContract_SLAPauseFields(t *testing.T) {
	t.Run("not pending: pending_since is absent, sla_paused_seconds is present", func(t *testing.T) {
		tk := ticket.Ticket{ID: uuid.New(), SLAPausedSeconds: 0}

		b, err := json.Marshal(tk)
		require.NoError(t, err)

		var got map[string]any
		require.NoError(t, json.Unmarshal(b, &got))

		require.NotContains(t, got, "pending_since", "a nil PendingSince must not render as null")
		require.Contains(t, got, "sla_paused_seconds")
		require.Equal(t, float64(0), got["sla_paused_seconds"])
	})

	t.Run("currently pending: pending_since is an RFC3339 timestamp", func(t *testing.T) {
		since := time.Date(2026, 9, 13, 10, 0, 0, 0, time.UTC)
		tk := ticket.Ticket{ID: uuid.New(), PendingSince: &since, SLAPausedSeconds: 42}

		b, err := json.Marshal(tk)
		require.NoError(t, err)

		var got map[string]any
		require.NoError(t, json.Unmarshal(b, &got))

		require.Equal(t, "2026-09-13T10:00:00Z", got["pending_since"])
		require.Equal(t, float64(42), got["sla_paused_seconds"],
			"seconds as a plain number the frontend can read, not a nanosecond duration")
	})
}

// CanChangePriority is the one rule behind every 403 a priority change answers
// (#443): staff and admin only. ChangePriority applies it itself and the PATCH
// handler asks it before saving anything else in the request.
func TestCanChangePriority(t *testing.T) {
	cases := []struct {
		name    string
		role    user.Role
		wantErr bool
	}{
		{name: "admin may", role: user.RoleAdmin},
		{name: "staff may", role: user.RoleStaff},
		{name: "reporting user may not", role: user.RoleUser, wantErr: true},
		{name: "no role may not", role: user.Role(""), wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ticket.CanChangePriority(tc.role)
			if tc.wantErr {
				require.ErrorIs(t, err, ticket.ErrForbidden)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
