package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// Admin SSO configuration for OIDC and SAML. Both write credentials that
// must never be echoed back; see the DumpFlag rows of settingPolicy (admin.SecretKeys).
//
// Split out of handler_admin.go, which had grown to 1,332 lines across twelve
// unrelated resources.

// ── OIDC ──────────────────────────────────────────────────────────────────────

// GET /api/v1/admin/oidc
//
// Returns the persisted OIDC configuration.
// The client secret is intentionally never returned to the browser.
//
// `configured` says the saved settings are complete; `live` says a provider
// built from those saved settings is loaded and can sign someone in now. They
// differ when the identity provider did not answer at startup or at the last
// save (#421), and `live` is false while the loaded provider was built from
// other settings. `redirect_url` is the callback URL in use: the stored one, or
// the default from BASE_URL, which is the one to register at the provider.
func (s *Server) handleGetOIDCConfig(w http.ResponseWriter, r *http.Request) {
	cfg, _ := s.adminSvc.OIDCSettings(r.Context())
	links, err := s.linksAt(r.Context(), "oidc")
	if err != nil {
		handleError(w, err)
		return
	}

	JSON(w, http.StatusOK, map[string]any{
		"enabled":       cfg.Enabled,
		"issuer_url":    cfg.IssuerURL,
		"client_id":     cfg.ClientID,
		"client_secret": "",
		"redirect_url":  s.oidcRedirectURL(cfg),
		"configured":    s.adminSvc.OIDCConfigured(r.Context()),
		"live":          s.oidcLiveNow(cfg),
		"links":         links,
	})
}

