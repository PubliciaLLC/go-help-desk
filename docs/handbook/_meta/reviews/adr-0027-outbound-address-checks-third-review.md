---
title: "Review: adr-0027-outbound-address-checks (third pass)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0027-outbound-address-checks (third pass)

Third-pass accuracy review of [[adr-0027-outbound-address-checks]] at the pinned commit, after the note failed [[adr-0027-outbound-address-checks-review]] and [[adr-0027-outbound-address-checks-recheck-review]] and was rewritten. Reviewer: Fable. Zero-tolerance area (outbound address checks, SSRF). The whole of `backend/internal/safehttp/safehttp.go` was read, with the dispatcher constructor, the classifier, the three cited commits and seven test bodies.

## Verdict

**PASS WITH FIXES.** 30 claims checked: 0 wrong, 1 imprecise, 0 unverifiable. The wrong claim of the recheck (DESIGN "names three" classes against seven in code, with a question for the owner) is gone: the note now says DESIGN lists all seven in "Notifications (v1)" and names three of them in "Other protections", which is what DESIGN does, and the false open question was removed. The one imprecise claim is about what a test comment says.

## Recheck findings

| Recheck item | Fixed? | Is the new text true? | Evidence |
|---|---|---|---|
| Wrong: "DESIGN names three, the code stores seven", and the question built on it | Yes | Yes | DESIGN line 9909, under "Notifications (v1)": "a class (`http_status`, `timeout`, `dns`, `tls`, `blocked_address`, `connection`, `other`)". DESIGN "Other protections": "the error class stored with a failed delivery (`timeout`, `connection`, `tls`)". The callout is removed |
| Claim 11 (imprecise): "The classifier stores one of seven values" | Yes | Yes | Claims 15 to 17: seven stored classes, six from `classifyDeliveryError`, `http_status` set where a response came back outside 2xx |
| Claim 16 (imprecise): "DESIGN attributes the extra refused ranges to review item C-15" | Partly | Partly | The note now gives the test file as what ties the ranges to C-15, which is right. It also says the comment names the three ranges, which it does not. See claim 24 |
| Gap 1: the client timeout | Yes | Yes | Claim 4 |
| Gap 2: the same ranges apply at save time | Yes | Yes | Claim 14 |
| Gap 3: `ErrBlockedAddress` and `blocked_address` | Yes | Yes | Claim 16 |
| Not asked by the recheck: the date, "not recorded" before, is now 2026-09-14 with three commits | n/a | Yes | Claims 1 to 3 |

