---
title: SSRF and outbound requests recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# SSRF and outbound requests recheck review

Second-pass accuracy review of [[ssrf-and-outbound]] at the pinned commit, after the note failed the first review ([[ssrf-and-outbound-review]]). Reviewer: Fable. Zero-tolerance note. Every first-round finding was traced to the code again, and a new sample was drawn that is weighted to the text the fixer added. The note was not edited.

## Summary verdict

**PASS.** 27 claims checked: 27 true, 0 wrong, 0 imprecise, 0 unverifiable. The first-round wrong claim (rule 11, the hourly SAML refresh) is fixed, and the new text matches both branches of `RefreshSAML`. One first-round wording point is still open (the callout's citation) and is listed below; it changes no fact.

## First-round findings, re-verified

Paths are under `backend/internal/` unless shown in full.

| First-round item | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| F1, rule 11: "the periodic refresh fetches only an `https` URL" | WRONG | A load an administrator chose fetches an `http` URL as given and follows redirects: the save, the settings door, start-up, and the hourly `RefreshSAML` when nothing is loaded or the stored settings differ. Only the re-read of unchanged settings is limited | FIXED, TRUE | `server/server.go#Server.RefreshSAML`: `if live == nil \|\| c != builtFrom { s.reloadSAMLLocked(ctx, c) ... return }`; `reloadSAMLLocked` calls `buildSAMLMiddleware`, which passes `httpsOnly=false`. The second branch returns for an empty URL, for pasted XML, or for a scheme other than `https`, and otherwise calls `buildSAMLMiddlewareWith(ctx, c, true)` |
| F2, rule 16: plain SMTP "with no password" | IMPRECISE | no password and no user name; the address the connection reached; a user name with no password is refused without TLS | FIXED, TRUE | `server/notify/email.go#sendMail`: the three branches when STARTTLS is not offered (password set, `SMTP_USER` set, `!isPrivateIP(peerIP(conn))`) |
| Claim 6, rule 5: `ValidateURL` and an empty answer | gap | "Unlike the dialer, it accepts a name that resolves to no address." | FIXED, TRUE | `safehttp/safehttp.go#ValidateURLContext`: the loop over `ips` returns nil when there are none |
| Claim 18, rule 13: CIRCL | gap | "CIRCL has no key and sends no credential header" | FIXED, TRUE | `reputation/client.go`: the header is set only for a provider that passes a header name; VirusTotal passes `x-apikey`, MetaDefender `apikey` |
| Claim 27, security notes: a redirect "caught" | IMPRECISE | a redirect is never followed, and would be vetted like any dial if it were | FIXED, TRUE | rule 2's `CheckRedirect` in `newClient`; every dial goes through `guardedDial` |
| Gap 1: every door that fetches SAML metadata | gap | all four named in rule 11 | FIXED, TRUE | `handleSaveSAMLConfig` (route `PUT /admin/saml`, `routes.go` line 391), `handler_admin_sso.go#Server.reloadSSOAfterSettings` (called from the settings handler, line 912), `server.go#Server.InitSAML` (calls `reloadSAML`), `RefreshSAML` |
| Gap 2: the mail timeout | gap | 20 seconds, TLS at least 1.2 | FIXED, TRUE | `smtpTimeout = 20 * time.Second` ("bounds a single delivery end to end"); `MinVersion: tls.VersionTLS12` |
| Gap 3: who follows redirects | gap | stated in rule 14 | FIXED, TRUE | `updatecheck/updatecheck.go`: `&http.Client{Timeout: DefaultTimeout}` with no `CheckRedirect`; `fetchIdPMetadata` sets one only under `httpsOnly` |
| Gap 4: the scanner dial | gap | any address not starting `unix://` is dialled as TCP | FIXED, TRUE | `antivirus/antivirus.go#Scanner.dial` |
| Claim 25: the callout cites `#Client`, not the package comment | citation | unchanged | OPEN (minor) | The quoted sentence is in the package comment at the top of `safehttp.go` (lines 4 to 8). The quotation is exact; the citation names the file and a symbol in it |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| 1 | Rule 3: 17 extra ranges, as listed | TRUE | recounted: the note lists 17; `extraInternalRanges` holds the same 17 CIDRs, compared one by one |
| 2 | Rule 3: the order of checks | TRUE | `checkIP`: loopback, private, link-local unicast or multicast, unspecified, extra ranges, multicast or interface-local multicast, then the IPv4-mapped unwrap |
| 3 | Rule 5: the refusals of `ValidateURL` | TRUE | parse error, scheme not `http` or `https`, empty host, lookup error, any internal address |
| 4 | Rule 11: the limited branch "does nothing for a URL that is not `https`" | TRUE | `u.Scheme != "https"` logs and returns before any fetch |
| 5 | Rule 11: the limited fetch refuses a redirect away from `https` or past 10 | TRUE | `domain/auth/saml.go#fetchIdPMetadata`: the `CheckRedirect` set under `httpsOnly` (`len(via) >= 10`) |
| 6 | Rule 11: an administrator's load "follows redirects with Go's default policy" | TRUE | without `httpsOnly` no `CheckRedirect` is set on the client |
| 7 | Rule 10: 15 seconds; not address-guarded | TRUE | `metadataFetchTimeout` on the context and the client; the comment "NOT address-guarded, deliberately" |
| 8 | Rule 14: 10 seconds, 1 MiB, one fixed URL | TRUE | `DefaultTimeout = 10 * time.Second`, `maxBody = 1 << 20`, `ReleasesURL` |
| 9 | Rule 15: `tcp://` is trimmed and the rest dialled as TCP | TRUE | `d.DialContext(ctx, "tcp", strings.TrimPrefix(s.addr, "tcp://"))` |
| 10 | Rule 16: loopback, RFC 1918 or IPv6 unique-local | TRUE | `isPrivateIP`: `addr.IsLoopback() \|\| addr.IsPrivate()` after `Unmap` |
| 11 | Rule 16: "the address the connection actually reached, not the configured name" | TRUE | `peerIP(conn)`, and its comment in those words |
| 12 | Rule 16: a password is never sent without TLS | TRUE | "SMTP server does not offer STARTTLS, and SMTP_PASSWORD is set: refusing to send the password unencrypted" |
| 13 | Rule 7: the webhook dispatcher is the only non-test caller of `safehttp.Client` | TRUE | first review's grep; text unchanged |
| 14 | Callout: the package comment's words | TRUE | `safehttp.go` lines 4 to 8, quoted exactly |
| 15 | Security notes: the unguarded clients are reachable only through administrator settings or the environment | TRUE | `PUT /admin/saml` and `PUT /admin/oidc` carry `RequireRecentAuth` (`routes.go` lines 391, 397); mail and `CLAMAV_ADDR` are environment |
| 16 | Diagram | TRUE | `guardedDial`: lookup, check each, refuse on any internal, error on none, dial the first by IP |
| 17 | Rebuild line: "SAML metadata on a private address still loads" | TRUE | no address check in `fetchIdPMetadata` |

## Gaps

None new. The callout's citation (above) is the only open point.

## Required fixes

None. Recommended: cite the package comment by line, `(src: backend/internal/safehttp/safehttp.go:4)`, in place of `#Client`.

## What I could not check

No database-backed test was run (another agent uses the shared database): `TestQueue_BlockedAddressIsNeverRetried` and `TestQueue_RedirectIsRecordedWithItsRealCodeAndNotFollowed` were read in the first round, not run. No SAML test was run. The note makes no claim about CI. The S1 multi-factor work is not merged and the note does not describe it.
