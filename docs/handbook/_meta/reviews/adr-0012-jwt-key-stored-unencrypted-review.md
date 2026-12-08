---
title: "Review: adr-0012-jwt-key-stored-unencrypted"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0012-jwt-key-stored-unencrypted

Accuracy review of [[adr-0012-jwt-key-stored-unencrypted]] at the pinned sha. Reviewer: Fable. Zero-tolerance note (security, secrets): every rule, enforcing symbol and test was opened.

## Verdict

**PASS WITH FIXES.** 19 claims checked: 0 wrong, 1 imprecise, 0 unverifiable. This is the most accurate note of the twelve. It states the one detail a rebuilder would otherwise get wrong (the HMAC key is the base64 text, not the raw bytes).

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | First appears in commit 739016fe, 2026-10-13 (header) | TRUE | `git log --diff-filter=A` on `backend/internal/domain/auth/jwtsecret.go` and on `000036_instance_secrets.up.sql` both give 739016fe | none |
| 2 | Decider not recorded; DESIGN cites #454 (header) | TRUE | DESIGN.md "Authentication Methods": "on purpose (#454)" | none |
| 3 | The key comes from `JWT_SECRET`; unset or under 32 bytes, the server needs its own (Context) | TRUE | `ResolveJWTSecret`: `if len(env) >= 32 { return env, "environment", nil }` | none |
| 4 | 32 random bytes, stored under the name `jwt_signing` (Decision) | TRUE | `io.ReadFull(rnd, key)` on a 32-byte slice; `InsertIfAbsent(ctx, "jwt_signing", key)` | none |
| 5 | Insert if absent; the first insert wins and both replicas read the same value (Decision) | TRUE | `backend/queries/instance_secrets.sql` line 2, `ON CONFLICT (name) DO NOTHING`; then `store.Get` | none |
| 6 | `value` is `BYTEA NOT NULL` with a check of at least 32 bytes, cited to line 6 (Decision) | TRUE | `000036_instance_secrets.up.sql` line 6 | none |
| 7 | The signing key is the unpadded standard base64 text of the stored bytes; the HMAC key is the bytes of that text (Decision) | TRUE | `base64.RawStdEncoding.EncodeToString(storedKey)`; `IssueAccessToken` signs HS256 with `[]byte(jwtSecret)` | none |
| 8 | A `JWT_SECRET` of 32 bytes or more wins (Decision) | TRUE | Claim 3 | none |
| 9 | An exact published example is discarded and treated as unset (Decision) | TRUE | `resolveJWTSecret` in `backend/cmd/server/jwtsecret.go`; `IsExampleSecret` compares after trimming space and lower-casing | none |
| 10 | "...and the server logs that it did so", cited to `resolveJWTSecret` and `IsExampleSecret` (Decision) | IMPRECISE | The fact is true, but neither cited function logs. `resolveJWTSecret` returns `discarded`; the warning is written in `main` (`backend/cmd/server/main.go` lines 245 to 247) | Cite `backend/cmd/server/main.go#main` for the log line |
| 11 | The key signs only the OAuth client-credentials JWTs (Decision) | TRUE | `cfg.JWTSecret` is used by `IssueAccessToken` (`handler_oauth_token.go` line 206) and by `BearerAuth` (`server.go` lines 139 and 881), and nowhere else | none |
| 12 | DESIGN accepts that a reader of the table can sign tokens, because session rows are more sensitive (Consequences) | TRUE | DESIGN: "It sits in the same database as session tokens, which are more sensitive" | none |
| 13 | Encrypting with `SESSION_SECRET` would lock the key out on a change and the key would regenerate silently (Consequences; Alternatives) | TRUE | DESIGN, second bullet under the JWT paragraph | none |
| 14 | Deleting the row regenerates the key on the next start (Consequences) | TRUE | Follows from `ResolveJWTSecret`: a candidate is generated and inserted if absent on every start where the environment value is short | none |
| 15 | `InsertInstanceSecretIfAbsent` at line 1 and `GetInstanceSecret` at line 4 (Code) | TRUE | `instance_secrets.sql` | none |
| 16 | `TestResolveJWTSecret_GenerateAndStore` | TRUE | Source is "database"; the secret decodes with `RawStdEncoding` to 32 bytes and equals the encoding of the seeded bytes | none |
| 17 | `TestResolveJWTSecret_ShortEnv` | TRUE | A 31-byte value is not used; source is "database" | none |
| 18 | `TestResolveJWTSecret_LoserReadsWinnerValue` | TRUE | With a row already present the returned key decodes to the stored bytes, not the caller's candidate | none |
| 19 | `TestResolveJWTSecret_AgainstRealStore_SurvivesRestart`, `TestSecretStore_InsertIfAbsentRaceCondition` | TRUE | First: two resolutions return the same key and a token issued with the first verifies with the second. Second: 20 concurrent inserts of different candidates; every goroutine reads the same value back, and it is one of the candidates | none |

## Alternatives, reversal, date and decider

- The one alternative (encrypt with `SESSION_SECRET`) is DESIGN's own. Correct.
- "What would reverse it" is accurate.
- Date and decider carry a stated source.

## Gaps a rebuilder would have to guess

- `name` is `TEXT PRIMARY KEY CHECK (name IN ('jwt_signing'))`: an allow-list, so a second secret needs a migration. `created_at` defaults to `clock_timestamp()`. Not in the note.
- The example-secret match ignores case and surrounding space, and a long value that merely looks like a placeholder is used and flagged, not discarded (DESIGN). The note says "exactly one of the example secrets".
- The tests that pin the discard and the environment rule are not cited: `TestResolveJWTSecret_ExampleValueNeverSigns`, `TestResolveJWTSecret_RealLongValueStillWins`, `TestResolveJWTSecret_ExampleAndStoredKeyAgreeAcrossRestarts` in `backend/cmd/server/jwtsecret_test.go`, and `TestResolveJWTSecret_EnvWins` in `backend/internal/domain/auth/jwtsecret_test.go`.
- A candidate key is generated on every start with a short environment value, and thrown away when a row exists. "Generates once" is true of the stored value.
- The server logs at info level when it uses the stored key.
- The token's `sv` claim (secret version) is checked in `BearerAuth`; rotation of a client secret therefore ends that client's tokens. Out of scope here, relevant to "every OAuth client token stops verifying".

## Diagram check

No diagram.

## Required fixes

1. Decision, fourth paragraph. Add a citation to `backend/cmd/server/main.go#main` for "the server logs that it did so"; `resolveJWTSecret` only reports it.
2. Tests. Add `TestResolveJWTSecret_ExampleValueNeverSigns` and `TestResolveJWTSecret_EnvWins`, so that the discard and the precedence rule each have a named pin.
3. Decision, second paragraph. Add the `name` allow-list check.

## Open questions in the note

The one question (no role or grant limits reads of `instance_secrets`) is real. No such grant exists in the migrations read here.

## Not checked

- Issue #454 text on GitHub.
- The accepted-risks row AR-03 beyond its first sentence, which matches this ADR.
