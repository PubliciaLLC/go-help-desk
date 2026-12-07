---
title: "Review: data-identity-and-sessions"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: data-identity-and-sessions

Accuracy review of [[data-identity-and-sessions]] at the pinned commit. Zero-tolerance area (data
model, and it carries security notes).

## Summary verdict

**FAIL**, on two WRONG claims.

1. `webauthn_credentials` lifecycle says the owner deletes a passkey with
   `DeleteWebAuthnCredential`. The owner's delete runs `RemoveUserPasskey`, the same statement the
   administrator's delete runs, and it also ends the owner's other sessions.
   `DeleteWebAuthnCredential` has no production caller.
2. The diagram line `users ||--o{ sessions` says a session always has a user. The note's own
   column table says `sessions.user_id` is nullable.

All six column tables (56 columns) match the catalogue on type, null, default and introducing
migration. Every constant is right. Rule 15 overstates ("Every statement").

Counts: 96 claims checked (56 column rows, 29 rules, 11 others), 2 wrong, 2 imprecise,
1 unverifiable.

Method: scratch database `hb_rev_dm1` built from all 75 up files on PostgreSQL 16.16, then
dropped. The six column tables were parsed and compared by script with `pg_attribute` and
`pg_attrdef`. Every cited migration and query line was opened. Statements that move
`session_epoch` and statements that delete from `sessions` were listed by query name. Constants
read in `domain/user/service.go`, `domain/auth/session.go`, `domain/auth/saml.go`,
`domain/registration`, `domain/passwordreset`, `sessionstore.go`, `cmd/server/main.go`.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Column tables: `users` 23, `sessions` 7, `webauthn_credentials` 12, `pending_registrations` 8, `password_reset_tokens` 4, `spent_saml_handovers` 2 | six H2s | TRUE | script: no difference in type, null or default; every "Since" migration names the column | none |
| 2 | `users` indexes: `users_email_key`, partial unique `users_oidc_subject_idx`, partial non-unique `users_saml_subject_idx`; `users_email_idx` dropped by `000021` | users | TRUE | `pg_indexes`; `000021` line 40 | none |
| 3 | The 16 foreign keys that point at `users`, with their actions | users | TRUE | `\d users` "Referenced by": the same 16 | none |
| 4 | The three `users` CHECKs and their text | users | TRUE | `pg_get_constraintdef` | none |
| 5 | `users.sql` has 55 named queries | users | TRUE | 55 `-- name:` headers | none |
| 6 | `000041` inserted one service user per client, address `oauth-<client id>@service-account.invalid` | users | TRUE | `000041` lines 25 to 34 | none |
| 7 | `users \|\|--o{ sessions : "user_id CASCADE"` | first diagram | **WRONG** | `sessions.user_id` is nullable (`000020` line 20; the note's own table says "yes"). `\|\|` means exactly one | `users \|o--o{ sessions` |
| 8 | Session lifetimes: 7 days, 10 minutes pre-login, 5 minutes for an owed code, 15 minutes for enrolment; hourly sweep | sessions lifecycle | TRUE | `main.go` line 447 `86400 * 7`, line 577 `time.Hour`; `session.go` lines 167, 170, 175 | none |
| 9 | `GetSession` refuses an expired row and joins `users` for disabled, deleted, service account and epoch; a session with no user loads | rules 12, 13, edge case 4 | TRUE | `sessions.sql` lines 1 to 8 | none |
| 10 | Session id: 32 random bytes, unpadded base64url; stored unhashed | rule 21, Security notes | TRUE | `sessionIDBytes = 32`; `base64.RawURLEncoding`; `sessions.id` is the primary key text | none |
| 11 | `auth.SessionData` has the 17 fields listed, with those types | payload table | TRUE | struct read: the same 17 names and types, in the same order | none |
| 12 | `webauthn_credentials` indexes and the foreign key | webauthn_credentials | TRUE | catalogue | none |
| 13 | "**Deleted** by the owner (`DeleteWebAuthnCredential`, scoped to the owner in the statement), by an administrator (`RemoveUserPasskey`, which also ends the sessions and, for an administrator, the MCP connections)" | webauthn_credentials lifecycle | **WRONG** | `handler_passkeys.go:477` calls `user.Service.RemoveOwnPasskey`, which calls `store.RemovePasskey(ctx, userID, passkeyID, keepSessionID, false, nil)` (`service.go:1554`), which runs `RemoveUserPasskey` (`userstore.go:294`). That statement deletes the key AND the owner's other sessions (all but `keep_session`) and does not move the epoch. The administrator's path is the same statement with `end_connections = true`. `DeleteWebAuthnCredential` (`webauthnstore.Store.Delete`) is called by nothing outside tests | see Required fixes |
| 14 | `TouchWebAuthnCredential` uses `GREATEST(sign_count, $2)` | rule 26 | TRUE | `webauthn.sql` line 43 | none |
| 15 | `pending_registrations`: three indexes; repeat signup keeps the id and clears `token` and `token_hash` | pending_registrations, edge case 17 | TRUE | `pg_indexes`; `UpsertPendingRegistration` `ON CONFLICT (lower(email)) DO UPDATE SET token = NULL, token_hash = NULL, ...` | none |
| 16 | The delete error in `Verify` is discarded; no sweep removes expired rows; the `ErrNotFound` comment says "swept after expiry" | pending_registrations lifecycle | TRUE | `registration/service.go` lines 21 and 280 to 282; no query deletes by `expires_at` | none |
| 17 | Lifetimes: pending registration 24 hours; reset link 30 minutes | rules 23, 24 | TRUE | `tokenTTL = 24 * time.Hour`; `TokenTTL = 30 * time.Minute` | none |
| 18 | `spent_saml_handovers`: 32-byte CHECK; each spend first purges rows older than one day; the cookie lives 5 minutes | spent_saml_handovers | TRUE | `000035` line 15; `Store.SpendSAMLHandover` calls `DeleteStaleSAMLHandovers` first; `interval '1 day'`; `SAMLHandoverMaxAge = 5 * time.Minute` | none |
| 19 | The row is "the SHA-256 of the cookie's signed input (header and payload, not the signature)" | spent_saml_handovers | UNVERIFIABLE here | the store hashes the string it is given; what the caller passes was not traced | none |
| 20 | Rules 1 to 11 (schema) | Rules | TRUE | each cited line opened; constraints in the catalogue | none |
| 21 | Rule 14: `expires_at` from `clock_timestamp()` | Rules | TRUE | `UpsertSession` | none |
| 22 | Rule 15: "Every statement that ends an account's sessions also adds one to `users.session_epoch` in the same statement", with 11 statements listed | Rules | IMPRECISE | the 11 listed are exactly the 11 statements that contain `session_epoch + 1`, so the list is right. "Every" is not: `DeleteSessionsForUser` ends an account's sessions and moves nothing (the note's fourth Open question says so), and `RemoveUserPasskey` ends the owner's other sessions without moving the epoch when `end_connections` is false | "Every recovery statement ..." and name the two that do not |
| 23 | Rule 16: last-administrator guard inside the three statements | Rules | TRUE | `users.sql` lines 287, 391, 428 | none |
| 24 | Rules 18 and 19: attempt counted first; five attempts; 15-minute lock | Rules | TRUE | `ClaimMFAAttempt`; `MFAMaxFailedAttempts = 5`; `MFALockDuration = 15 * time.Minute` | none |
| 25 | Rule 20: bcrypt cost 12; 8 to 72 bytes | Rules | TRUE | `ProductionBcryptCost = 12`; `MinPasswordLength = 8`; `MaxPasswordLength = 72` | none |
| 26 | Rule 22: a token is 32 random bytes, stored as the hex SHA-256 of its hex text | Rules | TRUE | `GenerateToken`, `HashToken` | none |
| 27 | Rule 29: `SoftDeleteUser`, `SetUserEmailPreferences` and `SetUserTheme` do not set `updated_at` | Rules | TRUE | `users.sql` lines 72, 231, 238 | none |
| 28 | Edge cases 1 to 16: the tests named exist | Edge cases | TRUE | every test name found in the file cited | none |
| 29 | `RestoreUser` has no caller outside tests | users lifecycle, Open questions | TRUE | only `userstore.Store.Restore` calls it; nothing calls that | none |
| 30 | `SoftDeleteUserUnlessLastAdmin` soft-deletes; `DeleteOAuthClient` soft-deletes a service user; no `DELETE FROM users` outside the `down` of `000041` | users lifecycle | TRUE | queries read; grep | none |
| 31 | "Disabled and deleted accounts lose their sessions in the same statement that changes them" | Security notes | TRUE | both statements delete from `sessions` | none |
| 32 | "The cookie carries only the signed and encrypted id" | payload section | IMPRECISE (unchecked wording) | the store is built with `securecookie` codecs; whether encryption is on depends on a block key being passed, which the second Security question itself raises | keep the question; soften the sentence to "signed, and encrypted when a block key is configured" unless `sessionstore.New` always sets one |

