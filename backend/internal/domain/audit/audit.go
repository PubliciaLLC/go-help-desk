package audit

import (
	"context"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
)

// Entry records a single mutation on any entity in the system.
type Entry struct {
	ID         uuid.UUID      `json:"id"`
	ActorID    *uuid.UUID     `json:"actor_id"`    // nil for system-generated actions
	EntityType string         `json:"entity_type"` // "ticket", "user", "group", etc.
	EntityID   uuid.UUID      `json:"entity_id"`
	Action     string         `json:"action"` // "created", "status_changed", "assigned", etc.
	Before     map[string]any `json:"before"` // nil for create actions
	After      map[string]any `json:"after"`  // nil for delete actions
	CreatedAt  time.Time      `json:"created_at"`

	// Via, CredentialKind and CredentialID say where the write came from (see
	// Provenance). Create fills an empty Via from the context; all three are
	// empty for an entry written with none, and for a session's credential.
	Via            string     `json:"via,omitempty"`
	CredentialKind string     `json:"credential_kind,omitempty"`
	CredentialID   *uuid.UUID `json:"credential_id,omitempty"`

	// ActorRole is the role ActorID held when the entry was written, stamped by
	// the database (migration 000098) and never sent by a caller. The one
	// exception is an administrator changing their own role, whose entries carry
	// the role they held before the change, set by userstore. "" is no actor, or
	// an entry written before the stamp existed.
	//
	// NamedRoles is the role of each person the diff names under UserIDKeys, at
	// the write, keyed by user id. Also stamped by the database. Neither field is
	// part of what a client sees; both are read only by the masked views.
	ActorRole  string            `json:"-"`
	NamedRoles map[string]string `json:"-"`
}

// UserIDKeys are the diff keys whose values are user ids, and so name a person.
// The database stamps their roles into named_roles (migration 000098, which
// names the same three keys). A test pins the two lists together.
var UserIDKeys = []string{"assignee_user_id", "follower_user_id", "reporter_user_id"}

// Store persists audit entries. Create returns the error, and the caller decides
// what it means: a change whose trail is relied on writes the entry in its own
// transaction and fails with it, while a best-effort writer's rule is to
// "log and continue rather than blocking the caller".
type Store interface {
	Create(ctx context.Context, e Entry) error
	ListByEntity(ctx context.Context, entityType string, entityID uuid.UUID, limit, offset int) ([]Entry, error)

	// ListByEntityActions is ListByEntity narrowed by action, newest first. The
	// narrowing is in the query, so entries left out never count toward limit.
	ListByEntityActions(ctx context.Context, entityType string, entityID uuid.UUID, f ActionFilter, limit, offset int) ([]Entry, error)

	// Search answers the admin-wide audit view (#129, administrators only): every field on Filter
	// is optional and narrows the result, newest first, ties broken by id.
	// Returns the matching page and what a pager needs, see Page. The count
	// and the page come from the same predicate, so Total is the count of what
	// the page pages.
	Search(ctx context.Context, f Filter, limit, offset int) (Page, error)

	// DeleteOlderThan hard-deletes every entry created before cutoff and
	// reports how many were removed. Used by the retention sweep
	// (admin.Service.AuditRetentionDays), which runs only when an operator
	// has set a retention window — the default keeps everything. There is
	// no soft-delete or archive table: an expired entry is gone.
	DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
}

// ActionFilter narrows a ListByEntityActions call. Only, when non-empty, keeps
// just those actions; Exclude drops these. The zero value narrows nothing.
type ActionFilter struct {
	Only, Exclude []string
}

// TotalCap is the most Search will count. A table nobody prunes (retention is
// off by default) only grows, and an exact count over it is a full scan on
// every page view, so past this many matches Search stops counting and says
// so. 10,000 is 200 pages of 50, more than anyone pages through.
const TotalCap = 10000

// DetailsSearchMaxDays is the longest date range inside which a search looks in
// the change details (#629, owner 2026-11-11). That search reads every row it
// covers, so it is bounded by a date range, which the viewer can see and the
// database can use (created_at has an index). Without a range of at most this many days, q still matches
// the entity type, the action and the actor, and the response says the details
// were not searched.
const DetailsSearchMaxDays = 90

