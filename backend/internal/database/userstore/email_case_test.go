package userstore_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// Email addresses ignore case (owner ruling, 2026-12; migration 000090). Every
// address is stored in lower case, and every store method that takes one
// lower-cases it in SQL, so a caller that forgets to is still right. These pin
// that, against a real Postgres, one row per door.

type emailCaseEnv struct {
	store *userstore.Store
	tx    *sql.Tx
	q     *dbgen.Queries
	plans *planRecorder
}

// planRecorder keeps the plan Postgres chose for each statement the store runs.
type planRecorder struct {
	dbgen.DBTX
	tx    *sql.Tx
	plans []string
}

func (p *planRecorder) QueryRowContext(ctx context.Context, query string, args ...interface{}) *sql.Row {
	if rows, err := p.tx.QueryContext(ctx, "EXPLAIN "+query, args...); err == nil {
		var plan strings.Builder
		for rows.Next() {
			var line string
			_ = rows.Scan(&line)
			plan.WriteString(line + "\n")
		}
		rows.Close()
		p.plans = append(p.plans, plan.String())
	}
	return p.tx.QueryRowContext(ctx, query, args...)
}

func newEmailCaseEnv(t *testing.T) *emailCaseEnv {
	t.Helper()
	db, closeDB := testutil.NewDB(t)
	t.Cleanup(closeDB)
	_, tx, rollback := testutil.TxQueriesTx(t, db)
	t.Cleanup(rollback)
	rec := &planRecorder{DBTX: tx, tx: tx}
	q := dbgen.New(rec)
	return &emailCaseEnv{store: userstore.New(q).WithKey(testAtRestKey()), tx: tx, q: q, plans: rec}
}

func (e *emailCaseEnv) insert(t *testing.T, email, role string, extra string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := e.tx.ExecContext(context.Background(),
		`INSERT INTO users (id, email, display_name, role, password_hash`+extraCols(extra)+`) VALUES ($1, $2, 'Boss', $3, 'x'`+extraVals(extra)+`)`,
		id, email, role)
	require.NoError(t, err)
	return id
}

func extraCols(extra string) string {
	if extra == "" {
		return ""
	}
	return ", " + strings.SplitN(extra, "=", 2)[0]
}

func extraVals(extra string) string {
	if extra == "" {
		return ""
	}
	return ", " + strings.SplitN(extra, "=", 2)[1]
}

