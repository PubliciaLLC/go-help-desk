---
title: "Review: adr-0027-outbound-address-checks (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0027-outbound-address-checks (recheck)

Second-pass accuracy review of [[adr-0027-outbound-address-checks]] at the pinned commit, after the note failed its first review ([[adr-0027-outbound-address-checks-review]]). Reviewer: Fable. Zero-tolerance area (outbound address checks, SSRF).

## Verdict

**FAIL.** The first-round WRONG claim and the imprecise alternative are fixed, and the fixes are true. But the text added for first-round gap 6 is wrong: the note now says DESIGN.md names three delivery error classes while the code stores seven, and asks the owner to reconcile them. DESIGN.md lists all seven, in "Notifications (v1)". The first reviewer's gap 6 was itself mistaken, and the fixer followed it. 25 new claims checked: 1 wrong, 2 imprecise, 0 unverifiable. One open question is not real.

Everything about the dialer, the ranges, the save-time check and the identity-provider exception is true, and the fixer rightly corrected the first reviewer on the reputation client. The failure is confined to one paragraph and its callout.

## First-round findings

| # | First-round finding | Fixed | Is the fix true | Evidence |
|---|---|---|---|---|
| 14 (WRONG) | "Restricting ports ... DESIGN gives the stored error class as the reason it is not needed" | yes | TRUE | Now: DESIGN records the cost and accepts it. DESIGN, "Other protections": "Outbound ports are not restricted, and the error class stored with a failed delivery ... tells the administrator ... That is accepted: only an administrator can configure a hook" |
| 13 (IMPRECISE) | Save-time-only alternative cited to DESIGN as considered | yes | TRUE | Now marked "Inferred"; the quoted "at the moment of connection" is DESIGN's text |
| Citation | Sources listed `.claude/CLAUDE.md` | yes | TRUE | The line is gone |
| Gap 1 | The two `PUT` routes | yes | TRUE | `route_policy_test.go`: `PUT /api/v1/admin/saml` and `PUT /api/v1/admin/oidc` are `classSession` with `stepUpAlways`; `routes.go` puts `DenyMachineCredentials` and `RequireRecentAuth` on both |
| Gap 2 | All 17 ranges | yes | TRUE | Recount below |
| Gap 3 | IPv4-mapped unwrap | yes | TRUE | `checkIP`: `if v4 := ip.To4(); v4 != nil && !ip.Equal(v4) { return checkIP(v4) }` |
| Gap 4 | A name with no address is an error | yes | TRUE | `guardedDial`: `len(ips) == 0` returns an error; `TestGuardedDial_AnEmptyAnswerIsAnError` requires an error and no dial |
| Gap 5 | `ValidateURL` scheme, host and 10-second bound | yes | TRUE | `ValidateURLContext` and `validateLookupTimeout = 10 * time.Second` |
| Gap 6 | "DESIGN names three, the code has at least five": add a question | yes | **NOT TRUE** | See new claim 12. The first reviewer did not search DESIGN beyond "Other protections" |
| Gap 7 | "`reputation/client.go` also imports `safehttp`" | corrected | TRUE (the fixer is right, the first reviewer was wrong) | `backend/internal/reputation/client.go` does not import `safehttp`; the word appears only in the comment on `WithBaseURL`. Its client is a plain `http.Client`. The non-test importers are `notify/webhook.go` and `handler_admin_credentials.go` |

