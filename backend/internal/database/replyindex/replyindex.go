// Package replyindex gets reply search ready on a database that already holds
// tickets and replies, while the server is running: the parts a migration
// cannot do without blocking writes.
//
// Migration 000062 adds ticket_replies.body_tsv and 000104 the words of a
// ticket's replies on the ticket (reply_tsv_public, reply_tsv_internal), each
// with a trigger that keeps them for every new reply, and nothing else, so both
// are instant at any size. This package does the rest, in the background:
//
//  1. fill body_tsv for the replies written before 000062, in small batches (a
//     transaction each, with a pause between), so reads and writes carry on and
//     no lock is held for long;
//  2. gather each ticket's reply words into its two columns, in batches of
//     tickets;
//  3. build the two indexes the search needs with CREATE INDEX CONCURRENTLY,
//     which blocks no write. golang-migrate cannot run it: a migration file is
//     one transaction, and CONCURRENTLY is refused inside one.
//
// Until both indexes are valid, reply search is off and the ticket list says so
// (dbgen ReplySearchReady). The indexes are built last, so an index that exists
// means the columns are complete.
//
// One runner at a time across replicas, by an advisory lock held for the whole
// pass: an index that is still being built is INVALID, and a second runner
// would otherwise take it for a failed build and drop it.
package replyindex

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
)

// LockKey is the advisory lock a runner holds while it works.
const LockKey int64 = 0x47484452504C59 // "GHDRPLY"

const (
	// PublicIndex and InternalIndex are the GIN indexes on the words of a
	// ticket's public replies and of its internal notes.
	PublicIndex   = "tickets_reply_tsv_public_idx"
	InternalIndex = "tickets_reply_tsv_internal_idx"
)

// indexes in the order they are built.
var indexes = []struct{ name, create string }{
	{PublicIndex, `CREATE INDEX CONCURRENTLY IF NOT EXISTS ` + PublicIndex + ` ON tickets USING gin (reply_tsv_public)`},
	{InternalIndex, `CREATE INDEX CONCURRENTLY IF NOT EXISTS ` + InternalIndex + ` ON tickets USING gin (reply_tsv_internal)`},
}

// Preparer fills the reply search columns and builds their indexes.
type Preparer struct {
	DB  *sql.DB
	Log *slog.Logger

	// docsAfter is the last ticket whose columns were filled, so a retry after a
	// failure carries on. A restart begins again, which only repeats work.
	docsAfter string

	// BatchSize is the rows filled in one transaction (replies, then tickets). Parsing a reply of about
	// 1.2 KB takes about a millisecond, so a batch holds its row locks and one
	// transaction open for about a second.
	BatchSize int
	// Pause is the wait between batches, so a large fill leaves the database
	// time for everything else.
	Pause time.Duration
	// ProgressEvery is how often a long fill logs how far it has got.
	ProgressEvery time.Duration
	// Retry is how long Run waits before trying again after a failure, or after
	// finding another runner holding the lock.
	Retry time.Duration

	// MaintenanceWorkMem is the maintenance_work_mem the index builds run with, in
	// a session of their own (see buildIndex). It is not a server setting.
	MaintenanceWorkMem string

	// EmptyPause is the wait after a window that had nothing to fill. A walk over
	// a large table is thousands of such windows, and without a pause a restart
	// (or a persistent failure that sends the walk back to the start) would read
	// the whole table flat out.
	EmptyPause time.Duration
	// TextLimit is how many characters of a reply the column is computed from. It
	// is the limit 1.3.0 puts on a new reply and must match the trigger in
	// migration 000062. 1.2.0 had no limit, and Postgres refuses a tsvector over
	// 1,048,575 bytes (SQLSTATE 54000), so a megabyte of distinct words written
	// before the upgrade could stop the fill for good. With the limit it cannot:
	// 50,000 characters never make a vector that large.
	TextLimit int
	// MaxRetry is the ceiling of the wait between failed attempts, which doubles
	// from Retry.
	MaxRetry time.Duration
	// LockTimeout, LockPause and LockAttempts: EnsureSchema's DDL waits at most
	// LockTimeout for the locks it needs, then waits LockPause (longer than the
	// timeout, so the table has clear time between attempts and nothing queues
	// behind a lock request that is about to be given up), and tries LockAttempts
	// times.
	LockTimeout  time.Duration
	LockPause    time.Duration
	LockAttempts int
	// OnSchemaRetry, if set, is called with the attempt number after each failed
	// attempt at the DDL. For tests.
	OnSchemaRetry func(attempt int)
	// ResetStatement undoes the maintenance_work_mem set for a build. A field so a
	// test can make it fail.
	ResetStatement string

	// OnBatch, if set, is called after each batch with the rows filled so far.
	// For tests.
	OnBatch func(filled int64)
	// OnRetry, if set, is called with the wait before each retry of Run after a
	// failure. For tests.
	OnRetry func(wait time.Duration)
	// OnBuild, if set, is called just before each index build with the index and
	// the maintenance_work_mem the building session reports. For tests.
	OnBuild func(index, maintenanceWorkMem string)
}