// PUT /api/v1/admin/oidc
//
// A blank client_secret preserves the existing database value.
func (s *Server) handleSaveOIDCConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled      bool   `json:"enabled"`
		IssuerURL    string `json:"issuer_url"`
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		// KeepLinksFrom names a provider that this one is, under a new name: the
		// accounts linked there stay linked.
		KeepLinksFrom string `json:"keep_links_from"`
	}

	if !decodeJSON(w, r, &body) {
		return
	}
	if !s.mayKeepLinks(w, r, body.KeepLinksFrom) {
		return
	}

	// Refused before the lock, the stored read and any write: the column is
	// jsonb, which cannot hold a NUL.
	for _, f := range []struct{ name, v string }{
		{"issuer_url", body.IssuerURL},
		{"client_id", body.ClientID},
		{"client_secret", body.ClientSecret},
		{"keep_links_from", body.KeepLinksFrom},
	} {
		if !database.StorableText(f.v) {
			handleError(w, fmt.Errorf("%w: %s must not contain a NUL character", user.ErrValidation, f.name))
			return
		}
	}

	ctx := r.Context()

	// Held from reading the stored config to the commit, as InitOIDC holds it,
	// so a settings PATCH cannot commit older settings over this save.
	s.oidcReloadMu.Lock()
	defer s.oidcReloadMu.Unlock()

	existing, _ := s.adminSvc.OIDCSettings(ctx)

	// An issuer this save sets is https, before anything is fetched or stored.
	if msg := oidcIssuerRefusal("issuer_url", body.IssuerURL, existing.IssuerURL); msg != "" {
		Error(w, http.StatusBadRequest, codeInvalidURL, msg)
		return
	}

	clientSecret := body.ClientSecret

	if clientSecret == "" {
		clientSecret = existing.ClientSecret
	}

	// The stored redirect URL stays as it is, blank included: the default is
	// computed from BASE_URL whenever the provider is built, and never stored.
	// One exception: a stored value that IS today's default is the one an earlier
	// release froze into the setting, and this save is where it is let go.
	redirectURL := existing.RedirectURL
	if redirectURL == s.cfg.BaseURL+oidcCallbackPath {
		redirectURL = ""
	}
	cfg := auth.OIDCConfig{
		Enabled:      body.Enabled,
		IssuerURL:    body.IssuerURL,
		ClientID:     body.ClientID,
		ClientSecret: clientSecret,
		RedirectURL:  redirectURL,
	}

	// Refused outright rather than reachability-checked: see
	// errIncompleteOIDCConfig's own comment for why "enabled but incomplete"
	// cannot be allowed through to the guard below at all.
	if cfg.Enabled && !oidcConfigComplete(cfg) {
		handleError(w, errIncompleteOIDCConfig)
		return
	}

	// Built against the CANDIDATE config, before anything is persisted — this
	// is what #300's guard decides on, so it reflects whether OIDC will
	// really answer rather than "the fields all look filled in". reachable is
	// the fail-safe-aware truth for a disabled or incomplete config too; see
	// buildOIDCProvider's own comment.
	reachable, provider, commit, buildErr := s.buildOIDCProvider(ctx, cfg)

	// An enabled configuration that does not load is refused, as an unloadable
	// SAML metadata URL is: nothing is stored, so what is stored is never a
	// configuration the next restart cannot load, and the running provider is
	// left alone. The reason goes to the log, not the response (it describes
	// whatever the issuer URL reached).
	if cfg.Enabled && buildErr != nil {
		slog.WarnContext(ctx, "OIDC save refused: the provider could not be loaded", "error", buildErr)
		Error(w, http.StatusBadRequest, codeInvalidOIDCConfig, oidcLoadRefusalMessage("issuer_url"))
		return
	}

	after := s.ssoProvidersNow()
	before := after.OIDC
	after.OIDC = ""
	if reachable {
		after.OIDC = provider.Issuer
	}
	if body.KeepLinksFrom != "" && !reachable {
		Error(w, http.StatusBadRequest, "bad_request", keepLinksNeedsProvider)
		return
	}
	after.OIDCKept = body.KeepLinksFrom

	domains, err := s.adminSvc.ReadAllowedEmailDomains(ctx)
	if err != nil {
		handleError(w, err)
		return
	}
	warning, err := s.refuseIfOrphaning(ctx, after, domains)
	if err != nil {
		handleError(w, err)
		return
	}

	// Detached: a client that hangs up once the save starts must not get a
	// false 500 for a change that landed.
	if err := s.adminSvc.SetOIDCConfigKeepingLinks(context.WithoutCancel(ctx), actorIDOf(r), cfg, body.KeepLinksFrom); err != nil {
		handleError(w, err)
		return
	}

	// Commit the provider already built above rather than re-running
	// discovery: the guard's decision and the live effect must agree, and a
	// second attempt could answer differently than the first (the IdP
	// recovering or failing in between).
	if commit {
		s.commitOIDCProvider(provider, cfg)
	}
	if provider != nil {
		slog.Info("OIDC provider loaded", "issuer", cfg.IssuerURL)
	}

	warning = joinWarnings(warning, s.otherProviderWarning(ctx, "oidc", before, after.OIDC))
	resp := map[string]any{"ok": true}
	if warning != "" {
		resp["warning"] = warning
	}
	JSON(w, http.StatusOK, resp)
}

// mayKeepLinks: moving links to another provider's name decides who the next
// sign-in becomes, as clearing them does, so it asks for the same proof
// (DELETE /admin/{saml,oidc}/links). A save without it asks what every save does.
func (s *Server) mayKeepLinks(w http.ResponseWriter, r *http.Request, from string) bool {
	return from == "" || authmw.LocalProofOrRefuse(w, r, time.Now)
}

// keepLinksNeedsProvider: with nothing loaded there is no name to move links to.
const keepLinksNeedsProvider = "keep_links_from needs a complete configuration that loads"

// ── SAML ──────────────────────────────────────────────────────────────────────

// touchesSAML reports whether a settings body carries a key the SAML middleware
// is built from. saml_enabled is not one: it is read live (see
// buildSAMLMiddleware).
func touchesSAML(body map[string]json.RawMessage) bool {
	for _, k := range []string{admin.KeySAMLMetadataURL, admin.KeySAMLMetadataXML, admin.KeySAMLCertPEM, admin.KeySAMLKeyPEM, admin.KeySAMLSignRequests} {
		if _, ok := body[k]; ok {
			return true
		}
	}
	return false
}

