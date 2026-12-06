---
title: "Review: data-identity-and-sessions (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: data-identity-and-sessions (recheck)

Second-pass accuracy review of [[data-identity-and-sessions]] at the pinned commit, after the fixes
for the first review ([[data-identity-and-sessions-review]]). Zero-tolerance area (data model, with
security notes).

## Summary verdict

**PASS.** No WRONG claim. Both WRONG claims of the first review are fixed and the new text is true:
the passkey deletion paths now describe `RemoveUserPasskey` on both paths, and the diagram edge to
`sessions` is `|o`. Rule 15 names the two session-ending calls that do not move the epoch. The two
claims the first review could not verify were traced this time and are true. One sentence is
incomplete (claim 9).

Counts: 112 claims checked (56 column rows, 29 rules, 27 others), 0 wrong, 1 imprecise,
0 unverifiable.

Method: scratch database `hb_rev2_scratch` built from all 75 up files, dropped at the end of the
run. The six column tables were parsed and compared by script with `pg_attribute` and `pg_attrdef`
(type, null, default, and that the introducing migration names the column): 56 rows, no
difference, no column missing. 47 cited migration and query lines opened. Constants and callers
read in `domain/user/service.go`, `domain/auth/session.go`, `sessionstore.go`,
`cmd/server/main.go`, `handler_auth.go`, `handler_passkeys.go`.

## First-round findings

| First-round claim | Fix asked | State now | Is the fix true? |
|---|---|---|---|
| 7: `users \|\|--o{ sessions` (WRONG) | `\|o` | fixed | yes: `sessions.user_id` is nullable |
| 13: owner deletes a passkey with `DeleteWebAuthnCredential` (WRONG) | describe `RemoveUserPasskey` on both paths | rewritten | yes: `RemoveOwnPasskey` calls `store.RemovePasskey(ctx, userID, passkeyID, keepSessionID, false, nil)` (`service.go:1554`); `AdminRemovePasskey` passes `"", true, actorID` (`service.go:1527`). In `webauthn.sql` lines 57 to 112 the `ended` CTE deletes every session but `keep_session`, and the `bumped`, `connections` and `pending` CTEs run only when `end_connections` is true. `DeleteWebAuthnCredential` has no caller outside tests and generated code |
| 22: rule 15 "Every statement" | "Every recovery statement", and name the exceptions | done | yes: exactly 11 statements contain `session_epoch + 1` (`users.sql` lines 122, 161, 367, 403, 462, 676, 719, 740; `password_reset.sql:46`; `webauthn.sql:97`; `oauth_connections.sql:238`), and the list in the rule has 11 entries. `DeleteSessionsForUser` moves nothing |
| 32: cookie "signed and encrypted" | soften unless a block key is always passed | now: "production always passes a block key from `auth.DeriveSessionKeys`, and `sessionstore.New` encrypts only when one is given" | yes: `main.go:432` derives `sessionHashKey, sessionBlockKey`; `main.go:445` passes both; `sessionstore.New` builds `securecookie.CodecsFromPairs(hashKey, blockKey)` |
| 19: handover hash is of the signed input (was UNVERIFIABLE) | none | unchanged | now verified TRUE: the store comment says callers must pass `header.payload`; the interface names the argument `signedInput` (`server.go:775`); the store hashes the string with SHA-256 |
| Lifecycle "four paths" | "five paths" | fixed | yes: setup, signup, administrator, OAuth client, first SAML or OIDC sign-in |
| Gap: unused `DeleteWebAuthnCredential` | add an Open question | added | yes |

## Claims (new sample)

