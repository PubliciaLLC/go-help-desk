package database_test

// The data behind the ticket search baseline (#1163), shared by the small plan
// record that runs with every database test and the 1,000,000-ticket job.

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"math"
	"math/rand/v2"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/replyindex"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// Marker words. Search matches by prefix, so none may be a prefix of a
// vocabulary word or of another marker.
const (
	markRare     = "quorvex"   // 0.001% of tickets and of replies
	markUncommon = "blimfar"   // 0.1%
	markPercent  = "drosket"   // 1%
	markQuarter  = "vantrel"   // 25%
	markOld      = "fennigold" // only on the oldest 1% of tickets
	markInternal = "sivrane"   // only in internal notes
)

const (
	benchSentences = 50000
	benchBigThread = 500 // replies on the one long ticket
)

func benchID(suffix string) uuid.UUID {
	return uuid.MustParse("00000000-0000-0000-0000-0000000000" + suffix)
}

var (
	benchAdmin     = benchID("a1")
	benchStaff     = benchID("b1") // one group: category 0 and one type of category 1
	benchRequester = benchID("c1")
)

type benchCaller struct {
	name     string
	actor    uuid.UUID
	vis      ticket.Visibility
	internal bool
}

var benchCallers = []benchCaller{
	{"admin", benchAdmin, ticket.VisibilityAll, true},
	{"scoped-staff", benchStaff, ticket.VisibilityScoped, true},
	{"requester", benchRequester, ticket.VisibilityReporter, false},
}

type benchTerm struct {
	name, q string
	target  time.Duration // the owner's p95 target at full size; 0 = none given
}

const (
	targetRare   = 100 * time.Millisecond
	targetCommon = 500 * time.Millisecond
)

var benchTerms = []benchTerm{
	{"rare-0.001%", markRare, targetRare},
	{"rare-0.1%", markUncommon, targetRare},
	{"common-1%", markPercent, targetCommon},
	{"common-25%", markQuarter, targetCommon},
	{"old-tickets-only", markOld, targetRare},
	{"internal-notes-only", markInternal, targetRare},
	{"number-2-chars", "42", 0},
	{"two-words-markers", markUncommon + " " + markQuarter, 0},
	{"two-words-plain", "printer error", 0},
}

func (c benchCaller) filter(term benchTerm, sort ticket.SortKey, replies bool, offset int) ticket.Filter {
	return ticket.Filter{
		ActorID: c.actor, Visibility: c.vis, IncludeInternal: c.internal,
		Query: term.q, SearchReplies: replies, Sort: sort, Limit: 50, Offset: offset,
	}
}

// benchVocabulary is about 4,000 words, most used first: English and help desk
// words, then made-up ones, with numbers mixed through.
func benchVocabulary(r *rand.Rand) []string {
	words := strings.Fields(`the to a is and it not on i my for in of when with this can after please
		printer error email password login network computer laptop screen update software user account
		access file server issue problem working help new phone office system window install restart
		message open close slow down connect drive shared folder vpn wifi monitor keyboard mouse dock
		outlook browser page click button report request team meeting calendar invite sync mailbox
		license expired reset locked failed cannot unable since morning yesterday today again still
		tried works stopped crash freeze blank black blue cable port adapter battery charger power
		toner paper jam scan copy fax queue driver version upgrade patch reboot profile settings
		permission denied certificate warning popup attachment download upload backup restore deleted
		missing lost changed moved ticket manager department floor room building desk remote home`)
	syll := []string{"ba", "co", "de", "fu", "gi", "ha", "jo", "ke", "li", "mu", "ne", "po", "ra", "su", "ti", "wa", "ze", "lo", "mi", "ta"}
	for len(words) < 4000 {
		var w strings.Builder
		for range 2 + r.IntN(3) {
			w.WriteString(syll[r.IntN(len(syll))])
		}
		words = append(words, w.String())
	}
	for i, n := range []string{"42", "404", "500", "10", "11", "365", "2019", "4200", "1042", "8080"} {
		words[40+i*37] = n
	}
	for i := 600; i < len(words); i += 23 {
		words[i] = fmt.Sprint(r.IntN(10000))
	}
	return words
}