// touchesOIDCProvider is the same for the OIDC provider, which also depends on
// the redirect URL.
func touchesOIDCProvider(body map[string]json.RawMessage) bool {
	for _, k := range []string{admin.KeyOIDCEnabled, admin.KeyOIDCIssuerURL, admin.KeyOIDCClientID, admin.KeyOIDCClientSecret, admin.KeyOIDCRedirectURL} {
		if _, ok := body[k]; ok {
			return true
		}
	}
	return false
}

// oidcIssuerStatus is the security warning for an OIDC issuer that is not
// https. Problem is http_url, as the SAML metadata warning's is.
type oidcIssuerStatus struct {
	Problem string `json:"problem"`
}

// oidcIssuerWarning reads the STORED issuer, so it shows the moment the issuer
// is saved and clears the moment it is fixed. Nil for a disabled or https one.
func (s *Server) oidcIssuerWarning(ctx context.Context) *oidcIssuerStatus {
	cfg, _ := s.adminSvc.OIDCSettings(ctx)
	if !cfg.Enabled || cfg.IssuerURL == "" {
		return nil
	}
	if u, err := url.Parse(cfg.IssuerURL); err != nil || u.Scheme != "https" {
		return &oidcIssuerStatus{Problem: "http_url"}
	}
	return nil
}

// oidcRedirectStatus is the security warning for a stored OIDC redirect URL that
// is not the default BASE_URL gives. Both are the administrator's own settings,
// shown to administrators.
type oidcRedirectStatus struct {
	Stored   string `json:"stored"`
	Expected string `json:"expected"`
}

func (s *Server) oidcRedirectWarning(ctx context.Context) *oidcRedirectStatus {
	cfg, _ := s.adminSvc.OIDCSettings(ctx)
	if !cfg.Enabled || cfg.RedirectURL == "" {
		return nil
	}
	if want := s.cfg.BaseURL + oidcCallbackPath; cfg.RedirectURL != want {
		return &oidcRedirectStatus{Stored: cfg.RedirectURL, Expected: want}
	}
	return nil
}

// samlCertWarnWindow is how long before expiry the IdP certificate warning
// starts. Long enough for an IdP admin to be found and for a new certificate to
// be downloaded and pasted.
const samlCertWarnWindow = 30 * 24 * time.Hour

// samlRefreshStatus is the security warning for the hourly metadata refresh
// (see RefreshSAML). Problem is one of the samlRefresh* constants.
type samlRefreshStatus struct {
	Problem string `json:"problem"`
	// NewCertificates are the signing certificates the refreshed metadata added,
	// for problem new_certificate: what an administrator compares with the
	// identity provider's own before re-saving to trust them.
	NewCertificates []samlNewCert `json:"new_certificates,omitempty"`
}

type samlNewCert struct {
	// SHA256 is the DER certificate's fingerprint, as colon-separated hex pairs.
	SHA256    string    `json:"sha256"`
	ExpiresAt time.Time `json:"expires_at"`
}

// samlIdPCertStatus is the security warning for a SAML IdP signing certificate
// that is expired or about to be (#619).
type samlIdPCertStatus struct {
	// ExpiresAt is the latest NotAfter among the IdP's signing certificates.
	ExpiresAt time.Time `json:"expires_at"`
	Expired   bool      `json:"expired"`
}

// samlIdPCertificateWarning reads the LIVE middleware's IdP metadata, not the
// stored settings, so it describes what is verifying sign-ins now (a URL's
// metadata is refreshed hourly, pasted XML is what was pasted). Nil when SAML is
// not loaded or the certificate is more than samlCertWarnWindow from expiry.
func (s *Server) samlIdPCertificateWarning() *samlIdPCertStatus {
	mw := s.samlHTTP()
	if mw == nil {
		return nil
	}
	expires, ok := auth.IdPSigningCertExpiry(mw.ServiceProvider.IDPMetadata)
	if !ok {
		return nil
	}
	now := time.Now()
	if expires.After(now.Add(samlCertWarnWindow)) {
		return nil
	}
	return &samlIdPCertStatus{ExpiresAt: expires.UTC(), Expired: !expires.After(now)}
}

