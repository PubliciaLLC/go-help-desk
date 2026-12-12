package server

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// The catch-all check fails closed: an unreadable routing setting is an error
// the archive and delete answer with 500, never "not the catch-all". (The
// public AutoAssignGroupID getter returns nil on any read error, so it is not used.)
func TestCatchAllOf(t *testing.T) {
	id := uuid.New()
	boom := errors.New("settings unreadable")
	cases := []struct {
		name    string
		value   string
		err     error
		want    bool
		wantErr error
	}{
		{name: "the catch-all", value: id.String(), want: true},
		{name: "another group", value: uuid.NewString(), want: false},
		{name: "not set", err: admin.ErrSettingNotFound, want: false},
		{name: "cleared", value: "", want: false},
		{name: "unreadable is an error, not no", err: boom, wantErr: boom},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			get := func(context.Context, string) (string, error) { return tc.value, tc.err }
			got, err := catchAllOf(context.Background(), get, id)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}
