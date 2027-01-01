package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/antivirus"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/atreststore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/reputation"
	"github.com/publiciallc/go-help-desk/backend/internal/updatecheck"
	"github.com/publiciallc/go-help-desk/backend/internal/version"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// Admin instance settings. Who may write each key, and what the dump shows of it,
// is one table: admin.settingPolicy (docs/DESIGN.md, API hardening -> Settings).
//
// Split out of handler_admin.go, which had grown to 1,332 lines across twelve
// unrelated resources.

// ── Settings ─────────────────────────────────────────────────────────────────

// attachmentExtPattern is what an entry in the attachment allowlist may look
// like. Deliberately narrow: an extension is compared against
// strings.ToLower(filepath.Ext(name)), so an entry with no leading dot, an
// uppercase letter or an inner space can never match any upload. Accepting one
// would leave the setting doing nothing while reporting success.
var attachmentExtPattern = regexp.MustCompile(`^\.[a-z0-9]{1,16}$`)

// choiceSetting is a setting whose value is one of a fixed set of strings.
type choiceSetting struct {
	valid func(string) bool

	// fallback is what the setting's reader enforces for a stored value that
	// valid refuses. Empty when that depends on another setting, in which
	// case the dump reports the setting as unset, which is how the reader
	// treats it.
	fallback string

	// code and message are the 400 a PATCH gets for a value valid refuses.
	// code is also what null and a wrong type answer; message is only for a
	// string valid refuses.
	code, message string

	// strict means decode with unmarshalSetting (rejects null as an error);
	// false means bare json.Unmarshal (null becomes "" and is validated).
	strict bool

	// wrongType is the error message for a wrong-type value (non-string),
	// sent when strict=false. When strict=true, unmarshalSetting handles it.
	wrongType string
}

// choiceSettings is every choice-list setting, for both the PATCH that
// refuses a value outside the list and the dump that reports a stored one
// (#383).
//
// The dump reports the value in force, not the stored bytes. A client that
// sends the dump back (the settings page did until #394) sends every setting on
// each save, so a stored value the PATCH refuses (only a direct database edit can
// put one there) used to come back on every save and fail it, on every tab, until
// someone changed that one dropdown. Each fallback must be what the setting's
// reader returns for an unrecognised value;
// TestSettings_DumpReportsEveryChoiceSettingInForce holds them to it.
var choiceSettings = map[string]choiceSetting{
	// Anything else reads as off, so Closed stays terminal. Null and wrong types are refused by name (#349).
	admin.KeyClosedReopenPolicy: {ticket.ValidClosedReopenPolicy, ticket.ReopenPolicyOff,
		"invalid_closed_reopen_policy", "closed reopen policy must be one of: off, admin, staff_admin",
		true, ""},
	// Anything else reads as everywhere, the most masking (#362). Null and wrong types are refused by name.
	admin.KeyAuditMaskRequesterNames: {admin.ValidMaskRequesterNames, admin.MaskRequesterNamesEverywhere,
		"invalid_audit_mask_requester_names", "audit_mask_requester_names must be one of: admin_log, ticket_log, everywhere",
		true, ""},
	// No fallback, on purpose: an unrecognised value follows the scanner address (required with one, off without), so reporting today's answer would let a save pin it. Decoded bare for compatibility: null gets the invalid_scan_policy refusal, not a null error.
	admin.KeyAttachmentScanPolicy: {antivirus.ValidPolicy, "",
		"invalid_scan_policy", "scan policy must be one of: off, required, permissive",
		false, "scan policy must be a string"},
	// Anything else reads as refuse. Decoded bare for compatibility: null gets the invalid_* refusal, not a null error.
	admin.KeyAttachmentInfectedHandling: {admin.ValidInfectedHandling, admin.InfectedHandlingRefuse,
		"invalid_infected_handling", "infected attachment handling must be one of: refuse, quarantine",
		false, "infected attachment handling must be a string"},
	// Anything else reads as refuse. "quarantine" is refused here, not read as wrap (see the PATCH). Decoded bare for compatibility, as above.
	admin.KeyAttachmentMismatchHandling: {admin.ValidMismatchHandling, admin.MismatchHandlingRefuse,
		"invalid_mismatch_handling", "mismatched attachment handling must be one of: refuse, wrap",
		false, "mismatched attachment handling must be a string"},
	// Anything else reads as "user": the person's own switch decides (#441). Decoded bare, as above.
	admin.KeyStaffEmailAssignedOverride: staffEmailOverrideSetting,
	admin.KeyStaffEmailActivityOverride: staffEmailOverrideSetting,
	admin.KeyStaffEmailGroupOverride:    staffEmailOverrideSetting,
	admin.KeyStaffEmailSLAOverride:      staffEmailOverrideSetting,
	// Anything else reads as none, the profile that recognises least (#538). Null and wrong types are refused by name.
	admin.KeySAMLMFAProfile: {auth.ValidSAMLMFAProfile, string(auth.SAMLMFAProfileNone),
		"invalid_saml_mfa_profile", "saml_mfa_profile must be one of: none, standard, entra, entra-pki-only",
		true, ""},
	// The same for an OIDC provider's amr and acr values: anything else reads as none.
	admin.KeyOIDCMFAProfile: {auth.ValidOIDCMFAProfile, string(auth.OIDCMFAProfileNone),
		"invalid_oidc_mfa_profile", "oidc_mfa_profile must be one of: none, standard, factors",
		true, ""},
	// Anything else reads as biweekly, never "never". Decoded bare for compatibility, as above.
	admin.KeyAttachmentReputationRefresh: {admin.ValidReputationRefresh, admin.ReputationRefreshBiweekly,
		"invalid_reputation_refresh", "reputation refresh must be one of: weekly, biweekly, monthly, quarterly, never",
		false, "reputation refresh must be a string"},
}

// staffEmailOverrideSetting is shared by the four staff-email overrides: same
// values, same refusal, same reader fallback.
var staffEmailOverrideSetting = choiceSetting{notification.ValidOverrideMode, string(notification.OverrideUser),
	"invalid_staff_email_override", "a staff email override must be one of: user, on, off",
	false, "a staff email override must be a string"}

// choice is the check of a choice-list key. Whatever is wrong with the value
// (null, a wrong type, empty, unknown) the code is the setting's own.
func choice(key string, raw json.RawMessage) error {
	c := choiceSettings[key]
	var v string
	if c.strict {
		// Null and a wrong type are refused under the setting's own code, like
		// every other refusal of it (#420); only the message differs.
		if err := unmarshalSetting(raw, key, &v); err != nil {
			return ssoRefusal{c.code, err.Error()}
		}
	} else if err := json.Unmarshal(raw, &v); err != nil {
		// Bare Unmarshal: null is no error here, it decodes to "" and gets
		// the setting's own refusal below.
		return ssoRefusal{c.code, c.wrongType}
	}
	if !c.valid(v) {
		return ssoRefusal{c.code, c.message}
	}
	return nil
}