// reloadSSOAfterSettings loads whatever a PATCH /admin/settings body changed
// into the running SAML middleware and OIDC provider, which only startup and the
// two dedicated PUT endpoints did before (#619). It returns the warning text for
// a load that failed, or "".
//
// A failed load keeps the running one (the same fail-safe as the PUT endpoints
// and startup) and the settings stay saved. The warning says that and nothing
// more: the error text can describe whatever the administrator's URL pointed at
// (a closed port reads differently from an open one), so it goes to the log, not
// the response.
func (s *Server) reloadSSOAfterSettings(ctx context.Context, body map[string]json.RawMessage) string {
	var warning string
	before := s.ssoProvidersNow()
	if touchesSAML(body) {
		if err := s.reloadSAML(ctx, samlLoadSaved); err != nil {
			slog.Error("SAML reload after a settings change failed", "error", err)
			warning = "SAML config saved, but the identity provider metadata could not be loaded. Check the metadata URL and the server log."
		}
	}
	if touchesOIDCProvider(body) {
		if err := s.InitOIDC(ctx); err != nil {
			slog.Error("OIDC reload after a settings change failed", "error", err)
			warning = joinWarnings(warning,
				"OIDC config saved, but the identity provider could not be reached. Check the issuer URL and the server log.")
		}
	}
	now := s.ssoProvidersNow()
	return joinWarnings(warning, joinWarnings(
		s.otherProviderWarning(ctx, "saml", before.SAML, now.SAML),
		s.otherProviderWarning(ctx, "oidc", before.OIDC, now.OIDC)))
}

// samlRequiredButNotLoadedWarning says so when saml_enabled ("staff and users
// must use SAML") is on while SAML is not loaded: every password sign-in of
// theirs fails as a wrong password (401 invalid_credentials), every OIDC
// sign-in of theirs is refused with saml_required, and the login page has no
// SAML button, so they have no way in. Administrators keep both, so the
// instance is not locked out; a warning, not a refusal, as the setting is the
// administrator's to choose. Read after the save has been applied and SAML
// reloaded, so a body that sets saml_enabled together with a SAML
// configuration that loads is not warned about.
func (s *Server) samlRequiredButNotLoadedWarning(ctx context.Context) string {
	if !s.samlRequiredNotLoaded(ctx) {
		return ""
	}
	return "Password sign-in is limited to administrators, but SAML is not loaded: staff and users cannot sign in. " +
		"Save a working SAML configuration, or turn off \"Require SAML for staff and users\"."
}

// generateSPPair makes the service-provider certificate and key and stores them,
// with their audit entry, in one transaction (admin.Service.SetSAMLSPPair), then
// puts them in c. The caller holds samlReloadMu.
//
// Stored before SAML is built, not with the rest of the save, because that is
// what keeps two servers sharing one database from each making a pair. Unless
// regenerating, the write happens only if no certificate or key is stored yet;
// when another server got there first nothing is written, and c takes the pair
// that is stored instead, so both saves load the same certificate. The cost is
// that a save refused later (it would strand every administrator) leaves the
// pair it generated: harmless, and the next save finds it and keeps it.
//
// The private key goes to the store and to c, which builds the middleware, and
// nowhere else: not the log, not the audit entry, not a response.
func (s *Server) generateSPPair(ctx context.Context, actor uuid.UUID, c *samlSettings, regenerate bool) error {
	var host string
	if u, err := url.Parse(s.cfg.BaseURL); err == nil {
		host = u.Hostname()
	}
	now := time.Now()
	certPEM, keyPEM, err := auth.GenerateSPCertificate(host, now)
	if err != nil {
		return err
	}
	info, _ := auth.SPCertificateInfo(certPEM)
	action := auditActionSAMLCertGenerated
	if regenerate {
		action = auditActionSAMLCertRegenerated
	}
	written, err := s.adminSvc.SetSAMLSPPair(ctx, certPEM, keyPEM, !regenerate, audit.Entry{
		ID: uuid.New(), ActorID: &actor, EntityType: auditEntitySetting,
		EntityID: settingEntityID(admin.KeySAMLCertPEM), Action: action,
		After: map[string]any{
			"source":           "generated",
			"cert_not_after":   info.NotAfter.UTC().Format(time.RFC3339),
			"cert_fingerprint": info.SHA256,
		},
		CreatedAt: now,
	})
	if err != nil {
		return err
	}
	if written {
		c.CertPEM, c.KeyPEM = certPEM, keyPEM
		slog.Info("SAML SP certificate generated", "regenerated", regenerate, "fingerprint", info.SHA256)
		return nil
	}
	_, _, c.CertPEM, c.KeyPEM, _ = s.adminSvc.SAMLSettings(ctx)
	return nil
}

