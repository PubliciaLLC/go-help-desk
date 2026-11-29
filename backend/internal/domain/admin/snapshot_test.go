package admin_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
)

// manyStore is a Store that can also answer a batch, and counts what it is asked.
type manyStore struct {
	*fakeAdminStore
	gets, manys int
	manyKeys    [][]string
	manyErr     error
}

func (m *manyStore) Get(ctx context.Context, key string) ([]byte, error) {
	m.gets++
	return m.fakeAdminStore.Get(ctx, key)
}

func (m *manyStore) GetMany(_ context.Context, keys []string) (map[string][]byte, error) {
	m.manys++
	m.manyKeys = append(m.manyKeys, keys)
	if m.manyErr != nil {
		return nil, m.manyErr
	}
	out := map[string][]byte{}
	for _, k := range keys {
		if v, ok := m.data[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

// countingStore is a Store with no batch read: the optional interface is absent.
type countingStore struct {
	*fakeAdminStore
	gets int
}

func (c *countingStore) Get(ctx context.Context, key string) ([]byte, error) {
	c.gets++
	return c.fakeAdminStore.Get(ctx, key)
}

var snapshotKeys = []string{
	admin.KeyGuestSubmissionEnabled, admin.KeyGuestsShowTypes, admin.KeyGuestsShowItems,
	admin.KeyUsersShowItems, admin.KeyTicketScopeEnforced,
}

var _ catalogue.Settings = admin.Snapshot{}

func seeded(vals map[string]string) *fakeAdminStore {
	f := newFakeAdminStore()
	for k, v := range vals {
		f.data[k] = []byte(v)
	}
	return f
}

func TestSnapshot_OneBatchReadWhenTheStoreCanBatch(t *testing.T) {
	m := &manyStore{fakeAdminStore: seeded(map[string]string{
		admin.KeyGuestSubmissionEnabled: "true",
		admin.KeyGuestsShowTypes:        "true",
		admin.KeyTicketScopeEnforced:    "true",
	})}
	ctx := context.Background()

	snap, err := admin.NewService(m).Snapshot(ctx, snapshotKeys...)
	require.NoError(t, err)

	require.True(t, snap.GuestSubmissionEnabled(ctx))
	require.True(t, snap.GuestsShowTypes(ctx))
	require.False(t, snap.GuestsShowItems(ctx), "a key with no row reads as off, as the service reads it")
	require.False(t, snap.UsersShowItems(ctx))
	require.True(t, snap.TicketScopeEnforced(ctx))

	require.Equal(t, 1, m.manys, "one batch read")
	require.Equal(t, 0, m.gets, "and no per-key read after it")
	require.ElementsMatch(t, snapshotKeys, m.manyKeys[0])
}

func TestSnapshot_ManyGetterFallsBackToPerKeyReads(t *testing.T) {
	c := &countingStore{fakeAdminStore: seeded(map[string]string{
		admin.KeyUsersShowItems:         "true",
		admin.KeyGuestSubmissionEnabled: "true",
	})}
	ctx := context.Background()

	snap, err := admin.NewService(c).Snapshot(ctx, snapshotKeys...)
	require.NoError(t, err)
	require.Equal(t, len(snapshotKeys), c.gets, "no batch read on this store: one read per key")

	before := c.gets
	require.True(t, snap.UsersShowItems(ctx))
	require.True(t, snap.GuestSubmissionEnabled(ctx))
	require.False(t, snap.GuestsShowTypes(ctx), "absent reads as off")
	require.False(t, snap.TicketScopeEnforced(ctx))
	require.Equal(t, before, c.gets, "answers come from the snapshot, not the store")
}

func TestSnapshot_SameAnswersAsTheService(t *testing.T) {
	// All 16 combinations of the four catalogue settings, for every caller kind.
	keys := []string{admin.KeyGuestSubmissionEnabled, admin.KeyGuestsShowTypes, admin.KeyGuestsShowItems, admin.KeyUsersShowItems}
	for mask := 0; mask < 16; mask++ {
		vals := map[string]string{}
		for i, k := range keys {
			vals[k] = fmt.Sprint(mask&(1<<i) != 0)
		}
		for name, store := range map[string]admin.Store{
			"batch":    &manyStore{fakeAdminStore: seeded(vals)},
			"fallback": &countingStore{fakeAdminStore: seeded(vals)},
		} {
			ctx := context.Background()
			svc := admin.NewService(store)
			snap, err := svc.Snapshot(ctx, snapshotKeys...)
			require.NoError(t, err)
			for _, who := range []catalogue.Who{catalogue.Unknown, catalogue.Guest, catalogue.Requester, catalogue.Staff} {
				require.Equal(t, catalogue.VisibleLevels(ctx, svc, who), catalogue.VisibleLevels(ctx, snap, who),
					"%s mask %04b who %d", name, mask, who)
			}
		}
	}
}

func TestSnapshot_ADamagedValueReadsAsOff(t *testing.T) {
	m := &manyStore{fakeAdminStore: seeded(map[string]string{admin.KeyGuestSubmissionEnabled: `"yes"`})}
	ctx := context.Background()
	snap, err := admin.NewService(m).Snapshot(ctx, snapshotKeys...)
	require.NoError(t, err)
	require.False(t, snap.GuestSubmissionEnabled(ctx), "as Service.GuestSubmissionEnabled does")
}

func TestSnapshot_ABatchFaultIsAnError(t *testing.T) {
	boom := errors.New("connection reset")
	m := &manyStore{fakeAdminStore: newFakeAdminStore(), manyErr: boom}
	_, err := admin.NewService(m).Snapshot(context.Background(), snapshotKeys...)
	require.ErrorIs(t, err, boom, "a fault must reach the caller; it is not 'every setting is off'")
}

func TestSnapshot_AKeyNotAskedForIsReadFromTheStore(t *testing.T) {
	m := &manyStore{fakeAdminStore: seeded(map[string]string{admin.KeyUsersShowItems: "true"})}
	ctx := context.Background()
	snap, err := admin.NewService(m).Snapshot(ctx, admin.KeyGuestSubmissionEnabled)
	require.NoError(t, err)
	require.True(t, snap.UsersShowItems(ctx), "not loaded, so read through rather than answered 'off'")
	require.Equal(t, 1, m.gets)
}
