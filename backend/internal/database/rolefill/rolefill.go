// Package rolefill stamps the role of each audit entry's actor, and of each
// person an entry names, onto the rows written before migration 000098. It runs
// in the background of a server that is up, in batches, so the upgrade itself
// stays instant.
//
// The roles come from audit_role_snapshot, the table migration 000098 fills with
// every account's role as the migration ran. The fill never reads users. So a
// role change made after the upgrade touches no audit row, and it takes no
// lock that the fill holds.
//
// Each batch is one transaction of at most BatchSize rows, with a pause after it.
// A row is filled once: roles_filled is set on audit_log, and changed_by_role is
// set on ticket_status_history. Progress is the last id finished, stored in
// audit_role_fill, so a restart resumes where the committed batches stopped. A
// batch that fails is rolled back whole, and Run tries again after Retry.
//
// One runner at a time, across replicas, by an advisory lock held for the whole
// pass. When every row is filled, the CHECKs that migration 000098 added NOT VALID
// are validated, the snapshot is dropped, and each table is marked done.
//
// Logs carry counts and table names only, never ids or values.
package rolefill

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
)

// LockKey is the advisory lock a runner holds for one pass.
const LockKey int64 = 0x47484452464C4C // "GHDRFLL"

// table is one table the fill walks, with what it selects and how it fills.
type table struct {
	name string
	// pick returns up to $2 unfilled ids after $1, in id order.
	pick string
	// fill stamps the rows whose ids are $1 (uuid[]) and that are still unfilled.
	fill string
	// checks are the CHECKs the fill validates when the table is complete.
	checks []string
}

var tables = []table{
	{
		name: "audit_log",
		pick: `SELECT id FROM audit_log WHERE id > $1 AND NOT roles_filled ORDER BY id LIMIT $2`,
		fill: `UPDATE audit_log a SET
    actor_role = CASE WHEN a.actor_id IS NULL THEN NULL
                   ELSE (SELECT s.role FROM audit_role_snapshot s WHERE s.id = a.actor_id) END,
    named_roles = (SELECT jsonb_object_agg(s.id::text, s.role) FROM audit_role_snapshot s
                   WHERE s.id = ANY(audit_named_user_ids(a.before, a.after))),
    roles_filled = true
WHERE a.id = ANY($1::uuid[]) AND NOT a.roles_filled`,
		checks: []string{"audit_log_actor_role_check", "audit_log_actor_role_present"},
	},
	{
		name: "ticket_status_history",
		pick: `SELECT id FROM ticket_status_history
WHERE id > $1 AND changed_by_role IS NULL AND changed_by_user_id IS NOT NULL ORDER BY id LIMIT $2`,
		fill: `UPDATE ticket_status_history h SET
    changed_by_role = (SELECT s.role FROM audit_role_snapshot s WHERE s.id = h.changed_by_user_id)
WHERE h.id = ANY($1::uuid[]) AND h.changed_by_role IS NULL`,
		checks: []string{"ticket_status_history_changed_by_role_check", "ticket_status_history_changed_by_role_present"},
	},
}

// Filler runs the fill.
type Filler struct {
	DB  *sql.DB
	Log *slog.Logger

	// BatchSize is the rows in one transaction.
	BatchSize int
	// Pause is the wait between batches.
	Pause time.Duration
	// Retry is the wait before Run tries again after a failure or after another
	// runner held the lock.
	Retry time.Duration

	// OnBatch, if set, is called after each committed batch with the table and
	// the rows it filled. For tests.
	OnBatch func(table string, filled int64)
	// BeforeBatch, if set, is called before each batch; a non-nil error fails that
	// batch, as a database error would. For tests.
	BeforeBatch func(table string) error
}

// New returns a Filler with production settings.
func New(db *sql.DB, log *slog.Logger) *Filler {
	return &Filler{DB: db, Log: log, BatchSize: 1000, Pause: 250 * time.Millisecond, Retry: 30 * time.Second}
}

// Result says what one Pass did.
type Result struct {
	// Done: every table is filled and its CHECKs are validated.
	Done bool
	// Locked: another runner holds the lock; nothing was done.
	Locked  bool
	Filled  int64
	Batches int
}

// Run does passes until the fill is done or ctx ends. A failed pass is logged
// and retried after Retry; the fill resumes from its last committed batch.
func (f *Filler) Run(ctx context.Context) {
	for {
		res, err := f.Pass(ctx)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			f.Log.WarnContext(ctx, "role fill failed; will retry", "error", err.Error())
		case res.Done:
			return
		}
		if err := sleep(ctx, f.Retry); err != nil {
			return
		}
	}
}

