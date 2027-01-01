package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

	"github.com/crewjam/saml"
	"github.com/crewjam/saml/samlsp"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// refuseIfOrphaning is the settings-level counterpart to ErrLastAdmin for
// #300: it runs before an OIDC or SAML settings write and decides whether
// that write may proceed, given what SAML's and OIDC's reachability will be
// immediately afterward.
//
// ErrLastAdmin (and the *UnlessLastAdmin statements) refuse to disable,
// demote or delete the sole administrator, because each of those removes an
// administrator while leaving the count wrong. Switching off the identity
// provider a passwordless administrator depends on is the same class of
// mistake reached through a door that guard does not watch: it removes their
// ABILITY to authenticate while leaving the row, the role and the count
// untouched, so every existing guard passes.
//
// Refuses only the unrecoverable case — every active administrator left with
// no way to authenticate — matching ErrLastAdmin's own severity, per #300's
// option 3. A change that strands only SOME administrators, with at least one
// other still able to sign in and fix things, is allowed rather than refused,
// and reported back as a warning naming who is affected (#300's option 2):
// the operator may be migrating providers deliberately, and a hard refusal
// there would be the same unrecoverable-lockout shape this guard exists to
// prevent, just imposed on somebody else's account instead of avoided.
//
// Called from every route that can change SAML/OIDC reachability: the two
// dedicated PUT endpoints (with samlReachable/oidcReachable computed by
// actually building the middleware/provider against the candidate config —
// see buildSAMLMiddleware/buildOIDCProvider in server.go — so the decision
// reflects what will really happen rather than an optimistic guess) and the
// generic PATCH /admin/settings endpoint (see ssoSettingsWarning in
// handler_admin_settings.go, which uses the simpler field-completeness read
// since that path reloads only after the settings are written
// (reloadSSOAfterSettings), so the guard has no real construction attempt to
// observe).
//
// Not the same kind of guard as the *UnlessLastAdmin statements: those decide
// and write a single row in one UPDATE, atomic against a concurrent guard of
// the same kind. This reads the active-administrator list, decides, and only
// then writes the setting — a real, if narrow, race against a concurrent user
// mutation (an administrator being demoted or disabled) or a second
// concurrent settings change. Accepted rather than closed: this is a
// deliberate, infrequent action taken from the admin settings page, not a
// path an unauthenticated attacker can drive the way the user-mutation races
// were driven — see DisableUnlessLastAdmin's own comment — and closing it
// would need a transaction spanning the users and settings tables, which
// nothing else in this codebase does today. Revisit if that changes.
//
// domains is the allowed-domain list the decision is made under: a subject is a
// way in only while the list admits the account (user.StrandedAdmins). The two
// dedicated PUT endpoints pass the stored list; the PATCH passes the one its body
// carries, when it carries one.
func (s *Server) refuseIfOrphaning(ctx context.Context, samlReachable, oidcReachable bool, domains []string) (warning string, err error) {
	admins, err := s.users.ListActiveAdmins(ctx)
	if err != nil {
		return "", fmt.Errorf("listing active admins: %w", err)
	}
	stranded := user.StrandedAdmins(admins, samlReachable, oidcReachable, domains)
	if len(stranded) == 0 {
		return "", nil
	}
	if len(stranded) == len(admins) {
		return "", user.ErrWouldOrphanInstance
	}
	names := make([]string, len(stranded))
	for i, u := range stranded {
		names[i] = u.Email
	}
	return fmt.Sprintf(
		"This removes the only way to sign in for: %s. Their accounts are untouched, but they will not be able to authenticate until this is reversed or their access is restored another way.",
		strings.Join(names, ", "),
	), nil
}

// domainListGuard is the guard for a non-empty allowed-domain list, at the two
// doors that can make one bite: saving it, and clearing an administrator's
// exemption from it (admins is the active administrators as they will be
// afterwards). The list applies to every SSO sign-in, so it can take single
// sign-on from a non-exempt administrator.
//
// It refuses (user.ErrWouldOrphanInstance, 400) only when no active
// administrator would be able to sign in afterwards, and otherwise answers a
// warning naming the administrators the list excludes. An empty list is
// unrestricted, answers nothing and is never refused. Not atomic with the write,
// as refuseIfOrphaning is not: the race is accepted for the same reasons, and the
// way back is `server unlock`.
func domainListGuard(admins []user.User, samlReachable, oidcReachable bool, domains []string) (string, error) {
	if len(domains) == 0 {
		return "", nil
	}
	if len(admins) > 0 && len(user.StrandedAdmins(admins, samlReachable, oidcReachable, domains)) == len(admins) {
		return "", user.ErrWouldOrphanInstance
	}
	return domainExclusionWarning(user.DomainExcludedAdmins(admins, domains)), nil
}

