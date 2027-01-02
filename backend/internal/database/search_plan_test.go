package database_test

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// Records, and does not yet judge, how the store's search statement is executed
// (#1163): run with -v to read it. A table this small is often read in full
// because that is cheapest, so the figures that matter are the 1,000,000-ticket
// job's (search_scale_test.go); this one keeps that job's seed and recorder
// working on every run.
func TestSearch_RecordPlans(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	seedSearchBench(t, db, 2000, 10000, io.Discard)

	rec := &planRecorder{DBTX: db.SQL, tx: db.SQL, explain: "EXPLAIN (ANALYZE, BUFFERS) "}
	ts := ticketstore.New(dbgen.New(rec)).
		WithReplyLimits(ticketstore.DefaultReplyCap, time.Minute).WithListTimeout(time.Minute)
	for _, c := range benchCallers {
		for _, term := range benchTerms {
			for _, replies := range []bool{false, true} {
				rec.queries, rec.plans = nil, nil
				_, err := ts.ListFilteredWithMeta(ctx, c.filter(term, "", replies, 0))
				require.NoError(t, err)
				found := false
				for i, q := range rec.queries {
					if !strings.Contains(q, "name: ListTicketsFiltered") {
						continue
					}
					found = true
					seq, idx, buffers, ms := planFacts(rec.plans[i])
					require.NotEmpty(t, buffers, "no buffers in the plan:\n%s", rec.plans[i])
					t.Logf("%-13s %-20s replies=%-5v %sms seq=[%s] index=[%s] %s", c.name, term.name, replies, ms, seq, idx, buffers)
				}
				require.True(t, found, "the list statement was not recorded")
			}
		}
	}
}
