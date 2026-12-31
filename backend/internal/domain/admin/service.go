package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/attachment"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// Service provides typed access to the settings table.
type Service struct{ store Store }

// NewService returns a Service backed by the given Store.
func NewService(store Store) *Service { return &Service{store: store} }

// GetBool returns a boolean setting value.
func (s *Service) GetBool(ctx context.Context, key string) (bool, error) {
	raw, err := s.get(ctx, key)
	if err != nil {
		return false, fmt.Errorf("getting setting %q: %w", key, err)
	}
	var v bool
	if err := json.Unmarshal(raw, &v); err != nil {
		return false, fmt.Errorf("parsing setting %q as bool: %w", key, err)
	}
	return v, nil
}

// GetInt returns an integer setting value.
func (s *Service) GetInt(ctx context.Context, key string) (int, error) {
	raw, err := s.get(ctx, key)
	if err != nil {
		return 0, fmt.Errorf("getting setting %q: %w", key, err)
	}
	var v int
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0, fmt.Errorf("parsing setting %q as int: %w", key, err)
	}
	return v, nil
}

// GetString returns a string setting value.
func (s *Service) GetString(ctx context.Context, key string) (string, error) {
	raw, err := s.get(ctx, key)
	if err != nil {
		return "", fmt.Errorf("getting setting %q: %w", key, err)
	}
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", fmt.Errorf("parsing setting %q as string: %w", key, err)
	}
	return v, nil
}

// SetBool persists a boolean setting.
func (s *Service) SetBool(ctx context.Context, key string, v bool) error {
	b := []byte(strconv.FormatBool(v))
	return s.store.Set(ctx, key, b)
}

// SetInt persists an integer setting.
func (s *Service) SetInt(ctx context.Context, key string, v int) error {
	b := []byte(strconv.Itoa(v))
	return s.store.Set(ctx, key, b)
}

// SetString persists a string setting.
func (s *Service) SetString(ctx context.Context, key string, v string) error {
	b, _ := json.Marshal(v)
	return s.store.Set(ctx, key, b)
}

const defaultReopenWindowDays = 7

// ReopenWindowDays returns the configured reopen window, 7 days when none is
// stored. A read that FAILS is an error, never 7: the auto-close sweep would
// close tickets that are still inside a longer window, and Closed is terminal.
func (s *Service) ReopenWindowDays(ctx context.Context) (int, error) {
	raw, err := s.get(ctx, KeyReopenWindowDays)
	if errors.Is(err, ErrSettingNotFound) {
		return defaultReopenWindowDays, nil
	}
	if err != nil {
		return 0, fmt.Errorf("reading %s: %w", KeyReopenWindowDays, err)
	}
	var v int
	if err := json.Unmarshal(raw, &v); err != nil {
		return defaultReopenWindowDays, nil
	}
	return v, nil
}

// SAMLEnabled returns whether SAML authentication is enabled. For display
// only (providers, signup status, warnings); a sign-in decision reads
// ReadSAMLEnabled, which answers an error for a read that fails.
func (s *Service) SAMLEnabled(ctx context.Context) bool {
	v, _ := s.ReadSAMLEnabled(ctx)
	return v
}

// ReadSAMLEnabled is SAMLEnabled for a sign-in decision: a read that fails is
// an error, not "off".
func (s *Service) ReadSAMLEnabled(ctx context.Context) (bool, error) {
	return s.readFlag(ctx, KeySAMLEnabled)
}

// ReadSAMLSignRequests returns whether SAML authentication requests are signed.
func (s *Service) ReadSAMLSignRequests(ctx context.Context) (bool, error) {
	return s.readFlag(ctx, KeySAMLSignRequests)
}

// ReadSAMLAuthTimeAttribute returns the name of the attribute that carries the
// sign-in time, "" for none. A stored value that is not text is an error too:
// read as "", it would quietly go back to AuthnInstant.
func (s *Service) ReadSAMLAuthTimeAttribute(ctx context.Context) (string, error) {
	name, err := s.GetString(ctx, KeySAMLAuthTimeAttribute)
	if errors.Is(err, ErrSettingNotFound) {
		return "", nil
	}
	return strings.TrimSpace(name), err
}

// ReadSAMLSignedRequired returns what an administrator last said requires
// signed requests, "" for nothing.
func (s *Service) ReadSAMLSignedRequired(ctx context.Context) (string, error) {
	raw, err := s.get(ctx, KeySAMLSignedRequired)
	if errors.Is(err, ErrSettingNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", KeySAMLSignedRequired, err)
	}
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", nil
	}
	return v, nil
}

// SetSAMLSignedRequired stores the statement, or withdraws it (""), with its
// audit entry in the same transaction.
func (s *Service) SetSAMLSignedRequired(ctx context.Context, actor uuid.UUID, route string) error {
	raw, err := json.Marshal(route)
	if err != nil {
		return err
	}
	action := "saml_signed_required_confirmed"
	if route == "" {
		action = "saml_signed_required_withdrawn"
	}
	return s.store.SetMany(ctx, map[string][]byte{KeySAMLSignedRequired: raw}, &audit.Entry{
		ID: uuid.New(), ActorID: &actor, EntityType: "setting",
		EntityID:  uuid.NewSHA1(uuid.NameSpaceOID, []byte("setting:"+KeySAMLSignedRequired)),
		Action:    action,
		After:     map[string]any{"identity_provider": route},
		CreatedAt: time.Now(),
	})
}

// readFlag and readList read a setting that a sign-in decides on. No row is
// the default (off, none). A stored value that does not parse reads as it
// always has (off, none). A read that FAILS is an error, never "off": an
// unreadable restriction must not become no restriction.
func (s *Service) readFlag(ctx context.Context, key string) (bool, error) {
	raw, err := s.get(ctx, key)
	if errors.Is(err, ErrSettingNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading %s: %w", key, err)
	}
	var v bool
	if err := json.Unmarshal(raw, &v); err != nil {
		return false, nil
	}
	return v, nil
}

func (s *Service) readList(ctx context.Context, key string) ([]string, error) {
	raw, err := s.get(ctx, key)
	if errors.Is(err, ErrSettingNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", key, err)
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, nil
	}
	return list, nil
}

// SetSAMLEnabled persists whether SAML authentication is enabled — read by
// user.MaySignInWithoutSAML (through IsLocalAuthAllowed for passwords, and
// directly on the OIDC callback) to decide whether non-admins keep password
// and OIDC sign-in once SAML is configured (a stricter posture an operator opts into
// separately from whether SAML itself is configured at all). #304 first
// treated this as also gating whether the SAML middleware loads, the way
// oidc_enabled gates OIDC — that conflated two different questions under
// one flag operators already use for the first one, and would have flipped
// existing SAML deployments into refusing every non-admin's password login
// the moment the flag's OTHER meaning was backfilled to true. Reverted
// before merge; middleware reachability depends only on the three config
// fields being present, as it always has. See PR #304's thread and
// buildSAMLMiddleware's own comment.
func (s *Service) SetSAMLEnabled(ctx context.Context, v bool) error {
	return s.SetBool(ctx, KeySAMLEnabled, v)
}

// GetSAMLConfig returns the three SAML SP fields stored in settings.
// Missing keys are returned as empty strings (treated as unconfigured).
func (s *Service) GetSAMLConfig(ctx context.Context) (metadataURL, certPEM, keyPEM string) {
	metadataURL, _, certPEM, keyPEM, _ = s.SAMLSettings(ctx)
	return
}

// SAMLSettings reads the four SAML settings in one query. An unset setting reads
// as "", but a read that FAILS is an error, which GetSAMLConfig and
// GetSAMLMetadataXML cannot tell apart from unset: a reload that mistook a
// database hiccup for "SAML is not configured" would unload a working SAML.
func (s *Service) SAMLSettings(ctx context.Context) (metadataURL, metadataXML, certPEM, keyPEM string, err error) {
	all, err := s.store.List(ctx)
	if err != nil {
		return "", "", "", "", fmt.Errorf("reading the SAML settings: %w", err)
	}
	str := func(key string) string {
		var v string
		if raw, ok := all[key]; ok && json.Unmarshal(raw, &v) == nil {
			return v
		}
		return ""
	}
	return str(KeySAMLMetadataURL), str(KeySAMLMetadataXML), str(KeySAMLCertPEM), str(KeySAMLKeyPEM), nil
}

// GetOIDCConfig returns the OIDC configuration stored in settings.
func (s *Service) GetOIDCConfig(ctx context.Context) auth.OIDCConfig {
	cfg, _ := s.OIDCSettings(ctx)
	return cfg
}