// h is a repeatable pseudo-random number in [0, n) for row and salt.
func h(row string, salt, n int) string {
	return fmt.Sprintf("((hashint8((%s)::bigint * 1000 + %d) & 2147483647) %% %d)", row, salt, n)
}

// textOf is the SELECT expression and the joins for n sentences picked for row,
// under aliases starting with alias.
func textOf(alias, row string, n, salt int) (expr, joins string) {
	var e, j []string
	for k := range n {
		a := fmt.Sprintf("%s%d", alias, k)
		e = append(e, a+".s")
		j = append(j, fmt.Sprintf("JOIN bench_sentences %[1]s ON %[1]s.id = %[2]s", a, h(row, salt+k, benchSentences)))
	}
	return "concat_ws(' ', " + strings.Join(e, ", ") + ")", strings.Join(j, "\n")
}

// markers appends the marker words row g (a ticket or a reply) carries.
func markers(row, oldCond string, rows int) string {
	rareAt := min(12345, rows/2)
	return fmt.Sprintf(`
		|| CASE WHEN (%[1]s) %% 100000 = %[2]d THEN ' %[3]s' ELSE '' END
		|| CASE WHEN %[4]s = 0 THEN ' %[5]s' ELSE '' END
		|| CASE WHEN %[6]s = 0 THEN ' %[7]s' ELSE '' END
		|| CASE WHEN %[8]s = 0 THEN ' %[9]s' ELSE '' END
		|| CASE WHEN %[10]s AND %[11]s = 0 THEN ' %[12]s' ELSE '' END`,
		row, rareAt, markRare,
		h(row, 901, 1000), markUncommon,
		h(row, 902, 100), markPercent,
		h(row, 903, 4), markQuarter,
		oldCond, h(row, 904, 10), markOld)
}

// inChunks runs stmt ($1..$2, inclusive) over 1..total on four connections.
func inChunks(t *testing.T, db *sql.DB, total int, stmt string) {
	t.Helper()
	const chunk = 50000
	var wg sync.WaitGroup
	next := make(chan int)
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var failed error
			for from := range next {
				if failed == nil {
					_, failed = db.ExecContext(context.Background(), stmt, from, min(from+chunk-1, total))
				}
			}
			errs <- failed
		}()
	}
	for from := 1; from <= total; from += chunk {
		next <- from
	}
	close(next)
	wg.Wait()
	for range 4 {
		require.NoError(t, <-errs)
	}
}

