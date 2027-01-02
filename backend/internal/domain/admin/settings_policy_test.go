package admin_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// keyConstants reads the package's own Key* string constants (value -> name),
// the same way for every test below: a table kept by hand fails by omission, so
// the tests read what the package declares instead of restating it.
func keyConstants(t *testing.T) map[string]string {
	t.Helper()
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", nil, 0)
	require.NoError(t, err)
	declared := map[string]string{}
	for _, pkg := range pkgs {
		for fname, file := range pkg.Files {
			if strings.HasSuffix(fname, "_test.go") {
				continue
			}
			ast.Inspect(file, func(n ast.Node) bool {
				vs, ok := n.(*ast.ValueSpec)
				if !ok || len(vs.Names) != 1 || len(vs.Values) != 1 || !strings.HasPrefix(vs.Names[0].Name, "Key") {
					return true
				}
				lit, ok := vs.Values[0].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				v, err := strconv.Unquote(lit.Value)
				require.NoError(t, err)
				declared[v] = vs.Names[0].Name
				return true
			})
		}
	}
	require.Greater(t, len(declared), 60, "the scan found %d Key constants; it is looking in the wrong place", len(declared))
	return declared
}

// Every setting is a row in settingPolicy, so a new setting cannot be added
// without deciding who may write it and what the dump shows (C-04, DE-9).
func TestSettingPolicy_EveryKeyConstantIsARow(t *testing.T) {
	for v, name := range keyConstants(t) {
		p, ok := admin.Policy(v)
		require.True(t, ok, "%s (%q) is a setting key with no row in settingPolicy: add one line there", name, v)
		require.Contains(t, []admin.Writer{admin.WriterSession, admin.WriterStepUp, admin.WriterServer, admin.WriterRoute}, p.Writer, "%s has no writer", name)
		require.Contains(t, []admin.Dump{admin.DumpShown, admin.DumpFlag, admin.DumpHidden}, p.Dump, "%s has no dump rule", name)
	}
	for _, k := range admin.KnownKeys() {
		_, ok := keyConstants(t)[k]
		require.True(t, ok, "settingPolicy has a row for %q, which no Key constant declares", k)
	}
}

// A key whose name says secret must not be shown by accident. The ones that are
// shown by decision are named here with the reason.
func TestSettingPolicy_SecretLookingKeysAreFlaggedOrExempt(t *testing.T) {
	exempt := map[string]string{
		admin.KeySAMLCertPEM:             "a certificate is public",
		admin.KeyAPIKeyMaxLifetimeYears:  "a setting about credentials, not a credential",
		admin.KeyStaffCanCreateAPIKeys:   "a setting about credentials, not a credential",
		admin.KeyPasskeyRequiredRoles:    "a setting about credentials, not a credential",
		admin.KeyPasswordRehashGraceDays: "a setting about credentials, not a credential",
	}
	stems := []string{"key", "secret", "token", "pass", "pem"}
	for _, k := range admin.KnownKeys() {
		if !slices.ContainsFunc(stems, func(s string) bool { return strings.Contains(k, s) }) {
			continue
		}
		p, _ := admin.Policy(k)
		if reason, ok := exempt[k]; ok {
			require.NotEmpty(t, reason)
			require.Equal(t, admin.DumpShown, p.Dump, "%s is exempt but not shown: drop it from the exemptions", k)
			continue
		}
		require.NotEqual(t, admin.DumpShown, p.Dump,
			"%s looks like a secret and the dump would show it: make it DumpFlag or DumpHidden, or exempt it here with a reason", k)
	}
	for k := range exempt {
		require.True(t, admin.IsKnownKey(k), "%s is exempt but is not a setting", k)
	}
}

// Whatever decides who may sign in, and how, needs a fresh proof to change.
func TestSettingPolicy_AuthKeysAreStepUp(t *testing.T) {
	prefixes := []string{"KeySAML", "KeyOIDC", "KeyMFA", "KeyPasskey", "KeySelfSignup", "KeyOpenRegistration", "KeyAllowedEmailDomains"}
	found := 0
	for v, name := range keyConstants(t) {
		if !slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(name, p) }) {
			continue
		}
		found++
		p, ok := admin.Policy(v)
		require.True(t, ok, name)
		if v == admin.KeySAMLSignedRequired {
			// Its own route asks for the proof (PUT /admin/saml).
			require.Equal(t, admin.WriterRoute, p.Writer)
			continue
		}
		require.Equal(t, admin.WriterStepUp, p.Writer, "%s (%q) controls authentication but is not a step-up key", name, v)
	}
	require.Greater(t, found, 10, "expected to find the auth settings; the scan found %d", found)
}