// OIDCSettings is GetOIDCConfig for a caller that acts on "off": an unset
// setting reads as its zero value, but a read that FAILS is an error, which
// GetOIDCConfig cannot tell apart from unset. A sweep that mistook a database
// hiccup for "OIDC is switched off" would unload a working provider.
func (s *Service) OIDCSettings(ctx context.Context) (auth.OIDCConfig, error) {
	all, err := s.store.List(ctx)
	if err != nil {
		return auth.OIDCConfig{}, fmt.Errorf("reading the OIDC settings: %w", err)
	}
	str := func(key string) string {
		var v string
		if raw, ok := all[key]; ok && json.Unmarshal(raw, &v) == nil {
			return v
		}
		return ""
	}
	var enabled bool
	if raw, ok := all[KeyOIDCEnabled]; ok {
		_ = json.Unmarshal(raw, &enabled)
	}
	return auth.OIDCConfig{
		Enabled:      enabled,
		IssuerURL:    str(KeyOIDCIssuerURL),
		ClientID:     str(KeyOIDCClientID),
		ClientSecret: str(KeyOIDCClientSecret),
		RedirectURL:  str(KeyOIDCRedirectURL),
	}, nil
}

// SAMLConfigured returns true when the IdP metadata (a URL or XML), the
// certificate and the key are all non-empty.
func (s *Service) SAMLConfigured(ctx context.Context) bool {
	u, c, k := s.GetSAMLConfig(ctx)
	return (u != "" || s.GetSAMLMetadataXML(ctx) != "") && c != "" && k != ""
}

// OIDCConfigured returns true when required OIDC settings exist.
func (s *Service) OIDCConfigured(ctx context.Context) bool {

	cfg := s.GetOIDCConfig(ctx)

	return cfg.IssuerURL != "" &&
		cfg.ClientID != "" &&
		cfg.ClientSecret != ""
}

// SetOIDCConfig persists OIDC provider configuration, all five keys or none.
func (s *Service) SetOIDCConfig(
	ctx context.Context,
	actor *uuid.UUID,
	cfg auth.OIDCConfig,
) error {
	return s.SetOIDCConfigKeepingLinks(ctx, actor, cfg, "")
}

// SetOIDCConfigKeepingLinks is SetOIDCConfig for a provider that is only renamed:
// the accounts linked at keepFrom move to cfg's issuer in the same transaction.
// "" moves none.
func (s *Service) SetOIDCConfigKeepingLinks(ctx context.Context, actor *uuid.UUID, cfg auth.OIDCConfig, keepFrom string) error {
	enabled := []byte(strconv.FormatBool(cfg.Enabled))
	issuer, _ := json.Marshal(cfg.IssuerURL)
	clientID, _ := json.Marshal(cfg.ClientID)
	secret, _ := json.Marshal(cfg.ClientSecret)
	redirect, _ := json.Marshal(cfg.RedirectURL)
	if err := s.saveKeepingLinks(ctx, actor, LinksKept{Protocol: "oidc", From: keepFrom, To: cfg.IssuerURL}, map[string][]byte{
		KeyOIDCEnabled:      enabled,
		KeyOIDCIssuerURL:    issuer,
		KeyOIDCClientID:     clientID,
		KeyOIDCClientSecret: secret,
		KeyOIDCRedirectURL:  redirect,
	}); err != nil {
		return fmt.Errorf("saving the OIDC settings: %w", err)
	}
	return nil
}

// SaveSAMLSettings persists the four SAML fields of PUT /admin/saml, all or none.
func (s *Service) SaveSAMLSettings(ctx context.Context, actor *uuid.UUID, metadataURL, metadataXML, certPEM, keyPEM string) error {
	return s.SaveSAMLSettingsKeepingLinks(ctx, actor, metadataURL, metadataXML, certPEM, keyPEM, LinksKept{})
}

// SaveSAMLSettingsKeepingLinks is SaveSAMLSettings that also moves links: see
// SetOIDCConfigKeepingLinks.
func (s *Service) SaveSAMLSettingsKeepingLinks(ctx context.Context, actor *uuid.UUID, metadataURL, metadataXML, certPEM, keyPEM string, kept LinksKept) error {
	u, _ := json.Marshal(metadataURL)
	x, _ := json.Marshal(metadataXML)
	c, _ := json.Marshal(certPEM)
	k, _ := json.Marshal(keyPEM)
	if err := s.saveKeepingLinks(ctx, actor, kept, map[string][]byte{
		KeySAMLMetadataURL: u,
		KeySAMLMetadataXML: x,
		KeySAMLCertPEM:     c,
		KeySAMLKeyPEM:      k,
	}); err != nil {
		return fmt.Errorf("saving the SAML settings: %w", err)
	}
	return nil
}

// SetSAMLConfig persists the three SAML SP fields.
func (s *Service) SetSAMLConfig(ctx context.Context, metadataURL, certPEM, keyPEM string) error {
	if err := s.SetString(ctx, KeySAMLMetadataURL, metadataURL); err != nil {
		return fmt.Errorf("saving saml_metadata_url: %w", err)
	}
	if err := s.SetString(ctx, KeySAMLCertPEM, certPEM); err != nil {
		return fmt.Errorf("saving saml_cert_pem: %w", err)
	}
	if err := s.SetString(ctx, KeySAMLKeyPEM, keyPEM); err != nil {
		return fmt.Errorf("saving saml_key_pem: %w", err)
	}
	return nil
}

// SetSAMLSPPair stores a generated SAML service-provider certificate and key,
// with the audit entry that records it, in one transaction. With ifAbsent it
// writes only when neither is stored yet and reports whether it did: a first
// save yields to a pair another server stored a moment earlier. Without it the
// pair replaces the stored one (a regeneration).
func (s *Service) SetSAMLSPPair(ctx context.Context, certPEM, keyPEM string, ifAbsent bool, e audit.Entry) (bool, error) {
	w, ok := s.store.(SPPairStore)
	if !ok {
		return false, errors.New("the settings store cannot write the SAML SP pair atomically")
	}
	return w.SetSAMLSPPair(ctx, certPEM, keyPEM, ifAbsent, e)
}

// SAMLMFAProfile is the profile that decides which AuthnContextClassRef values
// count as the person having used two factors (#538). Unset reads as none, and
// so does anything that is not one of the four, which is the direction that
// recognises less: a damaged row must not widen who is counted.
func (s *Service) SAMLMFAProfile(ctx context.Context) auth.SAMLMFAProfile {
	v, _ := s.GetString(ctx, KeySAMLMFAProfile)
	if auth.ValidSAMLMFAProfile(v) {
		return auth.SAMLMFAProfile(v)
	}
	return auth.SAMLMFAProfileNone
}

// OIDCMFAProfile is the profile that decides which of an OIDC provider's amr
// and acr values count as the person having used two factors. Unset reads as
// none, and so does anything that is not one of the three: a damaged row must
// not widen who is counted.
func (s *Service) OIDCMFAProfile(ctx context.Context) auth.OIDCMFAProfile {
	v, _ := s.GetString(ctx, KeyOIDCMFAProfile)
	if auth.ValidOIDCMFAProfile(v) {
		return auth.OIDCMFAProfile(v)
	}
	return auth.OIDCMFAProfileNone
}

// GetSAMLMetadataXML returns the pasted IdP metadata, or "" when the metadata
// is given by URL or not at all.
func (s *Service) GetSAMLMetadataXML(ctx context.Context) string {
	v, _ := s.GetString(ctx, KeySAMLMetadataXML)
	return v
}

// SetSAMLMetadataXML persists the pasted IdP metadata. "" clears it.
func (s *Service) SetSAMLMetadataXML(ctx context.Context, xml string) error {
	if err := s.SetString(ctx, KeySAMLMetadataXML, xml); err != nil {
		return fmt.Errorf("saving saml_metadata_xml: %w", err)
	}
	return nil
}

// GuestSubmissionEnabled returns whether unauthenticated ticket submission is allowed.
// For display only: a decision reads ReadGuestSubmission or ReadGuestSwitches, which
// return the read error.
func (s *Service) GuestSubmissionEnabled(ctx context.Context) bool {
	v, _ := s.GetBool(ctx, KeyGuestSubmissionEnabled)
	return v
}

// MCPEnabled reports whether the MCP endpoint answers. A setting with no row is on,
// so an install that never saw it is unchanged; only a stored false is off. A read
// that fails for any other reason (a database fault, a value that is not a
// boolean) is an error, not an answer: the caller must not read an outage as
// either "on" or "off".
func (s *Service) MCPEnabled(ctx context.Context) (bool, error) {
	v, err := s.GetBool(ctx, KeyMCPEnabled)
	if errors.Is(err, ErrSettingNotFound) {
		return true, nil
	}
	return v, err
}

