---
title: "Review: data-instance-and-misc"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: data-instance-and-misc

Accuracy review of [[data-instance-and-misc]] at the pinned commit. Zero-tolerance area (data
model). Eight tables.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. Three imprecise items, all wording. All eight column tables,
every CHECK, every index and every foreign key match the database, and the seeded settings match a
fresh scratch database row for row.

Counts: 31 claims checked, 0 wrong, 3 imprecise, 0 unverifiable.

Method: scratch database built from all 75 up files; catalogue read for the eight tables; the
`settings` rows of the fresh database listed. Probes, each inside a transaction that was rolled
back:

- `settings` accepted key `''` with value JSON `null`.
- `instance_secrets` refused name `other` (`instance_secrets_name_check`) and a 31-byte value
  (`instance_secrets_value_check`).
- `rate_limit_counters` accepted `window_end` earlier than `window_start` and refused `count = -1`.
- Deleting a type that a canned response names removed the response (no error from the composite
  NO ACTION key).

Code read in `backend/queries/settings.sql`, `rate_limit.sql`, `guest_tokens.sql`,
`backend/internal/domain/auth/jwtsecret.go`, `apikey.go`, `backend/internal/domain/ticket/guesttoken.go`,
`backend/internal/ratelimit/ratelimit.go`, `backend/cmd/server/main.go`,
`backend/internal/server/handler_admin_settings.go`, `handler_admin_plugins.go`,
`backend/internal/domain/cannedresponse/service.go`, and migrations `000036`, `000063`, `000067`.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `settings`: two columns, primary key on `key`, no CHECK | settings | TRUE | catalogue | none |
| 2 | Rule 1: an empty string is a valid key; Rule 2 and the table: the value may be JSON `null` | Rules 1 to 2 | TRUE | probe | none |
| 3 | Seeded rows by migration (seven, three, two, five, one, one, plus the two conditional seeds) | settings, Seeded rows | TRUE | a fresh database holds exactly these 20 keys with these values; `sla_alerts_enabled` is `true`; no `staff_email_*` key | none |
| 4 | `000016` has no ON CONFLICT clause | settings, Open questions | TRUE | file line 1 onward | none |
| 5 | Queries of `settings.sql`: five names; `SetSetting` is an upsert | settings | TRUE | file | none |
| 6 | Edge case 3: "`SetSettingIfEmpty` writes only when the stored value is an empty string" | Edge cases 3 | IMPRECISE | it is `INSERT ... ON CONFLICT (key) DO UPDATE ... WHERE settings.value = '""'::jsonb`, so it also writes when the key has no row | "writes when the key has no row or holds an empty string" |
| 7 | `instance_secrets`: three columns; `created_at` default `clock_timestamp()`; name CHECK allows only `jwt_signing`; value at least 32 bytes | instance_secrets, Rule 3 | TRUE | catalogue; probes | none |
| 8 | Rule 10: a `JWT_SECRET` of 32 bytes or more is used as given and the table is not read | Rule 10 | TRUE | `ResolveJWTSecret`: `if len(env) >= 32 { return env, "environment", nil }` | none |
| 9 | Rule 11 and the diagram: 32 random bytes are generated on every start that needs a key, inserted if absent, the stored row is read back, returned as raw standard base64 | Rule 11, Flows | TRUE | `ResolveJWTSecret`; `base64.RawStdEncoding` | none |
| 10 | `site_icon`: six columns; five CHECKs with the stated patterns and the 512 to 4096 range | site_icon | TRUE | `pg_get_constraintdef` for all five | none |
| 11 | `site_icon_files`: eight allowed names; `icon_id` boolean default `true`, CASCADE | site_icon_files | TRUE | catalogue | none |
| 12 | `rate_limit_counters`: four columns; `count >= 0`; index on `window_end`; no check that `window_end` is later | rate_limit_counters | TRUE | catalogue; probes | none |
| 13 | "A key's window opens at its first attempt and ends `window_end` later." | rate_limit_counters intro | IMPRECISE (wording) | the window ends at `window_end`, which is the first attempt plus the limiter's window length | "opens at its first attempt (`window_start`) and ends at `window_end`" |
| 14 | The key is the limiter's name and the caller's key joined by a colon; `auth:login:<email>` | rate_limit_counters | TRUE | `storeKey` is `l.name + ":" + key`; the limiter is named `auth` and the handler's key is `"login:" + loginRateKey(email)` | none |
| 15 | Rules 18 to 19: one statement adds and returns; an ended window is replaced in place | Rules 18 to 19 | TRUE | `TakeRateLimit`: the three CASE arms on `c.window_end <= EXCLUDED.window_start` | none |
| 16 | Rule 20: the sweep deletes only rows whose window has ended at the moment of the delete | Rule 20 | TRUE | the outer `WHERE window_end <= now` repeats the subquery's test | none |
| 17 | Rule 21: a limit of zero or less allows every attempt and counts nothing | Rule 21 | TRUE | `TakeWithLimit`: `if limit <= 0 { return Taken{Allowed: true}, nil }` | none |
| 18 | The rate-limit sweep runs every five minutes in batches of 5,000 | Configuration | TRUE | `time.NewTicker(5 * time.Minute)`; `SweepBatch = 5000` | none |
| 19 | `plugins`: ten columns; runtime CHECK | plugins | TRUE | catalogue | none |
| 20 | Plugin install and uninstall answer 501 `not_implemented` | Edge cases 20 | TRUE | `handler_admin_plugins.go` | none |
| 21 | `canned_responses`: seven columns; scope CHECK; two CASCADE keys and the composite with NO ACTION; scope index | canned_responses | TRUE | catalogue | none |
| 22 | Deleting a type removes its responses | canned_responses | TRUE | probe | none |
| 23 | Rule 22: name and body non-empty after trimming; scope valid; sort order in int32 | Rule 22 | TRUE | `cannedresponse/service.go#Service.Create` | none |
| 24 | `guest_access_tokens`: six columns; unique `token_hash`; two more indexes; CASCADE to tickets; no CHECK | guest_access_tokens | TRUE | catalogue | none |
| 25 | Rule 24: 32 random bytes as 64 hex characters; only the SHA-256 hash is stored; only for a ticket with a guest address | Rule 24 | TRUE | `GenerateToken`; `issueGuestToken` returns early without `hasGuestRecipient` | none |
| 26 | Rule 25: on an open ticket the old tokens are deleted first; on a closed ticket nothing is deleted | Rule 25 | TRUE | `if t.StatusID != s.sys.closedID { DeleteGuestTokensForTicket }` | none |
| 27 | Rule 26: validity is decided in the query against the database clock | Rule 26 | TRUE | `g.expires_at > clock_timestamp()` | none |
| 28 | Rule 27: a closed ticket's token reads and cannot write, with the not-found error | Rule 27 | TRUE | `TicketForGuestWrite` returns `ErrGuestTokenNotFound` | none |
| 29 | Rule 28 and Configuration: TTL 30 days; hourly sweep; batch of 5,000; `last_used_at` set once and a failure ignored | Rule 28 | TRUE | `GuestTokenTTL = 30 * 24 * time.Hour`; `time.NewTicker(time.Hour)`; `expiredTokenBatch = 5000`; `WHERE ... last_used_at IS NULL`; `_ = s.store.TouchGuestToken` | none |
| 30 | Rules 13 to 14: an unknown key is refused as `unknown_setting`; the PATCH writes keys one at a time with no transaction | Rules 13 to 14 | TRUE | `handleUpdateSettings`: `for k, v := range body { ... SetRaw ... }` with a return on the first error | none |
| 31 | Queries of `guest_tokens.sql`: five names | guest_access_tokens | IMPRECISE (omission) | the file has a sixth, `GetTicketIDByTrackingAndGuestEmail` (the lookup behind "send me the link again"; it reads `tickets`, compares the address with `lower()`) | list it |

