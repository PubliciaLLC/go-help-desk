---
title: ADR candidates
type: meta
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
aliases: [adr candidates, decision harvest]
---
# ADR candidates

This note is the harvest of decisions that `docs/DESIGN.md` states, taken at `verified_at`. It feeds triage: an Opus agent reads each row and decides which ones become ADRs, numbered from ADR-0005 on, and which are kept here for later. Being on this list does not make a decision recorded, and no row is accepted by being listed. Every ADR written from a row starts `Proposed` (see [[conventions#Status values]]).

The seven bullets in `.claude/CLAUDE.md` (at the pinned sha) under "Recorded architecture decisions" are not rows here, except the last two. Bullets 1, 2, 3 and 5 are [[adr-0001-concrete-service-pointers]], [[adr-0002-close-skips-transition-check]], [[adr-0003-atomic-takes-audit-store]] and [[adr-0004-attachments-download-only]]; bullet 4 is the `writeAuditEntry` exception, [[adr-0005-account-audit-best-effort]]. Bullets 6 (the last-administrator guard) and 7 (CIRCL `KnownMalicious`) have no ADR, so they are rows C-205 and C-206 below, marked for ADR-0029 and ADR-0030. The "Already an ADR" column says where a DESIGN row overlaps one of them.

## How the harvest was made

Sources, all in `docs/DESIGN.md`:

- the two decision lists under the headings "Decisions taken without the owner" and "10. Rulings" (every numbered and bulleted item is a row, including the 17 rulings);
- the numbered and bold-led rules of "API hardening (1.3.0): request policy and credential lifecycle", "MCP connections: OAuth authorization code with PKCE (1.3.0)", "One rule per question: the viewer layer (1.3.0)", "MCP hardening (1.3.0)" and "The capability table and the parity matrix (1.3.0)";
- the strong decision markers ("deliberate", "on purpose", "by design", "not built", "accepted", "rejected", "Deferred"): every hit was read, and a hit became a row when it states a decision. Weaker matches ("decided", "will not") were read where they state a decision. Many hits describe behaviour and are not rows.

Column meanings:

- **Decision**: one line, what the document decided. Where a "Rejected:" alternative is the decision (for example "no post-upgrade wizard step"), the row says so.
- **Section**: the nearest heading above the line, exact text, without the `#` marks. The line is a hint at `e732b69b`; cite by heading, never by line.
- **Area**: a short feature label.
- **Importance**: `high` when the decision sets a security boundary, data-integrity rule, audit rule or a cross-cutting contract; `medium` when a rebuilder must match it to get the feature right or an operator sees it; `low` for layout, naming, copy and sequencing.
- **Already an ADR**: `yes` when the row is an ADR's decision; `related` when the row is a neighbour of one.

## Candidates

| ID | Decision | Section (approx. line) | Area | Importance | Already an ADR |
|---|---|---|---|---|---|
| C-001 | No working plugin system in 1.x; plugins are a v2 feature | Versioning Roadmap (L24) | overview | high: Sets the scope of the whole product: no plugin system in 1.x | no |
| C-002 | Guests and registered users are separate settings, not one switch | Ticket Classification (Remedy-style Cascading) (L322) | settings | medium: Changes which operator setting governs guests versus registered users; wrong grouping changes who may submit | no |
| C-003 | No post-upgrade wizard step for the three guest and SSO switches; the safe default is off (alternative rejected) | Ticket Classification (Remedy-style Cascading) (L327) | onboarding | low: Affects upgrade wizard only | no |
| C-004 | Replies are append-only: no edit or delete by anyone; a correction is a new reply | Tickets (v1) (L415) | tickets | high: Changes what the audit trail and the requester can rely on | no |
| C-005 | The phone value is the one value a person chooses, entered by staff for a named requester | Tickets (v1) (L429) | data | medium: Only one value is chosen by a person, and only by staff on a named requester | no |
| C-006 | Closed is terminal and read-only | Closed is terminal and read-only (L524) | tickets | high: Governs whether a closed ticket can be changed or reopened by any path | no |
| C-007 | POST /guest/follow-up is a deliberate guest route with its own refusals | Closed is terminal and read-only (L715) | requester | medium: Guest follow-up route is a deliberate exception to the requester flow | no |
| C-008 | A requester sees the current state and conversation of their ticket, not its history | What a requester sees of a ticket (L825) | requester | medium: Defines what a requester may see of a ticket (privacy) | no |
| C-009 | Reassigning removes the old assignee's follow | Ticket Followers (L856) | tickets | low: Edge rule for follows when assignee changes | no |
| C-010 | Admin-wide audit view (GET /api/v1/admin/audit) is administrators only | Admin-Wide Audit View (L873) | audit | high: Who may read the audit log is a security boundary | no |
| C-011 | The audit view is built not to display PII or regulated data (FERPA, HIPAA, SOX, PCI-DSS) | Admin-Wide Audit View (L875) | audit | high: Protected and sensitive data must never be shown in the audit view | no |
| C-012 | Audit retention is opt-in and off by default; the sweep hard-deletes, with no archive table | Admin-Wide Audit View (L894) | audit | high: Hard deletion of audit history is irreversible | no |
| C-013 | Full-text search uses Postgres english configuration, which drops stop words (accepted trade-off) | Ticket Search (L927) | search | medium: Search results differ from naive expectation (stop words) | no |
| C-014 | available_queue_roles is a role list; admin implicit; accepts only admin and staff | Ticket list views (L1030) | settings | medium: Decides which roles may use the Available queue | no |
| C-015 | 403 for Available is unchanged for a role that is not ticked | Ticket list views (L1037) | api | medium: Status code contract for Available queue | no |
| C-016 | Available is scope=unassigned, not a new scope value (one queue, one name) | Ticket list views (L1121) | api | low: Naming of queue values | no |
| C-017 | assigned_to_me and my_groups are the new filter values, not me or groups | Ticket list views (L1122) | api | low: Naming of group filter values | no |
| C-018 | Three group filters are one general filter held_by=nobody/me/others, valid on every queue | Ticket list views (L1123) | api | low: Shape of group filters | no |
| C-019 | assigned_to_me and my_groups always apply, even with reporter_id, requester or assignee_group_id | Ticket list views (L1124) | api | low: Precedence of new filters | no |
| C-020 | Under scope enforcement a staff member's mine still means everything their scope admits | Ticket list views (L1125) | security | medium: Scope enforcement must not widen or narrow existing meaning | no |
| C-021 | Setting is a role list with admin implicit; boolean rejected | Ticket list views (L1126) | settings | low: Shape of the Available setting | no |
| C-022 | No migration: absent key reads as admins only | Ticket list views (L1127) | data | low: Migration policy for a default value | no |
| C-023 | Available-queue setting is session-only, not API-settable | Ticket list views (L1128) | security | high: Widening ticket visibility must not be automatable | no |
| C-024 | MCP list_tickets gains scope, default visible, refuses unknown values | Ticket list views (L1129) | mcp | medium: MCP parity and default visibility | no |
| C-025 | /me carries can_use_available_queue for a person; the page does not read the setting | Ticket list views (L1130) | frontend | low: Where the page learns its permissions | no |
| C-026 | Search with an empty box lists every visible ticket | Ticket list views (L1132) | tickets | low: Empty-search behaviour | no |
| C-027 | Legacy scope=mine becomes Assigned to Me | Ticket list views (L1134) | frontend | low: Default view mapping | no |
| C-028 | A view the viewer may not use falls back to Assigned to Me silently, not a 403 | Ticket list views (L1135) | frontend | low: Shared links to views the viewer may not use | no |
| C-029 | Tickets is a fixed sidebar group for staff and administrators | Ticket list views (L1137) | frontend | low: Sidebar structure | no |
| C-030 | With scope enforcement on, staff lose pickup tickets from default list unless Staff is ticked | Ticket list views (L1138) | tickets | medium: Operator-visible change when scope enforcement is on | no |
| C-031 | Dashboard strip, list and trend come from one endpoint GET /api/v1/dashboard | Dashboard (L1156) | api | medium: One source of truth for dashboard numbers | no |
| C-032 | SLA cells count what is assigned to the viewer | Dashboard (L1348) | dashboard | low: What SLA cells count | no |
| C-033 | awaiting_reply is a new filter: requester side spoke last on an unresolved ticket | Dashboard (L1349) | tickets | medium: New filter semantics | no |
| C-034 | awaiting_reply is a staff and administrator filter only; a requester gets 403 | Dashboard (L1353) | security | medium: Staff-only filter boundary | no |
| C-035 | Trend counts days in the browser time zone, sent as tz | Dashboard (L1364) | reports | low: Time zone of day buckets | no |
| C-036 | Resolved is COALESCE(resolved_at, closed_at), the current state, with an index | Dashboard (L1365) | reports | medium: Definition of resolved time | no |
| C-037 | Health card is frontend only, reading existing warnings and settings; no health endpoint | Dashboard (L1366) | dashboard | low: Where health data comes from | no |
| C-038 | No MCP dashboard tool (dashboard_summary rejected) | Dashboard (L1371) | mcp | low: MCP tool surface | no |
| C-039 | Staff see Reports counting only tickets their scope admits; administrators only rejected | KPI reports (L1651) | reports | high: Who may see management reports and what they count | no |
| C-040 | Live queries in one read-only repeatable-read transaction, capped at 366 days; no rollup table | KPI reports (L1652) | reports | medium: Consistency and cost of KPI queries | no |
| C-041 | Period measures read tickets finished in the period by COALESCE(resolved_at, closed_at) | KPI reports (L1653) | reports | medium: Which tickets a period measure counts | no |
| C-042 | Time to resolve is creation to finish minus sla_paused_seconds, time in Resolved included | KPI reports (L1654) | sla | medium: How time to resolve is measured | no |
| C-043 | SLA attainment counts finished tickets with a current SLA record, met only if none breached | KPI reports (L1656) | sla | medium: How SLA attainment is counted | no |
| C-044 | Reopen rate is share of finished tickets with reopen_count greater than zero | KPI reports (L1657) | reports | low: Reopen rate definition | no |
| C-045 | CSV is made in the browser from on-screen JSON, formulas neutralised; no server CSV format | KPI reports (L1663) | reports | low: Where CSV is built | no |
| C-046 | No MCP kpi_report tool | KPI reports (L1667) | mcp | low: MCP tool surface | no |
| C-047 | Reports label, route /reports, endpoint /reports/kpi | KPI reports (L1671) | frontend | low: Sidebar and route naming | no |
| C-048 | OAuth client service users are listed on Admin Users with service_account true and auth_type service | OAuth Clients and Service Users (L1782) | auth | medium: Identity of OAuth client service accounts | no |
| C-049 | A service user has no way in; the CHECK keeps it out of the last-administrator guard | OAuth Clients and Service Users (L1809) | auth | high: Which account can never sign in by password | no |
| C-050 | Theme values are light, dark and device, and nothing else is accepted | The choice and where it is stored (L2023) | frontend | low: Only three theme values are accepted anywhere | no |
| C-051 | Section lists UI decisions taken without the owner, each reversible in one line | Decisions taken without the owner (L2983) | ui | low: Records settings-page UI choices taken without the owner | no |
| C-052 | Settings addresses are /admin/settings/<page>, not /admin/system/<page> | Decisions taken without the owner (L2987) | settings | low: Route naming for settings pages | no |
| C-053 | Audit Log stays administrator-only; showing it to staff is rejected | Decisions taken without the owner (L2991) | audit | high: Audit Log visibility change rejected | no |
| C-054 | One draft per page with a leave guard, not one shared draft | Decisions taken without the owner (L2994) | settings | low: Draft handling per page | no |
| C-055 | A save stays Saving until settings are fetched again | Decisions taken without the owner (L2999) | settings | low: Save-state behaviour | no |
| C-056 | Email has two tabs, Notifications and Templates, each with its own address | Decisions taken without the owner (L3002) | settings | low: Email page structure | no |
| C-057 | Features shows its SLA tab at /admin/settings/features with no tab segment | Decisions taken without the owner (L3006) | settings | low: Features page routing | no |
| C-058 | sla_alerts_enabled is its own section after Staff email about tickets | Decisions taken without the owner (L3011) | settings | low: Where SLA alerts setting sits | no |
| C-059 | Available queue goes on Privacy after Ticket visibility | Decisions taken without the owner (L3013) | settings | low: Placement of Available queue setting | no |
| C-060 | Privacy keeps its relative order of sections | Decisions taken without the owner (L3017) | settings | low: Privacy page order | no |
| C-061 | Section headings do not change, including Privacy | Decisions taken without the owner (L3021) | settings | low: Section headings naming | no |
| C-062 | The Email tab's template link section is removed | Decisions taken without the owner (L3023) | settings | low: Email tab link section | no |
| C-063 | Redirect routes check nothing; the target route guards | Decisions taken without the owner (L3026) | settings | low: Redirect routes | no |
| C-064 | UI copy says System then Page then Section | Decisions taken without the owner (L3027) | settings | low: UI copy convention | no |
| C-065 | Notices are reworded but not made into links | Decisions taken without the owner (L3029) | settings | low: Notice wording | no |
| C-066 | Identity (site name and logo) stays on Branding, not Authentication | Decisions taken without the owner (L3035) | settings | low: Identity placement | no |
| C-067 | Mirror of notification preferences is met by the section as it is | Decisions taken without the owner (L3040) | settings | low: Mirror of profile preferences | no |
| C-068 | Each Email address is its own flat route and component | Decisions taken without the owner (L3047) | settings | low: Routing of Email tabs | no |
| C-069 | Draft hook seeds from the query cache and does not render sections before seeding | Decisions taken without the owner (L3052) | settings | low: Draft seeding | no |
| C-070 | Issue 674 is implemented only after 616, 670, 672, 673 and 676 are merged | Decisions taken without the owner (L3056) | process | low: Build sequencing of settings work | no |
| C-071 | Sidebar keeps dense rows; nav scrolls when System does not fit | Decisions taken without the owner (L3063) | settings | low: Sidebar density | no |
| C-072 | Page titles are the sidebar labels | Decisions taken without the owner (L3066) | settings | low: Page titles | no |
| C-073 | A half-signed-in session expires after 5 minutes | Local Auth (Default) (L3079) | auth | high: Session lifetime during second-factor sign-in | no |
| C-074 | Self-service password reset requires email; no email means no reset link | Forgot password (#451) (L3083) | auth | medium: Self-service recovery dependency on email | no |
| C-075 | 403 password_reset_required when password hash is below current cost after grace | Forgot password (#451) (L3091) | auth | medium: Forced password upgrade refusal | no |
| C-076 | Passkey is asserted after the password, never instead of it | Passkeys (WebAuthn) (L3126) | passkeys | high: What a passkey does and does not prove | no |
| C-077 | Passkeys do not claim something you have in the hardware sense | Passkeys (WebAuthn) (L3133) | passkeys | low: Claim made about passkey factor | no |
| C-078 | One person may register several passkeys on purpose | Passkeys (WebAuthn) (L3140) | passkeys | low: Number of keys per account | no |
| C-079 | Passkey attestation is deliberately not built | Passkeys (WebAuthn) (L3569) | passkeys | medium: Attestation scope | no |
| C-080 | AAGUID is stored but not used for policy | Passkeys (WebAuthn) (L3577) | passkeys | low: What is stored for a passkey | no |
| C-081 | Passkey requirement suspension accepts TOTP for those roles until the suspension ends | Passkey required for roles (#616 part c) (L3658) | mfa | medium: Enforcement suspension behaviour | no |
| C-082 | Reloads are serialised, one lock per provider (#619) | SAML (Optional, Off by Default) (L3731) | saml | medium: Concurrency of SSO reloads | no |
| C-083 | Signature is left out of the replay key on purpose (lenient decoding gives several spellings) | SAML (Optional, Off by Default) (L3767) | saml | high: Token signature verification | no |
| C-084 | An operator migrating SSO providers is not blocked by the lockout guard when another administrator can still sign in (warning only) | Identity provider lockout guard (#300) (L3846) | saml | medium: Provider migration rule | no |
| C-085 | MFA is deliberately not consulted in the SSO administrator guard | Identity provider lockout guard (#300) (L3851) | auth | high: Whether a second factor can rescue or strand an admin | no |
| C-086 | Reachability is decided differently per route, on purpose | Identity provider lockout guard (#300) (L3864) | saml | high: How reachable is judged per route | no |
| C-087 | A narrow race between the admin guard read and write is accepted | Identity provider lockout guard (#300) (L3906) | settings | medium: Accepted race in admin guard | no |
| C-088 | Guests attach files from the guest ticket page; attachments stay download-only | Guest Submission (Optional, Off by Default) (L4091) | attachments | medium: Guests may add files but never render them | yes: ADR-0004 |
| C-089 | Allowed attachment types are an operator setting, not a code list | Ticket Submission by Role (L4593) | attachments | medium: Which file types are held | no |
| C-090 | Lowering the overall attachment limit below the stored guest value is accepted | Per-file size limit (#673) (L4768) | attachments | low: Lowering the overall limit below a stored guest value is accepted | no |
| C-091 | attachment_max_mb is session-only; API keys may not change it | Per-file size limit (#673) (L5027) | attachments | medium: Who may change the attachment size limit | no |
| C-092 | Scanner-unreachable default is required: refuse with 503, because accepting unchecked files is not a position anyone holds deliberately | Attachment scanning (L5081) | attachments | high: Failure behaviour of the scanner | no |
| C-093 | A deliberate policy off is not warned about; the stale-off banner shows only for an unchosen policy | Attachment scanning (L5102) | attachments | medium: How a deliberate off policy is displayed | no |
| C-094 | Attachments are download-only; there is no previewer and there will not be one | Attachment scanning (L5117) | attachments | high: Whether attachments may ever be rendered inline | yes: ADR-0004 |
| C-095 | Inline attachment rendering is refused as a deliberate trade for a whole class of stored XSS | Attachment scanning (L5127) | attachments | high: Accepted trade of convenience for security | yes: ADR-0004 |
| C-096 | ZIP is no longer accepted as a .docx; Office documents are identified as Office documents | The three tiers an upload is stored in (L5406) | attachments | medium: Office and ZIP type detection direction | no |
| C-097 | The reputation verdict is deliberately not consulted for the scan outcome; only the scanner decides | Reputation lookup (L5656) | reputation | medium: What reputation verdicts may decide | no |
| C-098 | A reputation result does not render as reassurance | Reputation lookup (L5747) | reputation | medium: Wording of reputation claims | no |
| C-099 | Reputation state is known, deliberately not known_good | Reputation lookup (L5753) | reputation | medium: State naming for reputation results | no |
| C-100 | MCP connection discovery endpoints are public by design | REST API (L5830) | mcp | medium: Public endpoints for connection discovery | no |
| C-101 | Consent page answers on the binding cookie alone | REST API (L5832) | mcp | medium: Consent page authorisation | no |
| C-102 | Streamable HTTP at /mcp is stateless | MCP Interface (L5844) | mcp | medium: MCP transport session model | no |
| C-103 | A breaking REST contract change was made deliberately in the beta bug-fix branch | MCP Interface (L5877) | api | medium: Breaking REST change in a beta | no |
| C-104 | JWT_SECRET under 32 bytes or unset: server generates and stores a random 32-byte key | Authentication Methods (L5936) | security | high: Behaviour when JWT_SECRET is missing or short | no |
| C-105 | audit scope on API credentials is administrator only | Credential Scopes (L5995) | audit | high: Audit scope on API keys | no |
| C-106 | A key's entry sits beside a credential its owner already holds | Credential Scopes (L6313) | api | low: Where credential entries sit | no |
| C-107 | A blank webhook secret clears it by design; deliveries are then unsigned | Credential Scopes (L6387) | webhooks | medium: Clearing a webhook secret | no |
| C-108 | Outbound ports are not restricted, and the stored delivery error class tells the admin whether a host and port answered (accepted) | Other protections (L6458) | notifications | low: Acceptance of hook configuration failures | no |
| C-109 | SAML metadata and OIDC issuer URLs are not address-checked; restricted by who may set them | Other protections (L6460) | security | high: SSRF boundary for identity provider URLs | no |
| C-110 | One request policy applies to every route: origin guard, body decoding, error shape, headers | One request policy (L6493) | api | high: Request policy shape | no |
| C-111 | OAuth and well-known routes sit outside the origin guard by design | One request policy (L6507) | security | medium: Origin guard exemptions | no |
| C-112 | Sign-in form posts from its own origin by design | One request policy (L6525) | auth | low: Sign-in form posting origin | no |
| C-113 | No ETag or If-Match on PATCH (deliberate, C-12) | One request policy (L6628) | api | low: Concurrency control on PATCH | no |
| C-114 | Logo and site-icon file routes answer a missing file in a stated way (exceptions, deliberate) | One request policy (L6654) | api | low: Missing-file answer | no |
| C-115 | A password is accepted only where sign-in would accept it | Fresh proof for actions that make credentials (C-02) (L6792) | auth | low: Where a password is accepted | no |
| C-116 | APIKeyAuth refuses a key whose owner's role may hold no key (defence in depth) | A credential's life follows its owner's (C-03, F5) (L6932) | api | high: Second check on API keys | no |
| C-117 | OAuth tokens follow a different rule from API keys: the role check is the boundary for both | A credential's life follows its owner's (C-03, F5) (L6937) | api | high: Token acceptance rule for OAuth tokens | no |
| C-118 | A person's display theme is not shown in the administrator's view of them | A credential's life follows its owner's (C-03, F5) (L6987) | privacy | medium: Privacy of a person's display theme | no |
| C-119 | Settings are defined in one table, the settings allow-list | Settings: one table (C-04, DE-9, C-20) (L6992) | api | high: Where settings keys are defined | no |
| C-120 | Routes are declared in one table of who may call what | Routes: one table of who may call what (L7057) | api | high: Who may call which route | no |
| C-121 | Creating and re-pointing hooks is session-only, with step-up | Webhooks (C-08, DE-7, C-15) (L7133) | webhooks | medium: Step-up for hook changes | no |
| C-122 | Step-up covers the address and switching a hook back on | Webhooks (C-08, DE-7, C-15) (L7151) | webhooks | medium: Step-up scope | no |
| C-123 | No failure limit on client-credentials; secrets are 256 random bits | OAuth token endpoint (C-09) (L7236) | api | medium: Client secret brute-force policy | no |
| C-124 | TRUSTED_PROXIES decides which forwarded client addresses the server believes | Rate limits and client addresses (C-05) (L7244) | ops | medium: Client address trust | no |
| C-125 | Rate limits apply per person for every authenticated non-GET request | Rate limits and client addresses (C-05) (L7259) | api | medium: Rate limit subject | no |
| C-126 | SETUP_TOKEN optional gate on POST /setup | First-run setup and signup links (C-16, C-17) (L7300) | auth | medium: First-run setup protection | no |
| C-127 | Signup link is a 256-bit token stored only as a hash | First-run setup and signup links (C-16, C-17) (L7311) | auth | medium: Signup link storage | no |
| C-128 | SAML metadata fetch capped at 4 MiB beside 15 second timeout | Small items (L7332) | saml | low: Metadata fetch cap | no |
| C-129 | Every write from a non-matching browser origin is refused first | What an existing install or script sees (L7337) | security | medium: Origin check order | no |
| C-130 | Any person can connect an AI assistant to MCP (owner decision) | MCP connections: OAuth authorization code with PKCE (1.3.0) (L7365) | mcp | high: Who may connect an AI assistant | no |
| C-131 | MCP connection shape is OAuth authorization code with PKCE (why this shape) | Why this shape (L7393) | mcp | high: Why MCP connections use OAuth with PKCE and not keys or cookies | no |
| C-132 | MCP connections are not requester API keys | Why this shape (L7395) | mcp | high: Credential model for assistants | no |
| C-133 | MCP connections never share the browser session cookie | Why this shape (L7399) | mcp | high: Session model for assistants | no |
| C-134 | OAuth 2.1 authorization code with PKCE follows the MCP authorization revision | Why this shape (L7403) | mcp | medium: Protocol basis for MCP auth | no |
| C-135 | The consent handle is never in an API path | Endpoints (L7468) | mcp | medium: Consent handle exposure | no |
| C-136 | The connection handle may appear in a reverse proxy's access log (accepted) | Endpoints (L7471) | security | medium: Token leakage through proxy logs | no |
| C-137 | OAuth discovery and token routes are callable from any origin by design | Endpoints (L7482) | api | medium: CORS on discovery routes | no |
| C-138 | Connections work only while mcp_enabled, mcp_connections_enabled and related switches all hold | Endpoints (L7527) | mcp | medium: Connection kill switch | no |
| C-139 | Only this help desk's resource values are accepted at authorize, token and refresh | Metadata (L7610) | mcp | medium: Accepted resource values | no |
| C-140 | Redirect URI allow-list: https, loopback http, and the administrator list | Registration (`POST /oauth/register`) (L7718) | mcp | high: Redirect URI policy | no |
| C-141 | Only https web hosts and loopback http are accepted as redirect URIs | Redirect URIs (L7729) | mcp | medium: Scheme rule for redirects | no |
| C-142 | Anything else is refused, including plain http on other hosts | Redirect URIs (L7737) | mcp | medium: Refusal rule for redirect URIs | no |
| C-143 | The redirect list fails closed: unreadable settings answer unavailable, never no restriction | Redirect URIs (L7769) | mcp | high: Failure mode of the redirect allow-list | no |
| C-144 | Authorisation errors are shown on the page and never redirected | The authorization request (`GET /oauth/authorize`) (L7779) | mcp | medium: Where authorisation errors go | no |
| C-145 | A consent return path is accepted only when it has the same origin as the location | The consent page (`/connect`) (L7882) | mcp | medium: Return path validation on consent | no |
| C-146 | Any role may approve, at a session that passed MFA | The consent page (`/connect`) (L7887) | mcp | medium: Who may approve a connection | no |
| C-147 | Consent is asked every time; nothing is remembered silently | The consent page (`/connect`) (L8032) | mcp | high: Consent reuse | no |
| C-148 | Consent page is protected against framing and CSRF | The consent page (`/connect`) (L8034) | mcp | medium: Framing and CSRF on consent | no |
| C-149 | A code presented a second time is invalid_grant, and the connection it produced is deleted with everything it issued | Tokens (`POST /oauth/token`) (L8082) | mcp | medium: Code reuse handling | no |
| C-150 | A refresh token presented again within 10 seconds of rotation is accepted | Tokens (`POST /oauth/token`) (L8101) | mcp | medium: Refresh token rotation grace | no |
| C-151 | Expiry is measured by the database clock | Tokens (`POST /oauth/token`) (L8108) | mcp | low: Clock source for token expiry | no |
| C-152 | Connection tokens are opaque and stored, so the owner's loss of authority kills them at once | Tokens (`POST /oauth/token`) (L8175) | mcp | high: Token format choice | no |
| C-153 | Connection tokens are bound to /mcp; every /api/v1 route answers 401 to them | A request with a connection token becomes a viewer (L8246) | mcp | high: Which surface a connection token reaches | no |
| C-154 | A requester's connection can do exactly what the requester's web session can do | A request with a connection token becomes a viewer (L8288) | mcp | high: What a requester's connection can do | no |
| C-155 | Account changes delete every connection in the same statement as the change | Connections die with the owner's authority, and with recovery (L8327) | mcp | high: Effect of account changes on connections | no |
| C-156 | An approval racing an account change cannot win | Connections die with the owner's authority, and with recovery (L8361) | mcp | medium: Race between approval and account change | no |
| C-157 | Telling a stale request which recovery happened is accepted (it learns nothing sensitive) | Connections die with the owner's authority, and with recovery (L8407) | mcp | low: Stale request recovery | no |
| C-158 | One rule per question: the viewer layer decides who may see what | One rule per question: the viewer layer (1.3.0) (L8771) | api | high: Single rule per question across API, MCP and UI | no |
| C-159 | A role the code does not recognise is a requester everywhere (fail closed) | One rule per question: the viewer layer (1.3.0) (L8817) | api | high: Default for unknown roles | no |
| C-160 | Requester rules live in the service, not the handler | One rule per question: the viewer layer (1.3.0) (L8869) | api | medium: Where requester rules live | no |
| C-161 | Authorisation comes before validation | One rule per question: the viewer layer (1.3.0) (L8897) | api | medium: Order of authorisation and validation | no |
| C-162 | Refuse or warn, never silently drop | One rule per question: the viewer layer (1.3.0) (L8902) | api | medium: Handling of values a caller may not set | no |
| C-163 | MCP mirrors the person: the assistant does what the requester can do on the web | MCP hardening (1.3.0) (L9083) | mcp | high: What an MCP assistant may do | no |
| C-164 | MCP does not expose tags, followers or priority, on purpose | MCP hardening (1.3.0) (L9105) | mcp | medium: MCP feature omissions | no |
| C-165 | Ticket text is data and is marked as such in every tool answer | MCP hardening (1.3.0) (L9136) | mcp | high: Treatment of ticket text in tool answers | no |
| C-166 | Unknown tool arguments are refused | MCP hardening (1.3.0) (L9175) | mcp | medium: Unknown argument handling | no |
| C-167 | Audit entries gain who and through what for MCP calls | MCP hardening (1.3.0) (L9195) | audit | medium: Attribution of MCP actions | no |
| C-168 | MCP can be turned off with mcp_enabled, default on when absent | MCP hardening (1.3.0) (L9235) | mcp | medium: Kill switch default | no |
| C-169 | At most five open MCP streams per owner | MCP hardening (1.3.0) (L9254) | mcp | low: Stream limit | no |
| C-170 | The capability table holds persona by capability in Go; no other permission source | The capability table and the parity matrix (1.3.0) (L9265) | api | high: Where the permission table lives | no |
| C-171 | Exceptions to the capability cell are declared, not implied | The capability table and the parity matrix (1.3.0) (L9342) | api | medium: Divergences from the matrix | no |
| C-172 | Parity matrix tests check REST and SSO answers against the table | The capability table and the parity matrix (1.3.0) (L9365) | api | medium: Parity testing | no |
| C-173 | Outbound mail may carry ticket content; it is sent from the operator's domain and deliberately not restricted by template | Notifications (v1) (L9642) | notifications | medium: Who controls mail text | no |
| C-174 | Match on tracking references is loose on purpose | Notifications (v1) (L10027) | notifications | low: Matching of ticket references | no |
| C-175 | The unlock command is deliberately not covered by the feature described there | The bus (L10236) | ops | low: Unlock command is outside the stated test scope on purpose | no |
| C-176 | A duplicate email is accepted; email has no id to deduplicate on | The bus (L10271) | notifications | low: Email duplicate handling | no |
| C-177 | One event per ticket per committed transaction | 1. One event per ticket per committed transaction (L10398) | notifications | high: Event granularity | no |
| C-178 | The outbox write is inside the change's transaction | 3. The outbox write is inside the change's transaction (L10538) | data | high: Where the outbox row is written | related: ADR-0003 |
| C-179 | No separate announcing InTx; one way in for producers, in the same transaction | 3. The outbox write is inside the change's transaction (L10542) | data | high: Transactional outbox shape | related: ADR-0003 |
| C-180 | A failed lookup retries the change with nothing queued (ruling 15) | 3. The outbox write is inside the change's transaction (L10585) | notifications | medium: Retry behaviour on failed lookups | no |
| C-181 | A consumer is still a channel row; there is no shared log with positions | 4. A consumer is still a channel row (no shared log with positions) (L10593) | notifications | high: Consumer model | no |
| C-182 | Consumers reading from their own position was considered and not built | 4. A consumer is still a channel row (no shared log with positions) (L10596) | notifications | low: Consumer position model | no |
| C-183 | Out of scope, not built: ordering between events, a plugin API, and a message broker | 8. Out of scope (not built) (L10888) | notifications | low: Event ordering scope | no |
| C-184 | Outbox rows are written inside the change's own transaction | 10. Rulings (L10934) | notifications | high: Outbox write placement | no |
| C-185 | Event names are the same whichever button made the change | 10. Rulings (L10935) | notifications | medium: Event naming | no |
| C-186 | ticket.priority_changed and ticket.classified are subscribable hook names | 10. Rulings (L10939) | notifications | medium: Hook event names | no |
| C-187 | The webhook body is unchanged; internal event data is not added to it | 10. Rulings (L10941) | notifications | medium: Hook body contract | no |
| C-188 | Auto-assignment moves into the create transaction | 10. Rulings (L10945) | tickets | medium: Auto-assignment timing | no |
| C-189 | A hook subscribed to several names gets one delivery per change, labelled with one name | 10. Rulings (L10946) | notifications | medium: Delivery per change | no |
| C-190 | The tracking number stays out of the raw webhook body | 10. Rulings (L10953) | notifications | medium: Tracking number in webhook body | no |
| C-191 | One event per ticket; a follow-up gives a new event plus a linked event | 10. Rulings (L10955) | notifications | medium: Event per ticket | no |
| C-192 | Build order for the event work is fixed by PR dependency | 10. Rulings (L10958) | process | low: Build order for event work | no |
| C-193 | The Also line names only kinds the hook subscribes to | 10. Rulings (L10964) | notifications | medium: Also line in chat | no |
| C-194 | Mail is deduplicated by recipient, so each address gets one mail per change | 10. Rulings (L10968) | notifications | medium: Duplicate mail for self-routed creators | no |
| C-195 | Reply text goes only to hooks subscribed to replies | 10. Rulings (L10975) | notifications | medium: Reply text disclosure to hooks | no |
| C-196 | A same-status change announces nothing about status | 10. Rulings (L10979) | notifications | low: Status announcement on same-status change | no |
| C-197 | Chat headlines for the two new events are readable: Priority changed, Reclassified | 10. Rulings (L10987) | notifications | low: Headline wording for new events | no |
| C-198 | A failed lookup of followers or group members retries; no partial mail | 10. Rulings (L10991) | notifications | medium: Retry on failed follower or group lookup | no |
| C-199 | An assignment that changes nothing announces nothing | 10. Rulings (L10994) | notifications | low: Assignment with no change | no |
| C-200 | An auto-routing assignment names nobody as the actor | 10. Rulings (L11000) | notifications | low: Actor on auto-routed assignment | no |
| C-201 | Only administrators create, edit and delete canned responses | Permissions (L11418) | canned | medium: Who may manage canned responses | no |
| C-202 | Per-user or per-group manage-canned-responses capability is deferred to v3 with custom roles | Deferred (L11422) | canned | medium: Governs who can manage canned responses in a future version | no |
| C-203 | Variable substitution, rich-text bodies and usage analytics are deferred to a later version | Deferred (L11423) | canned | low: Scope of later canned-response features | no |
| C-204 | Item-level scoping is not planned; it would mirror the group-scope model | Deferred (L11424) | canned | low: Scoping model for canned responses | no |
| C-205 | The last-administrator guard does not cover credentials: removing an administrator's last way to authenticate is not refused, and the guard grows a fourth case in the passwordless sign-in change | Passkeys (WebAuthn) (L3491); the rule is in .claude/CLAUDE.md, "Recorded architecture decisions", bullet 6 | auth | high, needs ADR-0029/0030, owner call on the last-administrator guard | no |
| C-206 | CIRCL hashlookup's `KnownMalicious` field is read by nothing, on purpose; wiring it to Detected would report benign files as malware | Reputation lookup (L5680); the rule is in .claude/CLAUDE.md, "Recorded architecture decisions", bullet 7 | security | high, needs ADR-0029/0030, owner call on the last-administrator guard | no |

## Not in this list

- The founding answers in `docs/design-questions.md` and the plugin trust model are not in DESIGN.md and are not harvested here. The plan lists them for their own ADRs. The plan's count of 17 founding answers was not checked in this harvest.
- The "Rejected:" alternatives are about 108 lines in DESIGN.md. An alternative that belongs to a listed decision is folded into that row. Alternatives with no decision of their own are not rows. The dashboard, KPI and search bullets (roughly lines 1121 to 1371 and 1651 to 1671) are where Opus triage should look for rows that were folded.
- The "Out of scope (not built)" list at section "8. Out of scope (not built)" is one row (C-183, line 10888), though it names three deferrals: event ordering, a plugin API and a message broker.
- Rows cite no code. Code evidence is for the ADR, after triage.

## Counts

- Candidates: 206 rows (C-001 to C-206).
- Importance: 49 high, 88 medium, 69 low.
- Already an ADR: 3 rows `yes` (ADR-0004: lines 4091, 5117 and 5127); 2 rows `related` (ADR-0003: lines 10538 and 10542).
