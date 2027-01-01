package userstore_test

import (
	"strings"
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
	return e.svc.UpsertOIDCUser(e.ctx, testIDP, subject, email, name, nil)
}

func TestOIDCSignIn_FirstSignInLinksALocalAccount(t *testing.T) {
	cases := []struct {
		name   string
		sentAs func(addr string) string
	}{
		{"an account stored in lower case", func(a string) string { return a }},
		// Was "a legacy mixed-case stored row" (the schema refuses one since
		// migration 000090): the provider's capitals are the other spelling now.
		{"an address sent in other capitals", strings.ToUpper},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newSAMLEnv(t)
			addr := uniqueAddr("oidc-link")
			local := e.localWithRole(t, addr, user.RoleStaff)
			ep := e.epoch(t, local.ID)
			subject := "oidc-subject-" + uuid.NewString()

			got, err := e.signInOIDC(subject, tc.sentAs(addr), "Name From The IdP")
			require.NoError(t, err)
			require.Equal(t, local.ID, got.ID, "the same account, not a twin of it")

			row := e.row(t, local.ID)
			require.Equal(t, subject, row.OIDCSubject)
			require.Equal(t, local.Email, row.Email, "the stored address stays")
			require.Equal(t, local.PasswordHash, row.PasswordHash)
			require.Equal(t, ep, e.epoch(t, local.ID), "linking ends no session")
			require.Equal(t, 1, e.count(t, `SELECT count(*) FROM users WHERE email = $1`, addr))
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

// The address the provider sends differs from the stored one only in case: not
// a change, and not a collision with the row's own address. Every address is
// lower case now (migration 000090), so there is no other spelling to keep.
func TestOIDCSignIn_KnownSubjectAddressInOtherCapitalsIsNoChange(t *testing.T) {
	e := newSAMLEnv(t)
	id := uuid.New()
	stored := "case-" + uuid.NewString()[:8] + "@example.com"
	e.exec(t, `INSERT INTO users (id, email, display_name, role, oidc_provider, oidc_subject) VALUES ($1, $2, 'Case', 'user', $3, 'known-oidc')`, id, stored, testIDP)

	_, err := e.signInOIDC("known-oidc", strings.ToUpper(stored), "Case Renamed")
	require.NoError(t, err)

	row := e.row(t, id)
	require.Equal(t, stored, row.Email)
	require.Equal(t, "Case Renamed", row.DisplayName)
}

// A known subject whose provider now sends another account's address in other
// capitals is email_taken and nothing is written (the Fable N1 finding).
func TestOIDCSignIn_KnownSubjectOntoAnotherAccountsAddressInOtherCapitals(t *testing.T) {
	e := newCommittedSAMLEnv(t) // a unique violation aborts a rolled-back transaction
	mover := e.localWithRole(t, uniqueAddr("oidc-mover"), user.RoleUser)
	e.exec(t, `UPDATE users SET oidc_provider = 'https://idp.test', oidc_subject = 'known-mover' WHERE id = $1`, mover.ID)
	held := uniqueAddr("oidc-held")
	e.localWithRole(t, held, user.RoleAdmin)

	_, err := e.signInOIDC("known-mover", strings.ToUpper(held), "Mover")
	require.ErrorIs(t, err, user.ErrEmailTaken)
	require.Equal(t, mover.Email, e.row(t, mover.ID).Email, "nothing was written")
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM users WHERE email = $1`, held))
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
			e.exec(t, `UPDATE users SET saml_provider = 'https://idp.test', saml_subject = 'saml-x' WHERE id = $1`, u.ID)
			return u.ID
		}, user.ErrAccountLinkRefused},
		{"staff bound to another OIDC identity", func(t *testing.T, e *samlEnv, addr string) uuid.UUID {
			u := e.localWithRole(t, addr, user.RoleStaff)
			e.exec(t, `UPDATE users SET oidc_provider = 'https://idp.test', oidc_subject = 'oidc-x' WHERE id = $1`, u.ID)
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

			_, err = e.svc.UpsertOIDCUser(e.ctx, testIDP, "oidc-kd-1", tc.sent(addr), "Renamed", tc.domains)
			if tc.want != nil {
				require.ErrorIs(t, err, tc.want)
				require.Equal(t, before, e.row(t, first.ID), "a refusal writes nothing")
				return
			}
			require.NoError(t, err)
		})
	}
}

// A person whose OIDC account was deleted signs in again as a new person, as
// with SAML (DESIGN: SSO, a deleted account): the old row's address and subject
// are retired in the same transaction that creates the new account, and the old
// row keeps its id and what points at it. The subject may be the old one or a
// new one, the address the old one or a new one: a subject is unique across
// every row, deleted ones included, so the old row has to give it up too.
func TestOIDCSignIn_ADeletedOIDCAccountIsRecreated(t *testing.T) {
	cases := []struct {
		name    string
		address func(old string) string
		subject func(old string) string
	}{
		{"the same address and subject", func(old string) string { return old }, func(old string) string { return old }},
		{"the same address, a new subject", func(old string) string { return old }, func(string) string { return "oidc-sub-" + uuid.NewString() }},
		{"a new address, the same subject", func(string) string { return uniqueAddr("oidc-new-address") }, func(old string) string { return old }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newSAMLEnv(t)
			addr := uniqueAddr("oidc-gone-back")
			sub := "oidc-sub-" + uuid.NewString()
			first, err := e.signInOIDC(sub, addr, "Oidc Person")
			require.NoError(t, err)
			ticketID := e.seedTicket(t, first.ID)
			require.NoError(t, e.svc.SoftDelete(e.ctx, first.ID, nil))

			newAddr, newSub := tc.address(addr), tc.subject(sub)
			got, err := e.signInOIDC(newSub, newAddr, "Back Again")
			require.NoError(t, err)
			require.NotEqual(t, first.ID, got.ID, "a fresh row")
			require.Equal(t, newAddr, got.Email)
			fresh := e.row(t, got.ID)
			require.Nil(t, fresh.DeletedAt)
			require.Equal(t, user.RoleUser, fresh.Role)
			require.Equal(t, newSub, fresh.OIDCSubject)

			gone := e.row(t, first.ID)
			require.NotNil(t, gone.DeletedAt)
			require.Equal(t, "deleted-"+first.ID.String()+"@invalid", gone.Email)
			require.Empty(t, gone.OIDCSubject)
			require.Equal(t, "Oidc Person", gone.DisplayName, "the old row keeps its name")
			require.Equal(t, 1, e.count(t, `SELECT count(*) FROM tickets WHERE id = $1 AND reporter_user_id = $2`, ticketID, first.ID),
				"the old tickets stay with the deleted row")

			// The next sign-in is a known subject.
			again, err := e.signInOIDC(newSub, newAddr, "Back Again")
			require.NoError(t, err)
			require.Equal(t, got.ID, again.ID)
		})
	}
}

// What SAML audits for the same event: the old row gives up its address
// (email_released), the new one says which row it replaced, ids only.
func TestOIDCSignIn_RecreateIsAudited(t *testing.T) {
	e := newSAMLEnv(t)
	addr := uniqueAddr("oidc-audited")
	first, err := e.signInOIDC("oidc-audit-1", addr, "Audited")
	require.NoError(t, err)
	require.NoError(t, e.svc.SoftDelete(e.ctx, first.ID, nil))
	again, err := e.signInOIDC("oidc-audit-2", addr, "Audited")
	require.NoError(t, err)

	oldEntries, err := e.audit.ListByEntity(e.ctx, "user", first.ID, 50, 0)
	require.NoError(t, err)
	released := findAction(oldEntries, "email_released")
	require.NotNil(t, released)
	require.Equal(t, again.ID.String(), released.After["replaced_by_user_id"])
	require.Equal(t, again.ID, *released.ActorID, "the person signing in")
	requireNoSecrets(t, released, "oidc-audit-1", "oidc-audit-2", addr)

	newEntries, err := e.audit.ListByEntity(e.ctx, "user", again.ID, 50, 0)
	require.NoError(t, err)
	replaced := findAction(newEntries, "replaced_deleted_user")
	require.NotNil(t, replaced)
	require.Equal(t, first.ID.String(), replaced.After["previous_user_id"])
	requireNoSecrets(t, replaced, "oidc-audit-1", "oidc-audit-2", addr)
}

// A returning person whose new address belongs to a live local account: the
// sign-in adopts that account, and the deleted row that still holds their
// subject (a subject is unique across every row, deleted ones included) is
// retired in the same transaction, as the create path does. Without that the
// unique index refused every sign-in as account_link_refused.
func TestOIDCSignIn_AdoptingRetiresADeletedHoldersSubject(t *testing.T) {
	e := newSAMLEnv(t)
	oldAddr := uniqueAddr("oidc-adopt-old")
	newAddr := uniqueAddr("oidc-adopt-new")
	sub := "oidc-adopt-" + uuid.NewString()
	first, err := e.signInOIDC(sub, oldAddr, "Oidc Person")
	require.NoError(t, err)
	ticketID := e.seedTicket(t, first.ID)
	require.NoError(t, e.svc.SoftDelete(e.ctx, first.ID, nil))
	local := e.localWithRole(t, newAddr, user.RoleStaff)

	got, err := e.signInOIDC(sub, newAddr, "Back Again")
	require.NoError(t, err)
	require.Equal(t, local.ID, got.ID, "the live local account is adopted")
	require.Equal(t, sub, e.row(t, local.ID).OIDCSubject)

	gone := e.row(t, first.ID)
	require.NotNil(t, gone.DeletedAt)
	require.Empty(t, gone.OIDCSubject, "the deleted row gives up the subject")
	require.Equal(t, "deleted-"+first.ID.String()+"@invalid", gone.Email)
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM tickets WHERE id = $1 AND reporter_user_id = $2`, ticketID, first.ID),
		"the old tickets stay with the deleted row")

	// Audited as the create path audits it: both rows, ids only, and the link.
	oldEntries, err := e.audit.ListByEntity(e.ctx, "user", first.ID, 50, 0)
	require.NoError(t, err)
	released := findAction(oldEntries, "email_released")
	require.NotNil(t, released)
	require.Equal(t, local.ID.String(), released.After["replaced_by_user_id"])
	require.Equal(t, local.ID, *released.ActorID, "the person signing in")
	requireNoSecrets(t, released, sub, oldAddr, newAddr)
	newEntries, err := e.audit.ListByEntity(e.ctx, "user", local.ID, 50, 0)
	require.NoError(t, err)
	replaced := findAction(newEntries, "replaced_deleted_user")
	require.NotNil(t, replaced)
	require.Equal(t, first.ID.String(), replaced.After["previous_user_id"])
	require.NotNil(t, findAction(newEntries, "oidc_linked"))

	again, err := e.signInOIDC(sub, newAddr, "Back Again")
	require.NoError(t, err)
	require.Equal(t, local.ID, again.ID, "the next sign-in is a known subject")
}