const (
	auditActionSAMLCertGenerated   = "saml_cert_generated"
	auditActionSAMLCertRegenerated = "saml_cert_regenerated"
)

// GET /api/v1/admin/saml
//
// `configured` is "the saved settings are complete", `live` is "the SAML
// middleware is loaded" (see handleGetOIDCConfig).
func (s *Server) handleGetSAMLConfig(w http.ResponseWriter, r *http.Request) {
	metadataURL, _, certPEM, _, _ := s.adminSvc.SAMLSettings(r.Context())
	configured := s.adminSvc.SAMLConfigured(r.Context())
	links, err := s.linksAt(r.Context(), "saml")
	if err != nil {
		handleError(w, err)
		return
	}
	// The expiry and where the certificate came from are read off the
	// certificate itself. null when none is stored (or what is stored cannot be
	// read: the pair is then refused at the next save anyway).
	var notAfter any
	info, hasCert := auth.SPCertificateInfo(certPEM)
	if hasCert {
		notAfter = info.NotAfter.UTC().Format(time.RFC3339)
	}
	JSON(w, http.StatusOK, map[string]any{
		"configured":      configured,
		"live":            s.samlReachableNow(),
		"metadata_url":    metadataURL,
		"metadata_xml":    s.adminSvc.GetSAMLMetadataXML(r.Context()),
		"cert_pem":        certPEM,
		"cert_not_after":  notAfter,
		"cert_generated":  hasCert && info.Generated,
		"sp_metadata_url": s.cfg.BaseURL + "/api/v1/auth/saml/metadata",
		"sp_acs_url":      s.cfg.BaseURL + "/api/v1/auth/saml/acs",
		// Whether an administrator's word covers the provider as loaded now.
		"idp_requires_signed": s.samlMayProve(r.Context()),
		// Who is linked at which provider, and the one that is loaded.
		"links":    links,
		"provider": s.samlProviderNow(),
	})
}

