/** How a description or reply is shown (#443). Stored with the text, never guessed. */
export type TextFormat = 'plain' | 'markdown'

export type Role = 'admin' | 'staff' | 'user'
/** A way to prove who you are again (step-up), in the order the dialog offers them. */
export type ReauthMethod = 'password' | 'totp' | 'passkey' | 'sso'
/** How the person wants the web UI to look (#709). `device` follows the browser's colour scheme. */
export type ThemePreference = 'light' | 'dark' | 'device'
export type Priority = 'critical' | 'high' | 'medium' | 'low'
export type LinkType = 'related_to' | 'parent_child' | 'caused_by' | 'duplicate_of'

export interface User {
  id: string
  email: string
  display_name: string
  role: Role
  mfa_enabled: boolean
  created_at: string
  updated_at: string
  /** The person's appearance choice (#709). Optional: a server from before it
   *  existed omits it, and absent means "unknown, keep what this browser has". */
  theme?: ThemePreference
  /** Staff-email switches (#441). Optional so a profile from before they
   *  existed reads as on, which is also what the server defaults them to. */
  email_notify_assigned?: boolean
  email_notify_activity?: boolean
  email_notify_group?: boolean
  /** The SLA alerts switch (#670): a target breached or at risk on a ticket
   *  assigned to me, a group ticket nobody holds, or a ticket I follow. */
  email_notify_sla?: boolean
  /** The instance-wide per-file attachment limit in bytes (#673). Only on /me,
   *  not on the login response, so a client reads it after signing in. */
  attachment_max_bytes?: number
  /** The extensions this instance accepts, with the dot. Empty: no attachments
   *  at all. Only on /me; absent from a server that predates it. */
  attachment_allowed_types?: string[]
  /** MCP connections: whether the feature is on, and the address an app is
   *  given to connect to. Only on /me for a session; absent from a server that
   *  predates it, which reads as off. */
  connections_enabled?: boolean
  mcp_url?: string
  /** What the switches amount to for this person, with whether an administrator
   *  forced each one (#441, and sla for #670). Only on /me and the preferences
   *  answer, and only for staff and administrators. */
  email_notifications?: {
    assigned: EmailSwitchState
    activity: EmailSwitchState
    group: EmailSwitchState
    sla: EmailSwitchState
  }
  /** Whether Account should offer to make an API key (#450): always for an
   *  administrator, for staff only while an administrator allows it. Only on
   *  /me; absent reads as no. */
  can_create_api_keys?: boolean
  /** The longest a new API key may live, in years (1 to 5), or -1 for no limit
   *  (#450). Only on /me; absent reads as the default of 2. */
  api_key_max_lifetime_years?: number
  /** Whether the Available view may be opened (#676): true for an
   *  administrator, for staff while an administrator ticks Staff, false for a
   *  requester. Only on /me; absent reads as no. */
  can_use_available_queue?: boolean
  /** Whether the new-ticket page offers an Item selector (#711): always for
   *  staff and administrators, for a requester while Show Items to registered users
   *  is on. Only on /me; absent reads as staff and administrators only. */
  can_choose_item?: boolean
  /** The ways this session can confirm it is the person (step-up), in the order
   *  to offer them; possibly empty. Always present on a session's /me, absent
   *  from the login response and from a server that predates step-up. */
  reauth_methods?: ReauthMethod[]
  /** Which provider "sso" means for this account: the one `/auth/<it>/login?reauth=1`
   *  is sent to. Present only when `reauth_methods` lists `sso`; never guessed. */
  reauth_sso?: 'oidc' | 'saml'
  /** An administrator with no password, authenticator or passkey: nothing to
   *  confirm with if the identity provider is down. Only on /me. */
  needs_backup_factor?: boolean
  /** Whether SLA tracking is on. Only on /me, only for staff and
   *  administrators. Absent means unknown (a requester, or the server could not
   *  read the setting), never off: the ticket list shows its SLA filter,
   *  column and sort only when this is true. */
  sla_enabled?: boolean
  /** S1: this session may only reach the cleanup screen, because its second step is no longer valid. Only on /me; absent reads as false. */
  mfa_cleanup_required?: boolean
}

export interface EmailSwitchState {
  enabled: boolean
  forced: boolean
}

export type EmailPreferencesPatch = Partial<
  Pick<User, 'email_notify_assigned' | 'email_notify_activity' | 'email_notify_group' | 'email_notify_sla'>
>

// How an account signs in, from the credentials it holds. 'both' is local plus
// SAML; combinations that include OIDC are joined with '+'. 'service' is an
// OAuth client's service user (#420), which never signs in.
export type AuthType =
  | 'service'
  | 'local'
  | 'saml'
  | 'oidc'
  | 'both'
  | 'local+oidc'
  | 'saml+oidc'
  | 'local+saml+oidc'

/** What the administrator's account answers have in common: the list, a group's
 *  members and the answer to creating one. */
export type AdminUserSummary = Omit<AdminUser, 'has_password' | 'first_password_pending' | 'passkey_count' | 'groups'>

export interface AdminUser {
  id: string
  email: string
  display_name: string
  role: Role
  disabled: boolean
  auth_type: AuthType
  // The identity an OAuth client acts as (#420). Never signs in, so it has no
  // password, second factor or admin role. Optional so older fixtures read as
  // an ordinary account.
  service_account?: boolean
  has_password: boolean
  // An imported account whose holder has not chosen a password yet. Detail
  // response only; optional so older fixtures read as not pending.
  first_password_pending?: boolean
  mfa_enabled: boolean
  // An administrator exempted from the allowed-domain list (always false for
  // anyone else). Optional so older fixtures read as not exempt.
  domain_exempt?: boolean
  // Registered passkeys. Sent on the detail response only; mfa_enabled is the
  // TOTP flag alone, so a passkey-only account is told apart by this.
  passkey_count?: number
  created_at: string
  updated_at: string
  groups: Group[]
}

