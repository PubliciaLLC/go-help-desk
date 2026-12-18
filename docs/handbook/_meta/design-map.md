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
| H3 | User Management (Admin) | User Management (Admin) | 457 | [[users-and-user-management]] | [[email-case]] |
| H3 | Ticket Lifecycle | Ticket Lifecycle | 473 | [[ticket-lifecycle]] |  |
| H4 | Closed is terminal and read-only | Closed is terminal and read-only | 524 | [[ticket-lifecycle]] |  |
| H3 | What a requester sees of a ticket | What a requester sees of a ticket | 823 | [[requester-view-and-visibility]] |  |
| H3 | Ticket Followers | Ticket Followers | 845 | [[followers-and-activity]] |  |
| H3 | Ticket CC recipients | Ticket CC recipients | 859 | [[copy-recipients]] | [[data-tickets]], [[copy-reach]] |
| H3 | Ticket Activity Feed | Ticket Activity Feed | 1447 | [[followers-and-activity]] | [[audit]] |
| H3 | Admin-Wide Audit View | Admin-Wide Audit View | 1459 | [[audit]] |  |
| H3 | Tags | Tags | 1486 | [[tags]] |  |
| H3 | Ticket Search | Ticket Search | 1498 | [[ticket-search]] |  |
| H3 | Ticket list views | Ticket list views | 1570 | [[ticket-list-views-and-filters]] |  |
| H3 | Dashboard | Dashboard | 1743 | [[dashboard]] |  |
| H3 | KPI reports | KPI reports | 1975 | [[kpi-reports]] |  |
| H3 | Linked Tickets | Linked Tickets | 2274 | [[follow-ups-and-linked-tickets]] |  |
| H3 | OAuth Clients and Service Users | OAuth Clients and Service Users | 2352 | [[oauth-clients-and-service-users]] |  |
| H3 | Groups & Scope | Groups & Scope | 2409 | [[groups-and-scope]] |  |
| H3 | Branding | Branding | 2435 | [[branding-and-site-icon]] |  |
| H4 | Icon and home screen (#708) | Icon and home screen (#708) | 2444 | [[branding-and-site-icon]] |  |
| H3 | Appearance (dark mode) (#709, 1.3.0) | Appearance (dark mode) (#709, 1.3.0) | 2608 | [[appearance-dark-mode]] |  |
| H4 | The choice and where it is stored | The choice and where it is stored | 2617 | [[appearance-dark-mode]] |  |
| H4 | Which theme a page uses (precedence) | Which theme a page uses (precedence) | 2647 | [[appearance-dark-mode]] | [[theme-and-no-flash]] |
| H4 | No flash of the wrong theme | No flash of the wrong theme | 2691 | [[theme-and-no-flash]] |  |
| H4 | The switch | The switch | 2721 | [[appearance-dark-mode]] | [[ui-components]] |
| H4 | Colours: tokens, not palette classes | Colours: tokens, not palette classes | 2747 | [[appearance-dark-mode]] | [[ui-components]] |
| H4 | Charts and exports | Charts and exports | 2822 | [[appearance-dark-mode]] |  |
| H4 | Editor and rendered Markdown | Editor and rendered Markdown | 2839 | [[appearance-dark-mode]] | [[markdown-pipeline]] |
| H4 | Website screenshots | Website screenshots | 2847 | [[appearance-dark-mode]] |  |
| H4 | Not in scope | Not in scope | 2857 | [[appearance-dark-mode]] |  |
| H3 | Update check (opt-in, #170) | Update check (opt-in, #170) | 2865 | [[update-check]] |  |
| H3 | Post-upgrade wizard (1.3.0) | Post-upgrade wizard (1.3.0) | 2876 | [[post-upgrade-wizard]] |  |
| H3 | Settings pages under System (#674) | Settings pages under System (#674) | 2887 | [[settings]] | [[settings-shell-and-drafts]] |
| H4 | The pages | The pages | 2932 | [[settings]] |  |
| H4 | Addresses and redirects | Addresses and redirects | 3003 | [[settings]] |  |
| H4 | Who sees what | Who sees what | 3028 | [[settings]] |  |
| H4 | Sidebar | Sidebar | 3039 | [[settings-shell-and-drafts]] |  |
| H4 | The page shell and tabs | The page shell and tabs | 3085 | [[settings-shell-and-drafts]] |  |
| H4 | State: one draft per page | State: one draft per page | 3150 | [[settings-shell-and-drafts]] |  |
| H4 | Copy that names a place | Copy that names a place | 3360 | [[settings]] |  |
| H4 | Phone layout | Phone layout | 3408 | [[small-screens]] | [[settings]] |
| H4 | Docs, screenshots and tests | Docs, screenshots and tests | 3425 | [[settings]] | [[frontend-unit-tests]] |
| H4 | Decisions taken without the owner | Decisions taken without the owner | 3579 | [[settings]] |  |
| H3 | Admin hubs (#594) | Admin hubs (#594) | 3666 | [[admin-hubs]] | [[fe-components]], [[small-screens]] |
| H4 | Addresses | Addresses | 3683 | [[admin-hubs]] | [[fe-components]] |
| H4 | Who sees the hubs | Who sees the hubs | 3692 | [[admin-hubs]] | [[fe-components]] |
| H4 | Hub links in the sidebar | Hub links in the sidebar | 3699 | [[admin-hubs]] | [[fe-components]] |
| H4 | The tab bar | The tab bar | 3712 | [[admin-hubs]] | [[fe-components]], [[accessibility]] |
| H4 | Hub phone layout | Hub phone layout | 3729 | [[small-screens]] | [[admin-hubs]] |
| H4 | Hub docs, screenshots and tests | Hub docs, screenshots and tests | 3736 | [[frontend-unit-tests]] | [[end-to-end-and-csp-tests]] |
| H4 | Decisions | Decisions | 3747 | [[admin-hubs]] | [[fe-components]] |
| H2 | Authentication | Authentication | 3667 | [[authn-overview]] |  |
| H3 | Local Auth (Default) | Local Auth (Default) | 3669 | [[local-auth-and-passwords]] |  |
| H3 | Forgot password (#451) | Forgot password (#451) | 3678 | [[local-auth-and-passwords]] |  |
| H3 | Rate limits (#621) | Rate limits (#621) | 3691 | [[rate-limits]] | [[copy-reach]], [[pkg-attempt]] |
| H3 | Passkeys (WebAuthn) | Passkeys (WebAuthn) | 3730 | [[passkeys]] | [[sso-mfa-profiles]] |
| H3 | Restricted sessions and own factor changes | Restricted sessions and own factor changes | 4216 | [[sessions-and-jwt]] | [[mfa-totp]] |
| H3 | Passkey required for roles (#616 part c) | Passkey required for roles (#616 part c) | 4549 | [[passkey-required-roles]] | [[sso-mfa-profiles]] |
| H3 | SAML (Optional, Off by Default) | SAML (Optional, Off by Default) | 4673 | [[saml]] | [[sso-shared-signin]], [[saml-admin-relink]], [[sso-mfa-profiles]], [[idp-outbound-fetch]], [[login-error-codes]] |
| H3 | OIDC (Optional, Off by Default) | OIDC (Optional, Off by Default) | 4783 | [[oidc]] | [[sso-shared-signin]], [[sso-mfa-profiles]], [[allowed-email-domains]], [[idp-outbound-fetch]], [[login-error-codes]] |
| H3 | Who may be linked to a single sign-on identity | Who may be linked to a single sign-on identity | 4986 | [[sso-shared-signin]] | [[allowed-email-domains]], [[email-case]] |
| H3 | Self-Service Signup (Optional, Off by Default) | Self-Service Signup (Optional, Off by Default) | 4799 | [[self-service-signup]] | [[allowed-email-domains]] |
| H3 | Identity provider lockout guard (#300) | Identity provider lockout guard (#300) | 4809 | [[idp-lockout-guard]] | [[allowed-email-domains]] |
| H2 | Submission, Attachments and Small Screens | Submission, Attachments and Small Screens | 4904 | [[moc-features]] |  |
| H3 | Guest Submission (Optional, Off by Default) | Guest Submission (Optional, Off by Default) | 4906 | [[guest-access]] |  |
| H3 | Small screens | Small screens | 5096 | [[small-screens]] |  |
| H3 | Ticket text formatting | Ticket text formatting | 5224 | [[text-formatting]] |  |
| H3 | Ticket Submission by Role | Ticket Submission by Role | 5391 | [[ticket-submission-by-role]] |  |
| H3 | Per-file size limit (#673) | Per-file size limit (#673) | 5606 | [[attachment-upload-and-storage]] |  |
| H3 | Attachment scanning | Attachment scanning | 6057 | [[attachment-scanning]] |  |
| H3 | What an upload actually is | What an upload actually is | 6212 | [[attachment-upload-and-storage]] | [[attachment-scanning]] |
| H3 | The three tiers an upload is stored in | The three tiers an upload is stored in | 6309 | [[attachment-upload-and-storage]] |  |
| H3 | Reputation lookup | Reputation lookup | 6545 | [[attachment-reputation]] |  |
| H2 | API | API | 6820 | [[moc-api]] |  |
| H3 | REST API | REST API | 6822 | [[api-conventions]] |  |
| H3 | MCP Interface | MCP Interface | 6848 | [[mcp-server]] |  |
| H3 | Authentication Methods | Authentication Methods | 6912 | [[auth-methods-and-scopes]] |  |
| H4 | Secrets at rest (1.3.0) | Secrets at rest (1.3.0) | 6969 | [[secrets-and-crypto]] | [[pkg-atrest]] |
| H3 | Credential Scopes | Credential Scopes | 7076 | [[auth-methods-and-scopes]] | [[api-keys]] |
| H3 | Other protections | Other protections | 7499 | [[threat-model]] | [[rate-limits]], [[webhook-message-layouts]], [[idp-outbound-fetch]] |
| H3 | API hardening (1.3.0): request policy and credential lifecycle | API hardening (1.3.0): request policy and credential lifecycle | 7588 | [[request-policy]] | [[credential-lifecycle]] |
| H4 | One request policy | One request policy | 7599 | [[request-policy]] |  |
| H4 | Idempotency-Key (1.3.0) | Idempotency-Key (1.3.0) | 8032 | [[idempotency-key]] | [[errors-and-envelope]] |
| H4 | Fresh proof for actions that make credentials (C-02) | Fresh proof for actions that make credentials (C-02) | 7805 | [[fresh-proof-reauth]] |  |
| H4 | A credential's life follows its owner's (C-03, F5) | A credential's life follows its owner's (C-03, F5) | 7974 | [[credential-lifecycle]] |  |
| H4 | Settings: one table (C-04, DE-9, C-20) | Settings: one table (C-04, DE-9, C-20) | 8102 | [[settings-keys]] | [[request-policy]] |
| H4 | Routes: one table of who may call what | Routes: one table of who may call what | 8219 | [[route-map]] | [[request-policy]] |
| H4 | Webhooks (C-08, DE-7, C-15) | Webhooks (C-08, DE-7, C-15) | 8301 | [[webhooks]] | [[request-policy]] |
| H4 | OAuth token endpoint (C-09) | OAuth token endpoint (C-09) | 8369 | [[oauth-and-well-known]] |  |
| H4 | Rate limits and client addresses (C-05) | Rate limits and client addresses (C-05) | 8421 | [[rate-limits]] | [[request-policy]] |
| H4 | First-run setup and signup links (C-16, C-17) | First-run setup and signup links (C-16, C-17) | 8471 | [[setup-and-first-run]] | [[self-service-signup]] |
| H4 | Small items | Small items | 8504 | [[request-policy]] | [[idp-outbound-fetch]] |
| H4 | What an existing install or script sees | What an existing install or script sees | 8515 | [[upgrade-and-rollback]] |  |
| H3 | MCP connections: OAuth authorization code with PKCE (1.3.0) | MCP connections: OAuth authorization code with PKCE (1.3.0) | 8543 | [[mcp-connections]] |  |
| H4 | Why this shape | Why this shape | 8573 | [[mcp-connections]] |  |
| H4 | What is supported, and what is not | What is supported, and what is not | 8601 | [[mcp-connections]] |  |
| H4 | Endpoints | Endpoints | 8617 | [[oauth-and-well-known]] | [[mcp-connections]] |
| H4 | Metadata | Metadata | 8727 | [[oauth-and-well-known]] |  |
| H4 | Registration (`POST /oauth/register`) | Registration (`POST /oauth/register`) | 8801 | [[oauth-and-well-known]] | [[mcp-connections]] |
| H4 | Redirect URIs | Redirect URIs | 8909 | [[mcp-connections]] |  |
| H4 | The authorization request (`GET /oauth/authorize`) | The authorization request (`GET /oauth/authorize`) | 8961 | [[mcp-connections]] |  |
| H4 | The consent page (`/connect`) | The consent page (`/connect`) | 9052 | [[mcp-connections]] |  |
| H4 | Tokens (`POST /oauth/token`) | Tokens (`POST /oauth/token`) | 9231 | [[mcp-connections]] | [[oauth-and-well-known]] |
| H4 | A request with a connection token becomes a viewer | A request with a connection token becomes a viewer | 9382 | [[mcp-connections]] | [[viewer-layer]] |
| H4 | Connections die with the owner's authority, and with recovery | Connections die with the owner's authority, and with recovery | 9514 | [[mcp-connections]] |  |
| H4 | The person's controls and the administrator's | The person's controls and the administrator's | 9705 | [[mcp-connections]] |  |
| H4 | Audit | MCP connections: OAuth authorization code with PKCE (1.3.0) > Audit | 9799 | [[mcp-connections]] | [[audit]] |
| H4 | Data and cleanup | Data and cleanup | 9834 | [[data-mcp-connections]] |  |
| H4 | Threats and what answers each | Threats and what answers each | 9866 | [[mcp-connections]] | [[threat-model]] |
| H4 | Trying it (administrators) | Trying it (administrators) | 9893 | [[mcp-connections]] |  |
| H4 | Documentation | Documentation | 9913 | [[mcp-connections]] | [[oauth-and-well-known]] |
| H4 | Tests that define done | Tests that define done | 9927 | [[mcp-connections]] | [[backend-integration-tests]] |
| H3 | One rule per question: the viewer layer (1.3.0) | One rule per question: the viewer layer (1.3.0) | 10026 | [[viewer-layer]] | [[capability-table]] |
| H3 | MCP hardening (1.3.0) | MCP hardening (1.3.0) | 10338 | [[mcp-server]] | [[viewer-layer]] |
| H3 | The capability table and the parity matrix (1.3.0) | The capability table and the parity matrix (1.3.0) | 10522 | [[capability-table]] | [[parity-matrix]] |
| H2 | Plugin Infrastructure (v2) | Plugin Infrastructure (v2) | 10730 | [[plugins-stub]] |  |
| H3 | Capabilities (v2) | Capabilities (v2) | 10745 | [[plugins-stub]] |  |
| H3 | Theming | Theming | 10751 | [[plugins-stub]] | [[appearance-dark-mode]] |
| H3 | Trust Model | Trust Model | 10757 | [[plugins-stub]] |  |
| H3 | Distribution | Distribution | 10762 | [[plugins-stub]] |  |
| H2 | Notifications (v1) | Notifications (v1) | 10771 | [[notifications-and-email]] | [[email-templates]], [[webhook-message-layouts]] |
| H2 | Ticket Events: One Change, One Event | Ticket Events: One Change, One Event | 11454 | [[events-and-outbox]] |  |
| H3 | How it works | How it works | 11469 | [[events-and-outbox]] |  |
| H4 | The bus | The bus | 11471 | [[events-and-outbox]] |  |
| H4 | Producers: what each door raises | Producers: what each door raises | 11555 | [[events-and-outbox]] |  |
| H4 | Consumers | Consumers | 11597 | [[events-and-outbox]] | [[webhooks]] |
| H4 | What subscribers are promised | What subscribers are promised | 11609 | [[webhook-payloads]] | [[events-and-outbox]] |
| H4 | One action, what a `*` hook receives | One action, what a `*` hook receives | 11636 | [[events-and-outbox]] | [[webhook-payloads]] |
| H3 | The event | The event | 11668 | [[events-and-outbox]] |  |
| H4 | 1. One event per ticket per committed transaction | 1. One event per ticket per committed transaction | 11670 | [[events-and-outbox]] |  |
| H4 | 2. One transaction | 2. One transaction | 11769 | [[transactions-and-atomic]] |  |
| H4 | 3. The outbox write is inside the change's transaction | 3. The outbox write is inside the change's transaction | 11810 | [[events-and-outbox]] | [[transactions-and-atomic]] |
| H4 | 4. A consumer is still a channel row (no shared log with positions) | 4. A consumer is still a channel row (no shared log with positions) | 11865 | [[events-and-outbox]] |  |
| H4 | 5. How each consumer matches | 5. How each consumer matches | 11878 | [[events-and-outbox]] | [[webhook-payloads]] |
| H4 | 6. Compatibility for existing webhook subscribers | 6. Compatibility for existing webhook subscribers | 12102 | [[webhooks]] |  |
| H4 | 7. Events that are not ticket changes | 7. Events that are not ticket changes | 12150 | [[events-and-outbox]] |  |
| H4 | 8. Out of scope (not built) | 8. Out of scope (not built) | 12160 | [[events-and-outbox]] |  |
| H4 | 9. Tests | 9. Tests | 12167 | [[events-and-outbox]] | [[testing-strategy]] |
| H4 | 10. Rulings | 10. Rulings | 12202 | [[events-and-outbox]] |  |
| H2 | Custom Fields | Custom Fields | 12283 | [[custom-fields]] |  |
| H3 | Field Definitions | Field Definitions | 12287 | [[custom-fields]] |  |
| H3 | Deactivating a field | Deactivating a field | 12332 | [[custom-fields]] |  |
| H3 | Options: retiring and deleting | Options: retiring and deleting | 12348 | [[custom-fields]] |  |
| H3 | Where a field appears | Where a field appears | 12378 | [[custom-fields]] | [[custom-field-rules]] |
| H3 | Required fields | Required fields | 12433 | [[custom-fields]] |  |
| H3 | Guests | Guests | 12470 | [[custom-fields]] | [[guest-access]] |
| H3 | Who sees a field | Who sees a field | 12929 | [[custom-field-rules]] | [[custom-fields]] |
| H3 | Display order | Display order | 12523 | [[custom-fields]] |  |
| H3 | Audit | Custom Fields > Audit | 12541 | [[custom-fields]] | [[audit]], [[custom-field-rules]] |
| H3 | Values | Values | 12558 | [[custom-fields]] | [[data-custom-fields]] |
| H2 | CTI-Linked Group Management | CTI-Linked Group Management | 12644 | [[cti-linked-groups]] |  |
| H2 | Canned Responses | Canned Responses | 12659 | [[canned-responses]] |  |
| H3 | Definitions | Definitions | 12663 | [[canned-responses]] |  |
| H3 | Storage | Storage | 12676 | [[canned-responses]] |  |
| H3 | Use in the reply composer | Use in the reply composer | 12680 | [[canned-responses]] |  |
| H3 | Permissions | Permissions | 12691 | [[canned-responses]] |  |
| H3 | Deferred | Deferred | 12695 | [[canned-responses]] |  |
| H2 | SLA Tracking (v1) | SLA Tracking (v1) | 12703 | [[sla-tracking]] |  |
| H3 | SLA Policies | SLA Policies | 12716 | [[sla-tracking]] | [[data-sla]] |
| H3 | Policy Matching | Policy Matching | 12746 | [[sla-tracking]] |  |
| H4 | Re-matching when priority changes | Re-matching when priority changes | 12756 | [[sla-tracking]] |  |
| H4 | Re-matching when the category changes | Re-matching when the category changes | 12897 | [[sla-tracking]] |  |
| H3 | Timer Mechanics (pause / resume) | Timer Mechanics (pause / resume) | 12922 | [[sla-tracking]] |  |
| H3 | Breach Evaluation | Breach Evaluation | 12963 | [[sla-tracking]] |  |
| H3 | Breach and at-risk notifications | Breach and at-risk notifications | 13011 | [[sla-tracking]] | [[notifications-and-email]] |
| H3 | SLA Indicators | SLA Indicators | 13296 | [[sla-tracking]] |  |

## Gaps

None. Every heading has a planned target in [[note-inventory]], so no heading is UNMAPPED.

Judgement calls a reviewer may want to change (each still maps to a planned note):

- `Tech Stack` (line 30) has no dedicated note. It maps to [[system-context]].
- `Other protections` (line 7499) and `Small items` (under API hardening) are catch-alls that cover several features. They map to [[threat-model]] and [[request-policy]] respectively.
- The container headings `Data Model`, `Submission, Attachments and Small Screens` and `API` map to their area maps of content ([[moc-data-model]], [[moc-features]], [[moc-api]]), because each has no body of its own.
- `Decisions taken without the owner` (under `Settings pages under System`) maps to [[settings]]. No note records each decision it lists yet (the candidate list that named them was removed from the repository).

## Counts

- Headings in DESIGN.md (real markdown headings outside fenced code): **172**.
- Rows in the table above: **172**. Rows equal headings.
- Mapped to a planned note: **172**. UNMAPPED: **0**.
- Every wikilink target above is a note name in [[note-inventory]].

Per-target count (Primary = rows whose target is this note; Also = rows where it is the second note):

| Note | Primary | Also |
|---|---|---|
| [[api-conventions]] | 1 | 0 |
| [[accessibility]] | 0 | 1 |
| [[admin-hubs]] | 6 | 1 |
| [[allowed-email-domains]] | 0 | 4 |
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
| [[copy-reach]] | 0 | 2 |
| [[copy-recipients]] | 1 | 0 |
| [[credential-lifecycle]] | 1 | 1 |
| [[cti-classification]] | 1 | 0 |
| [[cti-linked-groups]] | 1 | 0 |
| [[custom-field-rules]] | 1 | 2 |
| [[custom-fields]] | 10 | 1 |
| [[dashboard]] | 1 | 0 |
| [[data-custom-fields]] | 0 | 1 |
| [[data-mcp-connections]] | 1 | 0 |
| [[data-sla]] | 0 | 1 |
| [[data-tickets]] | 0 | 2 |
| [[email-case]] | 0 | 2 |
| [[email-templates]] | 0 | 1 |
| [[errors-and-envelope]] | 0 | 1 |
| [[events-and-outbox]] | 15 | 1 |
| [[follow-ups-and-linked-tickets]] | 1 | 0 |
| [[followers-and-activity]] | 2 | 0 |
| [[fresh-proof-reauth]] | 1 | 0 |
| [[end-to-end-and-csp-tests]] | 0 | 1 |
| [[fe-components]] | 0 | 6 |
| [[frontend-unit-tests]] | 1 | 1 |
| [[groups-and-scope]] | 1 | 0 |
| [[guest-access]] | 1 | 1 |
| [[home]] | 1 | 0 |
| [[idempotency-key]] | 1 | 0 |
| [[idp-lockout-guard]] | 1 | 0 |
| [[idp-outbound-fetch]] | 0 | 4 |
| [[kpi-reports]] | 1 | 0 |
| [[local-auth-and-passwords]] | 2 | 0 |
| [[login-error-codes]] | 0 | 2 |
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
| [[pkg-attempt]] | 0 | 1 |
| [[plugins-stub]] | 5 | 0 |
| [[post-upgrade-wizard]] | 1 | 0 |
| [[product-and-scope]] | 2 | 0 |
| [[rate-limits]] | 2 | 1 |
| [[request-policy]] | 3 | 4 |
| [[requester-view-and-visibility]] | 1 | 0 |
| [[route-map]] | 1 | 0 |
| [[saml]] | 1 | 0 |
| [[saml-admin-relink]] | 0 | 1 |
| [[secrets-and-crypto]] | 1 | 0 |
| [[self-service-signup]] | 1 | 1 |
| [[sessions-and-jwt]] | 1 | 0 |
| [[settings]] | 7 | 1 |
| [[settings-keys]] | 1 | 0 |
| [[settings-shell-and-drafts]] | 3 | 1 |
| [[setup-and-first-run]] | 1 | 0 |
| [[sla-tracking]] | 9 | 0 |
| [[small-screens]] | 3 | 1 |
| [[sso-mfa-profiles]] | 0 | 4 |
| [[sso-shared-signin]] | 1 | 2 |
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
| [[webhook-message-layouts]] | 0 | 2 |
| [[webhook-payloads]] | 1 | 2 |
| [[webhooks]] | 2 | 1 |
