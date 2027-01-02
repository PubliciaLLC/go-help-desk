package server_test

// Helpers for the "a fault is not a no" tests. Each one forces one real read to
// fail and leaves every other read alone, so the fault reaches the code under
// test and nothing else.

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// stmtFault makes every statement whose SQL contains match fail with a deadline
// that has already passed, as a statement timeout or a lost connection would. The
// statement is never sent, so the harness transaction is not poisoned and the
// status a test sees comes from this one failure and nothing after it. Match on
// the full sqlc header ("name: GetSession :one"): a bare name also matches longer
// queries that begin with it.
type stmtFault struct {
	dbgen.DBTX
	match string
	hits  int
}

func (f *stmtFault) dead(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithDeadline(ctx, time.Now().Add(-time.Second))
}

func (f *stmtFault) ExecContext(ctx context.Context, q string, a ...any) (sql.Result, error) {
	if f.match != "" && strings.Contains(q, f.match) {
		f.hits++
		c, cancel := f.dead(ctx)
		defer cancel()
		return f.DBTX.ExecContext(c, q, a...)
	}
	return f.DBTX.ExecContext(ctx, q, a...)
}

func (f *stmtFault) QueryContext(ctx context.Context, q string, a ...any) (*sql.Rows, error) {
	if f.match != "" && strings.Contains(q, f.match) {
		f.hits++
		c, cancel := f.dead(ctx)
		defer cancel()
		return f.DBTX.QueryContext(c, q, a...)
	}
	return f.DBTX.QueryContext(ctx, q, a...)
}

func (f *stmtFault) QueryRowContext(ctx context.Context, q string, a ...any) *sql.Row {
	if f.match != "" && strings.Contains(q, f.match) {
		f.hits++
		c, cancel := f.dead(ctx)
		defer cancel()
		return f.DBTX.QueryRowContext(c, q, a...)
	}
	return f.DBTX.QueryRowContext(ctx, q, a...)
}

// failStatement installs the fault under the harness's recorder and returns it.
func failStatement(h *harness, match string) *stmtFault {
	f := &stmtFault{DBTX: h.rec.DBTX, match: match}
	h.rec.DBTX = f
	return f
}

// failManyStore fails a settings read that names key: the batch read when the
// key is in it, and the single read of that key. Every other read works.
type failManyStore struct {
	*adminstore.Store
	key string
}

func (f failManyStore) GetMany(ctx context.Context, keys []string) (map[string][]byte, error) {
	for _, k := range keys {
		if k == f.key {
			return nil, context.DeadlineExceeded
		}
	}
	return f.Store.GetMany(ctx, keys)
}

func (f failManyStore) Get(ctx context.Context, key string) ([]byte, error) {
	if key == f.key {
		return nil, context.DeadlineExceeded
	}
	return f.Store.Get(ctx, key)
}

// failGuestSwitches makes the guest switches unreadable. It fails only
// guest_attachments_enabled, which is in the switches read and in no other read
// the guest path makes, so BuildViewer and the level reads still answer and the
// fault reaches the decision under test.
func failGuestSwitches(h *harness) {
	h.srv.SetAdminServiceForTest(admin.NewService(failManyStore{
		Store: adminstore.New(h.q),
		key:   admin.KeyGuestAttachmentsEnabled,
	}))
}

// getOnlySettingFault fails the single-key read of the keys it names and leaves
// the one-statement read of several (GetMany, which the request viewer uses)
// alone: two different statements, of which a transient fault takes one.
type getOnlySettingFault struct {
	*adminstore.Store
	keys map[string]bool
	hits int
}

func (f *getOnlySettingFault) Get(ctx context.Context, key string) ([]byte, error) {
	if f.keys[key] {
		f.hits++
		return nil, context.DeadlineExceeded
	}
	return f.Store.Get(ctx, key)
}

// failSettings installs the single-key fault for keys and returns it.
func failSettings(h *harness, keys ...string) *getOnlySettingFault {
	f := &getOnlySettingFault{Store: adminstore.New(h.q), keys: map[string]bool{}}
	for _, k := range keys {
		f.keys[k] = true
	}
	h.srv.SetAdminServiceForTest(admin.NewService(f))
	return f
}

// stmtHook runs do once, just before the nth statement whose SQL contains match,
// so a test can change a row between two reads of one request. Only single-row
// reads are watched.
type stmtHook struct {
	dbgen.DBTX
	match string
	nth   int
	do    func(dbgen.DBTX)
	seen  int
}

func (f *stmtHook) QueryRowContext(ctx context.Context, q string, a ...any) *sql.Row {
	if strings.Contains(q, f.match) {
		if f.seen++; f.seen == f.nth {
			f.do(f.DBTX)
		}
	}
	return f.DBTX.QueryRowContext(ctx, q, a...)
}
