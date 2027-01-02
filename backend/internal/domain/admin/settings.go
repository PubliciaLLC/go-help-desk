package admin

import (
	"context"
	"slices"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// Well-known setting keys. The settings table uses JSONB values so any
// JSON-serialisable type can be stored.
const (
	KeySAMLEnabled     = "saml_enabled"
	KeySAMLMetadataURL = "saml_metadata_url"
	// KeySAMLMetadataXML holds the IdP's metadata XML as pasted, the
	// alternative to the URL (#461). Public data, so not a secret setting.
	KeySAMLMetadataXML = "saml_metadata_xml"
	KeySAMLCertPEM     = "saml_cert_pem"
	KeySAMLKeyPEM      = "saml_key_pem"
	// KeySAMLMFAProfile is which identity provider's authentication-context
	// classes a SAML sign-in may say MFA with (#538): none (the default) |
	// standard | entra | entra-pki-only. Each is a fixed list in
	// auth.SAMLMFAProfile. Anything else reads as none.
	KeySAMLMFAProfile = "saml_mfa_profile"
	// KeySAMLSignRequests signs the authentication requests sent to the SAML
	// identity provider. Setup writes it on for a new install; no row (an
	// upgrade) is off. Once on, the app never turns it off.
	KeySAMLSignRequests = "saml_sign_requests"
	// KeySAMLSignedRequired is an administrator's statement that the identity
	// provider refuses unsigned requests, which this server cannot see. It holds
	// what the statement was about (server.samlRequestRoute), so it stops
	// counting when that changes. PUT /admin/saml writes it.
	KeySAMLSignedRequired = "saml_signed_required"
	// KeySAMLAuthTimeAttribute names the assertion attribute that says when the
	// person last signed in at the provider, for one whose AuthnInstant is only
	// the time the assertion was issued. No row or "" reads AuthnInstant.
	KeySAMLAuthTimeAttribute = "saml_auth_time_attribute"
	// KeyOIDCMFAProfile is the same as KeySAMLMFAProfile for an OIDC provider's amr and acr values:
	// none (the default) | standard | factors. Each is a fixed rule in
	// auth.OIDCMFAProfile. Anything else reads as none.
	KeyOIDCMFAProfile = "oidc_mfa_profile"

	KeyOIDCEnabled            = "oidc_enabled"
	KeyOIDCIssuerURL          = "oidc_issuer_url"
	KeyOIDCClientID           = "oidc_client_id"
	KeyOIDCClientSecret       = "oidc_client_secret"
	KeyOIDCRedirectURL        = "oidc_redirect_url"
	KeyGuestSubmissionEnabled = "guest_submission_enabled"
	// Whether a guest may attach files from the web page, and how big each may
	// be in MB (#445). Both widen what anonymous people can do, so both are
	// session-only (see settingPolicy). The first only takes effect while
	// guest submission is on; see Service.GuestAttachmentsEnabled.
	KeyGuestAttachmentsEnabled = "guest_attachments_enabled" // bool, default off
	KeyGuestAttachmentMaxMB    = "guest_attachment_max_mb"   // int, 1 to 100, default 5
	// The largest file any uploader may attach, in MB (#673): the instance-wide
	// per-file limit that used to be a constant. 1 to 100, default 25. Unset,
	// unreadable or out of range reads as the default; see
	// Service.AttachmentMaxMB. It is session-only (see settingPolicy) for the
	// reason attachment_allowed_types is: a leaked API key must not be able to
	// raise the limit and then upload with it. No migration: an install that
	// never sets it reads 25, which is what it always was.
	KeyAttachmentMaxMB = "attachment_max_mb" // int, 1 to 100, default 25
	// How many files guests may attach to one ticket, and how many uploads one
	// guest link may make per hour (#445). Small by default and for the same
	// reason as the other two: they bound what anonymous people can put on disk
	// and send through the scanner.
	KeyGuestAttachmentMaxPerTicket   = "guest_attachment_max_per_ticket"   // int, 1 to 50, default 5
	KeyGuestAttachmentUploadsPerHour = "guest_attachment_uploads_per_hour" // int, 1 to 30, default 3
	// Copy recipients (1.3.0). KeyGuestCCEnabled allows email-only CCs and their
	// links while guest submission is off: the third guest position (see
	// GuestPosition). KeyTicketCCEnabled is the master switch for CCs of every
	// kind. Both are absent (off) on an upgrade; setup writes them on only when
	// email is configured. The three limits are per ticket, per hour and per
	// address per day; see the Ticket CC limits constants below.
	KeyGuestCCEnabled              = "guest_cc_enabled"                  // bool, default off
	KeyTicketCCEnabled             = "ticket_cc_enabled"                 // bool, default off
	KeyTicketCCMaxPerTicket        = "ticket_cc_max_per_ticket"          // int, 1 to 25, default 10
	KeyTicketCCAddsPerHour         = "ticket_cc_adds_per_hour"           // int, 1 to 50, default 10
	KeyTicketCCNewPerAddressPerDay = "ticket_cc_new_per_address_per_day" // int, 1 to 20, default 3
	KeyTicketCCGuestAddsPerDay     = "ticket_cc_guest_adds_per_day"      // int, 4 to 1000, default 100
	// Whether a copy recipient may upload files, through its own link or signed in (S8). Separate from
	// guest_attachments_enabled, which governs the guest's own link and the
	// guest's submissions: a copy's upload (through its link or signed in) is off until this is turned on, and
	// absent reads off. It is read in every position where copy links exist.
	KeyTicketCCAttachmentsEnabled = "ticket_cc_attachments_enabled" // bool, default off

	KeySLAEnabled             = "sla_enabled"
	KeyMFAEnabled             = "mfa_enabled"
	KeyMFAEnforcedRoles       = "mfa_enforced_roles"
	KeyReopenWindowDays       = "reopen_window_days"
	KeyReopenTargetStatusName = "reopen_target_status_name"
	KeyAttachmentScanPolicy   = "attachment_scan_policy" // off | required | permissive
	KeyAttachmentScanAddress  = "attachment_scan_address"
	KeySiteName               = "site_name"
	KeySiteLogoURL            = "site_logo_url"
	// What a phone prints under the icon on its home screen (#708): up to
	// SiteShortNameMaxRunes characters. Empty or unset means the site name.
	// Not session-only: it is branding, as KeySiteName is.
	KeySiteShortName = "site_short_name" // string

	// Whether a Closed ticket can be force-reopened at all and, if so, by whom:
	// off | admin | staff_admin (#349). Closed is terminal by default; this is
	// the escape hatch an operator opts into. Requesters never can, whatever it
	// says. The values and the rule are ticket.ReopenPolicy* and
	// ticket.CanForceReopen; this package only stores the choice.
	KeyClosedReopenPolicy = "closed_reopen_policy"

	// Where an audit view shows a requester (a student, a patient, a
	// customer) as "Requester" instead of by name (#362): admin_log (the
	// admin-wide log only), ticket_log (each ticket's Activity feed only) or
	// everywhere, the default. Staff and admin actors are always named.
	KeyAuditMaskRequesterNames = "audit_mask_requester_names"

	// What this instance accepts as an attachment: a JSON array of lowercase
	// extensions with the leading dot, e.g. [".pdf", ".png"]. An empty array
	// is a legitimate choice and means no attachments at all, not "unset".
	KeyAttachmentAllowedTypes = "attachment_allowed_types" // []string

	// What happens to an upload the scanner calls infected: refuse it, or
	// accept it wrapped and loudly labelled. Default refuse — an ordinary help
	// desk should not start storing malware because nobody said otherwise.
	KeyAttachmentInfectedHandling = "attachment_infected_handling" // refuse | quarantine

	// What happens to an upload whose content contradicts the extension it
	// arrived under, when the type it turned out to be is not one this
	// instance accepts: refuse it, or accept it wrapped and loudly renamed.
	//
	// Default refuse, which is what every release before this one did — a
	// 415. Relaxing a security control in an upgrade nobody opted into is the
	// wrong default for a behaviour only some deployments want. The wrap
	// exists for the IT or security team whose tickets are *about* suspicious
	// files, where refusing the attachment refuses the ticket's whole point.
	//
	// Deliberately the same shape, the same words and the same default as
	// KeyAttachmentInfectedHandling above, because it is the same decision
	// about a different question: does this instance store a file it has
	// reason to distrust, or turn it away? The two stay independent — "the
	// scanner named this" and "the content is not what the name says" are not
	// the same claim, and an operator may reasonably keep one and refuse the
	// other.
	KeyAttachmentMismatchHandling = "attachment_mismatch_handling" // refuse | wrap

	// An administrator's override of each per-user staff-email switch (#441):
	// user (leave it to each person, the default) | on | off, for everyone.
	// The switches themselves are columns on users; see
	// notification.StaffOverrides for how an override applies.
	KeyStaffEmailAssignedOverride = "staff_email_assigned_override"
	KeyStaffEmailActivityOverride = "staff_email_activity_override"
	KeyStaffEmailGroupOverride    = "staff_email_group_override"
	// The fourth switch, SLA alerts (#670), with the same values and reader.
	KeyStaffEmailSLAOverride = "staff_email_sla_override"

	// Whether the SLA sweep announces what it stamps: sla.breached and
	// sla.at_risk, mail and webhooks alike (#670). Off, the sweep still stamps
	// and raises nothing.
	KeySLAAlertsEnabled = "sla_alerts_enabled"

	// Whether this instance asks each reputation service about a quarantined
	// attachment's SHA-256, and the key it asks with.
	//
	// Four independent toggles rather than one selected provider, because the
	// four answer different questions and neither subsumes another: VirusTotal
	// counts engines, CIRCL says whether a catalogue has the file on record. A
	// sample one calls "detected" and another calls "known" is telling staff
	// something either alone would hide. Every enabled provider is queried and
	// every answer is stored; the row shows the worst of them and expands to
	// all.
	//
	// All four off is how the lookup is off, and it is a supported
	// configuration rather than a broken one: it means this instance judges
	// attachments by its own scanner alone, which is a complete answer and the
	// legitimate choice of an operator who cannot send customer file hashes
	// anywhere.
	//
	// ENABLING A PROVIDER REQUIRES ITS KEY. The settings endpoint refuses the
	// write with invalid_reputation_config, naming the provider that lacks
	// one. That is the same rule as everywhere else in that handler — a
	// setting accepted and then ignored is worse than a refusal — and it
	// disposes of the old "enabled but silently doing nothing" state by making
	// it unreachable.
	//
	// The keys are write-only over the API: see SecretKeys and settingPolicy below. They are never logged, never wrapped into an
	// error and never returned to a client. There are three of them now, which
	// is three times the number of places that rule can be broken.
	//
	// All seven are session-gated: see settingPolicy. The toggles decide
	// where customers' file hashes go and the keys decide whether they go
	// anywhere, and neither is a decision a leaked API key may make.
	KeyAttachmentReputationVirusTotalEnabled   = "attachment_reputation_virustotal_enabled"   // bool
	KeyAttachmentReputationVirusTotalKey       = "attachment_reputation_virustotal_key"       // write-only
	KeyAttachmentReputationMetaDefenderEnabled = "attachment_reputation_metadefender_enabled" // bool
	KeyAttachmentReputationMetaDefenderKey     = "attachment_reputation_metadefender_key"     // write-only
	KeyAttachmentReputationPolySwarmEnabled    = "attachment_reputation_polyswarm_enabled"    // bool
	KeyAttachmentReputationPolySwarmKey        = "attachment_reputation_polyswarm_key"        // write-only

	// CIRCL has no key setting at all, and the absence is the decision.
	//
	// hashlookup authenticates nobody, so there is no key an operator could
	// supply. An empty box beside the other three is a box somebody feels
	// obliged to fill, and then goes looking for a fault when the feature
	// works without it.
	KeyAttachmentReputationCIRCLEnabled = "attachment_reputation_circl_enabled" // bool

	// How often a stored verdict is re-checked: weekly, biweekly (the
	// default), monthly, quarterly or never.
	//
	// A verdict decays, which is the whole reason this exists. New signatures
	// catch old malware, and a sample nobody had submitted when we asked is
	// precisely the one that gets submitted a week later — so a quarantined
	// attachment could sit on a ticket reading "0 of 78 engines" indefinitely
	// while the real answer changed months ago.
	//
	// It governs only the automatic re-check, and only for a non-detected
	// verdict: a detection never expires, and staff can always ask again by
	// hand. "never" turns the automatic half off and nothing else.
	//
	// An unrecognised value falls back to biweekly, and the settings endpoint
	// refuses the write outright with invalid_reputation_refresh — same rule,
	// and the same reason, as the scan policy.
	KeyAttachmentReputationRefresh = "attachment_reputation_refresh" // weekly | biweekly | monthly | quarterly | never

	// Registration settings.
	KeyAllowedEmailDomains     = "allowed_email_domains"     // []string — empty = unrestricted for SAML JIT
	KeySelfSignupEnabled       = "self_signup_enabled"       // bool
	KeyOpenRegistrationEnabled = "open_registration_enabled" // bool — allow signup with no domain restriction

	// The networks whose sign-ins never wait for a password check (addresses and
	// CIDR ranges). Not TRUSTED_PROXIES: that names proxies, this names people.
	KeyTrustedNetworks = "trusted_networks" // []string

	// Tracking-number prefix, e.g. the GHD in GHD-2026-000001. Uppercase
	// letters and digits, 1-8 characters. Changing it affects only tickets
	// created afterwards; existing tracking numbers are never rewritten,
	// because they are already in customers' inboxes.
	KeyTicketPrefix = "ticket_prefix" // string

	// Ticket visibility. Off by default: every release before this let any
	// staff member see every ticket, and switching that on silently during an
	// upgrade would hide tickets people are working on.
	KeyTicketScopeEnforced = "ticket_scope_enforced" // bool

	// Which levels of the Category > Type > Item tree a caller who is not staff
	// may see (#711). All three are off by default, upgraded installs included,
	// and an absent row reads false, so no migration seeds them. Session-only
	// (see settingPolicy): turning one on publishes names to every registered
	// user or to the anonymous internet.
	//
	// The three are stored as written; what a caller actually sees is decided
	// in one place, catalogue.VisibleLevels (the guest levels need guest
	// submission, and Items needs Types). An absent row reads off (a fresh
	// install); an upgraded install has all three stored on by 000082.
	KeyUsersShowItems  = "users_show_items"  // bool: registered requesters see the Item
	KeyGuestsShowTypes = "guests_show_types" // bool: guests see the Type
	KeyGuestsShowItems = "guests_show_items" // bool: guests see the Item (needs Types)

	// JSON array of role names that may open the Available view (tickets with
	// no assignee group and no assignee user), beside administrators, who
	// always may. Absent means admins only. Accepted values are admin and
	// staff; see Service.AvailableQueueAllowed. #676.
	KeyAvailableQueueRoles = "available_queue_roles"

	// Auto-assign settings. Group takes priority over users; if neither is set, tickets stay unassigned.
	KeyAutoAssignGroupID = "auto_assign_group_id" // string UUID — assign new tickets to this group
	KeyAutoAssignUserIDs = "auto_assign_user_ids" // []string UUIDs — round-robin among these users

	// Whether staff may see the field-level before/after diff on an audit
	// entry, in the per-ticket Activity feed and the admin-wide audit view
	// alike. Off by default, same reasoning as KeyTicketScopeEnforced: every
	// release before this showed staff only the action/actor/timestamp
	// (#325), and turning a wider disclosure on silently during an upgrade is
	// not this setting's call to make. Admins are unaffected — this only
	// narrows what staff sees, never what an admin sees — and reporters never
	// see the diff regardless of this setting; #129 carved that out
	// separately as a fact about the reporter's own visibility, not staff's.
	KeyStaffCanViewTicketChangeHistory = "staff_can_view_ticket_change_history" // bool

	// Whether staff may see the "followed" and "unfollowed" entries (#441).
	// Administrators always do, and a requester never does. Off by default for
	// the reason the setting above is: following is new, and what it records
	// about a colleague is not something to start showing during an upgrade.
	// Staff always see the current list of followers on the ticket; this is
	// only about the history of who followed and unfollowed when.
	KeyStaffCanViewFollowAudit = "staff_can_view_follow_audit" // bool

	// Whether staff may create their own API keys (#450). Administrators always
	// can, and a requester never can: this is the one switch, with no per-user
	// permission beside it. Off by default, because a key is a long-lived
	// bearer credential that acts as its owner, and a release that quietly
	// let every staff member mint one would be changing who holds such
	// credentials without anyone deciding it. It governs creating a key only;
	// see Service.StaffCanCreateAPIKeys.
	KeyStaffCanCreateAPIKeys = "staff_can_create_api_keys" // bool

	// The longest a new API key may live, in whole years (#450): 1 to 5, or
	// APIKeyNoLimit (-1) for "Never". The admin slider has those six stops.
	// 0 is refused rather than meaning either thing. Unset reads as APIKeyMaxLifetimeDefault. It is checked when a key
	// is created and never when one is used, so lowering it does not break a key
	// that already exists; those are marked in the key lists instead.
	KeyAPIKeyMaxLifetimeYears = "api_key_max_lifetime_years" // int

	// How many days an audit entry is kept before the retention sweep hard-
	// deletes it. Unset, zero or negative means forever — see
	// admin.Service.AuditRetentionDays for why the fallback points that way.
	KeyAuditRetentionDays = "audit_retention_days" // int

	// How many days an account may stay on a password hash made below the
	// current bcrypt cost before sign-in is refused and the person must reset
	// their password (#453). Counted from KeyPasswordRehashStartedAt.
	// Settings → Authentication → Passwords; default PasswordRehashGraceDefault.
	KeyPasswordRehashGraceDays = "password_rehash_grace_days" // int

	// When 1.3.0 first ran against this database (an RFC 3339 string); the N
	// days above are counted from it. Migration 000044 writes it, once, and
	// nothing else does: PATCH /admin/settings refuses it as read-only and the
	// settings dump leaves it out, so the clock cannot be restarted from the API.
	//
	// A settings row rather than instance_secrets: that table holds secrets (its
	// name column is a CHECK allowlist and its value must be at least 32 bytes),
	// and a date is neither. Listed in KnownKeys because the migration seeds it
	// (see TestUpdateSettings_EveryMigrationSeededKeyIsKnown).
	KeyPasswordRehashStartedAt = "password_rehash_started_at"

	// Whether this instance may ask GitHub once a week for the latest release
	// (#170). Off unless an administrator chooses it, upgraded installs
	// included: it is a request to a third party that an upgrade must not
	// start on anyone's behalf. Asked at setup and, on an upgraded install, by
	// the post-upgrade wizard. Unset reads as off.
	KeyUpdateCheckEnabled = "update_check_enabled" // bool

	// The last update check: {"checked_at": RFC 3339, "latest": "1.4.0"}.
	// Written only by the checker. PATCH /admin/settings refuses it and the
	// settings dump leaves it out (see IsServerKeptKey); the admin notice
	// reads it through GET /admin/security-warnings. It is a settings row so
	// that a restart does not forget when the last check was and ask again.
	KeyUpdateCheckResult = "update_check_result"

	// Set once the 1.3.0 setup question or the post-upgrade wizard has been
	// answered or skipped, so neither shows again. Setup writes it true on a
	// fresh install; an install that upgraded to 1.3.0 never ran that setup, so
	// the key being absent is exactly "this install has not been asked".
	KeyPostUpgrade130Seen = "post_upgrade_130_seen" // bool

	// Whether people may connect AI assistants to the MCP endpoint with OAuth
	//. Absent reads as off, which is what an upgraded 1.2 install has;
	// setup writes true on a fresh install whose BASE_URL is usable. See
	// Service.MCPConnectionsEnabled. Step-up (settingPolicy): turning it
	// on lets people hand a credential for their account to a program.
	KeyMCPConnectionsEnabled = "mcp_connections_enabled" // bool

	// Where an assistant may be sent back to after a person approves it: a
	// JSON array of redirect URIs, URI prefixes ending in "/", hosts and
	// "localhost". Absent or [] means no restriction. The reader only hands the
	// raw JSON over; connection.ParseAllowList reads it and fails closed.
	// Step-up (settingPolicy): the list is what stops an app that
	// calls itself by a trusted name.
	KeyMCPConnectionRedirectHosts = "mcp_connection_redirect_hosts" // JSON array of strings

	// Whether the MCP endpoint (/mcp) answers at all. On when absent, so an upgrade
	// changes nothing; an administrator turns it off. Off, every MCP request is
	// answered 404 after the Origin guard and before authentication, whatever the
	// credential. Turning it off revokes nothing: sessions, keys and OAuth clients
	// stay valid for the REST API. Read by Service.MCPEnabled.
	KeyMCPEnabled = "mcp_enabled" // bool

	// Outgoing email (#872). The six configuration rows are written only by
	// the SMTP route (WriterRoute), never by PATCH, because a save must also
	// check the environment and the password rule (see smtp.go). The password
	// is write-only and sealed at rest. The switch is a pause, not
	// configuration: it works whatever the source, and no row means on.
	KeySMTPHost     = "smtp_host"     // string, lowercased
	KeySMTPPort     = "smtp_port"     // int, 1 to 65535, default 587
	KeySMTPUser     = "smtp_user"     // string
	KeySMTPFrom     = "smtp_from"     // string, mailbox
	KeySMTPSecurity = "smtp_security" // auto | starttls | tls | none
	KeySMTPPassword = "smtp_password" // string, write-only, sealed
	KeySMTPEnabled  = "smtp_enabled"  // bool, absent reads as on
)

// Values of api_key_max_lifetime_years.
const (
	APIKeyMaxLifetimeDefault = 2
	APIKeyMaxLifetimeMax     = 5
	// APIKeyNoLimit is the "Never" stop: keys may be made without an expiry.
	APIKeyNoLimit = -1
)

// ValidAPIKeyMaxLifetime reports whether v is one of the slider's six stops.
func ValidAPIKeyMaxLifetime(v int) bool {
	return v == APIKeyNoLimit || (v >= 1 && v <= APIKeyMaxLifetimeMax)
}

// A guest's per-file maximum in MB (#445): the slider runs from Min to Max.
// The instance-wide attachment maximum (attachment_max_mb, #673) caps it
// wherever that is lower; the slider's range is the administrator's intent,
// not a promise the server can keep.
const (
	GuestAttachmentMaxMBDefault = 5
	GuestAttachmentMaxMBMin     = 1
	GuestAttachmentMaxMBMax     = 100
)

// The instance-wide per-file maximum in MB (#673): 1 to 100, 25 by default.
// 100 is the stock clamd StreamMaxLength and MaxFileSize (ClamAV 0.105 and
// later), and what the limit costs grows with it; 1 is the floor because an
// empty attachment_allowed_types already means "no attachments".
const (
	AttachmentMaxMBDefault = 25
	AttachmentMaxMBMin     = 1
	AttachmentMaxMBMax     = 100
)

// ValidAttachmentMaxMB reports whether v is in the instance-wide limit's range.
func ValidAttachmentMaxMB(v int) bool {
	return v >= AttachmentMaxMBMin && v <= AttachmentMaxMBMax
}

// The per-ticket cap and the hourly rate for guest uploads (#445).
const (
	GuestAttachmentMaxPerTicketDefault = 5
	GuestAttachmentMaxPerTicketMin     = 1
	GuestAttachmentMaxPerTicketMax     = 50

	GuestAttachmentUploadsPerHourDefault = 3
	GuestAttachmentUploadsPerHourMin     = 1
	GuestAttachmentUploadsPerHourMax     = 30
)

// ValidGuestAttachmentMaxPerTicket reports whether v is in the cap's range.
func ValidGuestAttachmentMaxPerTicket(v int) bool {
	return v >= GuestAttachmentMaxPerTicketMin && v <= GuestAttachmentMaxPerTicketMax
}

// ValidGuestAttachmentUploadsPerHour reports whether v is in the rate's range.
func ValidGuestAttachmentUploadsPerHour(v int) bool {
	return v >= GuestAttachmentUploadsPerHourMin && v <= GuestAttachmentUploadsPerHourMax
}

// The copy-recipient limits (1.3.0): how many CCs one ticket may have, how many
// adds one person may make an hour, and how many new addresses a requester may
// copy in one day across the help desk.
const (
	TicketCCMaxPerTicketDefault = 10
	TicketCCMaxPerTicketMin     = 1
	TicketCCMaxPerTicketMax     = 25

	TicketCCAddsPerHourDefault = 10
	TicketCCAddsPerHourMin     = 1
	TicketCCAddsPerHourMax     = 50

	TicketCCNewPerAddressPerDayDefault = 3
	TicketCCNewPerAddressPerDayMin     = 1
	TicketCCNewPerAddressPerDayMax     = 20

	// TicketCCGuestAddsPerDay is the copies the whole guest side may add in a day.
	// Its minimum is 4, so one client's share of it (a quarter) is at least 1.
	TicketCCGuestAddsPerDayDefault = 100
	TicketCCGuestAddsPerDayMin     = 4
	TicketCCGuestAddsPerDayMax     = 1000
)

// ValidTicketCCMaxPerTicket reports whether v is in the per-ticket limit's range.
func ValidTicketCCMaxPerTicket(v int) bool {
	return v >= TicketCCMaxPerTicketMin && v <= TicketCCMaxPerTicketMax
}

// ValidTicketCCAddsPerHour reports whether v is in the hourly limit's range.
func ValidTicketCCAddsPerHour(v int) bool {
	return v >= TicketCCAddsPerHourMin && v <= TicketCCAddsPerHourMax
}

// ValidTicketCCNewPerAddressPerDay reports whether v is in the daily limit's range.
func ValidTicketCCNewPerAddressPerDay(v int) bool {
	return v >= TicketCCNewPerAddressPerDayMin && v <= TicketCCNewPerAddressPerDayMax
}

// ValidTicketCCGuestAddsPerDay reports whether v is in the guest side's daily limit's range.
func ValidTicketCCGuestAddsPerDay(v int) bool {
	return v >= TicketCCGuestAddsPerDayMin && v <= TicketCCGuestAddsPerDayMax
}

// ValidGuestAttachmentMaxMB reports whether v is on the slider.
func ValidGuestAttachmentMaxMB(v int) bool {
	return v >= GuestAttachmentMaxMBMin && v <= GuestAttachmentMaxMBMax
}

// The N in "after N days" for password_rehash_grace_days.
const (
	PasswordRehashGraceDefault = 30
	PasswordRehashGraceMin     = 1
	PasswordRehashGraceMax     = 365
)

// AuditRetentionForever is what AuditRetentionDays returns when the audit log
// is kept indefinitely, which is the default and what every release before
// #129 did by having nothing prune at all. Named rather than a bare 0 so the
// sweep's "is pruning on" test reads as a question about retention instead of
// a comparison against a magic number.
const AuditRetentionForever = 0

// AuditRetentionMaxDays bounds audit_retention_days, because an unbounded one
// deletes the entire log.
//
// The sweep computes its cutoff with time.Time.AddDate(0, 0, -days). For a
// large enough days that wraps, and a wrapped cutoff is frequently in the
// FUTURE — max int64 produces tomorrow — so "keep for 25 quintillion days"
// becomes "delete everything, including today". An admin typing a very large
// number to mean "effectively forever" gets the exact opposite, and the
// setting still reads back as the huge number afterwards.
//
// A century is past any real retention policy and nowhere near the wrap, and
// an operator who genuinely wants forever has 0, which is already the
// default. Checked at the handler AND re-checked in AuditRetentionDays: the
// sweep should not trust a row it did not validate, since a value can reach
// the table by a route the handler never saw.
//
// 36525, not 36500. A Gregorian century averages 36524.25 days — 146097 per
// 400 years — so 100 x 365 is roughly 24 days short of one, and this comment
// would have claimed a century while the number bought 99.93 years. The
// difference buys nobody anything; getting it right costs nothing and stops
// the comment being the kind of statement that is almost true. 36525 covers
// any hundred-year span, leap days included.
const AuditRetentionMaxDays = 36525

// The two values KeyAttachmentInfectedHandling takes.
//
// Spelled out as constants rather than compared against literals because the
// difference between them is whether this instance stores malware, and a typo
// in a string comparison there fails silently in the permissive direction.
const (
	InfectedHandlingRefuse     = "refuse"
	InfectedHandlingQuarantine = "quarantine"
)

// ValidInfectedHandling reports whether v is a value the setting accepts.
//
// Used by the settings endpoint to refuse a write, not by the reader: the
// reader falls back to "refuse", so an unrecognised value is safe but
// baffling. Refusing it at save time says what is wrong instead. Same shape,
// and the same reasoning, as attachment.ValidScanPolicy.
func ValidInfectedHandling(v string) bool {
	return v == InfectedHandlingRefuse || v == InfectedHandlingQuarantine
}

// The two values KeyAttachmentMismatchHandling takes.
//
// Constants rather than literals for the same reason as the infected-handling
// pair: the difference between them is whether this instance stores a file it
// has decided it cannot identify, and a typo in a string comparison there
// fails silently in the permissive direction.
const (
	MismatchHandlingRefuse = "refuse"
	MismatchHandlingWrap   = "wrap"
)

// ValidMismatchHandling reports whether v is a value the setting accepts.
//
// Used by the settings endpoint to refuse a write, not by the reader: the
// reader falls back to "refuse", so an unrecognised value is safe but
// baffling — an operator who typed "zip", saw a 204 and expected their
// triage instance to start accepting mislabelled files has been told nothing.
// Same shape, and the same reasoning, as ValidInfectedHandling.
func ValidMismatchHandling(v string) bool {
	return v == MismatchHandlingRefuse || v == MismatchHandlingWrap
}

// KeyPasskeyRequiredRoles lists the roles whose members must finish every
// sign-in with a passkey (#616c): a JSON array of role names, seeded []. Its own
// list; nothing writes mfa_enforced_roles on its behalf. That a listed role is
// thereby MFA-enforced is computed when read (Service.MFARequiredFor).
const KeyPasskeyRequiredRoles = "passkey_required_roles"

// Store is the persistence interface for the key/value settings table.
type Store interface {
	Get(ctx context.Context, key string) ([]byte, error) // returns raw JSON value
	Set(ctx context.Context, key string, value []byte) error
	// SetMany writes every value and, when entry is not nil, the audit entry
	// that records them: all or none.
	SetMany(ctx context.Context, values map[string][]byte, entry *audit.Entry) error
	List(ctx context.Context) (map[string][]byte, error)
}

// SPPairStore is what a Store implements to write the SAML service-provider
// certificate and key together with the audit entry that records it, in one
// transaction (see Service.SetSAMLSPPair). A separate interface because only the
// database store can; the settings fakes need not.
type SPPairStore interface {
	SetSAMLSPPair(ctx context.Context, certPEM, keyPEM string, ifAbsent bool, e audit.Entry) (written bool, err error)
}

// LinksKept is an administrator's word that the provider From is now called To:
// the accounts linked there stay linked. Protocol is "saml" or "oidc".
type LinksKept struct{ Protocol, From, To string }

// LinkKeeper is what a Store implements to save a provider's settings and move the
// links in one transaction; separate for the reason SPPairStore is. moved is the
// audit entry for the move; the store adds how many accounts moved, as "count".
type LinkKeeper interface {
	SetManyKeepingLinks(ctx context.Context, values map[string][]byte, entry *audit.Entry, k LinksKept, moved audit.Entry) error
}

// Writer says who may change a setting through PATCH /admin/settings.
type Writer int

const (
	WriterSession Writer = iota + 1 // a signed-in session
	WriterStepUp                    // a session that proved itself in the last 15 minutes
	WriterServer                    // nobody: the server writes it (readonly_setting)
	WriterRoute                     // a dedicated route writes it, and PATCH refuses it
)

// Dump says what GET /admin/settings shows of a setting.
type Dump int

const (
	DumpShown  Dump = iota + 1 // the value (choice settings: the value in force)
	DumpFlag                   // a write-only secret: <key>_set true|false
	DumpHidden                 // not shown
)

// SettingPolicy is the two decisions every setting needs: who may write it and
// what the dump shows of it.
type SettingPolicy struct {
	Writer Writer
	Dump   Dump
	// SessionRead: a machine credential is not shown this setting by the dump,
	// its flag either. The SSO configuration is read in a session only, as it
	// is written.
	SessionRead bool
}

// settingPolicy is every setting there is (docs/DESIGN.md, API hardening ->
// Settings). KnownKeys, IsKnownKey, IsServerKeptKey, StepUpKeys and
// SecretKeys are read from it, and a test fails for a Key constant that is not a
// row, so a setting cannot be added without both decisions. A new setting is one line here.
//
// No setting is writable by a machine credential: the review of 1.3.0 found
// nine keys a key could still change that decide who may reopen, what mail
// staff get, what the sign-in page says and how tickets are numbered, and none
// of them was ordinary configuration. WriterRoute is the fourth Writer: the
// outgoing-mail rows, which only their own route may change, because a save
// must check the environment and the password rule first.
var settingPolicy = func() map[string]SettingPolicy {
	session := SettingPolicy{Writer: WriterSession, Dump: DumpShown}
	// Changing these decides who may sign in or how, what the instance will
	// accept and keep, or sends data to a place of the caller's choosing: a
	// session is not enough, it must have proved itself lately.
	stepUp := SettingPolicy{Writer: WriterStepUp, Dump: DumpShown}
	// A secret nobody may read back: the dump says only whether one is stored.
	secret := func(w Writer) SettingPolicy { return SettingPolicy{Writer: w, Dump: DumpFlag} }
	// The identity provider's address, its metadata and its client: a map of the
	// sign-in, so a key may not read it either (the dedicated routes refuse it too).
	sessionOnly := func(p SettingPolicy) SettingPolicy { p.SessionRead = true; return p }
	// Written by the server alone, and never shown (the settings page sends the
	// dump back on save).
	server := SettingPolicy{Writer: WriterServer, Dump: DumpHidden}
	// Written by the outgoing-mail route alone, and never shown by the dump.
	route := SettingPolicy{Writer: WriterRoute, Dump: DumpHidden}

	return map[string]SettingPolicy{
		KeySAMLEnabled: sessionOnly(stepUp), KeySAMLMetadataURL: sessionOnly(stepUp), KeySAMLMetadataXML: sessionOnly(stepUp),
		KeySAMLCertPEM: sessionOnly(stepUp), KeySAMLKeyPEM: sessionOnly(secret(WriterStepUp)),
		KeyOIDCEnabled: sessionOnly(stepUp), KeyOIDCIssuerURL: sessionOnly(stepUp), KeyOIDCClientID: sessionOnly(stepUp),
		KeyOIDCClientSecret: sessionOnly(secret(WriterStepUp)), KeyOIDCRedirectURL: sessionOnly(stepUp),
		// Which of the provider's claims count as a proved factor: it decides
		// who may add or replace a factor, so it asks like the rest of the SSO
		// configuration, and a key may not read it either.
		KeySAMLSignRequests: sessionOnly(stepUp),
		// Which time a SAML confirmation is judged by.
		KeySAMLAuthTimeAttribute: sessionOnly(stepUp),
		KeySAMLMFAProfile:        sessionOnly(stepUp), KeyOIDCMFAProfile: sessionOnly(stepUp),
		KeyMFAEnabled: stepUp, KeyMFAEnforcedRoles: stepUp, KeyPasskeyRequiredRoles: stepUp,
		// Exempts whoever is on it from the limit that keeps a flood of sign-ins
		// off the processors.
		KeyTrustedNetworks:     stepUp,
		KeyAllowedEmailDomains: stepUp, KeySelfSignupEnabled: stepUp, KeyOpenRegistrationEnabled: stepUp,
		KeyStaffCanCreateAPIKeys: stepUp, KeyAPIKeyMaxLifetimeYears: stepUp, KeyPasswordRehashGraceDays: stepUp,
		// Pointed at a daemon of the caller's choosing, the scanner receives
		// every upload and answers "clean": a standing channel.
		KeyAttachmentScanAddress: stepUp,
		// The one setting that destroys evidence.
		KeyAuditRetentionDays: stepUp,
		// What the instance will accept and keep. The scanner's address is
		// step-up because a hostile daemon answers "clean"; the policy and the
		// two handling choices reach the same result without the daemon
		// ("off", "wrap"), and the allowed types let an executable in. The
		// size limit only costs disk, so it stays a session write.
		KeyAttachmentScanPolicy: stepUp, KeyAttachmentInfectedHandling: stepUp,
		KeyAttachmentMismatchHandling: stepUp, KeyAttachmentAllowedTypes: stepUp,

		KeyPasswordRehashStartedAt: server, KeyUpdateCheckResult: server,
		// Written by the logo upload and delete alone. It once took any https
		// URL, which the content security policy then blocked.
		KeySiteLogoURL: server,

		KeyGuestSubmissionEnabled: session, KeyGuestAttachmentsEnabled: session, KeyGuestAttachmentMaxMB: session,
		KeyGuestAttachmentMaxPerTicket: session, KeyGuestAttachmentUploadsPerHour: session,
		KeyGuestCCEnabled: session, KeyTicketCCEnabled: session,
		KeyTicketCCMaxPerTicket: session, KeyTicketCCAddsPerHour: session, KeyTicketCCNewPerAddressPerDay: session,
		KeyTicketCCGuestAddsPerDay: session, KeyTicketCCAttachmentsEnabled: session,
		KeyAttachmentMaxMB: session,
		KeySLAEnabled:      session, KeySLAAlertsEnabled: session,
		KeyReopenWindowDays: session, KeyReopenTargetStatusName: session,
		KeySiteName: session, KeySiteShortName: session,
		KeyClosedReopenPolicy: session, KeyAuditMaskRequesterNames: session,
		KeyAttachmentReputationVirusTotalEnabled: session, KeyAttachmentReputationVirusTotalKey: secret(WriterSession),
		KeyAttachmentReputationMetaDefenderEnabled: session, KeyAttachmentReputationMetaDefenderKey: secret(WriterSession),
		KeyAttachmentReputationPolySwarmEnabled: session, KeyAttachmentReputationPolySwarmKey: secret(WriterSession),
		KeyAttachmentReputationCIRCLEnabled: session, KeyAttachmentReputationRefresh: session,
		KeyTicketPrefix: session, KeyTicketScopeEnforced: session, KeyAvailableQueueRoles: session,
		KeyUsersShowItems: session, KeyGuestsShowTypes: session, KeyGuestsShowItems: session,
		KeyAutoAssignGroupID: session, KeyAutoAssignUserIDs: session,
		KeyStaffCanViewTicketChangeHistory: session, KeyStaffCanViewFollowAudit: session,
		KeyStaffEmailAssignedOverride: session, KeyStaffEmailActivityOverride: session,
		KeyStaffEmailGroupOverride: session, KeyStaffEmailSLAOverride: session,
		KeyUpdateCheckEnabled: session, KeyPostUpgrade130Seen: session, KeyMCPEnabled: session,
		// Whether people may hand a credential for their account to a program, and
		// where the program may be sent back to: the second is what stops an app
		// that calls itself by a trusted name.
		KeyMCPConnectionsEnabled: stepUp, KeyMCPConnectionRedirectHosts: stepUp,

		// Outgoing email. The password is the one write-only secret of the
		// set: the dump says only whether it is stored, to a session.
		KeySMTPHost: route, KeySMTPPort: route, KeySMTPUser: route,
		KeySAMLSignedRequired: sessionOnly(route),
		KeySMTPFrom:           route, KeySMTPSecurity: route, KeySMTPEnabled: route,
		KeySMTPPassword: sessionOnly(secret(WriterRoute)),
	}
}()

// Policy is the row for key, and false for a key that is not a setting.
func Policy(key string) (SettingPolicy, bool) {
	p, ok := settingPolicy[key]
	return p, ok
}

// keysWhere lists, sorted, the keys whose row satisfies keep.
func keysWhere(keep func(SettingPolicy) bool) []string {
	var out []string
	for k, p := range settingPolicy {
		if keep(p) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// KnownKeys is every setting PATCH /admin/settings accepts, sorted: the rows of
// settingPolicy. A key outside it is refused rather than stored (#421), because
// a typo such as "mfa_enabld" used to answer 204 and leave a row nothing reads
// while the real setting stayed as it was.
func KnownKeys() []string {
	return keysWhere(func(SettingPolicy) bool { return true })
}

// IsKnownKey reports whether key is one KnownKeys lists.
func IsKnownKey(key string) bool {
	_, ok := Policy(key)
	return ok
}

// IsServerKeptKey reports whether the server writes key itself, or a dedicated
// route does: it is a known setting row that PATCH /admin/settings refuses and
// the settings dump omits, because the page sends the dump back on save. The
// PATCH answers these keys readonly_setting; the outgoing-mail keys are written by
// their own routes (/admin/email/smtp and /admin/email/sending, #872).
func IsServerKeptKey(key string) bool {
	p, ok := Policy(key)
	return ok && (p.Writer == WriterServer || p.Writer == WriterRoute)
}

// ServerKeptKeys lists, sorted, the settings the server writes or a dedicated
// route writes, and that PATCH therefore refuses.
func ServerKeptKeys() []string {
	return keysWhere(func(p SettingPolicy) bool { return p.Writer == WriterServer || p.Writer == WriterRoute })
}

// StepUpKeys lists, sorted, the settings a session may change only after
// proving itself in the last 15 minutes.
func StepUpKeys() []string {
	return keysWhere(func(p SettingPolicy) bool { return p.Writer == WriterStepUp })
}

// SecretKeys lists, sorted, the write-only settings: accepted on PATCH, never
// returned, reported by the dump as "<key>_set".
func SecretKeys() []string {
	return keysWhere(func(p SettingPolicy) bool { return p.Dump == DumpFlag })
}

// IsSecretKey reports whether key is a write-only setting, which the database
// stores sealed at rest (see SecretKeys).
func IsSecretKey(key string) bool {
	p, ok := Policy(key)
	return ok && p.Dump == DumpFlag
}

// The five values KeyAttachmentReputationRefresh takes.
//
// Constants rather than literals for the same reason as the infected-handling
// pair: the reader, the validator and the interval table all have to agree on
// the spelling, and a typo in any of them fails silently — as a verdict that
// never refreshes, or an allowance that drains four times too fast.
const (
	ReputationRefreshWeekly    = "weekly"
	ReputationRefreshBiweekly  = "biweekly"
	ReputationRefreshMonthly   = "monthly"
	ReputationRefreshQuarterly = "quarterly"
	ReputationRefreshNever     = "never"
)

// ValidReputationRefresh reports whether v is a value the setting accepts.
//
// Used by the settings endpoint to refuse a write, not by the reader: the
// reader falls back to biweekly, so an unrecognised value is safe but
// baffling — an operator who typed "fortnightly", saw a 204 and expected their
// quarterly instance to have stopped re-checking has been told nothing. Same
// shape, and the same reasoning, as ValidInfectedHandling.
func ValidReputationRefresh(v string) bool {
	switch v {
	case ReputationRefreshWeekly, ReputationRefreshBiweekly, ReputationRefreshMonthly,
		ReputationRefreshQuarterly, ReputationRefreshNever:
		return true
	}
	return false
}

// ReputationProviders is every provider the per-provider settings cover, in
// the order the product presents them.
//
// The spellings are internal/reputation's ProviderVirusTotal,
// ProviderMetaDefender, ProviderPolySwarm and ProviderCIRCL. They are not
// referenced by name here because internal/domain may not import an
// infrastructure package; a test pins that the two lists agree, which is the
// only thing standing between a renamed constant and a setting nobody reads.
func ReputationProviders() []string {
	return []string{"virustotal", "metadefender", "polyswarm", "circl"}
}

// ReputationSettingKeys is the pair of setting names that govern one provider:
// the toggle, and the key it looks up with.
//
// apiKeyKey is empty for a provider that authenticates nobody — CIRCL — and
// that emptiness is the fact callers branch on rather than a special case they
// hard-code. ok is false for a name this build does not cover, so an
// unrecognised provider reads as nothing configured rather than as a lookup
// against settings that do not exist.
func ReputationSettingKeys(provider string) (enabledKey, apiKeyKey string, ok bool) {
	switch provider {
	case "virustotal":
		return KeyAttachmentReputationVirusTotalEnabled, KeyAttachmentReputationVirusTotalKey, true
	case "metadefender":
		return KeyAttachmentReputationMetaDefenderEnabled, KeyAttachmentReputationMetaDefenderKey, true
	case "polyswarm":
		return KeyAttachmentReputationPolySwarmEnabled, KeyAttachmentReputationPolySwarmKey, true
	case "circl":
		return KeyAttachmentReputationCIRCLEnabled, "", true
	}
	return "", "", false
}
