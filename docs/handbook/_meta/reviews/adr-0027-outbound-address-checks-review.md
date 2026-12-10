---
title: "Review: adr-0027-outbound-address-checks"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0027-outbound-address-checks

Accuracy review of [[adr-0027-outbound-address-checks]] at the pinned commit. Zero-tolerance area (outbound address checks, SSRF).

## Summary verdict

**FAIL.** One WRONG claim in a zero-tolerance note: the "Restricting ports" alternative reverses what DESIGN.md says about the stored error class. One imprecise alternative. The dialer, the ranges, the save-time check and the identity-provider exception all match the code.

Counts: 20 claims checked, 1 wrong, 1 imprecise, 0 unverifiable.

Recount of the refused ranges in `backend/internal/safehttp/safehttp.go`:

- By method in `checkIP`: loopback, private (RFC 1918 and IPv6 unique-local), link-local unicast and multicast, unspecified, multicast and interface-local multicast. An IPv4-mapped IPv6 address is unwrapped and checked again.
- `extraInternalRanges` has **17** CIDRs: `100.64.0.0/10`, `192.0.0.0/24`, `198.18.0.0/15`, `240.0.0.0/4`, `64:ff9b::/96`, `0.0.0.0/8`, `2002::/16`, `2001::/32`, `64:ff9b:1::/48`, `::/96`, `fec0::/10`, `100::/64`, `2001:db8::/32`, `192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`, `192.88.99.0/24`. DESIGN's list in "Other protections" has the same 17. The ADR states no number.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Webhook requests use `safehttp.Client` | Decision | TRUE | `notify/webhook.go`: `client: safehttp.Client(10 * time.Second)` | none |
| 2 | The dialer resolves the host, checks every resolved address and dials the first checked address by IP | Decision | TRUE | `guard.guardedDial`: loop `checkIP` over all, then dial `ips[0]` as a literal | none |
| 3 | The client returns a 3xx and does not follow it | Decision | TRUE | `CheckRedirect` returns `http.ErrUseLastResponse` | none |
| 4 | It has no proxy, so `HTTP_PROXY` is ignored | Decision | TRUE | the `Transport` sets no `Proxy`; `TestClient_IgnoresProxyEnvironment` exists | Cite that test |
| 5 | Refused: loopback, private, link-local, unspecified and multicast, plus the extra ranges | Decision | TRUE | recount above | none |
| 6 | `2001::/23` is not refused as a whole | Decision | TRUE | only `2001::/32` and `2001:db8::/32` are listed; `TestCheckIP_C15RangesDoNotSwallowPublicNeighbours` exists | none |
| 7 | A URL is also checked at save by `ValidateURL` in the create and update handlers | Decision | TRUE | `handler_admin_credentials.go`: `safehttp.ValidateURL` inside `handleCreateWebhook` and `handleUpdateWebhook` | none |
| 8 | The dial-time check is the one that counts | Decision | TRUE | `ValidateURL` comment: "a convenience, not the boundary: the dialer is the boundary" | none |
| 9 | Ports are not restricted | Decision | TRUE | DESIGN: "Outbound ports are not restricted" | none |
| 10 | The stored error class (`timeout`, `connection`, `tls`) tells the administrator whether a host and port answered; accepted because only an administrator configures a hook | Decision | TRUE | DESIGN: "That is accepted: only an administrator can configure a hook, and the class is all they see" | none |
| 11 | The SAML metadata URL and the OIDC issuer URL are not address-checked | Decision | TRUE | DESIGN: "deliberately *not* address-checked"; no `safehttp` use in `domain/auth` | none |
| 12 | They are restricted by the step-up settings that set them | Decision | TRUE | `KeySAMLMetadataURL` and `KeyOIDCIssuerURL` are `stepUp` rows | see gap 1 |
| 13 | Alternative: "Checking only at save time", cited to DESIGN | Alternatives rejected | IMPRECISE | DESIGN says targets are checked "at the moment of connection" and why. It does not present save-time-only as a considered alternative. The code comment on `ValidateURL` is the closer source | Cite the `ValidateURL` comment and mark the alternative as inferred |
| 14 | Alternative: "Restricting ports. Not built, and DESIGN gives the stored error class as the reason it is not needed." | Alternatives rejected | **WRONG** | DESIGN gives no reason port restriction is "not needed". It says ports are not restricted, that the stored error class therefore reveals whether a host and port answered, and that this disclosure is accepted because only an administrator configures a hook. The error class is the leak, not the reason. The Decision section of the same ADR states it correctly | "Restricting ports. Not built. DESIGN records the cost (the stored error class shows whether a host and port answered) and accepts it, because only an administrator configures a hook." |
| 15 | Alternative: address-checking the identity-provider URLs | Alternatives rejected | TRUE | DESIGN: "a self-hosted identity provider on a private network is a normal topology" | none |
| 16 | Alternative: refusing all of `2001::/23` | Alternatives rejected | TRUE | DESIGN: "because it holds globally reachable assignments" | none |
| 17 | The list cannot be complete: an operator's NAT64 prefix or an ISATAP address is not refused | Consequences | TRUE | DESIGN: "The list is closed and cannot be complete" | none |
| 18 | `TestGuardedDial_DialsTheVettedAddressNotTheName` and `TestGuardedDial_EveryResolvedAddressIsChecked` | Tests | TRUE | the first requires the dialed address to be the first vetted IP literal; the second requires a blocked error and no dial when any record is private, in either order | none |
| 19 | `TestClient_DoesNotFollowRedirects` and `TestCheckIP_RefusesTheC15Ranges` | Tests | TRUE | the first asserts `ErrUseLastResponse`; the second has 23 address cases over the extra ranges and their embeddings | none |
| 20 | Date and decider not recorded; C-15 named in the heading "Webhooks (C-08, DE-7, C-15)" | header | TRUE | that heading exists; "Other protections" says "since the 1.3.0 hardening" | none |