// Each store method that takes an address finds, refuses or releases for
// BOSS@Example.COM exactly as it does for the lower-case address the row holds.
func TestUserEmailDoors_StoreLookupsLowerTheInput(t *testing.T) {
	const typed = "BOSS@Example.COM"
	ctx := context.Background()

	t.Run("GetByEmail finds a live person", func(t *testing.T) {
		e := newEmailCaseEnv(t)
		id := e.insert(t, "boss@example.com", "user", "")
		got, err := e.store.GetByEmail(ctx, typed)
		require.NoError(t, err)
		require.Equal(t, id, got.ID)
	})

	t.Run("EmailIsTaken counts a deleted row", func(t *testing.T) {
		e := newEmailCaseEnv(t)
		e.insert(t, "boss@example.com", "user", "deleted_at=now()")
		taken, err := e.store.EmailIsTaken(ctx, typed)
		require.NoError(t, err)
		require.True(t, taken)
	})

	t.Run("ServiceAccountName finds a service account", func(t *testing.T) {
		e := newEmailCaseEnv(t)
		_, err := e.tx.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role, service_account) VALUES ($1, 'boss@example.com', 'Boss', 'staff', true)`, uuid.New())
		require.NoError(t, err)
		name, err := e.store.ServiceAccountName(ctx, typed)
		require.NoError(t, err)
		require.Equal(t, "Boss", name)
	})

	t.Run("GetByEmailAnyState finds a deleted row", func(t *testing.T) {
		e := newEmailCaseEnv(t)
		id := e.insert(t, "boss@example.com", "user", "deleted_at=now()")
		got, err := e.store.GetByEmailAnyState(ctx, typed)
		require.NoError(t, err)
		require.Equal(t, id, got.ID)
	})

	t.Run("LookupRequesterByEmail finds a live person", func(t *testing.T) {
		e := newEmailCaseEnv(t)
		id := e.insert(t, "boss@example.com", "user", "")
		got, err := e.store.LookupRequesterByEmail(ctx, typed)
		require.NoError(t, err)
		require.Equal(t, id, got.ID)
	})

	t.Run("LinkSAMLSubject binds the local account", func(t *testing.T) {
		e := newEmailCaseEnv(t)
		id := e.insert(t, "boss@example.com", "staff", "")
		got, applied, err := e.store.LinkSAMLSubject(ctx, id, typed, testIDP, "name-id", "Boss")
		require.NoError(t, err)
		require.True(t, applied)
		require.Equal(t, "name-id", got.SAMLSubject)
	})

	t.Run("AdoptOIDCSubject binds the local account", func(t *testing.T) {
		e := newEmailCaseEnv(t)
		id := e.insert(t, "boss@example.com", "staff", "")
		applied, _, err := e.store.AdoptOIDCSubject(ctx, id, typed, testIDP, "oidc-sub", "Boss")
		require.NoError(t, err)
		require.True(t, applied)
	})

	t.Run("CreateReleasingDeleted releases a deleted holder given the address as it is stored", func(t *testing.T) {
		e := newEmailCaseEnv(t)
		old := e.insert(t, "boss@example.com", "user", "deleted_at=now()")
		fresh := user.User{ID: uuid.New(), Email: "boss@example.com", DisplayName: "New", Role: user.RoleUser, Theme: user.ThemeDevice}
		released, err := e.store.CreateReleasingDeleted(ctx, fresh, user.ReleaseAnyDeleted)
		require.NoError(t, err)
		require.Equal(t, []uuid.UUID{old}, released)
	})

	t.Run("a create that forgot to lower-case is refused by the schema, not stored as a twin", func(t *testing.T) {
		e := newEmailCaseEnv(t)
		e.insert(t, "boss@example.com", "user", "")
		_, err := e.tx.ExecContext(ctx, `SAVEPOINT s`)
		require.NoError(t, err)
		err = e.store.Create(ctx, user.User{ID: uuid.New(), Email: typed, DisplayName: "Twin", Role: user.RoleUser, Theme: user.ThemeDevice})
		require.Error(t, err)
		_, err = e.tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT s`)
		require.NoError(t, err)
		var n int
		require.NoError(t, e.tx.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE lower(email) = 'boss@example.com'`).Scan(&n))
		require.Equal(t, 1, n)
	})
}

// The lookups that used to compare lower(email) = lower($1) scanned the table:
// the unique index on users.email serves them now that the column is lower
// case and the parameter is lowered. With the sequential scan switched off,
// a statement that cannot use the index is still planned as a Seq Scan.
func TestUserEmailDoors_LookupsUseTheIndex(t *testing.T) {
	ctx := context.Background()
	e := newEmailCaseEnv(t)
	_, err := e.tx.ExecContext(ctx, `SET LOCAL enable_seqscan = off`)
	require.NoError(t, err)

	steps := []struct {
		name string
		run  func() error
	}{
		{"GetByEmail", func() error { _, err := e.store.GetByEmail(ctx, "x@example.com"); return err }},
		{"EmailIsTaken", func() error { _, err := e.store.EmailIsTaken(ctx, "x@example.com"); return err }},
		{"GetByEmailAnyState", func() error { _, err := e.store.GetByEmailAnyState(ctx, "x@example.com"); return err }},
		{"LookupRequesterByEmail", func() error { _, err := e.store.LookupRequesterByEmail(ctx, "x@example.com"); return err }},
	}
	for _, s := range steps {
		before := len(e.plans.plans)
		_ = s.run() // not found is the answer; the plan is what is asked
		require.Greater(t, len(e.plans.plans), before, s.name)
		plan := e.plans.plans[len(e.plans.plans)-1]
		require.Contains(t, plan, "users_email_key", "%s should use the unique index; plan:\n%s", s.name, plan)
		require.NotContains(t, plan, "Seq Scan", "%s: %s", s.name, plan)
	}
}