// domainExclusionWarning names the administrators a list takes single sign-on
// from, and says which of them have no password and so no way in at all. Empty
// for none.
func domainExclusionWarning(excluded []user.User) string {
	if len(excluded) == 0 {
		return ""
	}
	var all, locked []string
	for _, u := range excluded {
		all = append(all, u.Email)
		if u.PasswordHash == "" {
			locked = append(locked, u.Email)
		}
	}
	msg := "These administrators will no longer be able to sign in through single sign-on, because their address is not on the allowed-domain list and they are not exempt from it: " +
		strings.Join(all, ", ") + "."
	switch len(locked) {
	case 0:
	case 1:
		msg += " " + locked[0] + " has no password and will have no way to sign in."
	default:
		msg += " " + strings.Join(locked, ", ") + " have no password and will have no way to sign in."
	}
	return msg + " Exempt them on their user page (Admin \u2192 Users), or add their domain."
}

// samlReachableNow reports SAML's live reachability, unaffected by whatever
// this request is changing — used when the OIDC settings handler needs to
// know SAML's side of the picture.
func (s *Server) samlReachableNow() bool {
	return s.samlHTTP() != nil
}

// samlRequestsSigned reports whether the loaded SAML signs its requests.
func (s *Server) samlRequestsSigned() bool {
	mw := s.samlHTTP()
	return mw != nil && mw.ServiceProvider.SignatureMethod != ""
}

// samlRequestRoute names what an administrator's statement about signed
// requests is about: the provider, where requests are sent, and who we say we
// are. A renewed signing certificate changes none of them.
func samlRequestRoute(mw *samlsp.Middleware) string {
	sp := &mw.ServiceProvider
	entity := sp.EntityID
	if entity == "" {
		entity = sp.MetadataURL.String()
	}
	return strings.Join([]string{
		sp.IDPMetadata.EntityID,
		sp.GetSSOBindingLocation(saml.HTTPRedirectBinding),
		sp.GetSSOBindingLocation(saml.HTTPPostBinding),
		entity,
	}, " ")
}

// samlMayProve reports whether a SAML sign-in may confirm who somebody is:
// requests are signed, and an administrator has said that this provider, as it
// is loaded now, refuses unsigned ones. A failed read is no.
func (s *Server) samlMayProve(ctx context.Context) bool {
	mw := s.samlHTTP()
	if mw == nil || mw.ServiceProvider.SignatureMethod == "" {
		return false
	}
	route, err := s.adminSvc.ReadSAMLSignedRequired(ctx)
	if err != nil {
		slog.WarnContext(ctx, "SAML cannot confirm identity: reading whether the provider requires signed requests failed", "error", err)
		return false
	}
	return route == samlRequestRoute(mw)
}

// oidcReachableNow reports OIDC's live reachability, unaffected by whatever
// this request is changing — used when the SAML settings handler needs to
// know OIDC's side of the picture.
func (s *Server) oidcReachableNow() bool {
	s.oidcMu.RLock()
	defer s.oidcMu.RUnlock()
	return s.oidcProvider != nil
}

// samlFieldsLookConfigured and oidcFieldsLookConfigured are the field-only
// completeness check the dedicated PUT endpoints used to rely on exclusively,
// before #300's own review round found that it can be wrong in the dangerous
// direction: "the fields are all present" is not "the IdP actually answered",
// and treating them the same let a save through that could silently orphan an
// administrator the moment the real construction attempt failed. The two
// dedicated endpoints no longer use these — they build the real
// middleware/provider first and use that outcome (see server.go) — but
// PATCH /admin/settings (handler_admin_settings.go) reloads only after the
// settings are written, so the guard, which runs before, has no real
// construction attempt to observe there; this field check is what it has, and it is still a real
// improvement over no check at all for the settings-PATCH bypass #300's
// review found (that path could set oidc_enabled=false, or blank any SAML
// field, with zero refusal).
//
// samlFieldsLookConfigured takes no enabled flag, unlike its OIDC
// counterpart — SAML reachability has never depended on one; see
// buildSAMLMiddleware's own comment on why #304's attempt to give it one was
// reverted before merge.
func samlFieldsLookConfigured(c samlSettings) bool {
	return (c.MetadataURL != "" || c.MetadataXML != "") && c.CertPEM != "" && c.KeyPEM != ""
}

