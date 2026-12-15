package userstore_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The first SAML sign-in of a person who already has a local account links
// that account (DESIGN.md, SAML -> First sign-in provisioning and account
// matching, step 5). Administrators are never linked: they keep password and
// OIDC sign-in, also under Require SAML. Against a real Postgres, like
// saml_signin_test.go, because the rules are asked again by the write.

// localWithRole is a local account of the given role, with a password.
func (e *samlEnv) localWithRole(t *testing.T, email string, role user.Role) user.User {
	t.Helper()
	u, err := e.svc.Create(e.ctx, user.CreateUserInput{
		Email: email, DisplayName: "Local Person", Role: role, Password: "correct horse battery",
	})
	require.NoError(t, err)
	return u
}

func (e *samlEnv) epoch(t *testing.T, id uuid.UUID) int {
	t.Helper()
	return e.count(t, `SELECT session_epoch FROM users WHERE id = $1`, id)
}

func TestSAMLSignIn_FirstSignInLinksALocalAccount(t *testing.T) {
	cases := []struct {
		name   string
		role   user.Role
		legacy bool // stored in mixed case, as rows from before v1.2.0 can be
		sentAs func(addr string) string
	}{
		{"staff", user.RoleStaff, false, func(a string) string { return a }},
		{"user", user.RoleUser, false, func(a string) string { return a }},
		{"address sent in other capitals and spaces", user.RoleStaff, false,
			func(a string) string { return "  " + strings.ToUpper(a) + " " }},
		{"legacy mixed-case stored row", user.RoleStaff, true, func(a string) string { return a }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newSAMLEnv(t)
			addr := uniqueAddr("link")
			var local user.User
			if tc.legacy {
				id := uuid.New()
				stored := "Legacy-" + uuid.NewString()[:8] + "@Example.com"
				e.exec(t, `INSERT INTO users (id, email, display_name, role, password_hash) VALUES ($1, $2, 'Legacy', 'staff', 'x')`, id, stored)
				local = e.row(t, id)
				addr = strings.ToLower(stored)
			} else {
				local = e.localWithRole(t, addr, tc.role)
			}
			e.exec(t, `UPDATE users SET mfa_enabled = true WHERE id = $1`, local.ID)
			before := e.row(t, local.ID)
			ep := e.epoch(t, local.ID)
			subject := "link-subject-" + uuid.NewString()

			got, err := e.signIn(subject, tc.sentAs(addr), "Name From The IdP")
			require.NoError(t, err)
			require.Equal(t, local.ID, got.ID, "the same account, not a new one")

			row := e.row(t, local.ID)
			require.Equal(t, subject, row.SAMLSubject)
			require.Equal(t, "Name From The IdP", row.DisplayName)
			require.Equal(t, before.Role, row.Role)
			require.Equal(t, before.PasswordHash, row.PasswordHash, "the password stays")
			require.True(t, row.MFAEnabled, "the authenticator stays")
			require.Equal(t, before.Email, row.Email, "the stored spelling of the address stays")
			require.Equal(t, ep, e.epoch(t, local.ID), "linking ends no session")
			require.Equal(t, 1, e.count(t, `SELECT count(*) FROM users WHERE lower(email) = lower($1)`, addr))

			again, err := e.signIn(subject, tc.sentAs(addr), "Name From The IdP")
			require.NoError(t, err)
			require.Equal(t, local.ID, again.ID, "the next sign-in finds it by its subject")
		})
	}
}

