---
title: SSRF and outbound requests review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# SSRF and outbound requests review

Accuracy review of [[ssrf-and-outbound]] at the pinned commit. Reviewer: Fable. Zero-tolerance note: all 16 rules, the six edge cases, the diagram, the callout and the list of outbound clients were traced to the code. The note was not edited.

## Summary verdict

**FAIL.** 28 claims checked: 25 true, 1 wrong, 2 imprecise, 0 unverifiable. One wrong claim in a zero-tolerance note fails it. Rule 11 says the periodic refresh (`RefreshSAML`) fetches only an `https` URL. It has two branches, and the first one loads the settings "as a save does", with no `https` limit; with an `http` URL and no running middleware, that branch fetches the `http` URL every hour. The guard itself (rules 1 to 6), the 17 ranges and the list of outbound clients are right.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Rule 1: resolve, check every address, refuse on any internal, error on none, dial the first by IP | TRUE | `safehttp.go#guard.guardedDial` | none |
| 2 | Rule 2: no redirect, no proxy, 10 s dial, timeout on request, TLS handshake and response headers | TRUE | `#newClient`, `#newGuard` | none |
| 3 | Rule 3: the order of checks | TRUE | `#checkIP`: loopback, private, link-local unicast or multicast, unspecified, extra ranges, multicast; then the IPv4-mapped unwrap | none |
| 4 | Rule 3: 17 extra ranges, as listed | TRUE | `#extraInternalRanges`: recounted, 17 entries, every CIDR in the note matches one in the code and the reverse. DESIGN.md "Other protections" lists the same 17 | none |
| 5 | Rule 4: `ErrBlockedAddress`, "refusing to connect" | TRUE | the variable | none |
| 6 | Rule 5: `ValidateURL` refusals, 10 s lookup | TRUE | `#ValidateURL`, `#ValidateURLContext`, `validateLookupTimeout`. Unlike the dialer it accepts a name that resolves to no address | say so |
| 7 | Rule 6: ports are not restricted | TRUE | no port check in the package; DESIGN.md says so | none |
| 8 | Rule 7: webhooks use `safehttp.Client(10 s)`; the only non-test caller | TRUE | `notify/webhook.go#NewWebhookDispatcher`; grep of non-test Go for `safehttp.` finds that line, the two `ValidateURL` calls and the `ErrBlockedAddress` test in `classifyDeliveryError` | none |
| 9 | Rule 8: create, and update when `url` is sent, answer `400 invalid_url` with the error text | TRUE | `handler_admin_credentials.go#Server.handleCreateWebhook`, `#Server.handleUpdateWebhook` | none |
| 10 | Rule 9: error classes and their order; blocked never retried | TRUE | `#classifyDeliveryError`, `#shouldRetry` | none |
| 11 | Rule 10: SAML fetch not guarded; 15 s; 4 MiB; the save hides the fetch error | TRUE | `saml.go#fetchIdPMetadata`, `metadataFetchTimeout`, `#maxMetadataBytes` (`4 << 20`); `handler_admin_sso.go#Server.handleSaveSAMLConfig` answers the fixed warning and logs the error | none |
| 12 | Rule 11: "An administrator's save fetches an `http` metadata URL as given" | TRUE | the save calls `buildSAMLMiddleware`, which passes `httpsOnly=false`; `fetchIdPMetadata` then makes no scheme check and uses the default redirect policy | none |
| 13 | Rule 11: "the periodic refresh (`RefreshSAML`) fetches only an `https` URL" | WRONG | `server.go#Server.RefreshSAML`: `if live == nil || c != builtFrom { s.reloadSAMLLocked(ctx, c) ... return }`. `reloadSAMLLocked` calls `buildSAMLMiddleware` (`httpsOnly=false`). Its own comment: "The stored settings differ from what the running middleware was built from (an administrator saved on another replica, or nothing has loaded yet): load them as a save does." So with an `http` URL whose first load failed (the identity provider was down at start), the hourly tick fetches the `http` URL each hour, following redirects by Go's default policy. The `https` limit applies only to the second branch, the re-read of unchanged settings | see fix F1 |
| 14 | Rule 11: the `https` branch refuses a redirect away from `https` or past 10 | TRUE | the `CheckRedirect` in `fetchIdPMetadata` under `httpsOnly` | none |
| 15 | Rule 12: OIDC discovery, key set and exchange unguarded, 15 s each | TRUE | `oidc.go#NewOIDCProvider`, `#oidcFetchTimeout`, `Exchange` | none |
| 16 | Rule 13: four fixed `https` base URLs | TRUE | `vtBaseURL`, `mdBaseURL`, `psBaseURL`, `clBaseURL` | none |
| 17 | Rule 13: `WithBaseURL` is test-only; 15 s; no redirect; 1 MiB | TRUE | `reputation/client.go#newClient`, `#WithBaseURL`, `#maxBody`; no non-test caller of `WithBaseURL` | none |
| 18 | Rule 13: "sends the key in a header, never the URL" | TRUE | `client.get`; CIRCL has no key and sends no credential header | add the CIRCL case |
| 19 | Rule 14: one fixed GitHub URL, 10 s, 1 MiB | TRUE | `updatecheck.go#ReleasesURL`, `#DefaultTimeout`, `maxBody` | none |
| 20 | Rule 15: scanner address forms, setting before `CLAMAV_ADDR`, shape check only | TRUE | `server.go#Server.scanner`, `handler_admin_settings.go#validScannerAddr`, `antivirus.go#Scanner.dial` | none |
| 21 | Rule 15: the setting is a step-up key | TRUE | `domain/admin/settings.go`: `KeyAttachmentScanAddress: stepUp` | none |
| 22 | Rule 16: a password is never sent without TLS | TRUE | `notify/email.go#sendMail`, `usesImplicitTLS` | none |
| 23 | Rule 16: "with no password, plain SMTP is allowed only to a loopback, RFC 1918 or IPv6 unique-local address" | IMPRECISE | `sendMail` has a third branch: with no password but `SMTP_USER` set and no STARTTLS, the send is refused whatever the address ("refusing to send credentials unencrypted"). Plain SMTP needs no password and no user name. The address tested is the one the connection reached (`peerIP`), not the configured name | see fix F2 |
| 24 | The list of outbound clients is complete | TRUE | grep of non-test Go under `backend/` for `http.Client{`, `http.NewRequest`, `net.Dial`, `DialContext`, `DialTimeout`, `smtp.`, `http.Get(`, `http.DefaultClient`: webhooks, reputation, SAML, OIDC, update check, scanner, mail and nothing else | none |
| 25 | Callout: the package comment reads as if SAML and OIDC use the guard | TRUE | the package comment of `safehttp.go` | The citation `#Client` points at the function, not the package comment; cite the line |
| 26 | Security notes: unguarded clients reachable only through administrator settings (most step-up) or the environment | TRUE | `saml_metadata_url`, `oidc_issuer_url`, `attachment_scan_address` are `stepUp`; the reputation keys are session-level; mail and `CLAMAV_ADDR` are environment | none |
| 27 | Security notes: the guard catches a redirect to an internal address | IMPRECISE (minor) | The guarded client follows no redirect at all (rule 2), so a redirect is not caught at connection time; it is never followed. The dialer would catch it if redirects were ever turned on | "a redirect is never followed, and would be vetted like any dial if it were" |
| 28 | Rebuild line: "SAML metadata on a private address still loads" | TRUE | no address check in `fetchIdPMetadata` | none |