// inForce is what the settings dump reports for this setting's stored bytes:
// the value itself when valid accepts it, otherwise the fallback. ok is false
// when the setting should be reported as unset.
func (c choiceSetting) inForce(stored []byte) (json.RawMessage, bool) {
	var v string
	if json.Unmarshal(stored, &v) != nil || !c.valid(v) {
		if c.fallback == "" {
			return nil, false
		}
		v = c.fallback
	}
	b, _ := json.Marshal(v)
	return b, true
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	all, err := s.adminSvc.ListAll(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	// The dump is an allow-list (DE-9): a stored row is shown only when the
	// settings table has it and says to. A row with no entry is omitted rather
	// than echoed, whatever it holds.
	//
	// A secret is replaced by a "<key>_set" boolean rather than simply
	// dropped. Dropping it alone leaves the administration UI unable to tell
	// a configured key from an absent one — the key is missing from the dump
	// either way — so the page can only say "we cannot show you whether this
	// is set", which is useless to the person deciding whether to paste a new
	// one. The dedicated OIDC and SAML endpoints already report a `configured`
	// flag for exactly this reason; the settings dump had no equivalent.
	//
	// The flag says whether a non-empty value is stored and nothing else. It
	// cannot be used to confirm a guess at the value, which is what echoing
	// the secret itself would allow.
	//
	// A machine credential is not shown the session-only rows (the SSO
	// configuration), flags included: the dump is the same page's read, and
	// that page is a session's.
	a := authmw.GetActor(r)
	machine := a != nil && a.Machine
	hidden := func(k string) bool {
		p, _ := admin.Policy(k)
		return machine && p.SessionRead
	}
	secrets := admin.SecretKeys()
	out := make(map[string]json.RawMessage, len(all)+len(secrets))

	// Every declared secret gets a flag, whether or not a row exists. Emitting
	// one only for keys already in the table leaves an unset secret with no
	// flag at all — which is the state this exists to describe, and would put
	// the UI back where it started, unable to tell "not configured" from
	// "the server did not say".
	for _, k := range secrets {
		if !hidden(k) {
			out[k+"_set"] = json.RawMessage("false")
		}
	}
	for k, v := range all {
		p, ok := admin.Policy(k)
		if !ok || hidden(k) {
			continue
		}
		switch p.Dump {
		case admin.DumpHidden:
			// A row the server keeps, not a setting: it is not writable, and the
			// page sends this dump back on save, so listing it would make every
			// save refuse a read-only key.
		case admin.DumpFlag:
			out[k+"_set"] = json.RawMessage(strconv.FormatBool(hasSecretValue(v)))
		case admin.DumpShown:
			if c, ok := choiceSettings[k]; ok {
				if eff, ok := c.inForce(v); ok {
					out[k] = eff
				}
				continue
			}
			out[k] = json.RawMessage(v)
		}
	}
	JSON(w, http.StatusOK, out)
}

// handleGetSettingsPolicy is what the settings pages need from the table: which
// keys ask for a fresh proof (a lock beside the field) and which the server
// keeps. Sorted, and arrays even when empty. Also whether BASE_URL is usable for
// MCP connections, which is not in the table: it is a fact about this process.
func (s *Server) handleGetSettingsPolicy(w http.ResponseWriter, r *http.Request) {
	// connections_base_url: whether BASE_URL can be the address of the OAuth
	// server, and if not, why, so the page can disable the switch with the reason.
	usable, reason := usableBaseURL(s.cfg.BaseURL)
	JSON(w, http.StatusOK, struct {
		StepUp             []string `json:"step_up"`
		ServerKept         []string `json:"server_kept"`
		ConnectionsBaseURL struct {
			Usable bool   `json:"usable"`
			Reason string `json:"reason"`
		} `json:"connections_base_url"`
		// Where this server sees the caller, for the trusted networks list.
		YourAddress callerAddress `json:"your_address"`
	}{
		YourAddress: s.callerAddress(r),
		StepUp:      nonNil(admin.StepUpKeys()),
		ServerKept:  nonNil(admin.ServerKeptKeys()),
		ConnectionsBaseURL: struct {
			Usable bool   `json:"usable"`
			Reason string `json:"reason"`
		}{usable, reason},
	})
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// emailKeys are the switches that end in an email the person needs, so they
// are refused while email is off (#456).
var emailKeys = []string{
	admin.KeySelfSignupEnabled, admin.KeyGuestSubmissionEnabled,
	admin.KeyGuestCCEnabled, admin.KeyTicketCCEnabled, admin.KeyTicketCCAttachmentsEnabled,
}

// bodyNamesAny reports whether the body names any of keys.
func bodyNamesAny(body map[string]json.RawMessage, keys []string) bool {
	return slices.ContainsFunc(keys, func(k string) bool { _, ok := body[k]; return ok })
}

// turnsOnAny reports whether the body sets one of keys to true.
func turnsOnAny(body map[string]json.RawMessage, keys []string) bool {
	return slices.ContainsFunc(keys, func(k string) bool {
		var on bool
		return json.Unmarshal(body[k], &on) == nil && on
	})
}

// settingCheck is one key's own check. A value that is stored and then ignored
// is worse than a refusal, so each refuses what its reader would replace.
type settingCheck struct {
	key   string
	check func(key string, raw json.RawMessage) error
}

// refuseSettings runs the checks of the keys in body and answers the first
// refusal. The order of the tables is part of what clients see: a body with two
// bad values names whichever is checked first (settings-keys.md).
func refuseSettings(w http.ResponseWriter, body map[string]json.RawMessage, checks []settingCheck) bool {
	for _, c := range checks {
		raw, ok := body[c.key]
		if !ok {
			continue
		}
		err := c.check(c.key, raw)
		if err == nil {
			continue
		}
		var refusal ssoRefusal
		if errors.As(err, &refusal) {
			Error(w, http.StatusBadRequest, refusal.code, refusal.msg)
		} else {
			handleError(w, err)
		}
		return true
	}
	return false
}

func boolean(key string, raw json.RawMessage) error {
	var v bool
	return unmarshalSetting(raw, key, &v)
}

func text(key string, raw json.RawMessage) error {
	var v string
	return unmarshalSetting(raw, key, &v)
}

// integer refuses a number valid does not accept, with msg.
func integer(valid func(int) bool, msg string) func(string, json.RawMessage) error {
	return func(key string, raw json.RawMessage) error {
		var v int
		if err := unmarshalSetting(raw, key, &v); err != nil {
			return err
		}
		if !valid(v) {
			return ssoRefusal{"bad_request", msg}
		}
		return nil
	}
}

func between(key string, valid func(int) bool, lo, hi int) settingCheck {
	return settingCheck{key, integer(valid, fmt.Sprintf("%s must be between %d and %d", key, lo, hi))}
}

// roles refuses a list naming a role valid does not accept: it would silently
// do nothing.
func roles(valid func(string) bool, msg string) func(string, json.RawMessage) error {
	return func(key string, raw json.RawMessage) error {
		var v []string
		if err := unmarshalSetting(raw, key, &v); err != nil {
			return err
		}
		if slices.ContainsFunc(v, func(r string) bool { return !valid(r) }) {
			return ssoRefusal{"bad_request", msg}
		}
		return nil
	}
}

var passkeyRoles = roles(func(r string) bool { return user.Role(r).Valid() },
	"passkey_required_roles may only list admin, staff or user")

func siteShortName(key string, raw json.RawMessage) error {
	var v string
	if err := unmarshalSetting(raw, key, &v); err != nil || admin.ValidSiteShortName(v) != nil {
		return ssoRefusal{"invalid_site_short_name",
			"the home screen name can be at most 30 characters and cannot contain control or invisible characters"}
	}
	return nil
}

// siteName refuses what ValidSiteShortName refuses except the length: the name
// is printed in the page title and in the subject of every mail.
func siteName(key string, raw json.RawMessage) error {
	var v string
	if err := unmarshalSetting(raw, key, &v); err != nil {
		return err
	}
	// A NUL is left to the check of the whole body, which answers it for every
	// string setting alike (bad_request).
	if !strings.ContainsRune(v, 0) && admin.HasInvisible(strings.TrimSpace(v)) {
		return ssoRefusal{"invalid_site_name", "the site name cannot contain control or invisible characters"}
	}
	return nil
}

func ticketPrefix(_ string, raw json.RawMessage) error {
	var prefix string
	if err := json.Unmarshal(raw, &prefix); err != nil {
		return ssoRefusal{"bad_request", "ticket prefix must be a string"}
	}
	if err := ticket.ValidateTrackingPrefix(prefix); err != nil {
		return ssoRefusal{"invalid_ticket_prefix", "ticket prefix must be 1-8 characters, uppercase letters or digits only"}
	}
	return nil
}

// reopenTarget refuses only the two terminal statuses: an unknown or inactive
// name falls back to New at read time.
func reopenTarget(key string, raw json.RawMessage) error {
	var name string
	if err := unmarshalSetting(raw, key, &name); err != nil {
		return err
	}
	if name == ticket.StatusNameResolved || name == ticket.StatusNameClosed {
		return ssoRefusal{"invalid_reopen_target",
			"the reopen target cannot be Resolved or Closed; choose New or an active custom status"}
	}
	return nil
}

// scannerAddress allows private addresses, unlike a webhook target: a ClamAV on
// the same private network is the normal deployment.
func scannerAddress(key string, raw json.RawMessage) error {
	if err := refuseNullSetting(raw, key); err != nil {
		return err
	}
	var addr string
	if err := json.Unmarshal(raw, &addr); err != nil {
		return ssoRefusal{"bad_request", "scanner address must be a string"}
	}
	if addr != "" && !validScannerAddr(addr) {
		return ssoRefusal{"invalid_scanner_address",
			`scanner address must look like "tcp://host:port" or "unix:///path/to/socket"`}
	}
	return nil
}

func allowedTypes(key string, raw json.RawMessage) error {
	if err := refuseNullSetting(raw, key); err != nil {
		return err
	}
	var types []string
	if err := json.Unmarshal(raw, &types); err != nil {
		return ssoRefusal{"bad_request", `allowed attachment types must be a JSON array of extension strings, e.g. [".pdf", ".png"]`}
	}
	for _, ext := range types {
		if !attachmentExtPattern.MatchString(ext) {
			return ssoRefusal{"invalid_allowed_types", fmt.Sprintf("%q is not an attachment extension: each entry is a leading dot "+
				"followed by 1-16 lowercase letters or digits, e.g. \".pdf\"", ext)}
		}
	}
	return nil
}

// allowedDomains: a value that is not a list of strings reads back as no list,
// which lets every domain sign in. Entries must be ASCII to compare reliably.
func allowedDomains(key string, raw json.RawMessage) error {
	var domains []string
	if err := unmarshalSetting(raw, key, &domains); err != nil {
		return err
	}
	for _, d := range domains {
		if strings.ContainsFunc(d, func(c rune) bool { return c >= 0x80 }) {
			return ssoRefusal{"invalid_allowed_email_domains", allowedDomainRefusal(d)}
		}
	}
	return nil
}

// The tables, in the order the keys are checked. They are split where a check
// needs more than the key's own value (see handleUpdateSettings).
var (
	settingChecksFirst = []settingCheck{
		{admin.KeySiteShortName, siteShortName},
		{admin.KeyGuestSubmissionEnabled, boolean},
		{admin.KeyGuestCCEnabled, boolean},
		{admin.KeyTicketCCEnabled, boolean},
		{admin.KeyTicketCCAttachmentsEnabled, boolean},
	}
	settingChecksBeforeMCP = []settingCheck{
		{admin.KeyTicketPrefix, ticketPrefix},
		// Zero and negative mean forever (admin.AuditRetentionDays).
		{admin.KeyAuditRetentionDays, integer(func(d int) bool { return d <= admin.AuditRetentionMaxDays }, fmt.Sprintf(
			"audit retention must be at most %d days (about a century); 0 or less keeps entries forever", admin.AuditRetentionMaxDays))},
		// 0 would refuse everyone at once.
		{admin.KeyPasswordRehashGraceDays, integer(func(d int) bool {
			return d >= admin.PasswordRehashGraceMin && d <= admin.PasswordRehashGraceMax
		}, fmt.Sprintf("password reset grace period must be between %d and %d days",
			admin.PasswordRehashGraceMin, admin.PasswordRehashGraceMax))},
		{admin.KeyClosedReopenPolicy, choice},
		{admin.KeyAuditMaskRequesterNames, choice},
		{admin.KeyStaffCanViewTicketChangeHistory, boolean},
		{admin.KeyStaffCanViewFollowAudit, boolean},
		{admin.KeyStaffCanCreateAPIKeys, boolean},
		{admin.KeyUpdateCheckEnabled, boolean},
		{admin.KeyPostUpgrade130Seen, boolean},
		{admin.KeySLAAlertsEnabled, boolean},
		{admin.KeyUsersShowItems, boolean},
		{admin.KeyGuestsShowTypes, boolean},
		{admin.KeyGuestsShowItems, boolean},
		{admin.KeyMCPEnabled, boolean},
	}
	settingChecksBeforeMFARoles = []settingCheck{
		{admin.KeyMFAEnabled, boolean},
		{admin.KeyTicketScopeEnforced, boolean},
		{admin.KeySLAEnabled, boolean},
		{admin.KeySelfSignupEnabled, boolean},
		{admin.KeyOpenRegistrationEnabled, boolean},
		{admin.KeySAMLEnabled, boolean},
		{admin.KeySAMLSignRequests, boolean},
		{admin.KeyReopenWindowDays, integer(func(d int) bool { return d >= 0 }, "reopen_window_days must be 0 or more")},
	}
	settingChecksBeforeSizes = []settingCheck{
		// A requester has no queues to be available from (#676).
		{admin.KeyAvailableQueueRoles, roles(func(r string) bool { return r == "admin" || r == "staff" },
			"available_queue_roles may list only admin and staff")},
		{admin.KeyReopenTargetStatusName, reopenTarget},
		{admin.KeyAPIKeyMaxLifetimeYears, integer(admin.ValidAPIKeyMaxLifetime,
			"api_key_max_lifetime_years must be 1, 2, 3, 4 or 5 years, or -1 for no limit")},
	}
	settingChecksBeforeReputation = []settingCheck{
		between(admin.KeyGuestAttachmentMaxPerTicket, admin.ValidGuestAttachmentMaxPerTicket,
			admin.GuestAttachmentMaxPerTicketMin, admin.GuestAttachmentMaxPerTicketMax),
		between(admin.KeyGuestAttachmentUploadsPerHour, admin.ValidGuestAttachmentUploadsPerHour,
			admin.GuestAttachmentUploadsPerHourMin, admin.GuestAttachmentUploadsPerHourMax),
		between(admin.KeyTicketCCMaxPerTicket, admin.ValidTicketCCMaxPerTicket,
			admin.TicketCCMaxPerTicketMin, admin.TicketCCMaxPerTicketMax),
		between(admin.KeyTicketCCAddsPerHour, admin.ValidTicketCCAddsPerHour,
			admin.TicketCCAddsPerHourMin, admin.TicketCCAddsPerHourMax),
		between(admin.KeyTicketCCNewPerAddressPerDay, admin.ValidTicketCCNewPerAddressPerDay,
			admin.TicketCCNewPerAddressPerDayMin, admin.TicketCCNewPerAddressPerDayMax),
		between(admin.KeyTicketCCGuestAddsPerDay, admin.ValidTicketCCGuestAddsPerDay,
			admin.TicketCCGuestAddsPerDayMin, admin.TicketCCGuestAddsPerDayMax),
		{admin.KeyGuestAttachmentsEnabled, boolean},
		{admin.KeyAttachmentScanPolicy, choice},
		{admin.KeyAttachmentScanAddress, scannerAddress},
		{admin.KeyAttachmentInfectedHandling, choice},
		{admin.KeyAttachmentMismatchHandling, choice},
	}
	// After validateReputationConfig, so a provider that is on keeps refusing its
	// key under invalid_reputation_config.
	settingChecksLast = []settingCheck{
		{admin.KeySiteName, siteName},
		{admin.KeyOIDCRedirectURL, text},
		{admin.KeyAttachmentReputationVirusTotalKey, text},
		{admin.KeyAttachmentReputationMetaDefenderKey, text},
		{admin.KeyAttachmentReputationPolySwarmKey, text},
		{admin.KeyAttachmentReputationRefresh, choice},
		{admin.KeySAMLMFAProfile, choice},
		{admin.KeySAMLAuthTimeAttribute, text},
		{admin.KeyOIDCMFAProfile, choice},
		{admin.KeyStaffEmailAssignedOverride, choice},
		{admin.KeyStaffEmailActivityOverride, choice},
		{admin.KeyStaffEmailGroupOverride, choice},
		{admin.KeyStaffEmailSLAOverride, choice},
		{admin.KeyAttachmentAllowedTypes, allowedTypes},
		{admin.KeyAllowedEmailDomains, allowedDomains},
		{admin.KeyTrustedNetworks, trustedNetworks},
	}
)

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	// No setting is writable by a machine credential (C-04). Until 1.3.0 only
	// the keys that decide who may authenticate were refused, and a key could
	// still change the name the sign-in page shows, the ticket numbering, who
	// may reopen and what mail staff are forced to receive: none of that is
	// ordinary configuration. Asked before the body is read, so a key learns
	// nothing about which keys exist. The route says the same
	// (DenyMachineCredentials), and this stays: it is the handler's own refusal,
	// so the rule holds for a route that is ever opened by mistake and the test
	// that sends a machine every key holds whichever layer answers. Do not
	// delete it as a duplicate of the route middleware.
	if isMachine(r) {
		Error(w, http.StatusForbidden, "session_required",
			"an API key or OAuth client cannot change instance settings; this requires a signed-in session")
		return
	}
	// A map, so the decoder's unknown_field never applies: an unknown key is
	// answered below, by name, as unknown_setting.
	var body map[string]json.RawMessage
	if !decodeJSON(w, r, &body) {
		return
	}

	// The settings dump emits a synthetic "<key>_set" boolean for every
	// write-only secret, so the UI can tell a stored key from an absent one
	// without the key itself ever being returned. It is a fact about the
	// table, not a row in it.
	//
	// Nothing stopped a client sending it straight back. A page that reads the
	// dump, edits one field and PATCHes the whole object wrote real settings
	// rows called oidc_client_secret_set, saml_key_pem_set and
	// attachment_reputation_virustotal_key_set — rows nothing ever reads,
	// sitting in the settings table looking like configuration. The frontend
	// has been doing exactly that since the flags landed.
	//
	// So the "_set" suffix is reserved: no declared setting key ends in it,
	// and none may, because the dump would then be unable to tell the flag
	// from the setting. A key ending in "_set" is refused by name rather than
	// dropped, for the same reason as everything else in this handler — a
	// value accepted and then ignored is worse than a refusal.
	for k := range body {
		// The start of the password-reset clock is known (a migration seeds
		// it) but not writable: restarting it would hand everyone a new grace
		// period. Refused by name, like the presence flags.
		if admin.IsServerKeptKey(k) {
			Error(w, http.StatusBadRequest, "readonly_setting",
				k+" is kept by the server or changed by its own route, not here")
			return
		}
		if strings.HasSuffix(k, "_set") {
			Error(w, http.StatusBadRequest, "readonly_setting",
				k+" is a read-only presence flag from the settings dump, not a setting; "+
					"send the key itself to change it")
			return
		}
	}

	// A key that is not a setting is refused, and with it the whole body (#421).
	// It used to be stored: "mfa_enabld": true answered 204, wrote a row nothing
	// reads and left the real setting as it was, so the operator believed a
	// control had changed. The body is refused whole rather than the known
	// keys written, because half a settings change is a state nobody asked
	// for, and this runs before any validation below can write anything.
	//
	// Sorted, so the key named is always the same one for the same body.
	var unknown []string
	for k := range body {
		if !admin.IsKnownKey(k) {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		Error(w, http.StatusBadRequest, "unknown_setting",
			fmt.Sprintf("%q is not a setting; nothing was changed", unknown[0]))
		return
	}

	// A setting that decides who may sign in, or sends data somewhere of the
	// caller's choosing, needs a session that proved itself in the last 15
	// minutes (C-02). Asked here: after the refusals a stale session could not
	// act on, before any value is read, so nothing is validated or written for
	// a caller who is about to be told to confirm it is them.
	if bodyNamesAny(body, admin.StepUpKeys()) && !authmw.RecentAuthOrRefuse(w, r, time.Now) {
		return
	}

	// The name is printed by the email header and footer, so a long one can push
	// an email's HTML part over the size limit.
	if raw, ok := body[admin.KeySiteName]; ok && s.refuseSiteNameTooLongForEmail(w, r, raw) {
		return
	}

	if s.refuseTrustedProxy(w, r, body) {
		return
	}

	if refuseSettings(w, body, settingChecksFirst) {
		return
	}

	// Signup, guest submission and copy recipients all end in an email: the
	// verification link, the guest's ticket link, the copy notice. With email off
	// they look like they work and deliver nothing, so turning any ON is refused
	// (#456; the CC switches in 1.3.0). Copy uploads are for the people those
	// copy notices reach, so that switch is refused with them.
	//
	// Compared against the stored value, not just the incoming one: the
	// settings page PATCHes the whole object, so an install that already has
	// either on with email off would otherwise get a 400 on every unrelated
	// save. Those installs are warned (security-warnings), not switched off.
	// Only a body that turns one of these on pays for the read (#872). Turning
	// one off, or naming any other key, never reads: a failed read cannot block it.
	if turnsOnAny(body, emailKeys) {
		on, err := s.emailOn(r.Context())
		if err != nil {
			handleError(w, err)
			return
		}
		if !on {
			for _, key := range emailKeys {
				raw, ok := body[key]
				if !ok {
					continue
				}
				// Anything that is not a boolean is not "turning it on"; it keeps
				// whatever treatment it had before (guest_submission_enabled is
				// already refused above, self_signup_enabled is stored as sent).
				var want bool
				if json.Unmarshal(raw, &want) != nil {
					continue
				}
				if want {
					if already, _ := s.adminSvc.GetBool(r.Context(), key); !already {
						Error(w, http.StatusBadRequest, "email_required",
							key+" cannot be turned on while email is off: "+
								"it depends on an email the person needs. Set up email, or switch sending on, first")
						return
					}
				}
			}
		}
	}

	if refuseSettings(w, body, settingChecksBeforeMCP) {
		return
	}

	// MCP connections: the switch and where an assistant may be sent back to.
	if s.refuseConnectionSettings(w, r, body) {
		return
	}

	if refuseSettings(w, body, settingChecksBeforeMFARoles) {
		return
	}
	if raw, ok := body[admin.KeyMFAEnforcedRoles]; ok {
		var roles []string
		if err := unmarshalSetting(raw, admin.KeyMFAEnforcedRoles, &roles); err != nil {
			handleError(w, err)
			return
		}
		// A misspelt role would enforce MFA on nobody. A name already stored is
		// let through: the settings page sends the stored list back with each
		// tick and cannot remove one it does not know, so refusing it would
		// block every later MFA change.
		stored, err := s.adminSvc.ReadMFAEnforcedRoles(r.Context())
		if err != nil {
			handleError(w, err)
			return
		}
		for _, role := range roles {
			if !user.Role(role).Valid() && !slices.Contains(stored, role) {
				Error(w, http.StatusBadRequest, "bad_request",
					"mfa_enforced_roles may only list admin, staff or user")
				return
			}
		}
	}
	if raw, ok := body[admin.KeyPasskeyRequiredRoles]; ok {
		if refuseSettings(w, body, []settingCheck{{admin.KeyPasskeyRequiredRoles, passkeyRoles}}) {
			return
		}
		var roles []string
		_ = json.Unmarshal(raw, &roles) // checked just above
		if err := s.refusePasskeySelfLockout(r.Context(), authmw.GetActor(r), roles); err != nil {
			handleError(w, err)
			return
		}
	}
	if refuseSettings(w, body, settingChecksBeforeSizes) {
		return
	}

	// The per-file limit (#673), 1 to 100 MB. Refused rather than clamped, for
	// the reason the guest figure is: the reader would replace a bad value with
	// the default and the number typed would not be the number in force. It is
	// checked before the guest figure because that one is judged against it.
	var overallMB int
	if raw, ok := body[admin.KeyAttachmentMaxMB]; ok {
		if err := unmarshalSetting(raw, admin.KeyAttachmentMaxMB, &overallMB); err != nil {
			handleError(w, err)
			return
		}
		if !admin.ValidAttachmentMaxMB(overallMB) {
			Error(w, http.StatusBadRequest, "bad_request", "attachment_max_mb must be between 1 and 100")
			return
		}
	} else {
		overallMB = s.adminSvc.AttachmentMaxMB(r.Context())
	}

	// Guest uploads (#445). The size is a slider of 1 MB up to the per-file
	// limit as it will be once this body is applied (the body's own
	// attachment_max_mb, validated above, else the stored one). A value off it
	// is refused, not clamped, because the reader would replace it with the
	// default and the number typed would not be the number in force. The
	// switch is checked for type for the same reason: "yes" stored as a
	// string reads as off, and the administrator would think it was on.
	if raw, ok := body[admin.KeyGuestAttachmentMaxMB]; ok {
		var mb int
		if err := unmarshalSetting(raw, admin.KeyGuestAttachmentMaxMB, &mb); err != nil {
			handleError(w, err)
			return
		}
		if mb < admin.GuestAttachmentMaxMBMin || mb > overallMB {
			Error(w, http.StatusBadRequest, "bad_request", fmt.Sprintf(
				"guest_attachment_max_mb must be between 1 and %d MB, the per-file limit for every upload", overallMB))
			return
		}
	}
	if refuseSettings(w, body, settingChecksBeforeReputation) {
		return
	}

	// Enabling a provider requires its key, and the whole write is refused
	// when one is missing.
	//
	// Same rule as every other setting in this handler — a value accepted and
	// then ignored is worse than a refusal — and here the ignored value is a
	// provider an operator believes is answering. "Enabled with no key" was a
	// reachable state under the setting this replaced, and it looked exactly
	// like a provider that had nothing to say.
	if err := validateReputationConfig(r.Context(), s.adminSvc, body); err != nil {
		Error(w, http.StatusBadRequest, "invalid_reputation_config", err.Error())
		return
	}

	if refuseSettings(w, body, settingChecksLast) {
		return
	}

	// Routing fallbacks (#447). These used to be saved as given and read back
	// leniently: an id that did not parse, or named nobody, was skipped at
	// routing time, so a typo saved cleanly and tickets quietly stayed
	// unassigned. Refused by name instead, before anything is written.
	if err := s.validateAutoAssign(r.Context(), body); err != nil {
		var refusal autoAssignRefusal
		if errors.As(err, &refusal) {
			Error(w, http.StatusBadRequest, "invalid_auto_assign", refusal.Error())
		} else {
			handleError(w, err) // a failed lookup is our fault, not a bad id
		}
		return
	}

	// A NUL anywhere in the body is refused before the first write, so a
	// refused body writes nothing, not even the keys beside the bad one.
	if err := refuseUnstorableSettings(body); err != nil {
		handleError(w, err)
		return
	}

	// Signed SAML requests go on and stay on (server saml-signing-off is the way
	// back). "false" is refused while they are on and never written otherwise,
	// so it cannot undo a save made at the same moment.
	if raw, ok := body[admin.KeySAMLSignRequests]; ok && string(bytes.TrimSpace(raw)) == "false" {
		on, err := s.adminSvc.ReadSAMLSignRequests(r.Context())
		if err != nil {
			handleError(w, err)
			return
		}
		if on {
			Error(w, http.StatusConflict, "saml_signing_stays_on",
				"signed SAML requests cannot be turned off here; nothing was changed")
			return
		}
		delete(body, admin.KeySAMLSignRequests)
	}

	// #300's guard, and the reason it lives here too rather than only on the
	// two dedicated PUT endpoints: this generic PATCH can set oidc_enabled or
	// blank a SAML field exactly as they would, since the settings table only
	// keeps MACHINE credentials from touching these — a signed-in human
	// session reaches them the same way it reaches the dedicated endpoints,
	// and unlike those, this one had no guard at all. See ssoSettingsWarning's
	// own comment for why the reachability read here is the simpler
	// field-completeness kind rather than a real construction attempt.
	warning, err := s.ssoSettingsWarning(r.Context(), body)
	if err != nil {
		var refusal ssoRefusal
		if errors.As(err, &refusal) {
			Error(w, http.StatusBadRequest, refusal.code, refusal.msg)
			return
		}
		handleError(w, err)
		return
	}

	// Turning ticket scope on shows what it will do to OAuth clients (#420).
	// A client sees what its service user's groups cover, so one whose user is
	// in no group goes from seeing what it saw before to seeing nothing, and
	// nothing else would say so. It warns and does not refuse: the setting is
	// the administrator's to turn on. The Security warnings banner keeps
	// saying it until every client has a group or is switched off.
	scopeWarning, err := s.scopeEnforcementWarning(r.Context(), body)
	if err != nil {
		handleError(w, err)
		return
	}
	warning = joinWarnings(warning, scopeWarning)

	maskBefore := s.adminSvc.AuditMaskRequesterNames(r.Context())
	if err := s.saveSettings(r.Context(), authmw.GetActor(r).UserID, body, maskBefore); err != nil {
		handleError(w, err)
		return
	}

	// Load what was just saved, as PUT /admin/saml and PUT /admin/oidc do. The
	// stranding guard above reads the stored fields; this makes the running
	// provider agree with them (#619). Detached: once the settings are written
	// a client that hangs up must not leave the provider on the old ones.
	warning = joinWarnings(warning, s.reloadSSOAfterSettings(context.WithoutCancel(r.Context()), body))

	// saml_enabled on while SAML is not loaded leaves staff and users no way in.
	// Said when this save is what made it so: it set the switch, or changed a
	// SAML field and the reload left SAML unloaded.
	if _, setsSwitch := body[admin.KeySAMLEnabled]; setsSwitch || touchesSAML(body) {
		warning = joinWarnings(warning, s.samlRequiredButNotLoadedWarning(context.WithoutCancel(r.Context())))
	}

	// "Require SAML" stops OIDC for staff and users too, and nothing on the
	// switch says so. Said when this save sends it on while OIDC is loaded, also when
	// it was already on (the SPA sends only the keys that changed): that is when
	// somebody who signs in that way is about to be refused.
	if raw, ok := body[admin.KeySAMLEnabled]; ok {
		var on bool
		if json.Unmarshal(raw, &on) == nil && on && s.oidcReachableNow() {
			warning = joinWarnings(warning, requireSAMLStopsOIDCWarning)
		}
	}

	if warning != "" {
		JSON(w, http.StatusOK, map[string]any{"warning": warning})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// requireSAMLStopsOIDCWarning is said when "Require SAML for staff and users"
// is turned on while OIDC is loaded. The setting is one policy for every
// federated door but SAML: user.MaySignInWithoutSAML refuses an OIDC sign-in by
// anyone but an administrator, a returning one as much as a new one.
const requireSAMLStopsOIDCWarning = "OIDC sign-in is limited to administrators too: staff and users who sign in through OIDC " +
	"are refused until they use SAML. Turn off \"Require SAML for staff and users\" to let them back in."

// allowedDomainRefusal is the 400 message for a non-ASCII allowed-domain entry.
// It names the xn-- form when there is one, so the administrator is told what
// to type rather than left to work it out; the entry is still refused, not
// rewritten (#620).
func allowedDomainRefusal(d string) string {
	msg := fmt.Sprintf("%q must be ASCII: use the xn-- form for an internationalised domain", d)
	trimmed := strings.TrimSpace(d)
	if ascii := user.ASCIIDomain(trimmed); ascii != trimmed {
		msg += fmt.Sprintf(" (for this one, %s)", ascii)
	}
	return msg
}

// scopeEnforcementWarning names the OAuth clients that will see no tickets once
// this PATCH has turned ticket scope enforcement on. Empty unless the body
// switches it from off to on: turning it on again repeats nothing, and turning
// it off warns of nothing.
func (s *Server) scopeEnforcementWarning(ctx context.Context, body map[string]json.RawMessage) (string, error) {
	raw, ok := body[admin.KeyTicketScopeEnforced]
	if !ok {
		return "", nil
	}
	var on bool
	if err := json.Unmarshal(raw, &on); err != nil || !on || s.adminSvc.TicketScopeEnforced(ctx) {
		return "", nil
	}
	names, err := s.authStore.ListOAuthClientsWithoutGroups(ctx)
	if err != nil {
		return "", err
	}
	return scopeWarningFor(names), nil
}

// scopeWarningFor is the sentence for a list of client names; empty for none.
// Shared with the Security warnings banner's wording so they cannot drift.
func scopeWarningFor(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return "Ticket scope is now enforced. These OAuth clients will see no tickets until their " +
		"service user is added to a group: " + strings.Join(names, ", ") + "."
}

// joinWarnings puts two warnings in one message; either may be empty.
func joinWarnings(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + " " + b
}

// autoAssignRefusal is a verdict on the request: the id is wrong, or names
// someone who cannot take work. Any other error from validateAutoAssign is a
// failed lookup and is not the administrator's mistake.
type autoAssignRefusal string

func (e autoAssignRefusal) Error() string { return string(e) }

func refusef(format string, a ...any) error { return autoAssignRefusal(fmt.Sprintf(format, a...)) }

// validateAutoAssign checks the two routing fallbacks in a settings body.
//
// The group must exist and not be archived (an archived group is never routed
// to, so the catch-all would dangle). Each user must exist and be able to hold
// work, which is staff or admin; a reporting user is refused because the assignment would
// refuse them at routing time and the round-robin would skip them forever. A
// disabled account is accepted: it is skipped while disabled and takes its
// turn again when re-enabled, which is what an administrator suspending
// someone for a week expects. Empty string, empty list and null clear a
// setting; clearing is how an administrator turns the fallback off.
func (s *Server) validateAutoAssign(ctx context.Context, body map[string]json.RawMessage) error {
	if raw, ok := body[admin.KeyAutoAssignGroupID]; ok && !isJSONNull(raw) {
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return autoAssignRefusal("auto_assign_group_id must be a group id, or empty to turn it off")
		}
		if v != "" {
			id, err := uuid.Parse(v)
			if err != nil {
				return refusef("auto_assign_group_id %q is not a group id", v)
			}
			g, err := s.groups.GetByID(ctx, id)
			if err != nil {
				if errors.Is(err, group.ErrNotFound) {
					return refusef("auto_assign_group_id: no group with id %s", id)
				}
				return fmt.Errorf("checking auto_assign_group_id: %w", err)
			}
			if !g.Active {
				return refusef("auto_assign_group_id: group %s is archived", id)
			}
		}
	}

	if raw, ok := body[admin.KeyAutoAssignUserIDs]; ok && !isJSONNull(raw) {
		var ids []string
		if err := json.Unmarshal(raw, &ids); err != nil {
			return autoAssignRefusal("auto_assign_user_ids must be a list of user ids")
		}
		for _, v := range ids {
			id, err := uuid.Parse(v)
			if err != nil {
				return refusef("auto_assign_user_ids: %q is not a user id", v)
			}
			u, err := s.users.GetByID(ctx, id)
			if errors.Is(err, user.ErrNotFound) || errors.Is(err, userstore.ErrNotFound) {
				return refusef("auto_assign_user_ids: no user with id %s", id)
			}
			if err != nil {
				return fmt.Errorf("checking auto_assign_user_ids: %w", err)
			}
			if u.ServiceAccount {
				// Assignment refuses a service user, so round-robin would skip it
				// forever (#420).
				return refusef("auto_assign_user_ids: %s is a service account, not a staff member", u.DisplayName)
			}
			if u.Role != user.RoleStaff && u.Role != user.RoleAdmin {
				return refusef("auto_assign_user_ids: %s is not a staff member or administrator", u.DisplayName)
			}
		}
	}
	return nil
}

// saveSettings stores every key of a settings change or none, and records a
// change to the requester-name mask. Detached from the request: once the save
// starts, a client that hangs up must not get a false 500 (or skip the
// caller's reload) for a change that landed, nor suppress the audit entry.
func (s *Server) saveSettings(ctx context.Context, actor uuid.UUID, body map[string]json.RawMessage, maskBefore string) error {
	ctx = context.WithoutCancel(ctx)
	if err := s.adminSvc.SetRawMany(ctx, &actor, body); err != nil {
		return err
	}
	if _, ok := body[admin.KeyAuditMaskRequesterNames]; ok {
		s.auditMaskChange(ctx, actor, maskBefore)
	}
	return nil
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

// ssoSettingsWarning runs #300's stranding guard against a generic
// PATCH /admin/settings body, when it touches any key that decides SAML's or
// OIDC's reachability. Merges the body's candidate values over what is
// currently stored — a key the caller left out keeps its stored value, same
// as the dedicated endpoints' own "omitted preserves" contract — then asks who
// each protocol would trust: a touched SAML configuration is built
// (samlProviderOf), a touched and enabled OIDC one has loaded by then. A metadata
// URL the body sets that does not load refuses the whole body
// (metadataURLLoadRefusal). The reload itself is after the write
// (reloadSSOAfterSettings).
//
// saml_enabled is deliberately NOT one of the keys this watches. #304's
// first draft treated it as SAML's counterpart to oidc_enabled; it turned
// out to already be a real, unrelated setting (user.MaySignInWithoutSAML
// reads it to decide whether non-admins keep password and OIDC sign-in once
// SAML is configured), and reverting that draft took SAML reachability back to
// depending on the three config fields alone — see samlFieldsLookConfigured
// and buildSAMLMiddleware's own comments.
//
// Every merge step below refuses on a JSON type mismatch, INCLUDING the
// literal null, rather than discarding the error and keeping the old value
// — found by review on #304, in two rounds: a malformed value
// (oidc_enabled sent as the JSON STRING "false" rather than the boolean
// false, say) would previously leave THIS guard reasoning about the OLD
// value, concluding truthfully-but-uselessly that nothing about
// reachability changed; the JSON literal null is the same failure mode by a
// different mechanism — encoding/json's Unmarshal treats null into a
// non-pointer destination as a silent no-op, no error at all, so the
// type-mismatch check alone still let {"oidc_enabled": null} straight
// through against a sole OIDC-only administrator. Either way the save
// below persists the malformed value regardless, and the real reader
// every other code path uses (GetBool/GetString, under OIDCEnabled/
// OIDCSettings/SAMLSettings) fails the identical unmarshal and silently
// returns the zero value, flipping the persisted setting to disabled/blank
// from that write onward. validateReputationConfig's own comment two
// hundred lines up already refuses the type-mismatch shape for the
// reputation toggles ("a setting accepted and then ignored is worse than a
// refusal"); unmarshalSetting below is that same rule, extended to also
// catch null, for every SSO key this function reads.
func (s *Server) ssoSettingsWarning(ctx context.Context, body map[string]json.RawMessage) (string, error) {
	touchesOIDC := false
	for _, k := range []string{admin.KeyOIDCEnabled, admin.KeyOIDCIssuerURL, admin.KeyOIDCClientID, admin.KeyOIDCClientSecret} {
		if _, ok := body[k]; ok {
			touchesOIDC = true
		}
	}

	// The allowed-domain list applies to every SSO sign-in, so a save of it is
	// guarded here too: the list the body carries, or the stored one.
	domains, err := s.adminSvc.ReadAllowedEmailDomains(ctx)
	if err != nil {
		return "", err
	}
	savesDomains := false
	if raw, ok := body[admin.KeyAllowedEmailDomains]; ok {
		var candidate []string
		if err := unmarshalSetting(raw, admin.KeyAllowedEmailDomains, &candidate); err != nil {
			return "", err
		}
		domains, savesDomains = candidate, true
	}

	if !touchesSAML(body) && !touchesOIDC {
		if !savesDomains || len(domains) == 0 {
			return "", nil
		}
		// Reachability is the live one: nothing else changes. Only this save's own
		// answer is wanted here, so the stranding refusal and the exclusion warning
		// come from one place.
		admins, err := s.users.ListActiveAdmins(ctx)
		if err != nil {
			return "", fmt.Errorf("listing active admins: %w", err)
		}
		return domainListGuard(admins, s.ssoProvidersNow(), domains)
	}

	c, err := s.storedSAMLSettings(ctx)
	if err != nil {
		return "", err
	}
	if raw, ok := body[admin.KeySAMLMetadataURL]; ok {
		if err := unmarshalSetting(raw, "saml_metadata_url", &c.MetadataURL); err != nil {
			return "", err
		}
		if msg := metadataURLRefusal("saml_metadata_url", c.MetadataURL); msg != "" {
			return "", fmt.Errorf("%w: %s", user.ErrValidation, msg)
		}
	}
	if raw, ok := body[admin.KeySAMLMetadataXML]; ok {
		if err := unmarshalSetting(raw, "saml_metadata_xml", &c.MetadataXML); err != nil {
			return "", err
		}
	}
	if raw, ok := body[admin.KeySAMLCertPEM]; ok {
		if err := unmarshalSetting(raw, "saml_cert_pem", &c.CertPEM); err != nil {
			return "", err
		}
	}
	if raw, ok := body[admin.KeySAMLKeyPEM]; ok {
		if err := unmarshalSetting(raw, "saml_key_pem", &c.KeyPEM); err != nil {
			return "", err
		}
	}
	if raw, ok := body[admin.KeySAMLSignRequests]; ok {
		if err := unmarshalSetting(raw, "saml_sign_requests", &c.SignRequests); err != nil {
			return "", err
		}
	}
	if touchesSAML(body) {
		if err := c.signingRefusal(); err != nil {
			return "", fmt.Errorf("%w: %s", user.ErrValidation, err)
		}
	}
	// The same refusals as PUT /admin/saml, reported the way this door reports
	// every SSO refusal: 400 bad_request with the message.
	if _, msg := c.metadataRefusal(); msg != "" {
		return "", fmt.Errorf("%w: %s", user.ErrValidation, msg)
	}

	cfg, _ := s.adminSvc.OIDCSettings(ctx)
	if raw, ok := body[admin.KeyOIDCEnabled]; ok {
		if err := unmarshalSetting(raw, "oidc_enabled", &cfg.Enabled); err != nil {
			return "", err
		}
	}
	storedIssuer := cfg.IssuerURL
	if raw, ok := body[admin.KeyOIDCIssuerURL]; ok {
		if err := unmarshalSetting(raw, "oidc_issuer_url", &cfg.IssuerURL); err != nil {
			return "", err
		}
		if msg := oidcIssuerRefusal("oidc_issuer_url", cfg.IssuerURL, storedIssuer); msg != "" {
			return "", ssoRefusal{code: codeInvalidURL, msg: msg}
		}
	}
	if raw, ok := body[admin.KeyOIDCClientID]; ok {
		if err := unmarshalSetting(raw, "oidc_client_id", &cfg.ClientID); err != nil {
			return "", err
		}
	}
	if raw, ok := body[admin.KeyOIDCClientSecret]; ok {
		if err := unmarshalSetting(raw, "oidc_client_secret", &cfg.ClientSecret); err != nil {
			return "", err
		}
	}

	// Same refusal as handleSaveOIDCConfig, and for the same reason: this
	// route can set oidc_enabled independently of the other three OIDC keys
	// (a request touching only oidc_enabled still reaches here), so it needs
	// the identical guard against persisting "enabled but incomplete" — see
	// errIncompleteOIDCConfig's own comment.
	if cfg.Enabled && !oidcConfigComplete(cfg) {
		return "", errIncompleteOIDCConfig
	}

	// An OIDC configuration this body leaves enabled must load, as on PUT
	// /admin/oidc: the provider is built from the merged candidate before
	// anything is written, so a refusal takes the whole body down with it and the
	// running provider is left alone. Switching it off needs no discovery.
	if touchesOIDC && cfg.Enabled {
		if _, _, _, buildErr := s.buildOIDCProvider(ctx, cfg); buildErr != nil {
			slog.WarnContext(ctx, "OIDC settings refused: the provider could not be loaded", "error", buildErr)
			return "", ssoRefusal{code: codeInvalidOIDCConfig, msg: oidcLoadRefusalMessage("oidc_issuer_url")}
		}
	}

	// A metadata URL the body sets must load, as on PUT /admin/saml. Checked
	// whether or not the merged pair is complete: this route never generates
	// one, so the rule is the same on both doors. Before the write loop, so a
	// refusal takes the whole body down with it.
	if _, ok := body[admin.KeySAMLMetadataURL]; ok {
		if msg := s.metadataURLLoadRefusal(ctx, "saml_metadata_url", c.MetadataURL); msg != "" {
			return "", fmt.Errorf("%w: %s", user.ErrValidation, msg)
		}
	}
	// Who each protocol would sign people in through afterwards. An enabled OIDC
	// configuration this body touches has just loaded, so its issuer is its own.
	p := s.ssoProvidersNow()
	if touchesSAML(body) {
		p.SAML = s.samlProviderOf(ctx, c)
	}
	if touchesOIDC {
		p.OIDC = ""
		if cfg.Enabled {
			p.OIDC = cfg.IssuerURL
		}
	}
	warning, err := s.refuseIfOrphaning(ctx, p, domains)
	if err != nil {
		return "", err
	}
	if savesDomains && len(domains) > 0 {
		admins, err := s.users.ListActiveAdmins(ctx)
		if err != nil {
			return "", fmt.Errorf("listing active admins: %w", err)
		}
		warning = joinWarnings(warning, domainExclusionWarning(user.DomainExcludedAdmins(admins, domains)))
	}
	return warning, nil
}

// refusePasskeySelfLockout is the #300 guard's shape for passkey_required_roles
// (#616c): a save that newly lists the saving administrator's own role is
// refused unless they hold a passkey. The aim is that an administrator does not
// require a passkey of their own role before they have shown they can hold one:
// one who cannot create a passkey on their device or browser would be stuck at
// the registration step at their next sign-in. 400 bad_request, as
// ErrWouldOrphanInstance is.
//
// Only a newly listed own role matters: when the stored list already names the
// saver's role, or the new list does not, the save changes nothing about their
// own exposure, so any other edit (a removal included) is never refused. It
// applies whether or not mfa_enabled is on, since turning that on later would
// activate the policy under the saver. A machine credential cannot reach this
// (the key is auth-critical), so the actor is a signed-in person. A save racing
// the deletion of the saver's last key is accepted, as #300's race is, and so
// is a key bound to an old relying-party ID (BASE_URL moved): it counts as held
// but cannot sign in.
func (s *Server) refusePasskeySelfLockout(ctx context.Context, a *authmw.Actor, roles []string) error {
	role := string(a.Role)
	if !slices.Contains(roles, role) || slices.Contains(s.adminSvc.PasskeyRequiredRoles(ctx), role) {
		return nil
	}
	n, err := s.passkeyStore.CountForUser(ctx, a.UserID)
	if err != nil {
		return fmt.Errorf("counting passkeys: %w", err)
	}
	if n > 0 {
		return nil
	}
	if !s.passkeysAvailable() {
		return fmt.Errorf("%w: your role cannot be listed in passkey_required_roles because you have no passkey, "+
			"and passkeys are not available on this instance: BASE_URL must be a domain name (or localhost); "+
			"fix that, register a passkey on your Account page, then save again", user.ErrValidation)
	}
	return fmt.Errorf("%w: your role cannot be listed in passkey_required_roles because you have no passkey: "+
		"register a passkey on your Account page first, then save again", user.ErrValidation)
}

// refuseNullSetting is unmarshalSetting's null half, for the settings whose
// wrong-type refusal already has wording clients see and which must keep it.
func refuseNullSetting(raw json.RawMessage, name string) error {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return fmt.Errorf("%w: %s must not be null", user.ErrValidation, name)
	}
	return nil
}

// refuseUnstorableSettings refuses a body that holds a NUL in any setting
// value, keys in sorted order so the answer is the same every time.
func refuseUnstorableSettings(body map[string]json.RawMessage) error {
	keys := make([]string, 0, len(body))
	for k := range body {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if err := refuseUnstorableSetting(body[k], k); err != nil {
			return err
		}
	}
	return nil
}

// refuseUnstorableSetting refuses a value with a NUL in any string, a list
// element or an object key included, or text that is not UTF-8 or has a lone
// surrogate. The settings column is jsonb, which cannot hold any of them: the
// NUL is SQLSTATE 22P05, the other two 22021 and 22P02. raw is one value that
// decodeJSON has already parsed.
func refuseUnstorableSetting(raw json.RawMessage, name string) error {
	if unstorableText(raw) {
		return fmt.Errorf("%w: %s must not contain a NUL character, invalid UTF-8 or a lone surrogate", user.ErrValidation, name)
	}
	return nil
}

// unstorableText reports whether one JSON value holds text jsonb cannot store.
// The decoder replaces a raw byte that is not UTF-8 and a lone surrogate escape
// with U+FFFD, so the decoded strings cannot show them: the raw bytes are
// checked for those, and the decoded strings for the NUL, which is an escape in
// the raw bytes.
func unstorableText(raw []byte) bool {
	if !utf8.Valid(raw) || hasLoneSurrogate(raw) {
		return true
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	for {
		tok, err := dec.Token()
		if err != nil {
			return false // the end of the value: decodeJSON has parsed it
		}
		if str, ok := tok.(string); ok && !database.StorableText(str) {
			return true
		}
	}
}

// hasLoneSurrogate reports whether raw holds a \u escape for a surrogate that is
// not paired: a low half with no high half before it, or a high half without a
// low half straight after it.
func hasLoneSurrogate(raw []byte) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		u, ok := unicodeEscape(raw, i)
		if !ok {
			i++ // an escaped character such as \\ or \": skip it
			continue
		}
		switch {
		case u >= 0xDC00 && u <= 0xDFFF:
			return true
		case u >= 0xD800 && u <= 0xDBFF:
			next, ok := unicodeEscape(raw, i+6)
			if !ok || next < 0xDC00 || next > 0xDFFF {
				return true
			}
			i += 6
		}
		i += 5
	}
	return false
}

// unicodeEscape returns the code unit of the \uXXXX escape that starts at raw[i].
func unicodeEscape(raw []byte, i int) (rune, bool) {
	if i+6 > len(raw) || raw[i] != '\\' || raw[i+1] != 'u' {
		return 0, false
	}
	n, err := strconv.ParseUint(string(raw[i+2:i+6]), 16, 16)
	if err != nil {
		return 0, false
	}
	return rune(n), true
}

// unmarshalSetting decodes a PATCH /admin/settings field into dst, refusing
// both a JSON type mismatch and the literal null — see ssoSettingsWarning's
// own comment for why null needs its own check: encoding/json's Unmarshal
// treats null into a non-pointer destination as a silent no-op rather than
// an error, so a type check alone does not catch it.
func unmarshalSetting[T any](raw json.RawMessage, name string, dst *T) error {
	if err := refuseNullSetting(raw, name); err != nil {
		return err
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("%w: %s has the wrong type", user.ErrValidation, name)
	}
	return nil
}

// securityWarnings is what an administrator needs to know about how this
// instance is configured, as opposed to what it contains.
type securityWarnings struct {
	// InsecureSecrets names environment variables still set to a value this
	// project ships as an example. Names only — never the values.
	InsecureSecrets []string `json:"insecure_secrets"`

	// AttachmentScanning is what the scanner is actually doing, as opposed to
	// what the configuration says it should.
	//
	// Here because an operator should not have to read logs, or wait for an
	// upload to fail, to learn that scanning is degraded. The old behaviour
	// wrote one slog.Warn per skipped file and nothing else, so an instance
	// whose scanner had been dead for a month looked exactly like a healthy
	// one from the admin UI.
	AttachmentScanning scanStatus `json:"attachment_scanning"`

	// AttachmentStorage says whether uploads can be stored (#458). Probed on
	// each read, not remembered from startup, so it clears the moment the
	// directory is fixed.
	AttachmentStorage storageStatus `json:"attachment_storage"`

	// OAuthClientsWithoutGroups names the switched-on OAuth clients that see no
	// tickets because ticket scope is enforced and their service user is in no
	// group (#420). Always an array, empty when scope is not enforced. It stays
	// until every such client has a group or is disabled, which is why it is a
	// banner and not only the sentence on the save that turned scope on.
	OAuthClientsWithoutGroups []string `json:"oauth_clients_without_groups"`

	// ReopenTarget says whether the configured reopen target status has been
	// deactivated. Reopened tickets go to New meanwhile.
	ReopenTarget reopenTargetStatus `json:"reopen_target"`

	// Passkeys says whether passkeys can be used on this instance (#494).
	// They cannot when BASE_URL is an IP address, a single-label host or
	// non-ASCII, because a passkey is bound to a domain name.
	Passkeys passkeyStatus `json:"passkeys"`

	// Email says whether mail can be sent and whether it is being delivered
	// (#455, #456). Additive.
	Email emailStatus `json:"email"`

	// SAMLIdPCertificate is set when the live SAML IdP metadata has a signing
	// certificate that is expired or expires within 30 days (#619). Absent
	// otherwise, including while SAML is not loaded. Pasted metadata never
	// refreshes itself and an expired certificate fails every sign-in, so this is
	// the only warning before it happens.
	SAMLIdPCertificate *samlIdPCertStatus `json:"saml_idp_certificate,omitempty"`

	// SAMLMetadataRefresh is set when the hourly refresh of the IdP's metadata
	// cannot do its job or declined to apply what it fetched (#619): the metadata
	// URL is not https (problem http_url), the refreshed EntityID differs
	// (entity_id_changed), or it added a signing certificate that is not trusted yet
	// (new_certificate, with each one's fingerprint and expiry). The last two
	// need an administrator to re-save the SAML settings. Absent otherwise.
	SAMLMetadataRefresh *samlRefreshStatus `json:"saml_metadata_refresh,omitempty"`

	// OIDCIssuerHTTP is set while OIDC is enabled and its stored issuer is not
	// https (problem http_url): a 1.2 install's, which keeps loading but sends
	// the discovery document, the client secret and the sign-in code in the
	// clear. A save of a new issuer is refused unless it is https. Absent
	// otherwise.
	OIDCIssuerHTTP *oidcIssuerStatus `json:"oidc_issuer_http,omitempty"`

	// OIDCRedirectURLDiffers is set while OIDC is enabled and a stored redirect
	// URL is not the one BASE_URL gives: after the instance moved, a stored one
	// keeps sending people back to the old address. Absent when none is stored
	// (the default follows BASE_URL) or it matches.
	OIDCRedirectURLDiffers *oidcRedirectStatus `json:"oidc_redirect_url_differs,omitempty"`

	// SAMLRequiredNotLoaded is set while saml_enabled ("Require SAML for staff
	// and users") is on and SAML is not loaded: every staff and user password
	// sign-in is refused and there is no SAML button, so they cannot sign in.
	// Read from live state on each request, so it clears with no restart. Absent
	// otherwise, whatever the SAML fields hold while the switch is off.
	SAMLRequiredNotLoaded *samlRequiredStatus `json:"saml_required_not_loaded,omitempty"`

	// SAMLRequestsUnsigned is true while SAML is loaded and its sign-in requests
	// are not signed. Nobody can then confirm who they are through SAML.
	SAMLRequestsUnsigned bool `json:"saml_requests_unsigned"`

	// SAMLSignedUnconfirmed is true while requests are signed and no
	// administrator has said that this provider refuses unsigned ones. Nobody
	// can confirm who they are through SAML until then.
	SAMLSignedUnconfirmed bool `json:"saml_signed_unconfirmed"`

	// OriginRefused names up to five origins the origin guard refused in the
	// last 24 hours, most refused first (B4): an administrator who can still
	// sign in from the right address sees that others cannot, which is what a
	// BASE_URL that does not match the address people use looks like. Always an
	// array. Each entry is what a caller SENT, not something verified: Kind says
	// whether it is an Origin header ("origin") or the browser's own
	// Sec-Fetch-Site value ("fetch_site"), so the page can word it that way, and
	// the page must show Received as plain text. It is a sample, not a count of
	// every client: the guard remembers a bounded number of distinct origins, so
	// a noisy client (or a stranger sending many different ones) can crowd the
	// genuine one out of the list.
	OriginRefused []originRefusedWarning `json:"origin_refused"`

	// WebhookShortSecret names the webhooks whose stored secret is under 16
	// characters (runes): a secret that short, stored before 1.3.0, keeps
	// working and nothing else says it is weak. Ids and hosts only, never the
	// secret nor the rest of the URL. Always an array.
	WebhookShortSecret []shortSecretWebhook `json:"webhook_short_secret"`

	// MCPConnectionsNeedHTTPS is true when the MCP connections switch is on and
	// BASE_URL can no longer be the address of the OAuth server (not https, or it
	// gained a path): the endpoints answer as if connections were off, and the
	// switch says why (GET /admin/settings/policy, connections_base_url). Always
	// present.
	MCPConnectionsNeedHTTPS bool `json:"mcp_connections_need_https"`

	// TrustedProxiesUnset is true when OAuth requests have arrived from a
	// private or loopback address while TRUSTED_PROXIES is empty and BASE_URL is
	// not a loopback host: the shape of a reverse proxy the server was not told
	// about, so every OAuth limit and pending-request cap counts the proxy and not
	// the visitor. A per-process flag that stays until restart. Always present.
	TrustedProxiesUnset bool `json:"trusted_proxies_unset"`

	// SecretsAtRest is what this process's start found about the stored secrets.
	// Always present; see secretsAtRestStatus. Per process, like the flag above.
	SecretsAtRest secretsAtRestStatus `json:"secrets_at_rest"`

	// Update is set when the opt-in update check (#170) has found a release
	// newer than the one running. Absent otherwise, including while the check
	// is off. Read from the stored answer: this endpoint never causes a request.
	Update *updatecheck.Available `json:"update,omitempty"`
}

type originRefusedWarning struct {
	Received string    `json:"received"`
	Kind     string    `json:"kind"`
	Count    int       `json:"count"`
	Last     time.Time `json:"last"`
}

type shortSecretWebhook struct {
	ID   uuid.UUID `json:"id"`
	Host string    `json:"host"`
}

// originRefusedShown is the most refusals the warning lists, and
// originReceivedShown the most bytes of each. The guard already keeps at most
// this much; the handler does not rely on it, because what is listed was typed
// by a stranger.
const (
	originRefusedShown  = 5
	originReceivedShown = 200
)

// plainText is s as safe text for a log or a page: no control characters (C0,
// DEL and C1), no format characters (bidirectional overrides and isolates,
// zero-width characters, the byte order mark), no line or paragraph separator,
// at most max bytes (cut on a character boundary). The page puts it in a text
// node, so none of this is about markup; it keeps a stranger's bytes from
// changing how the text around them is drawn, as a right-to-left override does
// to the host it sits in.
func plainText(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) || r == utf8.RuneError {
			return -1
		}
		return r
	}, s)
	if len(s) > max {
		s = s[:max]
		for !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
	}
	return s
}

