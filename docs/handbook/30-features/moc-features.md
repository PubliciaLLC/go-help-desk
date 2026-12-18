---
title: Features
type: moc
area: features
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
aliases: []
---
# Features

One chapter per feature. Each chapter maps the DESIGN.md rules to the code, the data, the routes and the tests, and ends with a rebuild checklist.

Every note below is listed in [[note-inventory]], which gives each note's status.

## Notes

### Tickets

- [[cti-classification]]: Category/type/item tree, archive and restore, who sees which level.
- [[ticket-model-and-statuses]]: Ticket fields, the statuses table, active and inactive, source channel.
- [[ticket-lifecycle]]: Transitions, resolve, close, reopen, auto-close.
- [[follow-ups-and-linked-tickets]]: Linked tickets and follow-ups from Closed tickets.
- [[requester-view-and-visibility]]: What a requester sees of a ticket; ticket access.
- [[ticket-submission-by-role]]: Create rules by persona; filing for a requester.
- [[copy-recipients]]: Copy recipients (CCs) on a ticket: who may add and remove them, what a copy sees, mail and notice, copy links, conversion on proof.
- [[copy-reach]]: Copy reach: `viewer.CopyReach` (None, AccountTickets, All) derived from the copy switch and the guest position, every door that reads it, what a copy sees at each reach, the `cc_off_position` parity profile and the requester's `requester-reply` hourly budget (#558).
- [[idempotency-key]]: Idempotency-Key on ticket create and reply (REST header, MCP argument, web form): scopes, 1 to 128 visible ASCII, replay with `Idempotent-Replayed`, 422 `idempotency_key_reused`, 400 `invalid_idempotency_key`, one-transaction claim, 24 hour life and hourly sweep, `outcome_unknown` caveat.
- [[text-formatting]]: Markdown against plain text; size limits.
- [[followers-and-activity]]: Followers and the ticket activity feed.
- [[tags]]: Tags.
- [[ticket-list-views-and-filters]]: List views, filters, sort, counts.
- [[ticket-search]]: Full-text search including replies.

### Catalogue

- [[cti-linked-groups]]: Group routing by CTI node.
- [[groups-and-scope]]: Groups, members, scopes; which tickets staff see.

### Fields

- [[custom-fields]]: Definitions, assignments, values, required, guest-visible, retired options, order, audit.
- [[custom-field-rules]]: Custom field rules (#603): Staff only (hidden from requesters, copies and guests), Locked once resolved (administrators only after the first resolve), Required to resolve (the resolve gate), migrations 000083 to 000085.

### Sla

- [[sla-tracking]]: Policies, matching, re-match, pause and resume, breach, alerts, indicators.

### Messaging

- [[notifications-and-email]]: Who is emailed when; SMTP; staff email preferences; outbox delivery.
- [[email-templates]]: Template overrides, HTML, preview.
- [[webhooks]]: Configs, formats, filters, signature V2, deliveries, retries, redelivery.
- [[webhook-message-layouts]]: How a Slack, Teams or Discord webhook chooses, per event, which lines its message carries and in what order: the six-field catalogue, the offered matrix, defaults as data, per-format rendering, validation, the message-fields route, the editor and the golden files.
- [[canned-responses]]: Definitions, storage, composer use, permissions.

### Attachments

- [[attachment-upload-and-storage]]: What an upload is, the three tiers, per-file size, guest uploads.
- [[attachment-download-only]]: Blob type, Content-Disposition, Sec-Fetch-Dest refusal, Vary.
- [[attachment-scanning]]: ClamAV, scan policy, offline banner, quarantine.
- [[attachment-reputation]]: Hash lookup providers, budget, worst-of verdict.

### Identity

- [[local-auth-and-passwords]]: Local sign-in, forgot and reset, rehash, must-change, unlock.
- [[sessions-and-jwt]]: Sessions table, cookies, JWT, revocation.
- [[mfa-totp]]: TOTP enrolment and verification, failed attempts, reset-factors.
- [[passkeys]]: WebAuthn registration and sign-in, counter rule, admin removal, rpID rules.
- [[passkey-required-roles]]: Passkey required for roles.
- [[saml]]: SAML service provider, assertions, spent handovers, reloads.
- [[saml-admin-relink]]: A new SAML NameID for an administrator with a password is parked until the person signs in locally and confirms it with POST /auth/saml/relink; SAML-only administrators keep the trust.
- [[sso-shared-signin]]: The one account-link and recreate rule both SAML and OIDC use, the shared refusal codes and re-authentication check, the one IdP fetch client, the OIDC live flag, sweep and computed redirect URL, and the administrator action that clears an SSO binding.
- [[sso-mfa-profiles]]: The saml_mfa_profile and oidc_mfa_profile settings, how authentication-context, amr and acr claims and Entra's namespaced passkey values are read, and what a recognised factor does and does not buy.
- [[oidc]]: OIDC sign-in, subject binding.
- [[self-service-signup]]: Pending registrations, email verification.
- [[idp-lockout-guard]]: Identity provider lockout guard.
- [[allowed-email-domains]]: The allowed-email-domain list asked of every SAML and OIDC sign-in, the per-administrator exemption users.domain_exempt (migration 000089), its route, the save guard and the screens.
- [[users-and-user-management]]: Roles, admin user operations, disable, delete side effects.

### Machine

- [[api-keys]]: Personal and staff API keys, owner cleanup, cap.
- [[oauth-clients-and-service-users]]: Client credentials, service users, rotation, last used.
- [[mcp-server]]: Transports, tools, untrusted text, origin, body cap.
- [[mcp-connections]]: OAuth authorisation server with PKCE, registration, consent, tokens, revocation, admin controls.

### Authz

- [[viewer-layer]]: One rule per question: the viewer layer.
- [[capability-table]]: Rows, cells, gates, exceptions, twins, departures.
- [[parity-matrix]]: What the parity tests assert; how to add a route or tool.

### Platform

- [[plugins-stub]]: What exists in v1 and does nothing.
- [[rate-limits]]: Auth, actor and OAuth limits, throttle delay, client address.
- [[audit]]: Entries, provenance, admin view, search, masking, retention sweep.
- [[settings]]: The settings model and the pages under System.
- [[setup-and-first-run]]: Setup status, SETUP_TOKEN, the first admin.
- [[post-upgrade-wizard]]: The 1.3.0 post-upgrade wizard.
- [[update-check]]: The opt-in weekly update check.
- [[branding-and-site-icon]]: Logo, site icon, home screen icon.
- [[appearance-dark-mode]]: Theme choice, precedence, tokens.

### Insight

- [[dashboard]]: Queue, needs attention, trend, health card.
- [[kpi-reports]]: KPI definitions and formulas.

### Guest

- [[guest-access]]: Guest submission, track page, tokens, follow-up, uploads, custom fields.

## Related DESIGN.md sections

Plain-text references; DESIGN.md is outside this vault. [[design-map]] maps every heading to a note.

- DESIGN.md, section "Data Model"
- DESIGN.md, section "Authentication"
- DESIGN.md, section "Submission, Attachments and Small Screens"
- DESIGN.md, section "Notifications (v1)"
- DESIGN.md, section "Custom Fields"
- DESIGN.md, section "CTI-Linked Group Management"
- DESIGN.md, section "Canned Responses"
- DESIGN.md, section "SLA Tracking (v1)"
- DESIGN.md, section "Plugin Infrastructure (v2)"
