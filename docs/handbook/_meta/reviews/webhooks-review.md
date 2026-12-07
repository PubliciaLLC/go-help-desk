---
title: "Review: webhooks"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: webhooks

Accuracy review of [[webhooks]] at the pinned sha. Reviewer: Fable. Zero-tolerance note (security, SSRF): every numbered rule and every edge case was traced to code. No database-backed Go test was run this round (the shared Postgres was in use by a full-suite run); test bodies were read instead. One scratch database (`hb_rev_wcp7`) was built from the migrations for schema probes and dropped.

## Verdict

**PASS WITH FIXES.** 101 claims checked: 0 wrong, 9 imprecise, 1 unverifiable.

No statement in the note contradicts the code. The retry schedule, the address-range list, the step-up and re-point decision on the locked row, the per-hook row id, the 25-row history cap and the redelivery refusal codes are all correct. The nine imprecise items are omissions or loose wording that would make a rebuilder guess; four of them are material for a zero-tolerance note and must be fixed before `status: reviewed`: the pause concept (it says only re-approval ends a pause), rule 48 (the ordered list leaves out the delivery lookup), rule 43 (the result list leaves out `dropped`) and rule 35 (the wire form of the V2 signature is not stated).

## Claims: rules

| # | Claim | Verdict | Evidence | Fix |
|---|---|---|---|---|
| R1 | Admin router requires the administrator role and a second factor for every route | IMPRECISE | `routes.go#Server.adminRouter` uses `RequireRole(user.RoleAdmin)` and `RequireMFA`. `middleware/auth.go#RequireMFA` refuses an actor that owes a password change or whose `MFAPassed` is false. A login that owed no factor has `MFAPassed` true (comment in `handler_me.go` and `handler_passkeys.go`), and key and bearer actors are built with `MFAPassed: true`. So it is "sign-in complete", not "has a second factor". The citation is `handleCreateWebhook`, which shows neither check. | Say "requires the administrator role and a session that has passed any second factor it owes (`RequireMFA`)", and cite `routes.go#Server.adminRouter` and `middleware/auth.go#RequireMFA`. |
| R2 | Create: key or client `403 session_required`, stale session `403 reauth_required`, checked before the handler | TRUE | Route: `DenyMachineCredentials, RequireRecentAuth(time.Now)`; `RecentAuthOrRefuse`; `RecentAuthWindow = 15 * time.Minute`. The handler asks again. | none |
| R3 | Re-approve needs the same session-only, step-up rule | IMPRECISE (citation) | True: the route carries `DenyMachineCredentials, RequireRecentAuth`. The cited `handleReapproveWebhook` only calls `refuseMachine`; it does not ask for step-up. | Add `(src: backend/internal/server/routes.go#Server.adminRouter)`; say the step-up is in the route only. |
| R4 | Edit refused to machines in route and handler | TRUE | Route `DenyMachineCredentials`; `refuseMachine` first line of `handleUpdateWebhook`. | none |
| R5 | Address change or turning on needs proof; asked before the address is judged | TRUE | `repoints`/`turnsOn` computed from the peeked row, `RecentAuthOrRefuse` before `safehttp.ValidateURL`. | none |
| R6 | Decision made again on the locked row | TRUE | `UpdateWebhookAudited` calls `lockWebhook` (`GetWebhookConfigForUpdate`, `auth.sql:245`, `FOR UPDATE`), then `mutate` = `applyTo(before, fresh)`; `errNeedsProof` rolls back. | none |
| R7 | Raw-string comparison | TRUE | `*p.url != before.URL` in `applyTo`; same in the handler's early look. | none |
| R8 | Address change clears `api_key_id`; resend keeps it | TRUE | `after.APIKeyID = nil` only inside the changed-URL branch. | none |
| R9 | Delete needs no proof; a key with `webhooks:write` may delete | TRUE | `r.Delete("/{id}", ...)` under `RequireResource(webhooks)` only. | none |
| R10 | Key lists and reads history with `webhooks:read`; redeliver needs `webhooks:write` and `tickets:read` | TRUE | `RequireResource` maps GET to read, other methods to write; redeliver adds `RequireScope(tickets:read)`. | none |
| R11 | Shared decoder refusals | TRUE | `respond.go#decodeJSON`: 415, 413 over 1 MiB, `unknown_field`. | none |
| R12 | Events required; `*` or one of 17 names, exact | TRUE | `checkEvents`; `WebhookEvents` has 17 entries; `IsWebhookEvent` is exact. | none |
| R13 | URL parse, scheme, host, no internal address; blank fails the scheme check | TRUE | `ValidateURLContext`. | none |
| R14 | Secret floor 16 runes; blank unchecked | TRUE | `checkWebhookSecret`, `minWebhookSecretRunes = 16`. | none |
| R15 | Payload format list, default raw, matching CHECK at 000026:12 | TRUE | `validPayloadFormat`, `Format.IsValid`, migration line 12. | none |
| R16 | `enabled` defaults true | TRUE | `handleCreateWebhook`. | none |
| R17 | "Absent or `null` (on PATCH, which clears it) or `{}` means no filter" | IMPRECISE | On create all three mean no filter. On PATCH an absent `filter` keeps the stored one (`patch.filter` stays nil); `null` and `{}` clear it (`len(body.Filter) > 0` is true for the four bytes `null`, which decode to the zero filter). The sentence reads as if an absent filter on PATCH also clears. | "On create, absent, `null` and `{}` all mean no filter. On PATCH, absent keeps the stored filter; `null` or `{}` clears it; an object replaces the whole filter." |
| R18 | Filter check order; 200-id cap on `type_ids` and `item_ids` | TRUE | `checkFilter` then `checkFilterTypesAndItems`. See gap 3 for what is unstated. | none |
| R19 | Allow-list semantics; empty admits all | TRUE | `WebhookFilter.Admits`, `IsEmpty`. See gap 4. | none |
| R20 | Priorities are the four levels | TRUE | `ticket.Priority.Valid`. | none |
| R21 | Secret never sent; `url_masked` always; full `url` to sessions only | TRUE | `Secret json:"-"`; `newWebhookView(wh, !isMachine(r))`. | none |
| R22 | URL change clears last result and history in the same write | TRUE | `UpdateWebhookConfig` CASE expressions (`auth.sql:172`), `DeleteWebhookDeliveries` in `Store.UpdateWebhook`, inside the audited transaction. | none |
| R23 | Audit entry in the same transaction | TRUE | The four `*Audited` methods use `inTx` and `writeEntry`. | none |
| R24 | Audit state keys; host only | TRUE | `webhookState`, `hostOf` (`u.Hostname()`, no port). See gap 6. | none |
| R25 | `url_changed`, `signature_changed`; no entry when nothing changed | TRUE | `webhookUpdatedEntry`. | none |
| R26 | Raises no events of its own | TRUE | `Dispatch` only forwards. | none |
| R27 | Fan-out: one row per enabled, unpaused, subscribed, admitted hook | TRUE | `fanOut`; `ListEnabledWebhookConfigs`. | none |
| R28 | Per-hook row id is a SHA-1 UUID of the fan-out row id and the hook id; repeats ignored | TRUE | `uuid.NewSHA1(parent, hook.ID[:])`; `EnqueueNotification ... ON CONFLICT (id) DO NOTHING`. See gap 7. | none |
| R29 | Subscription rule, opt-in kinds, `guest.link_resent` never | TRUE | `subscribedKinds`; `OptInWebhookEvents`; guard at the top of `Dispatch`. | none |
| R30 | Told under the first subscribed kind | TRUE | `forHook`: `ev.Type, ev.Kinds = kinds[0], kinds`. | none |
| R31 | Every attempt re-checks and "drops the row, with a reason" | IMPRECISE | Order and reasons are right (`disabled`, `paused`, `unsubscribed`, `url_changed`, `filter`, `unbuildable`; URL compared by SHA-256, `urlHash`). But the reason is written only onto a history entry that says `retrying` (`MarkWebhookDeliveryDropped ... AND retrying`). A row dropped on its first attempt leaves no history entry at all (`markDropped` comment; `webhook_deliveries.sql:16`). | Add: "The reason is recorded only when the delivery already has a `retrying` history entry, which becomes `result: dropped` with `drop_reason`. A row dropped on its first attempt writes nothing." Cite `backend/queries/webhook_deliveries.sql:16`. |
| R32 | Deleted hook: settled with no history | TRUE | `errors.Is(err, auth.ErrNotFound)` returns nil. | none |
| R33 | Signs with the current secret | TRUE | `post` reads `hook.Secret` from the hook loaded at this attempt. | none |
| R34 | POST, JSON, `X-GHD-Delivery`, `X-GHD-Event` | TRUE | `post`. | none |
| R35 | Signature headers | IMPRECISE | Correct as far as it goes. The rule gives "hex, prefixed `sha256=`" for the two body-only headers but not for `X-GHD-Signature-V2`, whose value is also `"sha256=" + hex(HMAC)`; the signed string is `ts + "." + deliveryID.String() + "." + body` with the HMAC keyed by the secret's bytes. The checklist claims the signature scheme is reproducible from the note. | "`X-GHD-Signature-V2` is `sha256=` followed by the lower-case hex HMAC-SHA256, keyed with the secret's bytes, of `<X-GHD-Timestamp>.<X-GHD-Delivery>.<body>` (the timestamp in decimal, the delivery id in canonical UUID form, the body bytes as sent)." |
| R36 | Blank secret: no signature headers | TRUE | `if hook.Secret != ""`. | none |
| R37 | 2xx success, else `http_status`; redirects not followed | TRUE | `post`; `CheckRedirect` returns `http.ErrUseLastResponse`. | none |
| R38 | Retry classes | TRUE | `shouldRetry`. | none |
| R39 | 30 s doubling, cap 1 h, eight attempts, `Retry-After` replaces when longer up to 1 h; delays 30 to 1920 s | TRUE | `defaultBackoff`; `MaxAttempts: 8`; `Worker.deliver` (`ra.After > delay`, `min(ra.After, maxRetryAfter)`); `ClaimNotifications` increments `attempts` on claim, so the first attempt has `Attempts == 1` and the delay after attempt 7 is 30 s x 64 = 1920 s. `TestDefaultBackoff` pins 1 -> 30 s, 2 -> 1 min, 4 -> 4 min, 20 -> 1 h. | none |
| R40 | Final failure keeps ids only; history says `retrying: false` | TRUE | `scrubFailedRow` writes `historyEvent(ev)`; `recordAttempt(..., retry && !LastAttempt(ctx))`. | none |
| R41 | Failed row kept 30 days | TRUE | `KeepFailed: 30 * 24 * time.Hour`; hourly cleanup. | none |
| R42 | Last result replaced only by a newer attempt for the same URL | TRUE | `RecordWebhookDelivery` (`auth.sql:221`). | none |
| R43 | History result is one of `ok`, `http_status`, `timeout`, `dns`, `tls`, `blocked_address`, `connection`, `other` | IMPRECISE | The list is incomplete. Since migration 000051 `result` may also be `dropped` (set by `MarkWebhookDeliveryDropped`), with a CHECK that `result = 'dropped'` exactly when `drop_reason <> ''`. Confirmed on the scratch database. The rest of the rule is right. | Add `dropped` to the list and the pairing with `drop_reason`. |
| R44 | Newest 25 kept, applied after every write | TRUE | `WebhookHistoryLimit = 25`; `RecordWebhookAttempt` upserts then prunes; `webhook_deliveries.sql:24` orders by `created_at DESC, id DESC`. | none |
| R45 | History event holds ids only | TRUE | `historyEvent` -> `keepOnly`. It also keeps `TargetWebhook`, `TargetURLHash` (a SHA-256 of the URL, not the URL) and, for opt-in kinds, `Kinds`; `ticket.linked` also keeps `link_type`. None of these is an address or text. | Optional: name these fields. |
| R46 | Chat row keeps content until sent or scrubbed; raw row ids only | TRUE | `rowFor`. | none |
| R47 | Redeliver queues under a new id, `202` | TRUE | `uuid.New()` in `Redeliver`; `http.StatusAccepted`. | none |
| R48 | Redelivery check order: exists, enabled, not paused, subscribed, filter | IMPRECISE | The order of the five named checks is right. The list leaves out the delivery lookup, which sits between "not paused" and "subscribed" (`GetWebhookDeliveryEvent`, then `ErrDeliveryNotFound`). So a disabled or paused hook answers `409` even for an unknown delivery id, and an unknown delivery on a live hook answers `404` before the subscription check. Also "the filter is not checked when the hook has no filter and sends raw bodies" describes the wrong thing: what is skipped is the ticket read (`(!hook.Filter.IsEmpty() \|\| !isRaw(hook)) && Source != nil`); an empty filter admits everything whatever the format. | "…in this order: the hook exists (`404`), is enabled (`409 webhook_disabled`), is not paused (`409 webhook_paused`), the delivery exists for that hook (`404`), the hook still subscribes to a kind of the stored event (`409 webhook_not_subscribed`), the ticket can be read when the hook has a filter (`409 webhook_filter_unverifiable`), and the filter admits the ticket as it is now (`409 webhook_filter_excludes`). The ticket is read only when the hook has a filter or does not send raw bodies." |
| R49 | Rebuild rules | TRUE | `rebuild`. A ticket that is gone is not rebuilt (headline only). | none |
| R50 | No redeliverer: `503 unavailable` | TRUE | `handleRedeliverWebhook` (after the two id checks). | none |
| R51 | Checked at save and at connection; every address vetted; first vetted address dialled | TRUE | `guardedDial`. | none |
| R52 | Refused ranges | TRUE | `checkIP` and `extraInternalRanges`: all 17 CIDRs in the note match the 17 in the code, none missing, none extra. `TestCheckIP_RefusesTheC15Ranges` covers them. See gap 8. | none |
| R53 | 10 s client, dial, TLS and header timeouts; no proxy | TRUE | `safehttp.Client(10 * time.Second)`; `net.Dialer{Timeout: 10 * time.Second}`; transport has no `Proxy`. | none |
| R54 | Save-time lookup bounded at 10 s | TRUE | Both handlers call `safehttp.ValidateURL`; `validateLookupTimeout`. | none |

