package outboxstore_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/outboxstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// Run against a real connection pool rather than the usual rolled-back
// transaction: claiming is about concurrent statements, and one transaction
// serialises them by construction. Each test gets a database of its own, so
// nothing is left behind and nothing else can claim its rows.

func newStore(t *testing.T) (*outboxstore.Store, *testutil.DB, func()) {
	t.Helper()
	db, closeDB := testutil.NewIsolatedDB(t)
	return outboxstore.New(dbgen.New(db.SQL)), db, closeDB
}

func enqueue(t *testing.T, s *outboxstore.Store, n int) map[uuid.UUID]bool {
	t.Helper()
	ids := map[uuid.UUID]bool{}
	for range n {
		id := uuid.New()
		require.NoError(t, s.Enqueue(context.Background(), id, "email", []byte(`{"type":"ticket.created"}`)))
		ids[id] = true
	}
	return ids
}

// Several workers claiming at once — several replicas, or one replica's
// worker overlapping itself — must never be handed the same row, or a
// customer gets the same email twice.
func TestClaim_ConcurrentWorkersNeverShareARow(t *testing.T) {
	s, _, done := newStore(t)
	defer done()
	want := enqueue(t, s, 200)

	var (
		mu    sync.Mutex
		seen  = map[uuid.UUID]int{}
		wg    sync.WaitGroup
		start = make(chan struct{})
	)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			// Bounded: 200 rows in batches of 7 empty well inside this, and
			// a claim that hands back leased rows (the lease check broken)
			// would otherwise loop until the test timeout instead of failing.
			for range 100 {
				rows, err := s.Claim(context.Background(), "email", 7, time.Minute)
				if err != nil {
					t.Error(err)
					return
				}
				if len(rows) == 0 {
					return
				}
				mu.Lock()
				for _, r := range rows {
					seen[r.ID]++
				}
				mu.Unlock()
			}
		}()
	}
	close(start)
	wg.Wait()

	require.Len(t, seen, len(want), "some rows were never claimed")
	for id, n := range seen {
		require.True(t, want[id])
		require.Equal(t, 1, n, "row %s was claimed by %d workers", id, n)
	}
}

// A claimed row belongs to its worker until the lease runs out, and then is
// due again — the case of a worker that died mid-send. Each claim counts as
// an attempt, so a row that kills its worker every time still runs out.
func TestClaim_LeaseHoldsThenExpires(t *testing.T) {
	s, _, done := newStore(t)
	defer done()
	enqueue(t, s, 1)

	rows, err := s.Claim(context.Background(), "email", 10, time.Second)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, 1, rows[0].Attempts)

	again, err := s.Claim(context.Background(), "email", 10, time.Second)
	require.NoError(t, err)
	require.Empty(t, again, "a leased row was handed out again")

	time.Sleep(1100 * time.Millisecond)
	again, err = s.Claim(context.Background(), "email", 10, time.Second)
	require.NoError(t, err)
	require.Len(t, again, 1, "a row whose lease ran out was not reclaimed")
	require.Equal(t, 2, again[0].Attempts)
}

// Each channel has its own worker loop, so a claim for one must leave the
// others' rows alone, attempts included.
func TestClaim_TakesOnlyItsOwnChannel(t *testing.T) {
	s, _, done := newStore(t)
	defer done()
	ctx := context.Background()
	mail, hook := uuid.New(), uuid.New()
	require.NoError(t, s.Enqueue(ctx, mail, "email", []byte(`{"type":"ticket.created"}`)))
	require.NoError(t, s.Enqueue(ctx, hook, "webhook", []byte(`{"type":"ticket.created"}`)))

	rows, err := s.Claim(ctx, "email", 10, time.Minute)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, mail, rows[0].ID)
	require.False(t, rows[0].QueuedAt.IsZero(), "the claim did not say when the row was queued")

	rows, err = s.Claim(ctx, "webhook", 10, time.Minute)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, hook, rows[0].ID)
	require.Equal(t, 1, rows[0].Attempts, "the email claim counted against the webhook row")
}