## Diagram check

- **erDiagram**: `site_icon` to `site_icon_files` CASCADE; `categories` and `types` to
  `canned_responses` (CASCADE, and CASCADE plus the composite NO ACTION); `tickets` to
  `guest_access_tokens` CASCADE; four tables with no foreign key. Matches `pg_constraint`. Pass.
- **sequenceDiagram** (signing key): matches `ResolveJWTSecret`. I did not read
  `cmd/server/jwtsecret.go` for the example-secret step. Pass on what was checked.
- **stateDiagram** (guest token): Live, rotation on an open ticket, 30-day expiry, hourly sweep.
  Matches the code. The label "first read stamps last_used_at" is narrower than the column table,
  which says "a read or a write"; `TicketForGuestToken` stamps on either. Pass with that note.

## Gaps a rebuilder would have to guess

1. The names and windows of the limiters that write `rate_limit_counters` (`auth`, `guest-resend`,
   `guest-upload`, `guest-refusal`, `on-behalf`, `password-reset`, `template-test`, `actor`). They
   belong in [[rate-limits]]; this note names one key as an example only.
2. `RefundRateLimit` needs the window start to match and the count above zero. The note lists the
   query and leaves the condition to an open question.
3. The rebuild checklist is entirely unticked although the note holds the content.

## Open questions in the note

All four are real: `000016` has no conflict clause; `guest_access_tokens.token_hash` has no hex
CHECK while `site_icon.source_sha256` has one; no store test names `RefundRateLimit`; and the 501
answers have no test.

## Required fixes

1. Edge case 3: `SetSettingIfEmpty` also writes when the key has no row.
2. `rate_limit_counters` intro: "ends `window_end` later" becomes "ends at `window_end`".
3. `guest_access_tokens`, Queries: add `GetTicketIDByTrackingAndGuestEmail`.
4. Tick the rebuild checklist or say what is missing.

## What I could not check

- The site-icon store (`Store.Replace`, `checkSet`), `siteicon.Version` and `iconEntry` were not
  read.
- The claim that settings changes through the PATCH are not audited, except the audit mask, was
  checked only as far as the write loop, which routes `audit_mask_requester_names` to
  `saveAuditMask` and every other key to `SetRaw`.
- `cmd/server/jwtsecret.go` and `config/insecure.go` (the example-secret rule) were not read.
- I did not run the named tests. Each named test function exists.