// DetailsSearchMaxSpan is the longest span between from and to that
// DetailsSearchMaxDays allows: 90 days and an hour. The Audit Log page picks
// local date-times, so a range of 90 calendar days is 90 days and an hour when it
// crosses the clock change that gives a day 25 hours, and a range the page itself
// offered would be refused. 90 days apart can cross at most one change, so one
// hour of slack covers it; it adds at most an hour's entries to the search.
const DetailsSearchMaxSpan = DetailsSearchMaxDays*24*time.Hour + time.Hour

// DetailsSkippedNoRange is the value of details_skipped_reason in the admin
// audit response when a search with text had no date range, so the change
// details were not searched. A range over DetailsSearchMaxDays is not a reason
// but a refusal (DateRangeTooLong).
const DetailsSkippedNoRange = "no_date_range"

// Page is one page of a Search and what a pager needs to move on from it.
type Page struct {
	Entries []Entry

	// Total is the number of matching entries, counted only up to TotalCap.
	// It is exact whenever TotalCapped is false.
	Total int

	// TotalCapped is true when more than TotalCap entries match; Total is then
	// TotalCap and means "at least this many".
	TotalCapped bool

	// HasMore reports whether an entry exists after this page. It does not
	// depend on Total, which stops at TotalCap while a pager keeps going.
	HasMore bool
}

// Filter narrows a Search call. The zero value matches everything.
//
// Q is a case-insensitive substring, matched literally ("%" and "_" are text),
// against four things (#629):
//   - the entity type and the action;
//   - the actor's display name and email (D34), for an account that still
//     exists. MaskRequesterActors leaves requesters out of this part;
//   - the scalar values of Before and After at SearchableKeys, and nowhere else
//     (D33), only inside a date range of at most DetailsSearchMaxDays (see
//     SearchesDetails). Matching a value Redact hides would let a search for it confirm
//     that it exists without ever showing it, so the keys searched are the keys
//     shown, and the store's tests prove a hidden value is never a hit.
type Filter struct {
	EntityType string     // exact match, e.g. "ticket"
	Action     string     // exact match, e.g. "resolved"
	ActorID    *uuid.UUID // exact match; nil means "any actor, including system"
	From       *time.Time // inclusive
	To         *time.Time // inclusive
	Q          string     // see above

	// Via and CredentialID narrow to the entries written through one door, or
	// with one credential (an API key's id, an OAuth client's row id). Empty and
	// nil match everything.
	Via          string
	CredentialID *uuid.UUID

	// MaskRequesterActors leaves an actor whose role is requester out of Q's
	// name and email match. Set it where the view masks requester names
	// (audit_mask_requester_names): otherwise the search is a way round the
	// mask, because "does a hit appear when I type this name?" identifies the
	// requester without the name ever being rendered.
	MaskRequesterActors bool

	// ExcludeActions leaves out every entry whose action is listed, in the
	// page and in the count alike. It is how a view withholds a kind of entry
	// from a viewer (follow and unfollow, from staff, #441) without filtering
	// the page afterwards, which would leave the count and the offset
	// describing a different sequence from the one the caller reads.
	ExcludeActions []string
}

// SearchesDetails reports whether a Search with this filter looks in the change
// details: there is text, and a date range (both From and To) of at most
// DetailsSearchMaxDays. Anything else is the same search without the details.
func (f Filter) SearchesDetails() bool {
	return f.Q != "" && f.From != nil && f.To != nil &&
		f.To.Sub(*f.From) <= DetailsSearchMaxSpan
}

// DateRangeTooLong reports whether a search with text carries a date range
// longer than DetailsSearchMaxDays, which the admin view refuses (Erik,
// 2026-11-11). Without text there is nothing to search in the details, so a
// range of any length is only a date filter.
func (f Filter) DateRangeTooLong() bool {
	return f.Q != "" && f.From != nil && f.To != nil &&
		f.To.Sub(*f.From) > DetailsSearchMaxSpan
}

// DateRangeReversed reports whether a search with text has a from later than its
// to, which the admin view refuses. Without text the list keeps answering a
// reversed range with nothing, as it always has.
func (f Filter) DateRangeReversed() bool {
	return f.Q != "" && f.From != nil && f.To != nil && f.To.Before(*f.From)
}

