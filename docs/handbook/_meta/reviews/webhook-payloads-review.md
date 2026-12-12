---
title: "Review: webhook-payloads"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: webhook-payloads

Accuracy review of [[webhook-payloads]] at the pinned commit. Every payload field the note names, in the raw format and in the four rendered formats, was checked against the code, and all 25 rules and 6 edge cases were traced.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. Every header, the signature algorithm, the 17 names, the order, every raw payload key and every field of the Slack, Teams, Discord and JIRA bodies equal the code. Two statements are imprecise, one open question is already answered by DESIGN.md, and the Teams body is described too loosely for a byte-equal rebuild.

Counts: 40 claims checked (25 rules, 6 edge cases, 1 diagram, 4 concepts, 2 open questions, 2 security notes). 0 wrong, 2 imprecise, 0 unverifiable.

## Method

Read in full: `notify/webhook_body.go`, `notify/format.go`, the four `format_*.go` files, the request and subscription parts of `notify/webhook.go` (`post`, the header constants, `hmacSHA256`, `subscribedKinds`, `forHook`, `Dispatch`, `deliverQueued`), `notification/channels.go`, `notification/changes.go` and the `Event` struct. The golden test for the raw bytes was read. Package `notify` tests cited were read by name and, where a claim hung on one, by body; none was run.

## Payload fields, field by field

| Format | Fields in the note | Fields in the code | Result |
|---|---|---|---|
| raw | `Type`, `TicketID`, `ActorID`, `Payload`, `OccurredAt`, in that order | the five untagged fields of `notification.Event`, in that order; every other field is tagged `json:"-"` | TRUE |
| raw `Payload` | `new_status_id`; `target_id`; `target_id`, `link_type`; `reply_id`; `attachment_id`; `user_id`; `targets`, `policy_id`, `record_id`; plus `at_risk_targets` | `rawKeysFor`, case by case; `at_risk_targets` is set in `sla/sweep.go` only when the pass named one | TRUE |
| slack | `text`, `unfurl_links`, `unfurl_media` | the anonymous struct in `renderSlack` | TRUE |
| teams | `message`, one Adaptive Card, version 1.4, full width, text blocks, one `Action.OpenUrl` | `type`, `attachments[0].contentType`, `contentUrl` (null), `content.$schema`, `content.type`, `content.version`, `content.msteams.width`, `content.body[]` (`type`, `size`, `weight`, `wrap`, `text`, `isSubtle`, `spacing`), `content.actions[0]` (`type`, `title`, `url`) | TRUE, but loosely stated (gap 1) |
| discord | `content`, `allowed_mentions.parse` (empty), `flags` 4 | `discordPayload`; `discordSuppressEmbeds = 4` | TRUE |
| jira | `event`, `ticket_id`, `tracking_number`, `subject`, `url`, `occurred_at`, `internal`, `body`, `status`, `priority`, `linked_ticket_id`, `link_type`, `also` | `jiraBody`, the same thirteen keys; the last seven `omitempty` | TRUE |

## Recounts