// GuestAttachmentsEnabled reports whether a guest may attach files from the web
// page (#445). Off by default, upgrades included: before this setting a guest
// could upload through the API whenever guest submission was on, and that is
// now closed until an administrator opens it.
//
// It is only ever true while guest submission is on. Reading both here, rather
// than in each caller, is what makes "dependent on guest submission" a property
// of the setting and not something a handler has to remember.
func (s *Service) GuestAttachmentsEnabled(ctx context.Context) bool {
	if !s.GuestSubmissionEnabled(ctx) {
		return false
	}
	return s.GuestUploadsSwitch(ctx)
}

// GuestUploadsSwitch is guest_attachments_enabled alone. It governs the guest's
// own link, which reads it through GuestAttachmentsEnabled. A copy's upload,
// through its link or signed in, does not read it: it is governed by
// TicketCCAttachmentsEnabled (S8).
func (s *Service) GuestUploadsSwitch(ctx context.Context) bool {
	v, _ := s.GetBool(ctx, KeyGuestAttachmentsEnabled)
	return v
}

// UsersShowItems, GuestsShowTypes and GuestsShowItems are the stored values of
// the three #711 switches: off unless saved, upgrades included. They are not
// what a caller sees; that is catalogue.VisibleLevels, which combines them with
// guest submission and with each other. Nothing else should read them.
func (s *Service) UsersShowItems(ctx context.Context) bool {
	v, _ := s.GetBool(ctx, KeyUsersShowItems)
	return v
}

func (s *Service) GuestsShowTypes(ctx context.Context) bool {
	v, _ := s.GetBool(ctx, KeyGuestsShowTypes)
	return v
}

func (s *Service) GuestsShowItems(ctx context.Context) bool {
	v, _ := s.GetBool(ctx, KeyGuestsShowItems)
	return v
}

// GuestAttachmentMaxMB is a guest's per-file maximum in megabytes (#445), 1 to
// 100, 5 until an administrator says otherwise. Unset, unreadable or out of
// range reads as the default: a damaged row must not quietly lift the cap.
// The instance-wide attachment maximum (AttachmentMaxMB, #673) still applies on
// top; the handler takes the lower of the two.
func (s *Service) GuestAttachmentMaxMB(ctx context.Context) int {
	v, err := s.GetInt(ctx, KeyGuestAttachmentMaxMB)
	if err != nil || !ValidGuestAttachmentMaxMB(v) {
		return GuestAttachmentMaxMBDefault
	}
	return v
}

// AttachmentMaxMB is the instance-wide per-file maximum in megabytes (#673),
// 1 to 100, 25 by default. Unset, unreadable or out of range reads as the
// default: a damaged row must not quietly lift the limit or drop it to zero.
func (s *Service) AttachmentMaxMB(ctx context.Context) int {
	v, err := s.GetInt(ctx, KeyAttachmentMaxMB)
	if err != nil || !ValidAttachmentMaxMB(v) {
		return AttachmentMaxMBDefault
	}
	return v
}

// GuestAttachmentMaxPerTicket is the most files guests may attach to one ticket
// (#445), 1 to 50, 5 by default. Unset, unreadable or out of range reads as the
// default: a damaged row must not quietly lift the cap.
func (s *Service) GuestAttachmentMaxPerTicket(ctx context.Context) int {
	v, err := s.GetInt(ctx, KeyGuestAttachmentMaxPerTicket)
	if err != nil || !ValidGuestAttachmentMaxPerTicket(v) {
		return GuestAttachmentMaxPerTicketDefault
	}
	return v
}

// GuestAttachmentUploadsPerHour is how many uploads one guest link may make in
// an hour (#445), 1 to 30, 3 by default, with the same fallback.
func (s *Service) GuestAttachmentUploadsPerHour(ctx context.Context) int {
	v, err := s.GetInt(ctx, KeyGuestAttachmentUploadsPerHour)
	if err != nil || !ValidGuestAttachmentUploadsPerHour(v) {
		return GuestAttachmentUploadsPerHourDefault
	}
	return v
}

// GuestCCEnabled reports whether guests may be copy recipients while guest
// submission is off (1.3.0). Absent reads as off, so an upgrade changes nothing.
func (s *Service) GuestCCEnabled(ctx context.Context) bool {
	v, _ := s.GetBool(ctx, KeyGuestCCEnabled)
	return v
}

// TicketCCEnabled is the master switch for copy recipients of every kind.
// Absent reads as off.
func (s *Service) TicketCCEnabled(ctx context.Context) bool {
	v, _ := s.GetBool(ctx, KeyTicketCCEnabled)
	return v
}

// TicketCCAttachmentsEnabled is whether a copy recipient may upload files,
// through its own link or signed in. Absent reads as off, so an upgrade changes
// nothing.
func (s *Service) TicketCCAttachmentsEnabled(ctx context.Context) bool {
	v, _ := s.GetBool(ctx, KeyTicketCCAttachmentsEnabled)
	return v
}

// GuestSwitches are the five switches that decide what a guest link, a copy and a
// copy's mail may do, read together.
type GuestSwitches struct {
	Submission   bool // guest_submission_enabled
	GuestCC      bool // guest_cc_enabled
	TicketCC     bool // ticket_cc_enabled
	CCUploads    bool // ticket_cc_attachments_enabled
	GuestUploads bool // guest_attachments_enabled, the switch alone
}

// Position is the guest position the two guest switches give. See PositionOf.
func (g GuestSwitches) Position() GuestPosition { return PositionOf(g.Submission, g.GuestCC) }

// guestSwitchKeys are the keys ReadGuestSwitches reads, in one statement.
var guestSwitchKeys = []string{
	KeyGuestSubmissionEnabled, KeyGuestCCEnabled, KeyTicketCCEnabled,
	KeyTicketCCAttachmentsEnabled, KeyGuestAttachmentsEnabled,
}

// ReadGuestSubmission reads guest_submission_enabled alone, for the public guest
// routes that decide on it and nothing else (one key, not the batch). A key with
// no row, or a value that is not a boolean, is off. A read that fails is an error.
func (s *Service) ReadGuestSubmission(ctx context.Context) (bool, error) {
	raw, err := s.get(ctx, KeyGuestSubmissionEnabled)
	if errors.Is(err, ErrSettingNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading guest_submission_enabled: %w", err)
	}
	var v bool
	if json.Unmarshal(raw, &v) != nil {
		return false, nil
	}
	return v, nil
}

// ReadGuestSwitches reads the five guest switches together. A key with no row, or
// a value that is not a boolean, is off, as on every other path. A read that
// fails is an error, never "off": a decision that reads it must answer the fault.
func (s *Service) ReadGuestSwitches(ctx context.Context) (GuestSwitches, error) {
	snap, err := s.Snapshot(ctx, guestSwitchKeys...)
	if err != nil {
		return GuestSwitches{}, fmt.Errorf("reading the guest switches: %w", err)
	}
	return GuestSwitches{
		Submission:   snap.bool(ctx, KeyGuestSubmissionEnabled),
		GuestCC:      snap.bool(ctx, KeyGuestCCEnabled),
		TicketCC:     snap.bool(ctx, KeyTicketCCEnabled),
		CCUploads:    snap.bool(ctx, KeyTicketCCAttachmentsEnabled),
		GuestUploads: snap.bool(ctx, KeyGuestAttachmentsEnabled),
	}, nil
}

// TicketCCMaxPerTicket is the most CCs one ticket may hold, 1 to 25, 10 by
// default. Unset, unreadable or out of range reads as the default.
func (s *Service) TicketCCMaxPerTicket(ctx context.Context) int {
	v, err := s.GetInt(ctx, KeyTicketCCMaxPerTicket)
	if err != nil || !ValidTicketCCMaxPerTicket(v) {
		return TicketCCMaxPerTicketDefault
	}
	return v
}

// TicketCCAddsPerHour is how many CCs one person may add in an hour, 1 to 50,
// 10 by default, with the same fallback.
func (s *Service) TicketCCAddsPerHour(ctx context.Context) int {
	v, err := s.GetInt(ctx, KeyTicketCCAddsPerHour)
	if err != nil || !ValidTicketCCAddsPerHour(v) {
		return TicketCCAddsPerHourDefault
	}
	return v
}

// TicketCCNewPerAddressPerDay is how many times a requester may copy one new
// address across the help desk in a day, 1 to 20, 3 by default, with the same
// fallback.
func (s *Service) TicketCCNewPerAddressPerDay(ctx context.Context) int {
	v, err := s.GetInt(ctx, KeyTicketCCNewPerAddressPerDay)
	if err != nil || !ValidTicketCCNewPerAddressPerDay(v) {
		return TicketCCNewPerAddressPerDayDefault
	}
	return v
}

