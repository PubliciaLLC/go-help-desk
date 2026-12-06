---
title: Note inventory
type: meta
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
aliases: [inventory]
---
# Note inventory

Every note in the handbook, written or planned. The checker reads the table below: a
wikilink to a note whose status here is `planned` may be unresolved; any other unresolved
wikilink is an error. A work package that writes a note updates its row (status) in the same
change. A new note gets a row here and a line in exactly one map of content.

Columns: **note** (file name without `.md`, unique in the vault); **folder** (under
`docs/handbook/`, empty for the root); **moc** (the one map of content that lists it; maps
of content are listed by [[home]]); **wp** (work package that writes it; `A1; B4` means A1
created the stub and B4 completes it); **model** (who writes it); **type** (frontmatter
`type` it will carry); **status** (its frontmatter status; `planned` if not yet written).

Decision records beyond ADR-0004 (work packages K1-K3) get rows when A5's triage names them.
Review records in `_meta/reviews/` are not listed here.

| note | folder | moc | wp | model | type | status |
|---|---|---|---|---|---|---|
| home |  | (root) | A1 | Opus | home | draft |
| conventions | _meta | moc-meta | A1 | Opus | meta | draft |
| note-inventory | _meta | moc-meta | A1 | Opus | meta | draft |
| template-chapter | _meta | moc-meta | A1 | Opus | template | draft |
| template-package | _meta | moc-meta | A1 | Opus | template | draft |
| template-table-group | _meta | moc-meta | A1 | Opus | template | draft |
| template-adr | _meta | moc-meta | A1 | Opus | template | draft |
| source-map | _meta | moc-meta | A2 | Haiku | meta | draft |
| design-map | _meta | moc-meta | A3 | Haiku | meta | draft |
| adr-candidates | _meta | moc-meta | A5 | Haiku | meta | draft |
| adr-triage | _meta | moc-meta | A5 | Opus | meta | draft |
| status-board | _meta | moc-meta | L3 | Haiku | meta | draft |
| moc-meta | _meta | home | A1 | Opus | moc | draft |
| moc-overview | 00-overview | home | A1 | Opus | moc | draft |
| moc-architecture | 10-architecture | home | A1 | Opus | moc | draft |
| moc-data-model | 20-data-model | home | A1; B4 | Opus; Haiku | moc | draft |
| moc-features | 30-features | home | A1 | Opus | moc | draft |
| moc-security | 40-security | home | A1 | Opus | moc | draft |
| moc-api | 50-api | home | A1 | Opus | moc | draft |
| moc-frontend | 60-frontend | home | A1 | Opus | moc | draft |
| moc-operations | 70-operations | home | A1 | Opus | moc | draft |
| moc-testing | 80-testing | home | A1 | Opus | moc | draft |
| moc-code-map | 90-code-map | home | A1 | Opus | moc | draft |
| moc-decisions | 95-decisions | home | A1; A5 | Opus; Haiku | moc | draft |
| moc-rebuild | 99-rebuild | home | A1; L1 | Opus | moc | draft |
| glossary |  | moc-overview | A4 | Haiku | glossary | draft |
| product-and-scope | 00-overview | moc-overview | B3 | Opus | note | draft |
| personas-and-roles | 00-overview | moc-overview | B3 | Opus | note | draft |
| system-context | 10-architecture | moc-architecture | B1 | Opus | note | draft |
| runtime-and-processes | 10-architecture | moc-architecture | B1 | Opus | note | draft |
| request-lifecycle | 10-architecture | moc-architecture | B1 | Opus | note | draft |
| layering-and-dependencies | 10-architecture | moc-architecture | B1 | Opus | note | draft |
| transactions-and-atomic | 10-architecture | moc-architecture | B2 | Opus | note | draft |
| events-and-outbox | 10-architecture | moc-architecture | B2 | Opus | note | draft |
| errors-and-envelope | 10-architecture | moc-architecture | B2 | Opus | note | draft |
| configuration-loading | 10-architecture | moc-architecture | B2 | Opus | note | draft |
| background-jobs | 10-architecture | moc-architecture | B2 | Opus | note | draft |
| erd-overview | 20-data-model | moc-data-model | B4 | Opus | note | draft |
| schema-conventions | 20-data-model | moc-data-model | B4 | Opus | note | draft |
| migration-history | 20-data-model | moc-data-model | B4 | Opus | note | draft |
| data-identity-and-sessions | 20-data-model | moc-data-model | C1 | Haiku | table-group | draft |
| data-credentials | 20-data-model | moc-data-model | C2 | Haiku | table-group | draft |
| data-mcp-connections | 20-data-model | moc-data-model | C2 | Haiku | table-group | draft |
| data-catalogue-and-groups | 20-data-model | moc-data-model | C3 | Haiku | table-group | draft |
| data-tickets | 20-data-model | moc-data-model | C4 | Haiku | table-group | draft |
| data-custom-fields | 20-data-model | moc-data-model | C5 | Haiku | table-group | draft |
| data-attachments | 20-data-model | moc-data-model | C5 | Haiku | table-group | draft |
| data-sla | 20-data-model | moc-data-model | C6 | Haiku | table-group | draft |
| data-notifications | 20-data-model | moc-data-model | C6 | Haiku | table-group | draft |
| data-audit | 20-data-model | moc-data-model | C7 | Haiku | table-group | draft |
| data-instance-and-misc | 20-data-model | moc-data-model | C7 | Haiku | table-group | draft |
| settings-keys | 20-data-model | moc-data-model | C8 | Haiku | note | draft |
| search-and-indexes | 20-data-model | moc-data-model | C9 | Haiku | note | draft |
| cti-classification | 30-features/tickets | moc-features | D1 | Haiku | chapter | planned |
| cti-linked-groups | 30-features/catalogue | moc-features | D2 | Haiku | chapter | planned |
| groups-and-scope | 30-features/catalogue | moc-features | D2 | Haiku | chapter | planned |
| ticket-model-and-statuses | 30-features/tickets | moc-features | D3 | Haiku | chapter | planned |
| ticket-lifecycle | 30-features/tickets | moc-features | D4 | Haiku (Opus outline) | chapter | planned |
| follow-ups-and-linked-tickets | 30-features/tickets | moc-features | D5 | Haiku | chapter | planned |
| requester-view-and-visibility | 30-features/tickets | moc-features | D6 | Haiku | chapter | planned |
| ticket-submission-by-role | 30-features/tickets | moc-features | D7 | Haiku | chapter | planned |
| text-formatting | 30-features/tickets | moc-features | D7 | Haiku | chapter | planned |
| followers-and-activity | 30-features/tickets | moc-features | D8 | Haiku | chapter | planned |
| tags | 30-features/tickets | moc-features | D8 | Haiku | chapter | planned |
| ticket-list-views-and-filters | 30-features/tickets | moc-features | D9 | Haiku | chapter | planned |
| ticket-search | 30-features/tickets | moc-features | D9 | Haiku | chapter | planned |
| custom-fields | 30-features/fields | moc-features | D10 | Haiku | chapter | planned |
| sla-tracking | 30-features/sla | moc-features | D11 | Haiku | chapter | planned |
| notifications-and-email | 30-features/messaging | moc-features | D12 | Haiku | chapter | planned |
| email-templates | 30-features/messaging | moc-features | D12 | Haiku | chapter | planned |
| webhooks | 30-features/messaging | moc-features | D13 | Haiku | chapter | planned |
| canned-responses | 30-features/messaging | moc-features | D14 | Haiku | chapter | planned |
| plugins-stub | 30-features/platform | moc-features | D14 | Haiku | chapter | planned |
| attachment-upload-and-storage | 30-features/attachments | moc-features | D15 | Haiku | chapter | planned |
| attachment-download-only | 30-features/attachments | moc-features | D15 | Haiku | chapter | planned |
| attachment-scanning | 30-features/attachments | moc-features | D16 | Haiku | chapter | planned |
| attachment-reputation | 30-features/attachments | moc-features | D16 | Haiku | chapter | planned |
| local-auth-and-passwords | 30-features/identity | moc-features | D17 | Haiku | chapter | planned |
| sessions-and-jwt | 30-features/identity | moc-features | D17 | Haiku | chapter | planned |
| mfa-totp | 30-features/identity | moc-features | D18 | Haiku | chapter | planned |
| passkeys | 30-features/identity | moc-features | D18 | Haiku | chapter | planned |
| passkey-required-roles | 30-features/identity | moc-features | D18 | Haiku | chapter | planned |
| saml | 30-features/identity | moc-features | D19 | Haiku | chapter | planned |
| oidc | 30-features/identity | moc-features | D19 | Haiku | chapter | planned |
| self-service-signup | 30-features/identity | moc-features | D19 | Haiku | chapter | planned |
| idp-lockout-guard | 30-features/identity | moc-features | D19 | Haiku | chapter | planned |
| users-and-user-management | 30-features/identity | moc-features | D20 | Haiku | chapter | planned |
| api-keys | 30-features/machine | moc-features | D21 | Haiku | chapter | planned |
| oauth-clients-and-service-users | 30-features/machine | moc-features | D21 | Haiku | chapter | planned |
| mcp-server | 30-features/machine | moc-features | D22 | Haiku | chapter | planned |
| mcp-connections | 30-features/machine | moc-features | D23 | Haiku (Opus outline) | chapter | planned |
| viewer-layer | 30-features/authz | moc-features | D24 | Opus | chapter | planned |
| capability-table | 30-features/authz | moc-features | D24 | Opus | chapter | planned |
| parity-matrix | 30-features/authz | moc-features | D25 | Haiku | chapter | planned |
| rate-limits | 30-features/platform | moc-features | D25 | Haiku | chapter | planned |
| audit | 30-features/platform | moc-features | D26 | Haiku | chapter | planned |
| settings | 30-features/platform | moc-features | D27 | Haiku | chapter | planned |
| setup-and-first-run | 30-features/platform | moc-features | D27 | Haiku | chapter | planned |
| post-upgrade-wizard | 30-features/platform | moc-features | D27 | Haiku | chapter | planned |
| update-check | 30-features/platform | moc-features | D27 | Haiku | chapter | planned |
| branding-and-site-icon | 30-features/platform | moc-features | D28 | Haiku | chapter | planned |
| appearance-dark-mode | 30-features/platform | moc-features | D28 | Haiku | chapter | planned |
| dashboard | 30-features/insight | moc-features | D29 | Haiku | chapter | planned |
| kpi-reports | 30-features/insight | moc-features | D29 | Haiku | chapter | planned |
| guest-access | 30-features/guest | moc-features | D30 | Haiku | chapter | planned |
| threat-model | 40-security | moc-security | B3 | Opus | note | draft |
| authn-overview | 40-security | moc-security | B3 | Opus | note | draft |
| accepted-risks | 40-security | moc-security | B3; E3 | Opus; Haiku | note | draft |
| request-policy | 40-security | moc-security | E1 | Haiku | note | planned |
| fresh-proof-reauth | 40-security | moc-security | E1 | Haiku | note | planned |
| credential-lifecycle | 40-security | moc-security | E1 | Haiku | note | planned |
| headers-and-csp | 40-security | moc-security | E2 | Haiku | note | planned |
| xss-and-content | 40-security | moc-security | E2 | Haiku | note | planned |
| ssrf-and-outbound | 40-security | moc-security | E2 | Haiku | note | planned |
| secrets-and-crypto | 40-security | moc-security | E3 | Haiku (Opus review) | note | planned |
| api-conventions | 50-api | moc-api | F1 | Haiku | note | planned |
| error-codes | 50-api | moc-api | F1 | Haiku | note | planned |
| auth-methods-and-scopes | 50-api | moc-api | F2 | Haiku | note | planned |
| route-map | 50-api | moc-api | F2 | Haiku | note | planned |
| mcp-tools | 50-api | moc-api | F3 | Haiku | note | planned |
| oauth-and-well-known | 50-api | moc-api | F3 | Haiku | note | planned |
| webhook-payloads | 50-api | moc-api | F3 | Haiku | note | planned |
| frontend-architecture | 60-frontend | moc-frontend | G1 | Haiku | note | planned |
| routing-and-guards | 60-frontend | moc-frontend | G1 | Haiku | note | planned |
| api-client-and-data | 60-frontend | moc-frontend | G1 | Haiku | note | planned |
| state-stores | 60-frontend | moc-frontend | G1 | Haiku | note | planned |
| theme-and-no-flash | 60-frontend | moc-frontend | G2 | Haiku | note | planned |
| markdown-pipeline | 60-frontend | moc-frontend | G2 | Haiku | note | planned |
| settings-shell-and-drafts | 60-frontend | moc-frontend | G2 | Haiku | note | planned |
| ui-components | 60-frontend | moc-frontend | G3 | Haiku | note | planned |
| small-screens | 60-frontend | moc-frontend | G3 | Haiku | note | planned |
| accessibility | 60-frontend | moc-frontend | G3 | Haiku | note | planned |
| env-vars | 70-operations | moc-operations | H1 | Haiku | note | planned |
| docker-and-compose | 70-operations | moc-operations | H2 | Haiku | note | planned |
| cli-subcommands | 70-operations | moc-operations | H2 | Haiku | note | planned |
| schema-changes | 70-operations | moc-operations | H3 | Haiku | note | planned |
| upgrade-and-rollback | 70-operations | moc-operations | H3 | Haiku | note | planned |
| release-process | 70-operations | moc-operations | H3 | Haiku | note | planned |
| ci-pipelines | 70-operations | moc-operations | H3 | Haiku | note | planned |
| website-and-openapi-sync | 70-operations | moc-operations | H3 | Haiku | note | planned |
| testing-strategy | 80-testing | moc-testing | I1 | Haiku | note | planned |
| backend-integration-tests | 80-testing | moc-testing | I1 | Haiku | note | planned |
| parity-harness | 80-testing | moc-testing | I1 | Haiku | note | planned |
| test-guards | 80-testing | moc-testing | I1 | Haiku | note | planned |
| frontend-unit-tests | 80-testing | moc-testing | I2 | Haiku | note | planned |
| end-to-end-and-csp-tests | 80-testing | moc-testing | I2 | Haiku | note | planned |
| pkg-admin | 90-code-map/backend | moc-code-map | J1 | Haiku | package | planned |
| pkg-attachment | 90-code-map/backend | moc-code-map | J1 | Haiku | package | planned |
| pkg-audit | 90-code-map/backend | moc-code-map | J1 | Haiku | package | planned |
| pkg-auth | 90-code-map/backend | moc-code-map | J1 | Haiku | package | planned |
| pkg-cannedresponse | 90-code-map/backend | moc-code-map | J1 | Haiku | package | planned |
| pkg-capability | 90-code-map/backend | moc-code-map | J2 | Haiku | package | planned |
| pkg-catalogue | 90-code-map/backend | moc-code-map | J2 | Haiku | package | planned |
| pkg-category | 90-code-map/backend | moc-code-map | J2 | Haiku | package | planned |
| pkg-connection | 90-code-map/backend | moc-code-map | J2 | Haiku | package | planned |
| pkg-customfield | 90-code-map/backend | moc-code-map | J2 | Haiku | package | planned |
| pkg-dashboard | 90-code-map/backend | moc-code-map | J3 | Haiku | package | planned |
| pkg-emailtemplate | 90-code-map/backend | moc-code-map | J3 | Haiku | package | planned |
| pkg-group | 90-code-map/backend | moc-code-map | J3 | Haiku | package | planned |
| pkg-notification | 90-code-map/backend | moc-code-map | J3 | Haiku | package | planned |
| pkg-passwordreset | 90-code-map/backend | moc-code-map | J3 | Haiku | package | planned |
| pkg-plugin | 90-code-map/backend | moc-code-map | J4 | Haiku | package | planned |
| pkg-registration | 90-code-map/backend | moc-code-map | J4 | Haiku | package | planned |
| pkg-report | 90-code-map/backend | moc-code-map | J4 | Haiku | package | planned |
| pkg-siteicon | 90-code-map/backend | moc-code-map | J4 | Haiku | package | planned |
| pkg-sla | 90-code-map/backend | moc-code-map | J4 | Haiku | package | planned |
| pkg-tag | 90-code-map/backend | moc-code-map | J5 | Haiku | package | planned |
| pkg-ticket | 90-code-map/backend | moc-code-map | J5 | Haiku | package | planned |
| pkg-user | 90-code-map/backend | moc-code-map | J5 | Haiku | package | planned |
| pkg-viewer | 90-code-map/backend | moc-code-map | J5 | Haiku | package | planned |
| pkg-webauthn | 90-code-map/backend | moc-code-map | J5 | Haiku | package | planned |
| pkg-antivirus | 90-code-map/backend | moc-code-map | J6 | Haiku | package | planned |
| pkg-apierr | 90-code-map/backend | moc-code-map | J6 | Haiku | package | planned |
| pkg-config | 90-code-map/backend | moc-code-map | J6 | Haiku | package | planned |
| pkg-cmd-server | 90-code-map/backend | moc-code-map | L2 | Haiku | package | planned |
| pkg-database | 90-code-map/backend | moc-code-map | J6 | Haiku | package | planned |
| pkg-database-stores | 90-code-map/backend | moc-code-map | J6 | Haiku | package | planned |
| pkg-dbgen | 90-code-map/backend | moc-code-map | J6 | Haiku | package | planned |
| pkg-mcp | 90-code-map/backend | moc-code-map | J7 | Haiku | package | planned |
| pkg-middleware | 90-code-map/backend | moc-code-map | J7 | Haiku | package | planned |
| pkg-ratelimit | 90-code-map/backend | moc-code-map | J7 | Haiku | package | planned |
| pkg-reputation | 90-code-map/backend | moc-code-map | J7 | Haiku | package | planned |
| pkg-safehttp | 90-code-map/backend | moc-code-map | J7 | Haiku | package | planned |
| pkg-server | 90-code-map/backend | moc-code-map | J8 | Haiku | package | planned |
| pkg-notify | 90-code-map/backend | moc-code-map | J8 | Haiku | package | planned |
| pkg-testutil | 90-code-map/backend | moc-code-map | J8 | Haiku | package | planned |
| pkg-ui | 90-code-map/backend | moc-code-map | J8 | Haiku | package | planned |
| pkg-updatecheck | 90-code-map/backend | moc-code-map | J8 | Haiku | package | planned |
| pkg-version | 90-code-map/backend | moc-code-map | J8 | Haiku | package | planned |
| fe-api | 90-code-map/frontend | moc-code-map | J9 | Haiku | package | planned |
| fe-components | 90-code-map/frontend | moc-code-map | J9 | Haiku | package | planned |
| fe-lib | 90-code-map/frontend | moc-code-map | J9 | Haiku | package | planned |
| fe-pages | 90-code-map/frontend | moc-code-map | J9 | Haiku | package | planned |
| fe-pages-admin | 90-code-map/frontend | moc-code-map | J9 | Haiku | package | planned |
| fe-store | 90-code-map/frontend | moc-code-map | J9 | Haiku | package | planned |
| adr-0001-concrete-service-pointers | 95-decisions | moc-decisions | A5 | Haiku (Opus triage) | adr | draft |
| adr-0002-close-skips-transition-check | 95-decisions | moc-decisions | A5 | Haiku (Opus triage) | adr | draft |
| adr-0003-atomic-takes-audit-store | 95-decisions | moc-decisions | A5 | Haiku (Opus triage) | adr | draft |
| adr-0004-attachments-download-only | 95-decisions | moc-decisions | A5 | Haiku (Opus triage) | adr | draft |
| adr-0005-account-audit-best-effort | 95-decisions | moc-decisions | K1 | Haiku | adr | planned |
| adr-0006-sessions-are-server-rows | 95-decisions | moc-decisions | K1 | Haiku | adr | planned |
| adr-0007-security-epoch | 95-decisions | moc-decisions | K1 | Haiku | adr | planned |
| adr-0008-secrets-stored-as-hashes | 95-decisions | moc-decisions | K1 | Haiku | adr | planned |
| adr-0009-credentials-follow-owner | 95-decisions | moc-decisions | K1 | Haiku | adr | planned |
| adr-0010-fresh-proof-for-credentials | 95-decisions | moc-decisions | K1 | Haiku | adr | planned |
| adr-0011-rate-limits-in-database | 95-decisions | moc-decisions | K1 | Haiku | adr | planned |
| adr-0012-jwt-key-stored-unencrypted | 95-decisions | moc-decisions | K1 | Haiku | adr | planned |
| adr-0013-viewer-layer | 95-decisions | moc-decisions | K2 | Haiku | adr | planned |
| adr-0014-fail-closed-defaults | 95-decisions | moc-decisions | K2 | Haiku | adr | planned |
| adr-0015-capability-table | 95-decisions | moc-decisions | K2 | Haiku | adr | planned |
| adr-0016-parity-matrix-contract | 95-decisions | moc-decisions | K2 | Haiku | adr | planned |
| adr-0017-route-policy-table | 95-decisions | moc-decisions | K2 | Haiku | adr | planned |
| adr-0018-one-request-policy | 95-decisions | moc-decisions | K2 | Haiku | adr | planned |
| adr-0019-settings-one-table | 95-decisions | moc-decisions | K2 | Haiku | adr | planned |
| adr-0020-mcp-mirrors-the-person | 95-decisions | moc-decisions | K2 | Haiku | adr | planned |
| adr-0021-mcp-connections-oauth-pkce | 95-decisions | moc-decisions | K3 | Haiku | adr | planned |
| adr-0022-replies-append-only | 95-decisions | moc-decisions | K3 | Haiku | adr | planned |
| adr-0023-closed-is-terminal | 95-decisions | moc-decisions | K3 | Haiku | adr | planned |
| adr-0024-one-event-transactional-outbox | 95-decisions | moc-decisions | K3 | Haiku | adr | planned |
| adr-0025-consumer-is-a-channel-row | 95-decisions | moc-decisions | K3 | Haiku | adr | planned |
| adr-0026-audit-access-retention-provenance | 95-decisions | moc-decisions | K3 | Haiku | adr | planned |
| adr-0027-outbound-address-checks | 95-decisions | moc-decisions | K3 | Haiku | adr | planned |
| adr-0028-no-breaking-changes | 95-decisions | moc-decisions | K3 | Haiku | adr | planned |
| adr-0029-last-admin-credential-guard | 95-decisions | moc-decisions | K4 | Haiku | adr | planned |
| adr-0030-circl-known-malicious-unread | 95-decisions | moc-decisions | K4 | Haiku | adr | planned |
| adr-0031-secrets-sealed-under-session-secret | 95-decisions | moc-decisions | WP9 | Haiku | adr | draft |
| rebuild-guide | 99-rebuild | moc-rebuild | L1 | Opus | note | planned |
| rebuild-acceptance | 99-rebuild | moc-rebuild | L1 | Opus | note | planned |