// samlSettings is a SAML configuration as stored, or as a save would store it:
// the IdP's metadata from exactly one of a URL or pasted XML, and the SP's
// certificate and key.
type samlSettings struct {
	MetadataURL, MetadataXML, CertPEM, KeyPEM string
	SignRequests                              bool
}

// readSAMLSettings is storedSAMLSettings for the reloads, which must not mistake
// a failed read for an unconfigured SAML: they keep what is running on an error.
func (s *Server) readSAMLSettings(ctx context.Context) (samlSettings, error) {
	url, xml, cert, key, err := s.adminSvc.SAMLSettings(ctx)
	if err != nil {
		return samlSettings{}, err
	}
	sign, err := s.adminSvc.ReadSAMLSignRequests(ctx)
	if err != nil {
		return samlSettings{}, err
	}
	return samlSettings{MetadataURL: url, MetadataXML: xml, CertPEM: cert, KeyPEM: key, SignRequests: sign}, nil
}

// storedSAMLSettings reads the SAML configuration as currently stored. The error
// is the signing switch's: a save must stop on it, because read as off it would
// accept a pair that cannot sign. A caller that only reads may ignore it.
func (s *Server) storedSAMLSettings(ctx context.Context) (samlSettings, error) {
	url, _, cert, key, _ := s.adminSvc.SAMLSettings(ctx)
	sign, err := s.adminSvc.ReadSAMLSignRequests(ctx)
	return samlSettings{
		MetadataURL:  url,
		MetadataXML:  s.adminSvc.GetSAMLMetadataXML(ctx),
		CertPEM:      cert,
		KeyPEM:       key,
		SignRequests: sign,
	}, err
}

// signingRefusal refuses signed requests with a pair that cannot sign them, on
// both doors. No pair yet is fine: the one the server generates is RSA.
func (c samlSettings) signingRefusal() error {
	if !c.SignRequests || (c.CertPEM == "" && c.KeyPEM == "") {
		return nil
	}
	return auth.CheckSAMLSigningKey([]byte(c.CertPEM), []byte(c.KeyPEM))
}

// metadataRefusal is the 400 a save of c gets for its metadata, or code ""
// when it may go on. Both doors call it (PUT /admin/saml, PATCH /admin/settings).
func (c samlSettings) metadataRefusal() (code, msg string) {
	if c.MetadataURL != "" && c.MetadataXML != "" {
		return "saml_metadata_conflict",
			"give the IdP metadata as a URL or as XML, not both; send the other as an empty string"
	}
	if c.MetadataXML == "" {
		return "", ""
	}
	if _, err := auth.ParseIdPMetadataXML([]byte(c.MetadataXML)); err != nil {
		if errors.Is(err, auth.ErrIdPMetadataTooLarge) {
			return "saml_metadata_too_large", err.Error()
		}
		return "invalid_saml_metadata", err.Error()
	}
	return "", ""
}

// metadataURLLoadRefusal fetches a metadata URL a save sets and returns the
// refusal message when it does not load, or "". The message is fixed. The error
// goes to the log only, because echoing it would make the form a port scanner
// (see TestSaveSAMLConfig_MetadataFailureIsNotEchoed). httpsOnly is safe: both
// doors have already refused a URL that is not https.
func (s *Server) metadataURLLoadRefusal(ctx context.Context, field, raw string) string {
	if raw == "" {
		return ""
	}
	if _, err := auth.LoadIdPMetadataURL(ctx, raw, s.samlMetadataClient, true); err != nil {
		slog.WarnContext(ctx, "SAML metadata URL refused at save: it could not be loaded", "error", err)
		return field + " could not be loaded as identity provider metadata, so nothing was saved. " +
			"Check the URL and the server log. For an identity provider whose certificate comes from a private CA, paste the metadata XML instead."
	}
	return ""
}