export interface Category {
  id: string
  name: string
  // Plain text, at most 500 characters; '' is none (1.3.0). Always sent by the
  // server; optional here so a fixture or an older server reads as none.
  description?: string
  sort_order: number
  active: boolean
}

export interface TicketType {
  id: string
  category_id: string
  name: string
  description?: string
  sort_order: number
  active: boolean
}

export interface TicketItem {
  id: string
  type_id: string
  name: string
  description?: string
  sort_order: number
  active: boolean
}

export interface StatusHistoryEntry {
  id: string
  ticket_id: string
  from_status_id: string | null
  from_status_name: string
  from_status_color: string
  to_status_id: string
  to_status_name: string
  to_status_color: string
  changed_by_user_id: string | null
  changed_by_name: string
  // True when changed_by_name is the "Requester" mask (audit_mask_requester_names),
  // not an account's own name.
  changed_by_masked?: boolean
  created_at: string
}

// #422: what the ids in a diff's before/after name now, keyed by the id as it
// appears there. An id with no entry no longer resolves (the row is gone) and
// is shown as the id. `masked` is true when name is the "Requester" mask.
export type AuditNames = Record<string, { name: string; masked?: boolean }>

// Which door an audit entry came through, and what kind of credential opened it
// (audit.Provenance, migration 000075). Both are absent on an entry written
// before 1.3.0 or with no provenance, and the kind is absent for a session.
export type AuditVia = 'web' | 'api' | 'mcp' | 'guest' | 'system' | 'cli'
export type AuditCredentialKind = 'api_key' | 'oauth_client' | 'oauth_token'

// The doors the admin audit page's Door filter offers: audit.Vias on the server,
// which refuses any other value with a 400.
export const AUDIT_VIAS: readonly AuditVia[] = ['web', 'api', 'mcp', 'guest', 'system', 'cli']

// The two filters the admin audit view takes for provenance, on top of
// AdminAuditFilters (api/admin.ts).
export interface AdminAuditProvenanceFilters {
  via?: AuditVia
  /** An API key's or an OAuth client's row id (not the client's public client_id). */
  credential_id?: string
}

// The admin-wide audit view (#129) — see handleListAdminAudit. Same shape as
// TicketAuditEntry plus the entity a per-ticket feed doesn't need to say.
export interface AdminAuditEntry {
  id: string
  entity_type: string
  entity_id: string
  action: string
  actor_id: string | null
  actor_name?: string
  // #366: true when actor_name is the "Requester" mask rather than a real
  // display name. Absent when false.
  actor_masked?: boolean
  created_at: string
  before?: Record<string, unknown> | null
  after?: Record<string, unknown> | null
  names?: AuditNames
  via?: AuditVia
  credential_kind?: AuditCredentialKind
  /** The key's or the OAuth client's row id. Only this view sends it. */
  credential_id?: string
}

export interface AdminAuditListResponse {
  entries: AdminAuditEntry[]
  /**
   * How many entries match the filter and the viewer may see, counted up to a
   * cap (see `total_capped`). For staff under
   * ticket scope that is the count of entries on tickets in their scope —
   * scope is part of the count's own query, so it says nothing about the
   * entries they cannot see.
   */
  total: number
  /**
   * True when more entries match than the server counts: `total` is then the
   * server's cap and means "at least this many". Show it as "n+".
   */
  total_capped: boolean
  /**
   * True when `q` was also looked for in the change details, which the server
   * does only inside a date range (`from` and `to`) of at most 90 days. False
   * without `q`. Always sent.
   */
  details_searched: boolean
  /**
   * Why a search with `q` did not look in the change details: it had no date
   * range. Absent when it did, and when there was no `q`. (A range over 90 days
   * with `q` is not a reason but a 400, `date_range_too_long`.)
   */
  details_skipped_reason?: 'no_date_range'
  /** Whether another page exists. The pager runs on this; `total` is for display. */
  has_more: boolean
}

// Someone following a ticket (#441), as GET /tickets/{id}/followers lists them.
export interface TicketFollower {
  user_id: string
  display_name: string
  created_at: string
}

// What a copy on a ticket may do (WP-22). The server computes it per row and
// per viewer: 'read' (the public conversation only), 'reply' (reply and attach)
// or 'reply_notes' (reply and attach, and read internal notes, which a staff
// row gives on its own ticket).
export type CopyAccess = 'read' | 'reply' | 'reply_notes'

// One copy row in the shape the viewer may see (GET /tickets/{id}/ccs). Which
// fields are present depends on the viewer: a copy sees only its own row, marked
// self; a requester sees removable and added_by; staff see the flags, the
// account and its state. Nothing here is an address the viewer may not see.
export interface CopyRecipient {
  id: string
  email: string
  self?: boolean
  added_by?: 'requester' | 'staff'
  added_by_user_id?: string | null
  created_at?: string
  removable?: boolean
  can_reply?: boolean
  staff_grant?: boolean
  user_id?: string
  account?: { display_name: string; role: string; state: 'active' | 'disabled' | 'deleted' }
  access?: CopyAccess
}

export interface CopyList {
  ccs: CopyRecipient[]
  total: number
}