// TicketCCGuestAddsPerDay is how many copies the whole guest side may add in a
// day, 4 to 1000, 100 by default, with the same fallback.
func (s *Service) TicketCCGuestAddsPerDay(ctx context.Context) int {
	v, err := s.GetInt(ctx, KeyTicketCCGuestAddsPerDay)
	if err != nil || !ValidTicketCCGuestAddsPerDay(v) {
		return TicketCCGuestAddsPerDayDefault
	}
	return v
}

// GuestPosition is the one answer to "what may a guest do here" (1.3.0). Guest
// submission implies CC links; copy recipients only is the position where guests
// may be copied and use their links but may not file tickets.
type GuestPosition string

const (
	GuestPositionOff        GuestPosition = "off"
	GuestPositionCopyOnly   GuestPosition = "copy_recipients_only"
	GuestPositionSubmission GuestPosition = "guest_submission"
)

// PositionOf derives the guest position from the two switches. It is the only
// place that reads the pair: every caller asks for the position, not the switches.
func PositionOf(submission, guestCC bool) GuestPosition {
	switch {
	case submission:
		return GuestPositionSubmission
	case guestCC:
		return GuestPositionCopyOnly
	default:
		return GuestPositionOff
	}
}

// CopyReachOf is how far a copy reaches under the copy switch and the position.
func CopyReachOf(ticketCC bool, pos GuestPosition) viewer.CopyReach {
	switch {
	case !ticketCC || pos == GuestPositionOff:
		return viewer.CopyReachNone
	case pos == GuestPositionCopyOnly:
		return viewer.CopyReachAccountTickets
	}
	return viewer.CopyReachAll
}

// TicketPrefix returns the configured tracking-number prefix, falling back to
// the default when unset or invalid.
func (s *Service) TicketPrefix(ctx context.Context) string {
	v, _ := s.GetString(ctx, KeyTicketPrefix)
	if ticket.ValidateTrackingPrefix(v) != nil {
		return ticket.DefaultTrackingPrefix
	}
	return v
}

// ManyGetter is what a Store implements to read several settings in one
// statement (Service.Snapshot). It is optional, as SPPairStore is: a Store
// without it is read key by key. The map holds the keys that have a row and
// only those.
type ManyGetter interface {
	GetMany(ctx context.Context, keys []string) (map[string][]byte, error)
}

// Snapshot is a handful of settings read together, for the caller that asks the
// same few questions many times in one request (the request viewer). It answers
// exactly as the Service's own readers do: a key with no row, or one that does
// not parse, is off. It satisfies catalogue.Settings.
//
// A key the snapshot was not asked for is read from the store on demand, so a
// forgotten key costs a read and is never wrongly answered "off".
type Snapshot struct {
	svc  *Service
	vals map[string][]byte // every key asked for; a key with no row maps to nil
}

// Snapshot reads keys in one statement when the store can (ManyGetter), else
// one read per key. A read that fails is an error on either path; it is not
// "every setting is off". The one exception is a key with no row
// (ErrSettingNotFound), which is the setting's default, off.
func (s *Service) Snapshot(ctx context.Context, keys ...string) (Snapshot, error) {
	vals := make(map[string][]byte, len(keys))
	if mg, ok := s.store.(ManyGetter); ok {
		got, err := mg.GetMany(ctx, keys)
		if err != nil {
			return Snapshot{}, fmt.Errorf("reading settings: %w", err)
		}
		for _, k := range keys {
			vals[k] = got[k]
		}
		return Snapshot{svc: s, vals: vals}, nil
	}
	for _, k := range keys {
		raw, err := s.get(ctx, k)
		if err != nil {
			if !errors.Is(err, ErrSettingNotFound) {
				return Snapshot{}, fmt.Errorf("reading setting %q: %w", k, err)
			}
			raw = nil
		}
		vals[k] = raw
	}
	return Snapshot{svc: s, vals: vals}, nil
}

func (n Snapshot) bool(ctx context.Context, key string) bool {
	raw, asked := n.vals[key]
	if !asked {
		if n.svc == nil {
			return false // the zero Snapshot: nothing was read, so nothing is on
		}
		v, _ := n.svc.GetBool(ctx, key)
		return v
	}
	var v bool
	if raw == nil || json.Unmarshal(raw, &v) != nil {
		return false
	}
	return v
}

// GuestSubmissionEnabled, GuestsShowTypes, GuestsShowItems and UsersShowItems
// are the stored values catalogue.VisibleLevels combines.
func (n Snapshot) GuestSubmissionEnabled(ctx context.Context) bool {
	return n.bool(ctx, KeyGuestSubmissionEnabled)
}
func (n Snapshot) GuestsShowTypes(ctx context.Context) bool { return n.bool(ctx, KeyGuestsShowTypes) }
func (n Snapshot) GuestsShowItems(ctx context.Context) bool { return n.bool(ctx, KeyGuestsShowItems) }
func (n Snapshot) UsersShowItems(ctx context.Context) bool  { return n.bool(ctx, KeyUsersShowItems) }
func (n Snapshot) TicketCCEnabled(ctx context.Context) bool { return n.bool(ctx, KeyTicketCCEnabled) }

// CopyReach is CopyReachOf from the snapshot.
func (n Snapshot) CopyReach(ctx context.Context) viewer.CopyReach {
	return CopyReachOf(n.TicketCCEnabled(ctx),
		PositionOf(n.GuestSubmissionEnabled(ctx), n.bool(ctx, KeyGuestCCEnabled)))
}

func (n Snapshot) TicketCCAttachmentsEnabled(ctx context.Context) bool {
	return n.bool(ctx, KeyTicketCCAttachmentsEnabled)
}

// TicketScopeEnforced is Service.TicketScopeEnforced from the snapshot: no row
// is off, and a stored value that does not parse is on.
func (n Snapshot) TicketScopeEnforced(ctx context.Context) bool {
	raw, asked := n.vals[KeyTicketScopeEnforced]
	if !asked {
		if n.svc == nil {
			return false
		}
		return n.svc.TicketScopeEnforced(ctx)
	}
	if raw == nil {
		return false
	}
	return scopeEnforcedFrom(raw)
}

// scopeEnforcedFrom reads a stored ticket_scope_enforced. Off lifts the
// boundary that keeps staff to their groups, so a value that is not a boolean
// (damaged, hand-edited, null) reads as ON: failing closed costs staff some
// tickets until somebody fixes the row, failing open shows them all.
func scopeEnforcedFrom(raw []byte) bool {
	var v *bool
	if json.Unmarshal(raw, &v) != nil || v == nil {
		return true
	}
	return *v
}

// TicketScopeEnforced reports whether staff ticket visibility is limited to
// their group scope.
//
// Defaults to false, and deliberately so. DESIGN.md specifies scoped
// visibility, but no release ever implemented it, so every existing instance
// has staff who can see every ticket. Turning that on during an upgrade would
// hide tickets out from under people mid-conversation; an admin switches it on
// once groups are configured.
//
// No row, or a row that cannot be read, is off. A row that is there and is not a
// boolean is on (scopeEnforcedFrom): the one setting where a damaged value fails
// closed.
func (s *Service) TicketScopeEnforced(ctx context.Context) bool {
	raw, err := s.get(ctx, KeyTicketScopeEnforced)
	if err != nil {
		return false
	}
	return scopeEnforcedFrom(raw)
}

// AvailableQueueRoles returns the roles listed in available_queue_roles. A
// missing or damaged row reads as none.
func (s *Service) AvailableQueueRoles(ctx context.Context) []string {
	raw, err := s.get(ctx, KeyAvailableQueueRoles)
	if err != nil {
		return nil
	}
	var roles []string
	if err := json.Unmarshal(raw, &roles); err != nil {
		return nil
	}
	return roles
}

// AvailableQueueAllowed reports whether role may open the Available view. An
// administrator always may; staff may only when the setting lists them.
func (s *Service) AvailableQueueAllowed(ctx context.Context, role string) bool {
	if role == "admin" {
		return true
	}
	return role == "staff" && slices.Contains(s.AvailableQueueRoles(ctx), "staff")
}

// StaffCanViewTicketChangeHistory returns whether staff may see the
// field-level before/after diff on an audit entry, on top of the
// action/actor/timestamp every staff member already sees. Off by default.
func (s *Service) StaffCanViewTicketChangeHistory(ctx context.Context) bool {
	v, _ := s.GetBool(ctx, KeyStaffCanViewTicketChangeHistory)
	return v
}

// StaffCanViewFollowAudit returns whether staff may see the entries recording
// who followed and unfollowed a ticket (#441). Off by default; administrators
// always see them and requesters never do.
func (s *Service) StaffCanViewFollowAudit(ctx context.Context) bool {
	v, _ := s.GetBool(ctx, KeyStaffCanViewFollowAudit)
	return v
}