// originRefusals is the guard's recent refusals as the warning shows them.
func (s *Server) originRefusals(now time.Time) []originRefusedWarning {
	out := []originRefusedWarning{}
	if s.origin == nil {
		return out
	}
	for _, e := range s.origin.recentRefusals(now) {
		if len(out) == originRefusedShown {
			break
		}
		out = append(out, originRefusedWarning{
			Received: plainText(e.Received, originReceivedShown),
			Kind:     string(e.Kind),
			Count:    e.Count,
			Last:     e.Last,
		})
	}
	return out
}

// webhooksWithShortSecret lists the hooks whose stored secret is non-empty and
// under minWebhookSecretRunes characters (runes, not bytes, as everywhere
// a secret's length is judged).
func (s *Server) webhooksWithShortSecret(ctx context.Context) []shortSecretWebhook {
	out := []shortSecretWebhook{}
	hooks, err := s.authStore.ListWebhooks(ctx)
	if err != nil {
		// An unreadable list must not hide the other warnings (the SAML
		// certificate's expiry, the insecure secrets), so the endpoint still
		// answers 200 with an array. The failure is logged at ERROR (the error
		// names no webhook field, and the secrets are never logged), and an
		// empty array from this endpoint therefore means "none found" or
		// "could not look": only the log tells them apart.
		slog.ErrorContext(ctx, "listing webhooks for the security warnings failed", "error", err)
		return out
	}
	for _, h := range hooks {
		if h.Secret == "" || utf8.RuneCountInString(h.Secret) >= minWebhookSecretRunes {
			continue
		}
		host := ""
		if u, err := url.Parse(h.URL); err == nil {
			host = plainText(u.Host, originReceivedShown)
		}
		out = append(out, shortSecretWebhook{ID: h.ID, Host: host})
	}
	return out
}

