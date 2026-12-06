---
title: ADR triage
type: meta
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
aliases: [adr triage, decision triage]
---
# ADR triage

This note is the Opus triage of [[adr-candidates]] (work package A5, step K). It does three things:

1. It names the 24 decisions that get a standalone ADR, numbered ADR-0005 to ADR-0028, and groups them into three writer batches (K1, K2, K3) of eight. Each entry was checked against `docs/DESIGN.md` and the code at `verified_at`.
2. It classifies every one of the 204 candidates: folded into a chosen ADR, covered by a feature chapter (named), or dropped with a reason.
3. It lists, apart from everything else, the contradictions and stale claims found between DESIGN.md, `.claude/CLAUDE.md` and the code. They are not fixed here.

Every ADR written from this note starts with decision status **Proposed** (see [[conventions#Status values]]). Nothing here is accepted by being listed. The ADR notes named below do not exist yet and are not in [[note-inventory]]. Their slugs are given in inline code. The K writers add each ADR to [[note-inventory]] and [[moc-decisions]] in the same change.

## How the 24 were chosen

An ADR was chosen when the decision meets all three of these tests:

- A rebuilder could not guess it from the feature list, or would probably guess the opposite.
- It is hard to reverse once data or clients depend on it, or it sets a security boundary, or it shapes data.
- It has a recorded reason: an owner ruling, a "Rejected:" alternative, or a "do not fix" sentence in DESIGN.md or `.claude/CLAUDE.md`.

Decisions that only describe how one feature behaves stay in that feature's chapter, even when they are important. A chapter states the rule. An ADR exists to stop someone from "fixing" the rule.

Not chosen, on purpose:

- **The founding answers in `docs/design-questions.md`** (Go, React, Postgres and Docker; one organisation and no multi-tenancy in v1; the v2 plugin trust model). Plan section 2.4 lists them as ADRs. They were left out of this triage because they are not in the candidate harvest, and because a rebuilder can read them from the stack. They can be a later batch (K4), and each would be status Proposed (the A1 rule overrides the plan's "Accepted (founding)").
- **Attachment scanning fails closed (C-092), the identity-provider lockout guard (C-084 to C-087) and passkeys as a second factor only (C-076, C-079).** All three are real decisions with recorded reasons. Their feature chapters ([[attachment-scanning]], [[idp-lockout-guard]], [[passkeys]]) are under zero-tolerance or L-size review and will state them. They are first in line if the owner wants more ADRs.

## The 24 ADRs

Fields for each entry:

- **Decision**: the summary that the writer expands. It is three or four lines.
- **DESIGN says**: the key sentence, in my own words, with the exact heading.
- **Code**: citations that were checked at `verified_at`: the path exists and the symbol is declared in that file.
- **Tests**: test functions that exist at `verified_at`.
- **Rejected**: the alternatives that DESIGN.md (or CLAUDE.md, or a code comment) rejected. The writer must not add others.
- **Folds**: the candidate rows that this ADR absorbs.
- **Date and decided by**: what the source records. The writer confirms it from the source and from `git log`. Where nothing is recorded, write "not recorded".

### Batch K1: identity, sessions and credentials (ADR-0005 to ADR-0012)

#### ADR-0005 `adr-0005-account-audit-best-effort`: Account-recovery audit entries are written after the change, best effort and detached

- **Decision**: An administrator's MFA reset, password reset and passkey removal commit their change first. The audit entry is then written in a separate step, on a context detached from the request. If that write fails, the failure is logged and the change stands. This is the one recorded exception to the `ticket.Atomic` rule (ADR-0003). It does not cover the lifecycle entries (`api_keys_revoked`, `connections_revoked`), which are written in the same transaction as their change.
- **Source**: The fourth bullet of "Recorded architecture decisions" in `.claude/CLAUDE.md` at `verified_at` (the seven bullets there are: server.Server, Close, Atomic, writeAuditEntry, attachments, the last-administrator guard, CIRCL). ADR-0001 to ADR-0004 were taken from bullets 1, 2, 3 and 5, and this fourth bullet was missed (see Findings, F4). (doc: .claude/CLAUDE.md, section "Recorded architecture decisions")
- **DESIGN says**: The factor audits are best effort and detached from the request, like the other factor audits. The console's `unlock` is the exception the other way: it hands out a credential, so its entry is written in the same transaction, and an unlock without a record is refused. (spec: DESIGN.md, section "Passkeys (WebAuthn)") The administrator's key-revocation path writes its entry the same detached way, as `user.Service.ResetMFA` does. (spec: DESIGN.md, section "Credential Scopes")
- **Code**: (src: backend/internal/domain/user/service.go#Service.writeAuditEntry) (src: backend/internal/domain/user/service.go#Service.ResetMFA) (src: backend/internal/domain/user/service.go#Service.AdminResetPassword) (src: backend/internal/domain/user/service.go#Service.AdminRemovePasskey)
- **Tests**: (test: backend/internal/domain/user/audit_test.go#TestResetMFA_AuditWriteFailureDoesNotFailTheReset) (test: backend/internal/server/handler_admin_users_audit_test.go#TestResetMFA_SucceedsAndIsAuditedEvenIfTheCallerHasAlreadyDisconnected) (test: backend/internal/server/handler_admin_users_audit_test.go#TestAdminSetPassword_SucceedsAndIsAuditedEvenIfTheCallerHasAlreadyDisconnected) (test: backend/internal/server/handler_admin_passkeys_test.go#TestAdminRemovePasskey_SucceedsAndIsAuditedEvenIfTheCallerHasDisconnected)
- **Rejected**: (1) The `ticket.Atomic` shape, rejected because whoever can clear a factor already holds the capability, so the entry is visibility and not a control, and failing a reset over a logging fault is the wrong trade. (2) Using the caller's context, rejected because a caller who hangs up could suppress the entry or get a false `500` for a reset that landed.
- **Folds**: none (this decision is not in the DESIGN harvest).
- **Date and decided by**: not in DESIGN; #306 is the issue the CLAUDE.md bullet cites. Writer: take the date from `git log -S "writeAuditEntry" -- .claude/CLAUDE.md`.

#### ADR-0006 `adr-0006-sessions-are-server-rows`: Browser sessions are rows in Postgres, not self-contained tokens

- **Decision**: The browser holds an HttpOnly cookie with an opaque id. The session itself is a row in `sessions`, and the database computes its expiry. Each request loads the row and joins the owner, so a session whose owner is disabled, deleted or a service account does not load. A request with an `ApiKey` or `Bearer` header is never authenticated by the cookie.
- **DESIGN says**: Sessions are rows because only a stored session can be revoked. Logout, a password change, an MFA reset, a role change, disable and delete take effect on the next request. The id rotates at sign-in and on any change of privilege. A session lives 7 days. A session with no owner yet (OIDC state, a passkey challenge) lives 10 minutes. (spec: DESIGN.md, section "Authentication Methods")
- **Code**: (src: backend/internal/database/sessionstore/sessionstore.go#Store.Get) (src: backend/internal/database/sessionstore/sessionstore.go#Store.Save) (src: backend/queries/sessions.sql:1) (src: backend/internal/middleware/auth.go#SessionAuth) (src: backend/internal/middleware/auth.go#hasExplicitCredential)
- **Tests**: writer: pick from `backend/internal/database/sessionstore/*_test.go` and `backend/internal/middleware/*_test.go`. I did not pin a specific test name.
- **Rejected**: self-contained cookies or a JWT session, because they cannot be revoked before they expire. (The client-credentials JWT for OAuth clients is a separate credential and keeps its JWT shape.)
- **Folds**: C-073 (the 5-minute half-signed-in window is stated as a consequence, and its detail stays in [[sessions-and-jwt]]).
- **Date and decided by**: not recorded.

#### ADR-0007 `adr-0007-security-epoch`: Each account has a security epoch, and a session minted under an older epoch is dead

- **Decision**: `users.session_epoch` goes up by one in the same statement as every recovery or lifecycle change: role change (only when the role really changes), disable, delete, an administrator's password or MFA reset, unlock, a password reset by link, an administrator removing a passkey, the owner's own password change, sign out everywhere, a suspected cloned key, and the first second factor. Every session row carries the epoch it was minted under (`sessions.account_epoch`). A session whose epoch is not the account's does not load. The writes that add a way into the account compare epochs under the row lock.
- **DESIGN says**: Deleting session rows misses two kinds of session: one written while the change waited for the row, and one minted after the commit by a request that was already authenticated. The epoch closes both. It costs one compared column in a join the session read already makes, and no response shows it. (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery")
- **Code**: (src: backend/queries/sessions.sql:1) (the `account_epoch = u.session_epoch` predicate in `GetSession`) (src: backend/internal/domain/user/user.go#User) (field `SessionEpoch`) (src: backend/internal/database/sessionstore/sessionstore.go#epochFrom) (src: backend/internal/database/authstore/authstore.go#Store.createAPIKey) (the creator-epoch check on key insert)
- **Tests**: (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionWrittenWhileTheChangeWaitsIsDead) (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionReMintedAfterTheChangeIsDead) (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_TheFirstSecondFactorFromAStaleSessionChangesNothing) (test: backend/internal/database/userstore/factor_epoch_race_test.go#TestFactorWrite_FromTheCurrentEpochIsWritten)
- **Rejected**: relying on deleting session rows alone. DESIGN shows why that leaves a window. The writer states this as the context, not as a named alternative.
- **Folds**: C-156 (an approval racing an account change cannot win), C-157 (telling a stale request which recovery happened is accepted).
- **Date and decided by**: not recorded (1.3.0 hardening).

#### ADR-0008 `adr-0008-secrets-stored-as-hashes`: Every bearer secret the server issues is random and stored only as its SHA-256

- **Decision**: API keys, guest links, password-reset links, signup links, and MCP connection codes, access tokens, refresh tokens and consent handles are random values of 256 bits (32 bytes). The database keeps only their SHA-256. The raw value is shown once or mailed once. Reset and signup tokens are made when the mail is sent, so the outbox row never holds one. A lookup hashes what is presented and reads one indexed row, with no bcrypt.
- **DESIGN says**: A copy of the database holds nothing that can be turned into a reset (spec: DESIGN.md, section "Forgot password (#451)"). The signup link was a UUID stored as sent, so reading the table completed anybody's signup. It is now 32 random bytes and only the hash is kept (spec: DESIGN.md, section "First-run setup and signup links (C-16, C-17)"). Connection tokens are opaque and stored, because a stored hash makes revocation immediate. Their prefixes `ghd_at_` and `ghd_rt_` separate them from JWTs and let secret scanners find a leaked token (spec: DESIGN.md, section "MCP connections: OAuth authorization code with PKCE (1.3.0)"). The guest link is the whole credential and is stored as a hash (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)").
- **Code**: (src: backend/internal/domain/auth/apikey.go#GenerateToken) (src: backend/internal/domain/auth/apikey.go#HashToken) (src: backend/internal/domain/connection/rules.go#HashSecret) (src: backend/internal/domain/ticket/guesttoken.go#Service.TicketForGuestToken) (src: backend/internal/domain/passwordreset/service.go#Service.Reset) (src: backend/internal/domain/registration/service.go#Service.Lookup)
- **Tests**: writer: find one per credential, in `backend/internal/database/*` and `backend/internal/domain/ticket/guesttoken*_test.go`.
- **Rejected**: storing the token as sent (the old signup link), and self-contained JWT connection tokens, because a JWT cannot die when its owner loses authority.
- **Folds**: C-127, C-152.
- **Date and decided by**: not recorded. Writer: the OAuth client secret is also "hashed on write" (src: backend/internal/domain/auth/oauth.go#OAuthClient), but check the hash function before claiming it is SHA-256.

#### ADR-0009 `adr-0009-credentials-follow-owner`: A credential lives only as long as its owner's authority, ended in the same statement

- **Decision**: The statement that changes an account's role, disables it or deletes it also deletes, in the same transaction, the account's API keys that are outside the new role's ceiling (or all of them), its MCP connections and pending codes, and its sessions. Re-enabling restores nothing. A key insert reads the owner's row `FOR SHARE`, so a create cannot outlive a concurrent demotion. `APIKeyAuth` also refuses a key whose owner's role may hold none. The OAuth tokens act at the owner's current role, read on every request.
- **DESIGN says**: The owner approved "revoke, not inert" (2026-11-26), which replaced "a change of role keeps the person's keys". A disabled owner's key came back to life on re-enable. Keys are cheap to re-issue and dangerous to bring back. `user.NewService` refuses a nil ceiling, because a missing ceiling would silently revoke every key. (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)") (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery")
- **Code**: (src: backend/internal/domain/user/service.go#NewService) (src: backend/internal/domain/user/service.go#KeyCeiling) (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#BearerAuth)
- **Tests**: (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_DemotionRevokesKeysOutsideTheRole) (test: backend/internal/database/userstore/key_lifecycle_test.go#TestDisable_RevokesKeys_EnableRestoresNone) (test: backend/internal/database/userstore/connection_lifecycle_test.go#TestLifecycle_DeletesConnectionsAndPendingCodes) (test: backend/internal/database/userstore/connection_lifecycle_test.go#TestLifecycle_ReenableRestoresNothing)
- **Rejected**: keeping keys across a role change (the earlier rule, dated 2026-10-16); leaving keys inert while the owner is disabled; a ceiling that defaults to nothing.
- **Folds**: C-116, C-117, C-155.
- **Date and decided by**: owner, 2026-11-26 (per DESIGN).

#### ADR-0010 `adr-0010-fresh-proof-for-credentials`: Making a credential needs a proof of identity from the last 15 minutes, and removing access never does

- **Decision**: These actions ask for a proof no older than `auth.RecentAuthWindow`, a constant with no setting: creating or replacing a way to act as someone, adding, replacing or removing a way to sign in, deciding who may authenticate, and opening a standing channel such as a webhook address or a connection. A session saved before `ProvedAt` existed fails closed. An OIDC sign-in with no `auth_time` carries no proof. Removing someone else's access never asks.
- **DESIGN says**: A borrowed session lasts seven days and could mint a key that lives two years and survives the session's revocation. Incident response must not wait for a prompt. (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)") Creating and re-pointing a webhook is session-only, with step-up (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)").
- **Code**: (src: backend/internal/middleware/reauth.go#RecentAuth) (src: backend/internal/middleware/reauth.go#RequireRecentAuth) (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse) (src: backend/internal/domain/auth/session.go#SessionData)
- **Tests**: (test: backend/internal/server/stepup_reauth_test.go#TestReauth_Password_RefusedWhereSignInRefusesAPassword) (test: backend/internal/server/stepup_reauth_test.go#TestReauth_Password_MachineCredentialIsSessionRequired) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts)
- **Rejected**: a configurable window (DESIGN says it is a constant with no setting); treating a missing `auth_time` as "just now".
- **Folds**: C-115, C-121, C-122.
- **Date and decided by**: not recorded (review finding C-02, 1.3.0).

#### ADR-0011 `adr-0011-rate-limits-in-database`: Every rate limit counts in Postgres, per key window, and fails closed

- **Decision**: All limiters count in one table, `rate_limit_counters`, through `ratelimit.Limiter`. Each attempt is a single `INSERT ... ON CONFLICT DO UPDATE ... RETURNING`. Each key has its own fixed window. A counter that cannot be read or written refuses with `500`. The one exception is the sign-in tarpit, which only delays. Authenticated writes count per person in two buckets, one for the session and one shared by every machine credential. `TRUSTED_PROXIES` decides which forwarded client address the server believes.
- **DESIGN says**: In-process counters were cleared by a restart, and N replicas allowed N times the limit. The session and machine buckets are split so that a leaked key cannot spend the budget its owner needs to revoke it. A server wired without a store has no in-memory fallback, so it refuses loudly. (spec: DESIGN.md, section "Rate limits (#621)") (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")
- **Code**: (src: backend/internal/ratelimit/ratelimit.go#Limiter.Take) (src: backend/internal/ratelimit/ratelimit.go#Limiter.AllowOnce) (src: backend/internal/middleware/actorlimit.go#ActorLimit) (src: backend/internal/middleware/actorlimit.go#actorBucket) (src: backend/internal/middleware/ratelimit.go#ClientAddress)
- **Tests**: (test: backend/internal/database/ratelimitstore/store_test.go#TestConcurrentAttemptsCannotBothPassTheLimit) (test: backend/internal/server/handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed)
- **Rejected**: in-memory counters; one table-wide window; a per-address limit on `GET /auth/oidc/login`; per-key or per-connection budgets.
- **Folds**: C-124, C-125.
- **Date and decided by**: not recorded (#621; C-05).

#### ADR-0012 `adr-0012-jwt-key-stored-unencrypted`: A generated JWT signing key is stored unencrypted in `instance_secrets`

- **Decision**: When `JWT_SECRET` is unset or shorter than 32 bytes, the server generates a random 32-byte key once and stores it in `instance_secrets`, unencrypted. Every replica reads the same key. The key signs only the client-credentials JWTs of OAuth clients.
- **DESIGN says**: This is on purpose (#454), and DESIGN says not to fix it by encrypting the key. The table sits beside session rows, which are more sensitive. Encrypting the key with `SESSION_SECRET` would lock it out whenever that secret changed. The key would then regenerate silently and invalidate every OAuth client's token. (spec: DESIGN.md, section "Authentication Methods")
- **Code**: (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret)
- **Tests**: (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_GenerateAndStore) (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_ShortEnv) (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_LoserReadsWinnerValue)
- **Rejected**: encrypting the stored key with `SESSION_SECRET`.
- **Folds**: C-104.
- **Date and decided by**: not recorded (#454).

### Batch K2: authorisation and the API surface (ADR-0013 to ADR-0020)

#### ADR-0013 `adr-0013-viewer-layer`: One rule per question, decided in the domain by who is asking

- **Decision**: Each request builds one `viewer.Viewer` value: kind, account, guest ticket, catalogue levels, scope, door, and credential. Every domain function that decides what to show or accept takes the viewer explicitly. REST, the guest routes and MCP call the same domain rules and the same shared doors (`Server.CreateTicket`, `AddReply`, `CreateFollowUp`, `ListTickets`, `TicketView`). A handler refuses only input it cannot parse. Authorisation comes before validation. A value the caller may not set is refused or warned about, never dropped silently.
- **DESIGN says**: The owner's principle for 1.3.0 is that no credential acting for a person sees or does more than that person's web session, and a scope may narrow a credential but never widen it. Five API audits found rules written in REST handlers, which MCP never passes through, or in the browser, or nowhere. (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
- **Code**: (src: backend/internal/domain/viewer/viewer.go#Viewer) (src: backend/internal/middleware/viewer.go#BuildViewer) (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) (src: backend/internal/domain/ticket/reply_rules.go#ShapeReply) (src: backend/internal/domain/ticket/visibility.go#CanView) (src: backend/internal/server/doors.go#Server.CreateTicket)
- **Tests**: (test: backend/internal/server/handler_sweep_static_test.go#TestHandlers_RefuseOnlyMalformedInput) (test: backend/internal/server/viewer_test.go#TestBuildViewer_CredentialViaAndScopes)
- **Rejected**: rules in REST handlers; dropping a value without a word; validating before authorising, because that tells a requester which field ids a ticket has.
- **Folds**: C-158, C-160, C-161, C-162.
- **Date and decided by**: owner principle, 1.3.0 (per DESIGN).

#### ADR-0014 `adr-0014-fail-closed-defaults`: What the code does not recognise, or cannot read, refuses

- **Decision**: Unknown means the narrowest answer. A role the code does not recognise is a requester everywhere. An unfilled capability cell refuses. A failed read of settings or of a staff member's scope answers `500`, and the handler does not run. A stored `ticket_scope_enforced` that is not a boolean reads as on. An unreadable redirect allow-list answers "unavailable", never "no restriction". A rate counter that cannot be used refuses. The writer must also state the one place where the runtime default is not deny: route admission for machine credentials. That gap is closed by a test (ADR-0017), not by the router.
- **DESIGN says**: Before 1.3.0, a failed read of `ticket_scope_enforced` read as off, and staff saw every ticket for the length of the fault. An unrecognised role with enforcement off saw every ticket. (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)") "Refused" is also the value an unfilled cell has, so a forgotten cell refuses. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)") The redirect list fails closed. (spec: DESIGN.md, section "Redirect URIs")
- **Code**: (src: backend/internal/domain/viewer/viewer.go#KindOfRole) (src: backend/internal/domain/capability/capability.go#Cell) (`Refused` is the zero value) (src: backend/internal/middleware/viewer.go#BuildViewer) (src: backend/internal/domain/connection/allowlist.go#ParseAllowList)
- **Tests**: (test: backend/internal/domain/viewer/viewer_test.go#TestKindOfRole) (test: backend/internal/domain/ticket/visibility_test.go#TestTicketVisibility_UnknownRoleIsReporter) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_AllowListUnreadableFailsClosed) (test: backend/internal/server/handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed)
- **Rejected**: "a failed read means off" (the pre-1.3.0 behaviour); an unknown role keeping staff visibility.
- **Folds**: C-143, C-159.
- **Date and decided by**: not recorded (1.3.0).

#### ADR-0015 `adr-0015-capability-table`: Persona by capability is one Go table, and the only permission source

- **Decision**: `internal/domain/capability` holds 101 capabilities against six personas as Go data. Each cell is one of: allowed, refused, own, in scope, session only, gated, or no such door. A cell can also hold its gate, its MCP tool, its refusal wording and a required `Why`. Services ask `capability.Require(v, c)` where they used to compare roles. Departures from a cell are declared in `Exceptions`, `Quirks` and `Twins`, each with a reason. An undeclared departure fails the suite, and so does a declared one that nothing uses. Machine scope per route is not in this table. It is in the route policy (ADR-0017).
- **DESIGN says**: one table, with no storage and no editor. It is not the v3 custom-roles feature, and the built-in roles are the only personas. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
- **Code**: (src: backend/internal/domain/capability/table.go#buildTable) (src: backend/internal/domain/capability/capability.go#Require) (src: backend/internal/domain/capability/capability.go#RequireWith) (src: backend/internal/domain/capability/exceptions.go#Exceptions) (src: backend/internal/domain/capability/twins.go#Twins) (src: backend/internal/domain/capability/tools.go#ToolCaps). Verified: `caps.go` declares exactly 101 `Cap` constants.
- **Tests**: (test: backend/internal/domain/capability/capability_test.go#TestCapability_TableIsTotal) (test: backend/internal/domain/capability/capability_test.go#TestCapability_EveryConstantIsARow) (test: backend/internal/domain/capability/capability_test.go#TestRequire_Semantics)
- **Rejected**: role comparisons in handlers and tools; a second machine-scope table; storing roles in the database (deferred to v3).
- **Folds**: C-170, C-171.
- **Date and decided by**: not recorded (1.3.0).

#### ADR-0016 `adr-0016-parity-matrix-contract`: The parity matrix is the test contract for who may call what

- **Decision**: A harness calls every REST route and every MCP tool and variant, as each of 49 callers, inside a savepoint. It compares each answer's class with the capability table and the golden files. A route is skipped only when it is listed in `harnessSkips`, with a reason, and a self-test proves the skip answers `5xx`. A new route, tool or caller is not done until the matrix covers it.
- **DESIGN says**: the matrix calls everything except five routes that cannot answer in the harness. Each skip is held to a real route key. The callers include stale-proof, half-signed-in, demoted and connection-token callers. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
- **Code**: the harness is test code: `backend/internal/server/parity_*_test.go`, with `harnessSkips` in `backend/internal/server/parity_bodies_test.go` (writer: confirm the file that declares it).
- **Tests**: (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_RESTSSO) (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPGolden) (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_GoldenAgreesWithCapabilityTable) (test: backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_ReadingChecks)
- **Rejected**: nothing is named. The writer states the context: before this, each audit found rules that only one surface applied.
- **Folds**: C-172.
- **Date and decided by**: not recorded (1.3.0). Writer: cite the skip self-test by its real name (see Findings, F5).

#### ADR-0017 `adr-0017-route-policy-table`: Every route has a recorded class, held by a test and not by the router

- **Decision**: `routePolicy` has one row for each of the 210 chi routes: `public`, `guest`, `session` or `machine(<scopes>)`, plus a step-up mark (`none`, `always` or `conditional`). A walk of the real router fails when a route has no row, a row has no route, or the measured answer differs from the row. At run time a route still admits machine credentials unless it carries `DenyMachineCredentials`. Inverting that default was rejected because it would touch every route group. What changed is that no route can be added without a recorded decision.
- **DESIGN says**: the runtime default stays, and a test now makes every route's class a recorded decision. The MCP mounts, `/oauth/*`, `/.well-known/*` and the SPA are outside the walk. (spec: DESIGN.md, section "Routes: one table of who may call what")
- **Code**: (src: backend/internal/server/route_policy_test.go#routePolicy) (210 rows, counted) (src: backend/internal/middleware/auth.go#DenyMachineCredentials) (src: backend/internal/server/server.go#Server.buildRouter)
- **Tests**: (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts)
- **Rejected**: inverting the runtime default to deny-machine (it would touch every route group); listing routes by age ("predates the rule") instead of by decision.
- **Folds**: C-120.
- **Date and decided by**: not recorded (1.3.0).

#### ADR-0018 `adr-0018-one-request-policy`: One origin guard, one body rule and one error shape for every request

- **Decision**: `originGuard` sits in front of `/api/` and of every MCP route, before authentication. An `Origin` header must be exactly `BASE_URL`'s origin. An unsafe method with no `Origin` must carry `Sec-Fetch-Site` of `same-origin` or `none`, or carry neither header. A refusal is `403 origin_not_allowed`. JSON bodies are strict, and errors use one envelope. Exempt by design: `/oauth/*` and `/.well-known/*`, which read no cookie, and `POST /api/v1/auth/saml/acs`, which is one constant comparison. PATCH has no ETag or `If-Match`.
- **DESIGN says**: a `SameSite=Lax` cookie does not stop a sibling origin on the same site, and the review created an administrator that way. MCP already refused foreign origins and REST did not. (spec: DESIGN.md, section "One request policy") (spec: DESIGN.md, section "What an existing install or script sees")
- **Code**: (src: backend/internal/server/origin_guard.go#originGuard) (src: backend/internal/server/origin_guard.go#newOriginGuard) (src: backend/internal/server/server.go#Server.ProtectMCP)
- **Tests**: (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_Allows) (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_RepeatedOriginIsRefused) (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_NoBaseURLFailsClosed)
- **Rejected**: requiring `Origin` or `Sec-Fetch-Site` on every unsafe request (it refuses only clients that cannot be forged from); a pattern-based exemption list; ETag and `If-Match` concurrency (DESIGN item C-12).
- **Folds**: C-110, C-111, C-112, C-113, C-129.
- **Date and decided by**: not recorded (review C-01, F8).

#### ADR-0019 `adr-0019-settings-one-table`: Every setting key is one row that says who may write it and what the dump shows

- **Decision**: `settingPolicy` has one row per key with two columns. Writer is `session`, `step-up` or `server`. Dump is `shown`, `flag` (a write-only secret, reported as `<key>_set`) or `hidden`. There is no machine writer, and `PATCH /admin/settings` refuses machine credentials outright. A test fails for any `Key*` constant without a row. The same test fails for a secret-looking key that is shown and not on the short exempt list. The dump is an allow-list.
- **DESIGN says**: there are 73 keys: 27 step-up, 3 server and 43 session. These counts match the code. The review ruled on every key a key could still change, and none was ordinary configuration. `audit_retention_days` is step-up because it is the one setting that destroys evidence. (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)")
- **Code**: (src: backend/internal/domain/admin/settings.go#settingPolicy) (src: backend/internal/domain/admin/settings.go#SettingPolicy) (src: backend/internal/domain/admin/settings.go#KnownKeys) (src: backend/internal/domain/admin/settings.go#StepUpKeys)
- **Tests**: (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_EveryKeyConstantIsARow) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_SecretLookingKeysAreFlaggedOrExempt) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_AuthKeysAreStepUp)
- **Rejected**: a second "auth-critical keys" list, which was removed; a machine writer; echoing stored rows that have no table entry.
- **Folds**: C-023, C-091, C-119.
- **Date and decided by**: not recorded (C-04, DE-9, C-20).

#### ADR-0020 `adr-0020-mcp-mirrors-the-person`: MCP does what the person can do on the web, through the same doors, and marks ticket text as untrusted

- **Decision**: Each MCP tool calls the same doors and rules as REST, with the viewer the MCP handler planted (`Via` is `mcp`). A requester's assistant can do what the requester can do on the web, and nothing more. The features with no tool (tags, followers, priority, links, uploads, downloads, audit, administration and others) are "no tool" cells in the capability table. Every string in a tool answer is wrapped as `{"untrusted_text": ...}`, except structural keys whose values the server wrote or can check.
- **DESIGN says**: "MCP mirrors the person" is an owner decision. What MCP does not do is on purpose, so a tool added later is a decision the table records. Ticket text is data, and it is marked as data. (spec: DESIGN.md, section "MCP hardening (1.3.0)")
- **Code**: (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/mcp/untrusted.go#valueRules) (src: backend/internal/mcp/untrusted.go#wrapUntrusted) (src: backend/internal/domain/capability/tools.go#ToolCaps)
- **Tests**: (test: backend/internal/mcp/untrusted_test.go#TestUntrusted_StructuralOnlyWhenTheValueIsTheServers) (test: backend/internal/mcp/untrusted_test.go#TestUntrusted_WrapsAtAnyDepth) (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPToolsListPerCaller)
- **Rejected**: MCP-only rules or a separate permission set; exposing every REST feature as a tool; returning ticket text bare.
- **Folds**: C-154, C-163, C-164, C-165.
- **Date and decided by**: owner decision, 1.3.0 (per DESIGN).

### Batch K3: MCP connections, tickets, events, audit and policy (ADR-0021 to ADR-0028)

#### ADR-0021 `adr-0021-mcp-connections-oauth-pkce`: Assistants connect through OAuth 2.1 authorization code with PKCE, and their tokens work only at `/mcp`

- **Decision**: Any person can connect an AI assistant (owner decision). The person approves each connection in the browser, at a session that passed MFA. Consent is asked every time. The assistant gets its own one-hour access token and a rotating refresh token. Both are opaque and hashed. Both act as the person at the person's current role, at `<issuer>/mcp` only. Every `/api/v1` route answers `401` to them. Only PKCE `S256` is accepted. Redirect URIs must be `https`, loopback `http`, or on the administrator's allow-list, and an unreadable allow-list fails closed.
- **DESIGN says**: (1) Requester API keys were rejected, because they are long-lived secrets copied by hand, and they would go to the least supervised users. (2) Copying the session cookie was rejected, because it is the whole session, with no scope and no name. (3) The shape follows MCP's authorization revision. An MCP-only token is less to lose than a bearer credential for everything. (spec: DESIGN.md, section "MCP connections: OAuth authorization code with PKCE (1.3.0)") (spec: DESIGN.md, section "Why this shape") (spec: DESIGN.md, section "What is supported, and what is not") (spec: DESIGN.md, section "A request with a connection token becomes a viewer")
- **Code**: (src: backend/internal/middleware/connection.go#ConnectionAuth) (src: backend/internal/domain/connection/service.go#Service.Authorize) (src: backend/internal/domain/connection/service.go#Service.Approve) (src: backend/internal/domain/connection/allowlist.go#AllowList.Admits) (src: backend/internal/domain/connection/rules.go#Grantable)
- **Tests**: (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_PlainPKCERefused) (test: backend/internal/server/mcp_connection_test.go#TestConnectionToken_RefusedOnEveryAPIRoute) (test: backend/internal/server/mcp_connection_test.go#TestConnectionAuth_EveryRefusalIsTheSame401) (test: backend/internal/server/oauth_register_test.go#TestRegister_AllowListUnreadableFailsClosed)
- **Rejected**: requester API keys; cookie sharing; client ID metadata documents (an SSRF surface, revisit through `safehttp`); private-use redirect schemes; implicit and password grants; confidential clients; introspection, JAR and PAR; a `403 insufficient_scope` step-up; remembered consent.
- **Folds**: C-130, C-131, C-132, C-133, C-134, C-139, C-140, C-143 (shared with ADR-0014), C-147, C-153.
- **Date and decided by**: owner decision, 1.3.0 (per DESIGN).

#### ADR-0022 `adr-0022-replies-append-only`: Replies are append-only, and a correction is a new reply

- **Decision**: No one can edit or delete a reply, the administrator included. A correction is a new reply. The store has only `CreateReply` and `ListReplies`, and the router has only `POST` and `GET` on `/tickets/{id}/replies` (and `POST` on the guest route).
- **DESIGN says**: append-only by design, decided on #468 (2026-10-13). (spec: DESIGN.md, section "Tickets (v1)")
- **Code**: (src: backend/internal/domain/ticket/store.go#Store) (methods `CreateReply` and `ListReplies`; no update or delete) (src: backend/queries/tickets.sql:187) (src: backend/internal/server/handler_tickets.go#Server.handleAddReply) (src: backend/internal/server/handler_tickets.go#Server.handleListReplies) (the only reply routes in `backend/internal/server/routes.go` are `POST` and `GET`)
- **Tests**: no test pins the absence of an edit or delete route. The writer adds `> [!question] No test pins this.`
- **Rejected**: not named in DESIGN. The writer states only the decision and the issue.
- **Folds**: C-004.
- **Date and decided by**: #468, 2026-10-13 (per DESIGN).

#### ADR-0023 `adr-0023-closed-is-terminal`: Closed is terminal by default, and a requester can never reopen it

- **Decision**: A Closed ticket is an archive. Requesters and guests can only read it. Their one way forward is a follow-up: a new, linked ticket. Staff and administrators cannot reopen it unless `closed_reopen_policy` allows their role. Every way out of Closed (reopen, status change, resolve, resolve as duplicate, MCP `update_ticket_status`) asks one predicate, `ticket.CanForceReopen`, on the locked row. The predicate reads the policy after the row lock is taken.
- **DESIGN says**: decided in #349. The earlier incident (GHSA-2x4f-j4jv-m2cm) was two surfaces each deciding the rule on their own. (spec: DESIGN.md, section "Closed is terminal and read-only")
- **Code**: (src: backend/internal/domain/ticket/ticket.go#CanForceReopen) (src: backend/internal/domain/ticket/service.go#Service.forceReopenGate) (src: backend/internal/domain/ticket/ticket.go#closedRefusal) (src: backend/internal/domain/ticket/ticket.go#lifecycleAllowsReply)
- **Tests**: (test: backend/internal/server/handler_closed_readonly_test.go#TestClosedIsTerminalOverREST) (test: backend/internal/server/handler_closed_mcp_test.go#TestMCP_ClosedIsReadOnlyForRequestersAndTerminalForEveryone)
- **Rejected**: per-handler checks; telling a requester about the setting (a requester gets the `403` they always had). The writer links [[adr-0002-close-skips-transition-check]] as related: `Close` moves a ticket into Closed, and this ADR governs leaving Closed.
- **Folds**: C-006, C-007.
- **Date and decided by**: #349 (per DESIGN); writer: date from the issue or `git log`.

#### ADR-0024 `adr-0024-one-event-transactional-outbox`: One event per ticket per committed transaction, written to the outbox inside that transaction

- **Decision**: A transaction that changes a ticket raises one `notification.Event` for that ticket. The event lists every kind of change, the field-level changes, and the committed state. It is written to the notification outbox by the transaction runner, inside the same transaction, through the third argument of `Atomic.InTx`. A rollback announces nothing, and a commit cannot lose its announcement. Staff fan-out happens later, in the worker, as an all-or-nothing split. A failed lookup retries the whole row and queues nothing.
- **DESIGN says**: the owner's goal: a single event carrying the entire change. A separate announcing `InTx` was rejected, because a producer would have had two ways in, and one of them would not announce. This extends ADR-0003's reasoning from audit to events. (spec: DESIGN.md, section "Ticket Events: One Change, One Event") (spec: DESIGN.md, section "1. One event per ticket per committed transaction") (spec: DESIGN.md, section "3. The outbox write is inside the change's transaction") (spec: DESIGN.md, section "10. Rulings")
- **Code**: (src: backend/internal/domain/ticket/store.go#Atomic) (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx) (src: backend/internal/domain/notification/notification.go#Event) (src: backend/internal/domain/notification/changes.go#Changes) (src: backend/internal/database/outboxstore/outboxstore.go#Store.Split)
- **Tests**: (test: backend/internal/domain/ticket/one_event_test.go#TestOneChange_OneEvent) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_ARolledBackChangeLeavesNoOutboxRow) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_AnOutboxWriteFailureRollsBackTheChange) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestStore_SplitIsAllOrNothing)
- **Rejected**: a separate announcing `InTx`; dispatching after commit on a detached context, which is kept only for two non-ticket producers; mailing the staff found so far when a lookup fails.
- **Folds**: C-177, C-178, C-179, C-180, C-184, C-191, C-198.
- **Date and decided by**: owner goal 2026-10-14; built in #506, merged as #510 (per DESIGN).

#### ADR-0025 `adr-0025-consumer-is-a-channel-row`: A consumer is a channel row, with no shared event log, no ordering and no broker

- **Decision**: The change writes one outbox row per consuming channel. Each row carries its own attempts, its next try and its deletion. There is no shared log that consumers read from their own position, no ordering guarantee between events, no plugin API and no message broker.
- **DESIGN says**: a shared log would still need per-consumer, per-event retry state, which is the outbox again plus a position. A Postgres sequence is assigned at insert and not at commit, so a reader at 105 can miss 104. (spec: DESIGN.md, section "4. A consumer is still a channel row (no shared log with positions)") (spec: DESIGN.md, section "8. Out of scope (not built)")
- **Code**: (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx) (src: backend/internal/database/outboxstore/outboxstore.go#Store.Split)
- **Tests**: (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_WritesOneRowPerCarryingChannelWithTheChange)
- **Rejected**: a shared log with consumer positions; ordering between events; a broker.
- **Folds**: C-181, C-182, C-183.
- **Date and decided by**: not recorded beyond #506.

#### ADR-0026 `adr-0026-audit-access-retention-provenance`: The audit log is for administrators only, shown through an allow-list, kept forever by default, and stamped with its door by the store

- **Decision**: `GET /api/v1/admin/audit` is administrators only, for every credential. An administrator's key needs `audit:read`, which no staff key can hold. Diffs pass through an allow-list (`audit.Redact`). Free text and undecided fields are left out, and secret-named fields show as `[redacted]`. Retention is opt-in (`audit_retention_days`, a step-up setting). Unset, zero, negative or unreadable means keep forever, and the sweep hard-deletes with no archive. The store fills `via`, `credential_kind` and `credential_id` from the request's provenance on every write. An entry with no provenance is stored with nulls, never as `system`.
- **DESIGN says**: the owner ruled on 2026-11-03 that staff see ticket history but not the whole log. The view is built not to display PII or regulated data. A 365-day default would delete a year of history the day after an upgrade, which breaks "existing behaviour must not change", and an audit log cannot be rebuilt. The store fills provenance, so no writer can forget it. (spec: DESIGN.md, section "Admin-Wide Audit View") (spec: DESIGN.md, section "MCP hardening (1.3.0)") (spec: DESIGN.md, section "Decisions taken without the owner")
- **Code**: (src: backend/internal/domain/audit/audit.go#Redact) (src: backend/internal/domain/audit/provenance.go#Provenance) (src: backend/internal/database/auditstore/auditstore.go#Store.Create) (src: backend/internal/database/auditstore/auditstore.go#Store.DeleteOlderThan) (src: backend/cmd/server/auditretention.go#runAuditRetention) (src: backend/internal/domain/admin/service.go#Service.AuditRetentionDays)
- **Tests**: (test: backend/internal/domain/audit/audit_redact_test.go#TestRedact_FreeTextAndUndecidedFieldsAreLeftOut) (test: backend/cmd/server/auditretention_test.go#TestRunAuditRetention_NeverPurgesWhenRetentionIsForever) (test: backend/internal/domain/audit/provenance_test.go#TestProvenance_ContextRoundTrip) (test: backend/internal/server/parity_gaps_test.go#TestParityMatrix_TheAuditMaskIsSeen)
- **Rejected**: showing the log to staff (open in the 1.3.0 betas, removed); a placeholder for a hidden subject; a default retention period; an archive table; recording a missing provenance as `system`.
- **Folds**: C-010, C-011, C-012, C-053, C-105, C-167.
- **Date and decided by**: owner, 2026-11-03 (access); provenance 1.3.0 (migration 000075).

#### ADR-0027 `adr-0027-outbound-address-checks`: Webhook targets are checked at connect time, and identity-provider URLs are not

- **Decision**: Outbound webhook requests use `safehttp`. The dialer resolves the host, checks every resolved address against a closed list of internal and special ranges, and dials the checked address. This refuses an internal hostname, a redirect to an internal address, and DNS rebinding. The client follows no redirects and ignores proxy variables. Ports are not restricted. The SAML metadata and OIDC issuer URLs are deliberately not address-checked. They are restricted by who may set them: a step-up administrator.
- **DESIGN says**: the range list is closed and cannot be complete (an operator's own NAT64 `/96`, ISATAP). A stored delivery error class tells the administrator whether a host and port answered, and that is accepted, because only an administrator configures a hook. A self-hosted identity provider on a private network is a normal topology. (spec: DESIGN.md, section "Other protections")
- **Code**: (src: backend/internal/safehttp/safehttp.go#Client) (src: backend/internal/safehttp/safehttp.go#guard.guardedDial) (src: backend/internal/safehttp/safehttp.go#checkIP) (src: backend/internal/safehttp/safehttp.go#ValidateURLContext)
- **Tests**: (test: backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_DialsTheVettedAddressNotTheName) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_EveryResolvedAddressIsChecked) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestClient_DoesNotFollowRedirects) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestCheckIP_RefusesTheC15Ranges)
- **Rejected**: checking only at save time (rebinding); restricting ports; address-checking identity-provider URLs; refusing all of `2001::/23`.
- **Folds**: C-108, C-109.
- **Date and decided by**: not recorded (C-15 for the extra ranges).

#### ADR-0028 `adr-0028-no-breaking-changes`: Existing behaviour does not change; a security fix that must break it is recorded as a breaking change

- **Decision**: A change keeps existing behaviour and existing tests. A new setting defaults to what the release before did. An absent key reads as the old behaviour. A migration does not change what an operator sees. When a security fix has to change a published answer, it is made on purpose and listed under "Breaking changes" in the release's upgrade notes. It is not deferred to a major version. Removal is deprecated first and removed in a separate commit.
- **Sources say**: `.claude/CLAUDE.md` states the rule and gives no exception. DESIGN applies the rule to audit retention. DESIGN records the 404-for-unseen-ticket change as a deliberate breaking change in a beta bug-fix branch. The 1.3.0 upgrade notes open with a "Breaking changes (read first)" list. (doc: .claude/CLAUDE.md, section "No breaking changes") (spec: DESIGN.md, section "MCP Interface") (spec: DESIGN.md, section "Admin-Wide Audit View") (doc: docs/upgrade-notes-1.3.0.md, section "Breaking changes (read first)")
- **Code**: (src: backend/internal/server/ticket_access.go#ticketNotFound) (the deliberate exception that DESIGN names)
- **Tests**: none pins the policy. The writer adds `> [!question] No test pins this.`
- **Rejected**: deferring a security-driven contract change to a major version (DESIGN, "MCP Interface"); a 365-day audit default (DESIGN, "Admin-Wide Audit View").
- **Folds**: C-022, C-103.
- **Date and decided by**: not recorded. The writer must not invent the exception rule. State what CLAUDE.md says and what DESIGN and the upgrade notes do, and flag the gap (Findings, F7).

### Writer batches and the sources each must read

Every writer reads [[conventions]], [[template-adr]], ADR-0001 and ADR-0004 (as worked examples), this note, and the CLAUDE.md section "Recorded architecture decisions". Each writer writes eight ADR notes, adds eight rows to [[note-inventory]], and adds eight rows to [[moc-decisions]]. `code_sources` lists the files under "Code" above, and `design_sections` lists the exact headings under "DESIGN says".

| Batch | ADRs | DESIGN.md headings to read in full | Code and other files to read |
|---|---|---|---|
| K1 | 0005 to 0012 | "Authentication Methods"; "Forgot password (#451)"; "Passkeys (WebAuthn)" (the audit sentences only); "Credential Scopes" (the detached-audit paragraph); "Guest Submission (Optional, Off by Default)" (the first paragraph); "Rate limits (#621)"; "Fresh proof for actions that make credentials (C-02)"; "A credential's life follows its owner's (C-03, F5)"; "Webhooks (C-08, DE-7, C-15)"; "Rate limits and client addresses (C-05)"; "First-run setup and signup links (C-16, C-17)"; "Connections die with the owner's authority, and with recovery"; "MCP connections: OAuth authorization code with PKCE (1.3.0)" (the token formats table only) | `.claude/CLAUDE.md` ("Recorded architecture decisions", the fifth bullet); `backend/internal/domain/user/service.go`, `user.go`; `backend/internal/domain/user/audit_test.go`; `backend/internal/server/handler_admin_users_audit_test.go`; `backend/internal/database/sessionstore/sessionstore.go`; `backend/queries/sessions.sql`, `backend/queries/users.sql`; `backend/internal/middleware/auth.go`, `reauth.go`, `actorlimit.go`, `ratelimit.go`; `backend/internal/database/userstore/session_epoch_test.go`, `factor_epoch_race_test.go`, `key_lifecycle_test.go`, `connection_lifecycle_test.go`; `backend/internal/database/authstore/authstore.go`; `backend/internal/domain/auth/apikey.go`, `oauth.go`, `jwtsecret.go`, `jwtsecret_test.go`, `session.go`; `backend/internal/domain/connection/rules.go`; `backend/internal/domain/ticket/guesttoken.go`; `backend/internal/domain/passwordreset/service.go`; `backend/internal/domain/registration/service.go`; `backend/internal/ratelimit/ratelimit.go`; `backend/internal/database/ratelimitstore/store_test.go`; `backend/internal/server/stepup_reauth_test.go`, `handler_ratelimit_durable_test.go` |
| K2 | 0013 to 0020 | "One rule per question: the viewer layer (1.3.0)"; "The capability table and the parity matrix (1.3.0)"; "Routes: one table of who may call what"; "One request policy"; "What an existing install or script sees"; "Settings: one table (C-04, DE-9, C-20)"; "MCP hardening (1.3.0)"; "Redirect URIs" | `backend/internal/domain/viewer/viewer.go`, `viewer_test.go`; `backend/internal/middleware/viewer.go`; `backend/internal/domain/capability/` (`capability.go`, `caps.go`, `table.go`, `exceptions.go`, `twins.go`, `tools.go`, `capability_test.go`); `backend/internal/domain/ticket/create_rules.go`, `reply_rules.go`, `visibility.go`, `visibility_test.go`; `backend/internal/server/doors.go`, `server.go` (`ProtectMCP`, `buildRouter`), `origin_guard.go`, `origin_guard_test.go`, `route_policy_test.go`, `handler_sweep_static_test.go`, `viewer_test.go`, `parity_rest_test.go`, `parity_mcp_test.go`, `parity_leakguard_test.go`, `parity_harness_selftest_test.go`; `backend/internal/domain/admin/settings.go`, `settings_policy_test.go`; `backend/internal/mcp/untrusted.go`, `untrusted_test.go`; `backend/internal/domain/connection/allowlist.go` |
| K3 | 0021 to 0028 | "MCP connections: OAuth authorization code with PKCE (1.3.0)", "Why this shape", "What is supported, and what is not", "Redirect URIs", "A request with a connection token becomes a viewer"; "Tickets (v1)"; "Closed is terminal and read-only"; "Ticket Events: One Change, One Event", "1. One event per ticket per committed transaction", "3. The outbox write is inside the change's transaction", "4. A consumer is still a channel row (no shared log with positions)", "8. Out of scope (not built)", "10. Rulings"; "Admin-Wide Audit View"; "Decisions taken without the owner" (the Audit Log item); "MCP hardening (1.3.0)" (the "Who did it, through what" paragraph); "Other protections"; "MCP Interface" (the 404 paragraph) | `backend/internal/middleware/connection.go`; `backend/internal/domain/connection/service.go`, `allowlist.go`, `rules.go`; `backend/internal/server/oauth_authorize_test.go`, `oauth_register_test.go`, `mcp_connection_test.go`; `backend/internal/domain/ticket/store.go`, `ticket.go`, `service.go` (`forceReopenGate`); `backend/queries/tickets.sql`; `backend/internal/server/routes.go`, `handler_closed_readonly_test.go`, `handler_closed_mcp_test.go`, `ticket_access.go`; `backend/internal/database/txrunner/txrunner.go`; `backend/internal/database/outboxstore/outboxstore.go`, `txrunner_outbox_test.go`; `backend/internal/domain/notification/notification.go`, `changes.go`; `backend/internal/domain/ticket/one_event_test.go`; `backend/internal/domain/audit/audit.go`, `provenance.go`, `audit_redact_test.go`; `backend/internal/database/auditstore/auditstore.go`; `backend/cmd/server/auditretention.go`, `auditretention_test.go`; `backend/internal/safehttp/safehttp.go`, `safehttp_ranges_test.go`; `.claude/CLAUDE.md` ("No breaking changes"); `docs/upgrade-notes-1.3.0.md` ("Breaking changes (read first)") |

After writing, Opus checks each ADR against its DESIGN headings (plan, phase K) before review.

## Classification of all 204 candidates

Key: **ADR-NNNN** means the row is folded into that ADR. **ch:** means the feature chapter (or other note) that states it. **drop** means it gets no note of its own, with the reason given. Rows that are already ADR-0004 point there.

| ID | Outcome | Note or reason |
|---|---|---|
| C-001 | ch: [[plugins-stub]] | also stated in [[product-and-scope]] |
| C-002 | ch: [[cti-classification]] | the catalogue levels for guests and for registered users (#711) |
| C-003 | ch: [[post-upgrade-wizard]] | |
| C-004 | ADR-0022 | |
| C-005 | ch: [[ticket-model-and-statuses]] | source channel and phone |
| C-006 | ADR-0023 | |
| C-007 | ADR-0023 | also stated in [[guest-access]] |
| C-008 | ch: [[requester-view-and-visibility]] | |
| C-009 | ch: [[followers-and-activity]] | |
| C-010 | ADR-0026 | |
| C-011 | ADR-0026 | |
| C-012 | ADR-0026 | |
| C-013 | ch: [[ticket-search]] | |
| C-014 | ch: [[ticket-list-views-and-filters]] | |
| C-015 | ch: [[ticket-list-views-and-filters]] | |
| C-016 | ch: [[ticket-list-views-and-filters]] | |
| C-017 | ch: [[ticket-list-views-and-filters]] | |
| C-018 | ch: [[ticket-list-views-and-filters]] | |
| C-019 | ch: [[ticket-list-views-and-filters]] | |
| C-020 | ch: [[ticket-list-views-and-filters]] | also stated in [[groups-and-scope]] |
| C-021 | ch: [[ticket-list-views-and-filters]] | |
| C-022 | ADR-0028 | as an example of "an absent key reads as the old behaviour"; the detail stays in [[ticket-list-views-and-filters]] |
| C-023 | ADR-0019 | an example row; the detail stays in [[ticket-list-views-and-filters]] |
| C-024 | ch: [[ticket-list-views-and-filters]] | also stated in [[mcp-tools]] |
| C-025 | ch: [[ticket-list-views-and-filters]] | |
| C-026 | ch: [[ticket-list-views-and-filters]] | |
| C-027 | ch: [[ticket-list-views-and-filters]] | |
| C-028 | ch: [[ticket-list-views-and-filters]] | |
| C-029 | ch: [[ticket-list-views-and-filters]] | |
| C-030 | ch: [[ticket-list-views-and-filters]] | |
| C-031 | ch: [[dashboard]] | |
| C-032 | ch: [[dashboard]] | |
| C-033 | ch: [[dashboard]] | |
| C-034 | ch: [[dashboard]] | |
| C-035 | ch: [[dashboard]] | |
| C-036 | ch: [[dashboard]] | the same definition is used by [[kpi-reports]] |
| C-037 | ch: [[dashboard]] | |
| C-038 | ch: [[dashboard]] | |
| C-039 | ch: [[kpi-reports]] | |
| C-040 | ch: [[kpi-reports]] | |
| C-041 | ch: [[kpi-reports]] | |
| C-042 | ch: [[kpi-reports]] | |
| C-043 | ch: [[kpi-reports]] | |
| C-044 | ch: [[kpi-reports]] | |
| C-045 | ch: [[kpi-reports]] | |
| C-046 | ch: [[kpi-reports]] | |
| C-047 | ch: [[kpi-reports]] | |
| C-048 | ch: [[oauth-clients-and-service-users]] | |
| C-049 | ch: [[oauth-clients-and-service-users]] | |
| C-050 | ch: [[appearance-dark-mode]] | |
| C-051 | ch: [[settings-shell-and-drafts]] | the heading itself, not a decision |
| C-052 | ch: [[settings-shell-and-drafts]] | |
| C-053 | ADR-0026 | |
| C-054 | ch: [[settings-shell-and-drafts]] | |
| C-055 | ch: [[settings-shell-and-drafts]] | |
| C-056 | ch: [[settings-shell-and-drafts]] | |
| C-057 | ch: [[settings-shell-and-drafts]] | |
| C-058 | ch: [[settings-shell-and-drafts]] | |
| C-059 | ch: [[settings-shell-and-drafts]] | |
| C-060 | ch: [[settings-shell-and-drafts]] | |
| C-061 | ch: [[settings-shell-and-drafts]] | |
| C-062 | ch: [[settings-shell-and-drafts]] | |
| C-063 | ch: [[routing-and-guards]] | |
| C-064 | ch: [[settings-shell-and-drafts]] | |
| C-065 | ch: [[settings-shell-and-drafts]] | |
| C-066 | ch: [[settings-shell-and-drafts]] | also stated in [[branding-and-site-icon]] |
| C-067 | ch: [[settings-shell-and-drafts]] | |
| C-068 | ch: [[settings-shell-and-drafts]] | |
| C-069 | ch: [[settings-shell-and-drafts]] | |
| C-070 | drop | build order for issues that are merged; it says nothing to a rebuilder |
| C-071 | ch: [[settings-shell-and-drafts]] | |
| C-072 | ch: [[settings-shell-and-drafts]] | |
| C-073 | ch: [[sessions-and-jwt]] | mentioned in ADR-0006 |
| C-074 | ch: [[local-auth-and-passwords]] | |
| C-075 | ch: [[local-auth-and-passwords]] | |
| C-076 | ch: [[passkeys]] | first in line for an ADR (see above) |
| C-077 | ch: [[passkeys]] | |
| C-078 | ch: [[passkeys]] | |
| C-079 | ch: [[passkeys]] | first in line for an ADR (see above) |
| C-080 | ch: [[passkeys]] | |
| C-081 | ch: [[passkey-required-roles]] | |
| C-082 | ch: [[saml]] | |
| C-083 | ch: [[saml]] | |
| C-084 | ch: [[idp-lockout-guard]] | |
| C-085 | ch: [[idp-lockout-guard]] | |
| C-086 | ch: [[idp-lockout-guard]] | |
| C-087 | ch: [[idp-lockout-guard]] | also listed in [[accepted-risks]] |
| C-088 | ADR-0004 | [[adr-0004-attachments-download-only]]; the guest part is stated in [[guest-access]] |
| C-089 | ch: [[attachment-upload-and-storage]] | |
| C-090 | ch: [[attachment-upload-and-storage]] | |
| C-091 | ADR-0019 | an example row; the detail stays in [[attachment-upload-and-storage]] |
| C-092 | ch: [[attachment-scanning]] | first in line for an ADR (see above) |
| C-093 | ch: [[attachment-scanning]] | |
| C-094 | ADR-0004 | [[adr-0004-attachments-download-only]] |
| C-095 | ADR-0004 | [[adr-0004-attachments-download-only]] |
| C-096 | ch: [[attachment-upload-and-storage]] | |
| C-097 | ch: [[attachment-reputation]] | |
| C-098 | ch: [[attachment-reputation]] | |
| C-099 | ch: [[attachment-reputation]] | |
| C-100 | ch: [[mcp-connections]] | also stated in [[oauth-and-well-known]] |
| C-101 | ch: [[mcp-connections]] | |
| C-102 | ch: [[mcp-server]] | |
| C-103 | ADR-0028 | |
| C-104 | ADR-0012 | |
| C-105 | ADR-0026 | also stated in [[auth-methods-and-scopes]] |
| C-106 | ch: [[api-keys]] | |
| C-107 | ch: [[webhooks]] | |
| C-108 | ADR-0027 | |
| C-109 | ADR-0027 | |
| C-110 | ADR-0018 | |
| C-111 | ADR-0018 | |
| C-112 | ADR-0018 | |
| C-113 | ADR-0018 | |
| C-114 | ch: [[branding-and-site-icon]] | |
| C-115 | ADR-0010 | |
| C-116 | ADR-0009 | |
| C-117 | ADR-0009 | |
| C-118 | ch: [[appearance-dark-mode]] | |
| C-119 | ADR-0019 | |
| C-120 | ADR-0017 | |
| C-121 | ADR-0010 | the detail stays in [[webhooks]] |
| C-122 | ADR-0010 | the detail stays in [[webhooks]] |
| C-123 | ch: [[oauth-clients-and-service-users]] | |
| C-124 | ADR-0011 | |
| C-125 | ADR-0011 | |
| C-126 | ch: [[setup-and-first-run]] | |
| C-127 | ADR-0008 | |
| C-128 | ch: [[saml]] | |
| C-129 | ADR-0018 | |
| C-130 | ADR-0021 | |
| C-131 | ADR-0021 | |
| C-132 | ADR-0021 | |
| C-133 | ADR-0021 | |
| C-134 | ADR-0021 | |
| C-135 | ch: [[mcp-connections]] | |
| C-136 | ch: [[mcp-connections]] | also listed in [[accepted-risks]] |
| C-137 | ch: [[mcp-connections]] | also stated in [[oauth-and-well-known]] |
| C-138 | ch: [[mcp-connections]] | |
| C-139 | ADR-0021 | |
| C-140 | ADR-0021 | |
| C-141 | ch: [[mcp-connections]] | the detail of C-140 |
| C-142 | ch: [[mcp-connections]] | the detail of C-140 |
| C-143 | ADR-0021 | also an example in ADR-0014 |
| C-144 | ch: [[mcp-connections]] | |
| C-145 | ch: [[mcp-connections]] | |
| C-146 | ch: [[mcp-connections]] | |
| C-147 | ADR-0021 | |
| C-148 | ch: [[mcp-connections]] | |
| C-149 | ch: [[mcp-connections]] | |
| C-150 | ch: [[mcp-connections]] | |
| C-151 | ch: [[mcp-connections]] | |
| C-152 | ADR-0008 | |
| C-153 | ADR-0021 | |
| C-154 | ADR-0020 | |
| C-155 | ADR-0009 | |
| C-156 | ADR-0007 | |
| C-157 | ADR-0007 | also listed in [[accepted-risks]] |
| C-158 | ADR-0013 | |
| C-159 | ADR-0014 | |
| C-160 | ADR-0013 | |
| C-161 | ADR-0013 | |
| C-162 | ADR-0013 | |
| C-163 | ADR-0020 | |
| C-164 | ADR-0020 | |
| C-165 | ADR-0020 | |
| C-166 | ch: [[mcp-tools]] | |
| C-167 | ADR-0026 | |
| C-168 | ch: [[mcp-server]] | |
| C-169 | ch: [[mcp-server]] | |
| C-170 | ADR-0015 | |
| C-171 | ADR-0015 | |
| C-172 | ADR-0016 | |
| C-173 | ch: [[notifications-and-email]] | |
| C-174 | ch: [[notifications-and-email]] | |
| C-175 | ch: [[transactions-and-atomic]] | the deadlock-retry scope (`dbretry`); the `unlock` command is not retried |
| C-176 | ch: [[notifications-and-email]] | |
| C-177 | ADR-0024 | |
| C-178 | ADR-0024 | |
| C-179 | ADR-0024 | |
| C-180 | ADR-0024 | |
| C-181 | ADR-0025 | |
| C-182 | ADR-0025 | |
| C-183 | ADR-0025 | |
| C-184 | ADR-0024 | a duplicate of C-178 (the ruling restates it) |
| C-185 | ch: [[events-and-outbox]] | |
| C-186 | ch: [[webhooks]] | |
| C-187 | ch: [[webhook-payloads]] | |
| C-188 | ch: [[events-and-outbox]] | also stated in [[ticket-lifecycle]] |
| C-189 | ch: [[webhooks]] | |
| C-190 | ch: [[webhook-payloads]] | |
| C-191 | ADR-0024 | |
| C-192 | drop | build order for merged PRs; it says nothing to a rebuilder |
| C-193 | ch: [[webhooks]] | |
| C-194 | ch: [[notifications-and-email]] | |
| C-195 | ch: [[webhook-payloads]] | |
| C-196 | ch: [[events-and-outbox]] | |
| C-197 | ch: [[webhooks]] | |
| C-198 | ADR-0024 | |
| C-199 | ch: [[events-and-outbox]] | |
| C-200 | ch: [[events-and-outbox]] | |
| C-201 | ch: [[canned-responses]] | |
| C-202 | ch: [[canned-responses]] | deferred to v3; stated as scope, not built |
| C-203 | ch: [[canned-responses]] | deferred; stated as scope |
| C-204 | ch: [[canned-responses]] | not planned; stated as scope |

Tally: 67 rows fold into the 24 new ADRs, 3 rows are ADR-0004, 132 rows are covered by a chapter or another note, and 2 rows are dropped. Total: 204.

## Findings for the owner

These are contradictions or stale claims that the triage found. They are recorded here and not fixed. Each item says where the claim is and what is true at `verified_at`.

| # | Where | The claim | What is true at `verified_at` |
|---|---|---|---|
| F1 | `backend/internal/server/server.go`, the comment above `Server.ProtectMCP`; `.claude/CLAUDE.md`, "Recorded architecture decisions", the first bullet | "140 distinct methods across the eleven services"; "~280 method signatures"; "the three fields below that ARE interfaces". | `Server` has 14 concrete `*Service` fields. A text grep finds about 255 distinct service-method calls. Eleven fields are interface-typed, not three. ADR-0001 already records this and does not decide it. |
| F2 | `backend/internal/domain/ticket/service.go`, the doc comment on `Service.Close` | "Used by the auto-close scheduler"; "The scheduler passes SystemActor". | The scheduler in `backend/cmd/server/main.go` calls `Service.AutoClose`, which calls the unexported `close`. The only production caller of `Close` is `handleCloseTicket` (`backend/internal/server/handler_tickets.go`). The CLAUDE.md reason ("the auto-close scheduler has no actor") is still true of `close` and `AutoClose`, but not of the exported `Close`. |
| F3 | `.claude/CLAUDE.md`, "Recorded architecture decisions", the third bullet | "`ticket.Atomic` takes both a `Store` and an `audit.Store`." | `ticket.Atomic` is an interface. Its `InTx` callback receives `(Store, audit.Store, *notification.Changes)`, and the third argument (the event collector, #506) is not mentioned. DESIGN "3. The outbox write is inside the change's transaction" states the full signature correctly. |
| F4 | [[moc-decisions]], [[adr-candidates]], ADR-0001 to ADR-0004 | "The four decisions in `.claude/CLAUDE.md`". | `.claude/CLAUDE.md` at `verified_at` lists five decisions. The fifth is that `user.Service.writeAuditEntry` is not transactional, on purpose. It is ADR-0005 here. The `.claude/CLAUDE.md` on `main` (the owner's usual checkout) still has four, so the two branches differ. |
| F5 | DESIGN.md, "The capability table and the parity matrix (1.3.0)"; a comment in `backend/internal/server/parity_bodies_test.go` | Skips are held by `TestParityHarness_EverySkipIsAKeyWithAReason`. | No test function has that name. The check is the helper `parityHarnessEverySkipIsARealKeyThatAnswers5xx`, which runs as the subtest `EverySkipIsARealKeyThatAnswers5xx` of `TestParityHarness_ReadingChecks` (`backend/internal/server/parity_harness_selftest_test.go`). |
| F6 | DESIGN.md, "Passkeys (WebAuthn)", the first paragraph | "A second factor alongside TOTP, and later an alternative to the password itself". | The same paragraph and the end of the section say passwordless sign-in is not built, and a passkey is asserted after the password, never instead of it. The opening sentence reads as if passwordless sign-in exists. |
| F7 | `.claude/CLAUDE.md`, "No breaking changes" | "Existing behavior must not change", with no exception. | DESIGN "MCP Interface" records a deliberate breaking REST change (`404` instead of `403` for a ticket the caller may not see, #174) made in a beta. `docs/upgrade-notes-1.3.0.md` opens with a long "Breaking changes (read first)" section. In practice the rule is "do not break, unless a security fix requires it and the break is in the upgrade notes", and CLAUDE.md does not say so. ADR-0028 must not invent the exception. |
| F8 | `.claude/CLAUDE.md`, "Project layout" | `backend/internal/` holds `config`, `database`, `dbgen`, `domain`, `mcp`, `middleware`, `server`. | It also holds `antivirus`, `apierr`, `ratelimit`, `reputation`, `safehttp`, `testutil`, `ui`, `updatecheck` and `version`. |
| F9 | DESIGN.md, "A request with a connection token becomes a viewer" and "Rate limits (#621)" | The machine bucket is named `user:<id>:machine` in one heading and `actor:user:<user id>:machine` in the other. | The stored key is `actor:` (the limiter's name) plus `user:<id>:machine` (`Limiter.storeKey` and `actorBucket`). Both describe the same bucket, but the spelling differs. This is minor. |
| F10 | Plan section 2.4 (`handbook-plan.md`) | The founding ADRs from `docs/design-questions.md` would have status "Accepted (founding)". | The A1 owner rule overrides this: every ADR is Proposed. The plan text was not updated. The founding ADRs are not part of K1 to K3 (see "How the 24 were chosen"). |

Not checked: DESIGN's count of 63 `Exceptions` and 49 parity callers. Those lists are built by helper functions, so counting them needs a test run, not a grep. The counts that were checked and match the code: 101 capabilities, 210 `routePolicy` rows, 73 settings keys (27 step-up, 3 server, 43 session).