// Rescheduled rows wait for their time; failed rows are never claimed; a
// delivered row is gone; old failed rows are cleaned up.
func TestRetryFailDelete(t *testing.T) {
	s, db, done := newStore(t)
	defer done()
	ctx := context.Background()
	enqueue(t, s, 3)

	rows, err := s.Claim(ctx, "email", 10, time.Minute)
	require.NoError(t, err)
	require.Len(t, rows, 3)
	later, failed, delivered := rows[0].ID, rows[1].ID, rows[2].ID

	require.NoError(t, s.Retry(ctx, later, time.Now().Add(time.Hour), "smtp down"))
	require.NoError(t, s.Fail(ctx, failed, "gave up"))
	require.NoError(t, s.Delete(ctx, delivered))

	again, err := s.Claim(ctx, "email", 10, time.Minute)
	require.NoError(t, err)
	require.Empty(t, again, "a rescheduled or failed row was claimed early")

	require.NoError(t, s.Retry(ctx, later, time.Now().Add(-time.Second), "smtp down"))
	again, err = s.Claim(ctx, "email", 10, time.Minute)
	require.NoError(t, err)
	require.Len(t, again, 1)
	require.Equal(t, later, again[0].ID)

	var remaining int
	require.NoError(t, db.SQL.QueryRow(`SELECT count(*) FROM notification_outbox`).Scan(&remaining))
	require.Equal(t, 2, remaining, "a delivered row was not deleted")

	n, err := s.DeleteFailedBefore(ctx, time.Now().Add(-time.Hour))
	require.NoError(t, err)
	require.Zero(t, n, "a recently failed row was cleaned up too soon")
	n, err = s.DeleteFailedBefore(ctx, time.Now().Add(time.Hour))
	require.NoError(t, err)
	require.Equal(t, int64(1), n)
}

// EmailHealth is what the admin warning reads (#456): email rows that are
// retrying after an error, or gave up recently, and the newest error text.
// Delivered rows are deleted, so a healthy mailer leaves nothing to count.
func TestEmailHealth(t *testing.T) {
	s, db, done := newStore(t)
	defer done()
	ctx := context.Background()

	h, err := s.EmailHealth(ctx)
	require.NoError(t, err)
	require.Zero(t, h.Failing)
	require.Empty(t, h.LastError)

	mk := func(channel string) uuid.UUID {
		id := uuid.New()
		require.NoError(t, s.Enqueue(ctx, id, channel, []byte(`{"type":"ticket.created"}`)))
		return id
	}

	// Queued and never tried: not a failure.
	mk("email")
	h, err = s.EmailHealth(ctx)
	require.NoError(t, err)
	require.Zero(t, h.Failing)

	// Retrying after an error, and a row that gave up now: both count.
	retrying, failed := mk("email"), mk("email")
	require.NoError(t, s.Retry(ctx, retrying, time.Now().Add(time.Minute), "connection refused"))
	require.NoError(t, s.Fail(ctx, failed, "SMTP server does not offer AUTH but SMTP_USER is set"))

	// Another channel's failure, and an email failure from last week: neither.
	other := mk("webhook")
	require.NoError(t, s.Fail(ctx, other, "webhook down"))
	old := mk("email")
	require.NoError(t, s.Fail(ctx, old, "ancient"))
	_, err = db.SQL.Exec(`UPDATE notification_outbox SET failed_at = now() - interval '8 days' WHERE id = $1`, old)
	require.NoError(t, err)

	h, err = s.EmailHealth(ctx)
	require.NoError(t, err)
	require.Equal(t, 2, h.Failing)
	require.Contains(t, []string{"connection refused", "SMTP server does not offer AUTH but SMTP_USER is set"}, h.LastError)
}