export interface TicketAuditEntry {
  id: string
  action: string
  actor_id: string | null
  // omitempty on the backend: absent (not just empty) for a system actor or
  // one whose account no longer exists.
  actor_name?: string
  // #366: true when actor_name is the "Requester" mask rather than a real
  // display name. Absent when false.
  actor_masked?: boolean
  created_at: string
  // omitempty on the backend: the server decides whether this viewer sees
  // the field-level diff at all (admin always, staff only with the setting
  // on, reporters never) — see handleListTicketAudit. Each side is omitted
  // when empty, so a create entry shown with its diff has `after` and no
  // `before` key at all. Both absent can mean "not shown to you" or "nothing
  // recorded"; this type cannot tell them apart.
  before?: Record<string, unknown> | null
  after?: Record<string, unknown> | null
  names?: AuditNames
  via?: AuditVia
  // No credential id: which key it was is the admin audit view's to say.
  credential_kind?: AuditCredentialKind
}

export interface Status {
  id: string
  name: string
  kind: 'system' | 'custom'
  sort_order: number
  color: string
  active: boolean
  ticket_count: number
}

// How a ticket arrived (#130), recorded by the server from the entry point.
export type SourceChannel = 'web' | 'api' | 'mcp' | 'guest' | 'phone'

// Why a ticket is in a search's results when only a reply matched (reply search,
// 1.3.0). It says where the words were found and when, and never who wrote them.
// The snippet is raw reply text with each matched word wrapped in U+0002 and
// U+0003. Never HTML: render it as text (components/ticket/ReplyMatch.tsx).
export interface ReplyMatch {
  reply_id: string
  // Always false for a requester, whose search never reads an internal note.
  internal: boolean
  created_at: string
  snippet: string
}

export interface Ticket {
  id: string
  tracking_number: string
  subject: string
  description: string
  // How description is shown (#443). Everything written before 1.3.0 is plain.
  description_format: TextFormat
  // How the ticket arrived (#130). Staff and administrators only: absent for a
  // requester and a guest.
  source_channel?: SourceChannel
  category_id: string
  type_id?: string
  item_id?: string
  priority: Priority
  status_id: string
  assignee_user_id?: string
  assignee_group_id?: string
  reporter_user_id?: string
  guest_email?: string
  guest_name?: string
  guest_phone?: string
  resolution_notes?: string
  resolved_at?: string
  closed_at?: string // staff and admin only: a requester does not receive it
  created_at: string
  updated_at?: string // staff and admin only: a requester does not receive it
  // The ticket's live SLA read, computed by the server on every GET /tickets
  // and GET /tickets/{id} response. null means no matching policy or SLA
  // tracking is off for this instance — render nothing, not green. The color
  // is the server's decision, not re-derived here: a second copy of the
  // 80/100 rule drifts (same reasoning as Attachment.reputation_url).
  // Absent on any response other than a get/list (e.g. after a PATCH), which
  // is why TicketDetailPage re-fetches rather than trusting a mutation's body.
  sla?: TicketSLA | null
  // Whether the CURRENT viewer may force-reopen this ticket: it is Closed and
  // the instance's closed_reopen_policy lets their role (#349). A courtesy for
  // the Reopen button; the server decides again when it is clicked. Absent on
  // a response that does not carry it, which reads as no.
  can_reopen?: boolean
  // Present only on a search that matched through a reply (and not on a ticket
  // that matched on its own subject or description).
  reply_match?: ReplyMatch
  // How many times the ticket has been moved from Resolved or Closed back to an
  // open status (#464). Never reset. Staff and administrators only: absent for a requester, and when 0. Absent on a response that does not carry
  // it, which reads as never.
  reopen_count?: number
  // Whether any file on the ticket was identified as malicious and quarantined
  // (#628). Staff and administrators only, sent on the list and the single read,
  // and only when true: absent for a requester and when nothing is quarantined.
  has_quarantined_attachment?: boolean
  // Who the ticket is for: the reporting account's name and address, or the
  // guest's (#444). Sent on the single-ticket read to staff and administrators
  // only, on every ticket; absent for a requester, on a list, and when the
  // account could not be read.
  requester?: { name: string; email: string }
  // The follow-up already opened from this ticket, on the single-ticket read of
  // a Closed one (#625): the newest ticket the follow-up action made from it.
  // Absent when there is none, and on any ticket that is not Closed.
  follow_up?: { id: string; tracking_number: string }
}

// Something in a create request the server did not apply, from the 201's
// `warnings`. A custom field's entry names the field by id.
export interface CreateWarning {
  field: string
  field_id?: string
  reason: string
}

export interface Attachment {
  id: string
  ticket_id: string
  filename: string
  mime_type: string
  size_bytes: number
  created_at: string
  // What the content detector made of the uploaded bytes, the hash of those
  // bytes, and the scanner's verdict. All null on an attachment that predates
  // detection: null is "not recorded", never "nothing wrong".
  detected_mime: string | null
  sha256: string | null
  // Non-null means the scanner identified the file as malicious, and this is
  // its name for the detection.
  virus_name: string | null
  // The content contradicted the filename. Independent of virus_name: a
  // mismatch alone is not a detection.
  mismatch: boolean | null
  // Where a person can look this hash up, built by the server.
  //
  // The URL arrives finished rather than the provider's name, because the
  // provider is a session-gated admin setting that staff cannot read — and
  // because a frontend that assembled the URL itself would need each
  // provider's format duplicated here, where it would drift.
  //
  // null on any row this instance found nothing on: the link goes only where
  // the scanner named the file or the content contradicts the name, because a
  // link plus a line of explanation under every holiday-request PDF is the
  // noise that teaches people to stop reading the rows that matter. null too
  // when there is no hash at all. WHICH rows get one is the server's decision
  // and is deliberately not re-derived here — a second copy of that rule is a
  // copy that drifts, silently, because both halves look right on their own.
  // The hash itself is shown wherever it was recorded, link or no link.
  reputation_url: string | null
  // What the configured reputation service said about sha256, when it was
  // asked. Only ever filled in for a quarantined attachment — the server does
  // not spend a daily allowance on holiday-request PDFs.
  //
  // Optional as well as nullable: absent and null mean the same thing here,
  // and an attachment built before this field existed is not a verdict.
  reputation?: AttachmentReputation | null
}

