package userstore_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Naming the links made under a metadata source leaves one whose subject another
// live account already holds at the entity ID, and names the rest.
func TestNameSAMLProvider_SubjectAlreadyAtTheEntityID(t *testing.T) {
	e := newSAMLEnv(t)
	source := "metadata-url:https://" + uuid.NewString() + ".test"
	entity := "https://" + uuid.NewString() + ".test/idp"
	link := func(label, provider, subject string) uuid.UUID {
		id := e.localWithRole(t, uniqueAddr(label), user.RoleUser).ID
		e.exec(t, `UPDATE users SET saml_provider = $2, saml_subject = $3 WHERE id = $1`, id, provider, subject)
		return id
	}
	gone := link("gone", source, "shared")
	require.NoError(t, e.svc.SoftDelete(e.ctx, gone, nil))
	holder := link("holder", entity, "shared")
	left := link("left", source, "shared")
	free := link("free", source, "free")

	require.NoError(t, e.store.NameSAMLProvider(e.ctx, source, entity))

	require.Equal(t, source, e.row(t, left).SAMLProvider, "it stays listed under the old name")
	require.Equal(t, entity, e.row(t, holder).SAMLProvider)
	require.Equal(t, entity, e.row(t, free).SAMLProvider)
	require.Equal(t, entity, e.row(t, gone).SAMLProvider, "a deleted account is outside the unique index")
}

// Clearing all of a provider's links never takes a passwordless administrator's.
func TestClearSSOLinks_LeavesAnAdministratorWithNoPassword(t *testing.T) {
	for _, protocol := range []string{"saml", "oidc"} {
		t.Run(protocol, func(t *testing.T) {
			e := newSAMLEnv(t)
			provider := "https://" + uuid.NewString() + ".test"
			in := user.CreateUserInput{Email: uniqueAddr("sole"), DisplayName: "Sole", Role: user.RoleAdmin}
			if protocol == "saml" {
				in.SAMLProvider, in.SAMLSubject = provider, "s"
			} else {
				in.OIDCProvider, in.OIDCSubject = provider, "s"
			}
			admin, err := e.svc.Create(e.ctx, in)
			require.NoError(t, err)

			done, err := e.svc.ClearSSOLinks(e.ctx, protocol, provider, nil)
			require.NoError(t, err)

			require.Zero(t, done.Cleared)
			require.Len(t, done.Kept, 1)
			after := e.row(t, admin.ID)
			require.Equal(t, "s", after.SAMLSubject+after.OIDCSubject)
		})
	}
}