## Citation check

The Sources list ends with `.claude/CLAUDE.md`, section "Recorded architecture decisions". No bullet there is about webhook targets or outbound requests. Remove the line.

## Gaps

1. The identity-provider URLs can also be set through `PUT /api/v1/admin/saml` and `PUT /api/v1/admin/oidc`. Both rows in `routePolicy` are `session` with step-up `always`. "Restricted by the step-up settings" covers the settings PATCH only; name these two routes.
2. The 17 extra ranges are given as "for example" with five named. A rebuilder needs all 17; list them (they are in DESIGN and above).
3. The IPv4-mapped unwrap in `checkIP` is what stops `::ffff:10.0.0.5`. Not mentioned.
4. A name that resolves to no address is an error (`TestGuardedDial_AnEmptyAnswerIsAnError`). Not mentioned.
5. `ValidateURL` accepts only `http` and `https`, needs a host, and bounds its lookup at 10 seconds. Not mentioned.
6. The ADR lists three delivery error classes, as DESIGN does. The classifier in `notify/webhook.go` has more: a refused address is `DeliveryBlockedAddress` and a failed lookup is `DeliveryDNS`, beside timeout, TLS and connection. A rebuilder who stores three classes would lose the one that says "this target was refused". Add a question callout: DESIGN names three, the code has at least five.
7. `backend/internal/reputation/client.go` also imports `safehttp`. So the guarded client is not only the webhook client. The ADR's title and Decision speak of webhooks alone. Say which other outbound fetches use the guard (reputation lookups do) and which do not (the identity-provider fetches; the update check and the antivirus daemon address were not traced in this review). At the pin the non-test importers are `notify/webhook.go`, `handler_admin_credentials.go` and `reputation/client.go`.

## Diagram check

No diagram in the note.

## Required fixes

1. Rewrite the "Restricting ports" alternative (claim 14).
2. Re-cite and mark as inferred the "save time only" alternative (claim 13).
3. Remove the CLAUDE.md source line.
4. Name the two `PUT` routes (gap 1) and list all 17 ranges (gap 2).

## Could not check

- That `fetchIdPMetadata` and `NewOIDCProvider` use a plain client in every path. The absence of a `safehttp` import in `backend/internal/domain/auth` was confirmed; the functions were not read in full.
- No Go test was run.