/**
 * What one service said about a file's hash.
 *
 * The five verdicts are not five shades of the same thing, and collapsing any
 * of them into "clean" is the mistake this type exists to make visible:
 *
 *   detected   at least one engine flagged it.
 *   clean      the provider analysed it and no engine flagged it. Only ever
 *              meaningful with the denominator: "0 of 78" is a result, "0 of
 *              0" is a missing lookup wearing one's clothes.
 *   unseen     the provider has never encountered this file. Not a verdict,
 *              and arguably more interesting than a clean one.
 *   unscanned  the provider knows the hash and holds no verdict for it. Also
 *              not a verdict.
 *   known      a named catalogue has this exact hash on file. Nothing was
 *              scanned — the answer comes straight from the hash match — so
 *              it carries no counts at all, and what it carries instead is
 *              known_feeds. The one state here that may read as reassurance,
 *              and only because a named feed made a positive claim.
 *
 * And one non-verdict:
 *
 *   unavailable  the lookup was attempted and did not finish — a spent
 *                allowance, a provider that is down, a key that was rejected.
 *                It is NOT in the severity ordering, so it never displaces a
 *                real answer: it reaches the summary only when nothing
 *                answered at all, and otherwise appears against its own
 *                provider in the expanded list, where an operator can see
 *                their key failing.
 *
 * Absent or null is a different fact again, and the one thing it must never
 * read as is either of the above: no provider is enabled, so nothing was
 * attempted and there is nothing to say.
 */
export type ReputationState =
  | 'unseen'
  | 'unscanned'
  | 'clean'
  | 'detected'
  | 'known'
  | 'unavailable'

/**
 * One file's reputation: the worst single answer, for the row, and every
 * enabled provider's own answer under it, for the expanded view.
 *
 * The top-level fields are a COPY of one entry of `providers` rather than an
 * aggregate across them, which is what keeps them honest — 62 of 81 engines is
 * a fact about VirusTotal's analysis, and averaging it with a catalogue hit
 * from CIRCL would produce a number no service ever said. `provider_key` names
 * the entry that was copied and the entry itself carries `inline: true`, so
 * the row's single sentence is never a claim from nowhere.
 */
export interface AttachmentReputation {
  state: ReputationState
  // Engines that flagged the file and engines that ran. null together, and
  // only ever non-null for a completed analysis — nil is a fact, because 0 of
  // 0 reads as "nothing found anything".
  detected: number | null
  total: number | null
  // The provider's own consensus name for what it found; often empty.
  // Attacker-influenced, like virus_name: render it as text, never as markup.
  threat_name: string
  // When the PROVIDER analysed the file, not when we asked. What tells a
  // reader whether a clean verdict predates the sample appearing in the wild.
  analysed_at: string | null
  // Which service gave this verdict, so the claim can be attributed:
  // "VirusTotal has never seen this file" has a source, "the reputation
  // service has never seen this file" is a claim from nowhere.
  //
  // The frontend must not work this out for itself — the provider is a
  // session-gated admin setting staff cannot read, which is why the server
  // also sends a finished reputation_url. Anything this build does not
  // recognise falls back to the generic wording rather than printing an
  // operator's raw setting value at a reader.
  provider?: string
  // The same service as a machine reads it: "virustotal", "metadefender",
  // "polyswarm", "circl". It names which entry of `providers` the fields above
  // were copied from, and it is what the re-check endpoint's ?provider= takes.
  provider_key?: string
  // When WE last asked, as against analysed_at, which is when the PROVIDER
  // last looked. Staff may ask again once every seven days, and this is what
  // that control is armed on.
  //
  // Optional, like provider: a verdict stored before either field existed
  // carries neither.
  fetched_at?: string | null
  // Which catalogues have this hash on file. Set only on `known`, and empty
  // on every other state.
  //
  // Not decoration and not optional to render. `known` says only that
  // somebody has the file on record; these say who, and who is what decides
  // how much that is worth. An entry in a vendor's signing feed is an
  // Authenticode assertion that the file is signed and trusted; an NSRL entry
  // means only that the file turned up in a known software distribution, and
  // NSRL catalogues hacking tools. A renderer that shows the state without
  // naming the feed makes a claim the data does not support.
  //
  // Sorted and de-duplicated by the server. The strings are the feed
  // identifiers as the provider spells them, which is NOT one spelling: the
  // API documents `Microsoft Windows` and earlier research recorded
  // `microsoft_windows`, so turning one into a phrase for a person — the
  // frontend's job — has to be insensitive to case and to the separator.
  known_feeds?: string[] | null
  // Every enabled provider's own answer, in the order the server sorted them,
  // one entry each — including the ones that failed.
  //
  // The list is the reason for having more than one provider: they answer
  // different questions, and a sample one calls `detected` while another calls
  // `known` is telling staff something either alone would hide. The row shows
  // the worst of them and one click shows all of them, attributed.
  //
  // Optional because a server that predates the second provider sends a
  // verdict and no list. One entry, or none, is a single-provider instance and
  // renders as it always did — there is nothing to expand into.
  providers?: AttachmentProviderVerdict[] | null
}