// A LIVE account that holds the subject is still a refusal, and the refusal
// writes nothing: the account that would have been adopted is left as it was.
func TestOIDCSignIn_AdoptingRefusesALiveHoldersSubject(t *testing.T) {
	e := newCommittedSAMLEnv(t)
	sub := "oidc-live-holder-" + uuid.NewString()
	holder := e.localWithRole(t, uniqueAddr("oidc-live-holder"), user.RoleStaff)
	e.exec(t, `UPDATE users SET oidc_provider = 'https://idp.test', oidc_subject = $1 WHERE id = $2`, sub, holder.ID)
	local := e.localWithRole(t, uniqueAddr("oidc-live-target"), user.RoleStaff)
	before := e.row(t, local.ID)

	applied, released, err := e.store.AdoptOIDCSubject(e.ctx, local.ID, local.Email, testIDP, sub, "Name")
	require.ErrorIs(t, err, user.ErrAccountLinkRefused)
	require.False(t, applied)
	require.Empty(t, released)
	require.Equal(t, before, e.row(t, local.ID))
	require.Equal(t, sub, e.row(t, holder.ID).OIDCSubject)
}

// What is not an OIDC-created person keeps its address: a deleted local account
// and a deleted SAML-created one (SAML's to recreate, not OIDC's).
func TestOIDCSignIn_OtherDeletedAccountsKeepTheirAddress(t *testing.T) {
	for _, kind := range []string{"local", "saml"} {
		t.Run(kind, func(t *testing.T) {
			e := newCommittedSAMLEnv(t)
			addr := uniqueAddr("oidc-keeps")
			old := e.seedDeleted(t, kind, addr)
			before := e.row(t, old.ID)

			_, err := e.signInOIDC("oidc-keeps-"+uuid.NewString(), addr, "Someone")
			require.ErrorIs(t, err, user.ErrEmailTaken)
			require.Equal(t, before, e.row(t, old.ID), "a refusal writes nothing")
		})
	}
}