func TestSAMLSignIn_LocalAccountsThatAreNotLinked(t *testing.T) {
	cases := []struct {
		name    string
		setup   func(t *testing.T, e *samlEnv, addr string) uuid.UUID
		domains []string
		want    error
	}{
		{"administrator", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			return e.localWithRole(t, addr, user.RoleAdmin).ID
		}, nil, user.ErrAccountLinkRefused},
		{"disabled staff", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			u := e.localWithRole(t, addr, user.RoleStaff)
			require.NoError(t, e.svc.Disable(e.ctx, u.ID, nil))
			return u.ID
		}, nil, user.ErrUserDisabled},
		{"disabled administrator", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			e.localWithRole(t, uniqueAddr("other-admin"), user.RoleAdmin)
			u := e.localWithRole(t, addr, user.RoleAdmin)
			require.NoError(t, e.svc.Disable(e.ctx, u.ID, nil))
			return u.ID
		}, nil, user.ErrUserDisabled},
		{"service account", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			id := uuid.New()
			e.exec(t, `INSERT INTO users (id, email, display_name, role, service_account) VALUES ($1, $2, 'Service', 'staff', true)`, id, addr)
			return id
		}, nil, user.ErrEmailTaken},
		{"deleted staff", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			u := e.localWithRole(t, addr, user.RoleStaff)
			require.NoError(t, e.svc.SoftDelete(e.ctx, u.ID, nil))
			return u.ID
		}, nil, user.ErrEmailTaken},
		{"staff bound to an OIDC identity", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			u := e.localWithRole(t, addr, user.RoleStaff)
			e.exec(t, `UPDATE users SET oidc_subject = 'oidc-x' WHERE id = $1`, u.ID)
			return u.ID
		}, nil, user.ErrAccountLinkRefused},
		{"staff whose domain is not allowed", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			return e.localWithRole(t, addr, user.RoleStaff).ID
		}, []string{"other.example"}, user.ErrDomainNotAllowed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newSAMLEnv(t)
			addr := uniqueAddr("notlinked")
			id := tc.setup(t, e, addr)
			before := e.row(t, id)

			_, err := e.svc.UpsertSAMLUser(e.ctx, "nl-subject-"+uuid.NewString(), addr, "Someone", tc.domains)
			require.ErrorIs(t, err, tc.want)

			require.Equal(t, before, e.row(t, id), "a refusal writes nothing")
			require.Equal(t, 1, e.count(t, `SELECT count(*) FROM users WHERE lower(email) = lower($1)`, addr))
			entries, err := e.audit.ListByEntity(e.ctx, "user", id, 50, 0)
			require.NoError(t, err)
			require.Nil(t, findAction(entries, "saml_linked"))
		})
	}
}

// The entry carries ids and flags, never the NameID or the address.
func TestSAMLSignIn_LinkIsAudited(t *testing.T) {
	e := newSAMLEnv(t)
	addr := uniqueAddr("link-audit")
	local := e.localWithRole(t, addr, user.RoleStaff)

	_, err := e.signIn("link-audit-subject", addr, "Audited")
	require.NoError(t, err)

	entries, err := e.audit.ListByEntity(e.ctx, "user", local.ID, 50, 0)
	require.NoError(t, err)
	linked := findAction(entries, "saml_linked")
	require.NotNil(t, linked, "a link must be audited")
	require.NotNil(t, linked.ActorID)
	require.Equal(t, local.ID, *linked.ActorID)
	require.Equal(t, true, linked.After["saml_subject_changed"])
	require.NotContains(t, linked.After, "saml_subject")
	requireNoSecrets(t, linked, "link-audit-subject", addr)
}

// After the link the account is a SAML account, so steps 2 and 3 apply to it.
func TestSAMLSignIn_LinkedAccountIsASAMLAccountFromThenOn(t *testing.T) {
	t.Run("a new NameID relinks it", func(t *testing.T) {
		e := newSAMLEnv(t)
		addr := uniqueAddr("linked-relink")
		local := e.localWithRole(t, addr, user.RoleStaff)

		_, err := e.signIn("linked-s1", addr, "Person")
		require.NoError(t, err)
		got, err := e.signIn("linked-s2", addr, "Person")
		require.NoError(t, err)

		require.Equal(t, local.ID, got.ID)
		require.Equal(t, "linked-s2", e.row(t, local.ID).SAMLSubject)
		entries, err := e.audit.ListByEntity(e.ctx, "user", local.ID, 50, 0)
		require.NoError(t, err)
		require.NotNil(t, findAction(entries, "saml_relinked"))
	})
	t.Run("deleted after linking, the next sign-in makes a new account", func(t *testing.T) {
		e := newSAMLEnv(t)
		addr := uniqueAddr("linked-deleted")
		local := e.localWithRole(t, addr, user.RoleStaff)

		_, err := e.signIn("linked-d1", addr, "Person")
		require.NoError(t, err)
		require.NoError(t, e.svc.SoftDelete(e.ctx, local.ID, nil))
		got, err := e.signIn("linked-d2", addr, "Person")
		require.NoError(t, err)

		require.NotEqual(t, local.ID, got.ID)
		require.Equal(t, "deleted-"+local.ID.String()+"@invalid", e.row(t, local.ID).Email)
	})
}