// Signup verification mail travels on the "verification" channel through the
// same SMTP send, so its failures are email failures too.
func TestEmailHealth_CountsFailedVerificationRows(t *testing.T) {
	s, _, done := newStore(t)
	defer done()
	ctx := context.Background()

	id := uuid.New()
	require.NoError(t, s.Enqueue(ctx, id, "verification", []byte(`{}`)))
	require.NoError(t, s.Fail(ctx, id, "SMTP server does not offer AUTH but SMTP_USER is set"))

	h, err := s.EmailHealth(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, h.Failing)
	require.Equal(t, "SMTP server does not offer AUTH but SMTP_USER is set", h.LastError)
}

// The newest error is the one shown, so a fix is visible as soon as the next
// failure reads differently.
func TestEmailHealth_LastErrorIsTheNewest(t *testing.T) {
	s, db, done := newStore(t)
	defer done()
	ctx := context.Background()

	older, newer := uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{older, newer} {
		require.NoError(t, s.Enqueue(ctx, id, "email", []byte(`{}`)))
	}
	require.NoError(t, s.Fail(ctx, older, "first problem"))
	require.NoError(t, s.Fail(ctx, newer, "second problem"))
	_, err := db.SQL.Exec(`UPDATE notification_outbox SET failed_at = now() - interval '2 hours' WHERE id = $1`, older)
	require.NoError(t, err)

	h, err := s.EmailHealth(ctx)
	require.NoError(t, err)
	require.Equal(t, 2, h.Failing)
	require.Equal(t, "second problem", h.LastError)
}

// A failed webhook row is scrubbed in place: the event changes, the row, its
// state and its error do not.
func TestRewriteEvent_ReplacesOnlyTheEvent(t *testing.T) {
	s, db, done := newStore(t)
	defer done()
	ctx := context.Background()
	id, other := uuid.New(), uuid.New()
	require.NoError(t, s.Enqueue(ctx, id, "webhook", []byte(`{"subject":"SECRET"}`)))
	require.NoError(t, s.Enqueue(ctx, other, "webhook", []byte(`{"subject":"KEEP"}`)))
	require.NoError(t, s.Fail(ctx, id, "gave up"))

	require.NoError(t, s.RewriteEvent(ctx, id, []byte(`{"type":"ticket.replied"}`)))

	var ev, lastErr string
	var failed bool
	require.NoError(t, db.SQL.QueryRow(
		`SELECT event::text, last_error, failed_at IS NOT NULL FROM notification_outbox WHERE id = $1`, id).Scan(&ev, &lastErr, &failed))
	require.JSONEq(t, `{"type":"ticket.replied"}`, ev)
	require.Equal(t, "gave up", lastErr)
	require.True(t, failed)

	require.NoError(t, db.SQL.QueryRow(`SELECT event::text FROM notification_outbox WHERE id = $1`, other).Scan(&ev))
	require.JSONEq(t, `{"subject":"KEEP"}`, ev, "another row was touched")
}

// The fan-out relies on a repeated id being ignored.
func TestEnqueue_ARepeatedIDIsIgnored(t *testing.T) {
	s, db, done := newStore(t)
	defer done()
	ctx := context.Background()
	id := uuid.New()
	require.NoError(t, s.Enqueue(ctx, id, "webhook", []byte(`{"n":1}`)))
	require.NoError(t, s.Enqueue(ctx, id, "webhook", []byte(`{"n":2}`)))

	var n int
	var ev string
	require.NoError(t, db.SQL.QueryRow(`SELECT count(*), min(event::text) FROM notification_outbox WHERE id = $1`, id).Scan(&n, &ev))
	require.Equal(t, 1, n)
	require.JSONEq(t, `{"n":1}`, ev, "the first row stands")
}

