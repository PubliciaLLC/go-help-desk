package userstore_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// A write that would give a second live account a NameID is "not applied", the
// answer callers already treat as a lost race. Each case has its own
// transaction: the refusal aborts it.
func TestSAMLSubject_OneLiveAccount(t *testing.T) {
	writes := map[string]func(e *samlEnv, u user.User, subject string) (bool, error){
		"link": func(e *samlEnv, u user.User, subject string) (bool, error) {
			_, ok, err := e.store.LinkSAMLSubject(e.ctx, u.ID, u.Email, testIDP, subject, "")
			return ok, err
		},
		"relink": func(e *samlEnv, u user.User, subject string) (bool, error) {
			_, err := e.tx.ExecContext(e.ctx, `UPDATE users SET saml_provider = 'https://idp.test', saml_subject = $2 WHERE id = $1`, u.ID, "was-"+u.ID.String())
			if err != nil {
				return false, err
			}
			_, ok, err := e.store.RelinkSAMLSubject(e.ctx, u.ID, testIDP, subject, "")
			return ok, err
		},
	}
	for name, write := range writes {
		for _, deleted := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				e := newSAMLEnv(t)
				subject := "one-" + uuid.NewString()
				holder := e.localWithRole(t, uniqueAddr("holder"), user.RoleUser)
				e.exec(t, `UPDATE users SET saml_provider = 'https://idp.test', saml_subject = $2 WHERE id = $1`, holder.ID, subject)
				if deleted {
					require.NoError(t, e.svc.SoftDelete(e.ctx, holder.ID, nil))
				}
				other := e.localWithRole(t, uniqueAddr("other"), user.RoleUser)

				ok, err := write(e, other, subject)
				require.NoError(t, err)
				require.Equal(t, deleted, ok, "only a deleted holder leaves the NameID free")
			})
		}
	}
}
