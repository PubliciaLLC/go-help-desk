---
title: Setup and first run
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - backend/internal/server/handler_setup.go
  - backend/internal/database/setupstore/**
  - backend/queries/setup.sql
  - backend/internal/config/config.go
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
category and three settings, in one transaction, and is then closed for good. Two public routes
serve it: one says whether setup is still needed, the other runs it. The operator can require a
setup token, set as the `SETUP_TOKEN` environment variable, so that whoever reaches the port
first cannot claim the instance.

**Spec:** `DESIGN.md`, sections "First-run setup and signup links (C-16, C-17)" and
"Post-upgrade wizard (1.3.0)" (its **Setup** bullet). This note maps the spec to the code and
states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: `GET /api/v1/setup/status`, `POST /api/v1/setup`, the setup store's transaction, the
`SETUP_TOKEN` check, the `/setup` page and the routes that send a browser to it.
Out: the signup links that share the DESIGN section with setup ([[self-service-signup]]); what
the update-check switch does once written ([[update-check]]); what `post_upgrade_130_seen` does
([[post-upgrade-wizard]]); what `mcp_connections_enabled` does ([[mcp-connections]]); password
hashing ([[local-auth-and-passwords]]).

## Concepts

- **Setup needed**: the `users` table holds no row at all, counting disabled and soft-deleted
  accounts.
- **Setup token**: the value of `SETUP_TOKEN`; when set, `POST /setup` must carry it in
  `setup_token`. See [[env-vars#SETUP_TOKEN]].
- **First-run lock**: a transaction-scoped Postgres advisory lock keyed
  `hashtext('ghd:first-run-setup')`.

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `users` | reads whether any row exists; inserts the administrator (`id`, `email`, `display_name`, `role` = `admin`, `password_hash`, `created_at`, `updated_at`; other columns take their defaults) | [[data-identity-and-sessions#users]] |
| `categories` | reads whether any row exists; inserts one active category with `sort_order` 0 when none exists | [[data-catalogue-and-groups#categories]] |
| `settings` | upserts `update_check_enabled`, `post_upgrade_130_seen` and `mcp_connections_enabled` | [[data-instance-and-misc#settings]] |

## Rules

1. `GET /setup/status` answers `{"needed": <no user row exists>, "token_required": <SETUP_TOKEN is set>}` to any caller, with no credential. (src: backend/internal/server/handler_setup.go#Server.handleSetupStatus) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenRequiredWhenConfigured) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenUnsetChangesNothing)
2. "No user" counts every row in `users`, disabled and soft-deleted accounts included, so setup does not reopen when the last account is disabled or deleted. (src: backend/internal/domain/user/service.go#Service.HasUsers) (src: backend/queries/users.sql:549) (spec: DESIGN.md, section "First-run setup and signup links (C-16, C-17)") (test: backend/internal/server/setup_closed_test.go#TestSetup_StaysClosedWhenEveryAccountIsGone)
3. `POST /setup` checks in this order: a user exists → `409 already_configured`; the body is decoded by the shared JSON reader (`415`, `413` or `400` on a bad body, unknown fields refused); a wrong or missing token while `SETUP_TOKEN` is set → `403 setup_token_invalid`; a blank `email` or `display_name` after trimming, or an empty `password` → `400 bad_request`; then the address and the display name are validated (a NUL, or bytes that are not UTF-8, in the display name is a `400`), then the category gets the same check (`400`), then the password is validated. A failed user count is answered through `handleError` before any of these checks. (src: backend/internal/server/handler_setup.go#Server.handleSetup) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenIsCheckedAfterThe409) (test: backend/internal/server/server_test.go#TestSetup_MissingFields)
4. The token is compared in constant time: both values are hashed with SHA-256 and the digests compared with `subtle.ConstantTimeCompare`, so the comparison does not depend on either length. Neither `SETUP_TOKEN` nor the received `setup_token` is trimmed by the server (the page trims what it sends). The 403 message is "the setup token is missing or wrong; it is the SETUP_TOKEN the server was started with". (src: backend/internal/server/handler_setup.go#setupTokenMatches) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenMessageNamesTheSetting)
5. With `SETUP_TOKEN` unset, a `setup_token` field is accepted and ignored. (src: backend/internal/server/handler_setup.go#Server.handleSetup) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenUnsetChangesNothing)
6. The server refuses to start when `SETUP_TOKEN` is set and shorter than 16 bytes (`len`, so bytes, not characters); the error names the variable and the minimum and does not echo the value. (src: backend/internal/config/config.go#Load) (src: backend/internal/config/config.go#minSetupTokenLen) (spec: DESIGN.md, section "First-run setup and signup links (C-16, C-17)") (test: backend/internal/config/config_test.go#TestLoad_SetupTokenMinimumLength)
7. The address goes through `user.ValidateEmail` (trimmed, ASCII only, parsed with no display name; the bare address is stored in lower case) and the password must be 8 to 72 bytes (`MinPasswordLength`, `MaxPasswordLength`); a failure is `400 bad_request`. The display name is refused `400` when it holds a NUL or bytes that are not UTF-8 (the address is checked by `user.ValidateEmail`, a different rule). (src: backend/internal/domain/user/user.go#User.Validate) (src: backend/internal/domain/user/service.go#ValidatePassword)
8. Every refusal and the slow password hash happen before the transaction starts, so the lock is held only for the writes. (src: backend/internal/server/handler_setup.go#Server.handleSetup)
9. The store runs one transaction: take the advisory lock, test again that no user row exists (`ErrAlreadyConfigured` → `409 already_configured`), create the first category only when the `categories` table is empty, upsert the three settings, insert the administrator. A failure rolls back everything. (src: backend/internal/database/setupstore/setupstore.go#Store.Run) (src: backend/queries/setup.sql:5) (src: backend/queries/setup.sql:10) (spec: DESIGN.md, section "First-run setup and signup links (C-16, C-17)") (test: backend/internal/server/setup_atomic_test.go#TestSetup_ConcurrentRequestsMakeOneAdmin)
10. The first category is named by the trimmed `category` field, or `General` (`DefaultCategoryName`) when it is blank or absent; the name is refused `400 bad_request` when it holds a NUL or bytes that are not UTF-8, before the lock, and has no other check. (src: backend/internal/database/setupstore/setupstore.go#DefaultCategoryName) (test: backend/internal/server/setup_first_category_test.go#TestSetup_CreatesTheCategoryItWasGiven) (test: backend/internal/server/setup_first_category_test.go#TestSetup_DefaultsTheCategoryWhenNoneIsGiven)
11. Setup writes `update_check_enabled` = the `update_check` field (absent means `false`), `post_upgrade_130_seen` = `true`, and `mcp_connections_enabled` = whether `BASE_URL` is usable for MCP connections; each is written as a JSON boolean, `false` included. (src: backend/internal/database/setupstore/setupstore.go#Store.Run) (spec: DESIGN.md, section "Post-upgrade wizard (1.3.0)") (test: backend/internal/server/update_check_test.go#TestSetup_StoresTheUpdateCheckChoice)
12. `BASE_URL` is usable when it is an `http` or `https` address with a valid host, no user info, no path other than `/`, no query or fragment, and is `https` or a loopback host (`localhost` or a loopback IP). (src: backend/internal/server/connections.go#usableBaseURL) (test: backend/internal/server/setup_connections_test.go#TestSetup_WritesConnectionsOn) (test: backend/internal/server/setup_connections_test.go#TestSetup_UnusableBaseURLLeavesOff)
13. The new account has role `admin`, theme `device`, and no second factor; the `201` body is the user as JSON: `id`, `email`, `display_name`, `role`, `mfa_enabled`, `disabled`, `service_account`, `must_change_password`, `created_at`, `updated_at`, `theme`, and the four `email_notify_*` switches. The body is built from the request, not read back: the four `email_notify_*` members are `false` in it whatever the column defaults are. `User.PasswordHash` is tagged `json:"-"` and is never serialised; the handler also clears it before encoding. Setup does not sign the person in. (src: backend/internal/server/handler_setup.go#Server.handleSetup) (src: backend/internal/domain/user/user.go#User.PasswordHash) (test: backend/internal/server/server_test.go#TestSetup_CreatesAdmin)
14. The two routes sit on the `/api/v1` router with no role or credential check; the root middlewares still run, so a cross-origin `POST /setup` is refused `403 origin_not_allowed` by the origin guard. The root cleanup gate also runs there: a restricted session that posts `/setup` is refused `403 mfa_cleanup_required` before the handler (`POST /setup` is not on its allow-list), not `409 already_configured`. The guard checks any request that carries an `Origin` header, so a `GET /setup/status` with a foreign `Origin` is refused the same way. No rate limit counts setup requests: the root `ActorLimit` skips a request with no actor. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/middleware/actorlimit.go#ActorLimit) (src: backend/internal/server/origin_guard.go#originGuard.wrap) (spec: DESIGN.md, section "First-run setup and signup links (C-16, C-17)")

## Edge cases

1. Ten setup requests at the same moment, on separate connections: one `201`, nine `409`, one user and one category. (test: backend/internal/server/setup_atomic_test.go#TestSetup_ConcurrentRequestsMakeOneAdmin)
2. The token is missing, empty, wrong, a prefix, one character too long, or differs only in case: `403 setup_token_invalid`, and `/setup/status` still says `needed: true`. (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenRequiredWhenConfigured)
3. A wrong token on an instance that is already set up: `409`, not `403`, so a set-up instance never reveals whether it wanted a token. (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenIsCheckedAfterThe409)
4. Every account except the last administrator is disabled and soft-deleted: setup stays closed, and the last administrator cannot be disabled or deleted at all. (test: backend/internal/server/setup_closed_test.go#TestSetup_StaysClosedWhenEveryAccountIsGone)
5. A first attempt fails on a one-character password, then a correct retry: one category, not two. (test: backend/internal/server/setup_first_category_test.go#TestSetup_DoesNotAddASecondCategoryOnRetry)
6. Straight after setup and sign-in, the new administrator files a ticket in the new category: `201`. (test: backend/internal/server/setup_first_category_test.go#TestSetup_ANewInstanceCanFileATicketImmediately)
7. An older client that never sends `update_check`: stored as `false`, never `true`. (test: backend/internal/server/update_check_test.go#TestSetup_StoresTheUpdateCheckChoice)
8. A `BASE_URL` of `http://help.example.com` or `https://help.example.com/desk`: setup completes and `mcp_connections_enabled` is not `true`. (test: backend/internal/server/setup_connections_test.go#TestSetup_UnusableBaseURLLeavesOff)
9. `SETUP_TOKEN` of 15 characters: the server does not start; 16 is accepted. (test: backend/internal/config/config_test.go#TestLoad_SetupTokenMinimumLength)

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
        H->>H: validate email and password; bcrypt hash
        H->>T: Run(FirstAdmin)
        T->>T: pg_advisory_xact_lock; any user? (409 if so)
        T->>T: category if none; 3 settings; insert admin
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
`update_check` (boolean), `setup_token` (all optional). Responses: `201` the user, `400`,
`403 setup_token_invalid`, `403 origin_not_allowed`, `409 already_configured`, `413`, `415`.

### MCP tools

Not applicable: no MCP tool; the capability rows say so.

### UI

- `frontend/src/router.tsx`: `/` sends a browser to `/setup` while `needed` is true and to
  `/dashboard` otherwise; the `/setup` route sends a browser to `/login` once `needed` is
  false. (src: frontend/src/router.tsx#setupRoute)
- `frontend/src/pages/SetupPage.tsx`: full name, email, password, confirm password, the setup
  token field (shown when `token_required` is true, when the status read failed, or after a
  `setup_token_invalid` refusal), the first category (pre-filled `General`), and the unticked
  update-check box with "Off unless you tick it. You can change it later under System →
  General." A password mismatch is refused in the page without a request. On success the page
  navigates to `/login`. Any server message, `origin_not_allowed` included, is shown as
  written. (src: frontend/src/pages/SetupPage.tsx#SetupPage)
- `frontend/src/api/setup.ts`: `setupAdmin` posts `email`, `display_name`, `password` and `category`,
  and `update_check` and `setup_token` when its caller passes them; a field passed as undefined is
  left out of the JSON. `SetupPage` passes `update_check: true` only when the box is ticked, and
  passes the token only when the status said it is required, or when the token field is shown and
  the trimmed value is not empty. (src: frontend/src/api/setup.ts#setupAdmin) (src: frontend/src/pages/SetupPage.tsx#SetupPage)

![First-run setup form asking for the administrator's name, email, password and the name of the first category](../../assets/screenshots/15-setup.png)

*Screen: first-run setup, signed out, empty instance. Shot 15-setup.png, captured at 886631b18f9b.*

## Configuration

- [[env-vars#SETUP_TOKEN]]: unset by default (setup open to whoever reaches the port first);
  at least 16 bytes when set.
- [[env-vars#BASE_URL]]: decides the value setup writes for `mcp_connections_enabled`.
- Settings written: [[settings-keys#update_check_enabled]],
  [[settings-keys#post_upgrade_130_seen]], [[settings-keys#mcp_connections_enabled]].

## Events and audit

Setup writes no audit entry and raises no event: neither the handler nor the setup store calls
the audit store or the outbox. (src: backend/internal/database/setupstore/setupstore.go#Store.Run)

## Security notes

- **Setup is the instance's front door.** Without `SETUP_TOKEN`, the first request wins; the
  operator must not expose an unconfigured instance. With it, a guess costs nothing because
  there is no rate limit, hence the 16-byte minimum ([[threat-model]]).
- **Race closed by the lock.** Before the transaction, two requests could both pass "no user"
  (C-16). The lock plus the second check inside the transaction make one administrator.
- **Never reopens.** Counting every row, not live accounts, means disabling or deleting accounts
  cannot reopen setup; no query in `backend/queries` deletes a user row.
- **No hash returned.** `User.PasswordHash` is never serialised (`json:"-"`); the handler also clears it before encoding.

## Tests that pin it

- `backend/internal/server/setup_atomic_test.go#TestSetup_ConcurrentRequestsMakeOneAdmin`: one administrator under a race.
- `backend/internal/server/setup_atomic_test.go#TestSetup_TokenRequiredWhenConfigured`: the token gate.
- `backend/internal/server/setup_atomic_test.go#TestSetup_TokenIsCheckedAfterThe409`: the order.
- `backend/internal/server/setup_closed_test.go#TestSetup_StaysClosedWhenEveryAccountIsGone`: never reopens.
- `backend/internal/server/setup_first_category_test.go#TestSetup_ANewInstanceCanFileATicketImmediately`: the first category.
- `backend/internal/server/update_check_test.go#TestSetup_StoresTheUpdateCheckChoice`: the two settings.
- `backend/internal/server/setup_connections_test.go#TestSetup_WritesConnectionsOn`: the connections switch.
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
- [x] C9 related ADRs linked ([[adr-0014-fail-closed-defaults]])
- [x] C10 open questions flagged, not guessed
- [x] C11 every fact a rebuilder needs is stated here, not only cited
- [x] Feature-specific: the check order of `POST /setup` (rule 3) and the transaction steps (rule 9)

## Open questions

> [!question] DESIGN says a `SETUP_TOKEN` "shorter than 16 characters" stops the server; the code
> measures `len`, which is bytes. A token of multi-byte characters can be fewer than 16
> characters and still start the server.

> [!question] DESIGN says setup "writes `mcp_connections_enabled: true` when `BASE_URL` is
> https". The code also writes `false` when it is not (a row, not an absent key). Both read as
> off, so the behaviour is the same; the stored state differs from an upgraded install.

> [!question] `TestSetup_DoesNotAddASecondCategoryOnRetry`'s comment says the category is created
> before the user so a failure can leave a category behind. Since setup became one transaction,
> a password refusal happens before any write, so the test now passes without exercising a
> left-behind category.