// The three lists that are decisions, not derivations, pinned by name: a key
// moving between them is a security decision and this is where it shows.
func TestSettingPolicy_TheDecisions(t *testing.T) {
	stepUp := []string{
		admin.KeySAMLEnabled, admin.KeySAMLMetadataURL, admin.KeySAMLMetadataXML, admin.KeySAMLCertPEM, admin.KeySAMLKeyPEM,
		admin.KeyOIDCEnabled, admin.KeyOIDCIssuerURL, admin.KeyOIDCClientID, admin.KeyOIDCClientSecret, admin.KeyOIDCRedirectURL,
		admin.KeyMFAEnabled, admin.KeyMFAEnforcedRoles, admin.KeyPasskeyRequiredRoles,
		admin.KeyAllowedEmailDomains, admin.KeySelfSignupEnabled, admin.KeyOpenRegistrationEnabled,
		admin.KeyStaffCanCreateAPIKeys, admin.KeyAPIKeyMaxLifetimeYears, admin.KeyPasswordRehashGraceDays,
		admin.KeyAttachmentScanAddress, admin.KeyAuditRetentionDays,
		// What the instance will accept and keep: a stale session that cannot
		// move the scanner's address must not be able to switch scanning off
		// or allow executables either (review ruling, WP-E).
		admin.KeyAttachmentScanPolicy, admin.KeyAttachmentInfectedHandling,
		admin.KeyAttachmentMismatchHandling, admin.KeyAttachmentAllowedTypes,
		// MCP connections: switching them on lets people hand a credential
		// for their account to a program, and the redirect list decides where
		// an app is sent back to.
		admin.KeyMCPConnectionsEnabled, admin.KeyMCPConnectionRedirectHosts,
		// Exempts an address from the sign-in turns.
		admin.KeyTrustedNetworks,
		// Which authentication-context classes a SAML sign-in may say MFA
		// with (#538): it decides who may add or replace a factor.
		admin.KeySAMLMFAProfile, admin.KeySAMLSignRequests, admin.KeySAMLAuthTimeAttribute,
		// The same for OIDC's amr and acr values (stage 4).
		admin.KeyOIDCMFAProfile,
	}
	slices.Sort(stepUp)
	require.Equal(t, stepUp, admin.StepUpKeys())

	// The server writes three; the outgoing-mail route writes the six SMTP rows
	// and the switch (WriterRoute), and PATCH refuses all ten.
	server := []string{
		admin.KeyPasswordRehashStartedAt, admin.KeyUpdateCheckResult, admin.KeySiteLogoURL,
		admin.KeySMTPHost, admin.KeySMTPPort, admin.KeySMTPUser, admin.KeySMTPFrom, admin.KeySMTPSecurity,
		admin.KeySMTPPassword, admin.KeySMTPEnabled,
		admin.KeySAMLSignedRequired, // PUT /admin/saml
	}
	slices.Sort(server)
	require.Equal(t, server, admin.ServerKeptKeys())

	secrets := []string{
		admin.KeyOIDCClientSecret, admin.KeySAMLKeyPEM, admin.KeySMTPPassword,
		admin.KeyAttachmentReputationVirusTotalKey,
		admin.KeyAttachmentReputationMetaDefenderKey, admin.KeyAttachmentReputationPolySwarmKey,
	}
	slices.Sort(secrets)
	require.Equal(t, secrets, admin.SecretKeys())

	// The remainder is session. A count, so a key that moves is noticed even if
	// a list above was edited to match: 32 step-up + 3 server + 46 session. A
	// branch that adds a session row (mcp_enabled, the ticket_cc_* keys) bumps
	// this number in the same commit; a step-up row goes in the list above.
	sessionKeys := 0
	for _, k := range admin.KnownKeys() {
		if p, _ := admin.Policy(k); p.Writer == admin.WriterSession {
			sessionKeys++
		}
	}
	require.Equal(t, 46, sessionKeys)

	// The four reputation keys retired inside the 1.3.0 beta never shipped, so
	// they are not settings at all: no key, no policy row, no secret.
	for _, k := range []string{
		"attachment_vt_lookup", "attachment_vt_api_key",
		"attachment_reputation_provider", "attachment_reputation_api_key",
	} {
		require.False(t, admin.IsKnownKey(k), k)
		_, ok := admin.Policy(k)
		require.False(t, ok, k)
		require.NotContains(t, admin.KnownKeys(), k)
		require.NotContains(t, admin.SecretKeys(), k)
	}

	// The guest switches and ticket_scope_enforced stay session by ruling: the
	// upload-safety keys above are step-up, these are not. The CC switches and
	// limits (1.3.0) are session writes for the same reason as the guest ones.
	for _, k := range []string{
		admin.KeyAttachmentMaxMB, admin.KeyTicketScopeEnforced,
		admin.KeyGuestSubmissionEnabled, admin.KeyGuestAttachmentsEnabled,
		admin.KeyGuestCCEnabled, admin.KeyTicketCCEnabled, admin.KeyTicketCCMaxPerTicket,
		admin.KeyTicketCCAddsPerHour, admin.KeyTicketCCNewPerAddressPerDay, admin.KeyTicketCCGuestAddsPerDay,
		admin.KeyTicketCCAttachmentsEnabled,
	} {
		p, _ := admin.Policy(k)
		require.Equal(t, admin.WriterSession, p.Writer, k)
	}

	// What the server or a route writes is never shown; nothing else is hidden.
	// The one exception is named: the route's password is shown as a flag.
	flagged := []string{admin.KeySMTPPassword}
	for _, k := range admin.KnownKeys() {
		p, _ := admin.Policy(k)
		kept := p.Writer == admin.WriterServer || p.Writer == admin.WriterRoute
		if slices.Contains(flagged, k) {
			require.Equal(t, admin.DumpFlag, p.Dump, k)
			continue
		}
		require.Equal(t, kept, p.Dump == admin.DumpHidden, k)
	}

	// The nine keys a key could change before 1.3.0 are session writes now,
	// and so is everything else that is not on the lists above.
	for _, k := range []string{
		admin.KeySiteName, admin.KeyTicketPrefix, admin.KeySLAEnabled, admin.KeySLAAlertsEnabled,
		admin.KeyReopenWindowDays, admin.KeyReopenTargetStatusName, admin.KeyStaffEmailAssignedOverride,
		admin.KeyPostUpgrade130Seen, admin.KeyMCPEnabled,
	} {
		p, ok := admin.Policy(k)
		require.True(t, ok, k)
		require.Equal(t, admin.WriterSession, p.Writer, k)
		require.Equal(t, admin.DumpShown, p.Dump, k)
	}

	_, ok := admin.Policy("no_such_setting")
	require.False(t, ok)
}

