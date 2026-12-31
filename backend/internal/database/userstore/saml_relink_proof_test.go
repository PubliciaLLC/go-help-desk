package userstore_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// An administrator who holds a help desk password is not relinked on the
// identity provider's word (DESIGN: SAML, step 2). The sign-in writes nothing
// and says who the account is, so the server can ask for the password. The
// one thing it records is the prompt.

// samlAdmin is a SAML-created account promoted to administrator. withPassword
// gives it a help desk password too (a SAML-only administrator has none).
func (e *samlEnv) samlAdmin(t *testing.T, label, subject string, withPassword bool) user.User {
	t.Helper()
	addr := uniqueAddr(label)
	e.localUser(t, uniqueAddr("other-admin")) // so the promotion is not the last-admin case
	first, err := e.signIn(subject, addr, "Old Name")
	require.NoError(t, err)
	require.NoError(t, e.svc.SetRole(e.ctx, first.ID, user.RoleAdmin, nil))
	if withPassword {
		e.exec(t, `UPDATE users SET password_hash = '$2a$04$abcdefghijklmnopqrstuuABCDEFGHIJKLMNOPQRSTUVWXYZ012' WHERE id = $1`, first.ID)
	}
	return e.row(t, first.ID)
}

func TestSAMLSignIn_AdminWithPasswordRelinkNeedsLocalProof(t *testing.T) {
	e := newSAMLEnv(t)
	admin := e.samlAdmin(t, "pw-admin", "pw-old", true)
	before := e.row(t, admin.ID)

	got, err := e.signIn("pw-new", admin.Email, "New Name")
	require.ErrorIs(t, err, user.ErrSAMLRelinkNeedsProof)
	require.Equal(t, admin.ID, got.ID, "the account is handed back so the caller knows whom to ask")
	require.Equal(t, "pw-old", got.SAMLSubject, "and the subject it holds now")

	after := e.row(t, admin.ID)
	require.Equal(t, before.SAMLSubject, after.SAMLSubject)
	require.Equal(t, before.DisplayName, after.DisplayName)
	require.True(t, before.UpdatedAt.Equal(after.UpdatedAt), "nothing was written")
	entries, err := e.audit.ListByEntity(e.ctx, "user", admin.ID, 50, 0)
	require.NoError(t, err)
	require.Nil(t, findAction(entries, "saml_relinked"))
	// The prompt itself is the one entry: someone at the identity provider
	// asserted this administrator's address (owner decision, Q1).
	prompted := findAction(entries, "saml_relink_prompted")
	require.NotNil(t, prompted)
	require.Nil(t, prompted.ActorID, "nobody is signed in")
	require.Empty(t, prompted.After)
	requireNoSecrets(t, prompted, "pw-old", "pw-new", admin.Email)
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM audit_log WHERE entity_id = $1 AND action = 'saml_relink_prompted'`, admin.ID))
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM users WHERE lower(email) = lower($1)`, admin.Email))
}

// Everyone else is relinked directly, as documented.
func TestSAMLSignIn_RelinkUnchangedForOthers(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, e *samlEnv) user.User
	}{
		{"administrator with no password", func(t *testing.T, e *samlEnv) user.User {
			return e.samlAdmin(t, "nopw", "o-old", false)
		}},
		{"staff with a password", func(t *testing.T, e *samlEnv) user.User {
			addr := uniqueAddr("staff-pw")
			first, err := e.signIn("o-old", addr, "Old Name")
			require.NoError(t, err)
			require.NoError(t, e.svc.SetRole(e.ctx, first.ID, user.RoleStaff, nil))
			e.exec(t, `UPDATE users SET password_hash = '$2a$04$abcdefghijklmnopqrstuuABCDEFGHIJKLMNOPQRSTUVWXYZ012' WHERE id = $1`, first.ID)
			return e.row(t, first.ID)
		}},
		{"user with a password and MFA", func(t *testing.T, e *samlEnv) user.User {
			addr := uniqueAddr("user-pw")
			first, err := e.signIn("o-old", addr, "Old Name")
			require.NoError(t, err)
			e.exec(t, `UPDATE users SET password_hash = '$2a$04$abcdefghijklmnopqrstuuABCDEFGHIJKLMNOPQRSTUVWXYZ012' WHERE id = $1`, first.ID)
			return e.row(t, first.ID)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newSAMLEnv(t)
			u := tc.setup(t, e)
			got, err := e.signIn("o-new", u.Email, "New Name")
			require.NoError(t, err)
			require.Equal(t, u.ID, got.ID)
			require.Equal(t, "o-new", e.row(t, u.ID).SAMLSubject)
		})
	}
}

