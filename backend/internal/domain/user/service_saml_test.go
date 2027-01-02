package user_test

import (
	"context"
	"testing"
	"time"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/stretchr/testify/require"
)

// These tests pin the behaviour UpsertSAMLUser *must* have.
//
// PR #59 fixed six defects in the OIDC path and repeatedly cited the SAML path
// as the correct reference to copy — "the SAML path next door already did most
// of this correctly and is the shape these fixes follow". Nobody checked that
// claim. SAML had 3 test functions to OIDC's 32.
//
// It was half true. SAML genuinely is safer in one important way: it never
// adopts an administrator's account by email address, so the account-takeover
// defect that shipped in OIDC cannot happen here. A live non-administrator
// local account is linked (DESIGN step 5), tested against Postgres in
// internal/database/userstore/saml_link_local_test.go. But four of the defects #59 fixed in
// OIDC are present in SAML, unchanged, and were simply never looked for.
//
// Tests below that fail are defects, named in each case.

// TestUpsertSAMLUser_StoreFailureIsNotNotFound pins DEFECT A.
//
// UpsertSAMLUser opens with `if err == nil` and has no other error branch, so
// ANY failure from GetBySAMLSubject — a dropped connection, a timeout, a
// context cancellation — is indistinguishable from "no such row" and falls
// straight through to the create path.
//
// The consequence is worse than a failed login: a user whose account already
// exists gets a SECOND account created during a transient database blip, and
// the unique index on saml_subject then rejects it, so the login fails anyway
// after a write attempt. This is the same defect #59 fixed as OIDC defect 6.
func TestUpsertSAMLUser_StoreFailureIsNotNotFound(t *testing.T) {
	store := newFakeUserStore()
	store.errGetBySAML = errStoreDown
	svc := user.NewService(store, testCeiling)

	_, err := svc.UpsertSAMLUser(context.Background(), testIDP,
		"saml-subject-1", "person@example.com", "A Person", nil)

	require.Error(t, err, "a store failure must not be treated as a missing row")
	require.ErrorIs(t, err, errStoreDown, "the underlying store error must propagate")
	require.Equal(t, 0, store.creates, "a store failure must never create an account")
	require.Equal(t, 0, store.updates, "a store failure must never mutate an account")
}

// TestUpsertSAMLUser_RejectsEmptySubject pins DEFECT B.
//
// The unique index on saml_subject is partial, excluding the empty string,
// because the empty string is the "not federated" sentinel every local account
// carries. A lookup for the empty subject therefore never matches.
//
// So an assertion with an empty NameID misses on lookup, falls to the create
// path, and stores yet another account whose saml_subject is empty — every
// time. Repeated logins mint unlimited orphan accounts rather than failing.
// OIDC returns ErrSubjectRequired for exactly this; SAML has no such guard.
func TestUpsertSAMLUser_RejectsEmptySubject(t *testing.T) {
	for _, subject := range []string{"", "   "} {
		store := newFakeUserStore()
		svc := user.NewService(store, testCeiling)

		_, err := svc.UpsertSAMLUser(context.Background(), testIDP,
			subject, "nameless@example.com", "No Subject", nil)

		require.Error(t, err, "an assertion with no NameID must be refused, got subject %q", subject)
		require.ErrorIs(t, err, user.ErrSubjectRequired)
		require.Equal(t, 0, store.creates, "no account may be created without a subject")
	}
}