## Gaps

- A rebuilder is not told what `RemoveUserPasskey` returns or that `keep_session` is the id of
  the session the owner removed the key from. It matters for the passkeys chapter; link it.
- `sessions.data` is described as "a gob encoding of a map". The key type of the map and the
  gorilla/sessions encoding call are not stated; a rebuilder must guess whether it is
  `map[interface{}]interface{}`.
- The `users` lifecycle says "Created by four paths" and then lists five (setup, signup, admin,
  OAuth client, first SAML or OIDC sign-in).
- The note says no migration test exists for `000011`, `000020`, `000029`, `000035`, `000049`.
  True by file name; not a defect of the note.

## Diagram check

- `erDiagram`: three edges. One wrong cardinality (claim 7); the other two match.
- Session `stateDiagram-v2`: matches `UpsertSession`, `GetSession`, `DeleteExpiredSessions`.
  "Refused" also applies to a service account; the label lists only disabled, deleted and epoch.
- Password reset and pending registration diagrams: match the queries.

## Required fixes

1. `webauthn_credentials` lifecycle, "Deleted". New text: "**Deleted** by `RemoveUserPasskey`,
   in one statement, on both paths. The owner's own removal (`user.Service.RemoveOwnPasskey`)
   deletes the key and the owner's other sessions, keeps the session it was removed from, and
   does not move the epoch. An administrator's removal (`AdminRemovePasskey`) deletes the key,
   every session of the account, moves the epoch and ends the MCP connections. `ClearFactors`
   removes every passkey in a recovery. `DeleteWebAuthnCredential` (`webauthnstore.Store.Delete`,
   scoped to the owner in the statement) exists and has no caller outside tests." Update the
   "Queries" line for the table to match, and add an Open question about the unused statement.
2. Diagram: `users ||--o{ sessions` becomes `users |o--o{ sessions`.
3. Rule 15: replace "Every statement that ends an account's sessions" (claim 22).
4. `users` lifecycle: "four paths" becomes "five paths".

## What I could not check

- Claim 19 (what the SAML handler passes to `SpendSAMLHandover`).
- Whether the cookie is always encrypted (claim 32).
- No Go test was run; test citations were checked for existence and name only.