// Pass fills what is left, once through each table, and validates the CHECKs
// when both are complete. It returns at once if another runner holds the lock.
func (f *Filler) Pass(ctx context.Context) (Result, error) {
	var res Result
	conn, err := f.DB.Conn(ctx)
	if err != nil {
		return res, fmt.Errorf("role fill: taking a connection: %w", err)
	}
	defer conn.Close()
	var got bool
	if err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock($1)`, LockKey).Scan(&got); err != nil {
		return res, fmt.Errorf("role fill: taking the lock: %w", err)
	}
	if !got {
		res.Locked = true
		return res, nil
	}
	defer func() { _, _ = conn.ExecContext(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, LockKey) }()

	start := time.Now()
	for _, t := range tables {
		if err := f.fillTable(ctx, t, &res); err != nil {
			return res, err
		}
	}
	if err := f.validate(ctx); err != nil {
		return res, err
	}
	if _, err := f.DB.ExecContext(ctx, `DROP TABLE IF EXISTS audit_role_snapshot`); err != nil {
		return res, fmt.Errorf("role fill: dropping the snapshot: %w", err)
	}
	res.Done = true
	if res.Filled > 0 {
		f.Log.InfoContext(ctx, "role fill: complete", "rows_filled", res.Filled,
			"batches", res.Batches, "took", time.Since(start).Round(time.Second).String())
	}
	return res, nil
}

// fillTable walks one table from its cursor to the end, then marks it done.
func (f *Filler) fillTable(ctx context.Context, t table, res *Result) error {
	var done bool
	var cursor uuid.UUID
	if err := f.DB.QueryRowContext(ctx,
		`SELECT done, cursor_id FROM audit_role_fill WHERE name = $1`, t.name).Scan(&done, &cursor); err != nil {
		return fmt.Errorf("role fill: reading the cursor for %s: %w", t.name, err)
	}
	if done {
		return nil
	}
	logged := false
	for {
		ids, err := f.pick(ctx, t, cursor)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			break
		}
		filled, err := f.batch(ctx, t, ids, ids[len(ids)-1])
		if err != nil {
			return err
		}
		cursor = ids[len(ids)-1]
		res.Filled += filled
		res.Batches++
		if !logged {
			f.Log.InfoContext(ctx, "role fill: stamping the rows written before the upgrade", "table", t.name)
			logged = true
		}
		if f.OnBatch != nil {
			f.OnBatch(t.name, filled)
		}
		if err := sleep(ctx, f.Pause); err != nil {
			return err
		}
	}
	if _, err := f.DB.ExecContext(ctx,
		`UPDATE audit_role_fill SET done = true WHERE name = $1`, t.name); err != nil {
		return fmt.Errorf("role fill: marking %s done: %w", t.name, err)
	}
	return nil
}

// pick returns the next unfilled ids after cursor, in id order. Rows that are
// filled by a role change or another runner after this read are skipped by the
// fill's own WHERE, which is why an empty read is the end.
func (f *Filler) pick(ctx context.Context, t table, cursor uuid.UUID) ([]uuid.UUID, error) {
	rows, err := f.DB.QueryContext(ctx, t.pick, cursor, f.BatchSize)
	if err != nil {
		return nil, fmt.Errorf("role fill: picking rows of %s: %w", t.name, err)
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("role fill: reading a row of %s: %w", t.name, err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("role fill: picking rows of %s: %w", t.name, err)
	}
	return ids, nil
}

// batch fills ids and moves the cursor to last, in one transaction. The cursor
// only moves forward, so a second runner that got past this one cannot push it
// back.
func (f *Filler) batch(ctx context.Context, t table, ids []uuid.UUID, last uuid.UUID) (int64, error) {
	if f.BeforeBatch != nil {
		if err := f.BeforeBatch(t.name); err != nil {
			return 0, fmt.Errorf("role fill: a batch of %s: %w", t.name, err)
		}
	}
	tx, err := f.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("role fill: beginning a batch of %s: %w", t.name, err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, t.fill, uuidArray(ids))
	if err != nil {
		return 0, fmt.Errorf("role fill: stamping a batch of %s: %w", t.name, err)
	}
	filled, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("role fill: counting a batch of %s: %w", t.name, err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE audit_role_fill SET cursor_id = $2 WHERE name = $1 AND cursor_id < $2`, t.name, last); err != nil {
		return 0, fmt.Errorf("role fill: moving the cursor of %s: %w", t.name, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("role fill: committing a batch of %s: %w", t.name, err)
	}
	return filled, nil
}

// validate validates the CHECKs of each table, once every table is done. It is
// a no-op while any table is not.
func (f *Filler) validate(ctx context.Context) error {
	var open bool
	if err := f.DB.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM audit_role_fill WHERE NOT done)`).Scan(&open); err != nil {
		return fmt.Errorf("role fill: checking the tables: %w", err)
	}
	if open {
		return errors.New("role fill: a table is not done; not validating")
	}
	for _, t := range tables {
		for _, c := range t.checks {
			if _, err := f.DB.ExecContext(ctx,
				fmt.Sprintf(`ALTER TABLE %s VALIDATE CONSTRAINT %s`, t.name, c)); err != nil {
				return fmt.Errorf("role fill: validating %s: %w", c, err)
			}
		}
	}
	return nil
}

func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// uuidArray is ids as the text array form pgx and lib/pq both send.
func uuidArray(ids []uuid.UUID) string {
	s := "{"
	for i, id := range ids {
		if i > 0 {
			s += ","
		}
		s += id.String()
	}
	return s + "}"
}
