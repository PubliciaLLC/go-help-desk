package admin_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

func TestReadGuestSwitches(t *testing.T) {
	boom := errors.New("disk on fire")
	cases := []struct {
		name    string
		vals    map[string]string
		manyErr error
		want    admin.GuestSwitches
		wantErr bool
		pos     admin.GuestPosition
	}{
		{
			name: "no rows are all off",
			vals: map[string]string{},
			pos:  admin.GuestPositionOff,
		},
		{
			name: "submission alone",
			vals: map[string]string{admin.KeyGuestSubmissionEnabled: "true"},
			want: admin.GuestSwitches{Submission: true},
			pos:  admin.GuestPositionSubmission,
		},
		{
			name: "copy recipients for guests only",
			vals: map[string]string{admin.KeyGuestCCEnabled: "true"},
			want: admin.GuestSwitches{GuestCC: true},
			pos:  admin.GuestPositionCopyOnly,
		},
		{
			name: "every switch on",
			vals: map[string]string{
				admin.KeyGuestSubmissionEnabled:     "true",
				admin.KeyGuestCCEnabled:             "true",
				admin.KeyTicketCCEnabled:            "true",
				admin.KeyTicketCCAttachmentsEnabled: "true",
				admin.KeyGuestAttachmentsEnabled:    "true",
			},
			want: admin.GuestSwitches{Submission: true, GuestCC: true, TicketCC: true, CCUploads: true, GuestUploads: true},
			pos:  admin.GuestPositionSubmission,
		},
		{
			name: "a value that is not a boolean is off",
			vals: map[string]string{admin.KeyTicketCCEnabled: `"yes"`},
			pos:  admin.GuestPositionOff,
		},
		{
			name:    "a read that fails is an error, never off",
			vals:    map[string]string{admin.KeyTicketCCEnabled: "true"},
			manyErr: boom,
			wantErr: true,
			pos:     admin.GuestPositionOff,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &manyStore{fakeAdminStore: seeded(tc.vals), manyErr: tc.manyErr}
			got, err := admin.NewService(m).ReadGuestSwitches(context.Background())
			if tc.wantErr {
				require.ErrorIs(t, err, boom)
				require.Equal(t, admin.GuestSwitches{}, got)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
			require.Equal(t, tc.pos, got.Position())
		})
	}
}

func TestReadGuestSwitches_ReadsOnceWhenTheStoreCanBatch(t *testing.T) {
	m := &manyStore{fakeAdminStore: seeded(map[string]string{})}
	_, err := admin.NewService(m).ReadGuestSwitches(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, m.manys)
	require.Equal(t, 0, m.gets)
}