// seedSearchBench fills an EMPTY migrated database, builds the reply search
// indexes as the server does, and analyzes. About 10% of replies are internal
// and about 3 tickets in 9 have a type.
func seedSearchBench(t *testing.T, db *testutil.DB, tickets, replies int, progress io.Writer) {
	t.Helper()
	ctx := context.Background()
	start := time.Now()
	step := func(what string) {
		fmt.Fprintf(progress, "seed: %s at %s\n", what, time.Since(start).Round(time.Second))
	}
	exec := func(q string, args ...any) {
		_, err := db.SQL.ExecContext(ctx, q, args...)
		require.NoError(t, err, q)
	}
	var existing int
	require.NoError(t, db.SQL.QueryRowContext(ctx, `SELECT count(*) FROM tickets`).Scan(&existing))
	require.Zero(t, existing, "the search benchmark seeds an empty database only")

	r := rand.New(rand.NewPCG(1163, 1))
	vocab := benchVocabulary(r)
	for _, w := range vocab {
		require.NotRegexp(t, regexp.MustCompile("^("+strings.Join([]string{markRare, markUncommon, markPercent, markQuarter, markOld, markInternal}, "|")+")"), w)
	}
	exec(`CREATE TABLE bench_sentences (id int PRIMARY KEY, s text NOT NULL)`)
	for from := 0; from < benchSentences; from += 5000 {
		batch := make([]string, 5000)
		for i := range batch {
			ws := make([]string, 10)
			for k := range ws {
				// Log-uniform rank: close to the Zipf spread of real text.
				ws[k] = vocab[int(math.Pow(float64(len(vocab)), r.Float64()))-1]
			}
			batch[i] = strings.Join(ws, " ")
		}
		exec(`INSERT INTO bench_sentences SELECT $1::int + n - 1, s FROM unnest($2::text[]) WITH ORDINALITY AS x(s, n)`, from, batch)
	}
	exec(`ANALYZE bench_sentences`)

	exec(`INSERT INTO users (id, email, display_name, role) VALUES
		($1,'admin@x.test','Admin','admin'), ($2,'staffg@x.test','Staff G1','staff'), ($3,'r0@x.test','Requester 0','user')`,
		benchAdmin, benchStaff, benchRequester)
	exec(`INSERT INTO users (id, email, display_name, role)
		SELECT md5('staff'||i)::uuid, 's'||i||'@x.test', 'Staff '||i, 'staff' FROM generate_series(1,4) i`)
	exec(`INSERT INTO users (id, email, display_name, role)
		SELECT md5('req'||i)::uuid, 'r'||i||'@x.test', 'Requester '||i, 'user' FROM generate_series(1,19999) i`)
	exec(`INSERT INTO categories (id, name, sort_order) SELECT md5('cat'||i)::uuid, 'Cat '||i, i FROM generate_series(0,9) i`)
	exec(`INSERT INTO types (id, category_id, name, sort_order)
		SELECT md5('type'||c||'-'||t)::uuid, md5('cat'||c)::uuid, 'Type '||c||'-'||t, t FROM generate_series(0,9) c, generate_series(0,2) t`)
	exec(`INSERT INTO groups (id, name) SELECT md5('group'||i)::uuid, 'G'||i FROM generate_series(1,3) i`)
	exec(`INSERT INTO group_members (group_id, user_id) VALUES (md5('group1')::uuid, $1)`, benchStaff)
	exec(`INSERT INTO group_scopes (group_id, category_id, type_id) VALUES
		(md5('group1')::uuid, md5('cat0')::uuid, NULL), (md5('group1')::uuid, md5('cat1')::uuid, md5('type1-0')::uuid)`)
	step("fixtures")

	oldTickets := tickets / 100
	// Two minutes apart, so 1,000,000 tickets span about four years.
	createdAt := func(g string) string {
		return fmt.Sprintf("now() - ((%d - (%s)) * interval '2 minutes') - interval '1 day'", tickets, g)
	}
	desc, joins := textOf("d", "g", 8, 1)
	subj, subjJoin := textOf("j", "g", 1, 100)
	// The requester reports about 500 tickets, at most half of them. Category,
	// status and reporter are hashed so they are independent of one another.
	every := max(tickets/500, 2)
	inChunks(t, db.SQL, tickets, fmt.Sprintf(`
		INSERT INTO tickets (id, tracking_number, subject, description, category_id, type_id, priority, status_id,
		                     assignee_user_id, assignee_group_id, reporter_user_id, created_at, updated_at,
		                     description_format, source_channel)
		SELECT md5('t'||g)::uuid, 'GHD-2023-' || lpad(g::text, 8, '0'),
		       %s,
		       %s %s,
		       md5('cat' || p.cat)::uuid,
		       CASE WHEN p.typ < 3 THEN md5('type' || p.cat || '-' || p.typ)::uuid END,
		       (ARRAY['low','medium','medium','high','critical'])[1 + g %% 5],
		       st.id,
		       CASE WHEN g %% 4 = 0 THEN md5('staff' || (1 + (g/4) %% 4))::uuid END,
		       CASE WHEN g %% 5 = 1 THEN md5('group' || (1 + (g/5) %% 3))::uuid END,
		       CASE WHEN p.req = 0 THEN '%s'::uuid ELSE md5('req' || (1 + g %% 19999))::uuid END,
		       %s, %s, 'plain', 'web'
		FROM generate_series($1::int, $2::int) g
		CROSS JOIN LATERAL (SELECT %s AS cat, %s AS typ, %s AS st, %s AS req) p
		%s
		%s
		JOIN statuses st ON st.name = CASE WHEN p.st < 7 THEN 'Closed' WHEN p.st = 7 THEN 'New' WHEN p.st = 8 THEN 'In Progress' ELSE 'Pending' END`,
		subj, desc, markers("g", fmt.Sprintf("g <= %d", oldTickets), tickets), benchRequester,
		createdAt("g"), createdAt("g"), h("g", 908, 10), h("g", 909, 9), h("g", 910, 10), h("g", 906, every), joins, subjJoin))
	step("tickets")

	// The first benchBigThread replies are one ticket's; the rest go round the others.
	big := tickets / 2
	// Filled by the preparer below, as on an upgraded instance: by the trigger,
	// millions of replies would rewrite each ticket once per reply.
	exec(`ALTER TABLE ticket_replies DISABLE TRIGGER ticket_replies_ticket_doc_trg`)
	body, rjoins := textOf("b", "i", 4, 200)
	ticketOf := fmt.Sprintf("(CASE WHEN i <= %d THEN %d ELSE 1 + i %% %d END)", benchBigThread, big, tickets)
	inChunks(t, db.SQL, replies, fmt.Sprintf(`
		INSERT INTO ticket_replies (id, ticket_id, author_id, body, internal, notify_customer, created_at, body_format)
		SELECT md5('reply'||i)::uuid, md5('t' || %[1]s)::uuid, md5('staff' || (1 + i %% 4))::uuid,
		       %[2]s %[3]s
		       || CASE WHEN %[9]s = 0 AND %[4]s = 0 THEN ' %[5]s' ELSE '' END,
		       %[9]s = 0, %[9]s <> 0,
		       %[6]s + (1 + i / %[7]d) * interval '1 minute', 'plain'
		FROM generate_series($1::int, $2::int) i
		%[8]s`,
		ticketOf, body, markers("i", fmt.Sprintf("%s <= %d", ticketOf, oldTickets), replies),
		h("i", 905, 100), markInternal, createdAt(ticketOf), tickets, rjoins, h("i", 907, 10)))
	step("replies")
	exec(`ALTER TABLE ticket_replies ENABLE TRIGGER ticket_replies_ticket_doc_trg`)

	// SLA records on the open tickets, so sort=sla has something to read.
	exec(`INSERT INTO sla_policies (id, name, response_target_min, resolution_target_min) VALUES (md5('sla')::uuid, 'bench', 240, 2880)`)
	exec(`INSERT INTO sla_records (ticket_id, policy_id)
		SELECT t.id, md5('sla')::uuid FROM tickets t JOIN statuses s ON s.id = t.status_id WHERE s.name <> 'Closed'`)
	exec(`DROP TABLE bench_sentences`)

	prep := replyindex.New(db.SQL, slog.New(slog.NewTextHandler(progress, nil)))
	prep.Pause, prep.EmptyPause = 0, 0
	res, err := prep.Prepare(ctx)
	require.NoError(t, err)
	require.True(t, res.Done)
	step("reply indexes")
	for _, table := range []string{"tickets", "ticket_replies", "sla_records", "users", "group_members", "group_scopes"} {
		exec(`VACUUM (ANALYZE) ` + table)
	}
	step("vacuum analyze")
}