/**
 * One service's statement about one file at one time, for the expanded view.
 *
 * Each carries its own timestamps and its own eligibility for a re-check
 * because each is genuinely separate: the verdict cache is keyed by hash AND
 * provider, so every answer has its own expiry clock. A shared "last checked"
 * across four services would be wrong for at least three of them.
 */
export interface AttachmentProviderVerdict {
  // The name as a person reads it, and the name as a machine does. Rendering
  // resolves the key against this build's own table rather than printing
  // either string, for the same reason the summary does.
  provider: string
  provider_key: string
  // This provider's own verdict, and unlike the summary it may be
  // `unavailable`: the lookup was attempted and did not finish. Hiding that
  // behind a sibling's good answer is how a dead integration goes unnoticed
  // for a month.
  state: ReputationState
  detected: number | null
  total: number | null
  threat_name: string
  known_feeds?: string[] | null
  // When THIS provider analysed the file, and when we last asked THIS
  // provider. Both null when there is nothing to say.
  analysed_at: string | null
  fetched_at: string | null
  // This provider's own page for the hash, beside its own verdict, and null
  // for one that has no per-hash page — CIRCL, whose root serves a Swagger
  // document. Distinct from Attachment.reputation_url, which is the VirusTotal
  // link the server puts on the rows this instance itself found something on:
  // the scanner named the file, or the content contradicts the name. The
  // per-provider toggles do not govern that link either — what decides it is
  // which row it is on, and that is the server's call. See its own comment.
  link_url: string | null
  // Whether a re-check of THIS provider would be attempted rather than
  // refused: the verdict can still change and the seven-day floor has passed.
  // It deliberately does not consult the daily budget, which can be spent
  // between the render and the click.
  recheckable: boolean
  // Marks the entry the summary above was copied from, so the row's single
  // line can be traced to the service that said it. Exactly one entry carries
  // it when anything answered, and none when nothing did.
  inline: boolean
}

// A reply as the API sends it. A requester is sent only id, body, body_format,
// created_at and author_name (1.3.0, ticket.RepliesFor): the keys marked
// "staff" below are absent for them, and author_name is never empty ("Unknown
// user" when the author has no name to give).
export interface Reply {
  id: string
  // Staff and administrators only.
  ticket_id?: string
  // Staff and administrators only. Absent too for a guest's own reply, which has
  // no account behind it.
  author_id?: string
  // The author's display name, sent with the reply. Absent for a guest's
  // reply on the staff view, which has no account behind it.
  author_name?: string
  body: string
  // How body is shown (#443).
  body_format: TextFormat
  // Sent to staff, administrators and a copy at reply_notes, who read the notes:
  // for everybody else the key is absent and the reply is public.
  internal?: boolean
  // Staff and administrators only.
  notify_customer?: boolean
  // Null or absent for a reply no copy recipient wrote. Staff are sent the copy's
  // email (kept after the copy's row is removed); a requester is sent only self,
  // true when the viewer is the copy that wrote it.
  copy_recipient?: { email?: string; self?: boolean } | null
  created_at: string
}

export interface TicketLink {
  source_id: string
  target_id: string
  link_type: LinkType
}

export interface Group {
  id: string
  name: string
  description: string
  // false when archived: kept for the tickets that hold it, never offered for a new assignment.
  active: boolean
}

export interface Tag {
  id: string
  name: string
  created_at: string
  deleted_at?: string
}

export interface CannedResponse {
  id: string
  name: string
  body: string
  category_id?: string
  type_id?: string
  sort_order: number
  created_at: string
}

export interface APIKey {
  id: string
  name: string
  user_id: string
  // Who issued it (#450). Different from user_id when an administrator issued
  // the key on the owner's behalf; null when not known.
  created_by?: string | null
  // Longer than the current maximum lifetime, or no expiry at all under a
  // limit (#450). Marked so it can be rotated; it still works.
  beyond_limit?: boolean
  // Whose key it is. A signed-in administrator is sent every key, so the list
  // has to say.
  owner_name?: string
  owner_email?: string
  scopes: string[]
  last_used_at?: string
  expires_at?: string
  created_at: string
}

/** One of the caller's own keys, from GET /me/api-keys. */
export interface MyAPIKey {
  id: string
  name: string
  user_id: string
  created_by?: string | null
  beyond_limit?: boolean
  scopes: string[]
  last_used_at?: string
  expires_at?: string
  created_at: string
}

export interface ScopeInfo {
  scope: string
  resource: string
  action: string
}

export interface OAuthClient {
  id: string
  client_id: string
  name: string
  scopes: string[]
  created_at: string
  // The client's service user (#420) and the groups it is in, which are the
  // client's ticket scope. Optional so a server that predates them reads as
  // "unknown" rather than "none".
  user_id?: string
  groups?: { id: string; name: string }[]
  /** When a token was last issued to this client (1.3.0); absent or null when never. */
  last_used_at?: string | null
}

// payload_format reshapes the same lifecycle event for a chat/ITSM service's
// incoming-webhook endpoint before it is POSTed. 'raw' (the default) is
// ids-only JSON; the others are Slack, Teams, Discord and JIRA
// Automation shapes. See docs/DESIGN.md "Notifications" and #187.
export type WebhookPayloadFormat = 'raw' | 'slack' | 'teams' | 'discord' | 'jira'

// A class, never a message: the server stores no error text (#157).
export type WebhookDeliveryError =
  | '' | 'http_status' | 'timeout' | 'dns' | 'tls' | 'blocked_address' | 'connection' | 'other'

