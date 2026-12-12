---
title: DESIGN.md heading map
type: meta
area: meta
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
aliases: [design-map, heading map]
---
# DESIGN.md heading map

This note lists every heading of `docs/DESIGN.md`, in document order, and says which handbook
note covers each one. It is the coverage record the checker reads: every DESIGN.md heading must appear here, and every
target must be a note in [[note-inventory]].

How to read the table:

- **Heading** is the exact heading text, without the `#` marks. Use it in a
  `(spec: DESIGN.md, section "<heading>")` citation.
- **Disambiguated form** is the same text, except where the heading text repeats. Then it is
  `Ancestor > Heading`, with the nearest ancestor whose text is unique. Two headings repeat:
  `Audit` (under "MCP connections: OAuth authorization code with PKCE (1.3.0)") and `Audit`
  (under "Custom Fields").
- **Line** is an approximate hint only. DESIGN.md lines move with every edit, so cite the
  heading text, never the line.
- **Target** is the note that covers the section's content. **Also** is an optional second
  note that covers part of it. Each target was chosen by reading the section, not its title.
- Level `H1` to `H4` is the heading level in DESIGN.md. Lines that begin with `#` and a digit
  (for example `#131, so all five prerequisites...`) are prose, not headings, and are not
  listed. Headings inside fenced code blocks: none.