type reopenTargetStatus struct {
	// Inactive is true when the setting names an existing, deactivated status.
	Inactive bool `json:"inactive"`
	// Name is the configured status name, set whenever Inactive is.
	Name string `json:"name,omitempty"`
}

// reopenTargetInactive reports the configured reopen target when it names a
// deactivated status. A name that matches nothing is not reported here: it
// already falls back to New and nobody picked a retired status.
func (s *Server) reopenTargetInactive(ctx context.Context) (reopenTargetStatus, error) {
	if s.reopenTargetCheck != nil {
		return s.reopenTargetCheck(ctx)
	}
	statuses, err := s.tickets.ListStatuses(ctx)
	if err != nil {
		return reopenTargetStatus{}, err
	}
	want := s.adminSvc.ReopenTargetStatusName(ctx)
	for _, st := range statuses {
		if st.Name == want && !st.Active {
			return reopenTargetStatus{Inactive: true, Name: want}, nil
		}
	}
	return reopenTargetStatus{}, nil
}

// reopenTargetWarning is the sentence for an inactive target, shared by the
// security warnings banner and the status response.
func reopenTargetWarning(name string) string {
	return "The reopen target status \"" + name + "\" is inactive, so reopened tickets are going to \"New\" instead. " +
		"Pick an active status under System, General, Ticket lifecycle, Reopen target status."
}