// The write asks every rule again: a row that changed since the caller read it
// is not linked on the strength of that read.
func TestSAMLSignIn_LinkReasksTheRulesAtTheWrite(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, e *samlEnv, addr string) uuid.UUID
		email func(addr string) string
	}{
		{"administrator", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			return e.localWithRole(t, addr, user.RoleAdmin).ID
		}, nil},
		{"disabled", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			u := e.localWithRole(t, addr, user.RoleStaff)
			require.NoError(t, e.svc.Disable(e.ctx, u.ID, nil))
			return u.ID
		}, nil},
		{"deleted", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			u := e.localWithRole(t, addr, user.RoleStaff)
			require.NoError(t, e.svc.SoftDelete(e.ctx, u.ID, nil))
			return u.ID
		}, nil},
		{"service account", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			id := uuid.New()
			e.exec(t, `INSERT INTO users (id, email, display_name, role, service_account) VALUES ($1, $2, 'Service', 'staff', true)`, id, addr)
			return id
		}, nil},
		{"already has a SAML subject", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			u := e.localWithRole(t, addr, user.RoleStaff)
			e.exec(t, `UPDATE users SET saml_subject = 'taken' WHERE id = $1`, u.ID)
			return u.ID
		}, nil},
		{"has an OIDC subject", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			u := e.localWithRole(t, addr, user.RoleStaff)
			e.exec(t, `UPDATE users SET oidc_subject = 'oidc-y' WHERE id = $1`, u.ID)
			return u.ID
		}, nil},
		{"no longer holds the address", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			return e.localWithRole(t, addr, user.RoleStaff).ID
		}, func(string) string { return uniqueAddr("someone-else") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newSAMLEnv(t)
			addr := uniqueAddr("reask")
			id := tc.setup(t, e, addr)
			before := e.row(t, id)
			asked := addr
			if tc.email != nil {
				asked = tc.email(addr)
			}

			_, ok, err := e.store.LinkSAMLSubject(e.ctx, id, asked, "reask-subject", "New Name")
			require.NoError(t, err)
			require.False(t, ok)
			require.Equal(t, before, e.row(t, id))
		})
	}

	t.Run("a row that meets every rule is linked", func(t *testing.T) {
		e := newSAMLEnv(t)
		addr := uniqueAddr("reask-ok")
		u := e.localWithRole(t, addr, user.RoleStaff)

		got, ok, err := e.store.LinkSAMLSubject(e.ctx, u.ID, strings.ToUpper(addr), "reask-subject", "")
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, "reask-subject", got.SAMLSubject)
		require.Equal(t, u.DisplayName, got.DisplayName, "an empty name leaves the stored one")
	})
}

// Sixteen first sign-ins of one person at the same moment: one account, one
// link, no error. A loser's guarded write matches no row and decides again.
func TestSAMLSignIn_ConcurrentFirstSignInsLinkOneAccount(t *testing.T) {
	cases := []struct {
		name    string
		subject func(i int) string
	}{
		{"same NameID", func(int) string { return "link-race-persistent" }},
		{"a different NameID each time (transient IdP)", func(int) string { return "link-race-" + uuid.NewString() }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newCommittedSAMLEnv(t)
			addr := uniqueAddr("link-race")
			local := e.localWithRole(t, addr, user.RoleStaff)

			ids, errs := e.concurrently(16, func(i int) (user.User, error) {
				return e.signIn(tc.subject(i), addr, "Racer")
			})
			for _, err := range errs {
				require.NoError(t, err)
			}
			require.Len(t, uniq(ids), 1)
			require.True(t, uniq(ids)[local.ID], "every sign-in lands on the local account")
			require.Equal(t, 1, e.count(t, `SELECT count(*) FROM users WHERE email = $1`, addr))
			require.Equal(t, 1, e.count(t, `SELECT count(*) FROM audit_log WHERE entity_id = $1 AND action = 'saml_linked'`, local.ID))
		})
	}
}