func oidcFieldsLookConfigured(cfg auth.OIDCConfig) bool {
	return cfg.Enabled && cfg.IssuerURL != "" && cfg.ClientID != "" && cfg.ClientSecret != ""
}

// oidcConfigComplete is oidcFieldsLookConfigured without the Enabled check —
// used to validate an enabled config's own fields, as distinct from asking
// whether the whole thing currently looks live.
func oidcConfigComplete(cfg auth.OIDCConfig) bool {
	return cfg.IssuerURL != "" && cfg.ClientID != "" && cfg.ClientSecret != ""
}

// errIncompleteOIDCConfig refuses persisting cfg.Enabled=true alongside a
// blank issuer URL, client ID or client secret — flagged by review on #304:
// buildOIDCProvider's own fail-safe for exactly this shape (enabled but
// incomplete) reports reachability as "whatever the CURRENTLY LIVE provider
// already says", mirroring InitOIDC's long-standing behavior of leaving a
// working provider running over a bad edit. That is the right call for the
// live process, which still has the old provider to fall back on — but the
// row being persisted has no such fallback: at the next restart there is no
// existing provider for InitOIDC to keep, so it comes up with no OIDC at
// all. A save that only looked safe because the OLD, unrelated config was
// still live at the moment of saving is exactly the gap #300 exists to
// close, so this is refused outright rather than merely reachability-checked
// — a config buildOIDCProvider itself will not load is not one worth
// persisting. Checked before #300's own stranding guard runs, in both
// handleSaveOIDCConfig and ssoSettingsWarning (the generic settings PATCH
// reaches oidc_enabled and the other OIDC keys independently of each other,
// so it needs the identical check).
var errIncompleteOIDCConfig = fmt.Errorf(
	"%w: enable OIDC only with an issuer URL, a client id and a client secret", user.ErrValidation)

// metadataURLRefusal is the refusal for a metadata URL a request sets, or "".
// Only https: the metadata decides whose signature signs anyone in, so it is not
// fetched in the clear, at a save any more than at the hourly refresh. A URL
// already stored is not judged again here (see the http_url security warning).
func metadataURLRefusal(field, raw string) string {
	if raw == "" {
		return ""
	}
	if u, err := url.Parse(raw); err != nil || u.Scheme != "https" {
		return field + " must be an https URL: the identity provider's metadata decides who can sign in, so it is not fetched over plain http"
	}
	return ""
}

// The codes of an OIDC save that is refused before it is stored.
const (
	codeInvalidURL        = "invalid_url"
	codeInvalidOIDCConfig = "invalid_oidc_config"
)

// ssoRefusal is a refusal of an SSO settings write that carries its own error
// code: the PATCH door reports every other refusal as bad_request, and these two
// have codes the PUT door answers with.
type ssoRefusal struct{ code, msg string }

func (e ssoRefusal) Error() string { return e.msg }

// oidcIssuerRefusal is the refusal for an issuer a request sets, or "". Only
// https, with no exception for loopback: the discovery document decides where the
// client secret and the authorization code go, so it is not fetched in the clear.
// An issuer that is blank (switching it off) or is the one already stored is not
// judged: a 1.2 install may hold an http issuer, which keeps loading and is
// warned about (see oidcIssuerWarning).
func oidcIssuerRefusal(field, raw, stored string) string {
	if raw == "" || raw == stored {
		return ""
	}
	if u, err := url.Parse(raw); err != nil || u.Scheme != "https" || u.Host == "" {
		return field + " must be an https URL: the identity provider's discovery document decides where the client secret and the sign-in code go, so it is not fetched over plain http"
	}
	return ""
}

// oidcLoadRefusalMessage is the fixed answer to an OIDC save whose provider does
// not load. The fetch error names what the URL reached, so it is logged and not
// returned (see TestSaveOIDCConfig_DiscoveryFailureIsNotEchoed).
func oidcLoadRefusalMessage(field string) string {
	return field + " could not be loaded as an OpenID Connect provider, so nothing was saved. " +
		"Check the issuer URL, that its discovery document names https endpoints, and the server log. " +
		"For a provider whose certificate comes from a private CA, add that CA to the server's trust store (SSL_CERT_FILE)."
}
