package userstore_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// users.first_password_allowed (#876): the import sets it, and every write that
// gives the account a way in clears it. The database refuses the combination
// (users_first_password_allowed_check), so a write that forgot would fail.

func TestFirstPasswordAllowed_EveryCredentialAndLinkWriteClearsIt(t *testing.T) {
	writes := []struct {
		name  string
		write func(e *samlEnv, u user.User) error
	}{
		{"an administrator sets a password", func(e *samlEnv, u user.User) error {
			return e.store.AdminSetPassword(e.ctx, u.ID, "some-hash", nil, false)
		}},
		{"the console unlocks the account", func(e *samlEnv, u user.User) error {
			return e.store.Unlock(e.ctx, u.ID, "some-hash")
		}},
		{"OIDC adopts it", func(e *samlEnv, u user.User) error {
			_, err := adoptOIDC(e, u.ID, u.Email, "sub-"+u.ID.String(), "")
			return err
		}},
		{"SAML links it", func(e *samlEnv, u user.User) error {
			_, _, err := e.store.LinkSAMLSubject(e.ctx, u.ID, u.Email, testIDP, "sub-"+u.ID.String(), "")
			return err
		}},
	}
	for _, tc := range writes {
		t.Run(tc.name, func(t *testing.T) {
			e := newSAMLEnv(t)
			actor := e.localUser(t, uniqueAddr("import-admin")).ID
			u, _ := e.importRow(t, actor, user.ImportInput{Email: uniqueAddr("pending"), DisplayName: "P", Role: user.RoleUser, Mode: user.PasswordGenerated})
			require.True(t, e.row(t, u.ID).FirstPasswordAllowed, "precondition: created and read back as pending")

			require.NoError(t, tc.write(e, u))

			got := e.row(t, u.ID)
			require.False(t, got.FirstPasswordAllowed)
			require.True(t, got.PasswordHash != "" || got.SAMLSubject != "" || got.OIDCSubject != "", "the write did nothing")
		})
	}
}

// Only the import grants it: the New user form's account with no password does not.
func TestFirstPasswordAllowed_NotForOtherAccounts(t *testing.T) {
	e := newSAMLEnv(t)
	u, err := e.svc.Create(e.ctx, user.CreateUserInput{Email: uniqueAddr("form"), DisplayName: "F", Role: user.RoleUser})
	require.NoError(t, err)
	require.False(t, e.row(t, u.ID).FirstPasswordAllowed)
	actor := e.localUser(t, uniqueAddr("import-admin")).ID
	none, _ := e.importRow(t, actor, user.ImportInput{Email: uniqueAddr("sso"), DisplayName: "S", Role: user.RoleUser, Mode: user.PasswordNone})
	require.False(t, e.row(t, none.ID).FirstPasswordAllowed)
}