type passkeyStatus struct {
	Available bool `json:"available"`
	// Reason is why not, in the library's words. Empty when Available.
	Reason string `json:"reason"`
	// SuspendedRoles are the roles whose passkey requirement (#616c) is not
	// being enforced because passkeys are unavailable: TOTP is accepted for
	// them until BASE_URL is fixed. Always an array; empty unless passkeys are
	// unavailable, MFA is on and passkey_required_roles lists a role.
	SuspendedRoles []string `json:"suspended_roles"`
}

// emailStatus never carries a credential or an address: names of unset
// variables, two flags, and the worker's already-redacted error text.
type emailStatus struct {
	// Enabled is true when mail will be sent: a complete configuration and the
	// Send email switch on. The importer reads false as "safe to import".
	Enabled bool `json:"enabled"`
	// Source is where the configuration comes from: environment, settings or none.
	Source string `json:"source"`
	// SwitchedOff is true when a configuration is in force but the Send email
	// switch is off, so nothing is sent.
	SwitchedOff bool `json:"switched_off"`
	// PasswordUnreadable is true when the saved password does not open (sealed
	// under another SESSION_SECRET). Settings source only.
	PasswordUnreadable bool `json:"password_unreadable"`
	// StoredOverridden is true when the environment wins and saved settings are
	// also stored: they are kept, not in use. Informational; no banner.
	StoredOverridden bool `json:"stored_overridden"`
	// Missing names what is unset. Environment: the incomplete variable (SMTP_HOST
	// or SMTP_FROM). None: both. Settings: none. Never null.
	Missing []string `json:"missing"`
	// SignupWithoutEmail and GuestSubmissionWithoutEmail say a feature that
	// sends email is on while email is off (no mail will be sent: the switch is
	// off, or no complete configuration is set). Refused when turning it on;
	// reported for installs that already had it on. Follows enabled.
	SignupWithoutEmail          bool `json:"signup_without_email"`
	GuestSubmissionWithoutEmail bool `json:"guest_submission_without_email"`
	// Failing is true while email rows are retrying after an error or gave up
	// in the last day; LastError is the newest error text.
	Failing      bool   `json:"failing"`
	FailingCount int    `json:"failing_count"`
	LastError    string `json:"last_error"`
	// BrokenTemplates are edited email templates that no longer work with this
	// release (#158). A mail that uses one fails; reverting it clears the entry.
	BrokenTemplates []brokenTemplate `json:"broken_templates"`
	// FailedCount is the ticket and welcome mail that was given up on and can be sent
	// again. Unlike Failing it is not limited to the last day.
	FailedCount int `json:"failed_count"`
}