// New returns a Preparer with the production settings: batches of 1,000 and a
// quarter-second pause.
func New(db *sql.DB, log *slog.Logger) *Preparer {
	return &Preparer{
		DB: db, Log: log,
		BatchSize: 1000, Pause: 250 * time.Millisecond, MaintenanceWorkMem: "256MB",
		EmptyPause: 10 * time.Millisecond, TextLimit: 50000, MaxRetry: 10 * time.Minute,
		ResetStatement: `RESET maintenance_work_mem`,
		LockTimeout:    2 * time.Second, LockPause: 10 * time.Second, LockAttempts: 30,
		ProgressEvery: 30 * time.Second, Retry: 30 * time.Second,
	}
}

// Result says what one Prepare pass did.
type Result struct {
	// Done: reply search is ready (this pass made it so, or it already was).
	Done bool
	// Locked: another runner holds the lock; nothing was done.
	Locked  bool
	Filled  int64 // rows given a body_tsv by this pass
	Tickets int64 // tickets given their reply words by this pass
	Built   bool  // this pass built at least one index
	Batches int
}

// Ready reports whether reply search may run.
func Ready(ctx context.Context, db *sql.DB) (bool, error) {
	ok, err := dbgen.New(db).ReplySearchReady(ctx)
	if err != nil {
		return false, fmt.Errorf("checking reply search: %w", err)
	}
	return ok, nil
}

// Prepare does one pass: fill what is left, then build what is missing. It can
// be interrupted at any point and run again; a restart resumes where the
// committed batches stopped.
func (p *Preparer) Prepare(ctx context.Context) (Result, error) {
	return p.prepare(ctx, "")
}

// PrepareWithSchema is Prepare for the pre-build command, which may be run
// against a database that does not have the column and trigger yet. It takes the
// advisory lock FIRST and only then applies ddl (EnsureSchema), so a runner that
// cannot take the lock never touches the table: the runner that has it may be
// building an index, which holds a lock that the DDL's ALTER TABLE would queue
// behind, blocking every reader and writer of ticket_replies.
func (p *Preparer) PrepareWithSchema(ctx context.Context, ddl string) (Result, error) {
	return p.prepare(ctx, ddl)
}

