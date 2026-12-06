package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// A failure to serialise an answer says "internal error" and nothing of what
// went wrong; the detail is logged, as storeErr does for a store's.
func TestJSONResult_SerialisationFailureIsGenericAndLogged(t *testing.T) {
	var logged bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	defer slog.SetDefault(prev)

	res, err := jsonResult(context.Background(), map[string]any{"subject": make(chan int)})
	require.NoError(t, err)
	require.True(t, res.IsError)
	require.Equal(t, "internal error", resultText(t, res))
	require.Contains(t, logged.String(), "unsupported type", "the detail is in the log")
	require.NotContains(t, logged.String(), "subject", "and only the detail")
}

// A page of summaries costs about what it weighs. A hundred tickets with a
// 50,000-byte description each used to be marshalled, parsed and rewritten whole
// (about 16 times the 7 MB of input) to produce an answer of 30 KB. The
// description is blanked before anything is marshalled, so the cost follows the
// answer.
//
// This is not measured in bytes allocated: runtime.MemStats is the whole
// process's, so whatever else is running (a server another test left behind, the
// race detector's own bookkeeping, sync.Pool being switched off under -race)
// lands in the window, and the test failed one run in a hundred. It is pinned
// from three sides that do not move with the process:
//   - the answer carries no description, and is smaller than one description;
//   - what the walker is given, the marshalled page, is smaller than one
//     description too (rewriteText sizes its output buffer from its input, so an
//     input of 7 MB is a 7 MB buffer for an answer of 40 KB);
//   - the walker's allocations are counted per row (testing.AllocsPerRun);
//   - bytes, as a guard with a wide margin and the least of several runs, because
//     a count cannot see a description that is carried (it is one string, one
//     allocation, however long): a page that carries them costs 170 times its
//     answer, and whatever else the process allocates only ever adds, so the
//     least of five runs is the handler's own.
func TestListTickets_SummaryCostsAboutWhatItWeighs(t *testing.T) {
	const rows = 100
	// Not "d": a UUID is hex, and a row id with four of them in a row is a
	// fault in the test, about one run in forty.
	huge := strings.Repeat("Q", 50_000)
	l := listingOf(rows)
	for i := range l.Tickets {
		l.Tickets[i].Description = huge
	}

	// A requester's rows are first narrowed to the keys they may have, by a
	// function REST shares (ticket.FilterForViewer), which round-trips each row
	// through a map: that costs more per row, and it is no part of this change.
	for _, tc := range []struct {
		role         user.Role
		allocsPerRow float64 // the handler, measured, with room
		bytesTimes   uint64  // times the answer's size, with room for the race detector
	}{
		{user.RoleStaff, 16, 25},
		{user.RoleUser, 80, 60},
	} {
		t.Run(string(tc.role), func(t *testing.T) {
			s := &Server{doors: &doorSpy{listing: l}}
			ctx, req := ctxAs(tc.role), callToolRequest("list_tickets", map[string]any{})

			res, err := s.handleListTickets(ctx, req)
			require.NoError(t, err)
			require.False(t, res.IsError, resultText(t, res))
			text := resultText(t, res)
			require.NotContains(t, text, "QQQQ", "the default answer has no description")
			require.Less(t, len(text), len(huge), "a hundred rows of summaries, smaller than one description")

			// What the walker is handed: the summaries, marshalled.
			filtered, err := ticket.FilterForViewer(viewerOf(ctx), summaries(l.Tickets))
			require.NoError(t, err)
			in, err := json.Marshal(filtered)
			require.NoError(t, err)
			require.Less(t, len(in), len(huge), "the descriptions are blanked before anything is marshalled")

			least := ^uint64(0)
			for i := 0; i < 5; i++ {
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				_, _ = s.handleListTickets(ctx, req)
				runtime.ReadMemStats(&after)
				least = min(least, after.TotalAlloc-before.TotalAlloc)
			}
			require.Less(t, least, tc.bytesTimes*uint64(len(text)),
				"allocated %d bytes for an answer of %d: the descriptions were carried through", least, len(text))

			perRun := testing.AllocsPerRun(5, func() { _, _ = s.handleListTickets(ctx, req) })
			t.Logf("%s: %.0f allocations for %d rows: %.1f a row", tc.role, perRun, rows, perRun/rows)
			require.LessOrEqual(t, perRun/rows, tc.allocsPerRow,
				"allocations a row: the summary's cost follows the answer")
		})
	}
}

// What the walker allocates for a row it is told to drop a member of does not
// grow with the member's length: it is skipped, not copied. (Its output buffer
// is sized from its input, so the bytes do follow the input: that is why the
// test above holds the input, not just the answer, to a size.)
func TestRewrite_DroppedMemberIsNotCopied(t *testing.T) {
	row := func(description string) []byte {
		b, err := json.Marshal([]map[string]any{{"id": "1", "subject": "Subject", "description": description}})
		require.NoError(t, err)
		return b
	}
	short, long := row("ab"), row(strings.Repeat("Q", 50_000))
	drop := map[string]bool{"description": true}

	var outShort, outLong string
	aShort := testing.AllocsPerRun(20, func() { outShort, _ = rewriteText(short, drop) })
	aLong := testing.AllocsPerRun(20, func() { outLong, _ = rewriteText(long, drop) })
	require.Equal(t, outShort, outLong, "the description is not in either answer")
	require.LessOrEqual(t, aLong, aShort, "dropping a member does not cost more for a longer one")
}