type storageStatus struct {
	// Writable is false while uploads are being refused with 503.
	Writable bool `json:"writable"`
	// Problem is the operating system's reason, without the path. Empty when
	// Writable.
	Problem string `json:"problem"`
}

type scanStatus struct {
	// Policy is off, required or permissive.
	Policy string `json:"policy"`

	// Configured reports whether an address is set at all.
	Configured bool `json:"configured"`

	// Reachable is the answer to a live ping, not a cached belief.
	Reachable bool `json:"reachable"`

	// Effect says in plain words what is happening to uploads right now,
	// because the combination of policy and reachability is not obvious and
	// this is the sentence an administrator actually needs.
	Effect string `json:"effect"`

	// PolicyExplicit reports that an administrator saved a valid policy, as
	// opposed to the default being derived from whether an address exists.
	PolicyExplicit bool `json:"policy_explicit"`

	// StaleOff is scanning off by default rather than by choice (#459): no
	// policy was ever saved, no scanner address is set anywhere, and the
	// instance already holds attachments. That is the state of a 1.2 install
	// whose scanner was opt-in under Compose; a deliberate "Do not scan"
	// makes PolicyExplicit true and clears it.
	StaleOff bool `json:"stale_off"`
}

// handleGetSecurityWarnings reports configuration problems that cannot be
// fixed from the UI but that an administrator must know about.
//
// Admin-only, and deliberately not part of the public /api/v1/site payload.
// Telling an anonymous visitor that this instance signs sessions with a
// publicly known key is not a warning, it is an invitation.
func (s *Server) handleGetSecurityWarnings(w http.ResponseWriter, r *http.Request) {
	problem := s.attachmentStorageProblem()
	unscoped := []string{}
	if s.adminSvc.TicketScopeEnforced(r.Context()) {
		names, err := s.authStore.ListOAuthClientsWithoutGroups(r.Context())
		if err != nil {
			handleError(w, err)
			return
		}
		if names != nil {
			unscoped = names
		}
	}
	// The email state is read for the whole route: a failed read is a 500.
	email, err := s.emailStatus(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	// An unreadable status list must not hide the other warnings: log it and
	// report no problem with the reopen target.
	reopen, err := s.reopenTargetInactive(r.Context())
	if err != nil {
		slog.ErrorContext(r.Context(), "checking the reopen target for the security warnings failed", "error", err)
		reopen = reopenTargetStatus{}
	}
	var update *updatecheck.Available
	if n, ok := updatecheck.Notice(r.Context(), s.adminSvc, version.Version); ok {
		update = &n
	}
	JSON(w, http.StatusOK, securityWarnings{
		Update:                    update,
		SAMLIdPCertificate:        s.samlIdPCertificateWarning(),
		SAMLMetadataRefresh:       s.samlMetadataRefreshWarning(r.Context()),
		OIDCIssuerHTTP:            s.oidcIssuerWarning(r.Context()),
		OIDCRedirectURLDiffers:    s.oidcRedirectWarning(r.Context()),
		SAMLRequiredNotLoaded:     s.samlRequiredNotLoadedWarning(r.Context()),
		SAMLRequestsUnsigned:      s.samlReachableNow() && !s.samlRequestsSigned(),
		SAMLSignedUnconfirmed:     s.samlRequestsSigned() && !s.samlMayProve(r.Context()),
		ReopenTarget:              reopen,
		InsecureSecrets:           s.cfg.InsecureSecrets(),
		AttachmentScanning:        s.scanStatus(r.Context()),
		AttachmentStorage:         storageStatus{Writable: problem == "", Problem: problem},
		OAuthClientsWithoutGroups: unscoped,
		Passkeys:                  s.passkeyStatus(r.Context()),
		Email:                     email,
		OriginRefused:             s.originRefusals(time.Now()),
		WebhookShortSecret:        s.webhooksWithShortSecret(r.Context()),
		MCPConnectionsNeedHTTPS:   s.connectionsNeedHTTPS(r.Context()),
		TrustedProxiesUnset:       s.trustedProxiesUnset.Load(),
		SecretsAtRest:             s.secretsAtRestStatus(),
	})
}

// secretsAtRestStatus is the start-time report of secrets at rest, as the
// security warnings show it. Names and counts only: never a value or ciphertext.
type secretsAtRestStatus struct {
	// KeyID names the SESSION_SECRET key this process started under (16 hex
	// characters). Empty when the process did not run the start check.
	KeyID string `json:"key_id"`

	// Plaintext is how many stored secrets were found in clear at the start and
	// sealed then. Nonzero after a start means a value was written in clear
	// (before the upgrade, or by hand) and has since been sealed.
	Plaintext int `json:"plaintext"`

	// Unreadable names the stored secrets that do not open under this key: each
	// reads as unset, and a webhook is paused. Locations, not values: for
	// example settings/oidc_client_secret or webhook_configs.secret/<id>. Always
	// an array.
	Unreadable []string `json:"unreadable"`

	// UnreadableTOTPAccounts counts the users.mfa_secret entries of Unreadable.
	UnreadableTOTPAccounts int `json:"unreadable_totp_accounts"`
}

// SetSecretsAtRest records what the start found about the stored secrets. main
// calls it once, after the start check and before the listener.
func (s *Server) SetSecretsAtRest(r atreststore.Report) {
	s.secretsAtRest.Store(&r)
}

func (s *Server) secretsAtRestStatus() secretsAtRestStatus {
	out := secretsAtRestStatus{Unreadable: []string{}}
	rep := s.secretsAtRest.Load()
	if rep == nil {
		return out
	}
	out.KeyID = rep.KeyID
	out.Plaintext = rep.Sealed
	out.Unreadable = append(out.Unreadable, rep.Unreadable...)
	for _, loc := range rep.Unreadable {
		if strings.HasPrefix(loc, "users.mfa_secret/") {
			out.UnreadableTOTPAccounts++
		}
	}
	return out
}

// samlRequiredStatus says why SAML is not loaded: "incomplete" when the stored
// IdP metadata, certificate or key is missing, "not_loaded" when all three are
// saved and the middleware is still not running (the metadata did not load, or
// it was refused).
type samlRequiredStatus struct {
	Reason string `json:"reason"`
}

// samlRequiredNotLoaded is the one definition of the hazard: saml_enabled
// ("Require SAML for staff and users") is on while SAML is not loaded. The
// save-time warning (samlRequiredButNotLoadedWarning) and the standing
// security warning below both ask it.
func (s *Server) samlRequiredNotLoaded(ctx context.Context) bool {
	return s.adminSvc.SAMLEnabled(ctx) && !s.samlReachableNow()
}

// samlRequiredNotLoadedWarning is the standing form of the warning a save gives:
// nil unless samlRequiredNotLoaded.
func (s *Server) samlRequiredNotLoadedWarning(ctx context.Context) *samlRequiredStatus {
	if !s.samlRequiredNotLoaded(ctx) {
		return nil
	}
	c, _ := s.storedSAMLSettings(ctx) // the signing switch is not looked at
	if !samlFieldsLookConfigured(c) {
		return &samlRequiredStatus{Reason: "incomplete"}
	}
	return &samlRequiredStatus{Reason: "not_loaded"}
}

func (s *Server) passkeyStatus(ctx context.Context) passkeyStatus {
	if s.passkeysAvailable() {
		return passkeyStatus{Available: true, SuspendedRoles: []string{}}
	}
	reason := s.passkeysReason
	if reason == "" {
		reason = "BASE_URL cannot be used as a passkey domain"
	}
	suspended := []string{}
	if s.adminSvc.MFAEnabled(ctx) {
		suspended = append(suspended, s.adminSvc.PasskeyRequiredRoles(ctx)...)
	}
	return passkeyStatus{Reason: reason, SuspendedRoles: suspended}
}

// emailStatus reports the one rule (On) and where its configuration came from.
// A failed read is an error for the whole route, and the handler answers 500.
// That is not a stop by itself: a 500 is not "enabled:false", and a caller
// that reads the body must refuse on any non-2xx status, as the importer does,
// or a guessed off would let it import. The 500 is what keeps a guess out.
func (s *Server) emailStatus(ctx context.Context) (emailStatus, error) {
	eff, _, err := s.effectiveEmail(ctx)
	if err != nil {
		return emailStatus{}, err
	}
	st := emailStatus{
		Enabled:            eff.On(),
		Source:             string(eff.Source),
		SwitchedOff:        eff.Configured() && !eff.SwitchOn,
		PasswordUnreadable: eff.PasswordUnreadable,
		StoredOverridden:   eff.StoredOverridden,
		Missing:            []string{},
		BrokenTemplates:    s.brokenTemplates(ctx),
	}
	switch eff.Source {
	case admin.SourceEnvironment:
		st.Missing = append(st.Missing, eff.EnvIncomplete...)
	case admin.SourceNone:
		st.Missing = append(st.Missing, "SMTP_HOST", "SMTP_FROM")
	}
	if !st.Enabled {
		st.SignupWithoutEmail = s.adminSvc.SelfSignupEnabled(ctx)
		st.GuestSubmissionWithoutEmail = s.adminSvc.GuestSubmissionEnabled(ctx)
	}
	if s.emailHealth != nil {
		// A failed read reports nothing wrong: a warning that fires on a
		// database hiccup is worse than one that stays quiet.
		if h, err := s.emailHealth.EmailHealth(ctx); err == nil && h.Failing > 0 {
			st.Failing, st.FailingCount, st.LastError = true, h.Failing, h.LastError
		}
		if n, err := s.emailHealth.CountFailedEmail(ctx); err == nil {
			st.FailedCount = int(n)
		}
	}
	return st, nil
}

// scanStatus pings the scanner rather than reporting what the settings say.
//
// The distinction is the point: "an address is configured" and "a scanner
// answers" are different facts, and only the second one protects anybody.
func (s *Server) scanStatus(ctx context.Context) scanStatus {
	// Display: a read that fails shows the environment's scanner for this page load.
	sc := s.scannerAt(s.adminSvc.AttachmentScanAddress(ctx))
	configured := sc.Configured()
	policy := s.adminSvc.AttachmentScanPolicy(ctx, configured)
	reachable := configured && sc.Ping(ctx) == nil

	st := scanStatus{
		Policy:     string(policy),
		Configured: configured,
		Reachable:  reachable,

		PolicyExplicit: s.adminSvc.AttachmentScanPolicyExplicit(ctx),
	}
	if policy == antivirus.PolicyOff && !st.PolicyExplicit && !configured {
		// A failed lookup reads as "no attachments": a banner that cries
		// wolf on a database hiccup is worse than one that stays quiet.
		st.StaleOff, _ = s.tickets.AnyAttachmentExists(ctx)
	}
	switch {
	case policy == antivirus.PolicyOff:
		st.Effect = "Attachments are not scanned. Uploads are accepted without being checked."
	case reachable:
		st.Effect = "Attachments are scanned before being accepted."
	case policy == antivirus.PolicyRequired:
		st.Effect = "The scanner is unreachable, so attachment uploads are being refused until it returns."
	default:
		st.Effect = "The scanner is unreachable and the policy is permissive, so attachments are being accepted WITHOUT being scanned."
	}
	return st
}

// validScannerAddr accepts the two forms the scanner can dial. Deliberately not
// a full URL parse: "tcp://host:port" is not a URL anyone else would parse the
// same way, and the only question is whether net.Dial will understand it.
func validScannerAddr(addr string) bool {
	switch {
	case strings.HasPrefix(addr, "unix://"):
		return len(strings.TrimPrefix(addr, "unix://")) > 0
	case strings.HasPrefix(addr, "tcp://"):
		hostport := strings.TrimPrefix(addr, "tcp://")
		host, port, err := net.SplitHostPort(hostport)
		return err == nil && host != "" && port != ""
	default:
		return false
	}
}

// hasSecretValue reports whether a stored secret holds anything.
//
// A JSON string is stored, so "" and a value of only whitespace both mean
// unset — an operator who pasted a stray space has not configured a key, and
// telling them they have would send them looking for a fault somewhere else.
func hasSecretValue(raw []byte) bool {
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		// Not a string: something wrote this key by another route. Present,
		// whatever it is.
		return len(raw) > 0
	}
	return strings.TrimSpace(v) != ""
}

