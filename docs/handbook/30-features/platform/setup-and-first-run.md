---
title: Setup and first run
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/server/handler_setup.go
  - backend/internal/database/setupstore/**
  - backend/queries/setup.sql
  - backend/internal/config/config.go
  - backend/internal/server/connections.go
  - frontend/src/pages/SetupPage.tsx
  - frontend/src/api/setup.ts
  - frontend/src/router.tsx
design_sections:
  - "First-run setup and signup links (C-16, C-17)"
  - "Post-upgrade wizard (1.3.0)"
migrations: ["000001"]
openapi_tags: [Setup]
aliases: [first-run setup, setup wizard, SETUP_TOKEN, first administrator]
---
# Setup and first run

A fresh install has no users. First-run setup creates the first administrator, the first
category and three settings (five when email is configured), in one transaction, and is then
closed for good. Two public routes serve it: one says whether setup is still needed, the other
runs it. The operator can require a setup token, set as the `SETUP_TOKEN` environment variable,
so that whoever reaches the port first cannot claim the instance.

**Spec:** `DESIGN.md`, sections "First-run setup and signup links (C-16, C-17)" and
"Post-upgrade wizard (1.3.0)" (its **Setup** bullet). This note maps the spec to the code and
states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: `GET /api/v1/setup/status`, `POST /api/v1/setup`, the setup store's transaction, the
`SETUP_TOKEN` check, the `/setup` page and the routes that send a browser to it.
Out: the signup links that share the DESIGN section with setup ([[self-service-signup]]); what
the update-check switch does once written ([[update-check]]); what `post_upgrade_130_seen` does
([[post-upgrade-wizard]]); what `mcp_connections_enabled` does ([[mcp-connections]]); what the
two copy-recipient switches do ([[copy-recipients]]); password hashing
([[local-auth-and-passwords]]); the origin guard that refuses a foreign origin
([[request-policy]]).

## Concepts

- **Setup needed**: the `users` table holds no row at all, counting disabled and soft-deleted
  accounts.
- **Setup token**: the value of `SETUP_TOKEN`; when set, `POST /setup` must carry it in
  `setup_token`. See [[env-vars#SETUP_TOKEN]].
- **First-run lock**: a transaction-scoped Postgres advisory lock keyed
  `hashtext('ghd:first-run-setup')`.
- **Email configured**: `SMTP_HOST` and `SMTP_FROM` both non-empty (`Config.EmailEnabled`).
  Setup reads it once, to decide whether to turn the two copy-recipient switches on.

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `users` | reads whether any row exists; inserts the administrator: `id`, `email`, `display_name`, `role` = `admin`, `password_hash`, `created_at`, `updated_at`, and the empty values `mfa_secret` = `''`, `mfa_enabled` = false, `saml_subject` = `''`, `oidc_subject` = `''`, `mfa_fp` = `''`; every other column takes its default (`theme` `device`, the four `email_notify_*` columns true, `disabled`, `service_account` and `must_change_password` false) | [[data-identity-and-sessions#users]] |
| `categories` | reads whether any row exists; inserts one active category with `sort_order` 0 when none exists | [[data-catalogue-and-groups#categories]] |
| `settings` | upserts `update_check_enabled`, `post_upgrade_130_seen` and `mcp_connections_enabled`, and, only when email is configured, `ticket_cc_enabled` and `guest_cc_enabled`; each value is the JSON text `true` or `false` | [[data-instance-and-misc#settings]] |

(src: backend/queries/users.sql:1) (src: backend/queries/settings.sql:4) (src: backend/queries/categories.sql:1)

## Rules

1. `GET /setup/status` answers `{"needed": <no user row exists>, "token_required": <SETUP_TOKEN is set>}` to any caller, with no credential. (src: backend/internal/server/handler_setup.go#Server.handleSetupStatus) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenRequiredWhenConfigured) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenUnsetChangesNothing)
2. "No user" counts every row in `users`, disabled and soft-deleted accounts included, so setup does not reopen when the last account is disabled or deleted. The handler asks `user.Service.HasUsers`, which counts rows (`CountAllUsers`); the transaction asks again with `AnyUserExists`, `SELECT EXISTS (SELECT 1 FROM users)`. (src: backend/internal/domain/user/service.go#Service.HasUsers) (src: backend/queries/users.sql:570) (src: backend/queries/setup.sql:10) (spec: DESIGN.md, section "First-run setup and signup links (C-16, C-17)") (test: backend/internal/server/setup_closed_test.go#TestSetup_StaysClosedWhenEveryAccountIsGone)
3. `POST /setup` checks in this order: a failed user count is answered through `handleError` (`500 internal_error`); a user exists → `409 already_configured` ("setup has already been completed"); the body is decoded by the shared JSON reader (`415 unsupported_media_type`, `413 request_too_large`, `400 unknown_field` for a field the handler does not declare, `400 bad_request` for any other bad body); a wrong or missing token while `SETUP_TOKEN` is set → `403 setup_token_invalid`; a blank `email` or `display_name` after trimming, or an empty `password` → `400 bad_request` ("email, display_name, and password are required"); then the address and the display name are validated (`User.Validate`: the address first, then the display name), then the category name (`ticket.CheckFreeText`), then the password (`user.ValidatePassword`); each of these is `400 bad_request`. Only then is the password hashed. (src: backend/internal/server/handler_setup.go#Server.handleSetup) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenIsCheckedAfterThe409) (test: backend/internal/server/server_test.go#TestSetup_MissingFields) (test: backend/internal/server/handler_setup_category_nul_test.go#TestSetup_ANULInTheCategoryIs400)
4. The token is compared in constant time: both values are hashed with SHA-256 and the digests compared with `subtle.ConstantTimeCompare`, so the comparison does not depend on either length. The 403 message is "the setup token is missing or wrong; it is the SETUP_TOKEN the server was started with". (src: backend/internal/server/handler_setup.go#setupTokenMatches) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenMessageNamesTheSetting)
5. Neither `SETUP_TOKEN` (as `config.Load` reads it) nor the received `setup_token` is trimmed by the server, so a token with a trailing space must be sent with it; the page trims what it sends. (src: backend/internal/server/handler_setup.go#Server.handleSetup) (src: backend/internal/config/config.go#Load) (src: frontend/src/pages/SetupPage.tsx#SetupPage)

> [!question] No test pins this.

6. With `SETUP_TOKEN` unset, a `setup_token` field is accepted and ignored. (src: backend/internal/server/handler_setup.go#Server.handleSetup) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenUnsetChangesNothing)
7. The server refuses to start when `SETUP_TOKEN` is set and shorter than 16 bytes (`len`, so bytes, not characters); the error is "SETUP_TOKEN must be at least 16 characters, not N; use a long random value (for example `openssl rand -hex 24`)", where N is the byte count, and it does not echo the value. (src: backend/internal/config/config.go#Load) (src: backend/internal/config/config.go#minSetupTokenLen) (spec: DESIGN.md, section "First-run setup and signup links (C-16, C-17)") (test: backend/internal/config/config_test.go#TestLoad_SetupTokenMinimumLength)
8. The address goes through `user.ValidateEmail`: trimmed; ASCII only; parsed with `mail.ParseAddress`; refused when it carries a display name; refused when the parsed address does not parse back to itself (an address that needs quotation marks); the bare address is stored in lower case. The password must be 8 to 72 bytes (`MinPasswordLength`, `MaxPasswordLength`, `len`, so bytes) and is not trimmed. The display name is trimmed and refused when it holds a NUL or bytes that are not UTF-8 (the address is checked by `user.ValidateEmail`, a different rule). (src: backend/internal/domain/user/user.go#ValidateEmail) (src: backend/internal/domain/user/user.go#User.Validate) (src: backend/internal/domain/user/service.go#ValidatePassword) (test: backend/internal/domain/user/email_validation_test.go#TestValidateEmail) (test: backend/internal/domain/user/service_test.go#TestValidatePassword) (test: backend/internal/server/handler_display_name_nul_test.go#TestSetup_ANULInTheNameIs400)
9. Every refusal and the slow password hash (bcrypt at cost 12, `user.ProductionBcryptCost`) happen before the transaction starts, so the lock is held only for the writes. (src: backend/internal/server/handler_setup.go#Server.handleSetup) (src: backend/internal/domain/user/service.go#Service.HashPassword) (src: backend/internal/domain/user/service.go#ProductionBcryptCost) (test: backend/internal/server/handler_setup_category_nul_test.go#TestSetup_ANULInTheCategoryIs400)
10. The store runs one transaction (`BeginTx` with no options, so the connection default isolation): take the advisory lock, test again that no user row exists (`ErrAlreadyConfigured` → `409 already_configured`), create the first category only when the `categories` table is empty, upsert the settings, insert the administrator. Any failure rolls back everything; a failure other than `ErrAlreadyConfigured` is answered through `handleError` (`500 internal_error`). The settings are written by the store's own `SetSetting` query, not through the admin settings service, so no settings validation and no audit entry run. (src: backend/internal/database/setupstore/setupstore.go#Store.Run) (src: backend/internal/database/tx.go#InTx) (src: backend/queries/setup.sql:5) (src: backend/queries/setup.sql:10) (src: backend/queries/settings.sql:4) (spec: DESIGN.md, section "First-run setup and signup links (C-16, C-17)") (test: backend/internal/server/setup_atomic_test.go#TestSetup_ConcurrentRequestsMakeOneAdmin) (test: backend/internal/database/setupstore_test.go#TestSetupStore_AllOrNothing)
11. The first category is named by the trimmed `category` field, or `General` (`DefaultCategoryName`) when it is blank or absent; the name is refused `400 bad_request` when it holds a NUL or bytes that are not UTF-8, before the lock, and has no other check. An existing category is kept: with any row in `categories`, the field is ignored. (src: backend/internal/database/setupstore/setupstore.go#DefaultCategoryName) (src: backend/internal/server/handler_setup.go#Server.handleSetup) (test: backend/internal/server/setup_first_category_test.go#TestSetup_CreatesTheCategoryItWasGiven) (test: backend/internal/server/setup_first_category_test.go#TestSetup_DefaultsTheCategoryWhenNoneIsGiven) (test: backend/internal/database/setupstore_test.go#TestSetupStore_KeepsAnExistingCategory)
12. Setup writes `update_check_enabled` = the `update_check` field (absent means `false`), `post_upgrade_130_seen` = `true`, and `mcp_connections_enabled` = whether `BASE_URL` is usable for MCP connections; each is written as a JSON boolean, `false` included. The keys sit in a Go map, so the order they are written in is not defined. (src: backend/internal/database/setupstore/setupstore.go#Store.Run) (spec: DESIGN.md, section "Post-upgrade wizard (1.3.0)") (test: backend/internal/server/update_check_test.go#TestSetup_StoresTheUpdateCheckChoice) (test: backend/internal/database/setupstore_test.go#TestSetupStore_WritesTheConnectionsSwitch)
13. When email is configured (`SMTP_HOST` and `SMTP_FROM` both set), setup also writes `ticket_cc_enabled` = `true` and `guest_cc_enabled` = `true`; otherwise it writes neither row, and both read as off, because turning either on without email is refused. (src: backend/internal/server/handler_setup.go#Server.handleSetup) (src: backend/internal/config/config.go#Config.EmailEnabled) (src: backend/internal/database/setupstore/setupstore.go#FirstAdmin) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)") (spec: DESIGN.md, section "Ticket CC recipients") (test: backend/internal/server/setup_cc_switches_test.go#TestSetup_WritesCCSwitchesOnlyWithEmail)
14. `BASE_URL` is usable when it is an `http` or `https` address with a valid host and port, no user info, no path other than `/`, no query or fragment, and is `https` or a loopback host (`localhost`, any case, or a loopback IP). (src: backend/internal/server/connections.go#usableBaseURL) (test: backend/internal/server/setup_connections_test.go#TestSetup_WritesConnectionsOn) (test: backend/internal/server/setup_connections_test.go#TestSetup_UnusableBaseURLLeavesOff)
15. The new account has role `admin`, theme `device`, and no second factor; the `201` body is the user as JSON: `id`, `email`, `display_name`, `role`, `mfa_enabled`, `disabled`, `service_account`, `must_change_password`, `created_at`, `updated_at`, `theme`, and the four `email_notify_*` switches. `User.PasswordHash` is tagged `json:"-"` and is never serialised; the handler also clears it before encoding. Setup does not sign the person in. (src: backend/internal/server/handler_setup.go#Server.handleSetup) (src: backend/internal/domain/user/user.go#User) (test: backend/internal/server/server_test.go#TestSetup_CreatesAdmin)
16. The `201` body is the struct the handler built from the request, not a row read back, so the four `email_notify_*` members are `false` in it although the stored columns default to true. (src: backend/internal/server/handler_setup.go#Server.handleSetup) (src: backend/internal/domain/user/user.go#User.EmailNotifyAssigned)

> [!question] No test pins this.

17. The two routes sit on the `/api/v1` router with no role or credential check; the root middlewares still run. The origin guard refuses a request that carries an `Origin` header it does not allow, and a non-safe request whose `Sec-Fetch-Site` is not `same-origin` or `none`, with `403 origin_not_allowed`: a cross-origin `POST /setup` is refused, and so is a `GET /setup/status` with a foreign `Origin`. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/origin_guard.go#originGuard.wrap) (src: backend/internal/server/origin_guard.go#originGuard.refuses) (spec: DESIGN.md, section "First-run setup and signup links (C-16, C-17)") (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_Allows)

The route policy lists both routes as `classPublic`, and the parity matrix gives `GET /setup/status` an anonymous `2xx` (edge case 3). The origin guard's refusals are pinned on a stand-in route, `/api/v1/x`, and no test sends `POST /setup` or `GET /setup/status` with a foreign `Origin` or a cross-site `Sec-Fetch-Site`, so no test sees the guard refuse either route. The setup tests do pass through the guard, because it is a root middleware of the API router (`r.Use(s.origin.wrap)`), but only with requests it allows.

> [!question] No test pins this.

18. A restricted session (one that owes a second factor) that posts `/setup` is refused `403 mfa_cleanup_required` by the root cleanup gate before the handler, not `409 already_configured`: `POST /api/v1/setup` is not on the gate's allow-list. `GET /api/v1/setup/status` is on it. (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/server/server.go#Server.buildRouter) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused)
19. No rate limit counts an anonymous setup request: the root `ActorLimit` skips a request with no actor. A fully signed-in caller's `POST /setup`, which can only answer `409`, is counted like any other write. (src: backend/internal/middleware/actorlimit.go#ActorLimit) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_NoActorIsNotCounted)
20. `cmd/server` wires the setup store with `server.WithSetupStore(setupstore.New(q, sqlDB))`. With a nil `*sql.DB` the store runs on the queries it was given, which is how the test harness keeps setup inside its one rolled-back transaction. (src: backend/internal/server/server.go#WithSetupStore) (src: backend/internal/database/setupstore/setupstore.go#New) (src: backend/internal/database/tx.go#InTx)

> [!question] No test pins this.

## Edge cases

1. Ten setup requests at the same moment, on separate connections: one `201`, nine `409`, one user and one category. (test: backend/internal/server/setup_atomic_test.go#TestSetup_ConcurrentRequestsMakeOneAdmin)
2. The token is missing, empty, wrong, a prefix, one character too long, or differs only in case: `403 setup_token_invalid`, and `/setup/status` still says `needed: true`. (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenRequiredWhenConfigured)
3. A wrong token on an instance that is already set up: `409`, not `403`, so `POST /setup` does not say whether a token was wanted. `GET /setup/status` still answers `token_required` to any caller, before and after setup (rule 1). (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenIsCheckedAfterThe409) That test pins the `409` and `already_configured` only; the status answer while `needed` is true is pinned by `TestSetup_TokenRequiredWhenConfigured` and `TestSetup_TokenUnsetChangesNothing`, and the parity matrix pins that on the set-up fixture every caller, an anonymous one included, gets a `2xx` whose body has the keys `needed` and `token_required`. No test pins that `token_required` is `true` after setup when `SETUP_TOKEN` is set (the parity harness runs with no setup token). (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST)
4. Every account except the last administrator is disabled and soft-deleted: setup stays closed. The user service refuses to disable or delete the last administrator (`user.ErrLastAdmin`), so the state with no account left is not reachable through it. (test: backend/internal/server/setup_closed_test.go#TestSetup_StaysClosedWhenEveryAccountIsGone)
5. A first attempt fails on a one-character password, then a correct retry: one category, not two. (test: backend/internal/server/setup_first_category_test.go#TestSetup_DoesNotAddASecondCategoryOnRetry)
6. Straight after setup and sign-in, the new administrator files a ticket in the new category: `201`. (test: backend/internal/server/setup_first_category_test.go#TestSetup_ANewInstanceCanFileATicketImmediately)
7. An older client that never sends `update_check`: stored as `false`, never `true`. (test: backend/internal/server/update_check_test.go#TestSetup_StoresTheUpdateCheckChoice)
8. A `BASE_URL` of `http://help.example.com` or `https://help.example.com/desk`: setup completes and `mcp_connections_enabled` is not `true`. (test: backend/internal/server/setup_connections_test.go#TestSetup_UnusableBaseURLLeavesOff)
9. `SETUP_TOKEN` of 15 characters: the server does not start; 16 is accepted. (test: backend/internal/config/config_test.go#TestLoad_SetupTokenMinimumLength)
10. A NUL in the display name, or in the category name: `400 bad_request`, nothing is written, no error is logged, and an immediate valid retry on the same open instance gives `201`. (test: backend/internal/server/handler_display_name_nul_test.go#TestSetup_ANULInTheNameIs400) (test: backend/internal/server/handler_setup_category_nul_test.go#TestSetup_ANULInTheCategoryIs400)
11. Email configured: `ticket_cc_enabled` and `guest_cc_enabled` are stored `true`. Email not configured: neither row exists. (test: backend/internal/server/setup_cc_switches_test.go#TestSetup_WritesCCSwitchesOnlyWithEmail)
12. A failure while inserting the administrator (the role `CHECK` refuses it) leaves no category and none of the settings behind. (test: backend/internal/database/setupstore_test.go#TestSetupStore_AllOrNothing)

## Flows

```mermaid
sequenceDiagram
    participant B as Browser (/setup)
    participant H as handleSetup
    participant U as user.Service
    participant T as setupstore (one transaction)
    B->>H: POST /api/v1/setup
    H->>U: HasUsers (count every row)
    alt a row exists
        H-->>B: 409 already_configured
    else no row
        H->>H: decode body; check SETUP_TOKEN; required fields
        H->>H: validate email, name, category, password; bcrypt hash
        H->>T: Run(FirstAdmin)
        T->>T: pg_advisory_xact_lock; any user? (409 if so)
        T->>T: category if none; 3 settings (5 with email); insert admin
        T-->>H: commit
        H-->>B: 201 user (no hash)
        B->>B: navigate to /login
    end
```

Caption: the order of `POST /setup`, from the handler to the commit; refusals before the
transaction write nothing. (src: backend/internal/server/handler_setup.go#Server.handleSetup) (src: backend/internal/database/setupstore/setupstore.go#Store.Run)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/api/v1/setup/status` | `setupStatus` | `setup.status`: Yes for every persona, no credential needed |
| POST | `/api/v1/setup` | `setup` | `setup.run`: Yes for every persona; answers `409` once any user exists |

(src: backend/internal/domain/capability/routes.go#RouteCaps) (src: backend/internal/domain/capability/table.go#table) (src: docs/api/openapi.yaml#setup) (src: docs/api/openapi.yaml#setupStatus)

Request body of `POST /setup`: `email`, `display_name`, `password` (required), `category`,
`update_check` (boolean), `setup_token` (all optional). A field the handler does not declare is
refused. Responses: `201` the user, `400`, `403 setup_token_invalid`, `403 origin_not_allowed`
(the origin guard; the OpenAPI 403 entry names only `setup_token_invalid`), `403
mfa_cleanup_required` (rule 18), `409 already_configured`, `413`, `415`, `500`.

### MCP tools

Not applicable: no MCP tool; the capability rows say so.

### UI

- `frontend/src/router.tsx`: `/` sends a browser to `/setup` while `needed` is true and to
  `/dashboard` otherwise; the `/setup` route sends a browser to `/login` once `needed` is
  false. Both read `GET /setup/status` in `beforeLoad`. `/setup` is one of the public paths that
  carry the appearance switch in the corner. (src: frontend/src/router.tsx#setupRoute) (src: frontend/src/router.tsx#indexRoute) (src: frontend/src/lib/publicPaths.ts#PUBLIC_PATHS)
- `frontend/src/pages/SetupPage.tsx`: titled "Welcome to Go Help Desk"; full name, email,
  password, confirm password (every one `required` in the form), the setup token field (shown
  when `token_required` is true, when the status read failed, or after a `setup_token_invalid`
  refusal), the first category (pre-filled `General`, `required`), and the unticked update-check
  box worded "Check for new releases (contacts GitHub once a week; sends nothing about your
  server)" with "Off unless you tick it. You can change it later under System → General." A
  password mismatch is refused in the page ("Passwords do not match") without a request. On
  success the page navigates to `/login`. Any server message, `origin_not_allowed` included, is
  shown as written. (src: frontend/src/pages/SetupPage.tsx#SetupPage) (test: frontend/src/pages/setup-first-category.test.tsx#"still refuses a mismatched password, and asks the server nothing") (test: frontend/src/pages/setup-update-check.test.tsx#"is an unchecked checkbox with the agreed wording") (test: frontend/src/pages/setup-token-origin.test.tsx#"is shown as the server wrote it")
- `frontend/src/api/setup.ts`: `setupAdmin` posts `email`, `display_name`, `password` and `category`,
  and `update_check` and `setup_token` when its caller passes them; a field passed as undefined is
  left out of the JSON. `SetupPage` passes `update_check: true` only when the box is ticked, and
  passes the token only when the status said it is required, or when the token field is shown and
  the trimmed value is not empty. (src: frontend/src/api/setup.ts#setupAdmin) (src: frontend/src/pages/SetupPage.tsx#SetupPage) (test: frontend/src/pages/setup-update-check.test.tsx#"sends nothing about it when left unchecked") (test: frontend/src/pages/setup-token-origin.test.tsx#"sends a token that was typed, and none when the field is left empty")

![First-run setup form asking for the administrator's name, email, password and the name of the first category, with the unticked box for the weekly update check](../../assets/screenshots/15-setup.png)

*Screen: first-run setup, signed out, empty instance. Shot 15-setup.png, captured at 7ca7e671078d.*

## Configuration

- [[env-vars#SETUP_TOKEN]]: unset by default (setup open to whoever reaches the port first);
  at least 16 bytes when set. Compose forwards it as `SETUP_TOKEN: ${SETUP_TOKEN:-}`. (src: docker/docker-compose.yml:177)
- [[env-vars#BASE_URL]]: decides the value setup writes for `mcp_connections_enabled`.
- [[env-vars#SMTP_HOST]] and [[env-vars#SMTP_FROM]]: both set decides whether setup writes the two
  copy-recipient switches on.
- Settings written: [[settings-keys#update_check_enabled]],
  [[settings-keys#post_upgrade_130_seen]], [[settings-keys#mcp_connections_enabled]], and with
  email [[settings-keys#ticket_cc_enabled]] and [[settings-keys#guest_cc_enabled]].

## Events and audit

Setup writes no audit entry and raises no event: neither the handler nor the setup store calls
the audit store or the outbox. (src: backend/internal/database/setupstore/setupstore.go#Store.Run)

## Security notes

- **Setup is the instance's front door.** Without `SETUP_TOKEN`, the first request wins; the
  operator must not expose an unconfigured instance. With it, a guess costs nothing because
  there is no rate limit on an anonymous request, hence the 16-byte minimum ([[threat-model]]).
- **Race closed by the lock.** Before the transaction, two requests could both pass "no user"
  (C-16). The lock plus the second check inside the transaction make one administrator.
- **Never reopens.** Counting every row, not live accounts, means disabling or deleting accounts
  cannot reopen setup; no statement in `backend/queries` or in the Go code outside tests deletes
  a row from `users`, and the last administrator cannot be disabled or deleted through the user
  service ([[adr-0029-last-admin-credential-guard]]). An operator with direct database access
  can still empty the table.
- **No hash returned.** `User.PasswordHash` is never serialised (`json:"-"`); the handler also clears it before encoding.
- **A wrong `BASE_URL` locks the browser out.** The origin guard refuses the setup page's own
  request when `BASE_URL` is not the address in the address bar ([[adr-0018-one-request-policy]]).

## Tests that pin it

- `backend/internal/server/setup_atomic_test.go#TestSetup_ConcurrentRequestsMakeOneAdmin`: one administrator under a race.
- `backend/internal/server/setup_atomic_test.go#TestSetup_TokenRequiredWhenConfigured`: the token gate.
- `backend/internal/server/setup_atomic_test.go#TestSetup_TokenIsCheckedAfterThe409`: the order.
- `backend/internal/server/setup_closed_test.go#TestSetup_StaysClosedWhenEveryAccountIsGone`: never reopens.
- `backend/internal/server/setup_first_category_test.go#TestSetup_ANewInstanceCanFileATicketImmediately`: the first category.
- `backend/internal/server/handler_setup_category_nul_test.go#TestSetup_ANULInTheCategoryIs400`: the category name check.
- `backend/internal/server/handler_display_name_nul_test.go#TestSetup_ANULInTheNameIs400`: the display name check.
- `backend/internal/server/update_check_test.go#TestSetup_StoresTheUpdateCheckChoice`: the two settings.
- `backend/internal/server/setup_connections_test.go#TestSetup_WritesConnectionsOn`: the connections switch.
- `backend/internal/server/setup_cc_switches_test.go#TestSetup_WritesCCSwitchesOnlyWithEmail`: the copy-recipient switches.
- `backend/internal/server/setup_isolated_test.go#TestSetup_IgnoresUsersCommittedToTheSharedDatabase`: the bare test harness answers for its own database only, so a setup test starts on an empty instance.
- `backend/internal/database/setupstore_test.go#TestSetupStore_AllOrNothing`: one transaction, closed after a row exists.
- `backend/internal/config/config_test.go#TestLoad_SetupTokenMinimumLength`: the minimum.
- `frontend/src/pages/setup-token-origin.test.tsx#"shows the field when setup refuses for a token the page did not ask for"`: the page recovers from an unexpected token refusal.

## Rebuild checklist

- [x] C1 tables listed and linked
- [x] C2 routes listed with operationId and capability cell
- [x] C3 MCP twins listed (none)
- [x] C4 settings keys and environment variables linked
- [x] C5 rules and edge cases numbered and cited
- [x] C6 events and audit actions listed (none)
- [x] C7 UI pages and components named
- [x] C8 pinning tests named
- [x] C9 related ADRs linked ([[adr-0018-one-request-policy]], [[adr-0029-last-admin-credential-guard]]); copies: [[copy-recipients]]
- [x] C10 open questions flagged, not guessed
- [x] C11 every fact a rebuilder needs is stated here, not only cited
- [x] Feature-specific: the check order of `POST /setup` (rule 3) and the transaction steps (rule 10)

## Open questions

> [!question] DESIGN says: "A `SETUP_TOKEN` shorter than 16 characters stops the server at start, because setup has no rate limit and a guess costs nothing; use a long random value." The error text says "SETUP_TOKEN must be at least %d characters, not %d; use a long random value (for example `openssl rand -hex 24`)", but the code measures `len(cfg.SetupToken)`, which is bytes. A token of multi-byte characters can be fewer than 16 characters and still start the server.

> [!question] The doc comment on `Store.Run` says: "Run creates the first category (only if there is none), the three settings setup writes and the administrator, in one transaction. The advisory lock is taken first, so a second request waits for the first to commit, finds a user and gets ErrAlreadyConfigured. A failure writes nothing." The code writes five settings when email is configured (the two copy-recipient switches are added to the three). The comment above `TestSetup_DoesNotAddASecondCategoryOnRetry` says: "Setup does not reopen once a user exists, so a failure between creating the administrator and creating the category would strand the instance in exactly the state this fixes — with no way back through the UI. The category is therefore created FIRST and only when none exists, which makes both failure modes retryable: nothing happened, or a category exists and no user does. This pins that a retry reuses it rather than stacking duplicates." and a comment inside it says: "An attempt that fails on the user, after the category is created." The code refuses a short password before the transaction starts, so that attempt writes nothing, and the transaction rolls back a category created before a failed insert.

> [!question] The comment in `handleSetup` says: "Right after the 409: an instance that is already set up never says whether it wanted a token." The OpenAPI description of `setup` says: "Public, and permanently refused with 409 once any user exists (answered before the setup token is looked at, so an instance that is already set up never says whether it wanted one)." The comment on `handleSetupStatus` says: "GET /api/v1/setup/status Returns {"needed": true|false, "token_required": true|false}: whether the instance has no users yet, and whether POST /setup will want a setup_token. Always accessible without authentication." The code of `handleSetupStatus` answers `"token_required": s.cfg.SetupToken != ""` whether or not a user exists, so a set-up instance started with `SETUP_TOKEN` answers `{"needed": false, "token_required": true}` to an anonymous caller.
