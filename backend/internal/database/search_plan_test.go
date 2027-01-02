package database_test

import (
	"context"
	"io"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// requesterReadsInternal lists the scans of ticket_replies in a plan that do
// not leave internal notes out. A requester's search must have none: a note may
// not decide which tickets they get (GIN index entries aside, whose rows are
// read only through such a scan).
func scansReadingInternal(plan string) (bad []string) {
	for _, node := range strings.Split(plan, "->") {
		if planReplyScan.MatchString(node) && !planNotInternal.MatchString(node) {
			bad = append(bad, strings.TrimSpace(node))
		}
	}
	return bad
}

var (
	planReplyScan   = regexp.MustCompile(` on ticket_replies( \w+)?[ \n]`)
	planNotInternal = regexp.MustCompile(`NOT (\w+\.)?internal`)
	planBigSeqScan  = regexp.MustCompile(`Seq Scan on (tickets|ticket_replies)\b`)
)

// How the store's search statement is executed (#1163): run with -v to read it.
//
// A table this small is read in full when that is cheapest, so sequential scans
// are switched off here: one that is still in a plan is an arm no index can
// serve. The 1,000,000-ticket job (search_scale_test.go) makes the same
// assertions with the planner left alone.
func TestSearch_Plans(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	seedSearchBench(t, db, 2000, 10000, io.Discard)

	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, `SET LOCAL enable_seqscan = off`)
	require.NoError(t, err)
	rec := &planRecorder{DBTX: tx, tx: tx, explain: "EXPLAIN (ANALYZE, BUFFERS) "}
	ts := ticketstore.New(dbgen.New(rec)).
		WithReplyTimeout(time.Minute).WithListTimeout(time.Minute)
	for _, c := range benchCallers {
		for _, term := range benchTerms {
			for _, replies := range []bool{false, true} {
				rec.queries, rec.plans = nil, nil
				_, err := ts.ListFilteredWithMeta(ctx, c.filter(term, "", replies, 0))
				require.NoError(t, err)
				found := false
				for i, q := range rec.queries {
					if !strings.Contains(q, "name: SearchTickets") {
						continue
					}
					found = true
					seq, idx, buffers, ms := planFacts(rec.plans[i])
					require.NotEmpty(t, buffers, "no buffers in the plan:\n%s", rec.plans[i])
					t.Logf("%-13s %-20s replies=%-5v %sms seq=[%s] index=[%s] %s", c.name, term.name, replies, ms, seq, idx, buffers)
					if term.target == targetRare {
						assert.NotRegexp(t, planBigSeqScan, rec.plans[i], "%s %s replies=%v", c.name, term.name, replies)
					}
					if !c.internal {
						assert.Empty(t, scansReadingInternal(rec.plans[i]), "%s %s:\n%s", c.name, term.name, rec.plans[i])
						assert.NotContains(t, rec.plans[i], "reply_tsv_internal", "%s %s", c.name, term.name)
						if replies {
							assert.Regexp(t, planReplyScan, rec.plans[i], "the check needs a reply scan to look at")
						}
					}
				}
				require.True(t, found, "the search statement was not recorded")
			}
		}
	}
}
