---
title: "Review: pkg-safehttp"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-safehttp

Accuracy review of [[pkg-safehttp]] at the pinned commit. Reviewer: Fable. Zero-tolerance area (security: outbound requests).

## Summary verdict

**PASS.**

Every sampled claim is true, including the count of seventeen ranges and the order of the address checks. Both open questions are real. One small gap is listed.

Counts: 16 claims checked, 0 wrong, 0 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No Go test was run: the shared Postgres is in use by another agent. Test bodies were read instead. Numbers were recounted with `ls`, `grep -c`, `wc -l`, `find` and `go list`. Files opened: `backend/internal/safehttp/safehttp.go`, `safehttp_test.go`, `safehttp_ranges_test.go`, `backend/internal/server/notify/webhook.go`, `backend/internal/server/handler_admin_credentials.go`, `backend/internal/reputation/client.go`, `backend/internal/domain/auth/saml.go`, `oidc.go`.

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | The check is in the dialer, on every resolved address | Responsibility | TRUE | `guard.guardedDial` loops over every `ips` entry and returns the first `checkIP` error | none |
| 2 | `ErrBlockedAddress` is wrapped by every refusal | key table | TRUE | every `checkIP` branch uses `%w` with `ErrBlockedAddress` | none |
| 3 | `newGuard` dials with a 10-second timeout | key table | TRUE | `net.Dialer{Timeout: 10 * time.Second}` | none |
| 4 | `guardedDial` dials the first resolved address, not the name | key table | TRUE | `net.JoinHostPort(ips[0].IP.String(), port)` | none |
| 5 | `checkIP` order: loopback, private, link-local, unspecified, extra ranges, multicast, then IPv4-mapped unwrapped | key table | TRUE | the `switch` in `checkIP`, then `ip.To4()` re-check | none |
| 6 | `extraInternalRanges` has seventeen blocks | key table, checklist | TRUE | recounted in the source: 17 CIDR strings | none |
| 7 | `100.64.0.0/10` and the documentation ranges are in the list | key table | TRUE | `100.64.0.0/10`, `192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`, `2001:db8::/32` | none |
| 8 | `ValidateURL` has a 10-second lookup bound | key table | TRUE | `validateLookupTimeout = 10 * time.Second` | none |
| 9 | `ValidateURLContext` needs scheme `http` or `https` and a host | key table | TRUE | both checks precede the lookup | none |
| 10 | The client does not follow redirects | By construction | TRUE | `CheckRedirect` returns `http.ErrUseLastResponse` | none |
| 11 | The client sets no proxy | By construction | TRUE | `http.Transport` has no `Proxy` field set; `TestClient_IgnoresProxyEnvironment` asserts `Proxy` is nil and that the listener named in the environment got no connection | none |
| 12 | The webhook dispatcher builds `safehttp.Client(10 * time.Second)` | Who calls it | TRUE | `webhook.go` line 204, in `NewWebhookDispatcher` | none |
| 13 | `ErrBlockedAddress` maps to `blocked_address` | Who calls it | TRUE | `classifyDeliveryError` returns `DeliveryBlockedAddress` | none |
| 14 | `ValidateURL` is called on webhook create and on update with a new URL | Who calls it | TRUE | `handler_admin_credentials.go` lines 896 (`handleCreateWebhook`) and 1077 (`handleUpdateWebhook`, inside `if body.URL != nil`) | none |
| 15 | `internal/reputation` does not import this package | Who calls it | TRUE | no import; `reputation/client.go` builds its own `http.Client` | none |
| 16 | The package comment says SAML metadata and the OIDC issuer go through the guard, and the code does not do that | Open questions | TRUE | `safehttp.go` lines 4 to 8; `auth/saml.go` and `auth/oidc.go` build plain `http.Client` values; only `notify/webhook.go` and the two webhook handlers use `safehttp` | none |

## Gaps a rebuilder would have to guess

- `guardedDial` refuses a name that resolves to no address ("resolved to no addresses"). `ValidateURLContext` does not: an empty answer passes the save-time check. The note states neither.
- The client also sets `TLSHandshakeTimeout` and `ResponseHeaderTimeout` to the caller's timeout. Not stated.
- The tests list names ten of the eighteen test functions. Enough to find the files.

## Diagram check

No diagram in the note. Nothing to check.

## Citations and uncited statements

All sampled citations support their sentences.

## Open questions in the note

Both are real. The first is a stale comment in the code, confirmed above.

## Required fixes

None.

## What could not be checked

The contents of [[adr-0027-outbound-address-checks]] were not re-read for this review. The tests were read, and were not run.