func (s *Server) saveIdPRequiresSigned(w http.ResponseWriter, r *http.Request, required bool) {
	// Held so that a reload cannot change the provider meanwhile.
	s.samlReloadMu.Lock()
	defer s.samlReloadMu.Unlock()
	route := ""
	if required {
		if !s.samlRequestsSigned() {
			Error(w, http.StatusConflict, "saml_requests_unsigned",
				"SAML sign-in requests are not signed, so the identity provider cannot require it; turn signing on first")
			return
		}
		route = samlRequestRoute(s.samlHTTP())
	}
	if err := s.adminSvc.SetSAMLSignedRequired(context.WithoutCancel(r.Context()), authmw.GetActor(r).UserID, route); err != nil {
		handleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PUT /api/v1/admin/saml
// Accepts metadata_url or metadata_xml (alternatives: a save that leaves both
// set is refused), cert_pem, key_pem. A field OMITTED from the request
// retains the existing value from the database, so callers never need to
// re-upload a key they did not change. To clear a field, send it as an
// explicit empty string; to clear all SAML config, send all four that way.
//
// The service-provider certificate and key are generated when the save has IdP
// metadata and no pair is stored, and regenerate_cert replaces the stored pair
// with a new one (see generateSPPair).
func (s *Server) handleSaveSAMLConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		// Pointers, not plain strings: JSON has no way to tell "omitted" from
		// "sent as the zero value" once decoded into a string, so a caller
		// clearing metadata_url with "" was indistinguishable from one who
		// simply left it out of the body. That made the second sentence of
		// this comment a promise the code below could not keep: sending all
		// three fields as "" backfilled every one of them from the existing
		// stored value, since the old logic's only question was "is this
		// empty", and an explicit clear answers that the same way an
		// omission does. Nil means omitted; a non-nil pointer to "" is a
		// deliberate clear.
		MetadataURL *string `json:"metadata_url"`
		MetadataXML *string `json:"metadata_xml"`
		CertPEM     *string `json:"cert_pem"`
		KeyPEM      *string `json:"key_pem"`
		// RegenerateCert replaces the stored pair with a newly generated one.
		RegenerateCert bool `json:"regenerate_cert"`
		// IdPRequiresSigned records (true) or withdraws (false) the
		// administrator's word that the provider refuses unsigned requests.
		IdPRequiresSigned *bool `json:"idp_requires_signed"`
		// KeepLinksFrom: see PUT /admin/oidc.
		KeepLinksFrom string `json:"keep_links_from"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if !s.mayKeepLinks(w, r, body.KeepLinksFrom) {
		return
	}
	// A text column cannot hold it; as on PUT /admin/oidc.
	if !database.StorableText(body.KeepLinksFrom) {
		handleError(w, fmt.Errorf("%w: keep_links_from must not contain a NUL character", user.ErrValidation))
		return
	}
	// Sent alone: it is about the configuration that is running, not one this
	// save would bring in.
	if body.IdPRequiresSigned != nil {
		if body.RegenerateCert || body.MetadataURL != nil || body.MetadataXML != nil || body.CertPEM != nil || body.KeyPEM != nil {
			Error(w, http.StatusBadRequest, "bad_request", "idp_requires_signed must be sent on its own")
			return
		}
		s.saveIdPRequiresSigned(w, r, *body.IdPRequiresSigned)
		return
	}
	// One request, one source for the pair.
	if body.RegenerateCert && (body.CertPEM != nil || body.KeyPEM != nil) {
		Error(w, http.StatusBadRequest, "invalid_cert_key",
			"regenerate_cert cannot be combined with cert_pem or key_pem")
		return
	}
	// An https URL only, and before the lock, the merge, the generation and any fetch.
	if body.MetadataURL != nil {
		if msg := metadataURLRefusal("metadata_url", *body.MetadataURL); msg != "" {
			Error(w, http.StatusBadRequest, "invalid_url", msg)
			return
		}
	}

	ctx := r.Context()

	// Held from reading the stored settings to the commit, as every SAML reload
	// is, so the hourly refresh or a settings PATCH cannot commit older settings
	// over this save.
	s.samlReloadMu.Lock()
	defer s.samlReloadMu.Unlock()

	// Omitted fields retain the existing saved value; a field present in the
	// body, even as "", is the caller's explicit answer.
	c, err := s.storedSAMLSettings(ctx)
	if err != nil {
		handleError(w, err)
		return
	}
	if body.MetadataURL != nil {
		c.MetadataURL = *body.MetadataURL
	}
	if body.MetadataXML != nil {
		c.MetadataXML = *body.MetadataXML
	}
	if body.CertPEM != nil {
		c.CertPEM = *body.CertPEM
	}
	if body.KeyPEM != nil {
		c.KeyPEM = *body.KeyPEM
	}

	// Validate the cert/key pair when either is present. A regeneration replaces
	// whatever is stored, so what is stored is not looked at.
	checkPair := func() bool {
		if body.RegenerateCert || (c.CertPEM == "" && c.KeyPEM == "") {
			return true
		}
		if _, err := tls.X509KeyPair([]byte(c.CertPEM), []byte(c.KeyPEM)); err != nil {
			Error(w, http.StatusBadRequest, "invalid_cert_key",
				"certificate and private key do not match or are invalid: "+err.Error())
			return false
		}
		if err := c.signingRefusal(); err != nil {
			Error(w, http.StatusBadRequest, "invalid_cert_key", err.Error())
			return false
		}
		return true
	}
	if !checkPair() {
		return
	}

	// Refused before anything is built or saved. Otherwise an unparseable
	// paste would take the build's fail-safe path below ("saved, but could not
	// be loaded": 200 plus a warning), and a value that can never work would
	// be accepted and then ignored. The echoed parse error describes the
	// admin's own input, never anything the server fetched, unlike the URL
	// path's, which is why it is safe to return here.
	if code, msg := c.metadataRefusal(); code != "" {
		Error(w, http.StatusBadRequest, code, msg)
		return
	}
	// A URL this save sets must load. Before the pair is generated and before
	// anything is stored, so a refused save leaves nothing behind and the
	// running configuration alone.
	if body.MetadataURL != nil {
		if msg := s.metadataURLLoadRefusal(ctx, "metadata_url", *body.MetadataURL); msg != "" {
			Error(w, http.StatusBadRequest, "invalid_saml_metadata", msg)
			return
		}
	}

	// No pair yet, and something to use it for: make one. After the refusals
	// above, so a request that is refused generates nothing. The pair is stored
	// here, as it is generated (see generateSPPair), so two servers saving at
	// once make one.
	if body.RegenerateCert || (c.CertPEM == "" && c.KeyPEM == "" && (c.MetadataURL != "" || c.MetadataXML != "")) {
		if err := s.generateSPPair(ctx, authmw.GetActor(r).UserID, &c, body.RegenerateCert); err != nil {
			handleError(w, err)
			return
		}
		// Another server's pair, when it stored one first: held to the same rule
		// as any other pair.
		if !checkPair() {
			return
		}
	}

	// Built against the CANDIDATE fields, before anything is persisted — same
	// reasoning as handleSaveOIDCConfig: the guard needs to know whether SAML
	// will really answer, not just whether the fields are non-empty.
	_, mw, commit, buildErr := s.buildSAMLMiddleware(ctx, c, samlLoadSaved)
	// Before the guard, which compares each administrator's link with it. It only
	// says what this metadata source holds, so a refused save need not undo it.
	if err := s.nameSAMLProvider(ctx, c, mw); err != nil {
		handleError(w, err)
		return
	}
	after := s.ssoProvidersNow()
	before := after.SAML
	after.SAML = samlEntityID(mw)
	if body.KeepLinksFrom != "" && after.SAML == "" {
		Error(w, http.StatusBadRequest, "bad_request", keepLinksNeedsProvider)
		return
	}
	after.SAMLKept = body.KeepLinksFrom

	domains, err := s.adminSvc.ReadAllowedEmailDomains(ctx)
	if err != nil {
		handleError(w, err)
		return
	}
	warning, err := s.refuseIfOrphaning(ctx, after, domains)
	if err != nil {
		handleError(w, err)
		return
	}

	// Detached, as the OIDC save is.
	if err := s.adminSvc.SaveSAMLSettingsKeepingLinks(context.WithoutCancel(ctx), actorIDOf(r), c.MetadataURL, c.MetadataXML, c.CertPEM, c.KeyPEM,
		admin.LinksKept{Protocol: "saml", From: body.KeepLinksFrom, To: after.SAML}); err != nil {
		handleError(w, err)
		return
	}

	// Commit the middleware already built above rather than re-fetching the
	// IdP's metadata a second time: the guard's decision and the live effect
	// must agree.
	if commit {
		s.commitSAMLMiddleware(mw, c)
	}
	if buildErr != nil {
		// Non-fatal: the config is saved regardless (retried on next
		// restart), the live handler is untouched, and the caller is told
		// why. The fetch reaches whatever URL the caller supplied, and the
		// failure text distinguishes a closed port from a listening one, and
		// names the root element of whatever it did reach ("expected
		// <EntityDescriptor> but have <html>"). Echoed back, that turns this
		// form into an internal port and protocol scanner.
		slog.Error("SAML reload failed", "error", buildErr)
		reloadWarning := "SAML config saved, but the identity provider metadata could not be loaded. Check the metadata URL and the server log."
		if warning != "" {
			reloadWarning = warning + " " + reloadWarning
		}
		JSON(w, http.StatusOK, map[string]any{
			"warning": joinWarnings(reloadWarning, s.samlRequiredButNotLoadedWarning(ctx)),
		})
		return
	}
	if mw != nil {
		slog.Info("SAML middleware loaded", "metadata_url", c.MetadataURL, "metadata_xml", c.MetadataXML != "")
	}

	warning = joinWarnings(warning, joinWarnings(s.samlRequiredButNotLoadedWarning(ctx), s.otherProviderWarning(ctx, "saml", before, after.SAML)))

	if warning != "" {
		JSON(w, http.StatusOK, map[string]any{"warning": warning})
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
