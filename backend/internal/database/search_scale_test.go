package database_test

// Not a test of behaviour: the ticket search baseline of #1163 at 1,000,000
// tickets and 5,000,000 replies, skipped unless BENCH_SEARCH_OUT names a
// directory for the results. .github/workflows/search-scale.yml runs it. It
// seeds the database TEST_DATABASE_URL names, which must be empty.

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	benchDeepOffset = 10000 // page 201
	benchMaxSamples = 20
	benchMinSamples = 3
	benchCaseBudget = 3 * time.Second
	benchInserts    = 200
)

// percentile is the nearest-rank percentile, so with fewer than 20 samples the
// p95 is the slowest.
func percentile(ds []time.Duration, p float64) time.Duration {
	s := slices.Clone(ds)
	slices.Sort(s)
	return s[max(int(math.Ceil(p*float64(len(s))))-1, 0)]
}

func msOf(d time.Duration) string {
	return strconv.FormatFloat(float64(d.Microseconds())/1000, 'f', 1, 64)
}

func TestSearchScale(t *testing.T) {
	out := os.Getenv("BENCH_SEARCH_OUT")
	if out == "" {
		t.Skip("BENCH_SEARCH_OUT is not set")
	}
	require.NoError(t, os.MkdirAll(filepath.Join(out, "plans"), 0o755))
	size := func(env string, def int) int {
		if v := os.Getenv(env); v != "" {
			n, err := strconv.Atoi(v)
			require.NoError(t, err)
			return n
		}
		return def
	}
	tickets, replies := size("BENCH_TICKETS", 1_000_000), size("BENCH_REPLIES", 5_000_000)
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	ctx := context.Background()
	seedSearchBench(t, db, tickets, replies, os.Stdout)

	var summary strings.Builder
	say := func(format string, a ...any) { fmt.Fprintf(&summary, format+"\n", a...) }
	// Written after every section, so a run that is cut short still reports.
	flush := func() {
		require.NoError(t, os.WriteFile(filepath.Join(out, "summary.md"), []byte(summary.String()), 0o644))
	}

	var version string
	require.NoError(t, db.SQL.QueryRowContext(ctx, `SELECT version()`).Scan(&version))
	say("# Ticket search baseline\n\n%s\n\n%d tickets, %d replies.\n", version, tickets, replies)
	say("| setting | value |\n|---|---|")
	for _, name := range []string{"shared_buffers", "work_mem", "effective_cache_size", "random_page_cost", "max_parallel_workers_per_gather", "jit"} {
		var v string
		require.NoError(t, db.SQL.QueryRowContext(ctx, `SELECT current_setting($1)`, name).Scan(&v))
		say("| %s | %s |", name, v)
	}
	say("\n| relation | size |\n|---|---|")
	rows, err := db.SQL.QueryContext(ctx, `SELECT relname, pg_size_pretty(pg_relation_size(oid)) FROM pg_class
		WHERE relnamespace = 'public'::regnamespace AND (relname LIKE 'ticket%') AND pg_relation_size(oid) > 10000000
		ORDER BY pg_relation_size(oid) DESC`)
	require.NoError(t, err)
	for rows.Next() {
		var n, s string
		require.NoError(t, rows.Scan(&n, &s))
		say("| %s | %s |", n, s)
	}
	require.NoError(t, rows.Err())
	rows.Close()

	say("\n| marker | tickets (own text) | replies | of them internal |\n|---|---|---|---|")
	for _, w := range []string{markRare, markUncommon, markPercent, markQuarter, markOld, markInternal} {
		var nt, nr, ni int
		require.NoError(t, db.SQL.QueryRowContext(ctx, `SELECT count(*) FROM tickets WHERE search_vector @@ to_tsquery('english', $1)`, w+":*").Scan(&nt))
		require.NoError(t, db.SQL.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE internal) FROM ticket_replies WHERE body_tsv @@ to_tsquery('english', $1)`, w+":*").Scan(&nr, &ni))
		say("| %s | %d | %d | %d |", w, nt, nr, ni)
	}
	flush()

	// Timed with the product's own limits: what a user gets today.
	live := ticketstore.NewWithDB(db.Queries, db.SQL)
	// Explained with long limits, so the plan of the statement that misses its
	// limit is still recorded. Each in a transaction of its own, which is where
	// the search asks for its custom plan.
	explain := func(f ticket.Filter) (*planRecorder, error) {
		tx, err := db.SQL.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		rec := &planRecorder{DBTX: tx, tx: tx, explain: "EXPLAIN (ANALYZE, BUFFERS) "}
		explained := ticketstore.New(dbgen.New(rec)).
			WithReplyTimeout(2 * time.Minute).WithListTimeout(2 * time.Minute)
		_, err = explained.ListFilteredWithMeta(ctx, f)
		return rec, err
	}
	// Plans that break a rule, reported once everything has been written out.
	var badPlans []string

	csvFile, err := os.Create(filepath.Join(out, "cases.csv"))
	require.NoError(t, err)
	defer csvFile.Close()
	cw := csv.NewWriter(csvFile)
	require.NoError(t, cw.Write([]string{"term", "query", "caller", "replies", "sort", "offset", "samples", "first_ms",
		"p50_ms", "p95_ms", "rows", "outcome", "explain_ms", "seq_scans", "indexes", "buffers"}))

	type key struct {
		term, caller string
		replies      bool
	}
	type group struct {
		samples      []time.Duration
		worst        time.Duration
		worstCase    string
		dropped, out int // cases whose reply arm was dropped, or that got no answer
	}
	groups := map[key]*group{}
	var order []key
	sorts := []ticket.SortKey{ticket.SortRelevance, ticket.SortNumber, ticket.SortSubject, ticket.SortStatus,
		ticket.SortPriority, ticket.SortSLA, ticket.SortCreated, ticket.SortUpdated}

	for _, term := range benchTerms {
		plans, err := os.Create(filepath.Join(out, "plans", strings.ReplaceAll(term.name, "%", "pct")+".txt"))
		require.NoError(t, err)
		for _, c := range benchCallers {
			for _, withReplies := range []bool{false, true} {
				k := key{term.name, c.name, withReplies}
				g := &group{}
				groups[k] = g
				order = append(order, k)
				for _, sortKey := range sorts {
					for _, offset := range []int{0, benchDeepOffset} {
						f := c.filter(term, sortKey, withReplies, offset)
						if sortKey == ticket.SortRelevance {
							f.Sort = "" // what a search with no chosen column sorts by
						}
						label := fmt.Sprintf("sort=%s offset=%d", sortKey, offset)

						var ds []time.Duration
						var first, spent time.Duration
						var got int
						outcome := "ok"
						for i := 0; i <= benchMaxSamples && (i <= benchMinSamples || spent < benchCaseBudget); i++ {
							start := time.Now()
							res, err := live.ListFilteredWithMeta(ctx, f)
							// The request reads the reply excerpts of its page too.
							if err == nil && res.Replies.ExcerptsApply() && len(res.Tickets) > 0 {
								ids := make([]uuid.UUID, len(res.Tickets))
								for j, tk := range res.Tickets {
									ids[j] = tk.ID
								}
								_, err = live.ReplyMatches(ctx, f, ids)
							}
							d := time.Since(start)
							switch {
							case errors.Is(err, ticket.ErrListTimeout):
								outcome = "no-answer(503)"
							case err != nil:
								require.NoError(t, err, "%s %s %s", term.name, c.name, label)
							case res.Replies.Searched != nil && !*res.Replies.Searched:
								outcome = "replies-dropped"
							}
							got = len(res.Tickets)
							if i == 0 {
								first = d // not a sample: caches and the statement are cold
								continue
							}
							ds = append(ds, d)
							spent += d
						}

						var seq, idx, buffers, execMS string
						rec, err := explain(f)
						if err != nil {
							fmt.Fprintf(plans, "=== %s replies=%v %s: %v\n\n", c.name, withReplies, label, err)
						}
						for i, q := range rec.queries {
							if strings.Contains(q, "name: SearchTickets") {
								seq, idx, buffers, execMS = planFacts(rec.plans[i])
								where := fmt.Sprintf("%s %s replies=%v %s", term.name, c.name, withReplies, label)
								if term.target == targetRare && planBigSeqScan.MatchString(rec.plans[i]) {
									badPlans = append(badPlans, "sequential scan for a rare word: "+where)
								}
								if !c.internal && (len(scansReadingInternal(rec.plans[i])) > 0 || strings.Contains(rec.plans[i], "reply_tsv_internal")) {
									badPlans = append(badPlans, "requester plan reads internal notes: "+where)
								}
								fmt.Fprintf(plans, "=== %s replies=%v %s\n%s\n", c.name, withReplies, label, rec.plans[i])
							}
						}

						p95 := percentile(ds, 0.95)
						require.NoError(t, cw.Write([]string{term.name, term.q, c.name, strconv.FormatBool(withReplies),
							string(sortKey), strconv.Itoa(offset), strconv.Itoa(len(ds)), msOf(first), msOf(percentile(ds, 0.5)), msOf(p95),
							strconv.Itoa(got), outcome, execMS, seq, idx, buffers}))
						cw.Flush()
						require.NoError(t, cw.Error())

						g.samples = append(g.samples, ds...)
						if p95 > g.worst {
							g.worst, g.worstCase = p95, label
						}
						switch outcome {
						case "replies-dropped":
							g.dropped++
						case "no-answer(503)":
							g.out++
						}
					}
				}
				fmt.Printf("BENCH %-20s %-13s replies=%-5v p95=%sms worst=%sms (%s)\n", term.name, c.name, withReplies,
					msOf(percentile(g.samples, 0.95)), msOf(g.worst), g.worstCase)
			}
		}
		require.NoError(t, plans.Close())
	}

	say("\n## Search latency (ms), all sorts, page 1 and offset %d\n", benchDeepOffset)
	say("p95 is over every sample of the row's 16 cases. \"Worst case\" is the slowest single sort and page by its own p95. Dropped: cases answered without the replies after the %s limit. 503: cases not answered.\n", ticketstore.DefaultReplyTimeout)
	say("| search | caller | replies | p50 | p95 | worst case p95 | worst case | target | met | dropped | 503 |\n|---|---|---|---|---|---|---|---|---|---|---|")
	for _, k := range order {
		g := groups[k]
		target, met := "-", "-"
		for _, term := range benchTerms {
			if term.name == k.term && term.target > 0 {
				target, met = msOf(term.target), "yes"
				if percentile(g.samples, 0.95) > term.target || g.out > 0 || g.dropped > 0 {
					met = "NO"
				}
			}
		}
		say("| %s | %s | %v | %s | %s | %s | %s | %s | %s | %d | %d |", k.term, k.caller, k.replies,
			msOf(percentile(g.samples, 0.5)), msOf(percentile(g.samples, 0.95)), msOf(g.worst), g.worstCase, target, met, g.dropped, g.out)
	}
	flush()

	say("\n## Reply insert (ms), %d each, one connection\n", benchInserts)
	say("| ticket | p50 | p95 | max |\n|---|---|---|---|")
	author := benchAdmin
	for _, tc := range []struct {
		name string
		g    int
	}{{"about 5 replies", tickets/2 + 1}, {fmt.Sprintf("%d+ replies", benchBigThread), tickets / 2}} {
		var id uuid.UUID
		require.NoError(t, db.SQL.QueryRowContext(ctx, `SELECT md5('t' || $1::int)::uuid`, tc.g).Scan(&id))
		var body string
		require.NoError(t, db.SQL.QueryRowContext(ctx, `SELECT body FROM ticket_replies LIMIT 1`).Scan(&body))
		var ds []time.Duration
		for range benchInserts {
			r := ticket.Reply{ID: uuid.New(), TicketID: id, AuthorID: &author, Body: body,
				BodyFormat: ticket.TextFormatPlain, NotifyCustomer: true, CreatedAt: time.Now()}
			start := time.Now()
			require.NoError(t, live.CreateReply(ctx, r))
			ds = append(ds, time.Since(start))
		}
		say("| %s | %s | %s | %s |", tc.name, msOf(percentile(ds, 0.5)), msOf(percentile(ds, 0.95)), msOf(slices.Max(ds)))
	}
	flush()
	fmt.Println(summary.String())
	require.Empty(t, badPlans)
}