## Claims: edge cases

All 34 cited tests exist under the cited path and name.

| # | Verdict | Evidence |
|---|---|---|
| E1, E2, E3 | TRUE | `TestWebhook_SecretMinimum` read: 15 two-byte runes refused, 16 accepted, blank clears, absent keeps, a stored short secret survives an unrelated PATCH. `TestSecurityWarnings_OriginRefusedIsPlainText` does assert `webhook_short_secret`; `TestSecurityWarnings_ShortWebhookSecret` in the same file is the test written for it and is the better citation. |
| E4 to E8, E10, E11 | TRUE | Code: route and handler refuse machines on create and PATCH; delete is open to a key; `applyTo` keeps `APIKeyID` unless the URL changes; `ReapproveWebhookConfig` sets NULL. Test bodies for these seven were not read line by line. |
| E9 | TRUE | `TestWebhookKeyPause_FailsClosedWhateverEndsTheKey` read: key row deleted, key expired, owner hard-deleted, owner soft-deleted, owner disabled. `ListPausedWebhookIDs` (`auth.sql:187`) evaluates this on every `GetWebhook`, `ListWebhooks` and `ListEnabledWebhooks`, with the application clock. |
| E12 | TRUE | `TestQueue_BlockedAddressIsNeverRetried` read: one attempt, `blocked_address`, not retrying, not failed. |
| E13 | TRUE | `CheckRedirect`; status stored as returned. |
| E14, E15 | TRUE | `TestQueue_RetryDecisions` read: 400, 404, 410 one request; 500, 502, 429 retried; constant 500 gives 8 requests and a failed row. |
| E16 | TRUE | `shouldRetry`, `classifyDeliveryError`. |
| E17 | TRUE | `TestRetryAfter_HugeValuesAreCappedNotWrapped` read. |
| E18 to E20, E22 | TRUE | `deliverQueued` branches. |
| E21 | TRUE | `TestQueueFilter_RowWithoutAttrsIsDeliveredWhateverTheFilterSaysNow` read; `Admits` returns `(true, false)` for a nil state and `admits` logs "not evaluated". |
| E23 | TRUE | `subscribedKinds`. |
| E24 | TRUE | `scrubFailedRow`. |
| E25 to E27 | TRUE | Prune query; `DeleteWebhookDeliveries`; `ON DELETE CASCADE` on `webhook_deliveries.webhook_id` (scratch database). |
| E28 to E31 | TRUE | Handler error mapping; `Redeliver`. `TestWebhookRedeliver_Refusals` read: it checks status codes only, and also pins `404` for another hook's delivery. |
| E32 | TRUE | `!hook.Enabled` is tested before `hook.Paused`; the handler tests `ErrWebhookPaused` first only because it wraps `ErrWebhookDisabled`. |
| E33 | TRUE | `GetWebhook` before `decodeJSON`; test read. For a machine the `403` comes first, and a bad id is `400`. |
| E34 | TRUE | `full := !isMachine(r)`. |

