package userstore_test

import (
	"context"
	"database/sql"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// queryCounter counts the statements that read rows, so a test can say how many
// round trips an operation took.
type queryCounter struct {
	*sql.DB
	n atomic.Int32
}

func (c *queryCounter) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	c.n.Add(1)
	return c.DB.QueryContext(ctx, q, args...)
}

func (c *queryCounter) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	c.n.Add(1)
	return c.DB.QueryRowContext(ctx, q, args...)
}

// #444: the requester picker's lookup is one bounded query. The accounts that
// cannot be requesters (disabled, deleted, service) are excluded by the query,
// not read and dropped afterwards, so a search whose matches are mostly
// disabled costs the same as any other, and the order is total, so nothing is
// answered twice.
func TestLookupRequesters_OneQueryTenEnabledAccounts(t *testing.T) {
	db, closeDB := freshDatabase(t)
	defer closeDB()
	ctx := context.Background()
	counter := &queryCounter{DB: db.SQL}
	store := userstore.New(dbgen.New(counter)).WithKey(testAtRestKey())

	// 60 matches, only the multiples of 7 enabled (9 of them); and one match
	// each that is deleted and a service identity, which are never found.
	for i := 0; i < 60; i++ {
		u := user.User{
			ID: uuid.New(), Email: fmt.Sprintf("find%02d@test.local", i), DisplayName: fmt.Sprintf("Findable %02d", i),
			Role: user.RoleUser, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}
		require.NoError(t, store.Create(ctx, u))
	}
	// (Create does not take the flag; Disable is the way an account gets it.)
	for i := 0; i < 60; i++ {
		if i%7 != 0 {
			u, err := store.GetByEmail(ctx, fmt.Sprintf("find%02d@test.local", i))
			require.NoError(t, err)
			require.NoError(t, store.Disable(ctx, u.ID))
		}
	}
	_, err := db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role, deleted_at)
		VALUES (gen_random_uuid(), 'find-deleted@test.local', 'Findable Deleted', 'user', now())`)
	require.NoError(t, err)
	_, err = db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role, service_account)
		VALUES (gen_random_uuid(), 'find-svc@test.local', 'Findable Service', 'staff', true)`)
	require.NoError(t, err)

	counter.n.Store(0)
	got, err := store.LookupRequesters(ctx, "findable")
	require.NoError(t, err)
	require.EqualValues(t, 1, counter.n.Load(), "one query, however many matches are disabled")

	var names []string
	seen := map[uuid.UUID]bool{}
	for _, u := range got {
		require.False(t, seen[u.ID], "%s twice", u.Email)
		seen[u.ID] = true
		require.False(t, u.Disabled)
		names = append(names, u.DisplayName)
	}
	require.Equal(t, []string{
		"Findable 00", "Findable 07", "Findable 14", "Findable 21", "Findable 28",
		"Findable 35", "Findable 42", "Findable 49", "Findable 56",
	}, names, "all nine enabled accounts, by display name")

	// And the cap is the query's own: more enabled matches than ten still
	// answers ten.
	for i := 60; i < 80; i++ {
		require.NoError(t, store.Create(ctx, user.User{
			ID: uuid.New(), Email: fmt.Sprintf("find%02d@test.local", i), DisplayName: fmt.Sprintf("Findable %02d", i),
			Role: user.RoleUser, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}))
	}
	got, err = store.LookupRequesters(ctx, "findable")
	require.NoError(t, err)
	require.Len(t, got, 10)

	// LIKE wildcards in q are text, as in the admin search.
	got, err = store.LookupRequesters(ctx, "%%")
	require.NoError(t, err)
	require.Empty(t, got)
}

// The id form of the lookup leaves out the same accounts, in the query itself,
// and answers ErrNotFound for all of them.
func TestLookupRequesterByID_ExcludesWhatTheSearchExcludes(t *testing.T) {
	db, closeDB := freshDatabase(t)
	defer closeDB()
	ctx := context.Background()
	store := userstore.New(dbgen.New(db.SQL)).WithKey(testAtRestKey())

	live := user.User{
		ID: uuid.New(), Email: "byid-live@test.local", DisplayName: "ById Live",
		Role: user.RoleUser, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	require.NoError(t, store.Create(ctx, live))
	got, err := store.LookupRequesterByID(ctx, live.ID)
	require.NoError(t, err)
	require.Equal(t, live.ID, got.ID)
	require.Equal(t, "ById Live", got.DisplayName)

	off := user.User{
		ID: uuid.New(), Email: "byid-off@test.local", DisplayName: "ById Off",
		Role: user.RoleUser, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	require.NoError(t, store.Create(ctx, off))
	require.NoError(t, store.Disable(ctx, off.ID))

	deleted, svc := uuid.New(), uuid.New()
	_, err = db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role, deleted_at)
		VALUES ($1, 'byid-del@test.local', 'ById Deleted', 'user', now())`, deleted)
	require.NoError(t, err)
	_, err = db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role, service_account)
		VALUES ($1, 'byid-svc@test.local', 'ById Service', 'staff', true)`, svc)
	require.NoError(t, err)

	for name, id := range map[string]uuid.UUID{
		"unknown": uuid.New(), "disabled": off.ID, "deleted": deleted, "service": svc,
	} {
		_, err := store.LookupRequesterByID(ctx, id)
		require.ErrorIs(t, err, user.ErrNotFound, name)
	}
}