// TestUpsertSAMLUser_DoesNotBlankStoredEmail pins DEFECT C.
//
// The profile sync assigns u.Email unconditionally. An IdP that stops releasing
// the email attribute — a changed attribute-release policy, a claims-mapping
// mistake — therefore blanks the stored address on the user's next login.
//
// The damage compounds: the email column is unique, so the SECOND user this
// happens to collides on the empty string and cannot log in at all. #59 fixed
// this in OIDC by syncing only when non-empty.
func TestUpsertSAMLUser_DoesNotBlankStoredEmail(t *testing.T) {
	existing := seedUser("keep-me@example.com", "Keep Me", user.RoleUser)
	existing.SAMLProvider, existing.SAMLSubject = testIDP, "saml-keep-email"

	store := newFakeUserStore()
	store.seed(existing)
	svc := user.NewService(store, testCeiling)

	got, err := svc.UpsertSAMLUser(context.Background(), testIDP,
		"saml-keep-email", "", "Keep Me", nil)
	require.NoError(t, err)

	require.Equal(t, "keep-me@example.com", got.Email,
		"an absent email attribute must leave the stored address alone")
}

// TestUpsertSAMLUser_DoesNotBlankStoredDisplayName pins DEFECT D.
//
// Same shape as DEFECT C for the display name, which is likewise assigned
// unconditionally. The handler's fallback chain makes this hard to reach from
// a real IdP, but the service must not depend on its caller for the invariant:
// UpsertSAMLUser is exported and Validate() rejects an empty display name, so
// this turns a login into a 500.
func TestUpsertSAMLUser_DoesNotBlankStoredDisplayName(t *testing.T) {
	existing := seedUser("keepname@example.com", "Real Name", user.RoleUser)
	existing.SAMLProvider, existing.SAMLSubject = testIDP, "saml-keep-name"

	store := newFakeUserStore()
	store.seed(existing)
	svc := user.NewService(store, testCeiling)

	got, err := svc.UpsertSAMLUser(context.Background(), testIDP,
		"saml-keep-name", "keepname@example.com", "", nil)
	require.NoError(t, err)

	require.Equal(t, "Real Name", got.DisplayName,
		"an absent display-name attribute must leave the stored name alone")
}

// ── Behaviour that is already correct, pinned so it stays that way ───────────

// TestUpsertSAMLUser_NewUserGetsRoleUser is the property #59 held SAML up as
// the reference for. It passes today; it exists so that it cannot regress the
// way the OIDC path did.
func TestUpsertSAMLUser_NewUserGetsRoleUser(t *testing.T) {
	store := newFakeUserStore()
	svc := user.NewService(store, testCeiling)

	got, err := svc.UpsertSAMLUser(context.Background(), testIDP,
		"saml-new", "new@example.com", "New Person", nil)
	require.NoError(t, err)

	require.Equal(t, user.RoleUser, got.Role,
		"a federated login must never mint an agent-level account")
}

// TestUpsertSAMLUser_NeverAdoptsAnAccountByEmail is the defect SAML does NOT
// have, and the reason #59 was right to treat it as the safer path. An unknown
// subject must not attach itself to an administrator's account that happens to
// share the address. (A live non-administrator local account is linked, see
// saml_link_local_test.go in userstore.)
func TestUpsertSAMLUser_NeverAdoptsAnAccountByEmail(t *testing.T) {
	admin := seedUser("admin@example.com", "The Admin", user.RoleAdmin)

	store := newFakeUserStore()
	store.seed(admin)
	svc := user.NewService(store, testCeiling)

	got, err := svc.UpsertSAMLUser(context.Background(), testIDP,
		"attacker-subject", "admin@example.com", "Not The Admin", nil)

	// Either outcome is acceptable — refusing outright, or creating a separate
	// unprivileged account. What must never happen is the attacker's subject
	// landing on the admin record.
	if err == nil {
		require.NotEqual(t, admin.ID, got.ID,
			"an unknown subject must not bind itself to the admin account")
		require.Equal(t, user.RoleUser, got.Role)
	}
	require.Empty(t, store.byID[admin.ID].SAMLSubject,
		"the admin account must not have acquired a SAML subject")
}