// validateReputationConfig refuses two settings writes: one that would leave a
// commercial reputation provider enabled with no API key, and one whose toggle
// is not a boolean at all.
//
// It reads the STORED value for anything the write does not mention, because a
// PATCH is a patch: enabling VirusTotal in one request when its key was pasted
// in a previous one has to be allowed, and pasting the key and the toggle in
// the same request has to be allowed too. Validating the body alone would
// refuse the first, and validating the stored settings alone would refuse the
// second.
//
// EVERY provider's toggle is type-checked, including CIRCL's, and that is the
// part it is easy to skip. CIRCL has no key clause — hashlookup authenticates
// nobody, and a rule demanding one would leave the one keyless provider
// permanently unusable — but skipping the whole provider to reach that
// conclusion skipped the type check with it. The reader is GetBool, which
// answers false for anything that is not a JSON boolean, so a CIRCL toggle of
// "yes" was stored, answered 204, and read back as off: the operator is told
// their provider is on and the provider is never asked. A setting accepted and
// then ignored is the failure this handler refuses everywhere else.
//
// It looks only at providers the write mentions: a write that includes neither a
// provider's toggle nor its key is not refused because of that provider's stored
// state. See #394.
//
// The error message names the PROVIDER and never the key. There are three keys
// now, and an error string is the easiest place for a write-only secret to
// escape into a log.
func validateReputationConfig(ctx context.Context, adminSvc *admin.Service, body map[string]json.RawMessage) error {
	for _, p := range reputation.ProviderNames() {
		enabledKey, apiKeyKey, ok := admin.ReputationSettingKeys(p)
		if !ok {
			continue
		}

		// Only a provider this write mentions. The stored state of one it does not
		// mention is not this request's to judge: a provider enabled with no key can
		// only come from a database edit, and checking it here refused every write to
		// the settings, including the one that would fix it (#394). Such a provider
		// does no lookups (reputation.CanLookup), so nothing is accepted and ignored.
		_, togglePresent := body[enabledKey]
		keyPresent := false
		if apiKeyKey != "" {
			_, keyPresent = body[apiKeyKey]
		}
		if !togglePresent && !keyPresent {
			continue
		}

		enabled := adminSvc.ReputationEnabled(ctx, p)
		if raw, present := body[enabledKey]; present {
			if err := refuseNullSetting(raw, enabledKey); err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &enabled); err != nil {
				return fmt.Errorf("the %s toggle must be true or false", reputation.DisplayName(p))
			}
		}
		// Past the type check, the rest is the key rule, and it applies only
		// to a provider that is on and has a key to be missing.
		if !enabled || apiKeyKey == "" || !reputation.NeedsKey(p) {
			continue
		}

		key := adminSvc.ReputationKey(ctx, p)
		if raw, present := body[apiKeyKey]; present {
			var v string
			if err := json.Unmarshal(raw, &v); err != nil {
				return fmt.Errorf("the %s API key must be a string", reputation.DisplayName(p))
			}
			// Trimmed for the same reason the reader trims: a setting holding
			// nothing but spaces is not a key, and accepting it would put the
			// instance back in the state this rule exists to remove.
			key = strings.TrimSpace(v)
		}
		if key == "" {
			return fmt.Errorf("%s cannot be enabled without an API key", reputation.DisplayName(p))
		}
	}
	return nil
}