// The proof is decided after the refusals that were always first: a disabled
// administrator and an off-list address do not get the prompt.
func TestSAMLSignIn_RelinkProofDecidedAfterDisabledAndDomain(t *testing.T) {
	t.Run("disabled", func(t *testing.T) {
		e := newSAMLEnv(t)
		admin := e.samlAdmin(t, "pw-dis", "d-old", true)
		e.exec(t, `UPDATE users SET disabled = TRUE WHERE id = $1`, admin.ID)
		_, err := e.signIn("d-new", admin.Email, "Name")
		require.ErrorIs(t, err, user.ErrUserDisabled)
		require.NotErrorIs(t, err, user.ErrSAMLRelinkNeedsProof)
	})
	t.Run("address off the list", func(t *testing.T) {
		e := newSAMLEnv(t)
		admin := e.samlAdmin(t, "pw-dom", "m-old", true)
		_, err := e.svc.UpsertSAMLUser(e.ctx, testIDP, "m-new", admin.Email, "Name", []string{"other.example"})
		require.ErrorIs(t, err, user.ErrDomainNotAllowed)
		require.NotErrorIs(t, err, user.ErrSAMLRelinkNeedsProof)
	})
}

// RelinkSAMLSubjectFrom is the guarded statement the confirmation writes with:
// the account must still hold the subject it held when the prompt was made.
func TestRelinkSAMLSubjectFrom(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(t *testing.T, e *samlEnv, id uuid.UUID)
		old    string
		want   bool
	}{
		{"live, enabled, subject matches", func(*testing.T, *samlEnv, uuid.UUID) {}, "from-old", true},
		{"the subject it holds is another", func(*testing.T, *samlEnv, uuid.UUID) {}, "from-other", false},
		{"deleted", func(t *testing.T, e *samlEnv, id uuid.UUID) {
			e.exec(t, `UPDATE users SET deleted_at = now() WHERE id = $1`, id)
		}, "from-old", false},
		{"disabled", func(t *testing.T, e *samlEnv, id uuid.UUID) {
			e.exec(t, `UPDATE users SET disabled = TRUE WHERE id = $1`, id)
		}, "from-old", false},
		{"binding cleared (a local account)", func(t *testing.T, e *samlEnv, id uuid.UUID) {
			e.exec(t, `UPDATE users SET saml_subject = '' WHERE id = $1`, id)
		}, "from-old", false},
		{"binding cleared, empty old subject asked", func(t *testing.T, e *samlEnv, id uuid.UUID) {
			e.exec(t, `UPDATE users SET saml_subject = '' WHERE id = $1`, id)
		}, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newSAMLEnv(t)
			first, err := e.signIn("from-old", uniqueAddr("from"), "Old Name")
			require.NoError(t, err)
			tc.mutate(t, e, first.ID)
			before := e.row(t, first.ID)

			got, ok, err := e.store.RelinkSAMLSubjectFrom(e.ctx, first.ID, testIDP, tc.old, "from-new", "New Name")
			require.NoError(t, err)
			require.Equal(t, tc.want, ok)
			after := e.row(t, first.ID)
			if tc.want {
				require.Equal(t, "from-new", got.SAMLSubject)
				require.Equal(t, "from-new", after.SAMLSubject)
				require.Equal(t, "New Name", after.DisplayName)
				return
			}
			require.Equal(t, before, after, "nothing is written")
		})
	}

	t.Run("a service account", func(t *testing.T) {
		e := newSAMLEnv(t)
		id := uuid.New()
		e.exec(t, `INSERT INTO users (id, email, display_name, role, service_account) VALUES ($1, $2, 'Service', 'staff', true)`, id, uniqueAddr("svc"))
		_, ok, err := e.store.RelinkSAMLSubjectFrom(e.ctx, id, testIDP, "", "from-new", "")
		require.NoError(t, err)
		require.False(t, ok)
	})
}