| Number in the note | Recount | Result |
|---|---|---|
| 17 subscribable names, in the order listed | 17 entries of `WebhookEvents`, the same order | TRUE |
| Delivery order of 17 kinds | `KindOrder`, the same 17 in the same order | TRUE |
| 2 opt-in names | `OptInWebhookEvents`: `ticket.followed`, `ticket.unfollowed` | TRUE |
| Four signature-related headers on a signed hook | `X-GHD-Timestamp`, `X-GHD-Signature-V2`, `X-GHD-Signature`, `X-OHD-Signature` | TRUE |
| Reply text cut to 1,000 runes | `truncateRunes(b, 1000)` | TRUE |
| Placement names cut to 100 characters | `placementNameLimit = 100` (runes), then "…" is added | TRUE |
| Discord limit 1,900 UTF-16 code units | `discordContentLimit = 1900`; the text is cut to `1900 - 1 - len(url)` | TRUE |
| Adaptive Card version 1.4 | `teamsAdaptiveCardVersion = "1.4"` | TRUE |

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `POST`, `Content-Type: application/json`, `X-GHD-Delivery` (same on every retry), `X-GHD-Event` | Rule 1 | TRUE | `WebhookDispatcher.post`; `deliverQueued` uses the outbox row id as the delivery id | none |
| 2 | `X-GHD-Timestamp` in Unix seconds; V2 is `sha256=` and the lower-case hex HMAC-SHA256, keyed with the secret's bytes, of timestamp, `.`, delivery id, `.`, body; a retry signs again | Rule 2 | TRUE | `post`: `hmacSHA256(hook.Secret, []byte(ts+"."+deliveryID.String()+"."+string(payload)))`; `hex.EncodeToString` | none |
| 3 | `X-GHD-Signature` and `X-OHD-Signature`: HMAC of the body alone, deprecated | Rule 3 | TRUE | both set to `"sha256="+sig` | none |
| 4 | No secret: none of the four headers | Rule 4 | TRUE | all four are inside `if hook.Secret != ""` | none |
| 5 | 17 names or `*`; compared exactly | Rule 5 | TRUE | `IsWebhookEvent` | none |
| 6 | `*` and an empty list exclude the opt-in names; non-webhook types never sent | Rule 6 | TRUE | `subscribedKinds`; the guard at the top of `Dispatch`; `IsWebhookEvent` refuses such a name when a hook is saved | none |
| 7 | One delivery per hook, under the first subscribed kind in `KindOrder` | Rule 7 | TRUE | `sortKinds`, `forHook` (`kinds[0]`) | none |
| 8 | The name told is worked out again at every attempt | Rule 8 | TRUE | `deliverQueued` loads the hook and calls `forHook` | none |
| 9 | Exactly five keys in that order; "because the event type has no JSON tags" | Rule 9 | IMPRECISE | the five keys and their order are right. The reason is not: `Event` has more than twenty other fields, each tagged `json:"-"`. Only the five wire fields are untagged | fix 1 |
| 10 | The payload allow-list per name; every other name sends `null` | Rule 10 | TRUE | `rawKeysFor`; `keepOnly` leaves `Payload` nil when no key is kept | none |
| 11 | An opt-in kind the hook named adds its keys | Rule 11 | TRUE | `rawBody` appends `rawKeysFor(k)` for `optInKinds(ev)` | none |
| 12 | A raw body never holds an address, subject, tracking number, status name or text | Rule 12 | TRUE | `keepOnly` copies only `Type`, `TicketID`, `ActorID`, `OccurredAt` and the kept keys | none |
| 13 | A routed assignment names no actor under `ticket.assigned` | Rule 13 | TRUE | `forHook`: `ev.ActorID = nil` | none |
| 14 | Four rendered formats; an unknown format is skipped and logged, and marked dropped when queued | Rule 14 | TRUE | `bodyFor`; `deliverQueued` marks `DropUnbuildable` | none |
| 15 | Reference, link and one-line subject | Rule 15 | TRUE | `ref`, `summarize` (trailing `/` of `BASE_URL` trimmed), `sanitizeSubject` | none |
| 16 | Reply text only for a hook subscribed to `ticket.replied`, only public, 1,000 runes | Rule 16 | TRUE | `summarize`: `!internal && slices.Contains(ev.AllKinds(), EventTicketReplied)`; `forHook` has cut the kinds to the hook's | none |
| 17 | Status name only for the four status kinds | Rule 17 | TRUE | `statusFor` | none |
| 18 | The headlines | Rule 18 | TRUE | `headline`, `headlineFor`. One case is not listed: a `ticket.replied` event whose payload says `internal` shows "Internal note added" | fix 3 |
| 19 | The "Also: " line in words | Rule 19 | TRUE | `alsoLine`, `kindPhrases` (the two SLA kinds have no phrase and are left out) | none |
| 20 | Placement lines on `ticket.created`, Slack and Teams only | Rule 20 | TRUE | `placementLines`, `holderLine`, `showsPlacement` | none |
| 21 | Slack body and escaping | Rule 21 | TRUE | `renderSlack`, `slackEscape` | none |
| 22 | Teams body | Rule 22 | TRUE | `renderTeams` | none |
| 23 | Discord body and the limit | Rule 23 | TRUE | `renderDiscord` | none |
| 24 | Teams and Discord escape the listed characters "in every piece of text they show" | Rule 24 | IMPRECISE | the character list is right, and headline, subject, placement lines, the Also line and the reply are all escaped. The reference (`s.Ref`) and the link are not escaped. Both are made by the server (a tracking number or a UUID, and `BASE_URL` plus the id), so nothing a reporter wrote goes out unescaped | fix 2 |
| 25 | JIRA body | Rule 25 | TRUE | `jiraBody`, `renderJIRA`; `occurred_at` is `UTC().Format(time.RFC3339)` | none |
| 26 | Edge cases 1 to 6 | Edge cases | TRUE | each follows from claims 7, 6, 10 and 16, 15, 2 and the filter running before the body is built (`deliverQueued`) | none |
| 27 | Concepts: kind, name told, opt-in kind, summary | Concepts | TRUE | `EventType`, `subscribedKind`, `OptInWebhookEvents`, `summary` | none |
| 28 | Security: the body-only signatures can be replayed; verify V2 and refuse a stale timestamp | Security notes | TRUE | the comments on the header constants; DESIGN.md "Webhooks (C-08, DE-7, C-15)" says the same and gives five minutes | none |
| 29 | Open question 1: capitalised keys, pinned by a golden test | Open questions | TRUE | `TestBodyFor_RawIsByteIdenticalRegression` | none |
| 30 | Open question 2: "DESIGN.md was not checked for a statement either way" | Open questions | TRUE as written, but answerable | DESIGN.md "5. How each consumer matches" says "Placement (`ticket.created`, Slack and Teams only)" and "Discord and Jira are not changed" | fix 4 |

