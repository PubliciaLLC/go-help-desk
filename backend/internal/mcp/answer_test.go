package mcp

import (
	"bytes"
	"context"
	"log/slog"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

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
func TestListTickets_SummaryCostsAboutWhatItWeighs(t *testing.T) {
	huge := strings.Repeat("d", 50_000)
	l := listingOf(100)
	for i := range l.Tickets {
		l.Tickets[i].Description = huge
	}
	// A requester's rows are first narrowed to the keys they may have, by a
	// function REST shares (ticket.FilterForViewer), which round-trips each row
	// through a map: that costs more per row, and it is no part of this change.
	// The bound for it is still a small multiple of the answer, against the 100 MB
	// the descriptions made it.
	for role, times := range map[user.Role]int{user.RoleStaff: 6, user.RoleUser: 25} {
		t.Run(string(role), func(t *testing.T) {
			s := &Server{doors: &doorSpy{listing: l}}
			ctx, req := ctxAs(role), callToolRequest("list_tickets", map[string]any{})
			s.handleListTickets(ctx, req) // warm: package-level state (reflect caches) is allocated once

			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			res, err := s.handleListTickets(ctx, req)
			runtime.ReadMemStats(&after)
			require.NoError(t, err)
			require.False(t, res.IsError, resultText(t, res))
			text := resultText(t, res)

			allocated := after.TotalAlloc - before.TotalAlloc
			require.NotContains(t, text, "dddd", "the default answer has no description")
			require.Less(t, allocated, uint64(times*len(text)),
				"allocated %d bytes for an answer of %d: the descriptions were carried through", allocated, len(text))
		})
	}
}