export interface WebhookDelivery {
  at: string
  status: number // 0 when no response came back, or one outside 100..999 did (error tells which)
  error: WebhookDeliveryError
}

// A webhook's ticket filter (#413). Empty lists are no condition. All
// conditions must match. invert sends for the tickets that do not.
export interface WebhookFilter {
  category_ids: string[]
  priorities: Priority[]
  group_ids: string[]
  // Type and item (#631). The server leaves them out while empty, so they are
  // optional here. Combined with the categories by AND.
  type_ids?: string[]
  item_ids?: string[]
  invert: boolean
}

// One row of a hook's history (#448): an outcome, never content. result is 'ok'
// or a class; there is no error text.
export interface WebhookDeliveryRecord {
  id: string
  event: string
  started_at: string
  last_attempt_at: string
  status: number
  result: 'ok' | 'dropped' | Exclude<WebhookDeliveryError, ''>
  attempts: number
  retrying: boolean
  // Why a queued retry was dropped (#499); only when result is 'dropped'.
  drop_reason?: WebhookDropReason
}

export type WebhookDropReason = 'disabled' | 'unsubscribed' | 'url_changed' | 'filter' | 'paused' | 'unbuildable'

// A line a Slack, Teams or Discord message may carry (#697). The server owns the
// list (GET /admin/webhooks/message-fields); this only names the strings.
export type WebhookMessageField = 'classification' | 'holder' | 'priority' | 'status' | 'changes' | 'reply'

// What one event's message carries besides its fixed first line and link:
// whether the subject sits on the first line, and the other lines in order.
export interface WebhookMessageLayout {
  subject: boolean
  lines: WebhookMessageField[]
}

// An event name to its layout. An event with no entry is sent as the format's
// default, so absent is the default and there is no stored copy of one.
export type WebhookMessageLayouts = Partial<Record<string, WebhookMessageLayout>>

// The catalogue: every line a layout may name, and for each webhook event the
// lines it offers and the layout each chat format sends for it by default.
export interface WebhookMessageFields {
  fields: { key: WebhookMessageField; label: string }[]
  events: Record<string, {
    offered: WebhookMessageField[]
    defaults: Record<'slack' | 'teams' | 'discord', WebhookMessageLayout>
  }>
}

export interface WebhookConfig {
  id: string
  /** The address, for a signed-in session only: for Slack, Teams and Discord it
   *  is the credential, so a key is never sent it. Absent for anything else. */
  url?: string
  /** Scheme, host and port, and "/…" when there is more. Always sent. */
  url_masked?: string
  events: string[]
  // Optional only because fixtures written before #413 omit it; the server
  // always sends it.
  filter?: WebhookFilter
  // Per-event message layouts (#697). Optional only because fixtures written
  // before it omit it; the server always sends it ({} for none).
  message_layouts?: WebhookMessageLayouts
  // Set when the stored signing secret cannot be read: the hook stays paused
  // until a new one is sent. Absent otherwise.
  secret_unreadable?: boolean
  // No `secret`: it is write-only. The API accepts one on create and update
  // and never returns it, so a client has nothing to show or prefill.
  enabled: boolean
  created_at: string
  payload_format: WebhookPayloadFormat
  last_delivery?: WebhookDelivery | null
  // True when the API key that made the hook or last changed its URL has been
  // revoked or has expired (#450): it receives nothing until a signed-in
  // administrator re-approves it.
  paused?: boolean
  paused_reason?: string
}

export interface ApiError {
  error: { code: string; message: string }
}

// ── Custom fields ─────────────────────────────────────────────────────────────

export type FieldType = 'text' | 'textarea' | 'number' | 'select'
export type ScopeType = 'category' | 'type' | 'item'

export interface FieldDef {
  id: string
  name: string
  field_type: FieldType
  // The options in use. Always a plain list of strings, whatever retired.
  options?: string[]
  // Options that tickets may still hold but nobody can pick. Absent when there
  // are none. The admin calls always returned it; the ticket routes do since
  // 1.3.0 (#626).
  retired_options?: string[]
  // The administrator's own limit on a value, in characters, lower than the
  // type's. Absent when there is none (#627).
  max_length?: number
  // What applies: max_length, else the type's limit (255; 10,000 for a text
  // area). Every route that returns a definition sends it, so a form can set
  // maxlength.
  effective_max_length?: number
  // The field and every value it holds are kept from everyone but staff and
  // administrators (#603). Sent only when true, and never to a requester, who is
  // not given a staff-only field at all.
  staff_only?: boolean
  // Staff change a value until its ticket is first resolved, administrators only
  // from then on (#603). Staff and administrators only; sent only when true.
  locked_once_resolved?: boolean
  // How many places the field is attached to. GET /admin/custom-fields only:
  // a POST or PATCH response does not carry it.
  place_count?: number
  sort_order: number
  active: boolean
  created_at: string
}

// One place a field is attached, from GET /admin/custom-fields/{id}/assignments.
// category is always set; type and item are set from the level the place sits at.
export interface PlacementNode {
  id: string
  name: string
  active: boolean
}

export interface FieldPlacement {
  id: string
  field_def_id: string
  scope_type: ScopeType
  scope_id: string
  sort_order: number
  visible_on_new: boolean
  required_on_new: boolean
  // Offered on the public guest form (#627). Meaningful on a category's own
  // attachment only.
  visible_to_guests?: boolean
  // A ticket filed under this place cannot be resolved while the field holds no
  // value (#603). The place's own setting.
  required_to_resolve?: boolean
  category: PlacementNode
  type: PlacementNode | null
  item: PlacementNode | null
}