## Claims: other sections

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| O1 | "A paused hook receives nothing until an administrator re-approves it" (Concepts) | IMPRECISE (material) | Paused is never stored; it is worked out on every read from the live key and owner rows. So a pause ends in three ways: re-approval; a session re-point with fresh proof (rule 8 sets `api_key_id` NULL); or the cause going away, for example the key's owner being re-enabled. The third needs no administrator act on the hook. | "A paused hook receives nothing while its key, or that key's owner, is not active. Re-approving the hook, or re-pointing it in a session, cuts the tie to the key for good." |
| O2 | Hook response fields: "`filter` (`category_ids`, `priorities`, `group_ids`, `type_ids` and `item_ids` when non-empty, `invert`)" (Interfaces) | IMPRECISE | `WebhookFilter.MarshalJSON` always writes `category_ids`, `priorities` and `group_ids` as arrays, `[]` when empty, never null. Only `type_ids` and `item_ids` are omitted when empty. The sentence reads as if all five are omitted. `last_delivery` has `at`, `status`, `error`; not listed. | State the three always-present arrays and the two omitted ones; list the `last_delivery` keys. |
| O3 | Delivery record fields | TRUE | `WebhookDeliveryRecord` tags. | none |
| O4 | No MCP tool twins this feature | TRUE | No file under `backend/internal/mcp` mentions a webhook. The citation `mcp/server.go#sessionOwner` does not show this. | Cite the tool list, or say "by search". |
| O5 | Audit table: four actions, entity `webhook`, actors | TRUE | `credentials_audit.go` constants; `GetActor(r).UserID`. | none |
| O6 | `BASE_URL` builds the staff link | TRUE | `config.go` `BaseURL`; `NewWebhookDispatcher(authStore, cfg.BaseURL, ...)`. | none |
| O7 | `sla_alerts_enabled` key | TRUE (key exists; the sweep's use of it was not traced) | `KeySLAAlertsEnabled = "sla_alerts_enabled"`. | none |
| O8 | Secret stored as given, no hash | TRUE | `CreateWebhookConfig` writes `wh.Secret`. | none |
| O9 | Keys cannot create or change a hook, whatever their scopes | TRUE | `DenyMachineCredentials` is by credential type. | none |
| O10 | Open question 1: no non-test code writes a non-NULL `api_key_id`; commit `a73c2d69` | TRUE | Search for `APIKeyID` outside tests: only `after.APIKeyID = nil` and the two pass-throughs. The commit exists with the WP-G subject. | none |
| O11 | Open question 3: the server always wires the queue | TRUE | `cmd/server/main.go` line 364 to 365. | none |
| O12 | Response codes list (Interfaces) | TRUE | Handlers. | none |
| O13 | "No test pins the 10-second timeout value" | UNVERIFIABLE | A search of the safehttp and notify tests found none, but this is a negative over the whole tree. | none |

## Diagrams

1. Create sequence: correct. The route also runs `RequireResource(webhooks)` between MFA and `DenyMachineCredentials`; it changes nothing for a session. Handler order (events, URL, secret, payload format, filter) matches the code.
2. Delivery sequence: correct. The code records the last result first and the history entry second; the diagram's single box is fine.
3. Row lifecycle: correct for the dispatcher's answers. It omits the worker's own endings: an undecodable row, an unknown channel or a panic fails the row at once, and a database error while loading the hook is retried like any error and, on attempt 8, fails the row without the scrub.

## Gaps a rebuilder would have to guess

1. **PATCH validation order.** The note gives create's order only. PATCH runs: machine refusal, id, 404 look-up, decode, proof, then URL, events, secret, payload format, filter.
2. **The mask.** `url_masked` is `scheme://host[:port]`, plus `/…` when a path other than `/`, a query or a fragment follows; userinfo is dropped; an unparsable address gives `""` (`maskWebhookURL`). The note never states the form.
3. **Rule 18.** Exceeding the 200-id cap answers `400 invalid_filter`, and the cap is checked before any type or item is looked up. Within the type and item step, each type is `unknown_filter_type` then `contradictory_filter`, then each item is `unknown_filter_item` then `contradictory_filter`. Inactive categories, types and items are accepted.
4. **Rule 19.** A ticket with no group, type or item never matches a non-empty list for that field (`inOpt`), so with `invert` it always matches. The fail-open case (no ticket state on the row) appears only as edge case 21; the rule should say it.
5. **Rule 31 and history.** See R31: no entry for a first-attempt drop.
6. **Audit.** `events` is one comma-joined string; `filter` is `""` when there is none; the re-approval entry adds `key_linked` (true before when a key was tied, false after) and is written even for a session-made hook.
7. **Rule 28.** The id is `uuid.NewSHA1(namespace = fan-out row id, name = the 16 bytes of the hook id)`, a version 5 UUID. Outside the worker (no row id in the context) the id is random.
8. **Rule 52.** "Private" means RFC 1918 and `fc00::/7` (Go's `IsPrivate`); multicast includes interface-local; an IPv4-mapped IPv6 address is unwrapped and checked again. A rebuild in another language needs these spelled out. `TestCheckIP_RefusesTheC15Ranges` pins the mapped cases.
9. **Redelivery.** Another hook's delivery id answers `404` (pinned by `TestWebhookRedeliver_Refusals`). With no event source wired, a filtered hook answers `webhook_filter_unverifiable`.
10. **DESIGN disagreement not flagged.** DESIGN's paragraph on the paused hook (in "A credential's life follows its owner's (C-03, F5)") says nothing is written to the delivery history for a skipped delivery and that the dropped-delivery record is not used. The code marks a retrying entry `dropped` with reason `paused` (`deliverQueued`, migration 000051). The note states the code's behaviour without the `> [!question]` the conventions ask for. I did not search all of DESIGN for a later passage that supersedes this one.

## Open questions in the note

Questions 1 to 3 are real. Question 4 (the range list is closed) is an accepted risk already recorded as AR-05, not an open question; move it to Security notes or delete it.

## Required fixes

1. Concepts, Pause: replace as in O1.
2. Rule 48: replace as in R48.
3. Rule 43: add `dropped` and its pairing with `drop_reason`.
4. Rule 35: state the wire form of `X-GHD-Signature-V2` as in R35.
5. Rule 31: add the first-attempt case as in R31.
6. Rule 17: replace as in R17.
7. Rule 1: reword and re-cite as in R1. Rule 3: add the route citation.
8. Interfaces: fix the `filter` field sentence (O2); state the mask form (gap 2).
9. Add gaps 3, 4, 6, 7 and 8 to their rules; add a `> [!question]` for gap 10 after checking DESIGN.

## What I could not check

- No Go test was run. Edge cases 4 to 8, 10, 11, 18 to 20 and 22 to 31 rest on the code path and on the cited test existing, not on a read of every assertion.
- The SLA sweep's use of `sla_alerts_enabled`, the frontend page, and the OpenAPI operations beyond what the checker enforces.
- Whether a later DESIGN passage supersedes the one in gap 10.