// Two first sign-ins of a returning person at the same moment: one new account,
// one retired row, and no error for either.
func TestOIDCSignIn_ConcurrentSignInsAfterDeleteMakeOneAccount(t *testing.T) {
	e := newCommittedSAMLEnv(t)
	addr := uniqueAddr("oidc-race-deleted")
	sub := "oidc-race-" + uuid.NewString()
	old, err := e.signInOIDC(sub, addr, "Gone")
	require.NoError(t, err)
	require.NoError(t, e.svc.SoftDelete(e.ctx, old.ID, nil))

	ids, errs := e.concurrently(16, func(int) (user.User, error) {
		return e.signInOIDC(sub, addr, "Back")
	})
	for _, err := range errs {
		require.NoError(t, err)
	}
	require.Len(t, uniq(ids), 1)
	require.NotContains(t, ids, old.ID)
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM users WHERE email = $1 AND deleted_at IS NULL`, addr))
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM users WHERE email = $1`, "deleted-"+old.ID.String()+"@invalid"))
}

// seedTicket puts a ticket on an account, to find it still there.
func (e *samlEnv) seedTicket(t *testing.T, reporter uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.New()
	e.exec(t, `INSERT INTO categories (id, name) VALUES (gen_random_uuid(), 'History') ON CONFLICT DO NOTHING`)
	e.exec(t, `INSERT INTO tickets (id, tracking_number, subject, description_format, source_channel, category_id, status_id, reporter_user_id)
		SELECT $1::uuid, 'T-'||substr($1::uuid::text, 1, 8), 'Printer', 'plain', 'web', (SELECT id FROM categories LIMIT 1), (SELECT id FROM statuses LIMIT 1), $2`,
		id, reporter)
	return id
}
