---
title: Webhooks
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - backend/internal/server/handler_admin_credentials.go
  - backend/internal/server/handler_admin_webhook_history.go
  - backend/internal/server/webhook_source.go
  - backend/internal/server/credentials_audit.go
  - backend/internal/server/notify/webhook.go
  - backend/internal/server/notify/webhook_body.go
  - backend/internal/server/notify/outbox.go
  - backend/internal/server/notify/format.go
  - backend/internal/safehttp/safehttp.go
  - backend/internal/domain/notification/codec.go
  - backend/internal/domain/notification/channels.go
  - backend/internal/domain/notification/webhook_filter.go
  - backend/internal/database/authstore/authstore.go
  - backend/queries/auth.sql
  - backend/queries/webhook_deliveries.sql
  - frontend/src/pages/admin/WebhooksPage.tsx
design_sections:
  - "Webhooks (C-08, DE-7, C-15)"
  - "Other protections"
  - "Notifications (v1)"
  - "Ticket Events: One Change, One Event"
  - "6. Compatibility for existing webhook subscribers"
  - "A credential's life follows its owner's (C-03, F5)"
  - "Credential Scopes"
migrations: ["000001", "000026", "000034", "000037", "000038", "000050", "000051"]
openapi_tags: ["Admin: Webhooks"]
aliases: [webhook, outgoing webhooks]
---
# Webhooks

Webhooks send ticket events to an address the administrator chooses. An administrator creates a
hook with a URL, a list of event names, an optional signing secret, a payload format and an
optional ticket filter. Each change to a ticket that a hook subscribes to becomes one queued,
retried delivery to that hook. The administrator sees each hook's recent deliveries and can send
a past delivery again. The specification is in `docs/DESIGN.md`, sections "Notifications (v1)" and
"Webhooks (C-08, DE-7, C-15)". This note states what the code does. DESIGN wins on conflict.

**Spec:** `DESIGN.md`, sections "Notifications (v1)", "Webhooks (C-08, DE-7, C-15)", "Other
protections", "Ticket Events: One Change, One Event" and "6. Compatibility for existing webhook
subscribers".

## Scope

In: hook configuration (create, edit, delete, re-approve); who may do each; validation; the
signing scheme; the per-hook delivery queue and its retries; delivery history; redelivery; the
address check that guards every outbound request; the webhook part of the audit log.

Out: which ticket changes raise events and how the outbox row is written in the change's
transaction ([[events-and-outbox]]); the bodies of the raw and chat or ITSM payloads
([[webhook-payloads]]); the outbox worker's general loop ([[background-jobs]]); the outbound
address rules shared with SAML and OIDC ([[ssrf-and-outbound]]); the API keys that can own a hook
([[api-keys]]); the email channel ([[notifications-and-email]]).

## Concepts

