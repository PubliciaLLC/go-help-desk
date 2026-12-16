---
title: Webhooks
type: chapter
area: features
owner_area: backend
status: stale
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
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
  - backend/internal/domain/notification/message_layout.go
  - backend/internal/server/notify/layout.go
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
  - "Secrets at rest (1.3.0)"
migrations: ["000001", "000026", "000034", "000037", "000038", "000050", "000051", "000088"]
openapi_tags: ["Admin: Webhooks"]
aliases: [webhook, outgoing webhooks]
---
# Webhooks

> [!warning] Stale: the message layouts migration is now 000088 (first written as 000082, then 000088; 000088 is left unused), so any `000082` reference is out of date. Rule 68 also needs the F3 wording from the #697 review (the next save of the hook, not the next save that sends `message_layouts`) and the error-code catalogue misses `invalid_message_layout`.

Webhooks send ticket events to an address the administrator chooses. An administrator creates a
hook with a URL, a list of event names, an optional signing secret, a payload format and an
optional ticket filter, and, for a Slack, Teams or Discord hook, a message layout for each event. Each change to a ticket that a hook subscribes to becomes one queued,
retried delivery to that hook. The administrator sees each hook's recent deliveries and can send
a past delivery again. The specification is in `docs/DESIGN.md`, sections "Notifications (v1)" and
"Webhooks (C-08, DE-7, C-15)". This note states what the code does. DESIGN wins on conflict.

**Spec:** `DESIGN.md`, sections "Notifications (v1)", "Webhooks (C-08, DE-7, C-15)", "Other
protections", "Ticket Events: One Change, One Event", "6. Compatibility for existing webhook
subscribers" and "Secrets at rest (1.3.0)".

## Scope

In: hook configuration (create, edit, delete, re-approve); who may do each; validation; the
signing scheme and the sealed signing secret; the per-hook delivery queue and its retries; delivery
history; redelivery; the address check that guards every outbound request; the webhook part of the
audit log.

Out: which ticket changes raise events and how the outbox row is written in the change's
transaction ([[events-and-outbox]]); the bodies of the raw and chat or ITSM payloads
([[webhook-payloads]]); the outbox worker's general loop ([[background-jobs]]); the outbound
address rules shared with SAML and OIDC ([[ssrf-and-outbound]]); the API keys that can own a hook
([[api-keys]]); the sealing scheme and the operator commands that rotate or adopt the key
([[secrets-and-crypto]], [[adr-0031-secrets-sealed-under-session-secret]]); the email channel
([[notifications-and-email]]); copy recipients, whose mail never reaches a webhook
([[copy-recipients]]).

See also [[webhook-message-layouts]] for the per-event message layouts of Slack, Teams and Discord webhooks.

## Concepts