Edge cases 1 to 6: TRUE. The neighbours named in edge case 4 are all in `TestCheckIP_C15RangesDoNotSwallowPublicNeighbours`; the literals in edge case 3 are in the two `TestGuardedDial_*Spellings` tests. The `safehttp` package tests are DB-free; I ran them and they pass.

## Diagram

Correct. One detail: the code checks every address before it tests for an empty answer; the result is the same as the diagram's three-way branch.

## Gaps a rebuilder would have to guess

1. Every door that fetches SAML metadata: the save (`PUT /admin/saml`), the `PATCH /admin/settings` door, start-up (`InitSAML`) and both branches of the hourly `RefreshSAML`. The note names the save and one branch.
2. The mail timeout: 20 seconds for the dial and for the whole conversation (`smtpTimeout`), TLS 1.2 minimum. Every other client's bound is stated; this one is not.
3. The update check and the OIDC and SAML clients follow redirects (Go's default); only the webhook and reputation clients do not.
4. The scanner dial treats any address that does not start `unix://` as TCP, which matters for a `CLAMAV_ADDR` the save-time shape check never saw.

## Disagreement between DESIGN.md and the code

None in the address list: DESIGN.md "Other protections" and `extraInternalRanges` name the same 17 ranges. One within the code, which the note already flags: the `safehttp` package comment says SAML metadata and the OIDC issuer are fetched through the guard; DESIGN.md and the callers say they are not.

## Required fixes

- **F1 (rule 11, blocks the note).** Old: "An administrator's save fetches an `http` metadata URL as given; the periodic refresh (`RefreshSAML`) fetches only an `https` URL and refuses a redirect away from `https` or past 10 redirects." New: "A load that an administrator chose fetches an `http` metadata URL as given and follows redirects: the save, start-up (`InitSAML`), and the hourly `RefreshSAML` when nothing is loaded yet or the stored settings differ from the ones the running middleware was built from. Only the unattended re-read of unchanged settings (the other branch of `RefreshSAML`) is limited: it does nothing for a URL that is not `https`, and refuses a redirect away from `https` or past 10 redirects." Add `(src: backend/internal/server/server.go#Server.reloadSAMLLocked)`.
- **F2 (rule 16).** Old: "with no password, plain SMTP is allowed only to a loopback, RFC 1918 or IPv6 unique-local address." New: "with no password and no user name, plain SMTP is allowed only when the connection reached a loopback, RFC 1918 or IPv6 unique-local address; a user name with no password is refused without TLS like a password."
- **F3.** The minor wording fixes in claims 6, 18, 25 and 27, and gap 2.

## What I could not check

`TestQueue_BlockedAddressIsNeverRetried` and `TestQueue_RedirectIsRecordedWithItsRealCodeAndNotFollowed` need the database; read, not run. No SAML test was run.