// TestUpsertSAMLUser_DomainCheckIsCaseInsensitive guards a bypass that the
// OIDC path cannot have, because its handler lowercases the address before
// calling. UpsertSAMLUser receives whatever the ACS handler extracted and runs
// the domain check on it directly, so a mixed-case domain must still match.
func TestUpsertSAMLUser_DomainCheckIsCaseInsensitive(t *testing.T) {
	store := newFakeUserStore()
	svc := user.NewService(store, testCeiling)

	_, err := svc.UpsertSAMLUser(context.Background(), testIDP,
		"saml-mixed-case", "Person@Example.COM", "Mixed Case", []string{"example.com"})

	require.NoError(t, err,
		"an allowed domain must match regardless of the case the IdP sends")
}

// TestUpsertSAMLUser_ExistingUserKeepsStoredEmailWhenIdPSendsQuotedAddress
// pins the behaviour for #389: when an IdP starts sending a quoted email
// address, an existing user is not locked out and keeps their stored address.
func TestUpsertSAMLUser_ExistingUserKeepsStoredEmailWhenIdPSendsQuotedAddress(t *testing.T) {
	for _, idpEmail := range []string{`"a b"@example.com`, `" a"@example.com`} {
		existing := seedUser("real@example.com", "Real Name", user.RoleUser)
		existing.SAMLProvider, existing.SAMLSubject = testIDP, "saml-existing"

		store := newFakeUserStore()
		store.seed(existing)
		svc := user.NewService(store, testCeiling)

		got, err := svc.UpsertSAMLUser(context.Background(), testIDP,
			"saml-existing", idpEmail, "New Name", nil)
		require.NoError(t, err,
			"an existing user must not be locked out when IdP sends %q", idpEmail)
		require.Equal(t, "real@example.com", got.Email,
			"stored email must be preserved when IdP sends %q", idpEmail)
		require.Equal(t, "New Name", got.DisplayName,
			"other attributes must still be synced")
		require.Equal(t, existing.ID, got.ID, "must be the same account")
	}
}

// The sync stores what ValidateEmail returns, not the input: a bracketed or
// needlessly quoted address is stored bare (#389).
func TestUpsertSAMLUser_ExistingUserSyncStoresTheBareAddress(t *testing.T) {
	for in, want := range map[string]string{
		`<new@test.local>`:  "new@test.local",
		`"john"@test.local`: "john@test.local",
	} {
		existing := seedUser("real@example.com", "Real Name", user.RoleUser)
		existing.SAMLProvider, existing.SAMLSubject = testIDP, "saml-existing"

		store := newFakeUserStore()
		store.seed(existing)
		svc := user.NewService(store, testCeiling)

		got, err := svc.UpsertSAMLUser(context.Background(), testIDP, "saml-existing", in, "Real Name", nil)
		require.NoError(t, err)
		require.Equal(t, want, got.Email, "IdP sent %q", in)
	}
}

// A new address revokes an unchanged temporary password (#876), which moves the
// account's epoch: the sign-in that brought the address must return the account
// as it now is, or the session it starts is already dead.
func TestUpsertSAMLUser_ANewAddressReturnsTheAccountAsItNowIs(t *testing.T) {
	existing := seedUser("old@example.com", "Person", user.RoleUser)
	existing.SAMLProvider, existing.SAMLSubject = testIDP, "saml-moved"
	expires := time.Now().Add(time.Hour)
	existing.PasswordHash, existing.MustChangePassword, existing.TemporaryPasswordExpiresAt = "hash", true, &expires

	store := newFakeUserStore()
	store.seed(existing)
	svc := user.NewService(store, testCeiling)

	got, err := svc.UpsertSAMLUser(context.Background(), testIDP, "saml-moved", "new@example.com", "Person", nil)
	require.NoError(t, err)
	require.Equal(t, store.byID[existing.ID].SessionEpoch, got.SessionEpoch)
	require.NotEqual(t, existing.SessionEpoch, got.SessionEpoch)
	require.Empty(t, got.PasswordHash)
	require.False(t, got.MustChangePassword)
}