| # | Claim | Where | Verdict | Evidence |
|---|---|---|---|---|
| 1 | 56 column rows: type, null, default, introducing migration | six tables | TRUE (56 of 56) | script diff against the catalogue |
| 2 | `users` has three indexes besides its primary key: `users_email_key`, `users_oidc_subject_idx` (unique, partial), `users_saml_subject_idx` (not unique, partial); `users_email_idx` was dropped by `000021` | users | TRUE | `pg_indexes` lists exactly those four; `000017:4`; `000021:40` |
| 3 | The eleven "foreign keys that point here" with their actions | users | TRUE | `pg_constraint`; the cited lines `000001` 66, 119, 164, 217, 266, `000050:15`, `000041:43`, `000008:6` |
| 4 | `users_service_account_inert` text | users | TRUE | `000041` lines 10 to 17 |
| 5 | `000041` service user address `oauth-<client id>@service-account.invalid` | users | TRUE | `000041:27` |
| 6 | `users.sql` holds 55 named queries | users | TRUE | counted |
| 7 | `ReleaseDeletedUserEmail`, `RestoreUser` with no caller outside tests | users lifecycle | TRUE | `users.sql:920`; `userstore.Store.Restore` has no non-test caller (the `Restore` at `tag/service.go:76` is the tag store's) |
| 8 | The last-administrator guard is in three statements | users | TRUE | `users.sql` lines 287, 391, 428; the store method is `SetRoleUnlessLastAdmin`, the query `SetUserRoleUnlessLastAdmin` |
| 9 | "`000072` deletes API keys of deleted or disabled owners" | users, data migrations | IMPRECISE (minor) | `000072` line 23 also deletes the keys of owners whose role is `user`: `u.deleted_at IS NOT NULL OR u.disabled OR u.role = 'user'`. [[migration-history]] has all three |
| 10 | Session lifetimes: 7 days, 10 minutes, 5 minutes, 15 minutes | sessions lifecycle | TRUE | `MaxAge: 86400 * 7`; `PreLoginWindow`, `MFACodeWindow`, `MFAEnrolWindow` |
| 11 | `GetSession`: unexpired, and for a session with a user: not disabled, not deleted, not a service account, epoch equal | Rules 12 and 13 | TRUE | `sessions.sql` lines 1 to 10; a session with no user loads |
| 12 | The hourly expiry sweep | sessions lifecycle | TRUE | `time.NewTicker(time.Hour)`, `sessionStore.DeleteExpired` in `main.go` |
| 13 | The 17 fields of `auth.SessionData` and their Go types | payload | TRUE | struct read; 17 fields, same names and types |
| 14 | `SessionDataKey` is `"session"`; `gob.Register(auth.SessionData{})` | payload | TRUE | `session.go:162`, `main.go:429` |
| 15 | Session id: 32 random bytes, unpadded base64url | Rule 21 | TRUE | `sessionIDBytes = 32`, `base64.RawURLEncoding` |
| 16 | TOTP budget 5, lock 15 minutes; bcrypt cost 12; password 8 to 72 bytes | Rules 19 and 20 | TRUE | constants in `domain/user/service.go` |
| 17 | Pending registration 24 hours; reset link 30 minutes | Rules 23 and 24 | TRUE | `tokenTTL`, `TokenTTL` |
| 18 | A repeat signup keeps the row id and clears `token` and `token_hash` | pending_registrations, edge case 17 | TRUE | `UpsertPendingRegistration`: `ON CONFLICT (lower(email)) DO UPDATE SET token = NULL, token_hash = NULL, expires_at, created_at` |
| 19 | The delete error after `Verify` is discarded | pending_registrations lifecycle | TRUE | `registration/service.go` lines 280 to 282 |
| 20 | "swept after expiry" in the domain comment, and no sweep exists | Open questions | TRUE | `registration/service.go:21`; no query deletes by `expires_at` |
| 21 | `SpendSAMLHandover` purges rows older than one day first; the cookie lives 5 minutes | spent_saml_handovers | TRUE | `sessions.sql` lines 99 to 111; `sessionstore.go:296` |
| 22 | `DeleteForUser` is called from `handler_passkeys.go` without an epoch move | Open question 4 | TRUE | `handler_passkeys.go:417`; also four calls in `handler_admin_users.go` |
| 23 | The cited tests | Rules, Edge cases, Tests | TRUE by name | every `(test: ...)` citation and every name under "Tests that pin it" was looked up by script; all exist |

## Gaps

- `sessions.data` is "a gob encoding of a map". The key and value types of that map
  (gorilla/sessions' `map[interface{}]interface{}`) are still not stated. A rebuilder who uses the
  same library gets it for free; one who does not must guess.

## Diagram check

- `erDiagram`: three edges, all match the foreign keys and nullability.
- Session `stateDiagram-v2`: matches `UpsertSession`, `GetSession`, `DeleteExpiredSessions`. The
  "Refused" label still omits the service-account condition that rule 12 states.
- Password reset and pending registration diagrams: match the queries.

## Required fixes

None required. Optional:

1. `users`, data migrations. Old: "`000072` deletes API keys of deleted or disabled owners."
   New: "`000072` deletes API keys of deleted, disabled and requester-role owners."
2. Session diagram, the "Refused" edge: add "or a service account".

## What I could not check

- No Go test was run; test citations were checked for existence and name.
- The lookups behind edge cases 14 to 16 (SAML sign-in) were not traced through the store.
