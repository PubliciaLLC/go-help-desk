package main

import (
	"bytes"
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

func TestSAMLSigningOff(t *testing.T) {
	f := newUnlockFixture(t)
	ctx := context.Background()
	svc := admin.NewService(adminstore.New(f.q))
	require.NoError(t, svc.SetBool(ctx, admin.KeySAMLSignRequests, true))

	require.NoError(t, svc.SetString(ctx, admin.KeySAMLSignedRequired, "an identity provider"))

	var out bytes.Buffer
	require.NoError(t, samlSigningOff(ctx, &out))

	on, err := svc.ReadSAMLSignRequests(ctx)
	require.NoError(t, err)
	require.False(t, on)
	word, err := svc.ReadSAMLSignedRequired(ctx)
	require.NoError(t, err)
	require.Empty(t, word, "the confirmation is withdrawn")
	require.Contains(t, out.String(), "Restart the server")
	entries, err := auditstore.New(f.q).ListByEntity(ctx, "setting",
		uuid.NewSHA1(uuid.NameSpaceOID, []byte("setting:"+admin.KeySAMLSignRequests)), 10, 0)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "saml_signing_off", entries[0].Action)
}

// The way in for an administrator who has only SAML, who cannot confirm it's
// them until signing is on: unlock gives a password that sign-in accepts, even
// with SAML required.
func TestUnlock_GivesASAMLOnlyAdministratorAPassword(t *testing.T) {
	f := newUnlockFixture(t)
	ctx := context.Background()
	require.NoError(t, admin.NewService(adminstore.New(f.q)).SetBool(ctx, admin.KeySAMLEnabled, true))
	u := user.User{ID: uuid.New(), Email: "sso-" + uuid.NewString() + "@test.local", DisplayName: "SSO Admin",
		Role: user.RoleAdmin, SAMLSubject: "sso-" + uuid.NewString(), SAMLProvider: "https://idp.test"}
	require.NoError(t, f.users.Create(ctx, u))

	var out bytes.Buffer
	require.NoError(t, unlock(ctx, u.Email, &out))

	got, err := f.users.GetByEmail(ctx, u.Email)
	require.NoError(t, err)
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(got.PasswordHash), []byte(printedPassword(t, out.String()))))
	require.True(t, user.IsLocalAuthAllowed(got, true))
}
