package admin_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// A decision reader answers a read that fails as an error: never the default,
// which can be longer than the limit an administrator set.
func TestReadAPIKeyMaxLifetimeYears(t *testing.T) {
	cases := []struct {
		name string
		raw  any // nil: no row
		want int
	}{
		{"no row reads as the default", nil, 2},
		{"a value that does not parse reads as the default", "not json", 2},
		{"zero is out of range and reads as the default", 0, 2},
		{"six is out of range and reads as the default", 6, 2},
		{"minus two is out of range and reads as the default", -2, 2},
		{"one is the limit", 1, 1},
		{"minus one is no limit", -1, -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeAdminStore()
			if tc.raw != nil {
				seed(t, f, map[string]any{admin.KeyAPIKeyMaxLifetimeYears: tc.raw})
			}
			got, err := admin.NewService(f).ReadAPIKeyMaxLifetimeYears(context.Background())
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}

	t.Run("a read that fails is an error that names the setting", func(t *testing.T) {
		f := newFakeAdminStore()
		fault := errors.New("pq: the database is down")
		svc := admin.NewService(failingKeyStore{fakeAdminStore: f, key: admin.KeyAPIKeyMaxLifetimeYears, err: fault})
		got, err := svc.ReadAPIKeyMaxLifetimeYears(context.Background())
		require.ErrorIs(t, err, fault)
		require.Contains(t, err.Error(), admin.KeyAPIKeyMaxLifetimeYears)
		require.Zero(t, got)
	})
}