// StaffCanCreateAPIKeys returns whether staff may create their own API keys
// (#450). Off by default. Administrators do not consult it, and a requester is
// refused whatever it says. Turning it off does not touch keys that already
// exist: it stops new ones being made.
func (s *Service) StaffCanCreateAPIKeys(ctx context.Context) bool {
	v, _ := s.GetBool(ctx, KeyStaffCanCreateAPIKeys)
	return v
}

// MCPConnectionsEnabled returns whether people may connect AI assistants with
// OAuth. Absent is off: an upgraded install has no row, and a feature that
// hands out credentials must not start by itself. A row that is damaged or
// cannot be read is off too. This is the setting alone; the server also needs a
// usable BASE_URL and MCP itself on (Server.connectionsEffective).
func (s *Service) MCPConnectionsEnabled(ctx context.Context) bool {
	v, _ := s.ReadMCPConnectionsEnabled(ctx)
	return v
}

// ReadMCPConnectionsEnabled is MCPConnectionsEnabled that says when it could not
// read: absent is off with no error, and a read that fails or a value that is not
// a boolean is off with the error. The /mcp path uses it, because there a
// fault must be answered as a fault and not as "off".
func (s *Service) ReadMCPConnectionsEnabled(ctx context.Context) (bool, error) {
	v, err := s.GetBool(ctx, KeyMCPConnectionsEnabled)
	if errors.Is(err, ErrSettingNotFound) {
		return false, nil
	}
	return v, err
}

// MCPConnectionRedirectHosts returns the stored allow-list of places an
// assistant may be sent back to, as the raw JSON written. present is false when
// there is no row, which means no restriction. A read fault is an error and is
// never reported as absent, so the caller can fail closed: an unreadable
// restriction must not become no restriction.
func (s *Service) MCPConnectionRedirectHosts(ctx context.Context) (raw []byte, present bool, err error) {
	raw, err = s.get(ctx, KeyMCPConnectionRedirectHosts)
	if errors.Is(err, ErrSettingNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("reading %s: %w", KeyMCPConnectionRedirectHosts, err)
	}
	return raw, true, nil
}

// APIKeyMaxLifetimeYears is the display form of ReadAPIKeyMaxLifetimeYears: the
// limit, or the default when the read fails. Key creation reads the erroring
// form.
func (s *Service) APIKeyMaxLifetimeYears(ctx context.Context) int {
	v, err := s.ReadAPIKeyMaxLifetimeYears(ctx)
	if err != nil {
		return APIKeyMaxLifetimeDefault
	}
	return v
}

// ReadAPIKeyMaxLifetimeYears is the longest a new API key may live, in years (1
// to 5), or APIKeyNoLimit (#450), for the decision made when a key is created.
// No row, a value that does not parse and one out of range read as the default
// of 2, so a damaged row does not quietly lift the cap. A read that FAILS is an
// error, never the default: that can be longer than the limit an administrator
// set.
func (s *Service) ReadAPIKeyMaxLifetimeYears(ctx context.Context) (int, error) {
	raw, err := s.get(ctx, KeyAPIKeyMaxLifetimeYears)
	if errors.Is(err, ErrSettingNotFound) {
		return APIKeyMaxLifetimeDefault, nil
	}
	if err != nil {
		return 0, fmt.Errorf("reading %s: %w", KeyAPIKeyMaxLifetimeYears, err)
	}
	var v int
	if json.Unmarshal(raw, &v) != nil || !ValidAPIKeyMaxLifetime(v) {
		return APIKeyMaxLifetimeDefault, nil
	}
	return v, nil
}

// AuditRetentionDays returns the audit-log retention window in days, or
// AuditRetentionForever when entries are kept indefinitely.
//
// Unset means forever, and that is the important part. Every release before
// this one kept the audit log for good, because nothing pruned it — so a
// default that prunes would delete history on upgrade from a file the
// operator never edited, which is exactly the shape CLAUDE.md's "existing
// behaviour must not change" rule exists to stop. An audit log is also the
// worst thing in the system to shorten by accident: it is the record you
// reach for after something has already gone wrong, and it cannot be
// reconstructed.
//
// So pruning is opt-in. An operator who wants a window sets one; an operator
// who does nothing keeps what they have always had.
//
// A negative value, or one that cannot be read, is also forever. This is a
// safe fallback, not a refusal, in the direction that loses nothing: a
// misconfigured retention setting should fail towards keeping evidence, never
// towards destroying it.
func (s *Service) AuditRetentionDays(ctx context.Context) int {
	v, err := s.GetInt(ctx, KeyAuditRetentionDays)
	if err != nil || v <= 0 {
		return AuditRetentionForever
	}
	// Clamped here as well as at the handler. A value large enough to wrap
	// AddDate turns the sweep's cutoff into a future date and deletes the
	// whole log — the opposite of what somebody typing a huge number means —
	// and the handler is not the only way a row can get into the table. The
	// invariant this function is documented to hold is that a misconfigured
	// value never destroys evidence; without this clamp that was true at the
	// bottom of the range and false at the top.
	if v > AuditRetentionMaxDays {
		return AuditRetentionMaxDays
	}
	return v
}

// PasswordRehashGraceDays returns N, the days an account may stay on a password
// hash below the current cost. Unset, unreadable or out of range is the
// default: an unreadable row must neither refuse everyone now nor never.
func (s *Service) PasswordRehashGraceDays(ctx context.Context) int {
	v, err := s.GetInt(ctx, KeyPasswordRehashGraceDays)
	if err != nil || v < PasswordRehashGraceMin || v > PasswordRehashGraceMax {
		return PasswordRehashGraceDefault
	}
	return v
}

// PasswordRehashDeadline is when sign-in starts refusing hashes below the
// current cost: the recorded first run of 1.3.0 plus N days. It reports false
// when no start is recorded or it cannot be read, in which case nothing is
// refused. Failing open is deliberate: the alternative is locking everyone out
// over a damaged row. Implements user.PasswordExpiry.
func (s *Service) PasswordRehashDeadline(ctx context.Context) (time.Time, bool) {
	raw, err := s.GetString(ctx, KeyPasswordRehashStartedAt)
	if err != nil {
		return time.Time{}, false
	}
	started, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, false
	}
	return started.AddDate(0, 0, s.PasswordRehashGraceDays(ctx)), true
}

// SLAEnabled returns whether SLA tracking is active, and any error reading
// the underlying setting.
//
// Unlike every other *Enabled helper on this Service, the read failure is
// returned rather than swallowed: a caller here gates whether SLA facts
// (first_response_at, resolved_at) get recorded at all, and CLAUDE.md keeps
// logging out of domain code, so the caller — cmd/server's gatedSLA, or the
// handler in internal/server/ticket_view.go — is where a transient read
// failure can actually be reported instead of silently defaulting to
// "disabled" with nothing to explain why. See #216.
func (s *Service) SLAEnabled(ctx context.Context) (bool, error) {
	return s.GetBool(ctx, KeySLAEnabled)
}

// SLAAlertsEnabled returns whether the SLA sweep announces what it stamps
// (#670), and any error reading the setting. The error is returned for the
// reason SLAEnabled's is: the sweep skips its tick on a failed read rather than
// stamp crossings silently, and logging belongs to the caller.
func (s *Service) SLAAlertsEnabled(ctx context.Context) (bool, error) {
	return s.GetBool(ctx, KeySLAAlertsEnabled)
}

// MFAEnabled returns whether MFA is available.
func (s *Service) MFAEnabled(ctx context.Context) bool {
	v, _ := s.GetBool(ctx, KeyMFAEnabled)
	return v
}

// ReadMFAEnforcedRoles is MFAEnforcedRoles for a decision: a read that fails
// is an error.
func (s *Service) ReadMFAEnforcedRoles(ctx context.Context) ([]string, error) {
	return s.readList(ctx, KeyMFAEnforcedRoles)
}

// PasskeyRequiredRoles returns the roles (as lowercase strings) whose members
// must finish every sign-in with a passkey (#616c). A missing or damaged row
// reads as no roles.
func (s *Service) PasskeyRequiredRoles(ctx context.Context) []string {
	raw, err := s.get(ctx, KeyPasskeyRequiredRoles)
	if err != nil {
		return nil
	}
	var roles []string
	if err := json.Unmarshal(raw, &roles); err != nil {
		return nil
	}
	return roles
}

// PasskeyRequiredFor returns true when MFA is globally enabled AND the role is
// in the passkey-required list. Like the enforced list it is inert while
// mfa_enabled is off. It does not know whether passkeys can be used on this
// server (#494); the caller combines the two.
func (s *Service) PasskeyRequiredFor(ctx context.Context, role string) (bool, error) {
	on, err := s.readFlag(ctx, KeyMFAEnabled)
	if err != nil || !on {
		return false, err
	}
	passkey, err := s.readList(ctx, KeyPasskeyRequiredRoles)
	if err != nil {
		return false, err
	}
	return slices.Contains(passkey, role), nil
}

