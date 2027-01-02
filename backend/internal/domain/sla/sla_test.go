package sla_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/sla"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/stretchr/testify/require"
)

// The wire format is a contract with the frontend, and it was wrong for the
// entire life of this type: no struct tags meant Go marshalled the field names
// verbatim — {"ID":…,"CategoryID":…} — while types.ts reads id/category_id. All
// six fields disagreed, so the admin SLA table rendered undefined for every
// one. It went unnoticed because SLA is behind a flag that defaults off.
//
// Asserting the exact JSON rather than round-tripping through the same struct:
// a round trip passes no matter what the names are, which is precisely how this
// stayed invisible.
func TestPolicy_JSONContract(t *testing.T) {
	priority := ticket.PriorityHigh
	categoryID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	p := sla.Policy{
		ID:                  uuid.MustParse("22222222-2222-2222-2222-222222222222"),
		Name:                "Gold",
		Priority:            &priority,
		CategoryID:          &categoryID,
		ResponseTargetMin:   30,
		ResolutionTargetMin: 240,
	}

	b, err := json.Marshal(p)
	require.NoError(t, err)

	var got map[string]any
	require.NoError(t, json.Unmarshal(b, &got))

	require.Equal(t, map[string]any{
		"id":                    "22222222-2222-2222-2222-222222222222",
		"name":                  "Gold",
		"priority":              "high",
		"category_id":           "11111111-1111-1111-1111-111111111111",
		"response_target_min":   float64(30),
		"resolution_target_min": float64(240),
	}, got, "the JSON the frontend reads must not drift from these names")
}

// A catch-all policy has neither priority nor category. Both are omitempty, so
// the keys are absent rather than null — which is what lets the UI show "Any
// priority" instead of an empty badge.
func TestPolicy_JSONOmitsAnyPriorityAndCategory(t *testing.T) {
	b, err := json.Marshal(sla.Policy{Name: "Catch-all", ResponseTargetMin: 60, ResolutionTargetMin: 480})
	require.NoError(t, err)

	var got map[string]any
	require.NoError(t, json.Unmarshal(b, &got))

	require.NotContains(t, got, "priority", "a catch-all names no priority")
	require.NotContains(t, got, "category_id")
	require.Equal(t, "Catch-all", got["name"])
}

func TestRecord_JSONContract(t *testing.T) {
	at := time.Date(2026, 9, 13, 10, 0, 0, 0, time.UTC)
	b, err := json.Marshal(sla.Record{
		TicketID:        uuid.MustParse("33333333-3333-3333-3333-333333333333"),
		PolicyID:        uuid.MustParse("44444444-4444-4444-4444-444444444444"),
		FirstResponseAt: &at,
	})
	require.NoError(t, err)

	var got map[string]any
	require.NoError(t, json.Unmarshal(b, &got))

	require.Equal(t, "33333333-3333-3333-3333-333333333333", got["ticket_id"])
	require.Equal(t, "44444444-4444-4444-4444-444444444444", got["policy_id"])
	require.Contains(t, got, "first_response_at")
	require.NotContains(t, got, "resolved_at", "unset timestamps are absent, not null")
}

// ── Timer mechanics (pause / resume) ────────────────────────────────────────
//
// See docs/DESIGN.md, "SLA Tracking (v1)" → "Timer Mechanics (pause / resume)",
// and the design comment on #181: a target is measured against elapsed time
// since creation, MINUS time spent Pending, with the still-open interval added
// back in while the ticket is currently paused.

// pendingCreated is the fixed instant every Elapsed/breach case below measures
// from, so cases read as offsets from creation rather than repeating
// time.Now() arithmetic that would make failures hard to reason about.
var pendingCreated = time.Date(2026, 9, 13, 10, 0, 0, 0, time.UTC)

func TestElapsed(t *testing.T) {
	min := time.Minute

	cases := []struct {
		name string
		tk   ticket.Ticket
		at   time.Time
		want time.Duration
	}{
		{
			name: "no pauses",
			tk:   ticket.Ticket{CreatedAt: pendingCreated},
			at:   pendingCreated.Add(90 * min),
			want: 90 * min,
		},
		{
			name: "one closed interval",
			tk:   ticket.Ticket{CreatedAt: pendingCreated, SLAPausedSeconds: int64((30 * min).Seconds())},
			at:   pendingCreated.Add(90 * min),
			want: 60 * min,
		},
		{
			name: "two closed intervals summed",
			tk:   ticket.Ticket{CreatedAt: pendingCreated, SLAPausedSeconds: int64((45 * min).Seconds())},
			at:   pendingCreated.Add(90 * min),
			want: 45 * min,
		},
		{
			name: "currently pending",
			tk: ticket.Ticket{
				CreatedAt:    pendingCreated,
				PendingSince: timePtr(pendingCreated.Add(30 * min)),
			},
			at:   pendingCreated.Add(90 * min),
			want: 30 * min,
		},
		{
			name: "currently pending on top of a closed interval",
			tk: ticket.Ticket{
				CreatedAt:        pendingCreated,
				SLAPausedSeconds: int64((10 * min).Seconds()),
				PendingSince:     timePtr(pendingCreated.Add(30 * min)),
			},
			at:   pendingCreated.Add(90 * min),
			want: 20 * min,
		},
		{
			// The open interval started AFTER at: a reading taken as of an
			// earlier instant must not subtract pause time that had not
			// happened yet.
			name: "open interval started after at is clipped away",
			tk: ticket.Ticket{
				CreatedAt:    pendingCreated,
				PendingSince: timePtr(pendingCreated.Add(80 * min)),
			},
			at:   pendingCreated.Add(60 * min),
			want: 60 * min,
		},
		{
			name: "at equals created",
			tk:   ticket.Ticket{CreatedAt: pendingCreated},
			at:   pendingCreated,
			want: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, sla.ElapsedFrom(tc.tk.CreatedAt, 0, tc.tk, tc.at))
		})
	}
}