Rules 1 to 25 are claims 1 to 25; the six edge cases are claim 26.

## Diagram check

The sequence is in code order for a queued delivery: `forHook`, the filter, the placement names (`withPlacement`), `rawBody`, `bodyFor`, `post`. Two steps of `deliverQueued` are not drawn: the hook is dropped when it is disabled or paused, and when its URL changed since the row was queued (`TargetURLHash`). Both are about whether a delivery happens, which the webhooks chapter owns. No error.

## Gaps (what a rebuilder would have to guess)

1. **Teams.** Rule 22 gives the card in words. A rebuilder cannot write the same bytes from it: the member names (`type`, `attachments`, `contentType`, `contentUrl` as `null`, `content.$schema` `http://adaptivecards.io/schemas/adaptive-card.json`, `content.type` `AdaptiveCard`, `content.msteams.width` `Full`), and the text block attributes (the first block `size` `Medium` and `weight` `Bolder`; placement blocks `isSubtle` true and `spacing` `Small`; every block `wrap` true) are not stated.
2. **Raw `OccurredAt`.** "RFC 3339 time" is right; Go writes it with fractional seconds when there are any (RFC 3339 Nano). A receiver that parses strictly should know.
3. **Slack and Discord reply lines.** Each line of a multi-line reply is prefixed with `> `. The note says "the reply quoted with `> `", which is enough once a reader knows it is per line.
4. **Rule 20.** A name over 100 characters is cut and "…" is added; whitespace inside a name is collapsed to single spaces. The holder line is absent when the event carries no ticket state.
5. **JIRA `priority`.** It is sent on `ticket.created` only when the event's payload holds a `Priority` string.

## Disagreements between DESIGN.md and the code that this review confirms

None. The signature scheme, the delivery headers, the opt-in names and the placement lines in DESIGN.md equal the code.

## Required fixes

1. Rule 9, old: `The keys are Go field names, capitalised, because the event type has no JSON tags.` -> new: `The keys are Go field names, capitalised, because these five fields of the event type have no JSON tag; every other field of the type is tagged `json:"-"` and is never sent.`
2. Rule 24, old: `in every piece of text they show.` -> new: `in the headline, the subject, the placement lines, the Also line and the reply. The reference and the link are written by the server and are not escaped.`
3. Rule 18: after `"New reply"` add `(or "Internal note added" when a `ticket.replied` event is marked internal)`.
4. Open question 2: replace it with a sentence in rule 20: `DESIGN.md says the same: placement is for Slack and Teams only, and Discord and Jira are not changed. (spec: DESIGN.md, section "5. How each consumer matches")`.
5. Rule 22: state the member names and block attributes listed in gap 1.

## What could not be checked

- No test was run. Claims that rest on behaviour over several attempts (each retry signs with a new timestamp and the hook's current secret; a retry recomputes the name) were traced through `deliverQueued` and `post`, which load the hook and take the time on each attempt.
- Whether the outbox passes the same row id on every retry (`RowID(ctx)`) belongs to the outbox note and was not traced beyond `deliverQueued`.