| Level | Heading | Disambiguated form | Line (approx.) | Target | Also |
|---|---|---|---|---|---|
| H1 | Go Help Desk — Design Document | Go Help Desk — Design Document | 1 | [[home]] |  |
| H2 | Overview | Overview | 3 | [[product-and-scope]] |  |
| H2 | Versioning Roadmap | Versioning Roadmap | 7 | [[product-and-scope]] |  |
| H2 | Tech Stack | Tech Stack | 30 | [[system-context]] |  |
| H2 | Data Model | Data Model | 41 | [[moc-data-model]] |  |
| H3 | Ticket Classification (Remedy-style Cascading) | Ticket Classification (Remedy-style Cascading) | 43 | [[cti-classification]] |  |
| H3 | Tickets (v1) | Tickets (v1) | 402 | [[ticket-model-and-statuses]] | [[data-tickets]] |
| H3 | Users & Roles | Users & Roles | 443 | [[personas-and-roles]] | [[users-and-user-management]] |
| H3 | User Management (Admin) | User Management (Admin) | 457 | [[users-and-user-management]] |  |
| H3 | Ticket Lifecycle | Ticket Lifecycle | 473 | [[ticket-lifecycle]] |  |
| H4 | Closed is terminal and read-only | Closed is terminal and read-only | 524 | [[ticket-lifecycle]] |  |
| H3 | What a requester sees of a ticket | What a requester sees of a ticket | 823 | [[requester-view-and-visibility]] |  |
| H3 | Ticket Followers | Ticket Followers | 845 | [[followers-and-activity]] |  |
| H3 | Ticket CC recipients | Ticket CC recipients | 859 | [[copy-recipients]] | [[data-tickets]] |
| H3 | Ticket Activity Feed | Ticket Activity Feed | 1447 | [[followers-and-activity]] | [[audit]] |
| H3 | Admin-Wide Audit View | Admin-Wide Audit View | 871 | [[audit]] |  |
| H3 | Tags | Tags | 898 | [[tags]] |  |
| H3 | Ticket Search | Ticket Search | 910 | [[ticket-search]] |  |
| H3 | Ticket list views | Ticket list views | 979 | [[ticket-list-views-and-filters]] |  |
| H3 | Dashboard | Dashboard | 1152 | [[dashboard]] |  |
| H3 | KPI reports | KPI reports | 1384 | [[kpi-reports]] |  |
| H3 | Linked Tickets | Linked Tickets | 1683 | [[follow-ups-and-linked-tickets]] |  |
| H3 | OAuth Clients and Service Users | OAuth Clients and Service Users | 1761 | [[oauth-clients-and-service-users]] |  |
| H3 | Groups & Scope | Groups & Scope | 1818 | [[groups-and-scope]] |  |
| H3 | Branding | Branding | 1843 | [[branding-and-site-icon]] |  |
| H4 | Icon and home screen (#708) | Icon and home screen (#708) | 1852 | [[branding-and-site-icon]] |  |
| H3 | Appearance (dark mode) (#709, 1.3.0) | Appearance (dark mode) (#709, 1.3.0) | 2012 | [[appearance-dark-mode]] |  |
| H4 | The choice and where it is stored | The choice and where it is stored | 2021 | [[appearance-dark-mode]] |  |
| H4 | Which theme a page uses (precedence) | Which theme a page uses (precedence) | 2051 | [[appearance-dark-mode]] | [[theme-and-no-flash]] |
| H4 | No flash of the wrong theme | No flash of the wrong theme | 2095 | [[theme-and-no-flash]] |  |
| H4 | The switch | The switch | 2125 | [[appearance-dark-mode]] | [[ui-components]] |
| H4 | Colours: tokens, not palette classes | Colours: tokens, not palette classes | 2151 | [[appearance-dark-mode]] | [[ui-components]] |
| H4 | Charts and exports | Charts and exports | 2226 | [[appearance-dark-mode]] |  |
| H4 | Editor and rendered Markdown | Editor and rendered Markdown | 2243 | [[appearance-dark-mode]] | [[markdown-pipeline]] |
| H4 | Website screenshots | Website screenshots | 2251 | [[appearance-dark-mode]] |  |
| H4 | Not in scope | Not in scope | 2261 | [[appearance-dark-mode]] |  |
| H3 | Update check (opt-in, #170) | Update check (opt-in, #170) | 2269 | [[update-check]] |  |
| H3 | Post-upgrade wizard (1.3.0) | Post-upgrade wizard (1.3.0) | 2280 | [[post-upgrade-wizard]] |  |
| H3 | Settings pages under System (#674) | Settings pages under System (#674) | 2291 | [[settings]] | [[settings-shell-and-drafts]] |
| H4 | The pages | The pages | 2336 | [[settings]] |  |
| H4 | Addresses and redirects | Addresses and redirects | 2407 | [[settings]] |  |
| H4 | Who sees what | Who sees what | 2432 | [[settings]] |  |
| H4 | Sidebar | Sidebar | 2443 | [[settings-shell-and-drafts]] |  |
| H4 | The page shell and tabs | The page shell and tabs | 2489 | [[settings-shell-and-drafts]] |  |
| H4 | State: one draft per page | State: one draft per page | 2554 | [[settings-shell-and-drafts]] |  |
| H4 | Copy that names a place | Copy that names a place | 2764 | [[settings]] |  |
| H4 | Phone layout | Phone layout | 2812 | [[small-screens]] | [[settings]] |
| H4 | Docs, screenshots and tests | Docs, screenshots and tests | 2829 | [[settings]] | [[frontend-unit-tests]] |
| H4 | Decisions taken without the owner | Decisions taken without the owner | 2983 | [[settings]] | [[adr-candidates]] |
| H2 | Authentication | Authentication | 3071 | [[authn-overview]] |  |
| H3 | Local Auth (Default) | Local Auth (Default) | 3073 | [[local-auth-and-passwords]] |  |
| H3 | Forgot password (#451) | Forgot password (#451) | 3081 | [[local-auth-and-passwords]] |  |
| H3 | Rate limits (#621) | Rate limits (#621) | 3094 | [[rate-limits]] |  |
| H3 | Passkeys (WebAuthn) | Passkeys (WebAuthn) | 3121 | [[passkeys]] |  |
| H3 | Passkey required for roles (#616 part c) | Passkey required for roles (#616 part c) | 3584 | [[passkey-required-roles]] |  |
| H3 | SAML (Optional, Off by Default) | SAML (Optional, Off by Default) | 3704 | [[saml]] |  |
| H3 | OIDC (Optional, Off by Default) | OIDC (Optional, Off by Default) | 3806 | [[oidc]] |  |
| H3 | Self-Service Signup (Optional, Off by Default) | Self-Service Signup (Optional, Off by Default) | 3816 | [[self-service-signup]] |  |
| H3 | Identity provider lockout guard (#300) | Identity provider lockout guard (#300) | 3826 | [[idp-lockout-guard]] |  |
| H2 | Submission, Attachments and Small Screens | Submission, Attachments and Small Screens | 3921 | [[moc-features]] |  |
| H3 | Guest Submission (Optional, Off by Default) | Guest Submission (Optional, Off by Default) | 3923 | [[guest-access]] |  |
| H3 | Small screens | Small screens | 4097 | [[small-screens]] |  |
| H3 | Restricted sessions and own factor changes | Restricted sessions and own factor changes | 4216 | [[sessions-and-jwt]] | [[mfa-totp]] |
| H3 | Ticket text formatting | Ticket text formatting | 5224 | [[text-formatting]] |  |
| H3 | Ticket Submission by Role | Ticket Submission by Role | 4392 | [[ticket-submission-by-role]] |  |
| H3 | Per-file size limit (#673) | Per-file size limit (#673) | 4607 | [[attachment-upload-and-storage]] |  |
| H3 | Attachment scanning | Attachment scanning | 5058 | [[attachment-scanning]] |  |
| H3 | What an upload actually is | What an upload actually is | 5209 | [[attachment-upload-and-storage]] | [[attachment-scanning]] |
| H3 | The three tiers an upload is stored in | The three tiers an upload is stored in | 5306 | [[attachment-upload-and-storage]] |  |
| H3 | Reputation lookup | Reputation lookup | 5542 | [[attachment-reputation]] |  |
| H2 | API | API | 5813 | [[moc-api]] |  |
| H3 | REST API | REST API | 5815 | [[api-conventions]] |  |
| H3 | MCP Interface | MCP Interface | 5840 | [[mcp-server]] |  |
| H3 | Authentication Methods | Authentication Methods | 5904 | [[auth-methods-and-scopes]] |  |
| H3 | Credential Scopes | Credential Scopes | 5982 | [[auth-methods-and-scopes]] | [[api-keys]] |
| H3 | Other protections | Other protections | 6394 | [[threat-model]] | [[rate-limits]] |
| H3 | API hardening (1.3.0): request policy and credential lifecycle | API hardening (1.3.0): request policy and credential lifecycle | 6482 | [[request-policy]] | [[credential-lifecycle]] |
| H4 | One request policy | One request policy | 6493 | [[request-policy]] |  |
| H4 | Fresh proof for actions that make credentials (C-02) | Fresh proof for actions that make credentials (C-02) | 6696 | [[fresh-proof-reauth]] |  |
| H4 | A credential's life follows its owner's (C-03, F5) | A credential's life follows its owner's (C-03, F5) | 6865 | [[credential-lifecycle]] |  |
| H4 | Secrets at rest (1.3.0) | Secrets at rest (1.3.0) | 6969 | [[secrets-and-crypto]] | [[pkg-atrest]] |
| H4 | Settings: one table (C-04, DE-9, C-20) | Settings: one table (C-04, DE-9, C-20) | 6992 | [[settings-keys]] | [[request-policy]] |
| H4 | Routes: one table of who may call what | Routes: one table of who may call what | 7057 | [[route-map]] | [[request-policy]] |
| H4 | Webhooks (C-08, DE-7, C-15) | Webhooks (C-08, DE-7, C-15) | 7133 | [[webhooks]] | [[request-policy]] |
| H4 | OAuth token endpoint (C-09) | OAuth token endpoint (C-09) | 7190 | [[oauth-and-well-known]] |  |
| H4 | Rate limits and client addresses (C-05) | Rate limits and client addresses (C-05) | 7242 | [[rate-limits]] | [[request-policy]] |
| H4 | First-run setup and signup links (C-16, C-17) | First-run setup and signup links (C-16, C-17) | 7292 | [[setup-and-first-run]] | [[self-service-signup]] |
| H4 | Small items | Small items | 7325 | [[request-policy]] |  |
| H4 | What an existing install or script sees | What an existing install or script sees | 7335 | [[upgrade-and-rollback]] |  |
| H3 | MCP connections: OAuth authorization code with PKCE (1.3.0) | MCP connections: OAuth authorization code with PKCE (1.3.0) | 7363 | [[mcp-connections]] |  |
| H4 | Why this shape | Why this shape | 7393 | [[mcp-connections]] |  |
| H4 | What is supported, and what is not | What is supported, and what is not | 7421 | [[mcp-connections]] |  |
| H4 | Endpoints | Endpoints | 7437 | [[oauth-and-well-known]] | [[mcp-connections]] |
| H4 | Metadata | Metadata | 7542 | [[oauth-and-well-known]] |  |
| H4 | Registration (`POST /oauth/register`) | Registration (`POST /oauth/register`) | 7616 | [[oauth-and-well-known]] | [[mcp-connections]] |
| H4 | Redirect URIs | Redirect URIs | 7723 | [[mcp-connections]] |  |
| H4 | The authorization request (`GET /oauth/authorize`) | The authorization request (`GET /oauth/authorize`) | 7774 | [[mcp-connections]] |  |
| H4 | The consent page (`/connect`) | The consent page (`/connect`) | 7865 | [[mcp-connections]] |  |
| H4 | Tokens (`POST /oauth/token`) | Tokens (`POST /oauth/token`) | 8044 | [[mcp-connections]] | [[oauth-and-well-known]] |
| H4 | A request with a connection token becomes a viewer | A request with a connection token becomes a viewer | 8195 | [[mcp-connections]] | [[viewer-layer]] |
| H4 | Connections die with the owner's authority, and with recovery | Connections die with the owner's authority, and with recovery | 8325 | [[mcp-connections]] |  |
| H4 | The person's controls and the administrator's | The person's controls and the administrator's | 8457 | [[mcp-connections]] |  |
| H4 | Audit | MCP connections: OAuth authorization code with PKCE (1.3.0) > Audit | 8542 | [[mcp-connections]] | [[audit]] |
| H4 | Data and cleanup | Data and cleanup | 8577 | [[data-mcp-connections]] |  |
| H4 | Threats and what answers each | Threats and what answers each | 8609 | [[mcp-connections]] | [[threat-model]] |
| H4 | Trying it (administrators) | Trying it (administrators) | 8636 | [[mcp-connections]] |  |
| H4 | Documentation | Documentation | 8656 | [[mcp-connections]] | [[oauth-and-well-known]] |
| H4 | Tests that define done | Tests that define done | 8670 | [[mcp-connections]] | [[backend-integration-tests]] |
| H3 | One rule per question: the viewer layer (1.3.0) | One rule per question: the viewer layer (1.3.0) | 8769 | [[viewer-layer]] | [[capability-table]] |
| H3 | MCP hardening (1.3.0) | MCP hardening (1.3.0) | 9081 | [[mcp-server]] | [[viewer-layer]] |
| H3 | The capability table and the parity matrix (1.3.0) | The capability table and the parity matrix (1.3.0) | 9263 | [[capability-table]] | [[parity-matrix]] |
| H2 | Plugin Infrastructure (v2) | Plugin Infrastructure (v2) | 9465 | [[plugins-stub]] |  |
| H3 | Capabilities (v2) | Capabilities (v2) | 9480 | [[plugins-stub]] |  |
| H3 | Theming | Theming | 9486 | [[plugins-stub]] | [[appearance-dark-mode]] |
| H3 | Trust Model | Trust Model | 9492 | [[plugins-stub]] |  |
| H3 | Distribution | Distribution | 9497 | [[plugins-stub]] |  |
| H2 | Notifications (v1) | Notifications (v1) | 9506 | [[notifications-and-email]] | [[email-templates]] |
| H2 | Ticket Events: One Change, One Event | Ticket Events: One Change, One Event | 10183 | [[events-and-outbox]] |  |
| H3 | How it works | How it works | 10198 | [[events-and-outbox]] |  |
| H4 | The bus | The bus | 10200 | [[events-and-outbox]] |  |
| H4 | Producers: what each door raises | Producers: what each door raises | 10283 | [[events-and-outbox]] |  |
| H4 | Consumers | Consumers | 10325 | [[events-and-outbox]] | [[webhooks]] |
| H4 | What subscribers are promised | What subscribers are promised | 10337 | [[webhook-payloads]] | [[events-and-outbox]] |
| H4 | One action, what a `*` hook receives | One action, what a `*` hook receives | 10364 | [[events-and-outbox]] | [[webhook-payloads]] |
| H3 | The event | The event | 10396 | [[events-and-outbox]] |  |
| H4 | 1. One event per ticket per committed transaction | 1. One event per ticket per committed transaction | 10398 | [[events-and-outbox]] |  |
| H4 | 2. One transaction | 2. One transaction | 10497 | [[transactions-and-atomic]] |  |
| H4 | 3. The outbox write is inside the change's transaction | 3. The outbox write is inside the change's transaction | 10538 | [[events-and-outbox]] | [[transactions-and-atomic]] |
| H4 | 4. A consumer is still a channel row (no shared log with positions) | 4. A consumer is still a channel row (no shared log with positions) | 10593 | [[events-and-outbox]] |  |
| H4 | 5. How each consumer matches | 5. How each consumer matches | 10606 | [[events-and-outbox]] | [[webhook-payloads]] |
| H4 | 6. Compatibility for existing webhook subscribers | 6. Compatibility for existing webhook subscribers | 10830 | [[webhooks]] |  |
| H4 | 7. Events that are not ticket changes | 7. Events that are not ticket changes | 10878 | [[events-and-outbox]] |  |
| H4 | 8. Out of scope (not built) | 8. Out of scope (not built) | 10888 | [[events-and-outbox]] |  |
| H4 | 9. Tests | 9. Tests | 10895 | [[events-and-outbox]] | [[testing-strategy]] |
| H4 | 10. Rulings | 10. Rulings | 10930 | [[events-and-outbox]] |  |
| H2 | Custom Fields | Custom Fields | 11011 | [[custom-fields]] |  |
| H3 | Field Definitions | Field Definitions | 11015 | [[custom-fields]] |  |
| H3 | Deactivating a field | Deactivating a field | 11060 | [[custom-fields]] |  |
| H3 | Options: retiring and deleting | Options: retiring and deleting | 11076 | [[custom-fields]] |  |
| H3 | Where a field appears | Where a field appears | 11106 | [[custom-fields]] |  |
| H3 | Required fields | Required fields | 11161 | [[custom-fields]] |  |
| H3 | Guests | Guests | 11198 | [[custom-fields]] | [[guest-access]] |
| H3 | Display order | Display order | 11251 | [[custom-fields]] |  |
| H3 | Audit | Custom Fields > Audit | 11269 | [[custom-fields]] | [[audit]] |
| H3 | Values | Values | 11286 | [[custom-fields]] | [[data-custom-fields]] |
| H2 | CTI-Linked Group Management | CTI-Linked Group Management | 11369 | [[cti-linked-groups]] |  |
| H2 | Canned Responses | Canned Responses | 11384 | [[canned-responses]] |  |
| H3 | Definitions | Definitions | 11388 | [[canned-responses]] |  |
| H3 | Storage | Storage | 11401 | [[canned-responses]] |  |
| H3 | Use in the reply composer | Use in the reply composer | 11405 | [[canned-responses]] |  |
| H3 | Permissions | Permissions | 11416 | [[canned-responses]] |  |
| H3 | Deferred | Deferred | 11420 | [[canned-responses]] |  |
| H2 | SLA Tracking (v1) | SLA Tracking (v1) | 11428 | [[sla-tracking]] |  |
| H3 | SLA Policies | SLA Policies | 11441 | [[sla-tracking]] | [[data-sla]] |
| H3 | Policy Matching | Policy Matching | 11471 | [[sla-tracking]] |  |
| H4 | Re-matching when priority changes | Re-matching when priority changes | 11481 | [[sla-tracking]] |  |
| H4 | Re-matching when the category changes | Re-matching when the category changes | 11622 | [[sla-tracking]] |  |
| H3 | Timer Mechanics (pause / resume) | Timer Mechanics (pause / resume) | 11647 | [[sla-tracking]] |  |
| H3 | Breach Evaluation | Breach Evaluation | 11688 | [[sla-tracking]] |  |
| H3 | Breach and at-risk notifications | Breach and at-risk notifications | 11736 | [[sla-tracking]] | [[notifications-and-email]] |
| H3 | SLA Indicators | SLA Indicators | 12021 | [[sla-tracking]] |  |

## Gaps

None. Every heading has a planned target in [[note-inventory]], so no heading is UNMAPPED.

Judgement calls a reviewer may want to change (each still maps to a planned note):

- `Tech Stack` (line 30) has no dedicated note. It maps to [[system-context]].
- `Other protections` (line 6394) and `Small items` (under API hardening) are catch-alls that cover several features. They map to [[threat-model]] and [[request-policy]] respectively.
- The container headings `Data Model`, `Submission, Attachments and Small Screens` and `API` map to their area maps of content ([[moc-data-model]], [[moc-features]], [[moc-api]]), because each has no body of its own.
- `Decisions taken without the owner` (under `Settings pages under System`) maps to [[settings]] and lists its decisions in [[adr-candidates]].

## Counts

- Headings in DESIGN.md (real markdown headings outside fenced code): **161**.
- Rows in the table above: **161**. Rows equal headings.
- Mapped to a planned note: **161**. UNMAPPED: **0**.
- Every wikilink target above is a note name in [[note-inventory]].

Per-target count (Primary = rows whose target is this note; Also = rows where it is the second note):

| Note | Primary | Also |
|---|---|---|
| [[adr-candidates]] | 0 | 1 |
| [[api-conventions]] | 1 | 0 |
| [[api-keys]] | 0 | 1 |
| [[appearance-dark-mode]] | 9 | 1 |
| [[attachment-reputation]] | 1 | 0 |
| [[attachment-scanning]] | 1 | 1 |
| [[attachment-upload-and-storage]] | 3 | 0 |
| [[audit]] | 1 | 3 |
| [[auth-methods-and-scopes]] | 2 | 0 |
| [[authn-overview]] | 1 | 0 |
| [[backend-integration-tests]] | 0 | 1 |
| [[branding-and-site-icon]] | 2 | 0 |
| [[canned-responses]] | 6 | 0 |
| [[capability-table]] | 1 | 1 |
| [[copy-recipients]] | 1 | 0 |
| [[credential-lifecycle]] | 1 | 1 |
| [[cti-classification]] | 1 | 0 |
| [[cti-linked-groups]] | 1 | 0 |
| [[custom-fields]] | 10 | 0 |
| [[dashboard]] | 1 | 0 |
| [[data-custom-fields]] | 0 | 1 |
| [[data-mcp-connections]] | 1 | 0 |
| [[data-sla]] | 0 | 1 |
| [[data-tickets]] | 0 | 2 |
| [[email-templates]] | 0 | 1 |
| [[events-and-outbox]] | 15 | 1 |
| [[follow-ups-and-linked-tickets]] | 1 | 0 |
| [[followers-and-activity]] | 2 | 0 |
| [[fresh-proof-reauth]] | 1 | 0 |
| [[frontend-unit-tests]] | 0 | 1 |
| [[groups-and-scope]] | 1 | 0 |
| [[guest-access]] | 1 | 1 |
| [[home]] | 1 | 0 |
| [[idp-lockout-guard]] | 1 | 0 |
| [[kpi-reports]] | 1 | 0 |
| [[local-auth-and-passwords]] | 2 | 0 |
| [[markdown-pipeline]] | 0 | 1 |
| [[mcp-connections]] | 15 | 2 |
| [[mcp-server]] | 2 | 0 |
| [[mfa-totp]] | 0 | 1 |
| [[moc-api]] | 1 | 0 |
| [[moc-data-model]] | 1 | 0 |
| [[moc-features]] | 1 | 0 |
| [[notifications-and-email]] | 1 | 1 |
| [[oauth-and-well-known]] | 4 | 2 |
| [[oauth-clients-and-service-users]] | 1 | 0 |
| [[oidc]] | 1 | 0 |
| [[parity-matrix]] | 0 | 1 |
| [[passkey-required-roles]] | 1 | 0 |
| [[passkeys]] | 1 | 0 |
| [[personas-and-roles]] | 1 | 0 |
| [[pkg-atrest]] | 0 | 1 |
| [[plugins-stub]] | 5 | 0 |
| [[post-upgrade-wizard]] | 1 | 0 |
| [[product-and-scope]] | 2 | 0 |
| [[rate-limits]] | 2 | 1 |
| [[request-policy]] | 3 | 4 |
| [[requester-view-and-visibility]] | 1 | 0 |
| [[route-map]] | 1 | 0 |
| [[saml]] | 1 | 0 |
| [[secrets-and-crypto]] | 1 | 0 |
| [[self-service-signup]] | 1 | 1 |
| [[sessions-and-jwt]] | 1 | 0 |
| [[settings]] | 7 | 1 |
| [[settings-keys]] | 1 | 0 |
| [[settings-shell-and-drafts]] | 3 | 1 |
| [[setup-and-first-run]] | 1 | 0 |
| [[sla-tracking]] | 9 | 0 |
| [[small-screens]] | 2 | 0 |
| [[system-context]] | 1 | 0 |
| [[tags]] | 1 | 0 |
| [[testing-strategy]] | 0 | 1 |
| [[text-formatting]] | 1 | 0 |
| [[theme-and-no-flash]] | 1 | 1 |
| [[threat-model]] | 1 | 1 |
| [[ticket-lifecycle]] | 2 | 0 |
| [[ticket-list-views-and-filters]] | 1 | 0 |
| [[ticket-model-and-statuses]] | 1 | 0 |
| [[ticket-search]] | 1 | 0 |
| [[ticket-submission-by-role]] | 1 | 0 |
| [[transactions-and-atomic]] | 1 | 1 |
| [[ui-components]] | 0 | 2 |
| [[update-check]] | 1 | 0 |
| [[upgrade-and-rollback]] | 1 | 0 |
| [[users-and-user-management]] | 1 | 1 |
| [[viewer-layer]] | 1 | 2 |
| [[webhook-payloads]] | 1 | 2 |
| [[webhooks]] | 2 | 1 |
