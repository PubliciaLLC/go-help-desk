package userstore_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The OIDC sign-in against a real Postgres, held to what the SAML one already
// does (DESIGN.md, SSO: who may be linked). The rule that decides is shared with
// SAML (linkRefusal) and so are the two guarded writes
// (TestLinkWritesAskTheSameRules); what is pinned here is what the OIDC upsert
// does with them: the case-insensitive holder, the audit entry, the stored
// spelling, and the lost race.

func (e *samlEnv) signInOIDC(subject, email, name string) (user.User, error) {
	return e.svc.UpsertOIDCUser(e.ctx, subject, email, name, nil)
}

func TestOIDCSignIn_FirstSignInLinksALocalAccount(t *testing.T) {
	cases := []struct {
		name   string
		legacy bool // stored in mixed case, as rows from before v1.2.0 can be
	}{
		{"an account stored in lower case", false},
		{"a legacy mixed-case stored row", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newSAMLEnv(t)
			addr := uniqueAddr("oidc-link")
			var local user.User
			if tc.legacy {
				id := uuid.New()
				stored := "Legacy-" + uuid.NewString()[:8] + "@Example.com"
				e.exec(t, `INSERT INTO users (id, email, display_name, role, password_hash) VALUES ($1, $2, 'Legacy', 'staff', 'x')`, id, stored)
				local = e.row(t, id)
				addr = "legacy-" + stored[len("Legacy-"):]
			} else {
				local = e.localWithRole(t, addr, user.RoleStaff)
			}
			ep := e.epoch(t, local.ID)
			subject := "oidc-subject-" + uuid.NewString()

			got, err := e.signInOIDC(subject, addr, "Name From The IdP")
			require.NoError(t, err)
			require.Equal(t, local.ID, got.ID, "the same account, not a twin of it")

			row := e.row(t, local.ID)
			require.Equal(t, subject, row.OIDCSubject)
			require.Equal(t, local.Email, row.Email, "the stored spelling of the address stays")
			require.Equal(t, local.PasswordHash, row.PasswordHash)
			require.Equal(t, ep, e.epoch(t, local.ID), "linking ends no session")
			require.Equal(t, 1, e.count(t, `SELECT count(*) FROM users WHERE lower(email) = lower($1)`, addr))
		})
	}
}

func TestOIDCSignIn_LinkIsAudited(t *testing.T) {
	e := newSAMLEnv(t)
	addr := uniqueAddr("oidc-link-audit")
	local := e.localWithRole(t, addr, user.RoleStaff)

	_, err := e.signInOIDC("oidc-link-audit-subject", addr, "Audited")
	require.NoError(t, err)

	entries, err := e.audit.ListByEntity(e.ctx, "user", local.ID, 50, 0)
	require.NoError(t, err)
	linked := findAction(entries, "oidc_linked")
	require.NotNil(t, linked, "a link must be audited")
	require.NotNil(t, linked.ActorID)
	require.Equal(t, local.ID, *linked.ActorID, "the actor is the account that was linked")
	require.Equal(t, map[string]any{"oidc_subject_changed": true}, linked.After)
	requireNoSecrets(t, linked, "oidc-link-audit-subject", addr)
}

// The address the provider sends differs from the stored one only in case: not a
// change. The stored spelling stays (owner decision 4), as it does for SAML.
func TestOIDCSignIn_KnownSubjectKeepsTheStoredSpelling(t *testing.T) {
	e := newSAMLEnv(t)
	id := uuid.New()
	stored := "Case-" + uuid.NewString()[:8] + "@Example.com"
	e.exec(t, `INSERT INTO users (id, email, display_name, role, oidc_subject) VALUES ($1, $2, 'Case', 'user', 'known-oidc')`, id, stored)

	_, err := e.signInOIDC("known-oidc", "case-"+stored[len("Case-"):], "Case Renamed")
	require.NoError(t, err)

	row := e.row(t, id)
	require.Equal(t, stored, row.Email)
	require.Equal(t, "Case Renamed", row.DisplayName)
}

func TestOIDCSignIn_LocalAccountsThatAreNotLinked(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, e *samlEnv, addr string) uuid.UUID
		want  error
	}{
		{"administrator", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			return e.localWithRole(t, addr, user.RoleAdmin).ID
		}, user.ErrAccountLinkRefused},
		{"disabled staff", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			u := e.localWithRole(t, addr, user.RoleStaff)
			require.NoError(t, e.svc.Disable(e.ctx, u.ID, nil))
			return u.ID
		}, user.ErrUserDisabled},
		{"service account", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			id := uuid.New()
			e.exec(t, `INSERT INTO users (id, email, display_name, role, service_account) VALUES ($1, $2, 'Service', 'staff', true)`, id, addr)
			return id
		}, user.ErrEmailTaken},
		{"deleted staff", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			u := e.localWithRole(t, addr, user.RoleStaff)
			require.NoError(t, e.svc.SoftDelete(e.ctx, u.ID, nil))
			return u.ID
		}, user.ErrEmailTaken},
		{"staff bound to a SAML identity", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			u := e.localWithRole(t, addr, user.RoleStaff)
			e.exec(t, `UPDATE users SET saml_subject = 'saml-x' WHERE id = $1`, u.ID)
			return u.ID
		}, user.ErrAccountLinkRefused},
		{"staff bound to another OIDC identity", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			u := e.localWithRole(t, addr, user.RoleStaff)
			e.exec(t, `UPDATE users SET oidc_subject = 'oidc-x' WHERE id = $1`, u.ID)
			return u.ID
		}, user.ErrAccountLinkRefused},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newSAMLEnv(t)
			addr := uniqueAddr("oidc-notlinked")
			id := tc.setup(t, e, addr)
			before := e.row(t, id)

			_, err := e.signInOIDC("oidc-nl-subject-"+uuid.NewString(), addr, "Someone")
			require.ErrorIs(t, err, tc.want)

			require.Equal(t, before, e.row(t, id), "a refusal writes nothing")
			require.Equal(t, 1, e.count(t, `SELECT count(*) FROM users WHERE lower(email) = lower($1)`, addr))
			entries, err := e.audit.ListByEntity(e.ctx, "user", id, 50, 0)
			require.NoError(t, err)
			require.Nil(t, findAction(entries, "oidc_linked"))
		})
	}
}

