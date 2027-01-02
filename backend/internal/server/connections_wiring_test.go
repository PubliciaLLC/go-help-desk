package server_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
)

// The harness carries a real connection.Service over the real store, so the
// OAuth packages that follow test through the layers production runs.
func TestHarness_ConnectionServiceIsWired(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	name := "Harness app"
	c, created, err := h.connections.Register(ctx, connection.RegistrationInput{
		Name:         &name,
		RedirectURIs: []string{"https://app.example/cb"},
	})
	require.NoError(t, err)
	require.True(t, created)

	got, err := h.connections.Client(ctx, c.ClientID)
	require.NoError(t, err)
	require.Equal(t, c.ID, got.ID)
}

// New builds the five OAuth limiters and they count in the database, in a
// bucket each, like every other limiter (#621).
func TestHarness_OAuthLimitersCountInTheDatabase(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	limiters := h.srv.OAuthLimitersForTest()
	require.Len(t, limiters, 5)
	for i, l := range limiters {
		require.NotNil(t, l, "limiter %d", i)
		ok, err := l.Allow(ctx, "203.0.113.7")
		require.NoError(t, err)
		require.True(t, ok)
	}
	rows := rateRows(t, h, "oauth-")
	require.Len(t, rows, 5)
	for key, n := range rows {
		require.Equal(t, 1, n, key)
	}
}

// The harness runs every test in one transaction, so a store fault inside a
// connection change would abort the whole test: Postgres refuses every later
// statement until a rollback. The joining runner puts each change in a
// savepoint instead, so a refused change leaves the test, and the change's own
// earlier writes, exactly where they were.
func TestHarness_ConnectionAtomicRollsBackOnlyItself(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	newClient := func(t *testing.T) connection.NewClient {
		t.Helper()
		id, err := connection.NewClientID()
		require.NoError(t, err)
		name := id
		return connection.NewClient{
			ID: uuid.New(), ClientID: id, Name: &name,
			RedirectURIs: []string{"https://app.example/cb"},
			MetadataHash: connection.MetadataHash(&name, []string{"https://app.example/cb"}, nil, nil),
		}
	}
	exists := func(t *testing.T, clientID string) bool {
		t.Helper()
		_, err := h.connections.Client(ctx, clientID)
		if errors.Is(err, connection.ErrUnknownClient) {
			return false
		}
		require.NoError(t, err)
		return true
	}

	t.Run("a change that succeeds stays", func(t *testing.T) {
		c := newClient(t)
		require.NoError(t, h.connAtomic.InTx(ctx, func(s connection.Store, _ audit.Store) error {
			return s.InsertClient(ctx, c, 1000)
		}))
		require.True(t, exists(t, c.ClientID))
	})

	t.Run("a change that returns an error is undone, the test carries on", func(t *testing.T) {
		c := newClient(t)
		boom := errors.New("refused")
		err := h.connAtomic.InTx(ctx, func(s connection.Store, _ audit.Store) error {
			if err := s.InsertClient(ctx, c, 1000); err != nil {
				return err
			}
			return boom
		})
		require.ErrorIs(t, err, boom)
		require.False(t, exists(t, c.ClientID), "the insert went with the change")
	})

	t.Run("a database error inside a change does not abort the test", func(t *testing.T) {
		err := h.connAtomic.InTx(ctx, func(connection.Store, audit.Store) error {
			_, err := h.tx.ExecContext(ctx, `INSERT INTO oauth_public_clients (client_id) VALUES (NULL)`)
			return err
		})
		require.Error(t, err)
		// Without a savepoint this is "current transaction is aborted".
		var one int
		require.NoError(t, h.tx.QueryRowContext(ctx, `SELECT 1`).Scan(&one))
		require.Equal(t, 1, one)
		require.False(t, exists(t, "ghd_pc_00000000000000000000000000000000"))
	})

	t.Run("changes nest in the order they ran", func(t *testing.T) {
		a, b := newClient(t), newClient(t)
		require.NoError(t, h.connAtomic.InTx(ctx, func(s connection.Store, _ audit.Store) error {
			return s.InsertClient(ctx, a, 1000)
		}))
		require.Error(t, h.connAtomic.InTx(ctx, func(s connection.Store, _ audit.Store) error {
			if err := s.InsertClient(ctx, b, 1000); err != nil {
				return err
			}
			return errors.New("refused")
		}))
		require.True(t, exists(t, a.ClientID))
		require.False(t, exists(t, b.ClientID))
	})
}

// The committed harness has no shared transaction, so it runs the production
// runner: the same service, on the pool.
func TestCommittedHarness_ConnectionServiceIsWired(t *testing.T) {
	h, cleanup := newCommittedHarness(t)
	defer cleanup()
	ctx := context.Background()

	name := "Committed app"
	c, created, err := h.connections.Register(ctx, connection.RegistrationInput{
		Name:         &name,
		RedirectURIs: []string{"https://app.example/cb"},
	})
	require.NoError(t, err)
	require.True(t, created)

	require.NoError(t, h.connAtomic.InTx(ctx, func(s connection.Store, _ audit.Store) error {
		_, found, err := s.ClientByClientID(ctx, c.ClientID)
		require.True(t, found)
		return err
	}))
}