var (
	planSeqScan = regexp.MustCompile(`(?:Parallel )?Seq Scan on (\w+)`)
	planBuffers = regexp.MustCompile(`Buffers: (shared[^\n]*)`)
	planExec    = regexp.MustCompile(`Execution Time: ([\d.]+) ms`)
	planIndex   = regexp.MustCompile(`Index (?:Only )?Scan (?:Backward )?(?:using|on) (\w+)`)
)

// planFacts is what the baseline records about one EXPLAIN (ANALYZE, BUFFERS):
// the sequential scans, the indexes, the whole statement's buffers and time.
func planFacts(plan string) (seqScans, indexes, buffers, execMS string) {
	uniq := func(re *regexp.Regexp) string {
		var out []string
		seen := map[string]bool{}
		for _, m := range re.FindAllStringSubmatch(plan, -1) {
			if !seen[m[1]] {
				seen[m[1]] = true
				out = append(out, m[1])
			}
		}
		return strings.Join(out, " ")
	}
	if m := planBuffers.FindStringSubmatch(plan); m != nil {
		buffers = m[1] // the first is the top node: the whole statement
	}
	if m := planExec.FindStringSubmatch(plan); m != nil {
		execMS = m[1]
	}
	return uniq(planSeqScan), uniq(planIndex), buffers, execMS
}