## Claims

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| 1 | Commit f9bd8ff3, 2026-09-14, with the quoted subject, adds `safehttp` with `guardedDial` and gives the dispatcher the guarded client (header) | TRUE | `git log -1 f9bd8ff3`; the commit creates `backend/internal/safehttp/safehttp.go` (114 lines, `guardedDial` in it) and adds `client: safehttp.Client(10 * time.Second)` to `notify/webhook.go`. It is the commit that adds the file |
| 2 | The DESIGN sentence exempting the identity-provider URLs first appears in b682ac4d, 2026-09-15 | TRUE | `git show b682ac4d`: adds "The SAML metadata and OIDC issuer URLs are ..." to `docs/DESIGN.md` |
| 3 | The three C-15 ranges were added in 635ca570, 2026-11-28 | TRUE | The commit adds `0.0.0.0/8`, `2002::/16` and `2001::/32`; its subject ends "(C-15)" |
| 4 | Webhook requests use `safehttp.Client`, built with a 10-second timeout (Decision) | TRUE | `NewWebhookDispatcher`: `safehttp.Client(10 * time.Second)` |
| 5 | The dialer resolves the host, checks every resolved address, and dials the first checked address by IP | TRUE | `guardedDial`: the loop over `ips`, then `net.JoinHostPort(ips[0].IP.String(), port)` |
| 6 | The client returns a 3xx and does not follow it | TRUE | `CheckRedirect` returns `http.ErrUseLastResponse`; `TestClient_DoesNotFollowRedirects` |
| 7 | It has no proxy; `HTTP_PROXY` and similar are ignored | TRUE | The `Transport` sets no `Proxy`; `TestClient_IgnoresProxyEnvironment` exists |
| 8 | `checkIP` refuses loopback, private, link-local unicast and multicast, unspecified, multicast and interface-local multicast | TRUE | The `switch` in `checkIP` |
| 9 | An IPv4-mapped IPv6 address is unwrapped and checked again | TRUE | `if v4 := ip.To4(); v4 != nil && !ip.Equal(v4) { return checkIP(v4) }` |
| 10 | `extraInternalRanges` adds 17 CIDRs, as listed | TRUE | Counted 17 in the source; the note's list has the same 17 in the same order |
| 11 | `2001::/23` is not refused as a whole | TRUE | Only `2001::/32` and `2001:db8::/32` are listed; the neighbours test admits `2001:1::1` and `2001:3::1` |
| 12 | A name that resolves to no address is an error | TRUE | `len(ips) == 0`; `TestGuardedDial_AnEmptyAnswerIsAnError` requires an error and no dial |
| 13 | `ValidateURL` is called in the webhook create and update handlers | TRUE | `handler_admin_credentials.go` line 896 (in `handleCreateWebhook`) and line 1077 (in `handleUpdateWebhook`). They are the only two callers outside tests |
| 14 | `ValidateURL` accepts only `http` and `https`, needs a host, bounds its lookup at 10 seconds and runs `checkIP` on every address | TRUE | `ValidateURLContext`; `validateLookupTimeout = 10 * time.Second`. Both handlers call `ValidateURL`, the form that carries the bound |
| 15 | The stored class is one of seven values (`DeliveryErrors`) | TRUE | Seven constants and a seven-element slice in `notify/webhook.go` |
| 16 | For a failed request `classifyDeliveryError` picks one of the six other than `http_status`; `blocked_address` is tested first | TRUE | The `switch`: blocked address, timeout, DNS, TLS, connection, then `other`. Six outcomes; `errors.Is(err, safehttp.ErrBlockedAddress)` is the first case |
| 17 | `http_status` is stored when a response came back outside 2xx | TRUE | `resp.StatusCode < 200 \|\| resp.StatusCode >= 300` gives `Error: DeliveryHTTPStatus` |
| 18 | DESIGN lists the same seven for a hook's last delivery; "Other protections" names three, and that is not a full list | TRUE | See the recheck table above |
| 19 | Ports are not restricted; DESIGN accepts that the class shows whether a host and port answered | TRUE | DESIGN "Other protections": "Outbound ports are not restricted ... That is accepted: only an administrator can configure a hook" |
| 20 | The SAML metadata URL and the OIDC issuer URL are not address-checked | TRUE | `saml.go` and `oidc.go` build plain `http.Client` values and do not import `safehttp`; the only `safehttp` importers outside tests are `notify/webhook.go` and `handler_admin_credentials.go` |
| 21 | Both are step-up settings | TRUE | `settingPolicy`: `KeySAMLMetadataURL: stepUp`, `KeyOIDCIssuerURL: stepUp` |
| 22 | `PUT /api/v1/admin/saml` and `PUT /api/v1/admin/oidc` need a session and always step up | TRUE | `route_policy_test.go` lines 122 and 129: `classSession`, `stepUpAlways` |
| 23 | The reputation lookups do not use the guarded client | TRUE | As claim 20: `reputation/client.go` is not an importer |
| 24 | "The test file ties three of the extra refused ranges (`0.0.0.0/8`, `2002::/16` and `2001::/32`) to review item C-15, in the comment on `TestCheckIP_RefusesTheC15Ranges`" (Decided by), and "The test's comment names three of the ranges as review item C-15" (Tests) | IMPRECISE | The comment reads "C-15: three ranges Go's IsPrivate and the old list did not cover." It gives the count and does not name the ranges. Which three is known from commit 635ca570 (claim 3), not from the comment |
| 25 | DESIGN names C-15 only in the heading "Webhooks (C-08, DE-7, C-15)", and the text under it does not mention address ranges | TRUE | Heading at DESIGN line 7133; the section's uses of "address" are about the hook's URL and step-up, not ranges |
| 26 | DESIGN's "Other protections" dates the newer ranges to "the 1.3.0 hardening" | TRUE | DESIGN line 6445 |
| 27 | `TestCheckIP_RefusesTheC15Ranges`: 23 addresses, each refused with `ErrBlockedAddress` | TRUE | Counted 23 table rows; `require.ErrorIs(t, err, ErrBlockedAddress)` |
| 28 | `TestGuardedDial_DialsTheVettedAddressNotTheName` and `TestGuardedDial_EveryResolvedAddressIsChecked` | TRUE | The first requires the dialed string to be the IP and port; the second has six sets with one internal record in any position, each refused with nothing dialed |
| 29 | `TestCheckIP_C15RangesDoNotSwallowPublicNeighbours` | TRUE | 21 public neighbours are allowed, among them `2001:1::1` and `2001:3::1` |
| 30 | Consequences: an operator's own NAT64 prefix or an ISATAP address is not refused, and DESIGN accepts that | TRUE | DESIGN: "The list is closed and cannot be complete ... neither can be listed" |

## Number recounts

- 17 CIDRs: counted 17 in `extraInternalRanges` and 17 in the note.
- Seven delivery classes, six from the classifier: correct.
- 23 addresses in the C-15 test: correct.
- 10 seconds twice (client timeout, save-time lookup bound): both correct, and they are different constants. The dialer has its own 10-second dial timeout (`net.Dialer{Timeout: 10 * time.Second}`), which the note does not mention.
- Six tests under "Tests that pin it", plus the empty-answer test in the Decision: all seven exist.

## Gaps a rebuilder would have to guess

- The client also sets `TLSHandshakeTimeout` and `ResponseHeaderTimeout` to the same timeout, and the dialer has a 10-second dial timeout.
- DESIGN lists `0.0.0.0/8` before the words "since the 1.3.0 hardening", although commit 635ca570 added it in 1.3.0 with the other two. The note reports both sources correctly and does not point out that they disagree.
- The save-time check answers the administrator; the note does not give the status code of a refused URL.

## Diagram check

No diagram in the note.

## Required fixes

1. Decided by. Old: `The test file ties three of the extra refused ranges (`0.0.0.0/8`, `2002::/16` and `2001::/32`) to review item C-15, in the comment on `TestCheckIP_RefusesTheC15Ranges`.` New: `The test file ties three of the extra refused ranges to review item C-15: the comment on `TestCheckIP_RefusesTheC15Ranges` says "C-15: three ranges" and does not name them. Commit 635ca570 shows they are `0.0.0.0/8`, `2002::/16` and `2001::/32`.`
2. Tests that pin it. Old: `The test's comment names three of the ranges as review item C-15.` New: `The test's comment says three of the ranges are review item C-15.`

## Open questions in the note

None. The false question of the second draft is gone, and none is needed.

## Not checked

- No Go test was run; test bodies were read.
- `TestClient_IgnoresProxyEnvironment` was read to its comment only, not its whole body.
- The seven values of the CHECK constraint in migration "000034" were not probed in a database.