// MFARequiredFor returns true when MFA is globally enabled AND the given role
// is in the enforced-roles list or the passkey-required list: a role that must
// use a passkey is a role whose MFA is enforced, and that is decided here, when
// the settings are read, rather than by writing one list on behalf of the
// other.
func (s *Service) MFARequiredFor(ctx context.Context, role string) (bool, error) {
	on, err := s.readFlag(ctx, KeyMFAEnabled)
	if err != nil || !on {
		return false, err
	}
	enforced, err := s.readList(ctx, KeyMFAEnforcedRoles)
	if err != nil {
		return false, err
	}
	passkey, err := s.readList(ctx, KeyPasskeyRequiredRoles)
	if err != nil {
		return false, err
	}
	return slices.Contains(enforced, role) || slices.Contains(passkey, role), nil
}

// ReopenTargetStatusName returns the name of the status tickets are moved to
// when reopened, defaulting to "New".
func (s *Service) ReopenTargetStatusName(ctx context.Context) string {
	v, err := s.GetString(ctx, KeyReopenTargetStatusName)
	if err != nil {
		return "New"
	}
	return v
}

// ClosedReopenPolicy returns the closed_reopen_policy setting: "off",
// "admin" or "staff_admin" (the values are ticket.ReopenPolicy*). Read on every
// call, never cached, because the ticket service decides a force-reopen with it
// on the locked row. Unset, unreadable or unrecognised is "off" — Closed stays
// terminal — never a permissive value.
func (s *Service) ClosedReopenPolicy(ctx context.Context) string {
	v, err := s.GetString(ctx, KeyClosedReopenPolicy)
	if err != nil {
		return "off"
	}
	switch v {
	case "admin", "staff_admin":
		return v
	}
	return "off"
}

// Requester-name masking values (#362).
const (
	MaskRequesterNamesAdminLog   = "admin_log"
	MaskRequesterNamesTicketLog  = "ticket_log"
	MaskRequesterNamesEverywhere = "everywhere"
)

// ValidMaskRequesterNames reports whether v is one of the three values.
func ValidMaskRequesterNames(v string) bool {
	switch v {
	case MaskRequesterNamesAdminLog, MaskRequesterNamesTicketLog, MaskRequesterNamesEverywhere:
		return true
	}
	return false
}

// AuditMaskRequesterNames returns where audit views mask requester names.
// Unset, unreadable or unrecognised is "everywhere", the most masking: a
// typo or a damaged row must never show requester names.
func (s *Service) AuditMaskRequesterNames(ctx context.Context) string {
	v, err := s.GetString(ctx, KeyAuditMaskRequesterNames)
	if err != nil || !ValidMaskRequesterNames(v) {
		return MaskRequesterNamesEverywhere
	}
	return v
}

// DefaultSiteName is the site name until an administrator sets one.
const DefaultSiteName = "Go Help Desk"

// ErrSettingNotFound is what a Store's Get wraps when the key has no row: the
// setting is unset, which is not a fault. Any other error from Get is.
var ErrSettingNotFound = errors.New("setting not set")

// ErrSecretUnreadable is what a Store's Get wraps when a secret setting is
// stored but does not open: the value was damaged, moved, or sealed under
// another SESSION_SECRET. It is not unset. Callers read it as unset, and the
// settings warnings say why.
var ErrSecretUnreadable = errors.New("secret setting cannot be read")

// ErrSecretKeyMissing is what a Store refuses with when it has no key to seal a
// secret setting with, so the value is not written in clear.
var ErrSecretKeyMissing = errors.New("no key to seal a secret setting with")

// SiteName returns the configured site name, trimmed, defaulting to
// "Go Help Desk" when it is unset, blank or unreadable.
func (s *Service) SiteName(ctx context.Context) string {
	name, _, _ := s.SiteNames(ctx)
	return name
}

// SiteShortNameMaxRunes is the longest home screen name accepted. Phones show
// about twelve characters and cut the rest; thirty is the hard limit, twelve a
// warning the settings page gives.
const SiteShortNameMaxRunes = 30

// ValidSiteShortName reports whether v may be stored as the home screen name:
// at most SiteShortNameMaxRunes characters once trimmed, and none that draws
// nothing or moves the text: control characters, format characters (a
// right-to-left override, a zero-width space, a byte order mark) and line or
// paragraph separators (U+2028, U+2029). Empty is valid and means "use the site
// name".
func ValidSiteShortName(v string) error {
	v = strings.TrimSpace(v)
	if utf8.RuneCountInString(v) > SiteShortNameMaxRunes {
		return fmt.Errorf("the home screen name is longer than %d characters", SiteShortNameMaxRunes)
	}
	if HasInvisible(v) {
		return errors.New("the home screen name contains a control or invisible character")
	}
	return nil
}

// HasInvisible reports whether a name holds a control, format, line-separator or
// paragraph-separator character.
func HasInvisible(v string) bool {
	return strings.ContainsFunc(v, func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)
	})
}

// SiteNames reads the site name and the home screen name (what a phone prints
// under the icon: the short name when there is one, else the site name) in one
// place, for the page shell and the manifest. It always answers with names a
// page can print: the defaults stand in for anything unset, blank or unreadable.
// err is for the caller to log, and is not set for an unset key, which is normal.
func (s *Service) SiteNames(ctx context.Context) (name, home string, err error) {
	read := func(key string) (string, error) {
		v, err := s.GetString(ctx, key)
		if errors.Is(err, ErrSettingNotFound) {
			return "", nil
		}
		return strings.TrimSpace(v), err
	}
	name, nameErr := read(KeySiteName)
	short, shortErr := read(KeySiteShortName)
	if name == "" {
		name = DefaultSiteName
	}
	if home = short; home == "" {
		home = name
	}
	return name, home, errors.Join(nameErr, shortErr)
}

// logoPath is the route the logo upload serves from, and the only place a
// stored logo URL may point.
const logoPath = "/api/v1/logo"

// SiteLogoURL returns the stored logo URL when it is the upload's own path
// (/api/v1/logo, optionally followed by a query), and "" otherwise: unset, or a
// value an earlier release accepted, which could be any https URL (the content
// security policy blocks it) or a path that only looks local.
//
// The upload is the only writer and stores "/api/v1/logo?v=<time>", so the rule
// is that shape and nothing wider. A looser "a path on this site" rule is not
// safe: a browser deletes every tab, line feed and carriage return from a URL
// before parsing it, so "/\t/evil.example" is "//evil.example", and it reads
// a backslash as a slash. Any control byte, DEL or backslash is refused.
func (s *Service) SiteLogoURL(ctx context.Context) string {
	v, _ := s.GetString(ctx, KeySiteLogoURL)
	rest, ok := strings.CutPrefix(v, logoPath)
	if !ok || (rest != "" && rest[0] != '?') {
		return ""
	}
	for i := 0; i < len(v); i++ {
		if v[i] < 0x20 || v[i] == 0x7f || v[i] == '\\' {
			return ""
		}
	}
	return v
}

// AllowedEmailDomains returns the list of permitted email domains, for display
// (signup status). Empty means unrestricted. A decision reads
// ReadAllowedEmailDomains, which answers an error for a read that fails.
func (s *Service) AllowedEmailDomains(ctx context.Context) []string {
	domains, _ := s.ReadAllowedEmailDomains(ctx)
	return domains
}

// ReadAllowedEmailDomains is AllowedEmailDomains for a decision: a read that
// fails is an error, never "unrestricted".
func (s *Service) ReadAllowedEmailDomains(ctx context.Context) ([]string, error) {
	return s.readList(ctx, KeyAllowedEmailDomains)
}

// ReadTrustedNetworks is the trusted_networks list as it was saved.
func (s *Service) ReadTrustedNetworks(ctx context.Context) ([]string, error) {
	return s.readList(ctx, KeyTrustedNetworks)
}

// SelfSignupEnabled returns whether the self-service signup page is enabled.
func (s *Service) SelfSignupEnabled(ctx context.Context) bool {
	v, _ := s.GetBool(ctx, KeySelfSignupEnabled)
	return v
}

// ReadSelfSignupEnabled is SelfSignupEnabled for a decision about an account: a
// read that fails is an error, not "off".
func (s *Service) ReadSelfSignupEnabled(ctx context.Context) (bool, error) {
	return s.readFlag(ctx, KeySelfSignupEnabled)
}

// ReadOpenRegistrationEnabled is OpenRegistrationEnabled for a decision about
// an account: a read that fails is an error, not "off".
func (s *Service) ReadOpenRegistrationEnabled(ctx context.Context) (bool, error) {
	return s.readFlag(ctx, KeyOpenRegistrationEnabled)
}

