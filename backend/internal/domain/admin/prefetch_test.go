package admin_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

func TestPrefetch_ReadersAnswerFromOneRead(t *testing.T) {
	m := &manyStore{fakeAdminStore: seeded(map[string]string{
		admin.KeySLAEnabled:      "true",
		admin.KeyAttachmentMaxMB: "7",
		admin.KeyUsersShowItems:  "true",
	})}
	svc := admin.NewService(m)
	ctx := svc.Prefetch(context.Background(),
		admin.KeySLAEnabled, admin.KeyAttachmentMaxMB, admin.KeySAMLEnabled)

	on, err := svc.SLAEnabled(ctx)
	require.NoError(t, err)
	require.True(t, on)
	require.Equal(t, 7, svc.AttachmentMaxMB(ctx))
	saml, err := svc.ReadSAMLEnabled(ctx)
	require.NoError(t, err, "a key with no row is the default, as from the store")
	require.False(t, saml)
	_, err = svc.GetBool(ctx, admin.KeySAMLEnabled)
	require.ErrorIs(t, err, admin.ErrSettingNotFound)
	require.Equal(t, 1, m.manys)
	require.Equal(t, 0, m.gets)

	require.True(t, svc.UsersShowItems(ctx), "a key not asked for is read")
	require.Equal(t, 1, m.gets)
}

func TestPrefetch_AFailedBatchLeavesEachReaderToItself(t *testing.T) {
	m := &manyStore{
		fakeAdminStore: seeded(map[string]string{admin.KeySLAEnabled: "true"}),
		manyErr:        errors.New("connection refused"),
	}
	svc := admin.NewService(m)
	ctx := svc.Prefetch(context.Background(), admin.KeySLAEnabled)

	on, err := svc.SLAEnabled(ctx)
	require.NoError(t, err)
	require.True(t, on)
	require.Equal(t, 1, m.gets)
}