// One claim takes at most page_limit rows, whatever plan Postgres picks. The
// statement used to be `id IN (SELECT ... LIMIT n FOR UPDATE SKIP LOCKED)`, and
// under a nested-loop semi join the subquery was re-run per outbox row, so a
// claim of 3 leased (and counted an attempt against) every due row. The
// transaction and the forced plan keep this deterministic; see
// testutil.ForceRescannedBatchPlan.
func TestClaimNotifications_NeverTakesMoreThanItsLimit(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	testutil.ForceRescannedBatchPlan(t, tx)

	for range 7 {
		require.NoError(t, q.EnqueueNotification(context.Background(), dbgen.EnqueueNotificationParams{
			ID: uuid.New(), Channel: "email", Event: []byte(`{"type":"ticket.created"}`),
		}))
	}
	rows, err := q.ClaimNotifications(context.Background(), dbgen.ClaimNotificationsParams{Channel: "email", LeaseSeconds: 60, PageLimit: 3})
	require.NoError(t, err)
	require.Len(t, rows, 3)

	var leased int
	require.NoError(t, tx.QueryRow(`SELECT count(*) FROM notification_outbox WHERE claimed_until IS NOT NULL`).Scan(&leased))
	require.Equal(t, 3, leased, "rows leased beyond the page limit are over-leased: no other worker can take them until the lease runs out")
}

// Welcome mail (#876) is email too: its failures show in the warning.
func TestEmailHealth_CountsFailedWelcomeRows(t *testing.T) {
	s, _, done := newStore(t)
	defer done()
	ctx := context.Background()

	id := uuid.New()
	require.NoError(t, s.Enqueue(ctx, id, "welcome", []byte(`{}`)))
	require.NoError(t, s.Fail(ctx, id, "connection refused"))

	h, err := s.EmailHealth(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, h.Failing)
}

// Sending failed mail again (content-6). Ticket mail and welcome mail (#876): a
// verification row is an old request for a link, and a webhook has Redeliver.
func TestRequeueFailedEmail(t *testing.T) {
	s, db, done := newStore(t)
	defer done()
	ctx := context.Background()

	mk := func(channel string, fail bool) uuid.UUID {
		id := uuid.New()
		require.NoError(t, s.Enqueue(ctx, id, channel, []byte(`{"type":"ticket.created"}`)))
		if fail {
			require.NoError(t, s.Fail(ctx, id, "gave up"))
		}
		return id
	}
	one, two := mk("email", true), mk("email", true)
	welcome := mk("welcome", true)
	hook, verify := mk("webhook", true), mk("verification", true)
	waiting := mk("email", false)
	require.NoError(t, s.Retry(ctx, waiting, time.Now().Add(time.Hour), "smtp down"))
	// Queued days ago and out of attempts, as a row that was given up on is.
	_, err := db.SQL.Exec(`UPDATE notification_outbox SET created_at = now() - interval '3 days', attempts = 31 WHERE id = $1`, one)
	require.NoError(t, err)
	var queued time.Time
	require.NoError(t, db.SQL.QueryRow(`SELECT created_at FROM notification_outbox WHERE id = $1`, one).Scan(&queued))

	n, err := s.CountFailedEmail(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(3), n)

	n, err = s.RequeueFailedEmail(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(3), n)

	again, err := s.Claim(ctx, "welcome", 10, time.Minute)
	require.NoError(t, err)
	require.Len(t, again, 1)
	require.Equal(t, welcome, again[0].ID)

	rows, err := s.Claim(ctx, "email", 10, time.Minute)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	for _, r := range rows {
		require.Contains(t, []uuid.UUID{one, two}, r.ID)
		require.Equal(t, 1, r.Attempts, "the attempts did not start again")
		if r.ID == one {
			// The send removes only guest links older than this, so a new
			// value would kill the links newer mails have delivered since.
			require.True(t, r.QueuedAt.Equal(queued), "requeueing changed when the mail was queued")
		}
	}

	for _, id := range []uuid.UUID{hook, verify} {
		var failed bool
		require.NoError(t, db.SQL.QueryRow(`SELECT failed_at IS NOT NULL FROM notification_outbox WHERE id = $1`, id).Scan(&failed))
		require.True(t, failed, "a row of another channel was requeued")
	}
	var lastErr string
	require.NoError(t, db.SQL.QueryRow(`SELECT last_error FROM notification_outbox WHERE id = $1`, waiting).Scan(&lastErr))
	require.Equal(t, "smtp down", lastErr, "a waiting row was touched")

	n, err = s.CountFailedEmail(ctx)
	require.NoError(t, err)
	require.Zero(t, n)
}