## New claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | The reputation lookups do not use the guarded client (Decision) | TRUE | `reputation/client.go#newClient` builds `&http.Client{Timeout: 15 * time.Second, ...}` | none |
| 2 | Their provider base URLs are fixed in code (Decision) | TRUE | Constants `vtBaseURL`, `mdBaseURL`, `psBaseURL`, `clBaseURL`; `WithBaseURL` is "Not wired to a setting" | none |
| 3 | A comment on the base-URL option says an operator-typed base URL must go through `internal/safehttp` (Decision) | TRUE | Comment on `WithBaseURL`: "it must not become one without going through internal/safehttp" | none |
| 4 | `checkIP` refuses loopback, private, link-local unicast and multicast, unspecified, multicast and interface-local multicast (Decision) | TRUE | The `switch` in `checkIP`, in that order with the extra ranges before multicast | none |
| 5 | `::ffff:10.0.0.5` is refused through the unwrap (Decision) | TRUE | The unwrap re-enters `checkIP` with the 4-byte form; `IsPrivate` then refuses 10.0.0.5. Note: Go's `IsPrivate` already unwraps a mapped address, so this example is refused at the second case; the unwrap is what catches a mapped address in the extra ranges, which the test pins with `::ffff:100.100.100.200` | none |
| 6 | `extraInternalRanges` adds 17 CIDRs, as listed (Decision) | TRUE | Recount below: 17, the same 17, in the same order | none |
| 7 | `2001::/23` is not refused as a whole (Decision) | TRUE | Only `2001::/32` and `2001:db8::/32`; `TestCheckIP_C15RangesDoNotSwallowPublicNeighbours` allows `2001:1::1` and `2001:3::1` | none |
| 8 | The dialer checks every resolved address and dials the first by IP (Decision) | TRUE | `guardedDial`: loop over all, then `net.JoinHostPort(ips[0].IP.String(), port)` | none |
| 9 | No proxy; `HTTP_PROXY` ignored; pinned by `TestClient_IgnoresProxyEnvironment` (Decision) | TRUE | Test sets four proxy variables, requires `Transport.Proxy` nil, the two dials to the target's address, and no connection to the proxy | none |
| 10 | `ValidateURL` is called in the webhook create and update handlers (Decision) | TRUE | `handleCreateWebhook` (`safehttp.ValidateURL(body.URL)`) and `handleUpdateWebhook` (`safehttp.ValidateURL(*body.URL)`) | none |
| 11 | "The classifier stores one of seven values ... (`DeliveryErrors`)" (Decision) | IMPRECISE | The stored class is one of seven, and `DeliveryErrors` lists seven. The classifier, `classifyDeliveryError`, returns six of them; `http_status` is set where a response came back and was not 2xx | "The stored class is one of seven values: ... (`DeliveryErrors`). `classifyDeliveryError` picks among six of them for a failed request; `http_status` is set when a response came back and was not 2xx." |
| 12 | "DESIGN names three of them (`timeout`, `connection`, `tls`)", and the callout "DESIGN names three delivery error classes and the code stores seven ... The owner should confirm that DESIGN's list is meant to be complete, or update it" (Decision) | **WRONG** | DESIGN.md lists all seven. "Notifications (v1)", webhook paragraph: "on failure a class (`http_status`, `timeout`, `dns`, `tls`, `blocked_address`, `connection`, `other`)". `blocked_address` appears twice more in the same section. The three in "Other protections" are the classes that reveal whether a host and port answered, not a list of all classes. There is no disagreement between DESIGN and the code, and nothing for the owner to confirm | Replace the two sentences and delete the callout; see required fix 1 |
| 13 | The identity-provider URLs are not address-checked (Decision) | TRUE | `fetchIdPMetadata` uses `&http.Client{Timeout: metadataFetchTimeout}` or a copy of the caller's client; `NewOIDCProvider` puts `&http.Client{Timeout: oidcFetchTimeout}` in the context. Neither file imports `safehttp` | none |
| 14 | They are restricted by step-up settings (Decision) | TRUE | `settingPolicy`: `KeySAMLMetadataURL: stepUp`, `KeyOIDCIssuerURL: stepUp` | none |
| 15 | The two `PUT` routes need a session and always step up (Decision) | TRUE | See first-round gap 1 above | none |
| 16 | "DESIGN attributes the extra refused ranges to review item C-15 (heading "Webhooks (C-08, DE-7, C-15)")" (header, Decided by) | IMPRECISE | DESIGN names C-15 once, in that heading, and the text under the heading does not mention address ranges. "Other protections" dates the newer ranges to "the 1.3.0 hardening". What ties the ranges to C-15 is the test file: the comment "C-15: three ranges Go's IsPrivate and the old list did not cover" and the test name `TestCheckIP_RefusesTheC15Ranges` | "not recorded. The test file ties the newer ranges to review item C-15, which DESIGN names in the heading "Webhooks (C-08, DE-7, C-15)"; DESIGN dates them to the 1.3.0 hardening and gives no day or decider." |
| 17 | Alternative: refusing all of `2001::/23`; the range holds globally reachable assignments | TRUE | DESIGN: "not refused as a whole because it holds globally reachable assignments" | none |
| 18 | Consequence: an operator's NAT64 prefix or an ISATAP address is not refused; DESIGN accepts that | TRUE | DESIGN: "The list is closed and cannot be complete ..." | none |
| 19 | Consequence: the operator has no switch to allow a private webhook host | TRUE | No setting or option disables the guard; `NewWebhookDispatcher` always uses `safehttp.Client(10 * time.Second)` | none |
| 20 | `TestGuardedDial_DialsTheVettedAddressNotTheName` (Tests) | TRUE | Requires the one dialed address to be the first vetted IP with the port, for v4, v6 and a two-address answer | none |
| 21 | `TestGuardedDial_EveryResolvedAddressIsChecked` (Tests) | TRUE | Six answers with one internal record in either position; requires `ErrBlockedAddress` and no dial | none |
| 22 | `TestClient_DoesNotFollowRedirects` (Tests) | TRUE | Requires `CheckRedirect` to return `http.ErrUseLastResponse` | none |
| 23 | `TestCheckIP_RefusesTheC15Ranges` (Tests) | TRUE | 23 address cases over the extra ranges and their embeddings; each requires `ErrBlockedAddress` | none |
| 24 | "Do not follow redirects ... following it turns a POST into a bodyless GET" (Do not fix) | TRUE | Comment on `CheckRedirect` in `newClient` | none |
| 25 | Sources: `ValidateURLContext` and `NewWebhookDispatcher` | TRUE | Both are declared; `NewWebhookDispatcher` is where the guarded client is built | none |