// OpenRegistrationEnabled returns whether signup is allowed without a domain restriction.
func (s *Service) OpenRegistrationEnabled(ctx context.Context) bool {
	v, _ := s.GetBool(ctx, KeyOpenRegistrationEnabled)
	return v
}

// ListAll returns all settings as raw JSON map.
func (s *Service) ListAll(ctx context.Context) (map[string][]byte, error) {
	return s.store.List(ctx)
}

// GetRaw returns the stored JSON for a key, or an error when there is none.
func (s *Service) GetRaw(ctx context.Context, key string) ([]byte, error) {
	return s.get(ctx, key)
}

// SetRaw persists a raw JSON value for the given key.
func (s *Service) SetRaw(ctx context.Context, key string, value []byte) error {
	return s.store.Set(ctx, key, value)
}

// SetRawMany persists raw JSON values for several keys, all or none. actor is
// who the audit entry for a changed security setting names.
func (s *Service) SetRawMany(ctx context.Context, actor *uuid.UUID, values map[string]json.RawMessage) error {
	out := make(map[string][]byte, len(values))
	for k, v := range values {
		out[k] = v
	}
	return s.save(ctx, actor, out)
}

// The entry for a changed security setting: one id for all of them, derived
// like the other settings' (server.settingEntityID).
const auditActionSecuritySettingsChanged = "security_settings_changed"

var SecuritySettingsEntityID = uuid.NewSHA1(uuid.NameSpaceOID, []byte("setting:security_settings"))

// save writes a settings change. A change to a step-up setting is recorded in
// the same write, by setting name only: several are secrets, and no value, old
// or new, belongs in the log.
//
// The stored values are read before the write, outside its transaction, so two
// saves at the same instant may each compare with the older value.
func (s *Service) save(ctx context.Context, actor *uuid.UUID, values map[string][]byte) error {
	return s.saveKeepingLinks(ctx, actor, LinksKept{}, values)
}

func (s *Service) saveKeepingLinks(ctx context.Context, actor *uuid.UUID, kept LinksKept, values map[string][]byte) error {
	var keys []string
	for _, k := range StepUpKeys() { // sorted
		if _, ok := values[k]; ok {
			keys = append(keys, k)
		}
	}
	var changed []string
	if len(keys) > 0 {
		stored, err := s.Snapshot(ctx, keys...)
		if err != nil {
			return err
		}
		for _, k := range keys {
			if !sameJSON(stored.vals[k], values[k]) {
				changed = append(changed, k)
			}
		}
	}
	var entry *audit.Entry
	if len(changed) > 0 {
		entry = &audit.Entry{
			ID: uuid.New(), ActorID: actor, EntityType: "setting",
			EntityID: SecuritySettingsEntityID, Action: auditActionSecuritySettingsChanged,
			// One string: the audit view drops lists.
			After:     map[string]any{"changed_settings": strings.Join(changed, ", ")},
			CreatedAt: time.Now(),
		}
	}
	if kept.From == "" || kept.From == kept.To {
		return s.store.SetMany(ctx, values, entry)
	}
	w, ok := s.store.(LinkKeeper)
	if !ok {
		return errors.New("the settings store cannot move single sign-on links")
	}
	return w.SetManyKeepingLinks(ctx, values, entry, kept, audit.Entry{
		ID: uuid.New(), ActorID: actor, EntityType: "setting",
		EntityID: SecuritySettingsEntityID, Action: "sso_links_kept",
		After: map[string]any{"auth": kept.Protocol}, CreatedAt: time.Now(),
	})
}