func (p *Preparer) prepare(ctx context.Context, ddl string) (Result, error) {
	var res Result
	ready, err := Ready(ctx, p.DB)
	if err != nil {
		return res, err
	}
	if ready {
		res.Done = true
		return res, nil
	}

	conn, err := p.DB.Conn(ctx)
	if err != nil {
		return res, fmt.Errorf("reply search: taking a connection: %w", err)
	}
	defer conn.Close()
	var got bool
	if err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock($1)`, LockKey).Scan(&got); err != nil {
		return res, fmt.Errorf("reply search: taking the lock: %w", err)
	}
	if !got {
		res.Locked = true
		return res, nil
	}
	// The lock is the connection's, and goes with it; unlocking by hand first
	// keeps a pooled connection from carrying it into its next use.
	defer func() { _, _ = conn.ExecContext(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, LockKey) }()

	start := time.Now()
	if ddl != "" {
		if err := p.EnsureSchema(ctx, ddl); err != nil {
			return res, err
		}
	}
	if err := p.fill(ctx, &res); err != nil {
		return res, err
	}
	if err := p.fillTickets(ctx, &res); err != nil {
		return res, err
	}
	built, err := p.buildIndexes(ctx)
	if err != nil {
		return res, err
	}
	res.Done = true
	res.Built = built
	if res.Filled > 0 || res.Tickets > 0 || built {
		p.Log.InfoContext(ctx, "reply search is ready",
			"replies_filled", res.Filled, "tickets_filled", res.Tickets, "took", time.Since(start).Round(time.Second).String())
	}
	return res, nil
}

// blocksPerWindow is how much of the table one fill statement looks at: 100
// heap blocks, 800 KB. A batch is the first BatchSize unfilled rows in that
// window, so a window of tiny replies is still cut to a batch.
const blocksPerWindow = 100

// fillBatch fills the unfilled rows of one window of the table, in physical
// (ctid) order, and returns how many it filled, how many it selected and the
// last one. $1 and $2 bound the window ($1 exclusive), $3 is the batch size and $4 the text limit.
//
// Physical order is the point. Reply ids are random UUIDs, so walking the
// primary key visits one row per heap page and, on a table bigger than memory,
// reads a thousand pages for a batch of a thousand rows: 1.5 s, against 20 ms
// for the same rows read in page order (5,000,000 replies, a busy machine).
// A TID range scan reads only the window's pages; the rows are then updated by
// ctid, which is a direct fetch. ORDER BY ctid sorts only what the window
// holds, and the window is small.
const fillBatch = `
WITH b AS (
    SELECT ctid AS t FROM ticket_replies
    WHERE ctid > $1::text::tid AND ctid < $2::text::tid AND body_tsv IS NULL
    ORDER BY ctid LIMIT $3
), u AS (
    UPDATE ticket_replies r SET body_tsv = to_tsvector('english', left(r.body, $4))
    WHERE r.ctid = ANY (ARRAY(SELECT t FROM b))
    RETURNING 1
)
SELECT (SELECT count(*) FROM u), (SELECT count(*) FROM b), (SELECT t::text FROM b ORDER BY t DESC LIMIT 1)`

// fill gives every reply without a body_tsv one, a batch at a time, then looks
// again: a row can be left behind a window that was already passed (a write that
// raced the batch updating its page), and search switches on only when the
// column is complete.
func (p *Preparer) fill(ctx context.Context, res *Result) error {
	// The planner's estimate, not count(*): counting the unfilled rows reads the
	// whole table, and this only sizes a log line. A negative estimate means the
	// table has never been analysed.
	var total int64
	if err := p.DB.QueryRowContext(ctx, `SELECT greatest(reltuples, 0)::bigint FROM pg_class WHERE oid = 'ticket_replies'::regclass`).Scan(&total); err != nil {
		return fmt.Errorf("reply search: sizing the table: %w", err)
	}
	attrs := []any{"batch", p.BatchSize}
	if total > 0 { // 0 is a table Postgres has never analysed: no estimate
		attrs = append(attrs, "replies_about", total)
	}
	p.Log.InfoContext(ctx, "reply search: filling the search column of replies that lack one", attrs...)
	lastLog := time.Now()
	for {
		if err := p.fillPass(ctx, res, total, &lastLog); err != nil {
			return err
		}
		var left bool
		if err := p.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM ticket_replies WHERE body_tsv IS NULL)`).Scan(&left); err != nil {
			return fmt.Errorf("reply search: checking for replies left unfilled: %w", err)
		}
		if !left {
			return nil
		}
	}
}