## Number recounts

- `extraInternalRanges`: **17** CIDRs. In file order: `100.64.0.0/10`, `192.0.0.0/24`, `198.18.0.0/15`, `240.0.0.0/4`, `64:ff9b::/96`, `0.0.0.0/8`, `2002::/16`, `2001::/32`, `64:ff9b:1::/48`, `::/96`, `fec0::/10`, `100::/64`, `2001:db8::/32`, `192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`, `192.88.99.0/24`. The note's list is the same.
- Delivery error classes: **seven** in `DeliveryErrors`, **seven** in the CHECK of migration 000034 besides the empty string, **seven** in DESIGN, "Notifications (v1)".
- `ValidateURL` lookup bound: 10 seconds. Webhook client timeout: 10 seconds (not stated in the note).
- Tests cited: eight distinct tests; all exist and were opened.

## Open questions check

The note's one `[!question]` callout is not real. DESIGN and the code agree on seven classes. Delete it.

## Gaps

1. The webhook client's timeout (10 seconds, also used for the TLS handshake and the response header) is not in the note.
2. `ValidateURL` also resolves the name and runs `checkIP` on every address; the note says the URL "is also checked when it is saved" without saying the same ranges apply.
3. `ErrBlockedAddress` is what the delivery classifier tests for to store `blocked_address`. Not stated.

## Diagram check

No diagram in the note.

## Required fixes

1. Decision, the ports paragraph. Old: `The classifier stores one of seven values: `http_status`, `timeout`, `dns`, `tls`, `blocked_address`, `connection` and `other` (`DeliveryErrors`). DESIGN names three of them (`timeout`, `connection`, `tls`).` New: `The stored class is one of seven values: `http_status`, `timeout`, `dns`, `tls`, `blocked_address`, `connection` and `other` (`DeliveryErrors`), the same seven that DESIGN lists under "Notifications (v1)". DESIGN's "Other protections" names the three that show whether a host and port answered (`timeout`, `connection`, `tls`).` Then delete the whole `[!question]` callout below it, and add a `spec:` citation to "Notifications (v1)".
2. Header, Decided by: see new claim 16.

## Could not check

- No Go test was run.
- Whether any other outbound fetch (the update check, the antivirus daemon address) should use the guard; the note does not claim either.