// sameJSON compares decoded values, because jsonb reformats what it stores.
// A missing or undecodable side (no row, a secret that does not open) differs.
func sameJSON(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// AutoAssignGroupID returns the configured auto-assign group, or nil if not set.
func (s *Service) AutoAssignGroupID(ctx context.Context) *uuid.UUID {
	v, err := s.GetString(ctx, KeyAutoAssignGroupID)
	if err != nil || v == "" {
		return nil
	}
	id, err := uuid.Parse(v)
	if err != nil {
		return nil
	}
	return &id
}

// AutoAssignUserIDs returns the configured round-robin user list, or nil if not set.
func (s *Service) AutoAssignUserIDs(ctx context.Context) []uuid.UUID {
	raw, err := s.get(ctx, KeyAutoAssignUserIDs)
	if err != nil {
		return nil
	}
	var strs []string
	if err := json.Unmarshal(raw, &strs); err != nil {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(strs))
	for _, str := range strs {
		if id, err := uuid.Parse(str); err == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

// AttachmentScanPolicy decides what an unscannable upload means.
//
// Defaults to "required" wherever a scanner address exists, and "off" where
// none does. That default is the whole point of the setting: configuring a
// scanner and then accepting files it could not look at is not a position
// anyone holds deliberately, and the previous behaviour — accept everything,
// log a warning — was that position by accident.
//
// An unrecognised stored value falls back the same way rather than being
// treated as "off", so a typo cannot silently disable scanning.
func (s *Service) AttachmentScanPolicy(ctx context.Context, addrConfigured bool) attachment.ScanPolicy {
	p, err := s.ReadAttachmentScanPolicy(ctx, addrConfigured)
	if err != nil {
		// Display only: the derived default, as before the erroring reader
		// existed, so the scan status keeps its branch. Uploads still refuse
		// through ReadAttachmentScanPolicy.
		if addrConfigured {
			return attachment.ScanPolicyRequired
		}
		return attachment.ScanPolicyOff
	}
	return p
}

// ReadAttachmentScanPolicy is AttachmentScanPolicy for the decision made when
// an upload is scanned. A read that FAILS is an error, never the derived
// default: with no scanner address that default is "off", and a saved
// "required" would then store the file unscanned.
func (s *Service) ReadAttachmentScanPolicy(ctx context.Context, addrConfigured bool) (attachment.ScanPolicy, error) {
	raw, err := s.get(ctx, KeyAttachmentScanPolicy)
	if err != nil && !errors.Is(err, ErrSettingNotFound) {
		return "", fmt.Errorf("reading %s: %w", KeyAttachmentScanPolicy, err)
	}
	var v string
	if err == nil {
		_ = json.Unmarshal(raw, &v)
	}
	if attachment.ValidScanPolicy(v) {
		return attachment.ScanPolicy(v), nil
	}
	if addrConfigured {
		return attachment.ScanPolicyRequired, nil
	}
	return attachment.ScanPolicyOff, nil
}

// AttachmentScanPolicyExplicit reports whether an administrator has saved a
// scan policy. Absent and invalid values both mean no: neither is a choice,
// and AttachmentScanPolicy derives a default for each.
func (s *Service) AttachmentScanPolicyExplicit(ctx context.Context) bool {
	v, _ := s.GetString(ctx, KeyAttachmentScanPolicy)
	return attachment.ValidScanPolicy(v)
}

// AttachmentScanAddress is the operator's override for where the scanner
// lives, empty when the environment value should stand.
//
// Follows the same shape as SAML and the rest: the environment sets what the
// instance starts with, and a saved setting takes precedence.
func (s *Service) AttachmentScanAddress(ctx context.Context) string {
	v, _ := s.ReadAttachmentScanAddress(ctx)
	return v
}

// ReadAttachmentScanAddress is AttachmentScanAddress for the decision made when
// an upload is scanned. No row, and a value that is not a string, read as no
// address (the environment's stands). A read that FAILS is an error: with no
// address the default policy is off, so a fault must not store a file unscanned.
func (s *Service) ReadAttachmentScanAddress(ctx context.Context) (string, error) {
	raw, err := s.get(ctx, KeyAttachmentScanAddress)
	if errors.Is(err, ErrSettingNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", KeyAttachmentScanAddress, err)
	}
	var v string
	if json.Unmarshal(raw, &v) != nil {
		return "", nil
	}
	return strings.TrimSpace(v), nil
}

// DefaultAllowedTypes is what an instance accepts as an attachment when the
// operator has never said otherwise.
//
// It is exactly the set that was hard-coded in the upload handler before this
// setting existed, neither trimmed to look safer nor extended from memory: an
// instance that upgrades and never touches the setting must accept precisely
// what it accepted before. The extension-to-MIME map in the server package
// still needs an entry for every extension here.
func DefaultAllowedTypes() []string {
	return []string{".pdf", ".docx", ".xlsx", ".txt", ".log", ".jpg", ".jpeg", ".png", ".bmp"}
}

// AllowedTypes is what this instance accepts as an attachment, as a set of
// lowercase extensions with the leading dot, ready for a membership test.
//
// It stopped being a security boundary when every download became
// application/octet-stream with an attachment disposition and nothing is
// rendered (#165 step 1). What is left is a policy choice about what a
// deployment is willing to hold, which belongs to the operator: an IT team
// triaging a suspicious .exe has a real reason to attach one, and a deployment
// that wants PDF and nothing else has an equally real reason to say so.
//
// An absent, null or unparseable value means unset and falls back to the
// default. An empty array does not: it is an operator saying this instance
// takes no attachments at all, which is a legitimate choice.
func (s *Service) AllowedTypes(ctx context.Context) map[string]bool {
	list := DefaultAllowedTypes()
	if raw, err := s.get(ctx, KeyAttachmentAllowedTypes); err == nil {
		var stored []string
		if err := json.Unmarshal(raw, &stored); err == nil && stored != nil {
			list = stored
		}
	}

	set := make(map[string]bool, len(list)+1)
	for _, ext := range list {
		ext = strings.ToLower(strings.TrimSpace(ext))
		set[ext] = true
		// .jpg and .jpeg name one format, so allowing either allows both —
		// the same normalisation attachment.IsMismatch applies, for the same
		// reason. An operator who writes ".jpg" means JPEG images, and being
		// surprised that ".jpeg" also works is a far smaller problem than
		// being surprised that it does not, which reads as a broken setting.
		switch ext {
		case ".jpg":
			set[".jpeg"] = true
		case ".jpeg":
			set[".jpg"] = true
		}
	}
	return set
}

// InfectedHandling decides what happens to an upload the scanner identified as
// malicious: InfectedHandlingRefuse or InfectedHandlingQuarantine.
//
// Defaults to "refuse", which is what every instance that upgrades into this
// feature has. An ordinary help desk fielding printer problems should not
// start storing malware because nobody said otherwise; an operator who wants
// it should have said so.
//
// An unrecognised stored value falls back to "refuse" as well, never to
// "quarantine" — the same rule as the scan policy, and here the value being
// misread decides whether malware is written to disk.
//
// It only ever decides what to do with a verdict the scanner actually
// returned. With the scan policy "off", or the scanner unreachable under
// "permissive", nothing is ever identified as infected and this setting does
// nothing at all.
// ReputationEnabled reports whether this instance asks the named provider
// about quarantined attachment hashes.
//
// False for every provider by default, and false for a name this build does
// not know. All four off is a supported configuration and not a broken one:
// it means attachments are judged by this instance's own scanner alone, which
// is a complete answer and the deliberate choice of an operator who cannot
// send customer file hashes to a third party.
//
// Whether the provider can actually run is a second question — a commercial
// one still needs its key — and it is asked by reputation.CanLookup. The
// settings endpoint refuses the combination that makes the two disagree, so
// "enabled and silently doing nothing" is not a state an operator can reach
// through the API.
func (s *Service) ReputationEnabled(ctx context.Context, provider string) bool {
	enabledKey, _, ok := ReputationSettingKeys(provider)
	if !ok {
		return false
	}
	v, _ := s.GetBool(ctx, enabledKey)
	return v
}

// ReputationKey is the API key for one provider.
//
// Per provider, which the single key this replaced could not do: switching
// from VirusTotal to MetaDefender used to destroy the key you had already
// pasted, and an operator holding keys for two services had to choose between
// them.
//
// Empty for CIRCL, always, because there is no such setting: it authenticates
// nobody. Empty is also the answer for a provider this build does not know.
//
// The value is stored write-only — the settings endpoint accepts it and never
// echoes it back — and it must stay that way on this side too: never logged,
// never wrapped into an error, never returned to a client. The only thing it
// is for is an outbound request header.
//
// Trimmed because an operator pasting a key picks up a trailing newline often
// enough to matter, and because a setting containing nothing but spaces should
// read as unconfigured rather than as a key the provider will reject.
func (s *Service) ReputationKey(ctx context.Context, provider string) string {
	_, apiKeyKey, ok := ReputationSettingKeys(provider)
	if !ok || apiKeyKey == "" {
		return ""
	}
	v, _ := s.GetString(ctx, apiKeyKey)
	return strings.TrimSpace(v)
}

// EnabledReputationProviders is every provider this instance asks, in
// ReputationProviders order.
//
// Ordered rather than a set, because the order decides which provider's answer
// summarises the row when two are equally serious, and an order that came out
// of map iteration would make that summary change between renders.
//
// An empty slice is the ordinary state of a fresh instance and means the
// reputation block is absent from the payload entirely — not "not checked
// yet", which describes a lookup that was attempted and did not finish.
func (s *Service) EnabledReputationProviders(ctx context.Context) []string {
	var out []string
	for _, p := range ReputationProviders() {
		if s.ReputationEnabled(ctx, p) {
			out = append(out, p)
		}
	}
	return out
}

func (s *Service) InfectedHandling(ctx context.Context) string {
	v, _ := s.GetString(ctx, KeyAttachmentInfectedHandling)
	if v == InfectedHandlingQuarantine {
		return InfectedHandlingQuarantine
	}
	return InfectedHandlingRefuse
}

// MismatchHandling decides what happens to an upload whose content contradicts
// its extension, where the detected type is not on the allowlist either:
// MismatchHandlingRefuse or MismatchHandlingWrap.
//
// Defaults to "refuse", which is what every release before this feature did.
// A file that lied about its type was answered with a 415, and an upgrade
// nobody opted into must not quietly start storing one instead.
//
// An unrecognised stored value falls back to "refuse" as well, never to
// "wrap" — the same rule, and the same direction, as InfectedHandling: a typo
// must not land on the permissive option.
//
// It governs one condition and swaps only the action taken on it. A mismatch
// whose detected type IS accepted is flagged and stored under its own name
// either way, and a file the scanner identified is governed by
// InfectedHandling instead; this setting never applies to it.
func (s *Service) MismatchHandling(ctx context.Context) string {
	v, _ := s.GetString(ctx, KeyAttachmentMismatchHandling)
	if v == MismatchHandlingWrap {
		return MismatchHandlingWrap
	}
	return MismatchHandlingRefuse
}

// ReputationRefresh is how often this instance re-checks a stored verdict:
// "weekly", "biweekly" (the default), "monthly", "quarterly" or "never".
//
// Anything unrecognised falls back to the default rather than to "never", and
// the direction matters: a typo must not silently switch automatic re-checking
// off, because the symptom is a verdict that stays on screen looking current
// for as long as the instance lives.
func (s *Service) ReputationRefresh(ctx context.Context) string {
	v, _ := s.GetString(ctx, KeyAttachmentReputationRefresh)
	if ValidReputationRefresh(v) {
		return v
	}
	return ReputationRefreshBiweekly
}

// ReputationRefreshInterval is the same setting as a duration: how old a
// non-detected verdict may be before the next lookup re-fetches it.
//
// Zero means "never", and it is the caller's job to read it that way. An
// interval of zero compared against an age would make every verdict stale on
// every render — the exact opposite of the setting, spending the operator's
// allowance to do it.
func (s *Service) ReputationRefreshInterval(ctx context.Context) time.Duration {
	const day = 24 * time.Hour
	switch s.ReputationRefresh(ctx) {
	case ReputationRefreshWeekly:
		return 7 * day
	case ReputationRefreshMonthly:
		return 30 * day
	case ReputationRefreshQuarterly:
		return 90 * day
	case ReputationRefreshNever:
		return 0
	default:
		return 14 * day
	}
}

// StaffEmailOverrides reads the administrator's override of each staff-email
// switch (#441, and SLA alerts, #670). Read on every call, never cached, so a
// change applies to the next email. Unset, unreadable or unrecognised is
// "user": the person's own switch, never a forced one. Every field is filled,
// so a caller can hand the struct straight to Allows without topping it up.
func (s *Service) StaffEmailOverrides(ctx context.Context) notification.StaffOverrides {
	return notification.StaffOverrides{
		Assigned: s.overrideMode(ctx, KeyStaffEmailAssignedOverride),
		Activity: s.overrideMode(ctx, KeyStaffEmailActivityOverride),
		Group:    s.overrideMode(ctx, KeyStaffEmailGroupOverride),
		SLA:      s.overrideMode(ctx, KeyStaffEmailSLAOverride),
	}
}

// StaffEmailSLAOverride is the SLA-alerts field of StaffEmailOverrides, for the
// caller that wants only that one.
func (s *Service) StaffEmailSLAOverride(ctx context.Context) notification.OverrideMode {
	return s.overrideMode(ctx, KeyStaffEmailSLAOverride)
}

func (s *Service) overrideMode(ctx context.Context, key string) notification.OverrideMode {
	v, err := s.GetString(ctx, key)
	if err != nil || !notification.ValidOverrideMode(v) {
		return notification.OverrideUser
	}
	return notification.OverrideMode(v)
}