// DetailsSkippedReason says why a search with text did not look in the change
// details because it had no date range, or is empty when it did, or had no text
// to look for. A range that was too long is refused before the search.
func (f Filter) DetailsSkippedReason() string {
	if f.Q != "" && (f.From == nil || f.To == nil) {
		return DetailsSkippedNoRange
	}
	return ""
}

// sensitiveFragments marks a Before/After key as one whose value must never
// render in a browser — including to an admin. This is not "hide it from
// staff", the rule #129 and the per-ticket feed's own staff gate already
// cover; it is "this value must never render at all", the same class of rule
// as the write-only settings, admin.SecretKeys (the DumpFlag rows of the
// settings table).
//
// A key is sensitive when its normalised form (see normaliseKey) contains any
// of these, or ends in "key" or "pass". The suffixes exist because the real
// write-only secrets here are named attachment_reputation_virustotal_key and
// smtp_pass, which no stem reaches; a test feeds every entry of
// admin.SecretKeys through Redact so the two lists cannot drift. Substring
// rather than exact, so passwordHash, PASSWORD_HASH and user.password land
// alongside password_hash, and a field nobody listed by name (access_token,
// key_pem) still lands on its stem. The cost is over-redaction — "hash" hides
// a hashtag, "key" hides a monkey — which fails safe: a hidden value is a
// nuisance, a rendered secret is not.
//
// Nothing writes any of these into a Before/After map today — see shownKeys
// for what the writers record. Since #362 the view is an allow-list, and
// this deny-list is the layer that keeps a secret-looking key visible only as
// a placeholder. It exists for the shape of the problem #129 named — "if a mutation ever
// touched a sensitive field, the value is in there" — not a value observed
// in this codebase, so it is a denylist of plausible stems rather than a
// measured list: extend it before extending what writes into Before/After.
var sensitiveFragments = []string{
	"password",
	"passwd",
	"secret",
	"token",
	"hash",
	"keypem",
	"recoverycode",
	"backupcode",
}

// Matched against the end of the normalised key: api_key, private_key and the
// per-provider *_key settings all end in "key".
var sensitiveSuffixes = []string{"key", "pass"}