// KnownKeys is the set PATCH /admin/settings accepts (#421). It is the table's
// keys, in order, once each.
func TestKnownKeys_MatchesTable(t *testing.T) {
	known := admin.KnownKeys()
	require.True(t, slices.IsSorted(known), "KnownKeys is sorted, so a refused body names the same key every time")
	seen := map[string]bool{}
	for _, k := range known {
		require.False(t, seen[k], "%q is listed twice", k)
		seen[k] = true
	}
	declared := keyConstants(t)
	require.Len(t, known, len(declared))
	for v, name := range declared {
		require.True(t, seen[v], "%s (%q) is a setting key but KnownKeys does not list it", name, v)
	}
}

func TestIsKnownKey(t *testing.T) {
	require.True(t, admin.IsKnownKey(admin.KeySiteName))
	require.True(t, admin.IsKnownKey(admin.KeyAttachmentReputationVirusTotalKey))
	require.False(t, admin.IsKnownKey("site_nam"))
	require.False(t, admin.IsKnownKey(""))
	require.False(t, admin.IsKnownKey("oidc_client_secret_set"), "the dump's presence flags are not settings")
}

// The update check contacts a third party, so only a signed-in session may
// switch it on (the same rule as the reputation toggles). The record of the
// last check is kept by the server and is not a setting anybody may write.
func TestUpdateCheckKeys(t *testing.T) {
	require.True(t, admin.IsKnownKey(admin.KeyUpdateCheckEnabled))
	require.True(t, admin.IsKnownKey(admin.KeyPostUpgrade130Seen))
	require.True(t, admin.IsKnownKey(admin.KeyUpdateCheckResult))
	p, _ := admin.Policy(admin.KeyUpdateCheckEnabled)
	require.Equal(t, admin.WriterSession, p.Writer)
	require.True(t, admin.IsServerKeptKey(admin.KeyUpdateCheckResult))
	require.True(t, admin.IsServerKeptKey(admin.KeyPasswordRehashStartedAt))
	require.True(t, admin.IsServerKeptKey(admin.KeySiteLogoURL))
	require.False(t, admin.IsServerKeptKey(admin.KeyUpdateCheckEnabled))
}

// The SSO configuration is read in a session only, and the rule is the prefix:
// every saml_* and oidc_* setting carries SessionRead, and nothing else does. A
// new SSO key without the flag would be shown to a key by the settings dump, and
// nothing else would say so. The one other is the outgoing-mail password: a key
// is not told whether a mail password is set (#872).
func TestSettingPolicy_SSOKeysAreSessionReadOnly(t *testing.T) {
	for _, k := range admin.KnownKeys() {
		p, _ := admin.Policy(k)
		sso := strings.HasPrefix(k, "saml_") || strings.HasPrefix(k, "oidc_") || k == admin.KeySMTPPassword
		require.Equal(t, sso, p.SessionRead,
			"%s: SessionRead must be %v (the SSO settings and the SMTP password are read in a session only)", k, sso)
	}
}
