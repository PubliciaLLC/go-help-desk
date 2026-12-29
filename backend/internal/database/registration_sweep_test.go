package database_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/database/registrationstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/registration"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestRegistrationStore_DeleteExpiredKeepsAWeekOfExpiredLinks(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()

	s := registrationstore.New(q)
	ctx := context.Background()
	// Whatever another run committed would be counted too.
	_, err := tx.ExecContext(ctx, `DELETE FROM pending_registrations`)
	require.NoError(t, err)

	add := func(expiresIn time.Duration) uuid.UUID {
		id := uuid.New()
		_, err := s.Upsert(ctx, registration.PendingRegistration{
			ID:        id,
			Email:     id.String() + "@test.local",
			ExpiresAt: time.Now().Add(expiresIn),
			CreatedAt: time.Now(),
		})
		require.NoError(t, err)
		return id
	}
	const day = 24 * time.Hour
	old, recent, live := add(-8*day), add(-day), add(day)

	n, err := s.DeleteExpired(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 1, n)

	_, err = s.GetByID(ctx, old)
	require.ErrorIs(t, err, registration.ErrNotFound)
	for _, id := range []uuid.UUID{recent, live} {
		_, err = s.GetByID(ctx, id)
		require.NoError(t, err)
	}
}