// Sixteen first sign-ins of one person at the same moment (two tabs, a double
// click): one account, one link, one audit entry, no error. A loser's guarded
// write matches no row and decides again, as it does for SAML.
func TestOIDCSignIn_ConcurrentFirstSignInsLinkOneAccount(t *testing.T) {
	e := newCommittedSAMLEnv(t)
	addr := uniqueAddr("oidc-link-race")
	local := e.localWithRole(t, addr, user.RoleStaff)

	ids, errs := e.concurrently(16, func(int) (user.User, error) {
		return e.signInOIDC("oidc-link-race-subject", addr, "Racer")
	})
	for _, err := range errs {
		require.NoError(t, err)
	}
	require.Len(t, uniq(ids), 1)
	require.True(t, uniq(ids)[local.ID], "every sign-in lands on the local account")
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM users WHERE lower(email) = lower($1)`, addr))
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM audit_log WHERE entity_id = $1 AND action = 'oidc_linked'`, local.ID))
}

// The allowed-domain list is asked of every OIDC sign-in, a known subject
// included, as it is of SAML's (owner decision 5). The address judged is the one
// the account will hold: what the provider now sends if it vouches for one, else
// the stored one. An identity provider that stops vouching for the address (the
// user edited it, so it is unverified; or no claim at all) must not let an
// account the list has since put off sign in.
func TestOIDCSignIn_KnownSubjectRespectsTheDomainAllowlist(t *testing.T) {
	cases := []struct {
		name    string
		sent    func(addr string) string
		domains []string
		want    error
	}{
		{"the address it holds is off the list", func(a string) string { return a }, []string{"other.example"}, user.ErrDomainNotAllowed},
		{"the address it holds is on the list", func(a string) string { return a }, []string{"example.com"}, nil},
		{"the address the provider now sends is off the list", func(string) string { return "moved@elsewhere.test" }, []string{"example.com"}, user.ErrDomainNotAllowed},
		{"no address sent, the held one is judged", func(string) string { return "" }, []string{"other.example"}, user.ErrDomainNotAllowed},
		{"no address sent, the held one is on the list", func(string) string { return "" }, []string{"example.com"}, nil},
		{"no list", func(a string) string { return a }, nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newSAMLEnv(t)
			addr := uniqueAddr("oidc-known-domain")
			first, err := e.signInOIDC("oidc-kd-1", addr, "Person")
			require.NoError(t, err)
			before := e.row(t, first.ID)

			_, err = e.svc.UpsertOIDCUser(e.ctx, "oidc-kd-1", tc.sent(addr), "Renamed", tc.domains)
			if tc.want != nil {
				require.ErrorIs(t, err, tc.want)
				require.Equal(t, before, e.row(t, first.ID), "a refusal writes nothing")
				return
			}
			require.NoError(t, err)
		})
	}
}

// A person whose OIDC account was deleted is told the address is taken
// (email_taken), as before the shared rule: a deleted account keeps its address
// and its subject, and neither is theirs to claim by signing in. Not "this
// account cannot be linked", and not after three wasted passes.
func TestOIDCSignIn_ADeletedOIDCAccountComesBack(t *testing.T) {
	cases := []struct {
		name    string
		address func(old string) string
	}{
		{"the same address", func(old string) string { return old }},
		{"a new address", func(string) string { return uniqueAddr("oidc-new-address") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Committed: the new-address case ends in a unique violation, which
			// poisons a test transaction (25P02) instead of being answered.
			e := newCommittedSAMLEnv(t)
			addr := uniqueAddr("oidc-gone-back")
			sub := "oidc-sub-" + uuid.NewString()
			first, err := e.signInOIDC(sub, addr, "Oidc Person")
			require.NoError(t, err)
			require.NoError(t, e.svc.SoftDelete(e.ctx, first.ID, nil))
			before := e.row(t, first.ID)

			_, err = e.signInOIDC(sub, tc.address(addr), "Oidc Person")
			require.ErrorIs(t, err, user.ErrEmailTaken)
			require.Equal(t, before, e.row(t, first.ID), "a refusal writes nothing")
		})
	}
}