// normaliseKey lower-cases k and drops everything that is not a letter or
// digit, so "apiKey", "API_KEY" and "api-key" all become "apikey".
func normaliseKey(k string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(k) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isSensitive(k string) bool {
	n := normaliseKey(k)
	for _, f := range sensitiveFragments {
		if strings.Contains(n, f) {
			return true
		}
	}
	for _, f := range sensitiveSuffixes {
		if strings.HasSuffix(n, f) {
			return true
		}
	}
	return false
}

const redactedPlaceholder = "[redacted]"

// shownKeys is every Before/After key the audit view may show, normalised
// (normaliseKey). Each is an id, a status, a flag or a count, written by
// ticketMap and the ticket audit paths (including the priority change's
// reason, SLA outcome and record ids), UnassignForUser,
// user.ResetMFA, the API key audit paths in handler_admin_credentials.go and
// cmd/server/resetfactors.go and cmd/server/emailtwins_fix.go (whose os_user and
// host say who ran it, as actor_name does for everyone else), and the OAuth client and webhook paths in
// credentials_audit.go.
//
// An allow-list, not a deny-list, because of #362: the audit view is built
// not to display protected or sensitive data — PII, and data under FERPA,
// HIPAA, SOX or PCI-DSS — and this diff is where it would otherwise appear.
// (Requester names in the actor column are the one configurable exception: the
// audit_mask_requester_names setting.) A deny-list can only hide what someone
// thought to name; free text such as a ticket subject can hold any of it.
// Adding a key here is a decision that its values can never carry such data.
var shownKeys = map[string]bool{
	"id": true, "statusid": true, "priority": true,
	"assigneeuserid": true, "assigneegroupid": true, "followupof": true,
	// A link between two tickets made or removed: the other ticket's id, and the
	// kind of link, a fixed vocabulary.
	"targetticketid": true, "linktype": true,
	// Whose follow an added or removed follower is, when somebody else did it
	// (#695): an id.
	"followeruserid": true,
	// A change of requester (#857): the account the ticket was for and the one it
	// is for now (an id, nil for a guest), and each requester's kind, a fixed
	// vocabulary (account or guest). Never an address or a name.
	"reporteruserid": true, "requesterkind": true,
	// Whether a change of requester (#1124) queued the new requester's mail: a
	// flag, never an address.
	"notified":     true,
	"forcedreopen": true, "closedreopenpolicy": true,
	// A reclassification (1.3.0 audit D3): the ticket's category, type and item,
	// as ids.
	"categoryid": true, "typeid": true, "itemid": true,
	"passkeysremoved": true, "totpcleared": true, "sessionsrevoked": true,
	// A passkey removed by an administrator, or refused as a suspected clone
	// (#615, #616b): its id. Its label is free text the owner typed and is not
	// written.
	"passkeyid": true,
	// An owner's own factor change (S1): how many sessions it ended, whether
	// the caller's own session was ended or restricted, the scope of the
	// sessions a change ended ("other", "restricted" or "first_factor", a fixed
	// vocabulary) and how many sessions that ended. Counts and flags only: the
	// sessions' ids and what they proved are never written.
	"sessionsended": true, "callerrestricted": true,
	"callerended": true, "scope": true, "count": true, "enrolmentrequired": true,
	"osuser": true, "host": true, "source": true,
	// What the console's email-twins commands write (rename, retire): that an
	// address changed (a flag; the address itself is never written) and how many
	// open tickets went back to the queue (a count). Its "actor" key is a fixed
	// phrase, not an id, a count or a flag, and stays hidden.
	"emailchanged": true, "ticketsunassigned": true,
	// A role change (user.role_changed): the role before and after, a fixed
	// vocabulary, and how many copy rows on tickets changed their tier with it
	// (counts only; no address is written).
	"role": true, "ccgrantswidened": true, "ccgrantsnarrowed": true,
	// Whether an administrator is exempt from the allowed-domain list
	// (user.domain_exemption_changed, and user.role_changed when a demotion
	// dropped it): a boolean, no address.
	"domainexempt": true,
	// The priority change and SLA re-match (#443b): why the priority changed
	// and what happened to the SLA (fixed enums), and the policy and record
	// ids before and after.
	"prioritychangereason": true, "slaoutcome": true,
	"slapolicyid": true, "slarecordid": true, "previousslarecordid": true,
	// An API key being issued or revoked (#450): whose it is, whether the actor
	// was acting on someone else's account, the scopes (a fixed vocabulary) and
	// the expiry. The key's name is free text and is not written.
	"owneruserid": true, "onbehalf": true, "scopes": true, "expiresat": true,
	// How many keys an administrator's password reset revoked with it (#450),
	// or a role change, a disable or a delete did (1.3.0, C-03), and why in the
	// second case: role_change, disabled, deleted, password_reset or upgrade, a fixed
	// vocabulary. Named key_revocation_reason and not "reason": a shown key is
	// shown for every entity type, so a bare "reason" would publish whatever
	// the next writer puts under it.
	"keysrevoked": true, "keyrevocationreason": true,
	// A reply or internal note (reply_added, note_added): the reply's id and
	// whether it was internal. The text is never written, and no key that could
	// carry it is allow-listed.
	"replyid": true, "internal": true,
	// An edited email template (#158): which one, and its full subject, body and
	// HTML part.
	// An administrator wrote that text and a template cannot hold ticket
	// content, so it is safe to show, and showing it is the history: there is
	// no versions table. Named template_* because the plain keys "subject" and
	// "body" are where ticket entries keep the ticket's own text, and those
	// stay hidden.
	// Shown for EVERY entity type, so no other writer may reuse these key names.
	"templatename": true, "templatesubject": true, "templatebody": true, "templatehtml": true,
	// A change to a custom field, its options or where it is attached (#603).
	// Fixed values first: a type, flags, numbers and ids.
	"fieldtype": true, "sortorder": true, "active": true, "position": true, "retired": true,
	"assignmentid": true, "scopetype": true, "scopeid": true,
	"visibleonnew": true, "requiredonnew": true, "nodedeleted": true,
	// Whether the attachment is offered on the public guest form (#627): a flag.
	"visibletoguests": true,
	// A field's own limit on a value, in characters (#627): a number.
	"maxlength": true,
	// Whether a field is for staff only (#603): a flag.
	"staffonly": true,
	// Whether a field is locked to administrators once its ticket is resolved (#603): a flag.
	"lockedonceresolved": true,
	// Whether a place holds back the resolving of a ticket until the field has a value (#603): a flag.
	"requiredtoresolve": true,
	// Then free text: the field's name, an option's text and the path of the
	// category, type or item a field is attached to ("Hardware › Laptop"). An
	// administrator wrote all three and none of them can hold ticket content;
	// showing them is the history, since there is no versions table, and without
	// the name an entry cannot say which field it is about. Named field_name,
	// option_value and scope_path because the plain "name" and "value" are where
	// other entries keep text that stays hidden.
	// Shown for EVERY entity type, so no other writer may reuse these key names.
	// A group, category, type or item archived, restored or deleted (1.3.0): the
	// node's name and its path, text an administrator wrote and never ticket
	// content. Shown for EVERY entity type, so no other writer may reuse these
	// key names.
	"ctipath": true, "groupname": true,
	"fieldname": true, "optionvalue": true, "scopepath": true,
	// A custom field value changed on a ticket (custom_field_changed, 1.3.0 H3):
	// the field's id (a UUID) and whether it holds a value on each side (a flag).
	// The value is free text and is never written; field_name, shown above, says
	// which field.
	"fielddefid": true, "valueset": true,
	// An OAuth client or webhook being created, changed or deleted. Fixed values
	// and flags first. events is joined into one string, like scopes, because
	// the view drops arrays; filter is one JSON string of ids and priorities, for
	// the same reason. signed says a webhook has a signing secret, and
	// signature_changed and url_changed say a change replaced the secret or the
	// URL. The secret and the URL themselves are never written (the URL's path
	// and query are where its token lives), and the flags are not named for the
	// secret because "secret" in a key name is redacted, and a flag is the point.
	"serviceuserid": true, "events": true, "enabled": true, "payloadformat": true,
	"signed": true, "signaturechanged": true, "urlchanged": true, "filter": true,
	// A webhook's chat message layouts (#697), one text of event and field names
	// ("ticket.created=subject|priority,holder"): enum words an administrator
	// picked from a fixed list, never ticket content.
	"messagelayouts": true,
	// A re-approved webhook: whether it was still tied to the API key that made
	// or last re-pointed it (the link is cleared by the approval).
	"keylinked": true,
	// Then text an administrator wrote: a client's name and a webhook's host.
	// Neither can hold ticket content, and without them a delete leaves nothing
	// to say which client or hook it was. Named client_name and url_host because
	// the plain "name" and "host" mean other things elsewhere: "host" is already
	// shown for the command-line factor reset, where it names the machine the
	// command ran on.
	// Shown for EVERY entity type, so no other writer may reuse these key names.
	"clientname": true, "urlhost": true,
	// A change to the requester-name mask (audit_mask_requester_names, D35): its
	// value before and after, one of admin_log, ticket_log or everywhere. A
	// fixed vocabulary, and the whole point of the entry.
	"requesternamemask": true,
	// A client's secret being replaced (#622): the fact, not the secret.
	"credentialreplaced": true,
	// Outgoing email (#872): the TLS mode of the server, a fixed vocabulary
	// (auto, starttls, tls, none), and the step a test send reached, a fixed
	// vocabulary. Never the host, the port, a user name or an address.
	"smtpsecurity": true, "smtpstage": true,
	// A generated SAML service-provider certificate (saml_cert_generated and
	// saml_cert_regenerated): when it expires and its SHA-256 fingerprint. Both
	// are public, they are what the identity provider shows. The private key is
	// never written.
	"certnotafter": true, "certfingerprint": true,
	// A deleted account giving up its address to a new one (email_released,
	// replaced_deleted_user): the two user ids, which are UUIDs, and a SAML
	// account being relinked to a new NameID (saml_relinked): the flag. Neither
	// the address nor the NameID is ever written. The OIDC twin of the flag
	// (oidc_linked, and sso_binding_cleared for either provider) is the same fact
	// and holds the same: that a subject changed, never what it was.
	"replacedbyuserid": true, "previoususerid": true, "samlsubjectchanged": true, "oidcsubjectchanged": true,
	// The migration that made addresses lower case (000090) writes the same
	// entry for a deleted account that shared an address with another row, with
	// the reason in a fixed vocabulary (upgrade_case_twin).
	"emailreleasereason": true,
	// A relink an administrator confirmed with their help desk password
	// (saml_relinked): the flag, so the entry says which way it was made.
	"localproof": true,
	// The site icon being uploaded, recoloured or removed (#708): the SHA-256
	// of the uploaded file, the side of the square it was, the home screen
	// background colour and the version digest of the generated files. A
	// digest, a number, a colour and a digest; none holds what the picture
	// shows. (The key is icon_sha256, not icon_hash: a name containing "hash"
	// would be shown as a redaction placeholder.)
	"iconsha256": true, "iconsourcesize": true, "iconbackground": true, "iconversion": true,
	// An MCP connection being approved or revoked (1.3.0): the app's name as
	// it called itself (client_name, above), where the browser returns (the host
	// of the redirect URI and whether it is a web address or an app on the
	// person's computer), the scopes and owner (above) and why it ended (a fixed
	// vocabulary: owner, owner_sign_out, admin, admin_app, client, refresh_reused,
	// code_replayed, replaced, role_change, ...). connections_revoked is how many
	// went at once. No token, code, verifier, handle or hash is ever written, and
	// no key that could carry one is allow-listed.
	// Shown for EVERY entity type, so no other writer may reuse these key names.
	// The reason's key is connection_reason, not the bare "reason": no other
	// writer's key can collide with it.
	"redirecthost": true, "redirectkind": true, "connectionreason": true, "connectionsrevoked": true,
	// A copy recipient added, removed or changed on a ticket (1.3.0). The row's
	// id and its account's id (UUIDs), how it was added and by whom (fixed
	// words), its two flags and its tier (fixed words), the account's role, and
	// whether a staff account sits outside the ticket's scope. The address is
	// never written: the rows here name it only by id.
	// Shown for EVERY entity type, so no other writer may reuse these key names.
	"ccid": true, "ccuserid": true, "ccaddedby": true, "cccanreply": true,
	"ccstaffgrant": true, "ccaccess": true, "ccuserrole": true, "ccoutsidescope": true,
	"ccremovedby": true,
	// cc_linked: whether a copy row merged into the account's existing row, and
	// which proof converted it. Shown for every entity type, as above.
	"merged": true, "cclinkedvia": true,
	// A sign-in budget spent on an account (login_throttled): the window's
	// length in seconds. The attempt count is "count", above.
	"windowseconds": true,
	// Which security settings a save changed (security_settings_changed):
	// setting names from a fixed list, joined into one string. Never a value,
	// old or new.
	"changedsettings": true,
	// A CSV account import (#876). The confirm call's summary (users_imported)
	// holds counts, the mode's name (credential_mode: "generated" or "none",
	// never a password), and the ids of the accounts it created joined into one
	// string (import_user_ids, as scopes is). The per-account entry (user_created)
	// holds auth ("local" or "none") and import_id, the import it came from. The
	// role counts are flattened: the view drops containers. notify is a bool:
	// whether the accounts were mailed.
	"importrows": true, "importcreated": true, "importexists": true, "importerrors": true,
	"importreleased": true, "importroleuser": true, "importrolestaff": true, "importuserids": true,
	"credentialmode": true, "importid": true, "auth": true, "notify": true,
}

// Redact returns copies of before/after showing only allow-listed keys
// (shownKeys) whose values are plain values. A key whose name looks like a
// secret (sensitiveFragments) is kept as a placeholder, so a rotated secret
// still shows as a change (#329); every other key is LEFT OUT, nested values
// included. Left out rather than shown as a placeholder because ticketMap
// writes the free-text subject into both sides of every ticket entry, and a
// placeholder on both sides read as an edit that never happened. nil in, nil
// out — Entry.Before/After
// are nil for create/delete actions respectively, and that distinction (no
// value existed) is different from "a value existed and is hidden".
func Redact(before, after map[string]any) (map[string]any, map[string]any) {
	return redactMap(before), redactMap(after)
}

func redactMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		switch {
		case isSensitive(k):
			out[k] = redactedPlaceholder
		case shownKeys[normaliseKey(k)] && !isContainer(v):
			out[k] = v
		}
	}
	return out
}

func isContainer(v any) bool {
	switch v.(type) {
	case map[string]any, []any:
		return true
	}
	return false
}