// The address form of the lookup (H3.12): the picker's rule for a typed address.
// A deleted, disabled or service account is no account to file for, and the
// answer does not say which of those it was. The match ignores case, as every
// other lookup by address does.
func TestLookupRequesterByEmail_ExcludesWhatTheSearchExcludes(t *testing.T) {
	db, closeDB := freshDatabase(t)
	defer closeDB()
	ctx := context.Background()
	store := userstore.New(dbgen.New(db.SQL)).WithKey(testAtRestKey())

	live := user.User{
		ID: uuid.New(), Email: "bymail-live@test.local", DisplayName: "ByMail Live",
		Role: user.RoleUser, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	require.NoError(t, store.Create(ctx, live))
	for _, addr := range []string{"bymail-live@test.local", "ByMail-LIVE@Test.Local"} {
		got, err := store.LookupRequesterByEmail(ctx, addr)
		require.NoError(t, err, addr)
		require.Equal(t, live.ID, got.ID, addr)
	}

	off := user.User{
		ID: uuid.New(), Email: "bymail-off@test.local", DisplayName: "ByMail Off",
		Role: user.RoleUser, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	require.NoError(t, store.Create(ctx, off))
	require.NoError(t, store.Disable(ctx, off.ID))
	_, err := db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role, deleted_at)
		VALUES ($1, 'bymail-del@test.local', 'ByMail Deleted', 'user', now())`, uuid.New())
	require.NoError(t, err)
	_, err = db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role, service_account)
		VALUES ($1, 'bymail-svc@test.local', 'ByMail Service', 'staff', true)`, uuid.New())
	require.NoError(t, err)

	for _, addr := range []string{"nobody@test.local", "bymail-off@test.local", "bymail-del@test.local", "bymail-svc@test.local"} {
		_, err := store.LookupRequesterByEmail(ctx, addr)
		require.ErrorIs(t, err, user.ErrNotFound, addr)
	}
}

// A typed address is one address in any capitals: the store lower-cases what it
// is given, and the row is stored lower case (migration 000090), so one row
// answers. Replaces TestLookupRequesterByEmail_LegacyMixedCase, whose twins the
// schema now refuses.
func TestLookupRequesterByEmail_AnyCaseOfTheInput(t *testing.T) {
	db, closeDB := freshDatabase(t)
	defer closeDB()
	ctx := context.Background()
	store := userstore.New(dbgen.New(db.SQL)).WithKey(testAtRestKey())

	id := uuid.New()
	_, err := db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role) VALUES ($1, 'solo@test.local', 'Solo', 'user')`, id)
	require.NoError(t, err)
	for _, typed := range []string{"solo@test.local", "Solo@Test.Local", "SOLO@TEST.LOCAL"} {
		got, err := store.LookupRequesterByEmail(ctx, typed)
		require.NoError(t, err, typed)
		require.Equal(t, id, got.ID, typed)
	}
}

// Legacy data can hold 'A@x' and 'a@x' side by side (every write lower-cases the
// address now, an older one did not). The lookup is still compared ignoring
// case, so a legacy mixed-case row alone is found by the lower-cased address a
// typed one arrives as (before 1.3.0 that was a miss and a guest ticket), and
// with two the exact match wins, the same one every time.
func TestLookupRequesterByEmail_LegacyMixedCase(t *testing.T) {
	db, closeDB := freshDatabase(t)
	defer closeDB()
	ctx := context.Background()
	store := userstore.New(dbgen.New(db.SQL)).WithKey(testAtRestKey())

	insert := func(id uuid.UUID, email, created string) {
		t.Helper()
		_, err := db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role, created_at)
			VALUES ($1, $2, 'Legacy', 'user', $3::timestamptz)`, id, email, created)
		require.NoError(t, err)
	}

	alone := uuid.New()
	insert(alone, "Solo@Test.Local", "2020-01-01T00:00:00Z")
	got, err := store.LookupRequesterByEmail(ctx, "solo@test.local")
	require.NoError(t, err)
	require.Equal(t, alone, got.ID, "a legacy mixed-case row alone is matched")

	// The mixed-case row is the older one, so only the exact-match term of the
	// order can put the lower-case row first; and a third, newer spelling must
	// not change the answer.
	mixed, exact, other := uuid.New(), uuid.New(), uuid.New()
	insert(mixed, "Pair@Test.Local", "2020-01-01T00:00:00Z")
	insert(exact, "pair@test.local", "2021-01-01T00:00:00Z")
	insert(other, "PAIR@test.local", "2022-01-01T00:00:00Z")
	for i := 0; i < 5; i++ {
		got, err := store.LookupRequesterByEmail(ctx, "pair@test.local")
		require.NoError(t, err)
		require.Equal(t, exact, got.ID, "the exact match wins, whichever row is older")
	}

	// With no exact row the oldest answers, not whichever the planner reads
	// first and not whichever id sorts first: one pair has the older row on the
	// smaller id and one on the larger, so no ordering by id alone passes both.
	for i, ids := range [][2]string{
		{"00000000-0000-0000-0000-0000000000a1", "00000000-0000-0000-0000-0000000000a2"},
		{"00000000-0000-0000-0000-0000000000b2", "00000000-0000-0000-0000-0000000000b1"},
	} {
		older, newer := uuid.MustParse(ids[0]), uuid.MustParse(ids[1])
		insert(newer, fmt.Sprintf("Tie%d@Test.Local", i), "2022-01-01T00:00:00Z")
		insert(older, fmt.Sprintf("TIE%d@test.local", i), "2021-01-01T00:00:00Z")
		got, err := store.LookupRequesterByEmail(ctx, fmt.Sprintf("tie%d@test.local", i))
		require.NoError(t, err)
		require.Equal(t, older, got.ID, "with no exact match the oldest row answers")
	}
}
