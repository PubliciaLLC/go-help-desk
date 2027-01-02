package userstore_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The takeover rule is written once, in domain/user (linkRefusal), and asked
// again at the write by two statements that cannot be one, because a query
// cannot choose a column: AdoptUserByOIDCSubject and LinkLocalUserToSAMLSubject.
// This is the table that holds them to the same meaning. Every row is run
// against both writes and must be answered the same, so a rule added to one
// statement and not the other fails here and not in production.
//
// The rule, from DESIGN.md (SSO: who may be linked): the account still holds the
// address (ignoring case), is live and enabled, is not an administrator or a
// service account, and holds no subject of either provider.

// ssoLinkWrite is one of the two guarded writes, asked for the same thing.
type ssoLinkWrite struct {
	name string
	// bind runs the write for id, as the account holding email, to subject.
	bind func(e *samlEnv, id uuid.UUID, email, subject, displayName string) (bool, error)
	// subjectOf reads back the subject this write binds.
	subjectOf  func(u user.User) string
	providerOf func(u user.User) string
	// setOwn and setOther put a subject of this provider, or of the other one, on a row.
	setOwn, setOther string // column names
}

func ssoLinkWrites() []ssoLinkWrite {
	return []ssoLinkWrite{
		{
			name: "oidc",
			bind: func(e *samlEnv, id uuid.UUID, email, subject, displayName string) (bool, error) {
				return adoptOIDC(e, id, email, subject, displayName)
			},
			subjectOf:  func(u user.User) string { return u.OIDCSubject },
			providerOf: func(u user.User) string { return u.OIDCProvider },
			setOwn:     "oidc_subject", setOther: "saml_subject",
		},
		{
			name: "saml",
			bind: func(e *samlEnv, id uuid.UUID, email, subject, displayName string) (bool, error) {
				_, ok, err := e.store.LinkSAMLSubject(e.ctx, id, email, testIDP, subject, displayName)
				return ok, err
			},
			subjectOf:  func(u user.User) string { return u.SAMLSubject },
			providerOf: func(u user.User) string { return u.SAMLProvider },
			setOwn:     "saml_subject", setOther: "oidc_subject",
		},
	}
}

func TestLinkWritesAskTheSameRules(t *testing.T) {
	rows := []struct {
		name string
		// seed makes the account (as it is when the write runs) and returns its id.
		seed func(t *testing.T, e *samlEnv, w ssoLinkWrite, addr string) uuid.UUID
		// ask is the address the write is given: default, the one the account holds.
		ask  func(addr string) string
		want bool
	}{
		{"an active staff account", seedLinkableStaff, nil, true},
		{"an active user account", func(t *testing.T, e *samlEnv, w ssoLinkWrite, addr string) uuid.UUID {
			return e.localWithRole(t, addr, user.RoleUser).ID
		}, nil, true},
		{"the address asked for in other capitals", seedLinkableStaff, strings.ToUpper, true},
		{"an administrator", func(t *testing.T, e *samlEnv, w ssoLinkWrite, addr string) uuid.UUID {
			return e.localWithRole(t, addr, user.RoleAdmin).ID
		}, nil, false},
		{"a disabled account", func(t *testing.T, e *samlEnv, w ssoLinkWrite, addr string) uuid.UUID {
			u := e.localWithRole(t, addr, user.RoleStaff)
			require.NoError(t, e.svc.Disable(e.ctx, u.ID, nil))
			return u.ID
		}, nil, false},
		{"a deleted account", func(t *testing.T, e *samlEnv, w ssoLinkWrite, addr string) uuid.UUID {
			u := e.localWithRole(t, addr, user.RoleStaff)
			require.NoError(t, e.svc.SoftDelete(e.ctx, u.ID, nil))
			return u.ID
		}, nil, false},
		{"a service account", func(t *testing.T, e *samlEnv, w ssoLinkWrite, addr string) uuid.UUID {
			id := uuid.New()
			e.exec(t, `INSERT INTO users (id, email, display_name, role, service_account) VALUES ($1, $2, 'Service', 'staff', true)`, id, addr)
			return id
		}, nil, false},
		{"an account bound to the other provider", func(t *testing.T, e *samlEnv, w ssoLinkWrite, addr string) uuid.UUID {
			u := e.localWithRole(t, addr, user.RoleStaff)
			e.exec(t, `UPDATE users SET `+w.setOther+` = 'the-other-idps-subject', `+providerColumn(w.setOther)+` = $2 WHERE id = $1`, u.ID, testIDP)
			return u.ID
		}, nil, false},
		{"an account bound to another subject of this provider", func(t *testing.T, e *samlEnv, w ssoLinkWrite, addr string) uuid.UUID {
			u := e.localWithRole(t, addr, user.RoleStaff)
			e.exec(t, `UPDATE users SET `+w.setOwn+` = 'another-subject', `+providerColumn(w.setOwn)+` = $2 WHERE id = $1`, u.ID, testIDP)
			return u.ID
		}, nil, false},
		{"an account already bound to this very subject", func(t *testing.T, e *samlEnv, w ssoLinkWrite, addr string) uuid.UUID {
			u := e.localWithRole(t, addr, user.RoleStaff)
			e.exec(t, `UPDATE users SET `+w.setOwn+` = 'the-subject', `+providerColumn(w.setOwn)+` = $2 WHERE id = $1`, u.ID, testIDP)
			return u.ID
		}, nil, false},
		{"an account whose address changed since it was read", seedLinkableStaff, func(addr string) string {
			return "before-the-change-" + addr
		}, false},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			for _, w := range ssoLinkWrites() {
				t.Run(w.name, func(t *testing.T) {
					e := newSAMLEnv(t)
					addr := uniqueAddr("same-rules")
					id := row.seed(t, e, w, addr)
					before := e.row(t, id)
					ask := addr
					if row.ask != nil {
						ask = row.ask(addr)
					}

					applied, err := w.bind(e, id, ask, "the-subject", "Name From The IdP")
					require.NoError(t, err)
					require.Equal(t, row.want, applied)

					after := e.row(t, id)
					if !row.want {
						require.Equal(t, before, after, "a refused write changes nothing")
						return
					}
					require.Equal(t, "the-subject", w.subjectOf(after))
					require.Equal(t, testIDP, w.providerOf(after))
					require.Equal(t, "Name From The IdP", after.DisplayName)
					// The subject, its provider and the name, and nothing else.
					after.OIDCSubject, after.SAMLSubject = before.OIDCSubject, before.SAMLSubject
					after.OIDCProvider, after.SAMLProvider = before.OIDCProvider, before.SAMLProvider
					after.DisplayName, after.UpdatedAt = before.DisplayName, before.UpdatedAt
					require.Equal(t, before, after, "the write touched more than the subject and the name")
				})
			}
		})
	}
}

// providerColumn is the provider that goes with a subject column.
func providerColumn(subject string) string { return strings.Replace(subject, "subject", "provider", 1) }

func seedLinkableStaff(t *testing.T, e *samlEnv, _ ssoLinkWrite, addr string) uuid.UUID {
	t.Helper()
	return e.localWithRole(t, addr, user.RoleStaff).ID
}

// adoptOIDC is the one place the OIDC write is called, so its signature is
// written once in this file.
func adoptOIDC(e *samlEnv, id uuid.UUID, email, subject, displayName string) (bool, error) {
	applied, _, err := e.store.AdoptOIDCSubject(e.ctx, id, email, testIDP, subject, displayName)
	return applied, err
}