// GET /admin/custom-fields/{id}/usage. `values` is [] for anything but a select.
export interface FieldUsage {
  tickets_with_value: number
  values: { value: string; tickets: number }[]
}

export interface Assignment {
  id: string
  field_def_id: string
  field_def?: FieldDef
  scope_type: ScopeType
  scope_id: string
  sort_order: number
  visible_on_new: boolean
  required_on_new: boolean
  // Offered on the public guest form (#627). Off unless an administrator turns
  // it on, and only a category's own attachment can be.
  visible_to_guests?: boolean
  // A ticket filed under this place cannot be resolved while the field holds no
  // value (#603). Sent to staff and administrators, never to a requester.
  required_to_resolve?: boolean
}

// A custom field as the public guest form is told about it, from
// GET /guest/fields: what the form needs to draw and check it, and no more.
export interface GuestField {
  id: string
  name: string
  field_type: FieldType
  options?: string[]
  required: boolean
  // The longest value the server accepts, in characters.
  max_length?: number
}

// One value a ticket holds. A requester is sent field_def_id, field_name,
// field_type and value only (1.3.0, H3); everything else is for staff, so it is
// optional here and a requester's card reads none of it.
export interface TicketFieldValue {
  field_def_id: string
  field_name: string
  field_type: FieldType
  value: string
  ticket_id?: string
  options?: string[]
  // Held values no longer offered, so a retired value reads as retired and not
  // as unknown (#626).
  retired_options?: string[]
  // The longest value the server accepts for the field, in characters.
  effective_max_length?: number
  // The value's field is staff only (#603). Staff and administrators only; true
  // or absent.
  staff_only?: boolean
  // The value's field is locked once resolved (#603). Staff and administrators only.
  locked_once_resolved?: boolean
  updated_at?: string
}

// ── SLA ───────────────────────────────────────────────────────────────────────

export interface SLAPolicy {
  id: string
  name: string
  priority?: Priority // absent = applies to every priority
  category_id?: string
  response_target_min: number
  resolution_target_min: number
}

export type SLAColor = 'green' | 'amber' | 'red'

// One target's (response or resolution) live read, embedded on a ticket. Once
// met_at is set the numbers are frozen as of that instant and stop moving —
// color is then the target's final color, so a late response stays red and an
// on-time one stays green forever after.
export interface SLATargetStatus {
  color: SLAColor
  target_min: number
  elapsed_min: number
  remaining_min: number // target_min - elapsed_min; negative when over
  met_at: string | null // set: the numbers above are frozen and color is final
}

// The SLA record a restart replaced (#443): the clock restarted when the ticket
// was reopened, and this is the record it replaced. Never sent after a staff or
// admin priority change, which keeps the clock. One-ticket read only.
export interface SLAEarlierRecord {
  policy_id: string
  policy_name: string
  started_at: string
  superseded_at: string
  outcome: 'met' | 'breached'
}

export interface TicketSLA {
  policy_id: string
  policy_name: string
  response: SLATargetStatus
  resolution: SLATargetStatus
  earlier?: SLAEarlierRecord
}

// --- Dashboard (#675) -------------------------------------------------------

// The cells of the queue strip. The server may later send a key this build does
// not know; the page ignores it (see lib/dashboard.ts).
export type QueueKey =
  | 'assigned_to_me'
  | 'my_groups'
  | 'sla_breached'
  | 'sla_at_risk'
  | 'awaiting_my_reply'
  | 'my_tickets'

export interface QueueCount {
  key: string
  count: number
}

export type AttentionReason = 'breached' | 'at_risk' | 'unassigned' | 'reopened'

// `since` is the instant the row's age is measured from: the ticket's created_at,
// or for a reopened ticket the moment it was reopened. `ticket` is what GET
// /tickets sends this caller for it.
export interface AttentionItem {
  reason: AttentionReason
  since: string
  ticket: Ticket
}

export interface VolumeDay {
  date: string // YYYY-MM-DD, a calendar day in `tz`
  created: number
  resolved: number
}

export interface DashboardVolume {
  tz: string
  days: VolumeDay[]
}

// null is "not part of your dashboard" (a requester's attention and volume),
// [] is "nothing to show".
export interface Dashboard {
  queues: QueueCount[]
  attention: AttentionItem[] | null
  volume: DashboardVolume | null
}

// --- KPI reports (#131) -----------------------------------------------------
// GET /reports/kpi, as docs/DESIGN.md "KPI reports" describes it. Every number
// is the server's; the browser only formats it (lib/kpi.ts).

export type MeasureChangeKind = 'relative' | 'points'
export type MeasureChangeState = 'change' | 'from_zero' | 'no_previous' | 'no_current'

// The server's period-over-period change for one compared measure. `value` is
// null for the states that have no number.
export interface MeasureChange {
  kind: MeasureChangeKind
  state: MeasureChangeState
  value: number | null
}

export interface KpiPeriodMeasures {
  created: number
  resolved: number
  time_to_resolve: { count: number; median_seconds: number | null; p90_seconds: number | null }
  first_response: { count: number; median_seconds: number | null }
  sla: {
    tracked: number
    met: number
    response_met: number
    resolution_met: number
    met_rate: number | null
    response_met_rate: number | null
    resolution_met_rate: number | null
  }
  reopen: { reopened: number; rate: number | null }
}

// The nine measures a card compares. Keys are the measure names the CSV uses.
export interface KpiChanges {
  created: MeasureChange
  resolved: MeasureChange
  time_to_resolve_median: MeasureChange
  time_to_resolve_p90: MeasureChange
  first_response_median: MeasureChange
  sla_met_rate: MeasureChange
  sla_response_met_rate: MeasureChange
  sla_resolution_met_rate: MeasureChange
  reopen_rate: MeasureChange
}