func timePtr(t time.Time) *time.Time { return &t }
func int64Ptr(n int64) *int64        { return &n }

// ── Restarted records (#443b) ────────────────────────────────────────────────
//
// A record written by a priority re-match carries its own clock start and the
// pause total as it stood then. ElapsedFrom is Elapsed with both supplied;
// Record.Elapsed reads them off the record.

func TestElapsedFrom(t *testing.T) {
	min := time.Minute
	x := pendingCreated.Add(60 * min) // the restart instant

	cases := []struct {
		name       string
		start      time.Time
		pausedBase int64
		tk         ticket.Ticket
		at         time.Time
		want       time.Duration
	}{
		{
			name:  "restarted at X is zero at X",
			start: x,
			tk:    ticket.Ticket{CreatedAt: pendingCreated},
			at:    x,
			want:  0,
		},
		{
			name:  "ten minutes after the restart",
			start: x,
			tk:    ticket.Ticket{CreatedAt: pendingCreated},
			at:    x.Add(10 * min),
			want:  10 * min,
		},
		{
			// Pause time before the restart does not count toward the new
			// record: the base cancels the ticket's whole earlier total.
			name:       "pause total before the restart is cancelled by the base",
			start:      x,
			pausedBase: int64((20 * min).Seconds()),
			tk:         ticket.Ticket{CreatedAt: pendingCreated, SLAPausedSeconds: int64((20 * min).Seconds())},
			at:         x.Add(10 * min),
			want:       10 * min,
		},
		{
			// Pending opened before the restart and still open: the base
			// holds the part of it that had elapsed by x, and the open
			// interval is clipped to at, so the record has not run at all.
			name:       "pending opened before the restart and still open",
			start:      x,
			pausedBase: int64((30 * min).Seconds()), // pending since x-30m
			tk:         ticket.Ticket{CreatedAt: pendingCreated, PendingSince: timePtr(x.Add(-30 * min))},
			at:         x.Add(15 * min),
			want:       0,
		},
		{
			// Pending opened before the restart and closed 5m after it: the
			// ticket's total grows by the whole interval (35m), the base
			// already holds 30m of it, so 5m comes off the new record.
			name:       "pending opened before the restart and closed after it",
			start:      x,
			pausedBase: int64((30 * min).Seconds()),
			tk:         ticket.Ticket{CreatedAt: pendingCreated, SLAPausedSeconds: int64((35 * min).Seconds())},
			at:         x.Add(20 * min),
			want:       15 * min, // 20m - 5m
		},
		{
			name:  "pending opened after the restart behaves as before",
			start: x,
			tk:    ticket.Ticket{CreatedAt: pendingCreated, PendingSince: timePtr(x.Add(5 * min))},
			at:    x.Add(20 * min),
			want:  5 * min,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, sla.ElapsedFrom(tc.start, tc.pausedBase, tc.tk, tc.at))
		})
	}
}

// Record.Elapsed reads the clock start and pause base off the record. A record
// with no StartedAt starts from the ticket's creation, which is what keeps every record written before 000043 behaving as it always did.
func TestRecord_Elapsed(t *testing.T) {
	min := time.Minute
	tk := ticket.Ticket{CreatedAt: pendingCreated, SLAPausedSeconds: int64((10 * min).Seconds())}
	at := pendingCreated.Add(90 * min)

	t.Run("nil StartedAt equals Elapsed", func(t *testing.T) {
		r := sla.Record{}
		require.Equal(t, sla.ElapsedFrom(tk.CreatedAt, 0, tk, at), r.Elapsed(tk, at))
		require.Equal(t, 80*min, r.Elapsed(tk, at))
	})

	t.Run("StartedAt and PausedSecondsAtStart are used", func(t *testing.T) {
		start := pendingCreated.Add(60 * min)
		r := sla.Record{StartedAt: &start, PausedSecondsAtStart: int64((10 * min).Seconds())}
		require.Equal(t, 30*min, r.Elapsed(tk, at))
	})
}