func TestConfirmSAMLRelink(t *testing.T) {
	now := time.Now()
	type fx struct {
		e     *samlEnv
		admin user.User
		p     user.PendingSAMLRelink
	}
	setup := func(t *testing.T) fx {
		e := newSAMLEnv(t)
		admin := e.samlAdmin(t, "confirm", "c-old", true)
		return fx{e, admin, user.PendingSAMLRelink{
			UserID: admin.ID, Provider: testIDP, OldSubject: "c-old", NewSubject: "c-new", DisplayName: "New Name", Until: now.Add(10 * time.Minute),
		}}
	}
	cases := []struct {
		name    string
		prepare func(t *testing.T, f *fx) (signedIn uuid.UUID, domains []string)
		want    error
		written bool
	}{
		{"success", func(t *testing.T, f *fx) (uuid.UUID, []string) { return f.admin.ID, nil }, nil, true},
		{"wrong account", func(t *testing.T, f *fx) (uuid.UUID, []string) { return uuid.New(), nil }, user.ErrSAMLRelinkWrongAccount, false},
		{"expired", func(t *testing.T, f *fx) (uuid.UUID, []string) {
			f.p.Until = now.Add(-time.Second)
			return f.admin.ID, nil
		}, user.ErrSAMLRelinkStale, false},
		{"old subject changed meanwhile", func(t *testing.T, f *fx) (uuid.UUID, []string) {
			f.e.exec(t, `UPDATE users SET saml_provider = 'https://idp.test', saml_subject = 'someone-else' WHERE id = $1`, f.admin.ID)
			return f.admin.ID, nil
		}, user.ErrSAMLRelinkStale, false},
		{"disabled meanwhile", func(t *testing.T, f *fx) (uuid.UUID, []string) {
			f.e.exec(t, `UPDATE users SET disabled = TRUE WHERE id = $1`, f.admin.ID)
			return f.admin.ID, nil
		}, user.ErrSAMLRelinkStale, false},
		{"deleted meanwhile", func(t *testing.T, f *fx) (uuid.UUID, []string) {
			f.e.exec(t, `UPDATE users SET deleted_at = now() WHERE id = $1`, f.admin.ID)
			return f.admin.ID, nil
		}, user.ErrSAMLRelinkStale, false},
		{"the new subject is held by another account now", func(t *testing.T, f *fx) (uuid.UUID, []string) {
			_, err := f.e.signIn("c-new", uniqueAddr("squatter"), "Squatter")
			require.NoError(t, err)
			return f.admin.ID, nil
		}, user.ErrSAMLRelinkStale, false},
		{"domain removed from the list meanwhile", func(t *testing.T, f *fx) (uuid.UUID, []string) {
			return f.admin.ID, []string{"other.example"}
		}, user.ErrDomainNotAllowed, false},
		{"demoted meanwhile", func(t *testing.T, f *fx) (uuid.UUID, []string) {
			f.e.exec(t, `UPDATE users SET role = 'staff' WHERE id = $1`, f.admin.ID)
			return f.admin.ID, nil
		}, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			signedIn, domains := tc.prepare(t, &f)
			before := f.e.row(t, f.admin.ID)

			got, err := f.e.svc.ConfirmSAMLRelink(f.e.ctx, f.p, signedIn, now, domains)
			if tc.want != nil {
				require.ErrorIs(t, err, tc.want)
			} else {
				require.NoError(t, err)
			}
			after := f.e.row(t, f.admin.ID)
			entries, lerr := f.e.audit.ListByEntity(f.e.ctx, "user", f.admin.ID, 50, 0)
			require.NoError(t, lerr)
			relinked := findAction(entries, "saml_relinked")

			if !tc.written {
				require.Equal(t, before, after, "nothing is written")
				require.Nil(t, relinked)
				return
			}
			require.Equal(t, "c-new", got.SAMLSubject)
			require.Equal(t, "c-new", after.SAMLSubject)
			require.Equal(t, "New Name", after.DisplayName)
			require.Equal(t, before.PasswordHash, after.PasswordHash)
			require.Equal(t, before.MFAEnabled, after.MFAEnabled)
			require.Equal(t, before.SessionEpoch, after.SessionEpoch, "no session ends")
			require.NotNil(t, relinked)
			require.Equal(t, map[string]any{"saml_subject_changed": true, "local_proof": true}, relinked.After)
			require.NotNil(t, relinked.ActorID)
			require.Equal(t, f.admin.ID, *relinked.ActorID)
			requireNoSecrets(t, relinked, "c-old", "c-new", f.admin.Email)
		})
	}
}