export interface KpiPeriod {
  from: string // YYYY-MM-DD, local to `tz`
  to: string
  days: number
}

// The filters as the server applied them: ids and the priorities in fixed order.
export interface KpiFilters {
  category_id: string | null
  priority: Priority[]
  assignee_group_id: string | null
}

export interface KpiVolume {
  days: VolumeDay[]
  by_category: { id: string; name: string; count: number }[]
  by_priority: { priority: Priority; count: number }[]
}

export type KpiBucketKey = '0_2' | '3_7' | '8_30' | 'over_30'

export interface KpiBacklog {
  as_of: string
  total: number
  buckets: { key: KpiBucketKey; min_days: number; max_days: number | null; count: number }[]
}

// A person or a group; both null for the row of tickets with neither.
export interface KpiNamedCount {
  id: string | null
  name: string | null
  count: number
}

export interface KpiWorkload {
  as_of: string
  total: number
  by_assignee: KpiNamedCount[]
  by_group: KpiNamedCount[]
}

export interface KpiResponse {
  tz: string
  period: KpiPeriod
  previous: KpiPeriod
  filters: KpiFilters
  sla_enabled: boolean
  measures: {
    current: KpiPeriodMeasures
    previous: KpiPeriodMeasures
    change: KpiChanges
  }
  volume: KpiVolume
  backlog: KpiBacklog
  workload: KpiWorkload
}

// ── MCP connections: the consent page ───────────────────────────────────
// The consent handle names one pending authorisation request. It travels in the
// JSON body of these three calls and never in a path, so the request log,
// which records paths, never holds one.

/** What an app may be allowed to do. Write implies read. */
export type ConnectionScope = 'tickets:read' | 'tickets:write'

/** `POST /connect/request` for an error request: the app's own error, held for the person to carry back. */
export interface ConnectRequestError {
  /** An OAuth error code (invalid_scope, invalid_target, ...). Looked up, never shown as text. */
  error: string
  /** The app's callback with `error`, `state` and `iss`. Followed only when the person clicks it. */
  return_to: string
  return_host: string
}

/** `POST /connect/request` for a pending request, answered to a signed-in person. */
export interface ConnectRequestDetails {
  /** What the app called itself. Empty when it gave no name. Not checked by anyone. */
  client_name: string
  redirect: {
    /** `loopback` is an app on this computer; `web` is anywhere else. */
    kind: 'web' | 'loopback'
    host: string
    /** The part of `host` an owner registers; shown in bold. */
    registrable_domain: string
    uri: string
  }
  scopes_requested: ConnectionScope[]
  /** True when nobody has connected this app to this help desk before. */
  first_seen: boolean
  /** How many connections this person already holds to this app. */
  existing_connections: number
  expires_at: string
  you: { display_name: string; email: string; role: Role }
  site_name: string
}

export type ConnectRequestAnswer = ConnectRequestError | ConnectRequestDetails

export interface ConnectApproveInput {
  handle: string
  scopes: ConnectionScope[]
  /** The role the page showed. The server refuses with `role_changed` when it no longer matches. */
  role: Role
  disconnect_older: boolean
}

/** Approve and deny both answer with where the browser goes next. */
export interface ConnectRedirect {
  redirect_to: string
}

// ── MCP connections: lists and the administrator's view ─────────────────

/** One connection as its owner reads it (`GET /me/connections`). Newest first. */
export interface ConnectionView {
  id: string
  /** What the app called itself. Unchecked by anyone: render as text only. */
  client_name: string
  /** Where the app returns to, derived from the address the browser is sent to. */
  redirect: { kind: 'web' | 'loopback'; host: string }
  scopes: ConnectionScope[]
  created_at: string
  expires_at: string
  last_used_at: string | null
}

/**
 * A connection as an administrator reads it. `app_id` is the app's own row id:
 * the one value "Disconnect everyone from this app" is allowed to be built from.
 * `owner` is on the organisation-wide list only.
 */
export interface AdminConnectionView extends ConnectionView {
  app_id: string
  software_id: string | null
  software_version: string | null
  owner?: { id: string; display_name: string; email: string; role: Role }
}

/** What a delete of many answers. */
export interface RevokedCount {
  revoked: number
}

/**
 * What a change to the account's second factors ended (S1). `sessions_ended`
 * counts the other sessions the change signed out; `caller_restricted` says
 * this session was itself left needing a factor, so the page must send it to
 * the cleanup screen.
 */
export interface FactorChangeResult {
  sessions_ended: number
  caller_restricted: boolean
}

/** A confirmed authenticator app: `replaced` is true when it replaced one. */
export interface EnrollConfirmResult extends FactorChangeResult {
  replaced: boolean
}

/**
 * What a passkey removal answers. The two enrolment flags say the removal took
 * the account's last factor and this session now owes a new one, named as the
 * sign-in answer names them; they are absent when nothing is owed.
 * `second_step_at_next_sign_in` is set when this session is single sign-on (so
 * it keeps its session and owes nothing now) and the role requires a second
 * step: the next password sign-in will ask for one.
 */
export interface PasskeyRemoveResult extends FactorChangeResult {
  mfa_enrollment_needed?: boolean
  passkey_enrollment_needed?: boolean
  second_step_at_next_sign_in?: boolean
}

/** What a first or later passkey answers: the other sessions a first factor ended. */
export interface PasskeyAddResult {
  sessions_ended: number
}