// fillPass walks the table once, from the first block to the end as it is when
// the walk gets there. A fill's own new row versions are appended past the
// window, already filled, so the walk finishes.
func (p *Preparer) fillPass(ctx context.Context, res *Result, total int64, lastLog *time.Time) error {
	var block int64
	cursor := "(0,0)"
	fillStart := time.Now()
	for {
		var size int64
		if err := p.DB.QueryRowContext(ctx, `SELECT pg_relation_size('ticket_replies') / current_setting('block_size')::int`).Scan(&size); err != nil {
			return fmt.Errorf("reply search: measuring the table: %w", err)
		}
		if block >= size {
			return nil
		}
		end := block + blocksPerWindow
		var n, selected int64
		var last sql.NullString
		if err := p.DB.QueryRowContext(ctx, fillBatch, cursor, fmt.Sprintf("(%d,0)", end), p.BatchSize, p.TextLimit).Scan(&n, &selected, &last); err != nil {
			if isTooLongForTSVector(err) {
				// A row in this window cannot be indexed even from its prefix. Deal
				// with the rows one at a time, then take the window again.
				if err := p.fillRowsOneByOne(ctx, cursor, fmt.Sprintf("(%d,0)", end), res); err != nil {
					return err
				}
				continue
			}
			return fmt.Errorf("reply search: filling a batch: %w", err)
		}
		if selected >= int64(p.BatchSize) && last.Valid {
			// The batch filled up before the window ended: carry on from its last row.
			cursor = last.String
			if _, err := fmt.Sscanf(cursor, "(%d,", &block); err != nil {
				return fmt.Errorf("reply search: reading cursor %q: %w", cursor, err)
			}
		} else {
			block, cursor = end, fmt.Sprintf("(%d,0)", end)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if n == 0 {
			// An empty window cost one cheap read, but thousands of them are the whole
			// table: leave the database a moment between them.
			if err := p.wait(ctx, p.EmptyPause); err != nil {
				return err
			}
			continue
		}
		res.Filled += n
		res.Batches++
		if p.OnBatch != nil {
			p.OnBatch(res.Filled)
		}
		if p.ProgressEvery > 0 && time.Since(*lastLog) >= p.ProgressEvery {
			*lastLog = time.Now()
			// A rate, not a time left: on a run that resumes, the rows already filled
			// are in "of_about" but were not filled by this run.
			rate := int(float64(res.Filled) / time.Since(fillStart).Seconds())
			attrs := []any{"filled", res.Filled, "per_second", rate}
			if total > 0 {
				attrs = append(attrs, "of_about", total)
			}
			p.Log.InfoContext(ctx, "reply search: filling", attrs...)
		}
		if err := p.wait(ctx, p.Pause); err != nil {
			return err
		}
	}
}

func (p *Preparer) wait(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// isTooLongForTSVector is Postgres' "string is too long for tsvector" (54000,
// program_limit_exceeded).
func isTooLongForTSVector(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "54000"
}

// fillRowsOneByOne is the fallback when a batch failed because one of its rows
// cannot be indexed: it fills the window's rows singly, and a row that still
// fails gets an empty column (it matches nothing) and a line in the log naming
// the reply. One bad row must never be able to stop reply search coming on.
func (p *Preparer) fillRowsOneByOne(ctx context.Context, after, before string, res *Result) error {
	rows, err := p.DB.QueryContext(ctx, `SELECT id FROM ticket_replies WHERE ctid > $1::text::tid AND ctid < $2::text::tid AND body_tsv IS NULL ORDER BY ctid LIMIT $3`,
		after, before, p.BatchSize)
	if err != nil {
		return fmt.Errorf("reply search: listing rows to fill one at a time: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return fmt.Errorf("reply search: reading a row id: %w", err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reply search: listing rows to fill one at a time: %w", err)
	}
	for _, id := range ids {
		_, err := p.DB.ExecContext(ctx, `UPDATE ticket_replies SET body_tsv = to_tsvector('english', left(body, $2)) WHERE id = $1::uuid AND body_tsv IS NULL`, id, p.TextLimit)
		if isTooLongForTSVector(err) {
			p.Log.WarnContext(ctx, "reply search: a reply cannot be indexed and will not be searched; its search column is left empty", "reply_id", id)
			_, err = p.DB.ExecContext(ctx, `UPDATE ticket_replies SET body_tsv = ''::tsvector WHERE id = $1::uuid AND body_tsv IS NULL`, id)
		}
		if err != nil {
			return fmt.Errorf("reply search: filling reply %s: %w", id, err)
		}
		res.Filled++
	}
	return nil
}

// nextTickets is the next batch of tickets that have replies, as a list and its
// last id, read off the index on ticket_replies.ticket_id.
const nextTickets = `
SELECT COALESCE(string_agg(id, ','), ''), COALESCE(max(id), '') FROM (
    SELECT DISTINCT ticket_id, ticket_id::text AS id FROM ticket_replies
    WHERE ticket_id > $1::uuid ORDER BY ticket_id LIMIT $2
) b`

// fillTickets gives every ticket with replies the words of them. The tickets'
// rows are locked before their replies are read: a reply committed before is
// then read here, and one still being written waits for the lock and adds its
// words to what this wrote (the trigger of 000104).
//
// It is skipped once either index exists, valid or not: the indexes are built
// only after it has finished.
func (p *Preparer) fillTickets(ctx context.Context, res *Result) error {
	var built bool
	if err := p.DB.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL OR to_regclass($2) IS NOT NULL`,
		PublicIndex, InternalIndex).Scan(&built); err != nil {
		return fmt.Errorf("reply search: checking for the indexes: %w", err)
	}
	if built {
		return nil
	}
	p.Log.InfoContext(ctx, "reply search: gathering the words of each ticket's replies", "batch", p.BatchSize)
	if p.docsAfter == "" {
		p.docsAfter = "00000000-0000-0000-0000-000000000000"
	}
	lastLog := time.Now()
	for {
		var ids, last string
		if err := p.DB.QueryRowContext(ctx, nextTickets, p.docsAfter, p.BatchSize).Scan(&ids, &last); err != nil {
			return fmt.Errorf("reply search: finding tickets with replies: %w", err)
		}
		if ids == "" {
			break
		}
		n, err := p.fillTicketBatch(ctx, ids)
		if err != nil {
			return fmt.Errorf("reply search: filling a batch of tickets: %w", err)
		}
		p.docsAfter = last
		res.Tickets += n
		if p.ProgressEvery > 0 && time.Since(lastLog) >= p.ProgressEvery {
			lastLog = time.Now()
			p.Log.InfoContext(ctx, "reply search: gathering", "tickets", res.Tickets)
		}
		if err := p.wait(ctx, p.Pause); err != nil {
			return err
		}
	}
	// The planner chooses a search's plan from these columns' statistics, and
	// autovacuum may not have looked yet when the search is switched on.
	if res.Tickets > 0 {
		if _, err := p.DB.ExecContext(ctx, `ANALYZE tickets`); err != nil {
			return fmt.Errorf("reply search: analysing tickets: %w", err)
		}
	}
	return nil
}

func (p *Preparer) fillTicketBatch(ctx context.Context, ids string) (int64, error) {
	tx, err := p.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM tickets WHERE id = ANY (string_to_array($1, ',')::uuid[]) ORDER BY id FOR NO KEY UPDATE`, ids); err != nil {
		return 0, err
	}
	r, err := tx.ExecContext(ctx, `
		UPDATE tickets t SET reply_tsv_public = d.public, reply_tsv_internal = d.internal
		FROM (SELECT ticket_id,
		             ticket_reply_doc_agg(body_tsv) FILTER (WHERE NOT internal) AS public,
		             ticket_reply_doc_agg(body_tsv) FILTER (WHERE internal) AS internal
		      FROM ticket_replies WHERE ticket_id = ANY (string_to_array($1, ',')::uuid[])
		      GROUP BY ticket_id) d
		WHERE t.id = d.ticket_id`, ids)
	if err != nil {
		return 0, err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

// buildIndexes builds each missing index without blocking writes, and replaces
// one a failed earlier build left INVALID: IF NOT EXISTS would skip it without a
// word, and search would never switch on.
func (p *Preparer) buildIndexes(ctx context.Context) (built bool, err error) {
	for _, ix := range indexes {
		var valid sql.NullBool
		err := p.DB.QueryRowContext(ctx, `SELECT indisvalid FROM pg_index WHERE indexrelid = to_regclass($1)`, ix.name).Scan(&valid)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return built, fmt.Errorf("reply search: checking %s: %w", ix.name, err)
		case valid.Bool:
			continue
		default:
			p.Log.WarnContext(ctx, "reply search: dropping an index a failed build left invalid", "index", ix.name)
			if _, err := p.DB.ExecContext(ctx, `DROP INDEX CONCURRENTLY IF EXISTS `+ix.name); err != nil {
				return built, fmt.Errorf("reply search: dropping the invalid %s: %w", ix.name, err)
			}
		}
		t := time.Now()
		p.Log.InfoContext(ctx, "reply search: building an index without blocking writes", "index", ix.name)
		if err := p.buildIndex(ctx, ix.name, ix.create); err != nil {
			return built, err
		}
		built = true
		p.Log.InfoContext(ctx, "reply search: index built", "index", ix.name, "took", time.Since(t).Round(time.Second).String())
	}
	return built, nil
}

// buildIndex runs one CREATE INDEX CONCURRENTLY in a session with a larger
// maintenance_work_mem. The GIN build keeps new entries in memory and merges
// them into the index each time that fills; at the default of 64 MB it merges so
// often that at 5,000,000 replies it was 14% done after 16 minutes, and with 1 GB
// it finished in 47 (not under equal load, so the exact ratio is not claimed).
//
// The setting is raised (never lowered) on one connection taken out of the pool and undone before
// it goes back. If it cannot be undone the connection is discarded, so it never
// reaches a query that did not ask for it. It is a plain session SET, not SET
// LOCAL: CONCURRENTLY is refused inside a transaction and SET LOCAL needs one.
func (p *Preparer) buildIndex(ctx context.Context, name, create string) (err error) {
	conn, err := p.DB.Conn(ctx)
	if err != nil {
		return fmt.Errorf("reply search: taking a connection to build %s: %w", name, err)
	}
	defer func() {
		// The caller's ctx may be the thing that ended; the reset must still run.
		rctx := context.WithoutCancel(ctx)
		if _, rerr := conn.ExecContext(rctx, p.ResetStatement); rerr != nil {
			// Not undone, so this connection must not go back into the pool. Returning
			// driver.ErrBadConn is not enough: the server's *sql.DB sits on a pgxpool
			// (stdlib.OpenDBFromPool), where closing a database/sql connection only
			// releases it to pgxpool, which keeps a live one. Closing the pgx
			// connection itself makes pgxpool destroy it.
			_ = conn.Raw(func(dc any) error {
				if c, ok := dc.(*stdlib.Conn); ok {
					_ = c.Conn().Close(rctx)
				}
				return driver.ErrBadConn
			})
		}
		_ = conn.Close()
	}()
	if p.MaintenanceWorkMem != "" {
		// Only ever raised: an administrator who set it higher for this build keeps
		// theirs. set_config applies the value for the session (is_local false).
		if _, err := conn.ExecContext(ctx, `SELECT set_config('maintenance_work_mem', $1, false)
			WHERE pg_size_bytes($1) > pg_size_bytes(current_setting('maintenance_work_mem'))`, p.MaintenanceWorkMem); err != nil {
			return fmt.Errorf("reply search: setting maintenance_work_mem to %q for %s: %w", p.MaintenanceWorkMem, name, err)
		}
	}
	if p.OnBuild != nil {
		var got string
		if err := conn.QueryRowContext(ctx, `SHOW maintenance_work_mem`).Scan(&got); err != nil {
			return fmt.Errorf("reply search: reading maintenance_work_mem: %w", err)
		}
		p.OnBuild(name, got)
	}
	// Autocommit: CONCURRENTLY is refused inside a transaction.
	if _, err := conn.ExecContext(ctx, create); err != nil {
		return fmt.Errorf("reply search: building %s: %w", name, err)
	}
	return nil
}

// Run prepares reply search and returns when it is ready or ctx ends. It is
// what the server starts in the background. It retries after a failure, and
// while another replica is doing the work.
func (p *Preparer) Run(ctx context.Context) {
	wait := p.Retry
	for {
		res, err := p.Prepare(ctx)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			p.Log.WarnContext(ctx, "reply search preparation failed; it will be tried again", "error", err, "retry_in", wait.String())
			if p.OnRetry != nil {
				p.OnRetry(wait)
			}
		case res.Done:
			return
		default:
			wait = p.Retry // another replica holds the lock: look again at the normal interval
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return
		}
		if err != nil {
			wait = NextRetry(wait, p.MaxRetry) // a failure that persists waits longer each time
		}
	}
}

// NextRetry is the wait after cur: twice as long, up to max.
func NextRetry(cur, max time.Duration) time.Duration {
	if cur *= 2; cur > max {
		return max
	}
	return cur
}

// EnsureSchema applies ddl (the SQL of migrations 000062 and 000104, see
// database.ReplySearchSchemaSQL) without recording the migration. It is for the
// pre-build command: run against a database that 1.2 is still serving, 1.2 must
// not see a migration version it has no file for (it would refuse to start), and
// the DDL itself is idempotent, so 1.3.0's own migration runs over it later.
//
// The DDL needs brief ACCESS EXCLUSIVE locks on ticket_replies and tickets, and a lock
// request queues behind every open transaction on the table and blocks every
// reply behind it. So each attempt runs in a transaction with a short
// lock_timeout (SET LOCAL: it ends with the transaction and cannot leak onto a
// pooled connection) and gives up, rolled back, and tries again. A busy table
// gets its turn between its transactions.
func (p *Preparer) EnsureSchema(ctx context.Context, ddl string) error {
	// Already there: no DDL, so no lock. The migration's ALTER TABLE asks for an
	// ACCESS EXCLUSIVE lock even when the column exists, and that conflicts with a
	// CREATE INDEX CONCURRENTLY in progress.
	present, err := p.schemaPresent(ctx)
	if err != nil {
		return fmt.Errorf("reply search: checking for the column and trigger: %w", err)
	}
	if present {
		return nil
	}
	var last error
	for attempt := 1; attempt <= p.LockAttempts; attempt++ {
		err := p.applyDDL(ctx, ddl)
		if err == nil {
			return nil
		}
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "55P03" { // lock_not_available
			return fmt.Errorf("reply search: adding the column and trigger: %w", err)
		}
		last = err
		p.Log.InfoContext(ctx, "reply search: ticket_replies or tickets is busy (a backup or another long transaction is holding it); trying again after a pause",
			"attempt", attempt, "of", p.LockAttempts, "pause", p.LockPause.String())
		if p.OnSchemaRetry != nil {
			p.OnSchemaRetry(attempt)
		}
		if err := p.wait(ctx, p.LockPause); err != nil {
			return err
		}
	}
	return fmt.Errorf("reply search: gave up adding the columns and triggers to ticket_replies and tickets after %d attempts, a long transaction is holding the table: %w", p.LockAttempts, last)
}

// schemaPresent says whether the column, the trigger function (with the 50,000
// character limit) and the trigger exist, from the catalogs alone: it opens no
// table, so it waits for no lock.
func (p *Preparer) schemaPresent(ctx context.Context) (bool, error) {
	var ok bool
	err := p.DB.QueryRowContext(ctx, `SELECT
		EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid = to_regclass('ticket_replies') AND attname = 'body_tsv' AND NOT attisdropped)
		AND EXISTS (SELECT 1 FROM pg_trigger WHERE tgrelid = to_regclass('ticket_replies') AND tgname = 'ticket_replies_body_tsv_trg' AND NOT tgisinternal)
		AND EXISTS (SELECT 1 FROM pg_proc WHERE proname = 'ticket_replies_body_tsv' AND prosrc LIKE '%left(NEW.body, 50000)%')
		AND EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid = to_regclass('tickets') AND attname = 'reply_tsv_internal' AND NOT attisdropped)
		AND EXISTS (SELECT 1 FROM pg_trigger WHERE tgrelid = to_regclass('ticket_replies') AND tgname = 'ticket_replies_ticket_doc_trg' AND NOT tgisinternal)`).Scan(&ok)
	return ok, err
}

func (p *Preparer) applyDDL(ctx context.Context, ddl string) error {
	tx, err := p.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`SET LOCAL lock_timeout = '%dms'`, p.LockTimeout.Milliseconds())); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, ddl); err != nil {
		return err
	}
	return tx.Commit()
}
