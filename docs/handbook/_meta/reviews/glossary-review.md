---
title: Review of glossary
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of glossary

Accuracy review of [[glossary]] at the pinned commit. Reviewer: Fable. The glossary is in the
overview area, so the ordinary threshold applies (fail above 10% wrong or imprecise).

## Summary verdict

**PASS WITH FIXES.**

The glossary has 58 terms (counted). I checked 62 specific claims across 49 of them against the
code. 1 is wrong and 5 are imprecise, which is 9.7% and just under the threshold. For the other
entries I relied on the checker for the existence of the cited symbols and did not trace the
sentence itself; they are listed at the end.

The one wrong claim is in a "difference between code and docs" note, which is the kind of claim
this glossary exists to get right.

Counts: 62 claims checked, 1 wrong, 5 imprecise, 9 entries not traced.

## Method

For each entry I opened the cited declaration and compared the numbers, names and lists in the
definition with it. For the **Note** lines (code against DESIGN.md) I searched both sides.

## Claims table

| # | Term | Claim | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Reputation | "`known_good` ... The string appears only in test fixtures for a feed" | WRONG | `backend/internal/reputation/polyswarm.go` line 93 has the struct tag `json:"known_good"`, and lines 200 and 238 discuss it. It is a field of the PolySwarm response that production code parses. The first half is true: the `State` type has no such value | "The string is a field of the PolySwarm response, which `polyswarm.go` reads to reach the state `known`. It is not a state." |
| 2 | Reputation | six states: `unseen`, `unscanned`, `clean`, `detected`, `unavailable`, `known`; only a completed lookup returns `clean` | TRUE | `reputation.go#State` and its comments | none |
| 3 | Security epoch | "A request whose session has an older epoch is refused with `401 session_ended`" | IMPRECISE | `GetSession` in `backend/queries/sessions.sql` loads a row only when `s.account_epoch = u.session_epoch`, so a session with an older epoch does not load and the request is simply not signed in. `session_ended` is what `handleError` answers for `errSessionEnded` and `ErrSessionStale`: a write that was in flight when the session ended | "A session with an older epoch no longer loads. A write that was in flight when the epoch rose is answered `401 session_ended`." |
| 4 | Security epoch, Session epoch | field `User.SessionEpoch`, column `users.session_epoch`, session column `account_epoch`, `epochFrom` | TRUE | `user.go`, `sessions.sql`, `sessionstore.go#epochFrom` | none |
| 5 | Breach | "The system marks the target `Due`" | IMPRECISE | `Due` is a field of `sla.Crossing` and means "the clock has reached this threshold". `crossingsOf` sets it for the at-risk threshold as well as the breach threshold | "`crossingsOf` reports a `Crossing` with `Due` set for the breach threshold" |
| 6 | Follow-up | cites `Service.CreateRequesterFollowUp` | IMPRECISE | the function is marked Deprecated since #711; callers should use `CreateRequesterFollowUpKeeping`. The entry also omits the limit of one requester follow-up per closed ticket | cite the current function; add the limit |
| 7 | Status model | "A Closed ticket is terminal and read-only" | IMPRECISE | true by default. The setting `closed_reopen_policy` (`off`, `admin`, `staff_admin`) lets an operator allow a forced reopen (`ticket.CanForceReopen`) | add "unless `closed_reopen_policy` allows a forced reopen" |
| 8 | Migration | cites `000075_audit_provenance.up.sql:14` for "adds the provenance columns" | IMPRECISE (citation) | line 14 is `ADD CONSTRAINT audit_log_via_check`, not a column | cite the `ADD COLUMN` line |
| 9 | API key | hash only; ceiling by role; at most 25 keys | TRUE | `MaxKeysPerAccount = 25`; `HashToken`; `KeyCeiling` | none |
| 10 | At-risk | 80% line; fresh within 15 minutes | TRUE | `status.go#atRisk`; `AlertFreshness = 15 * time.Minute`; `Fresh: elapsed*5-target*4 <= 5*AlertFreshness` | cite `crossing.go#AlertFreshness`, which the entry names but does not cite |
| 11 | Attachment | download-only; blob; `Content-Disposition: attachment`; `Sec-Fetch-Dest` refusal | TRUE | `.claude/CLAUDE.md`, "Recorded architecture decisions" | none |
| 12 | Audit entry | "The audit view is for administrators only" | TRUE for the admin-wide view | `capability/table.go`: `AdminAudit` is refused to every persona but admin. Staff do see entries in a ticket's Activity feed | add the second sentence |
| 13 | BASE_URL | required by the config package | TRUE | `config.go`: `envconfig:"BASE_URL" required:"true"` | none |
| 14 | Cell | seven values; `Refused` is the zero value | TRUE | `capability.go#Cell` | none |
| 15 | Capability table | `buildTable`, `Rows`, `Rule` | TRUE | all three declared | none |
| 16 | Connection token | `ghd_at_`, `ghd_rt_` | TRUE | `rules.go#AccessPrefix`, `RefreshPrefix` | none |
| 17 | Custom field | scope types category, type, item; values copied to a follow-up | TRUE | `customfield.go#ScopeType`; `service.go#FollowUpValueCopier` | none |
| 18 | DenyMachineCredentials | refuses an API key, an OAuth client or a connection token | TRUE | refuses when `Actor.Machine`; `auth.go` sets it for keys and OAuth clients and `connection.go` for connection tokens | none |
| 19 | Event | one event per ticket per committed transaction | TRUE | `notification/changes.go`: "One change, one event (#506)" | none |
| 20 | Follower | staff or administrator only | TRUE | `followers.go#ErrFollowerNotEligible` | none |
| 21 | Fresh proof | 15 minutes; `RecentAuthOrRefuse` | TRUE | `RecentAuthWindow = 15 * time.Minute`; the refusal is `403 reauth_required` | state the code |
| 22 | Golden file | the test and the two files | TRUE | `parity_leakguard_test.go#TestParityMatrix_GoldenAgreesWithCapabilityTable`; `rest.golden` exists | none |
| 23 | Guest | token opens one ticket; 30 days | TRUE | `GuestTokenTTL = 30 * 24 * time.Hour`; `Viewer.GuestTicketID` | none |
| 24 | Linked ticket | four types; `parent_child` source is the parent; may point at a Closed ticket | TRUE | `ticket.go#LinkType`; `service.go` comment "Staff may link a Closed ticket" | none |
| 25 | Machine credential | viewer field `Machine` | TRUE | `viewer.go#Viewer.Machine` | none |
| 26 | MCP | `Doors` interface | TRUE | `mcp/server.go#Doors` | none |
| 27 | MCP connection | `Client`, `Request`, `Grant`; note that the code says `Grant` | TRUE | `connection/store.go` | none |
| 28 | MFA | `RequireMFA` refuses without a passed TOTP challenge or with a password change owed | TRUE | comment on `RequireMFA` (#497) | none |
| 29 | OAuth client | access token lasts one hour | TRUE | `accessTokenTTL = time.Hour` | none |
| 30 | OIDC | nonce check | TRUE | `oidc.go#ErrNonceMismatch` | none |
| 31 | Outbox | table `notification_outbox`, cited line 14 | TRUE | line 14 is `CREATE TABLE notification_outbox (` | none |
| 32 | Parity matrix | `Twins`, `Twin` | TRUE | `twins.go`; the comment says eleven tools | none |
| 33 | Passkey | needs `BASE_URL` to be a domain name or localhost | TRUE | `cmd/server/passkeys.go` warning text | none |
| 34 | Persona | six values; `CC` is a party, not a kind of viewer | TRUE | `capability.go#Persona` and its comment | none |
| 35 | Provenance | six doors; three credential kinds; no provenance is stored as NULL | TRUE | `viewer.go#Via`; `provenance.go#CredentialKinds` and its comment | none |
| 36 | Requester | kind also covers an unrecognised role and a session not fully signed in | TRUE | `viewer.go#KindOfRole` | none |
| 37 | Restricted session | marked unverified; not in DESIGN.md or the code | TRUE | no match for "restricted session" or "cleanup-only" in either | none |
| 38 | Role | three roles | TRUE | `user.go#Role.Valid` | none |
| 39 | SAML | "The server fetches the identity provider's metadata" | TRUE, incomplete | `saml.go#fetchIdPMetadata`. Metadata may also be pasted as XML (`saml_metadata_xml`), in which case nothing is fetched | add |
| 40 | Scanner | a scan that did not happen is `Unavailable` | TRUE | `antivirus.go#Verdict` | none |
| 41 | Scope | six list scopes; note on `viewer.Scope.Scopes` and `ticket.StaffScope` | TRUE | `ticket/scope.go`; `viewer.go` line 86; `ticket/visibility.go`: `StaffScope = viewer.Scope` | see gap 1 |
| 42 | Service user | cannot sign in, hold a password or second factor, or be an administrator | TRUE | `user.go#ErrServiceAccount` | none |
| 43 | Setting | policy per key; `StepUpKeys` need fresh proof | TRUE | `settings.go` | none |
| 44 | sqlc | `sqlc.yaml:4`; generated package `internal/dbgen` | TRUE | line 4 is `queries: "queries/"` | none |
| 45 | SSRF guard | loopback, private, link-local, unspecified; the note about SAML and OIDC URLs | TRUE | `safehttp.go#checkIP` (it also refuses further internal ranges); DESIGN.md: "deliberately *not* address-checked" | none |
| 46 | Staff | `IsStaff` passes for staff and administrators | TRUE | `viewer.go#Viewer.IsStaff` | none |
| 47 | Status | `system` or `custom` | TRUE | `ticket.go#StatusKind` | none |
| 48 | TOTP | failed attempts counted, account locked | TRUE | `userstore.go#Store.RecordMFAFailure` | none |
| 49 | Trusted proxies | `TRUSTED_PROXIES`; only `X-Forwarded-For` from a listed address | TRUE | `config.go`; `ratelimit.go#ClientAddress` | none |
| 50 | Viewer | five kinds; the zero value is Anonymous | TRUE | `viewer.go#Kind` | see gap 1 |
| 51 | Webhook | `WebhookFilter`, `WebhookEvents` | TRUE | both declared | none |

## Claims of difference between code and docs

| Entry | Claim | Verdict |
|---|---|---|
| Follow-up and Follower | two features that share the word "follow" | TRUE |
| Group scope, Scope | "scope" has three meanings | TRUE. A fourth use exists: see gap 1 |
| MCP connection | DESIGN.md says "connection"; the code record is `Grant` | TRUE |
| Reputation | `known_good` only in test fixtures | WRONG (claim 1) |
| Requester | DESIGN.md says "account holder (User role)" and "requester"; code role is `user` | TRUE |
| Security epoch and Session epoch | same number, two names | TRUE |
| SSRF guard | SAML and OIDC URLs are not address-checked | TRUE |

## Gap list

1. **Viewer and Scope.** `viewer.Viewer` has a field `Scopes []string` beside `Scope`. It holds the
   credential scopes of the caller. The Scope entry explains `viewer.Scope.Scopes` (group scopes)
   and does not mention `viewer.Viewer.Scopes` (credential scopes). These two names are the easiest
   pair in the code to confuse, and the glossary is where a reader would look.
2. **Viewer** omits `GuestTicketID`, `Levels` and `CredentialID`.
3. **MFA and TOTP** cite the DESIGN.md section "Passkeys (WebAuthn)". DESIGN.md has no heading for
   MFA or TOTP, and that section mentions TOTP most often, so the citation is the best one
   available. A reader will not expect it; one line saying so would help.
4. **No entry** for terms other notes lean on: "step-up" (only inside Fresh proof), "door"
   (only inside Provenance), "write-only secret", "choice setting", "queue".

## Diagram check

The glossary has no diagram.

## Open questions in the note

The only one is the unverified "Restricted session" entry. It is real: neither DESIGN.md nor the
code defines the term at this commit.

## Required fixes

1. Reputation, Note. Old text: `The string appears only in test fixtures for a feed.`
   New text: `The string is a field of the PolySwarm response that reputation/polyswarm.go reads on the way to the state known. It is not a state.`
2. Security epoch. Old text: `A request whose session has an older epoch is refused with 401 session_ended.`
   New text: `A session with an older epoch no longer loads, so its next request is not signed in. A write in flight when the epoch rose is answered 401 session_ended.`
3. Breach, Follow-up, Status model, Migration: as the table says (claims 5 to 8).
4. Add the `Viewer.Scopes` sentence to the Scope entry (gap 1).

## What I could not check

I did not trace the sentence of these nine entries beyond the existence of their symbols:
Administrator ("refuses any change that would leave no active administrator"), Canned response,
CTI ("groups are linked to CTI pairs"), Group scope, SLA, SSO, Ticket, Ticket scope enforcement
(`CanView` and `ResolveQueue`), and the Follow-up rules for staff and guests. I did not check
that every "See" link leads to a note that treats the term; most targets are planned.