- **Hook**: one row of `webhook_configs`, one subscription. See [[glossary#Webhook]].
- **Event name**: one of the 17 names in `WebhookEvents`, or `*`. The names are `ticket.created`,
  `ticket.assigned`, `ticket.status_changed`, `ticket.replied`, `ticket.note_added`,
  `ticket.resolved`, `ticket.closed`, `ticket.reopened`, `ticket.linked`,
  `ticket.priority_changed`, `ticket.classified`, `ticket.unlinked`, `ticket.attachment_added`,
  `ticket.followed`, `ticket.unfollowed`, `sla.breached` and `sla.at_risk`. See [[glossary#Event]].
  (src: backend/internal/domain/notification/channels.go#WebhookEvents)
- **Kind**: one event name that one change carries. A change can carry several kinds, and a hook
  is told of a change once (see rule 30).
- **Payload format**: `raw`, `slack`, `teams`, `discord` or `jira`. `raw` is the JSON body of
  [[webhook-payloads]]. The others are chat or ITSM messages.
- **Per-hook row**: one row of the `webhook` outbox channel for one hook and one change. Its id is
  the delivery id (`X-GHD-Delivery`), and it stays the same on every retry.
- **Key**: in this note, a machine credential: an API key or an OAuth client (`Actor.Machine`).
  Only an API key whose owner is an administrator can reach the webhook routes at all (rule 2).
- **Pause**: a hook is paused for one of two reasons. (a) It is tied to an API key (`api_key_id`)
  that is not a working credential: its row is gone, it has expired, or its owner is disabled or
  deleted. (b) Its stored signing secret is sealed and does not open under the server's key
  (rule 57). Pause is not stored; it is worked out on every read and every attempt. A paused hook
  receives nothing. A hook paused for both reasons shows the reason of (b). Pause (a) ends when an
  administrator re-approves the hook or when a session re-points its address (which clears the
  link). An expired, deleted or disabled-owner key does not come back: disabling an account deletes
  its keys, and enabling the account does not restore them. A key cannot end a pause by editing
  the hook (rule 8 and edge cases 7 to 11). Pause (b) ends only when an edit sends a `secret`
  (rule 58). (src: backend/internal/database/authstore/authstore.go#Store.webhookFromRow) (src: backend/internal/database/authstore/authstore.go#markPaused) (test: backend/internal/database/authstore/webhook_owner_disabled_test.go#TestWebhook_PausedWhenOwnerDisabled)
- **Step-up**: a proof of identity made within the last 15 minutes (`RecentAuthWindow`). See
  [[glossary#Step-up]].

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `webhook_configs` | Every hook: `url`, `events`, `secret` (stored sealed), `enabled`, `payload_format`, `ticket_filter`, `api_key_id` (no foreign key), and the last result (`last_delivery_at`, `last_delivery_status`, `last_delivery_error`). | [[data-notifications#webhook_configs]] |
| `webhook_deliveries` | One row per delivery, the history. `event` holds ids only and is read by redelivery. Pruned to 25 rows per hook. | [[data-notifications#webhook_deliveries]] |
| `notification_outbox` | The `webhook` channel rows: one fan-out row per change, then one row per hook. | [[data-notifications#notification_outbox]] |
| `audit_log` | One entry per create, update, delete and re-approval, in the change's transaction. | [[data-audit]] |

## Rules

In the rules, "a key" is an API key or an OAuth client. Who may change a hook, and how:

1. Hooks are administered only from the admin router, which requires the administrator role and, on every route, a session that has passed any second factor it owes and owes no password change (`RequireMFA`). A service account, which an OAuth client acts as, cannot be an administrator, so no OAuth client passes the role check. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/domain/user/user.go#ErrServiceAccount) (src: backend/internal/middleware/auth.go#RequireMFA) (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)")
2. Creating a hook needs a session with a step-up proof. An API key gets `403 session_required`; an OAuth client is turned away earlier, by the administrator role check, with `403 forbidden`, because its service user is never an administrator (`ErrServiceAccount`: "a service account cannot sign in, hold a password or second factor, or be an administrator"). A session whose proof is older than 15 minutes gets `403 reauth_required`. The route checks both before the handler runs. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse) (src: backend/internal/domain/auth/session.go#RecentAuthWindow) (src: backend/internal/domain/user/user.go#ErrServiceAccount) (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_CreateAsksForFreshProof) (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_KeyCannotCreateOrEdit) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)
3. Re-approving a paused hook needs the same session-only, step-up rule as creating one. The route carries the check; the handler refuses a machine credential again. The route table test pins that a stale session is answered `403 reauth_required`. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/server/handler_admin_credentials.go#Server.handleReapproveWebhook) (test: backend/internal/server/handler_webhook_key_pause_test.go#TestWebhookKeyPause_AKeyCannotReapprove) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)
4. Editing a hook is refused to any machine credential, in the route and again in the handler (`refuseMachine`). The handler's own refusal is pinned with the router's rule absent. (src: backend/internal/server/handler_admin_credentials.go#refuseMachine) (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) (test: backend/internal/server/handler_webhook_machine_direct_test.go#TestWebhookHandlers_RefuseAMachineWithoutTheRouter) (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_MachineRefusalIsOneText)
5. An edit that changes the address, or turns a switched-off hook back on, needs a step-up proof. Any other session edit does not. The handler asks for the proof before it judges the address, so a stale session that sends a private address gets `403 reauth_required`, not `400 invalid_url`. (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) (src: backend/internal/server/handler_admin_credentials.go#webhookPatch.applyTo) (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_URLChangeAsksForFreshProof)
6. The step-up decision is made again inside the write, on the locked row (`GetWebhookConfigForUpdate`, `FOR UPDATE`). An edit that raced with a re-point cannot skip the proof, and cannot put the old address or the old key link back. If the second decision asks for proof, nothing is written and a stale session is answered `403 reauth_required`. (src: backend/internal/database/authstore/authstore.go#Store.UpdateWebhookAudited) (src: backend/queries/auth.sql:256) (test: backend/internal/server/handler_webhook_race_test.go#TestWebhookUpdate_IsBuiltOnTheLockedRow) (test: backend/internal/server/handler_webhook_patch_unit_test.go#TestWebhookPatch_IsAppliedToTheRowAsItIsNow)
7. The address is compared as the raw string. A different spelling of the same address (case, trailing slash, userinfo, default port, fragment) counts as a change and asks for proof. (src: backend/internal/server/handler_admin_credentials.go#webhookPatch.applyTo)
8. A change of address clears `api_key_id`, so a hook re-pointed in a session has no key. Resending the stored address keeps the link. (src: backend/internal/server/handler_admin_credentials.go#webhookPatch.applyTo) (test: backend/internal/server/handler_webhook_key_pause_test.go#TestWebhookKeyPause_ASessionEditingTheAddressTakesItOver)
9. Deleting a hook needs no proof. An API key whose owner is an administrator and that holds `webhooks:write` may delete one. (src: backend/internal/server/handler_admin_credentials.go#Server.handleDeleteWebhook) (src: backend/internal/server/routes.go#Server.adminRouter) (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_KeyListsAndDeletes)
10. An API key may list hooks and read delivery history (`webhooks:read`), and may redeliver only with `webhooks:write` and `tickets:read` both. The route table gives these scopes and no scope to an OAuth client. (src: backend/internal/server/routes.go#Server.adminRouter) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)

Validation on create, in the order the handler runs it:

11. The body must decode. The shared decoder answers `400 bad_request` for an empty body, `415 unsupported_media_type` unless the content type is `application/json`, `413 request_too_large` over 1 MiB, `400 unknown_field` for a field the handler does not declare, and `400 bad_request` for a value of the wrong type (for example `enabled` that is not a boolean). (src: backend/internal/server/respond.go#decodeJSON) (src: backend/internal/server/respond.go#maxJSONBody) (test: backend/internal/server/handler_admin_webhook_create_test.go#TestWebhookCreate_EnabledMustBeBoolean)
12. `events` must be present and non-empty. Each entry is `*` or one of the 17 names in `WebhookEvents`, compared exactly and case-sensitively. A missing or empty list gives `400 missing_events`, and a bad name gives `400 invalid_event_name`. (src: backend/internal/server/handler_admin_credentials.go#checkEvents) (src: backend/internal/domain/notification/channels.go#IsWebhookEvent) (test: backend/internal/server/handler_admin_webhook_format_test.go#TestWebhookCreate_RejectsWithoutEvents) (test: backend/internal/server/handler_admin_webhook_format_test.go#TestWebhookCreate_RejectsUnknownEventName)
13. `url` must parse, use `http` or `https`, name a host, resolve (a name that does not resolve is refused), and resolve to no internal address. A blank URL fails the scheme check. A failure gives `400 invalid_url`, whose message is the error text. (src: backend/internal/safehttp/safehttp.go#ValidateURL) (src: backend/internal/safehttp/safehttp.go#ValidateURLContext) (test: backend/internal/server/handler_webhook_url_test.go#TestWebhookUpdate_ChecksTheTargetAddressAsCreateDoes)
14. A non-blank `secret` must be at least 16 characters, counted as runes with `utf8.RuneCountInString`, not bytes. A shorter one gives `400 secret_too_short`. A blank secret is not checked: on create it means unsigned, on PATCH it clears the stored secret. (src: backend/internal/server/handler_admin_credentials.go#checkWebhookSecret) (src: backend/internal/server/handler_admin_credentials.go#minWebhookSecretRunes) (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_SecretMinimum)
15. `payload_format` is `raw` when absent or blank, and otherwise one of `raw`, `slack`, `teams`, `discord` or `jira`. Anything else gives `400 invalid_payload_format`. The column has a matching CHECK. (src: backend/internal/server/handler_admin_credentials.go#validPayloadFormat) (src: backend/internal/server/notify/format.go#Format.IsValid) (src: backend/internal/database/migrations/000026_webhook_payload_format.up.sql:12) (test: backend/internal/server/handler_admin_webhook_format_test.go#TestWebhookCreate_RejectsAnUnknownPayloadFormat)
16. `enabled` defaults to true on create. An explicit `false` stores a disabled hook. (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateWebhook) (test: backend/internal/server/handler_admin_webhook_create_test.go#TestWebhookCreate_EnabledDefaultsToTrue) (test: backend/internal/server/handler_admin_webhook_create_test.go#TestWebhookCreate_EnabledFalseIsStoredDisabled)
17. A `filter` is checked only when it is sent. On create, an absent, `null` or `{}` filter means no filter. On PATCH, an absent `filter` keeps the stored filter; `null` or `{}` clears it; an object replaces the whole filter. The decoder refuses unknown keys, because an ignored key would widen the hook. (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilter) (test: backend/internal/server/handler_admin_webhook_filter_test.go#TestWebhookCreate_WithoutAFilterHasAnEmptyOne) (test: backend/internal/server/handler_admin_webhook_filter_test.go#TestWebhookUpdate_NullFilterClearsIt) (test: backend/internal/server/handler_admin_webhook_filter_test.go#TestWebhookUpdate_OmittingTheFilterKeepsIt)
18. The filter checks run in this order, and the first failure is the answer: decode (`invalid_filter`), priorities (`invalid_filter_priority`), category ids (`unknown_filter_category`), group ids (`unknown_filter_group`), type and item ids (`unknown_filter_type`, `unknown_filter_item`, `contradictory_filter`), then an inverted empty filter (`empty_inverted_filter`). `type_ids` and `item_ids` may each hold at most 200 ids; the code sets no limit on `category_ids` or `group_ids`. The 200 cap is checked before any id is looked up and answers `400 invalid_filter`. Then each type is checked for existence (`unknown_filter_type`) and for a contradiction with the categories (`contradictory_filter`), in order, and then each item the same way (`unknown_filter_item`, then `contradictory_filter`). Inactive categories, types and items are accepted. A refused filter stores nothing. (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilter) (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilterTypesAndItems) (src: backend/internal/server/handler_admin_credentials.go#maxFilterCTIIDs) (test: backend/internal/server/handler_admin_webhook_filter_test.go#TestWebhookFilter_RefusalOrder) (test: backend/internal/server/handler_admin_webhook_typeitem_test.go#TestWebhookFilter_TypeAndItemRefusals) (test: backend/internal/server/handler_admin_webhook_filter_test.go#TestWebhookCreate_AcceptsAnInactiveCategory)
19. A filter condition is an allow-list over the ticket's state (category, type, item, priority, assignee group). Each non-empty list must contain the ticket's value, all conditions must hold together, and `invert` flips the result. An empty filter admits every ticket. A ticket with no group, type or item never matches a non-empty list for that field, so with `invert` set the filter admits that ticket whatever its other fields say. A ticket with no ticket state at all is admitted (edge case 21). (src: backend/internal/domain/notification/webhook_filter.go#WebhookFilter.Admits) (src: backend/internal/domain/notification/webhook_filter.go#inOpt) (src: backend/internal/domain/notification/webhook_filter.go#WebhookFilter.IsEmpty) (test: backend/internal/server/notify/webhook_filter_queue_test.go#TestQueueFilter_InvertedAndUnfilteredHooks)
20. Priorities in a filter are one of `critical`, `high`, `medium`, `low`. (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilter) (src: backend/internal/domain/ticket/ticket.go#Priority.Valid)
21. The secret is never sent in any response of these routes (`json:"-"`), and neither is the link to a key (`api_key_id`). Every response that carries a hook carries `url_masked`. The full `url` is sent only to a signed-in session. A key reads the masked form only, and its response has no `url` key at all. (src: backend/internal/server/handler_admin_credentials.go#newWebhookView) (src: backend/internal/server/handler_admin_credentials.go#maskWebhookURL) (src: backend/internal/server/handler_admin_credentials.go#Server.handleListWebhooks) (test: backend/internal/server/handler_webhook_mask_unit_test.go#TestWebhookView_URLOnlyForASession) (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_SessionReadsFullURL)
22. A change of `url` clears the hook's last result and its delivery history, in the same write. A result for a URL the hook no longer has is not recorded. (src: backend/internal/database/authstore/authstore.go#Store.UpdateWebhook) (src: backend/queries/auth.sql:183) (src: backend/queries/auth.sql:232) (test: backend/internal/database/webhook_filter_history_test.go#TestAuthStore_UpdateWebhook_FilterAndHistoryTogether)

Auditing and events:

23. Create, delete and re-approval each write their audit entry in the same transaction as the change, so a change that cannot be recorded does not happen. An update writes its entry in the same way, except that one that changes nothing an entry can say writes none (rule 25). (src: backend/internal/database/authstore/authstore.go#Store.CreateWebhookAudited) (src: backend/internal/database/authstore/authstore.go#Store.DeleteWebhookAudited) (src: backend/internal/database/authstore/authstore.go#Store.ReapproveWebhookAudited)
24. The audit entry records `url_host` (host only, no port), `events`, `enabled`, `payload_format`, `filter` (ids and priorities as one JSON string) and `signed` (whether a secret is set; a hook whose secret cannot be read counts as unsigned). It never records the path, the query or the secret. (src: backend/internal/server/credentials_audit.go#webhookState) (src: backend/internal/server/credentials_audit.go#hostOf)
25. An update records `url_changed` or `signature_changed` when the address or the secret was replaced, or when the secret that was replaced could not be read. An edit that changes nothing an entry can say writes no entry. A re-save that sends the same secret again changes nothing. (src: backend/internal/server/credentials_audit.go#webhookUpdatedEntry) (test: backend/internal/server/handler_webhook_secret_unreadable_test.go#TestWebhookAudit_ClearingAnUnreadableSecretIsSigChanged) (test: backend/internal/server/handler_webhook_secret_unreadable_test.go#TestWebhookAudit_ResaveWithoutSecretChangeWritesNoEntry)
26. The webhook feature raises no ticket events of its own. It sends the events that ticket changes raise. Sending `ticket.followed` and `ticket.unfollowed` depends on the hook naming them (rule 29). (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.Dispatch)

Delivery:

27. A change that carries an event for webhooks is queued on the `webhook` channel in the change's transaction ([[events-and-outbox]]). The queue then writes one row for each hook that is enabled, not paused, subscribed to a kind of the change, and admitted by its filter, and takes the change's row in the same transaction (`Store.Split`, as the email split does). A fan-out that finds no such hook takes the change's row and queues nothing. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.fanOut) (src: backend/internal/server/notify/split.go#queueChildren) (src: backend/internal/database/outboxstore/outboxstore.go#Store.Split) (test: backend/internal/server/notify/webhook_queue_test.go#TestFanOut_AFailedInsertLeavesNoChildAndEachHookIsSentOnce)
28. The per-hook row id is a version 5 (SHA-1) UUID: `uuid.NewSHA1` with the fan-out row's id as the namespace and the 16 bytes of the hook's id as the name. `Split` takes the fan-out row first, by deleting it, and queues the children only if that delete removed a row. A fan-out that committed is therefore not run again (its row is taken), and one that failed queued nothing, so a repeat never queues a hook twice. A per-hook row that was sent but not settled before a crash is sent again once its claim lease expires, with the same `X-GHD-Delivery`. Outside the worker, where no fan-out row id is in the context, the per-hook id is random and the rows are queued one at a time. An error while encoding one hook's row fails the whole fan-out before anything is queued, and the worker tries it again. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.fanOut) (src: backend/internal/database/outboxstore/outboxstore.go#Store.splitOnce) (src: backend/queries/outbox.sql:40) (test: backend/internal/server/notify/webhook_fanout_pg_test.go#TestFanOut_ARerunOfATakenParentQueuesNothing)
29. A hook is subscribed to a change when any kind of the change is in its `events`, or when `events` is `*` or empty and the kind is not opt-in. `ticket.followed` and `ticket.unfollowed` are opt-in: only a hook that names them receives them. `guest.link_resent` and `ticket.cc_added` are never webhook events: a change whose only kinds are outside `WebhookEvents` is not queued for webhooks, and a change that also carries another kind reaches a hook under that other kind. (src: backend/internal/server/notify/webhook.go#subscribedKinds) (src: backend/internal/domain/notification/channels.go#OptInWebhookEvents) (src: backend/internal/domain/notification/channels.go#Carries) (test: backend/internal/server/notify/g4_events_test.go#TestSubscribedKinds_FollowEventsAreOptInByName) (test: backend/internal/server/notify/webhook_one_delivery_test.go#TestWebhook_NeverCarriesCCAdded) (test: backend/internal/domain/notification/cc_event_test.go#TestCarries_CCRowsReachTheEmailChannel)
30. A hook is told the change under the first kind, in the fixed order, that it subscribes to. Its body and its `X-GHD-Event` name that kind. The name is worked out again at every attempt from the subscription as it is then, so a hook edited while a retry waits is sent the retry under its new name. A routed assignment (routing made it inside a create) names no actor when the hook is told `ticket.assigned`. (src: backend/internal/server/notify/webhook.go#forHook) (test: backend/internal/server/notify/webhook_one_delivery_test.go#TestOneDelivery_AHookOnSeveralNamesGetsOneDelivery) (test: backend/internal/server/notify/webhook_one_delivery_test.go#TestOneDelivery_ARetryRecomputesTheNameFromTheSubscriptionNow) (test: backend/internal/server/notify/webhook_one_delivery_test.go#TestOneDelivery_ARoutedCreateNamesNoActorUnderAssignedAndTheCreatorUnderCreated)
31. Every attempt checks the hook as it is then, in this order, and drops the row, with a reason, when the hook is not enabled (`disabled`), is paused (`paused`), no longer subscribes to any kind of the change (`unsubscribed`), points at another URL (`url_changed`, compared by SHA-256 of the URL), or no longer admits the ticket (`filter`). A body that cannot be built is dropped as `unbuildable`. The reason is recorded only on a history entry that is already `retrying`, which is the entry of an earlier failed attempt; that entry becomes `result: dropped` with `drop_reason` set (rule 43). A row dropped on its first attempt has no history entry, so the drop writes nothing. A drop is not an attempt and does not change `attempts`. A drop settles the row: it is deleted, nothing is marked failed, and nothing is retried. The paused case is also described in a second DESIGN passage; see the open questions. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.markDropped) (src: backend/internal/server/notify/webhook.go#DropReasons) (src: backend/queries/webhook_deliveries.sql:16) (test: backend/internal/server/notify/webhook_dropped_test.go#TestQueue_DroppedRetryMarksItsHistoryEntry) (test: backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_MarkDroppedOnlyChangesARetryingEntry)
32. A row whose hook was deleted is settled with no history entry, because the history went with the hook. A database error while loading the hook is not a drop: the attempt fails and is retried like any other failure. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued) (test: backend/internal/server/notify/webhook_dropped_test.go#TestQueue_DroppedRetryMarksItsHistoryEntry)
33. Each attempt signs with the hook's current secret, not the one in force when the row was queued. The secret is read through the store, which opens it (rule 56). (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.post) (test: backend/internal/server/notify/webhook_queue_guards_test.go#TestQueue_SecretChangedBetweenAttemptsUsesTheCurrentSecret) (test: backend/internal/server/notify/webhook_atrest_test.go#TestWebhookSignatureV2_SealedSecretSignsWithPlaintext)
34. The request is `POST` with `Content-Type: application/json`, and carries `X-GHD-Delivery` (the row id, the same on every retry) and `X-GHD-Event` (the kind the hook is told). (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.post) (src: backend/internal/server/notify/webhook.go#DeliveryHeader) (src: backend/internal/server/notify/webhook.go#EventHeader) (test: backend/internal/server/notify/webhook_filter_queue_test.go#TestQueueFilter_MatchingHookGetsTheDeliveryHeaders)
35. A hook with a non-blank secret also carries `X-GHD-Signature` and `X-OHD-Signature`, both with the same value: `sha256=` followed by the lower-case hex HMAC-SHA256 of the body alone, keyed with the secret's bytes. It also carries `X-GHD-Timestamp` (unix seconds of this attempt, in decimal) and `X-GHD-Signature-V2`, whose value is `sha256=` followed by the lower-case hex HMAC-SHA256, keyed with the secret's bytes, of `<X-GHD-Timestamp>.<X-GHD-Delivery>.<body>`: the timestamp as sent, the delivery id in canonical UUID form, and the body bytes as sent. Each retry signs anew: the same delivery id and a new timestamp. The body-only headers are deprecated. (src: backend/internal/server/notify/webhook.go#SignatureV2Header) (src: backend/internal/server/notify/webhook.go#SignatureHeader) (src: backend/internal/server/notify/webhook.go#hmacSHA256) (test: backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_ReceiverRecomputesOverTimestampDeliveryAndBody) (test: backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_EachRetrySignsAnew) (test: backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_BodyOnlyHeadersAreUnchanged)
36. A hook with a blank secret carries no signature headers. (test: backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_UnsignedHookCarriesNoSignatureHeaders)
37. A `2xx` answer is a success. Any other answer is a failure of class `http_status` with the status code. A redirect is not followed: the client returns the `3xx` as the answer. A request that cannot even be built is class `other`. (src: backend/internal/safehttp/safehttp.go#Client) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.post) (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_RedirectIsRecordedWithItsRealCodeAndNotFollowed)
38. A failure is retried when its class is `timeout`, `dns`, `tls` or `connection`, or when it is `http_status` with a `5xx` or `429`. A `blocked_address`, any other status and any other class is final. (src: backend/internal/server/notify/webhook.go#shouldRetry) (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_RetryDecisions)
39. The queue retries by the outbox schedule. The delay after attempt `n` is 30 seconds doubled `n-1` times, capped at one hour. The row gives up after eight attempts. A `Retry-After` from the receiver replaces the delay when it is longer, up to one hour. `Retry-After` is read as a count of seconds or as an HTTP date; an absent, malformed or past value counts as zero. The delays after attempts 1 to 7 are therefore 30 s, 60 s, 120 s, 240 s, 480 s, 960 s and 1920 s. The attempt count is the outbox row's count of claims, so a claim that the worker never finished (a crash mid-send) uses up one of the eight. (src: backend/internal/server/notify/outbox.go#defaultBackoff) (src: backend/internal/server/notify/outbox.go#NewWorker) (src: backend/internal/server/notify/outbox.go#Worker.deliver) (src: backend/internal/server/notify/webhook.go#parseRetryAfter) (src: backend/queries/outbox.sql:8) (test: backend/internal/server/notify/outbox_test.go#TestDefaultBackoff) (test: backend/internal/server/notify/webhook_queue_test.go#TestWorker_HonoursRetryAfterWithinTheCap)
40. When the final attempt fails, the row keeps only its ids, and its history entry says `retrying: false` with the failure class. The row's `last_error` is `webhook delivery failed: <class> (status <n>)`, with anything shaped like an address replaced by `[address]`. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.scrubFailedRow) (src: backend/internal/server/notify/outbox.go#Worker.fail) (test: backend/internal/server/notify/webhook_rebuild_test.go#TestQueue_FinalFailureScrubsTheStoredRow)
41. A failed row is kept for 30 days and then deleted by the outbox cleanup, which runs hourly. (src: backend/internal/server/notify/outbox.go#NewWorker) (src: backend/internal/server/notify/outbox.go#Worker.Run) (src: backend/internal/database/outboxstore/outboxstore.go#Store.DeleteFailedBefore)
42. The hook's last result is recorded on the hook row, and only an attempt that started no earlier than the recorded one, for the same URL, replaces it. (src: backend/internal/database/authstore/authstore.go#Store.RecordWebhookDelivery) (src: backend/queries/auth.sql:232)
43. The history stores an error class, never a message. `result` is one of `ok`, `http_status`, `timeout`, `dns`, `tls`, `blocked_address`, `connection`, `other` or `dropped`. The class is worked out in this order: a refused address, then a timeout (anything that is a `net.Error` reporting a timeout), then a DNS error, then a TLS certificate or record error, then a dial error or an unexpected end of stream (`connection`), and anything else is `other`. `dropped` is set on an entry that was `retrying` when its queued retry was dropped (rule 31). A CHECK ties it to `drop_reason`: `result` is `dropped` exactly when `drop_reason` is not empty. `drop_reason` is one of `disabled`, `unsubscribed`, `url_changed`, `filter`, `paused` or `unbuildable`. Both were added by migration 000051. A status outside 100 to 999 is stored as 0. Error text goes to the log, with the URL removed. (src: backend/internal/server/notify/webhook.go#classifyDeliveryError) (src: backend/internal/server/notify/webhook.go#withoutURL) (src: backend/internal/server/notify/webhook.go#DeliveryErrors) (src: backend/internal/database/migrations/000051_webhook_delivery_dropped.up.sql:11) (src: backend/internal/database/migrations/000051_webhook_delivery_dropped.up.sql:18) (test: backend/internal/server/notify/webhook_test.go#TestClassifyDeliveryError) (test: backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_RefusesFreeText) (test: backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_DropReasonsMatchTheCheck)
44. Each attempt is written to the history under its delivery id, and the hook keeps the newest 25 deliveries by the time of their first attempt. The cap is `WebhookHistoryLimit`, applied after every write. A retry updates the delivery's one row: its attempt count goes up by one and its latest status and result replace the earlier ones. (src: backend/internal/database/authstore/authstore.go#WebhookHistoryLimit) (src: backend/internal/database/authstore/authstore.go#Store.RecordWebhookAttempt) (src: backend/queries/webhook_deliveries.sql:1) (src: backend/queries/webhook_deliveries.sql:24) (test: backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_RetriesUpdateOneRow) (test: backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_KeepsTheNewest25PerHook)
45. The history row keeps the event as ids only: the event name, ticket id, actor id, time, the target hook id, a SHA-256 of the hook's URL (never the URL), the payload keys of the kinds the hook was sent, and, for opt-in kinds, the kinds (`Kinds`). `ticket.linked` also keeps `link_type`. It never holds an address, a subject, a tracking number or reply text. (src: backend/internal/server/notify/webhook_body.go#historyEvent) (src: backend/internal/server/notify/webhook_body.go#historyKeys) (test: backend/internal/server/notify/g4_events_test.go#TestStoredCopies_HoldOnlyWhatTheHookMayReceive)
46. A chat or ITSM row keeps its message content until the row is sent, or until the final failure scrubs it (rule 40). A raw row holds ids only from the start. (src: backend/internal/server/notify/webhook_body.go#rowFor) (src: backend/internal/server/notify/webhook_body.go#keepOnly) (test: backend/internal/server/notify/webhook_rebuild_test.go#TestQueue_RetryingRowKeepsItsContent)

Redelivery:

47. `POST .../deliveries/{delivery}/redeliver` queues the stored event again under a new random row id, with the hook as its target, and answers `202`. The worker sends it later and judges it like any other per-hook row. The row is queued with `Enqueue`, not split off a fan-out parent. (src: backend/internal/server/handler_admin_webhook_history.go#Server.handleRedeliverWebhook) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.Redeliver) (test: backend/internal/server/handler_admin_webhook_history_test.go#TestWebhookRedeliver_QueuesTheEventAgain) (test: backend/internal/server/notify/webhook_filter_queue_test.go#TestQueueFilter_RedeliveredRowIsRecheckedAtSend)
48. Redelivery checks, in this order: the hook exists (`404`); it is enabled (`409 webhook_disabled`); it is not paused (`409 webhook_paused`, whatever the cause of the pause); the delivery exists for that hook (`404`, so another hook's delivery id is not found); the hook still subscribes to a kind of the stored event (`409 webhook_not_subscribed`); the ticket can be read when the hook has a filter (`409 webhook_filter_unverifiable` when it cannot); and the filter admits the ticket as it is now (`409 webhook_filter_excludes`). The ticket is read only when the hook has a filter or does not send raw bodies, so a raw hook with no filter reads nothing. An empty filter admits every ticket whatever the format. A disabled or paused hook therefore answers `409` even for an unknown delivery id. A malformed hook id or delivery id answers `400 bad_request`. Any other error is a `500 internal_error`, and nothing is queued by a refusal. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.Redeliver) (src: backend/internal/server/handler_admin_webhook_history.go#Server.handleRedeliverWebhook) (test: backend/internal/server/handler_webhook_redeliver_paused_test.go#TestWebhookRedeliver_APausedHookSaysItIsPausedAndNotDisabled) (test: backend/internal/server/notify/webhook_paused_test.go#TestRedeliver_PausedAndDisabledAreToldApart) (test: backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_EventIsScopedToItsHook)
49. A chat or ITSM message is rebuilt from the ticket as it is now: its subject, tracking number and status name, and the priority for `ticket.created`. A raw hook gets the stored ids as they were. The text of a reply is included only when that reply still exists on that ticket and is public, and a note never carries text and its reply is not looked up. If the ticket cannot be read the message is its headline only. The production source is the ticket service: it answers "not found" for a missing ticket and reads the reply from the ticket's replies. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.rebuild) (src: backend/internal/server/webhook_source.go#webhookEventSource.TicketFacts) (src: backend/internal/server/webhook_source.go#webhookEventSource.PublicReplyBody) (test: backend/internal/server/notify/webhook_rebuild_test.go#TestRedeliver_ChatMessageIsRebuiltFromTheTicketNow) (test: backend/internal/server/notify/webhook_rebuild_test.go#TestRedeliver_NeverSendsAReplyThatIsGoneOrInternal) (test: backend/internal/server/notify/webhook_rebuild_test.go#TestRedeliver_ANoteNeverCarriesText) (test: backend/internal/server/notify/webhook_rebuild_test.go#TestRedeliver_TicketGoneSendsTheHeadlineOnly) (test: backend/internal/server/notify/webhook_rebuild_test.go#TestRedeliver_RawHookNeverConsultsTheTicket)
50. Redelivery needs the redeliverer to be wired. Without it the route answers `503 unavailable`. The server wires it (`WithWebhookRedeliverer(webhookDisp)` in `cmd/server/main.go`). (src: backend/internal/server/handler_admin_webhook_history.go#WithWebhookRedeliverer)

Outbound addresses (the SSRF guard, [[ssrf-and-outbound]]):

51. Every address that a create or an edit sends is checked when it is saved, and every address is checked again at connection time. The check at connection time vets every address a name resolves to and dials the first one vetted, never the name, so a name cannot be re-resolved to a private address. A name that resolves to no address is refused. (src: backend/internal/safehttp/safehttp.go#guard.guardedDial) (src: backend/internal/safehttp/safehttp.go#checkIP) (src: backend/internal/safehttp/safehttp.go#newClient) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_EveryResolvedAddressIsChecked)
52. The refused ranges are loopback, private, link-local, unspecified and multicast addresses, plus the 17 extra ranges in `extraInternalRanges`. "Private" means what Go's `net.IP.IsPrivate` covers: RFC 1918 IPv4 and `fc00::/7`. Multicast includes interface-local multicast. An IPv4-mapped IPv6 address is unwrapped and checked again as IPv4. (src: backend/internal/safehttp/safehttp.go#checkIP) The extra ranges are `0.0.0.0/8`, `100.64.0.0/10`, `192.0.0.0/24`, `198.18.0.0/15`, `240.0.0.0/4`, `64:ff9b::/96`, `2002::/16`, `2001::/32`, `64:ff9b:1::/48`, `::/96`, `fec0::/10`, `100::/64`, `2001:db8::/32`, `192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24` and `192.88.99.0/24`. Refused addresses are not retried. (src: backend/internal/safehttp/safehttp.go#extraInternalRanges) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestCheckIP_RefusesTheC15Ranges)
53. The dispatcher's client has a 10-second overall timeout. Its dialer has a 10-second dial timeout, and the TLS handshake and response header have the same 10 seconds. No proxy variable is read. (src: backend/internal/server/notify/webhook.go#NewWebhookDispatcher) (src: backend/internal/safehttp/safehttp.go#newGuard) (src: backend/internal/safehttp/safehttp.go#newClient) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestClient_IgnoresProxyEnvironment)
54. Save-time checks look up names with a 10-second bound (`validateLookupTimeout`). (src: backend/internal/safehttp/safehttp.go#ValidateURL)
55. A restricted session (the account holds a second factor that the session has not proved, `auth.Restricted`) is refused every webhook route with `403 mfa_cleanup_required` before the admin role, MFA and key checks in rules 1 to 10 run, because the cleanup gate sits ahead of routing in `Server.buildRouter`. None of the webhook routes is on the cleanup allow list. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/server/server.go#Server.buildRouter) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused)

The signing secret at rest, the order of a PATCH, and the unqueued path:

56. The signing secret is stored sealed. `CreateWebhook` and `UpdateWebhook` seal a non-empty secret before they write it, bound to the hook's row by the location `webhook_configs.secret/<hook id>`, and the empty string stays empty. A store with no key refuses to write a secret and never stores it in clear. A read opens the secret; a stored value that is not an `enc:v1:` envelope (legacy plaintext) is returned as it is, and is sealed at the next start. The key is derived from `SESSION_SECRET`. The API still returns no secret. (src: backend/internal/database/authstore/authstore.go#Store.sealSecret) (src: backend/internal/database/authstore/authstore.go#webhookSecretLocation) (src: backend/internal/database/authstore/authstore.go#Store.WithKey) (src: backend/internal/atrest/atrest.go#Reveal) (src: backend/cmd/server/main.go#secretsKey) (test: backend/internal/server/notify/webhook_atrest_test.go#TestWebhookSignatureV2_SealedSecretSignsWithPlaintext) (spec: DESIGN.md, section "Secrets at rest (1.3.0)")
57. A secret that does not open (after a lost `SESSION_SECRET`, or a row edited by hand) reads as `""` with `SecretUnreadable` set, and the hook is paused with the reason `SecretUnreadableReason`: "Its signing secret cannot be read; set a new one". The dispatcher never sends a paused hook, so the hook is not sent unsigned, nor signed with a key the server does not hold. If the hook is also paused because of its key, the reason shown is still this one. (src: backend/internal/database/authstore/authstore.go#Store.webhookFromRow) (src: backend/internal/database/authstore/authstore.go#SecretUnreadableReason) (src: backend/internal/database/authstore/authstore.go#markPaused) (test: backend/internal/server/notify/webhook_atrest_test.go#TestWebhookDispatch_UnreadableSecretNeverSends)
58. A PATCH of a hook whose secret cannot be read, and that sends no `secret`, is refused `409 webhook_secret_unreadable` and nothing is written: any other edit would be laid on a hook whose signing key is unknown. A PATCH that sends a `secret` applies: a new value of at least 16 characters re-signs the hook and lifts the pause, and an empty value clears the secret, so the hook sends unsigned from then on. The audit entry says `signature_changed`. (src: backend/internal/server/handler_admin_credentials.go#webhookPatch.applyTo) (src: backend/internal/server/handler_admin_credentials.go#errSecretUnreadable) (test: backend/internal/server/handler_webhook_secret_unreadable_http_test.go#TestWebhookPatch_UnreadableSecretWithoutNewSecretIs409) (test: backend/internal/server/handler_webhook_secret_unreadable_test.go#TestWebhookPatch_UnreadableSecretRefusesEditsWithoutSecret) (test: backend/internal/server/handler_webhook_secret_unreadable_test.go#TestWebhookPatch_NewSecretUnpauses)
59. Adopting a lost key (`adopt-secrets-key`, an operator command) clears the unreadable secret of a hook and disables the hook; a hook with no secret is never touched. A cleared hook can be switched on again without a new secret: the edit asks for a step-up proof, as any switch-on does, and the hook then sends unsigned like a hook made without a secret. Nothing marks it. (src: backend/queries/auth.sql:272) (src: backend/internal/server/handler_admin_credentials.go#webhookPatch.applyTo) (test: backend/internal/server/handler_webhook_secret_unreadable_test.go#TestWebhookPatch_ReenablingAClearedHookWithoutSecretIsAccepted) (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_NeverDisablesAnUnsignedHook) (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)")
60. A PATCH runs its checks in this order, and the first failure is the answer: a machine credential (`403 session_required`); a malformed id (`400 bad_request`); an unknown hook (`404 not_found`, before the body is read); the body decode (rule 11); the step-up proof, when the body changes the address or turns a switched-off hook on (`403 reauth_required`); `url` (`400 invalid_url`); `events`, only when sent (`400 missing_events`, `400 invalid_event_name`; an empty list is refused, an absent or `null` list keeps the stored events); `secret` (`400 secret_too_short`; an absent or `null` secret keeps the stored one); `payload_format`; `filter`. Then one transaction locks the row and decides again, in this order: the proof for a re-point, `409 webhook_secret_unreadable`, the proof for a switch-on. The saved hook is read again and answered `200`. (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) (src: backend/internal/server/handler_admin_credentials.go#webhookPatch.applyTo) (test: backend/internal/server/handler_admin_webhook_filter_test.go#TestWebhookUpdate_FilterIsCheckedAfterTheOtherFields) (test: backend/internal/server/handler_admin_clienterrors_misc_test.go#TestAdminPluginsAndWebhooks_ClientErrors) (test: backend/internal/server/handler_admin_webhook_format_test.go#TestWebhookUpdate_RejectsWithEmptyEvents)
61. A row queued before one change, one event (#506) has no `kinds` and is read as a one-kind change; a row queued before the ticket filter (#413) has its ticket state under the old `attrs` key, which the decoder reads as the state; a row with no state at all is delivered whatever the filter says, with a warning logged. A per-hook row queued before the fan-out change carries its hook and URL hash and is one delivery to that hook. (src: backend/internal/domain/notification/codec.go#DecodeEvent) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.admits) (test: backend/internal/server/notify/webhook_one_delivery_test.go#TestOneDelivery_ARowInTheOldShapeIsDeliveredAsBefore) (test: backend/internal/server/notify/webhook_one_delivery_test.go#TestOneDelivery_AnOldPerHookRowIsStillOneDelivery)
62. A dispatcher built without a queue sends at once, in a goroutine per hook, and never retries; it records the hook's last result but no history. It still skips a paused hook, applies the filter, sets `X-GHD-Delivery` and `X-GHD-Event`, and sends ids only for a raw hook. The server always builds the dispatcher with a queue (`WithQueue` in `cmd/server/main.go`), so only tests reach this path. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.Dispatch) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.WithQueue) (test: backend/internal/server/notify/webhook_queue_test.go#TestDispatch_WithoutAQueueStillSendsTheHeaders) (test: backend/internal/server/notify/webhook_paused_test.go#TestDispatch_WithoutAQueueSkipsAPausedHook) (test: backend/internal/server/notify/webhook_queue_guards_test.go#TestDispatch_WithoutAQueueAlsoSendsIdsOnly)
63. A chat or ITSM row also keeps the copy-recipient ids the change carried (`cc_mail`, `cc_added`, `cc_staff`, `cc_writer`; ids, never addresses), because `rowFor` copies the whole event and removes only the addresses and the guest link. A raw row, the scrubbed row and the history copy hold none of them, because they are built from ids and the named payload keys only. (src: backend/internal/server/notify/webhook_body.go#rowFor) (src: backend/internal/server/notify/webhook_body.go#keepOnly) (src: backend/internal/domain/notification/codec.go#outboxRecord)

    > [!question] No test pins this.

64. A Slack, Teams or Discord hook may carry `message_layouts`: for each event, which lines its message has and in what order (rules 65 to 68). It is a field picker. The administrator writes no text, so the only untrusted input is the values, which are escaped as before. The first line (`[tracking number] headline`) and the closing ticket link are fixed. An event with no entry is sent as the format's default, which is the message as it was before layouts existed, byte for byte; the default is data (`DefaultLayout`), and a stored layout goes through the same renderer. Raw stays ids only and JIRA keeps its fixed keys: a layout stored on a hook of either is kept and does nothing. Pinned by `TestRender_StoredDefaultEqualsAbsent`, `TestWebhook_RawAndJiraIgnoreLayouts`, `TestChatGolden_EveryFormatEveryEvent`. (src: backend/internal/server/notify/format.go#bodyFor) (spec: DESIGN.md, section "Notifications (v1)")
65. A layout is `{subject, lines}`. `subject` puts the subject on the first line (its own block in Teams). `lines` are drawn from `classification`, `holder`, `priority`, `status`, `changes` and `reply`, in the order given. `OfferedFields` is the ceiling: `status` only on `ticket.status_changed`, `ticket.resolved`, `ticket.closed` and `ticket.reopened`; `reply` only where a public reply can be announced and never on `ticket.created`; the rest on every webhook event. A line with nothing to say (no ticket state, no status kind among the hook's kinds, an internal note) is left out, not blank. No address, note text, description, attachment, custom field value, guest link or person's name other than the assignee has a field. Pinned by `TestOfferedFields_Matrix`, `TestOfferedFields_NeverOffersForbidden`, `TestRender_ReplyFieldNeverCarriesNote`, `TestRender_StatusLineKeepsTheStatusKindRule`. (src: backend/internal/server/notify/format.go#summarize) (spec: DESIGN.md, section "Notifications (v1)")
66. `message_layouts` is checked only when sent. On create, absent, `null` and `{}` mean the defaults. On PATCH, absent keeps the stored layouts, `null` or `{}` clears them, and an object replaces the whole map, so an event it leaves out returns to its default. A key must be a webhook event, an entry may hold only `subject` and `lines`, a line must be offered for its event and may appear once. Anything else is `400 invalid_message_layout`, with a message naming the event and the field, and stores nothing. A layout for an event the hook does not list is accepted. Changing a layout never asks for a fresh proof, because it opens no destination; create and PATCH are still a signed-in person's only. Pinned by `TestAdminWebhook_PatchMessageLayouts_AbsentKeepsNullClearsObjectReplaces`, `TestAdminWebhook_InvalidMessageLayout400`, `TestAdminWebhook_MessageLayoutChangeNeedsNoProof`, `TestAdminWebhook_MachineCannotSetMessageLayouts`. (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) (spec: DESIGN.md, section "Notifications (v1)")
67. The layout is read from the hook at every attempt, like the format, the events and the filter. Nothing a layout shows is stored in a row: `rowFor` does not depend on it. The classification and holder lines are made from the ids the row holds, and their names are read when the message is sent, and only when the layout in force for that event has one of those two lines (`needsNames`). A name read that fails sends the message without those lines and logs it. A redelivery rebuilds the message from the ticket as it is now and applies the layout in force when it is sent. Each attempt is signed over the bytes it sends. Pinned by `TestWebhook_LayoutReadAtEachAttempt`, `TestWebhook_NamesReadOnlyWhenLayoutNeedsThem`, `TestWebhook_NamesReadFailureSendsWithoutLines`, `TestRedeliver_AppliesLayoutAtReplaySend`, `TestWebhookSignatureV2_SignsRenderedLayoutBody`, `TestWebhookRow_LayoutAddsNothingToRow`. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.withPlacement) (spec: DESIGN.md, section "Notifications (v1)")
68. A stored value that does not decode as layouts reads as none: the hook sends its default messages and each attempt logs a warning. The next save that sends `message_layouts` replaces it. Pinned by `TestAuthstore_UndecodableLayoutsReadAsDefault`. (src: backend/internal/database/authstore/authstore.go#Store.webhookFromRow) (spec: DESIGN.md, section "Notifications (v1)")

## Edge cases

1. A 15-character secret made of two-byte characters (30 bytes) is refused, and a 16-character one is accepted. (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_SecretMinimum)
2. A PATCH with `secret: ""` clears the stored secret. A PATCH without `secret` leaves it. (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_SecretMinimum)
3. A secret shorter than 16 characters that was stored earlier keeps working, and the security warnings list the hook under `webhook_short_secret` with its id and host. The warning never carries the secret, the path or the userinfo. A hook whose secret cannot be read is not listed, because its secret reads as empty. (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_SecretMinimum) (test: backend/internal/server/handler_admin_settings_warnings_test.go#TestSecurityWarnings_ShortWebhookSecret)
4. An API key that sends a create or any PATCH gets `403 session_required`, and nothing is stored or changed. An OAuth client gets `403 forbidden` from the role check. (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_KeyCannotCreateOrEdit)
5. A stale session that re-points a hook gets `403 reauth_required` and nothing changes. The same stale session can still resend the stored address, switch the hook off, or change its events. (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_URLChangeAsksForFreshProof)
6. A stale session that turns a switched-off hook on gets `403 reauth_required`. Sending `enabled: true` for a hook that is on asks nothing. (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_EnablingADisabledHookAsksForFreshProof)
7. A key cannot tie a hook made in a session to itself by editing it, and the hook keeps no key. (test: backend/internal/server/handler_webhook_key_pause_test.go#TestWebhookKeyPause_AKeyCannotTieASessionMadeWebhookToItself)
8. A key cannot lift a pause by editing the hook. It can still delete it. (test: backend/internal/server/handler_webhook_key_pause_test.go#TestWebhookKeyPause_AKeyCannotUnpauseAHookByEditingIt)
9. A hook tied to a key is paused when the key is deleted, expires, or its owner is deleted, disabled or soft-deleted. The pause is judged on every read and every attempt, so no job is needed. Enabling the owner again revives neither the key nor the hook. (test: backend/internal/server/handler_webhook_key_pause_test.go#TestWebhookKeyPause_FailsClosedWhateverEndsTheKey) (test: backend/internal/database/authstore/webhook_owner_disabled_test.go#TestWebhook_PausedWhenOwnerDisabled)
10. A session edit that does not change the address leaves a paused hook paused. (test: backend/internal/server/handler_webhook_key_pause_test.go#TestWebhookKeyPause_ASessionEditOtherThanTheAddressKeepsItPaused)
11. A paused hook fires again after an administrator re-approves it, and the link to the key is cleared. (test: backend/internal/server/handler_webhook_key_pause_test.go#TestWebhookKeyPause_ASessionReapprovesAndItFiresAgain)
12. A URL that resolves to a loopback address is refused at save and, if it gets past save, is never connected to. Such a delivery is recorded once as `blocked_address` and is not retried. (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_BlockedAddressIsNeverRetried)
13. A receiver's `302` is recorded as a failure with status 302 and is not followed. (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_RedirectIsRecordedWithItsRealCodeAndNotFollowed)
14. A `400`, `404` or `410` from a receiver is final: one attempt, then the row is deleted. A `500` or `502` is retried until the receiver recovers. A `429` is retried. (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_RetryDecisions)
15. A receiver that answers `500` every time gets eight attempts, and the row then fails. (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_GivesUpAfterEightAndKeepsNoURL)
16. A timeout is retried, and so is a dropped connection. (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_TimeoutsAreRetried) (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_ConnectionErrorsAreRetried)
17. A `Retry-After` longer than one hour is capped at one hour. (test: backend/internal/server/notify/webhook_queue_guards_test.go#TestRetryAfter_HugeValuesAreCappedNotWrapped)
18. A hook whose URL changes while a retry waits is not sent the retry. The row is dropped with `url_changed`, and no failure is recorded. (test: backend/internal/server/notify/webhook_queue_guards_test.go#TestQueue_URLChangedBetweenAttemptsDropsTheRetry) (test: backend/internal/server/notify/webhook_dropped_test.go#TestQueue_DroppedRetryMarksItsHistoryEntry)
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
32. A hook that is both disabled and paused answers `409 webhook_disabled` to a redelivery, because the code checks `Enabled` before `Paused`. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.Redeliver)

    > [!question] No test pins this.

33. A PATCH of an unknown hook answers `404` before the body is read, even when the body is invalid. (test: backend/internal/server/handler_admin_clienterrors_misc_test.go#TestAdminPluginsAndWebhooks_ClientErrors)
34. A key's list omits the full address and shows `url_masked` only. (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_KeyReadsMaskedURL)
35. A hook whose secret cannot be read never sends. A PATCH of it with no `secret` answers `409 webhook_secret_unreadable`, and one with a `secret` lifts the pause. (test: backend/internal/server/notify/webhook_atrest_test.go#TestWebhookDispatch_UnreadableSecretNeverSends) (test: backend/internal/server/handler_webhook_secret_unreadable_http_test.go#TestWebhookPatch_UnreadableSecretWithoutNewSecretIs409)
36. Re-approving a hook whose secret cannot be read clears its `api_key_id` and writes the audit entry, and leaves the hook paused, because the pause comes from the secret. The page still shows a Re-approve button for it. (src: backend/internal/database/authstore/authstore.go#Store.ReapproveWebhook) (src: backend/internal/database/authstore/authstore.go#Store.webhookFromRow)

    > [!question] No test pins this.

37. A stale session that saves a hook's whole form while another session has just re-pointed it (so the address it sends is now a change) is asked for proof and nothing is written. A stale session that saves only the events keeps the new address and the cleared key link. (test: backend/internal/server/handler_webhook_race_test.go#TestWebhookUpdate_IsBuiltOnTheLockedRow)
38. A change that carries both a reply and a copy being added (`ticket.cc_added`) reaches a `*` hook as `ticket.replied`, and neither the header nor the body names the copy; a change that only adds a copy reaches no hook. (test: backend/internal/server/notify/webhook_one_delivery_test.go#TestWebhook_NeverCarriesCCAdded)
39. A fan-out whose second hook's row cannot be inserted queues nothing, and the retry sends each hook once. (test: backend/internal/server/notify/webhook_queue_test.go#TestFanOut_AFailedInsertLeavesNoChildAndEachHookIsSentOnce)
40. A delivery that is dropped writes nothing for an entry that never existed, and marks a `retrying` entry `dropped` without raising its attempt count. (test: backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_MarkDroppedOnlyChangesARetryingEntry)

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
    H->>S: CreateWebhookAudited (hook, sealed secret and audit entry, one transaction)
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
    D->>O: Split: take the fan-out row and queue one row per enabled, unpaused, subscribed, admitted hook, in one transaction
    W->>D: Dispatch (per-hook row)
    D->>D: re-check hook, pause, subscription, URL hash, filter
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
| GET | `/admin/webhooks` | listWebhooks | Administrator session. An API key owned by an administrator with `webhooks:read` (sees `url_masked` only). (src: docs/api/openapi.yaml#listWebhooks) |
| GET | `/admin/webhooks/message-fields` | listWebhookMessageFields | Administrator session, or an API key owned by an administrator with `webhooks:read`. What a layout may hold and each chat format's defaults; the same answer for every caller. |
| POST | `/admin/webhooks` | createWebhook | Administrator session with a fresh proof. Keys refused (`session_required`). (src: docs/api/openapi.yaml#createWebhook) |
| PATCH | `/admin/webhooks/{id}` | updateWebhook | Administrator session. A change of address or turning a hook on needs a fresh proof. Keys refused. (src: docs/api/openapi.yaml#updateWebhook) |
| DELETE | `/admin/webhooks/{id}` | deleteWebhook | Administrator session, or an API key owned by an administrator with `webhooks:write`. (src: docs/api/openapi.yaml#deleteWebhook) |
| POST | `/admin/webhooks/{id}/reapprove` | reapproveWebhook | Administrator session with a fresh proof. Keys refused. Answers `204`. (src: docs/api/openapi.yaml#reapproveWebhook) |
| GET | `/admin/webhooks/{id}/deliveries` | listWebhookDeliveries | Administrator session, or an API key owned by an administrator with `webhooks:read`. (src: docs/api/openapi.yaml#listWebhookDeliveries) |
| POST | `/admin/webhooks/{id}/deliveries/{delivery}/redeliver` | redeliverWebhook | Administrator session, or an API key owned by an administrator with `webhooks:write` and `tickets:read`. (src: docs/api/openapi.yaml#redeliverWebhook) |

An OAuth client reaches none of these routes: its service user is never an administrator, so the administrator role check answers `403 forbidden` (rule 2). The route table that the tests hold the router to lists the routes above with exactly these scopes. (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)

Responses and their codes (from the handlers):

- Create answers `201` with the hook. Update answers `200` with the saved hook, re-read after the write. Delete and re-approve answer `204`. Redeliver answers `202`. The list of deliveries answers `200` with a JSON array, `[]` when there are none, newest first, and `404` for an unknown hook.
- Refusals that the handler writes: `400` for `invalid_url`, `secret_too_short`, `missing_events`, `invalid_event_name`, `invalid_payload_format`, `invalid_filter`, `invalid_filter_priority`, `unknown_filter_category`, `unknown_filter_group`, `unknown_filter_type`, `unknown_filter_item`, `contradictory_filter`, `empty_inverted_filter`, `invalid_message_layout` and `bad_request` (a malformed id). `403` for `session_required` and `reauth_required`. `404` for `not_found`. `409` for `webhook_secret_unreadable` and for the redelivery codes `webhook_disabled`, `webhook_paused`, `webhook_not_subscribed`, `webhook_filter_excludes` and `webhook_filter_unverifiable`. `500` for `internal_error` on a fault. `503` for `unavailable`.
- The shared decoder adds `413`, `415` and `400 unknown_field` (see [[error-codes]]).

Fields of a hook in a response: `id`, `url` (signed-in session only), `url_masked`, `events`, `enabled`, `created_at`, `payload_format`, `last_delivery` (null, or an object with `at`, `status` and `error`), `paused` (always present) and `paused_reason` (omitted when empty), `filter` and `message_layouts` (always present, `{}` when none). The `filter` object always has `category_ids`, `priorities` and `group_ids`, each an array (`[]` when empty), and `invert`; it has `type_ids` and `item_ids` only when they are non-empty. The secret and the key link are never returned. (src: backend/internal/database/authstore/authstore.go#WebhookConfig) (src: backend/internal/domain/notification/webhook_filter.go#WebhookFilter.MarshalJSON)

`url_masked` is `scheme://host[:port]`, followed by `/…` when the address has a path other than `/`, a query or a fragment. Userinfo is dropped. An address that does not parse into a scheme and a host gives `""`. (src: backend/internal/server/handler_admin_credentials.go#maskWebhookURL) (test: backend/internal/server/handler_webhook_mask_unit_test.go#TestMaskWebhookURL)

Fields of a delivery in the history: `id`, `event` (the kind name), `started_at`, `last_attempt_at`, `status`, `result`, `attempts`, `retrying`, and `drop_reason` when set. (src: backend/internal/database/authstore/authstore.go#WebhookDeliveryRecord)

### MCP tools

No MCP tool twins this feature: no file under `backend/internal/mcp` and no `mcp*.go` file in `backend/internal/server` mentions a webhook (a case-insensitive grep at `8e0829e9` finds none).

### UI

- `frontend/src/pages/admin/WebhooksPage.tsx`: Admin, Webhooks. Lists hooks with their last result, shows the paused badge with its reason and a Re-approve button for any paused hook, an Enable or Disable button, an Edit form, a Delete button and the delivery history with redeliver. For a Slack, Teams or Discord hook the form has a Message layout fieldset (`WebhookLayoutFields.tsx`): a row for each event the hook gets, Default until Customise copies the format's default from `GET /admin/webhooks/message-fields`, then a Subject switch and a checkbox with Move up and Move down for each offered line, and Reset to default; the list shows the count of custom layouts. Raw and Jira show one line saying layouts do not apply. The edit form sends the stored address, the format, the events, the filter when there is one to send, `message_layouts` (the whole map) when there is one to send or the edit has reset the last, and a `secret` only when one is typed (a blank box leaves the stored secret as it is; the page cannot clear a secret, the API can, rule 14). The Disable and Enable button sends only `enabled`. Its data calls are in `frontend/src/api/admin.ts`.

![Webhooks page: the new webhook form with URL, payload format, secret and event filters, above a list of three hooks and their last delivery](../../assets/screenshots/18-admin-webhooks.png)

*Screen: webhooks, signed in as Alex Rivera (admin), main seed. Shot 18-admin-webhooks.png, captured at 886631b18f9b.*

## Configuration

- `BASE_URL` (env, required). The staff ticket link that chat and ITSM messages carry is built from it. (src: backend/internal/config/config.go#Config) (src: backend/internal/server/notify/webhook.go#NewWebhookDispatcher)
- `SESSION_SECRET` (env). The key that seals the webhook signing secrets is derived from it (rule 56). See [[secrets-and-crypto]]. (src: backend/cmd/server/main.go#secretsKey)
- `sla_alerts_enabled` (settings key). When off, the SLA sweep raises no `sla.breached` or `sla.at_risk` events, and so no webhook receives them. (src: backend/internal/domain/admin/settings.go#KeySLAAlertsEnabled) (src: backend/cmd/server/sla_wiring.go#sweepSLA) See [[settings-keys]].
- The outbox worker's settings are set in code, not by a key: poll every 5 seconds, a batch of 4 rows, a claim lease of 10 minutes, a send timeout of 1 minute, 8 attempts, the backoff of rule 39, and failed rows kept 30 days. (src: backend/internal/server/notify/outbox.go#NewWorker)

## Events and audit

Events raised by this feature: none. It sends the ticket events of [[events-and-outbox]] to hooks.

Audit entries (entity `webhook`, written in the same transaction as the change; see rule 23):

| Action | Written by | Actor |
|---|---|---|
| `webhook_created` | create | the signed-in administrator |
| `webhook_updated` | update, only when something an entry can say changed | the signed-in administrator (keys cannot update a hook) |
| `webhook_deleted` | delete | the signed-in administrator, or the owner of the API key that deleted it |
| `webhook_reapproved` | re-approve | the signed-in administrator |

(src: backend/internal/server/credentials_audit.go#webhookCreatedEntry) (src: backend/internal/server/credentials_audit.go#webhookUpdatedEntry) (src: backend/internal/server/credentials_audit.go#webhookDeletedEntry) (src: backend/internal/server/credentials_audit.go#webhookReapprovedEntry)

The entry's state holds `url_host` (the host without port), `events` (the names joined with commas into one string), `enabled`, `payload_format`, `filter` (one string, `""` when there is no filter and it is not inverted), `message_layouts` (one string of event and field names, `ticket.created=subject|priority,holder;...`, present only while the hook has layouts and `""` on the side that has none when the other does) and `signed`. The re-approval entry adds `key_linked`: true when a key was tied to the hook before, false after. It is written whether or not the hook was made with a key. (src: backend/internal/server/credentials_audit.go#webhookState) (src: backend/internal/server/credentials_audit.go#webhookReapprovedEntry)

Redelivery and delivery attempts write no audit entry. Delivery history is in `webhook_deliveries`.

## Security notes

- **The address is a credential for chat services.** For Slack, Teams and Discord the URL carries the token. Keys read `url_masked` only, the audit records the host only, and the history keeps no URL. The address is not sealed at rest ([[accepted-risks]] AR-38). (src: backend/internal/server/handler_admin_credentials.go#maskWebhookURL) (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)")
- **Outbound requests are checked at save and at connection.** See rules 51 to 54 and [[adr-0027-outbound-address-checks]]. The checked address list is closed and cannot be complete. Accepted as [[accepted-risks]] AR-05. The error class in the history tells an administrator whether a host and port answered. Accepted as AR-06.
- **Keys cannot create or change a channel.** A key can list, read history, delete and redeliver only. The refusal is by credential type: it applies whatever scopes the key holds. See [[adr-0010-fresh-proof-for-credentials]] and [[adr-0009-credentials-follow-owner]].
- **A key's pause.** A hook a key made is paused when the key stops working, and a key cannot undo it. See rule 8 and edge cases 7 to 11. A hook made by a key before 1.3.0 can still carry a non-NULL `api_key_id`: no non-test code writes one now (create leaves the field unset, a re-point sets it to NULL, and the re-approval SQL sets NULL), and no migration clears the old values, so such a hook stays paused whenever its key is gone. DESIGN says hooks a key made before 1.3.0 keep their link and the pause rule. See [[data-notifications#webhook_configs]].
- **Signatures.** The V2 signature covers the delivery id and the time, so a captured body cannot be replayed under another id. The code does not check the timestamp on receipt; a receiver must. The body-only headers are kept for existing receivers and are deprecated (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)").
- **Secret storage.** The signing secret is stored sealed (AES-256-GCM, bound to its hook's row) under a key derived from `SESSION_SECRET`; it is opened only to sign. A copy of the database alone does not give it; a copy together with `SESSION_SECRET` does. A secret that cannot be opened pauses the hook and is never replaced by an unsigned or wrongly signed send (rules 56 to 59). See [[adr-0031-secrets-sealed-under-session-secret]] and [[secrets-and-crypto]]. (spec: DESIGN.md, section "Secrets at rest (1.3.0)")
- **Payload content.** Raw bodies carry ids only, and an internal note never has its text sent (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)"). Copy recipients' mail never reaches a webhook ([[copy-recipients]]). See [[webhook-payloads]].

## Tests that pin it

- `backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_KeyCannotCreateOrEdit`: keys are refused create and every PATCH, and nothing changes; an OAuth client is refused by the role check.
- `backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_CreateAsksForFreshProof`: a stale session cannot create; a fresh one can.
- `backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_URLChangeAsksForFreshProof`: which PATCHes need proof.
- `backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_SecretMinimum`: the 16-character floor, counted in characters, and clearing.
- `backend/internal/server/handler_admin_webhook_layout_test.go#TestMessageFieldsCatalogue_ShapeAndCapability`: the catalogue's shape, its capability and its callers.
- `backend/internal/server/handler_admin_webhook_layout_test.go#TestAdminWebhook_MessageLayoutChangeAudited`: the layout text in the audit entry.
- `backend/internal/server/notify/layout_custom_test.go#TestRender_HostileValuesStayInert`: no value adds a line, a block, a mention or a link, in any layout.
- `backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed`: the scopes and step-up mark of every webhook route.
- `backend/internal/server/handler_webhook_machine_direct_test.go#TestWebhookHandlers_RefuseAMachineWithoutTheRouter`: the handlers refuse a machine credential themselves.
- `backend/internal/server/handler_webhook_key_pause_test.go#TestWebhookKeyPause_FailsClosedWhateverEndsTheKey`: revoked, expired, deleted and disabled owners all pause a hook.
- `backend/internal/server/handler_webhook_key_pause_test.go#TestWebhookKeyPause_TheLinkHasNoForeignKey`: the link is not a foreign key.
- `backend/internal/server/handler_webhook_race_test.go#TestWebhookUpdate_IsBuiltOnTheLockedRow`: the edit is decided on the locked row.
- `backend/internal/server/handler_webhook_secret_unreadable_http_test.go#TestWebhookPatch_UnreadableSecretWithoutNewSecretIs409`: the unreadable-secret refusal and its lift, through HTTP.
- `backend/internal/server/handler_admin_webhook_filter_test.go#TestWebhookFilter_RefusalOrder`: the order of filter refusals.
- `backend/internal/server/handler_admin_webhook_history_test.go#TestWebhookRedeliver_Refusals`: 404, 409 and 400 codes for redelivery, and nothing queued.
- `backend/internal/server/notify/webhook_queue_test.go#TestQueue_RetryDecisions`: which answers are retried.
- `backend/internal/server/notify/webhook_queue_test.go#TestQueue_GivesUpAfterEightAndKeepsNoURL`: eight attempts, and no URL in the failure reason.
- `backend/internal/server/notify/webhook_queue_test.go#TestFanOut_AFailedInsertLeavesNoChildAndEachHookIsSentOnce`: a failed fan-out queues nothing.
- `backend/internal/server/notify/webhook_fanout_pg_test.go#TestFanOut_ARerunOfATakenParentQueuesNothing`: a committed fan-out is not run again (needs the test database).
- `backend/internal/server/notify/webhook_dropped_test.go#TestQueue_DroppedRetryMarksItsHistoryEntry`: each way a retry is dropped, and its reason.
- `backend/internal/server/notify/outbox_test.go#TestDefaultBackoff`: the delay schedule.
- `backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_ReceiverRecomputesOverTimestampDeliveryAndBody`: the V2 signature input.
- `backend/internal/server/notify/webhook_atrest_test.go#TestWebhookDispatch_UnreadableSecretNeverSends`: a hook whose secret cannot be read sends nothing.
- `backend/internal/server/notify/webhook_rebuild_test.go#TestQueue_FinalFailureScrubsTheStoredRow`: the final failure keeps ids only.
- `backend/internal/server/notify/webhook_one_delivery_test.go#TestWebhook_NeverCarriesCCAdded`: the copy kind is never sent to a hook.
- `backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_KeepsTheNewest25PerHook`: the 25-row cap.
- `backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_MarkDroppedOnlyChangesARetryingEntry`: a drop marks only a retrying entry.
- `backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_EveryResolvedAddressIsChecked`: every resolved address is vetted.
- `backend/internal/safehttp/safehttp_ranges_test.go#TestClient_DoesNotFollowRedirects`: redirects are not followed.
- `backend/internal/safehttp/safehttp_ranges_test.go#TestClient_IgnoresProxyEnvironment`: no proxy.
- `backend/internal/database/authstore/webhook_owner_disabled_test.go#TestWebhook_PausedWhenOwnerDisabled`: a disabled owner pauses the hook, and enabling the owner does not revive it.

No test pins the 10-second timeout value, and none pins the worker's settings in rule 39 and Configuration other than the backoff.

## Rebuild checklist

- [ ] C1 tables listed and linked: `webhook_configs`, `webhook_deliveries`, `notification_outbox` (`webhook` channel), `audit_log`.
- [ ] C2 every route listed with operationId and capability cell (see REST).
- [ ] C3 no MCP twin (stated).
- [ ] C4 `BASE_URL`, `SESSION_SECRET` and `sla_alerts_enabled` linked.
- [ ] C5 rules 1 to 68 and edge cases 1 to 40 numbered and cited.
- [ ] C6 audit actions listed; no webhook events of its own.
- [ ] C7 UI page named.
- [ ] C8 pinning tests named.
- [ ] C9 ADRs linked: [[adr-0009-credentials-follow-owner]], [[adr-0010-fresh-proof-for-credentials]], [[adr-0024-one-event-transactional-outbox]], [[adr-0025-consumer-is-a-channel-row]], [[adr-0027-outbound-address-checks]], [[adr-0031-secrets-sealed-under-session-secret]].
- [ ] C10 open questions flagged below.
- [ ] C11 every fact stated here.
- [ ] Feature-specific: the signature scheme (rule 35), the retry schedule (rule 39), the history cap (rule 44), the address ranges (rule 52), the pause rule (rule 8, rule 57 and edge cases 7 to 11), the sealed secret (rules 56 to 59) and the PATCH order (rule 60) reproduce the behaviour of the code.
- [ ] Feature-specific: a rebuilder can run the tests named above and see them pass with the same codes and orders.

## Open questions

> [!question] DESIGN gives two answers for a queued retry dropped because its hook is paused. The paragraph on paused hooks under "Credential Scopes" (spec: DESIGN.md, section "Credential Scopes") ends: "Nothing is written to the delivery history for a skipped delivery, as for a disabled hook; #518's dropped-delivery record was not merged when this was built, so this does not use it." A later passage under "Notifications (v1)" (spec: DESIGN.md, section "Notifications (v1)") says: "A retry dropped for any of these reasons (hook disabled, no longer subscribed, URL changed, ticket filter no longer admits the ticket, hook paused because its API key, or that key's owner, is no longer active, body cannot be built) turns its History entry from "retrying" into **dropped**, with the reason (`result: dropped`, `drop_reason`: `disabled`, `unsubscribed`, `url_changed`, `filter`, `paused`, `unbuildable`; migration `000051`, #499)." The code does the second: `deliverQueued` calls `markDropped` with `DropPaused` when `d.paused` is true (rule 31). This note records the code and decides nothing.

> [!question] DESIGN says of redelivery: "Redeliver is refused with `409 webhook_disabled` for a disabled hook, `409 webhook_paused` for a paused one (its API key is no longer active; it needs re-approving, and enabling does not help), `409 webhook_not_subscribed` when the hook no longer lists that event (for `ticket.followed` and `ticket.unfollowed`, when it no longer lists it **by name**: `*` does not cover them), and `409 webhook_filter_excludes` when the hook's ticket filter, as it is now, does not admit the ticket, and `409 webhook_filter_unverifiable` when the hook has a filter and the ticket no longer exists, so the filter cannot be checked (see the filter, below)." and the code comment on `ErrWebhookPaused` says: "ErrWebhookPaused: the hook's API key is no longer active, so it sends nothing until an administrator re-approves it. Enabling does not help, which is why it is not reported as disabled. It still matches ErrWebhookDisabled under errors.Is, for callers written before the two were told apart." The handler answers `webhook_paused` with the message "this webhook is paused because its API key is no longer active; re-approve it to redeliver" for every paused hook, and since 1.3.0 a hook is also paused when its signing secret cannot be read (`Store.webhookFromRow` sets `Paused` for it), a pause that re-approving does not lift (rule 57). The code does what the handler says for both causes. This note records the code and decides nothing.
