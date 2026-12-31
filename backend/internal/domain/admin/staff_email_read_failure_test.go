package admin_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// failingStore is a settings table that cannot be read at all, which is not the
// same as a row that is not there.
type failingStore struct{ *fakeAdminStore }

func (failingStore) Get(context.Context, string) ([]byte, error) {
	return nil, errors.New("database is unavailable")
}

func TestStaffEmailOverrides_AFailedReadLeavesEachPersonTheirChoice(t *testing.T) {
	ov := admin.NewService(failingStore{newFakeAdminStore()}).StaffEmailOverrides(context.Background())
	for _, sw := range []notification.StaffSwitch{
		notification.SwitchAssigned, notification.SwitchActivity, notification.SwitchGroup, notification.SwitchSLA,
	} {
		on := notification.StaffPrefs{Assigned: true, Activity: true, Group: true, SLA: true}
		require.True(t, ov.Allows(sw, on), "%s: the person asked for it", sw)
		require.False(t, ov.Allows(sw, notification.StaffPrefs{}), "%s: the person declined it", sw)
		require.False(t, ov.Forced(sw), "%s", sw)
	}
}