- **Hook**: one row of `webhook_configs`, one subscription. See [[glossary#Webhook]].
- **Event name**: one of the 17 names in `WebhookEvents`, or `*`. See [[glossary#Event]].
- **Kind**: one event name that one change carries. A change can carry several kinds, and a hook
  is told of a change once (see rule 22).
- **Payload format**: `raw`, `slack`, `teams`, `discord` or `jira`. `raw` is the JSON body of
  [[webhook-payloads]]. The others are chat or ITSM messages.
- **Per-hook row**: one row of the `webhook` outbox channel for one hook and one change. Its id is
  the delivery id (`X-GHD-Delivery`), and it stays the same on every retry.
- **Pause**: a hook tied to an API key (`api_key_id`) is paused while that key is not a working
  credential: its row is gone, it has expired, or its owner is disabled or deleted. Pause is not
  stored; it is worked out on every read and every attempt. A paused hook receives nothing. The
  pause ends when an administrator re-approves the hook, when a session re-points its address
  (which clears the link), or when its cause reverses, for example when the key's owner is
  re-enabled. An expired or deleted key does not come back. A key cannot end a pause by editing
  the hook (rule 8 and edge cases 7 to 11).
- **Step-up**: a proof of identity made within the last 15 minutes (`RecentAuthWindow`). See
  [[glossary#Step-up]].

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `webhook_configs` | Every hook: `url`, `events`, `secret`, `enabled`, `payload_format`, `ticket_filter`, `api_key_id`, and the last result (`last_delivery_at`, `last_delivery_status`, `last_delivery_error`). | [[data-notifications#webhook_configs]] |
| `webhook_deliveries` | One row per delivery, the history. `event` holds ids only and is read by redelivery. Pruned to 25 rows per hook. | [[data-notifications#webhook_deliveries]] |
| `notification_outbox` | The `webhook` channel rows: one fan-out row per change, then one row per hook. | [[data-notifications#notification_outbox]] |
| `audit_log` | One entry per create, update, delete and re-approval, in the change's transaction. | [[data-audit]] |

## Rules

Who may change a hook, and how:

1. Hooks are administered only from the admin router, which requires the administrator role and, on every route, a session that has passed any second factor it owes and owes no password change (`RequireMFA`). (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/middleware/auth.go#RequireMFA) (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)")
2. Creating a hook needs a session with a step-up proof: a key or OAuth client gets `403 session_required`, and a session whose proof is older than 15 minutes gets `403 reauth_required`. The route checks both before the handler runs. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse) (src: backend/internal/domain/auth/session.go#RecentAuthWindow)
3. Re-approving a paused hook needs the same session-only, step-up rule as creating one. The route carries the check; the handler refuses a machine credential again. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/server/handler_admin_credentials.go#Server.handleReapproveWebhook)
4. Editing a hook is refused to any machine credential, in the route and again in the handler (`refuseMachine`). (src: backend/internal/server/handler_admin_credentials.go#refuseMachine) (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook)
5. An edit that changes the address, or turns a switched-off hook back on, needs a step-up proof. Any other session edit does not. The handler asks for the proof before it judges the address, so a stale session that sends a private address gets `403 reauth_required`, not `400 invalid_url`. (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) (src: backend/internal/server/handler_admin_credentials.go#webhookPatch.applyTo)
6. The step-up decision is made again inside the write, on the locked row (`GetWebhookConfigForUpdate`, `FOR UPDATE`). An edit that raced with a re-point cannot skip the proof. (src: backend/internal/database/authstore/authstore.go#Store.UpdateWebhookAudited) (src: backend/queries/auth.sql:256)
7. The address is compared as the raw string. A different spelling of the same address (case, trailing slash, userinfo, default port, fragment) counts as a change and asks for proof. (src: backend/internal/server/handler_admin_credentials.go#webhookPatch.applyTo)
8. A change of address clears `api_key_id`, so a hook re-pointed in a session has no key. Resending the stored address keeps the link. (src: backend/internal/server/handler_admin_credentials.go#webhookPatch.applyTo)
9. Deleting a hook needs no proof, and a key with `webhooks:write` may delete one. (src: backend/internal/server/handler_admin_credentials.go#Server.handleDeleteWebhook) (src: backend/internal/server/routes.go#Server.adminRouter)
10. A key may list hooks and read delivery history (`webhooks:read`), and may redeliver only with `webhooks:write` and `tickets:read` both. (src: backend/internal/server/routes.go#Server.adminRouter)

Validation on create, in the order the handler runs it:

11. The body must decode: unknown fields, a body over 1 MiB and a non-JSON content type are refused by the shared decoder. (src: backend/internal/server/respond.go#decodeJSON)
12. `events` must be present and non-empty. Each entry is `*` or one of the 17 names in `WebhookEvents`, compared exactly and case-sensitively. A missing or empty list gives `400 missing_events`, and a bad name gives `400 invalid_event_name`. (src: backend/internal/server/handler_admin_credentials.go#checkEvents) (src: backend/internal/domain/notification/channels.go#IsWebhookEvent)
13. `url` must parse, use `http` or `https`, name a host, and resolve to no internal address. A blank URL fails the scheme check. A failure gives `400 invalid_url`. (src: backend/internal/safehttp/safehttp.go#ValidateURL) (src: backend/internal/safehttp/safehttp.go#ValidateURLContext)
14. A non-blank `secret` must be at least 16 characters, counted as runes with `utf8.RuneCountInString`, not bytes. A shorter one gives `400 secret_too_short`. A blank secret is not checked: on create it means unsigned, on PATCH it clears the stored secret. (src: backend/internal/server/handler_admin_credentials.go#checkWebhookSecret) (src: backend/internal/server/handler_admin_credentials.go#minWebhookSecretRunes)
15. `payload_format` is `raw` when absent or blank, and otherwise one of `raw`, `slack`, `teams`, `discord` or `jira`. Anything else gives `400 invalid_payload_format`. The column has a matching CHECK. (src: backend/internal/server/handler_admin_credentials.go#validPayloadFormat) (src: backend/internal/server/notify/format.go#Format.IsValid) (src: backend/internal/database/migrations/000026_webhook_payload_format.up.sql:12)
16. `enabled` defaults to true on create. An explicit `false` stores a disabled hook. (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateWebhook)
17. A `filter` is checked only when it is sent. On create, an absent, `null` or `{}` filter means no filter. On PATCH, an absent `filter` keeps the stored filter; `null` or `{}` clears it; an object replaces the whole filter. The decoder refuses unknown keys, because an ignored key would widen the hook. (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilter)
18. The filter checks run in this order, and the first failure is the answer: decode (`invalid_filter`), priorities (`invalid_filter_priority`), category ids (`unknown_filter_category`), group ids (`unknown_filter_group`), type and item ids (`unknown_filter_type`, `unknown_filter_item`, `contradictory_filter`), then an inverted empty filter (`empty_inverted_filter`). `type_ids` and `item_ids` may each hold at most 200 ids; the code sets no limit on `category_ids` or `group_ids`. The 200 cap is checked before any id is looked up and answers `400 invalid_filter`. Then each type is checked for existence (`unknown_filter_type`) and for a contradiction with the categories (`contradictory_filter`), in order, and then each item the same way (`unknown_filter_item`, then `contradictory_filter`). Inactive categories, types and items are accepted. (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilterTypesAndItems) (src: backend/internal/server/handler_admin_credentials.go#maxFilterCTIIDs)
19. A filter condition is an allow-list. Each non-empty list must contain the ticket's value, all conditions must hold together, and `invert` flips the result. An empty filter admits every ticket. A ticket with no group, type or item never matches a non-empty list for that field, so with `invert` set it always matches that field's condition. A ticket with no ticket state at all is admitted (edge case 21). (src: backend/internal/domain/notification/webhook_filter.go#WebhookFilter.Admits) (src: backend/internal/domain/notification/webhook_filter.go#inOpt) (src: backend/internal/domain/notification/webhook_filter.go#WebhookFilter.IsEmpty)
20. Priorities in a filter are one of `critical`, `high`, `medium`, `low`. (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilter)
21. The secret is never sent in any response (`json:"-"`). Every response carries `url_masked`. The full `url` is sent only to a signed-in session. A key reads the masked form only. (src: backend/internal/server/handler_admin_credentials.go#newWebhookView) (src: backend/internal/server/handler_admin_credentials.go#maskWebhookURL) (src: backend/internal/server/handler_admin_credentials.go#Server.handleListWebhooks)
22. A change of `url` clears the hook's last result and its delivery history, in the same write. A result for a URL the hook no longer has is not recorded. (src: backend/internal/database/authstore/authstore.go#Store.UpdateWebhook) (src: backend/queries/auth.sql:183) (src: backend/queries/auth.sql:232)

Auditing and events:

23. Create, delete and re-approval each write their audit entry in the same transaction as the change, so a change that cannot be recorded does not happen. An update writes its entry in the same way, except that one that changes nothing an entry can say writes none (rule 25). (src: backend/internal/database/authstore/authstore.go#Store.CreateWebhookAudited) (src: backend/internal/database/authstore/authstore.go#Store.DeleteWebhookAudited) (src: backend/internal/database/authstore/authstore.go#Store.ReapproveWebhookAudited)
24. The audit entry records `url_host` (host only), `events`, `enabled`, `payload_format`, `filter` (ids and priorities as one JSON string) and `signed` (whether a secret is set). It never records the path, the query or the secret. (src: backend/internal/server/credentials_audit.go#webhookState) (src: backend/internal/server/credentials_audit.go#hostOf)
25. An update records `url_changed` or `signature_changed` when the address or the secret was replaced. An edit that changes nothing an entry can say writes no entry. (src: backend/internal/server/credentials_audit.go#webhookUpdatedEntry)
26. The webhook feature raises no ticket events of its own. It sends the events that ticket changes raise. Sending `ticket.followed` and `ticket.unfollowed` depends on the hook naming them (rule 31). (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.Dispatch)

Delivery:

27. A change that carries an event for webhooks is queued on the `webhook` channel in the change's transaction ([[events-and-outbox]]). The queue then writes one row for each hook that is enabled, not paused, subscribed to a kind of the change, and admitted by its filter, and takes the change's row in the same transaction (`Store.Split`, as the email split does). (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.fanOut) (src: backend/internal/database/outboxstore/outboxstore.go#Store.Enqueue)
28. The per-hook row id is a version 5 (SHA-1) UUID: `uuid.NewSHA1` with the fan-out row's id as the namespace and the 16 bytes of the hook's id as the name. A fan-out that committed is not run again (its row is taken), and one that failed queued nothing, so a repeat never queues a hook twice. Outside the worker, where no fan-out row id is in the context, the per-hook id is random. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.fanOut)
29. A hook is subscribed to a change when any kind of the change is in its `events`, or when `events` is `*` or empty and the kind is not opt-in. `ticket.followed` and `ticket.unfollowed` are opt-in: only a hook that names them receives them. `guest.link_resent` is never a webhook event. (src: backend/internal/server/notify/webhook.go#subscribedKinds) (src: backend/internal/domain/notification/channels.go#OptInWebhookEvents) (test: backend/internal/server/notify/g4_events_test.go#TestSubscribedKinds_FollowEventsAreOptInByName)
30. A hook is told the change under the first kind, in the fixed order, that it subscribes to. Its body names that kind. (src: backend/internal/server/notify/webhook.go#forHook)
31. Every attempt checks the hook as it is then, and drops the row, with a reason, when the hook is disabled (`disabled`), paused (`paused`), no longer subscribed (`unsubscribed`), pointed at another URL (`url_changed`, compared by SHA-256 of the URL), or no longer admitting the ticket (`filter`). A body that cannot be built is dropped as `unbuildable`. The reason is recorded only on a history entry that is already `retrying`, which is the entry of an earlier failed attempt; that entry becomes `result: dropped` with `drop_reason` set (rule 43). A row dropped on its first attempt has no history entry, so the drop writes nothing. A drop is not an attempt and does not change `attempts`. The paused case is also described in a second DESIGN passage; see the open questions. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.markDropped) (src: backend/internal/server/notify/webhook.go#DropReasons) (src: backend/queries/webhook_deliveries.sql:16)
32. A row whose hook was deleted is settled with no history entry, because the history went with the hook. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued)
33. Each attempt signs with the hook's current secret, not the one in force when the row was queued. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.post)
34. The request is `POST` with `Content-Type: application/json`, and carries `X-GHD-Delivery` (the row id, the same on every retry) and `X-GHD-Event` (the kind the hook is told). (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.post) (src: backend/internal/server/notify/webhook.go#DeliveryHeader) (src: backend/internal/server/notify/webhook.go#EventHeader)
35. A hook with a non-blank secret also carries `X-GHD-Signature` and `X-OHD-Signature`, both with the same value: `sha256=` followed by the lower-case hex HMAC-SHA256 of the body alone, keyed with the secret's bytes. It also carries `X-GHD-Timestamp` (unix seconds of this attempt, in decimal) and `X-GHD-Signature-V2`, whose value is `sha256=` followed by the lower-case hex HMAC-SHA256, keyed with the secret's bytes, of `<X-GHD-Timestamp>.<X-GHD-Delivery>.<body>`: the timestamp as sent, the delivery id in canonical UUID form, and the body bytes as sent. The body-only headers are deprecated. (src: backend/internal/server/notify/webhook.go#SignatureV2Header) (src: backend/internal/server/notify/webhook.go#SignatureHeader) (src: backend/internal/server/notify/webhook.go#hmacSHA256)
36. A hook with a blank secret carries no signature headers. (test: backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_UnsignedHookCarriesNoSignatureHeaders)
37. A `2xx` answer is a success. Any other answer is a failure of class `http_status` with the status code. A redirect is not followed: the client returns the `3xx` as the answer. (src: backend/internal/safehttp/safehttp.go#Client) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.post)
38. A failure is retried when its class is `timeout`, `dns`, `tls` or `connection`, or when it is `http_status` with a `5xx` or `429`. A `blocked_address`, any other status and any other class is final. (src: backend/internal/server/notify/webhook.go#shouldRetry)
39. The queue retries by the outbox schedule. The delay after attempt `n` is 30 seconds doubled `n-1` times, capped at one hour. The row gives up after eight attempts. A `Retry-After` from the receiver replaces the delay when it is longer, up to one hour. The delays after attempts 1 to 7 are therefore 30 s, 60 s, 120 s, 240 s, 480 s, 960 s and 1920 s. (src: backend/internal/server/notify/outbox.go#defaultBackoff) (src: backend/internal/server/notify/outbox.go#NewWorker) (src: backend/internal/server/notify/outbox.go#Worker.deliver) (src: backend/internal/server/notify/webhook.go#parseRetryAfter) (test: backend/internal/server/notify/outbox_test.go#TestDefaultBackoff)
40. When the final attempt fails, the row keeps only its ids, and its history entry says `retrying: false` with the failure class. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.scrubFailedRow) (src: backend/internal/server/notify/outbox.go#Worker.fail)
41. A failed row is kept for 30 days and then deleted by the outbox cleanup. (src: backend/internal/server/notify/outbox.go#NewWorker) (src: backend/internal/database/outboxstore/outboxstore.go#Store.DeleteFailedBefore)
42. The hook's last result is recorded on the hook row, and only a newer attempt for the same URL replaces it. (src: backend/internal/database/authstore/authstore.go#Store.RecordWebhookDelivery) (src: backend/queries/auth.sql:232)
43. The history stores an error class, never a message. `result` is one of `ok`, `http_status`, `timeout`, `dns`, `tls`, `blocked_address`, `connection`, `other` or `dropped`. `dropped` is set on an entry that was `retrying` when its queued retry was dropped (rule 31). A CHECK ties it to `drop_reason`: `result` is `dropped` exactly when `drop_reason` is not empty. `drop_reason` is one of `disabled`, `unsubscribed`, `url_changed`, `filter`, `paused` or `unbuildable`. Both were added by migration 000051. A status outside 100 to 999 is stored as 0. Error text goes to the log, with the URL removed. (src: backend/internal/server/notify/webhook.go#classifyDeliveryError) (src: backend/internal/server/notify/webhook.go#withoutURL) (src: backend/internal/server/notify/webhook.go#DeliveryErrors) (src: backend/internal/database/migrations/000051_webhook_delivery_dropped.up.sql:11) (src: backend/internal/database/migrations/000051_webhook_delivery_dropped.up.sql:18)
44. Each attempt is written to the history under its delivery id, and the hook keeps the newest 25 deliveries. The cap is `WebhookHistoryLimit`, applied after every write. (src: backend/internal/database/authstore/authstore.go#WebhookHistoryLimit) (src: backend/internal/database/authstore/authstore.go#Store.RecordWebhookAttempt) (src: backend/queries/webhook_deliveries.sql:24)
45. The history row keeps the event as ids only: the event name, ticket id, actor id, time, the target hook id, a SHA-256 of the hook's URL (never the URL), the payload keys of the kinds the hook was sent, and, for opt-in kinds, the kinds (`Kinds`). `ticket.linked` also keeps `link_type`. It never holds an address, a subject, a tracking number or reply text. (src: backend/internal/server/notify/webhook_body.go#historyEvent) (src: backend/internal/server/notify/webhook_body.go#historyKeys)
46. A chat or ITSM row keeps its message content until the row is sent, or until the final failure scrubs it (rule 40). A raw row holds ids only from the start. (src: backend/internal/server/notify/webhook_body.go#rowFor)

Redelivery:

47. `POST .../deliveries/{delivery}/redeliver` queues the stored event again under a new row id and answers `202`. The worker sends it later. (src: backend/internal/server/handler_admin_webhook_history.go#Server.handleRedeliverWebhook) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.Redeliver)
48. Redelivery checks, in this order: the hook exists (`404`); it is enabled (`409 webhook_disabled`); it is not paused (`409 webhook_paused`); the delivery exists for that hook (`404`, so another hook's delivery id is not found); the hook still subscribes to a kind of the stored event (`409 webhook_not_subscribed`); the ticket can be read when the hook has a filter (`409 webhook_filter_unverifiable` when it cannot); and the filter admits the ticket as it is now (`409 webhook_filter_excludes`). The ticket is read only when the hook has a filter or does not send raw bodies, so a raw hook with no filter reads nothing. An empty filter admits every ticket whatever the format. A disabled or paused hook therefore answers `409` even for an unknown delivery id. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.Redeliver) (src: backend/internal/server/handler_admin_webhook_history.go#Server.handleRedeliverWebhook)
49. A chat or ITSM message is rebuilt from the ticket as it is now. A raw hook gets the stored ids as they were. The text of a reply is included only when that reply still exists and is public, and a note never carries text. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.rebuild)
50. Redelivery needs the redeliverer to be wired. Without it the route answers `503 unavailable`. (src: backend/internal/server/handler_admin_webhook_history.go#WithWebhookRedeliverer)

Outbound addresses (the SSRF guard, [[ssrf-and-outbound]]):

51. Every webhook address is checked when it is saved, and again at connection time. The check at connection time vets every address a name resolves to and dials the first one vetted, never the name, so a name cannot be re-resolved to a private address. (src: backend/internal/safehttp/safehttp.go#guard.guardedDial) (src: backend/internal/safehttp/safehttp.go#checkIP) (src: backend/internal/safehttp/safehttp.go#newClient)
52. The refused ranges are loopback, private, link-local, unspecified and multicast addresses, plus the extra ranges in `extraInternalRanges`. "Private" means what Go's `net.IP.IsPrivate` covers: RFC 1918 IPv4 and `fc00::/7`. Multicast includes interface-local multicast. An IPv4-mapped IPv6 address is unwrapped and checked again as IPv4. (src: backend/internal/safehttp/safehttp.go#checkIP) Those are `0.0.0.0/8`, `100.64.0.0/10`, `192.0.0.0/24`, `198.18.0.0/15`, `240.0.0.0/4`, `64:ff9b::/96`, `2002::/16`, `2001::/32`, `64:ff9b:1::/48`, `::/96`, `fec0::/10`, `100::/64`, `2001:db8::/32`, `192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24` and `192.88.99.0/24`. Refused addresses are not retried. (src: backend/internal/safehttp/safehttp.go#extraInternalRanges) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestCheckIP_RefusesTheC15Ranges)
53. The dispatcher's client has a 10-second overall timeout. Its dialer has a 10-second dial timeout, and the TLS handshake and response header have the same 10 seconds. No proxy variable is read. (src: backend/internal/server/notify/webhook.go#NewWebhookDispatcher) (src: backend/internal/safehttp/safehttp.go#newGuard) (src: backend/internal/safehttp/safehttp.go#newClient)
54. Save-time checks look up names with a 10-second bound (`validateLookupTimeout`). (src: backend/internal/safehttp/safehttp.go#ValidateURL)
55. A restricted session (the account holds a second factor that the session has not proved, `auth.Restricted`) is refused every webhook route with `403 mfa_cleanup_required` before the admin role, MFA and key checks in rules 1 to 10 run, because the cleanup gate sits ahead of routing in `Server.buildRouter`. None of the webhook routes is on the cleanup allow list. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/server/server.go#Server.buildRouter) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused)

## Edge cases

1. A 15-character secret made of two-byte characters (30 bytes) is refused, and a 16-character one is accepted. (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_SecretMinimum)
2. A PATCH with `secret: ""` clears the stored secret. A PATCH without `secret` leaves it. (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_SecretMinimum)
3. A secret shorter than 16 characters that was stored earlier keeps working, and the security warnings list the hook under `webhook_short_secret`. (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_SecretMinimum) (test: backend/internal/server/handler_admin_settings_warnings_test.go#TestSecurityWarnings_OriginRefusedIsPlainText)
4. A key that sends a create or any PATCH gets `403 session_required`, and nothing is stored or changed. (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_KeyCannotCreateOrEdit)
5. A stale session that re-points a hook gets `403 reauth_required` and nothing changes. The same stale session can still resend the stored address, switch the hook off, or change its events. (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_URLChangeAsksForFreshProof)
6. A stale session that turns a switched-off hook on gets `403 reauth_required`. Sending `enabled: true` for a hook that is on asks nothing. (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_EnablingADisabledHookAsksForFreshProof)
7. A key cannot tie a hook made in a session to itself by editing it, and the hook keeps no key. (test: backend/internal/server/handler_webhook_key_pause_test.go#TestWebhookKeyPause_AKeyCannotTieASessionMadeWebhookToItself)
8. A key cannot lift a pause by editing the hook. It can still delete it. (test: backend/internal/server/handler_webhook_key_pause_test.go#TestWebhookKeyPause_AKeyCannotUnpauseAHookByEditingIt)
9. A hook tied to a key is paused when the key is deleted, expires, or its owner is deleted, disabled or soft-deleted. The pause is judged on every read and every attempt, so no job is needed. (test: backend/internal/server/handler_webhook_key_pause_test.go#TestWebhookKeyPause_FailsClosedWhateverEndsTheKey)
10. A session edit that does not change the address leaves a paused hook paused. (test: backend/internal/server/handler_webhook_key_pause_test.go#TestWebhookKeyPause_ASessionEditOtherThanTheAddressKeepsItPaused)
11. A paused hook fires again after an administrator re-approves it, and the link to the key is cleared. (test: backend/internal/server/handler_webhook_key_pause_test.go#TestWebhookKeyPause_ASessionReapprovesAndItFiresAgain)
12. A URL that resolves to a loopback address is refused at save and, if it gets past save, is never connected to. Such a delivery is recorded once as `blocked_address` and is not retried. (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_BlockedAddressIsNeverRetried)
13. A receiver's `302` is recorded as a failure with status 302 and is not followed. (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_RedirectIsRecordedWithItsRealCodeAndNotFollowed)
14. A `400`, `404` or `410` from a receiver is final: one attempt, then the row is deleted. A `500` or `502` is retried until the receiver recovers. A `429` is retried. (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_RetryDecisions)
15. A receiver that answers `500` every time gets eight attempts, and the row then fails. (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_GivesUpAfterEightAndKeepsNoURL)
16. A timeout is retried, and so is a dropped connection. (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_TimeoutsAreRetried) (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_ConnectionErrorsAreRetried)
17. A `Retry-After` longer than one hour is capped at one hour. (test: backend/internal/server/notify/webhook_queue_guards_test.go#TestRetryAfter_HugeValuesAreCappedNotWrapped)
18. A hook whose URL changes while a retry waits is not sent the retry. The row is dropped with `url_changed`, and no failure is recorded. (test: backend/internal/server/notify/webhook_queue_guards_test.go#TestQueue_URLChangedBetweenAttemptsDropsTheRetry)
19. A hook whose secret changes while a retry waits is sent the retry signed with the new secret. (test: backend/internal/server/notify/webhook_queue_guards_test.go#TestQueue_SecretChangedBetweenAttemptsUsesTheCurrentSecret)
20. A hook that is unsubscribed from an event while a retry waits stops retrying. (test: backend/internal/server/notify/webhook_queue_guards_test.go#TestQueue_UnsubscribedHookStopsItsRetries)
21. A ticket filter that cannot be checked because the row has no ticket attributes is delivered anyway. (test: backend/internal/server/notify/webhook_filter_queue_test.go#TestQueueFilter_RowWithoutAttrsIsDeliveredWhateverTheFilterSaysNow)
22. A retry whose filter no longer admits the ticket is dropped with `filter`. (test: backend/internal/server/notify/webhook_filter_queue_test.go#TestQueueFilter_RetryRechecksTheCurrentFilter)
23. A hook that is not subscribed to `ticket.followed` never receives it, even with `*`. A hook that names it receives it. (test: backend/internal/server/notify/g4_events_test.go#TestSubscribedKinds_FollowEventsAreOptInByName)
24. The final failure of a chat row leaves its ids in the stored row, and none of its text. (test: backend/internal/server/notify/webhook_rebuild_test.go#TestQueue_FinalFailureScrubsTheStoredRow)
25. The history keeps the newest 25 deliveries of a hook, and older ones are removed. (test: backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_KeepsTheNewest25PerHook)
26. A change of URL clears the history of the hook. (test: backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_ClearedWhenTheURLChanges)
27. Deleting a hook removes its history. (test: backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_DeletedWithTheHook)
28. A redelivery of an event the hook no longer subscribes to answers `409 webhook_not_subscribed`, and queues nothing. (test: backend/internal/server/handler_admin_webhook_history_test.go#TestWebhookRedeliver_RefusesAnEventTheHookDroppedWith409)
29. A redelivery to a disabled hook answers `409 webhook_disabled`. A redelivery of an unknown delivery answers `404`, and bad ids answer `400`. A refused redelivery queues nothing. (test: backend/internal/server/handler_admin_webhook_history_test.go#TestWebhookRedeliver_Refusals)
30. A redelivery re-checks the filter against the ticket as it is now, and answers `409 webhook_filter_excludes` when it no longer admits it. (test: backend/internal/server/handler_admin_webhook_history_test.go#TestWebhookRedeliver_RechecksTheFilterAgainstTheTicket)
31. A redelivery of a filtered hook whose ticket has been deleted answers `409 webhook_filter_unverifiable`. (test: backend/internal/server/handler_admin_webhook_history_test.go#TestWebhookRedeliver_FilteredHookWithDeletedTicketIs409)
32. A hook that is both disabled and paused answers `409 webhook_disabled` to a redelivery, because the code checks `Enabled` before `Paused`. No test pins this combination. > [!question] No test pins this. DESIGN does not say which of the two answers wins. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.Redeliver)
33. A PATCH of an unknown hook answers `404` before the body is read, even when the body is invalid. (test: backend/internal/server/handler_admin_clienterrors_misc_test.go#TestAdminPluginsAndWebhooks_ClientErrors)
34. A key's list omits the full address and shows `url_masked` only. (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_KeyReadsMaskedURL)

## Flows

Creating a hook, in the order the code runs it. The route checks come first, then the handler's checks, then one transaction that stores the hook and its audit entry.

```mermaid
sequenceDiagram
    participant A as Administrator (session)
    participant R as adminRouter (Server.adminRouter)
    participant H as handleCreateWebhook
    participant S as authstore
    A->>R: POST /admin/webhooks
    R->>R: admin role, MFA, DenyMachineCredentials, RecentAuth
    R-->>A: 403 session_required or reauth_required
    R->>H: request
    H->>H: events, then url (ValidateURL), then secret, then payload_format, then filter
    H-->>A: 400 with the first refusal's code
    H->>S: CreateWebhookAudited (hook and audit entry, one transaction)
    H-->>A: 201 with url, url_masked and last_delivery null
```

Caption: Creating a hook: route checks, then handler validation in the order it runs, then one transaction. (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateWebhook) (src: backend/internal/database/authstore/authstore.go#Store.CreateWebhookAudited)

Delivering one change to one hook. The change writes one `webhook` row. The worker turns it into a per-hook row, and then makes one attempt per claim.

```mermaid
sequenceDiagram
    participant T as Ticket change (transaction)
    participant O as outbox (webhook channel)
    participant W as outbox worker
    participant D as WebhookDispatcher
    participant X as receiver
    T->>O: one webhook row, in the change's transaction
    W->>D: Dispatch (fan-out row)
    D->>O: one row per enabled, unpaused, subscribed, admitted hook
    W->>D: Dispatch (per-hook row)
    D->>D: re-check hook, subscription, URL hash, filter
    D->>X: POST with X-GHD-Delivery and signature headers
    X-->>D: status
    D->>D: record attempt in history, record last result
    D-->>W: nil (settled) or retry error with a delay
```

Caption: From a ticket change to one attempt at one hook. Each claim makes one attempt. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.Dispatch) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued) (src: backend/internal/server/notify/outbox.go#Worker.deliver)

The lifecycle of one per-hook row, from the code's answers at each attempt.

```mermaid
stateDiagram-v2
    [*] --> Queued: fan-out writes the row
    Queued --> Settled: 2xx, row deleted
    Queued --> Settled: dropped (disabled, paused, unsubscribed, url_changed, filter, unbuildable), row deleted
    Queued --> Settled: hook deleted, row deleted with no history
    Queued --> Settled: final answer that is not retried, row deleted
    Queued --> Waiting: retryable failure, attempt under 8
    Waiting --> Queued: delay elapsed
    Queued --> Failed: retryable failure on attempt 8, row scrubbed to ids
    Failed --> [*]: deleted after 30 days
```

Caption: Lifecycle of one per-hook row, from the dispatcher's answers at each attempt. The worker also fails a row at once when its send panics, when its channel is unknown, or when its event cannot be decoded. A database error while loading the hook is retried like any other error and, on the eighth attempt, fails the row without the scrub. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued) (src: backend/internal/server/notify/outbox.go#Worker.deliver)

## Interfaces

### REST

All paths are under `/api/v1`. Every operation is in the `Admin: Webhooks` tag.

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/admin/webhooks` | listWebhooks | Administrator session. A key with `webhooks:read` (sees `url_masked` only). (src: docs/api/openapi.yaml#listWebhooks) |
| POST | `/admin/webhooks` | createWebhook | Administrator session with a fresh proof. Keys refused (`session_required`). (src: docs/api/openapi.yaml#createWebhook) |
| PATCH | `/admin/webhooks/{id}` | updateWebhook | Administrator session. A change of address or turning a hook on needs a fresh proof. Keys refused. (src: docs/api/openapi.yaml#updateWebhook) |
| DELETE | `/admin/webhooks/{id}` | deleteWebhook | Administrator session, or a key with `webhooks:write`. (src: docs/api/openapi.yaml#deleteWebhook) |
| POST | `/admin/webhooks/{id}/reapprove` | reapproveWebhook | Administrator session with a fresh proof. Keys refused. Answers `204`. (src: docs/api/openapi.yaml#reapproveWebhook) |
| GET | `/admin/webhooks/{id}/deliveries` | listWebhookDeliveries | Administrator session, or a key with `webhooks:read`. (src: docs/api/openapi.yaml#listWebhookDeliveries) |
| POST | `/admin/webhooks/{id}/deliveries/{delivery}/redeliver` | redeliverWebhook | Administrator session, or a key with `webhooks:write` and `tickets:read`. (src: docs/api/openapi.yaml#redeliverWebhook) |

Responses and their codes (from the handlers):

- Create answers `201` with the hook. Update answers `200` with the saved hook, re-read after the write. Delete and re-approve answer `204`. Redeliver answers `202`.
- Refusals that the handler writes: `400` for `invalid_url`, `secret_too_short`, `missing_events`, `invalid_event_name`, `invalid_payload_format`, `invalid_filter`, `invalid_filter_priority`, `unknown_filter_category`, `unknown_filter_group`, `unknown_filter_type`, `unknown_filter_item`, `contradictory_filter` and `empty_inverted_filter`. `403` for `session_required` and `reauth_required`. `404` for `not_found`. `409` for the redelivery codes `webhook_disabled`, `webhook_paused`, `webhook_not_subscribed`, `webhook_filter_excludes` and `webhook_filter_unverifiable`. `503` for `unavailable`.
- The shared decoder adds `413`, `415` and `400 unknown_field` (see [[error-codes]]).

Fields of a hook in a response: `id`, `url` (signed-in session only), `url_masked`, `events`, `enabled`, `created_at`, `payload_format`, `last_delivery` (null, or an object with `at`, `status` and `error`), `paused` (always present) and `paused_reason` (omitted when empty), and `filter`. The `filter` object always has `category_ids`, `priorities` and `group_ids`, each an array (`[]` when empty), and `invert`; it has `type_ids` and `item_ids` only when they are non-empty. The secret is never returned. (src: backend/internal/database/authstore/authstore.go#WebhookConfig) (src: backend/internal/domain/notification/webhook_filter.go#WebhookFilter.MarshalJSON)

`url_masked` is `scheme://host[:port]`, followed by `/…` when the address has a path other than `/`, a query or a fragment. Userinfo is dropped. An address that does not parse into a scheme and a host gives `""`. (src: backend/internal/server/handler_admin_credentials.go#maskWebhookURL)

Fields of a delivery in the history: `id`, `event` (the kind name), `started_at`, `last_attempt_at`, `status`, `result`, `attempts`, `retrying`, and `drop_reason` when set. (src: backend/internal/database/authstore/authstore.go#WebhookDeliveryRecord)

### MCP tools

No MCP tool twins this feature: no file under `backend/internal/mcp` mentions a webhook (a case-insensitive grep at `886631b1` finds none).

### UI

- `frontend/src/pages/admin/WebhooksPage.tsx`: Admin, Webhooks. Lists hooks with their last result, shows the paused badge with its reason and a Re-approve button for a paused hook, and shows the delivery history with redeliver. Its data calls are in `frontend/src/api/admin.ts`.

![Webhooks page: the new webhook form with URL, payload format, secret and event filters, above a list of three hooks and their last delivery](../../assets/screenshots/18-admin-webhooks.png)

*Screen: webhooks, signed in as Alex Rivera (admin), main seed. Shot 18-admin-webhooks.png, captured at 886631b18f9b.*

## Configuration

- `BASE_URL` (env, required). The staff ticket link that chat and ITSM messages carry is built from it. (src: backend/internal/config/config.go#Config) (src: backend/internal/server/notify/webhook.go#NewWebhookDispatcher)
- `sla_alerts_enabled` (settings key). When off, the SLA sweep raises no `sla.breached` or `sla.at_risk` events, and so no webhook receives them. (src: backend/internal/domain/admin/settings.go#KeySLAAlertsEnabled) See [[settings-keys]].
- The outbox worker's batch, lease, send timeout and retry schedule are set in code, not by a key. (src: backend/internal/server/notify/outbox.go#NewWorker)

## Events and audit

Events raised by this feature: none. It sends the ticket events of [[events-and-outbox]] to hooks.

Audit entries (entity `webhook`, written in the same transaction as the change; see rule 23):

| Action | Written by | Actor |
|---|---|---|
| `webhook_created` | create | the signed-in administrator |
| `webhook_updated` | update, only when something an entry can say changed | the signed-in administrator (keys cannot update a hook) |
| `webhook_deleted` | delete | the signed-in administrator, or the owner of the key that deleted it |
| `webhook_reapproved` | re-approve | the signed-in administrator |

(src: backend/internal/server/credentials_audit.go#webhookCreatedEntry) (src: backend/internal/server/credentials_audit.go#webhookUpdatedEntry) (src: backend/internal/server/credentials_audit.go#webhookDeletedEntry) (src: backend/internal/server/credentials_audit.go#webhookReapprovedEntry)

The entry's state holds `url_host` (the host without port), `events` (the names joined with commas into one string), `enabled`, `payload_format`, `filter` (one string, `""` when there is no filter and it is not inverted) and `signed`. The re-approval entry adds `key_linked`: true when a key was tied to the hook before, false after. It is written whether or not the hook was made with a key. (src: backend/internal/server/credentials_audit.go#webhookState) (src: backend/internal/server/credentials_audit.go#webhookReapprovedEntry)

Redelivery and delivery attempts write no audit entry. Delivery history is in `webhook_deliveries`.

## Security notes

- **The address is a credential for chat services.** For Slack, Teams and Discord the URL carries the token. Keys read `url_masked` only, the audit records the host only, and the history keeps no URL. (src: backend/internal/server/handler_admin_credentials.go#maskWebhookURL) (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)")
- **Outbound requests are checked at save and at connection.** See rules 51 to 54 and [[adr-0027-outbound-address-checks]]. The checked address list is closed and cannot be complete. Accepted as [[accepted-risks]] AR-05. The error class in the history tells an administrator whether a host and port answered. Accepted as AR-06.
- **Keys cannot create or change a channel.** A key can list, read history, delete and redeliver only. The refusal is by credential type: it applies whatever scopes the key holds. See [[adr-0010-fresh-proof-for-credentials]] and [[adr-0009-credentials-follow-owner]].
- **A key's pause.** A hook a key made is paused when the key stops working, and a key cannot undo it. See rule 8 and edge cases 7 to 11.
- **Signatures.** The V2 signature covers the delivery id and the time, so a captured body cannot be replayed under another id. The code does not check the timestamp on receipt; a receiver must. The body-only headers are kept for existing receivers and are deprecated (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)").
- **Secret storage.** The secret is stored as given in `webhook_configs.secret`, with no hash. Signing needs the value. > [!question] DESIGN does not say how a webhook secret is stored at rest. ADR-0008 hashes the secrets it covers and does not name webhook secrets. The owner should decide whether this is accepted.
- **Payload content.** Raw bodies carry ids only, and an internal note never has its text sent (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)"). See [[webhook-payloads]].

## Tests that pin it

- `backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_KeyCannotCreateOrEdit`: keys are refused create and every PATCH, and nothing changes.
- `backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_CreateAsksForFreshProof`: a stale session cannot create; a fresh one can.
- `backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_URLChangeAsksForFreshProof`: which PATCHes need proof.
- `backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_SecretMinimum`: the 16-character floor, counted in characters, and clearing.
- `backend/internal/server/handler_webhook_key_pause_test.go#TestWebhookKeyPause_FailsClosedWhateverEndsTheKey`: revoked, expired, deleted and disabled owners all pause a hook.
- `backend/internal/server/handler_webhook_key_pause_test.go#TestWebhookKeyPause_TheLinkHasNoForeignKey`: the link is not a foreign key.
- `backend/internal/server/handler_admin_webhook_filter_test.go#TestWebhookFilter_RefusalOrder`: the order of filter refusals.
- `backend/internal/server/handler_admin_webhook_history_test.go#TestWebhookRedeliver_Refusals`: 404, 409 and 400 codes for redelivery, and nothing queued.
- `backend/internal/server/notify/webhook_queue_test.go#TestQueue_RetryDecisions`: which answers are retried.
- `backend/internal/server/notify/webhook_queue_test.go#TestQueue_GivesUpAfterEightAndKeepsNoURL`: eight attempts, and no URL in the failure reason.
- `backend/internal/server/notify/outbox_test.go#TestDefaultBackoff`: the delay schedule.
- `backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_ReceiverRecomputesOverTimestampDeliveryAndBody`: the V2 signature input.
- `backend/internal/server/notify/webhook_rebuild_test.go#TestQueue_FinalFailureScrubsTheStoredRow`: the final failure keeps ids only.
- `backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_KeepsTheNewest25PerHook`: the 25-row cap.
- `backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_EveryResolvedAddressIsChecked`: every resolved address is vetted.
- `backend/internal/safehttp/safehttp_ranges_test.go#TestClient_DoesNotFollowRedirects`: redirects are not followed.
- `backend/internal/safehttp/safehttp_ranges_test.go#TestClient_IgnoresProxyEnvironment`: no proxy.
- `backend/internal/database/authstore/webhook_owner_disabled_test.go#TestWebhook_PausedWhenOwnerDisabled`: a disabled owner pauses the hook.

No test pins the 10-second timeout value.

## Rebuild checklist

- [ ] C1 tables listed and linked: `webhook_configs`, `webhook_deliveries`, `notification_outbox` (`webhook` channel), `audit_log`.
- [ ] C2 every route listed with operationId and capability cell (see REST).
- [ ] C3 no MCP twin (stated).
- [ ] C4 `BASE_URL` and `sla_alerts_enabled` linked.
- [ ] C5 rules 1 to 55 and edge cases 1 to 34 numbered and cited.
- [ ] C6 audit actions listed; no webhook events of its own.
- [ ] C7 UI page named.
- [ ] C8 pinning tests named.
- [ ] C9 ADRs linked: [[adr-0009-credentials-follow-owner]], [[adr-0010-fresh-proof-for-credentials]], [[adr-0024-one-event-transactional-outbox]], [[adr-0025-consumer-is-a-channel-row]], [[adr-0027-outbound-address-checks]].
- [ ] C10 open questions flagged below.
- [ ] C11 every fact stated here.
- [ ] Feature-specific: the signature scheme, the retry schedule (rule 39), the history cap (rule 44), the address ranges (rule 52) and the pause rule (rule 8 and edge cases 7 to 11) reproduce the behaviour of the code.
- [ ] Feature-specific: a rebuilder can run the tests named above and see them pass with the same codes and orders.

## Open questions

> [!question] A hook made by a key before the WP-G commit (`a73c2d69`) can still carry a non-NULL `api_key_id`. Since that commit, no non-test code writes a non-NULL value: create leaves the field unset, a re-point sets it to NULL, and the re-approval SQL sets NULL. No migration clears the old values, so such a hook stays paused whenever its key is gone. The owner should decide whether a one-time backfill is wanted. See [[data-notifications#webhook_configs]].

> [!question] Redelivery checks `Enabled` before `Paused` (edge case 32). DESIGN does not say what a disabled and paused hook should answer.

> [!question] DESIGN gives two answers for a queued retry dropped because its hook is paused. The paragraph on paused hooks under "Credential Scopes" (spec: DESIGN.md, section "Credential Scopes") says nothing is written to the delivery history for a skipped delivery, and that the dropped-delivery record is not used. A later passage under "Notifications (v1)" (spec: DESIGN.md, section "Notifications (v1)") says a retry dropped because the hook is paused turns its history entry from "retrying" into "dropped", with `drop_reason` `paused` (migration 000051). The code does the second: `deliverQueued` calls `markDropped` with `DropPaused` (rule 31). The owner should say which passage stands.

> [!question] The unqueued path of `WebhookDispatcher.Dispatch` (fire-and-forget, no retry) remains in the code. The server always wires the queue (`cmd/server/main.go` calls `WithQueue`), so only tests reach the unqueued path. The owner may want it removed.
