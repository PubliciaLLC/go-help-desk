---
title: "Review: error-codes"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: error-codes

Accuracy review of [[error-codes]] at the pinned commit. Zero tolerance on counts: every code,
status and "Where" cell was recounted with a fresh program, not sampled.

## Summary verdict

**FAIL.** Two WRONG claims, both from one missed code. The server writes a 185th envelope code,
`invalid_template`, that the note does not list, and it writes it without `apierr.Write`. So the
count in rule 2 (184) is wrong and the "every envelope error is written by `apierr.Write`" of
rule 1 is wrong. Everything the note does list is right: all 184 listed codes, their statuses and
their "Where" cells match the code exactly.

Counts: 224 claims checked (9 rules, 5 edge cases, 3 security notes, 184 envelope rows, 11 OAuth
rows, 2 consent rows, the MCP list, the call counts, 2 open questions, 6 others), 2 wrong,
5 imprecise, 0 unverifiable.

Method: a new `go/ast` program (not the writer's) parsed every non-test `.go` file under
`backend/internal` and `backend/cmd`, found every call of `Error` (package `server`),
`server.Error`, `apierr.Write` and `oauthError`, and grouped by the code argument. Its output was
compared to the note's tables by script: code set, status set, and the set of enclosing functions
per code. The eight call sites that pass the code as a variable were followed by hand. Then the
tree was searched for error bodies written any other way (`JSON(w, 4xx/5xx, ...)`, `WriteHeader`,
`http.Error`, a literal `"code"` key). No Go test was run (the shared database was in use); cited
test bodies were read.

## Recount

| Quantity | Note | Recount | Verdict |
|---|---|---|---|
| Calls of `Error` | 426 | 426 | TRUE |
| Calls of `apierr.Write` | 23 | 23 | TRUE |
| Calls of `oauthError` | 34 | 34 | TRUE |
| Total calls | 483 | 483 | TRUE |
| Envelope codes passed as a string literal | 174 | 174 | TRUE |
| Choice-list setting codes | 7 | 7 (`choiceSettings`: ten settings, seven codes) | TRUE |
| SAML metadata codes | 3 | 3 (`samlSettings.metadataRefusal`) | TRUE |
| Distinct envelope codes | 184 | **185** (`invalid_template` is written by `invalidTemplate` through `JSON`, not `Error`) | **WRONG** |
| OAuth-shape codes | 11 | 11 | TRUE |
| Envelope codes under two statuses | 3 | 3 (`invalid_image`, `tag_deleted`, `unavailable`) | TRUE |
| `500` sites with the error's own text (tags, canned responses) | 9 | 9 (6 in `handler_tags.go`, 3 in `handler_cannedresponses.go`) | TRUE |
| Page codes of `/connect?error=` | 5 | 5 (`PageUnavailable` and the four beside it) | TRUE |
| App redirect codes | 5 | 5 (four constants and `access_denied`) | TRUE |
| `bad_request`: 78 functions in 29 files | 78, 29 | 78, 29 | TRUE |
| `not_found`: 21 functions in 14 files | 21, 14 | 21, 14 | TRUE |
| `unauthorized`: 14 functions in 10 files | 14, 10 | 14, 10 | TRUE |
| `internal_error`: 12 functions in 12 files | 12, 12 | 12, 12 | TRUE |
| Every other "N functions in M files" cell | as written | equal | TRUE |

The script found no listed code that the code does not write, no status that differs, and no
"Where" cell that names a function that does not write the code.

## Claims table

| # | Claim (short) | Verdict | Evidence |
|---|---|---|---|
| R1 | Every envelope error is written by `apierr.Write`, directly or through `server.Error` | **WRONG** | `handler_admin_email_templates.go#invalidTemplate` writes `{"error":{"code":"invalid_template","message",...,"field","line","col","errors"}}` with `JSON(w, http.StatusBadRequest, ...)`. It is an envelope with four more members and it does not pass through `apierr.Write`. The source-scan test in the citation looks for `http.Error` and `http.NotFound` only, so it does not catch this |
| R2 | 184 distinct envelope codes: 174 + 7 + 3 | **WRONG** | 185. `invalid_template` (`400`) is missing from the table. DESIGN.md and the OpenAPI file both name it, and [[email-templates]] rules 12 and 19 state it |
| R2b | "each setting has its own code" | IMPRECISE | `choiceSettings` holds ten settings and seven codes: the four staff email overrides share `invalid_staff_email_override` (`staffEmailOverrideSetting`) |
| R3 | Three codes under two statuses, with the statuses given | TRUE | recount; `handler_logo.go` and `handler_site_icon.go` `400`, `storeUploadedAttachment` `422`; `handler_tags.go` `409` and `403`; `connectUnavailable` `404`, `handleRedeliverWebhook` `503` |
| R4 | Client-credentials endpoint uses the envelope with OAuth-style codes; Basic challenge on a form request that sent Basic | TRUE | `handleOAuthToken`, `readTokenRequest`, `readBasic`, `grantClientCredentials` (`refuse` challenges when `req.basic` and the status is `401`), `challengeBasic` |
| R5 | 11 OAuth codes, `no-store` and `Pragma: no-cache`, description left out when empty; `Basic realm="oauth"` only when Basic was sent | TRUE | `oauthError`; `handleConnectionToken` |
| R6 | `GET /oauth/authorize`: five page codes by `302`; five app codes; fault is `500 server_error` | TRUE | `handleConnectionAuthorize`; `service.go` constants; `access_denied` is written by the deny path of the service, not by `Service.Authorize` (citation is loose) |
| R7 | Fixed message on every `500` through `handleError`; nine sites with own codes and the error's text | TRUE | `handleError` last arm; recount above |
| R8 | `OnBehalfError` carries status and code; `400 bad_request` or `429 rate_limited`; written by `writeDoorError` | TRUE | three constructors in `handler_tickets.go`; the `429` is written by `tooManyAttempts` so it carries `Retry-After` |
| R9 | Each choice-list setting refuses a bad value, `null` or a wrong type under its own code | IMPRECISE | as R2b: the code is per setting family, not per setting |
| E1 | Unknown error: `500 internal_error`, not echoed | TRUE | test case `errors.New("boom")`; `handleError` |
| E2 | Not-found sentinel: `404 not_found` with the error's text | TRUE | `handleError` first arm |
| E3 | Misspelt field: `400 unknown_field` | TRUE | `refuseJSON` |
| E4 | Tag list fault: `500 list_failed` with the store's text; no test | TRUE | `handleAdminListTags` |
| E5 | Replay and never-issued code: same `400 invalid_grant` bytes; so is a refresh in its grace window | TRUE | both test bodies compare the body byte for byte |
| S1 | `invalid_client` is the same for an unknown client and a wrong secret; one `invalid_grant` | TRUE | `grantClientCredentials`; `invalidGrantDesc` |
| S2 | "Every other `500` uses a fixed message" | IMPRECISE | `writeDoorError` writes `500 internal_error` with `FiledIncompleteError.Error()`, which is composed with the ticket's tracking number. It carries no internal error text, so the security point holds, but the sentence is not exact |
| S3 | Invisible ticket: same `404 not_found` as a missing one | TRUE | `requireTicketAccess`; [[errors-and-envelope]] rule 9 |
| I1 | `invalid_client` "Where": `readBasic` only | IMPRECISE | `grantClientCredentials` writes it three times through its `refuse` closure (the code is a variable there, so the scan does not see it). It is the main site. Rule 4 cites it; the table cell does not |
| I2 | MCP transport and chain codes: "Only" the ten listed | IMPRECISE | The chain also writes `500 internal_error`: `ConnectionAuth` (store or switch fault), `mcpChallenge`, `ActorLimit` and `jsonRecoverer` |
| I3 | Example messages (sampled 8) | TRUE | `already_configured`, `invalid_credentials`, `no_such_route`, `forbidden`, `request_too_large`, `rate_limited`, `method_not_allowed`, `unavailable` |
| I4 | Method paragraph: "the ten codes passed as variables were followed to their values by hand" | TRUE | eight call sites pass a variable; they yield the ten codes of rule 2 and no other new code (`writeDoorError`, `grantClientCredentials` and `handleOAuthRegister` pass codes that are also literals elsewhere) |
| Q1 | Open question on the nine `500` sites | TRUE | real |
| Q2 | Open question: no test holds the list | TRUE | real, and this review is the proof: the list went stale by one code |

## Gaps

- `invalid_template` and its four extra envelope members (`field`, `line`, `col`, `errors`). A
  rebuilder who follows rule 1 would give it the plain envelope and break the template editor.
- The table does not say which codes carry a header with them: `rate_limited` and
  `too_many_streams` (`Retry-After`), `method_not_allowed` (`Allow`), `invalid_client`
  (`WWW-Authenticate`), `unauthorized` on MCP (the RFC 9728 challenge). Minor; they are in other
  notes.
- The counting program is described but not kept. Without it the next recount starts from zero.

## Diagram check

The note has no diagram.

## Disagreements between DESIGN.md and the code

- DESIGN.md, section "REST API" ("Settings dump and choice-list settings"), says "Six settings
  take one value from a fixed list" and names six. `choiceSettings` holds ten: those six and the
  four staff email overrides. The note states seven codes and does not flag this.

## Required fixes

1. Rule 1, old: "In the code read, every envelope error is written by `apierr.Write`, either
   directly (middleware, MCP transport) or through `server.Error`;" -> new: "Every envelope error
   but one is written by `apierr.Write`, either directly (middleware, MCP transport) or through
   `server.Error`. The exception is `400 invalid_template`, which `invalidTemplate` writes with
   `JSON` because its envelope carries four more members (`field`, `line`, `col`, `errors`);".
   Add `(src: backend/internal/server/handler_admin_email_templates.go#invalidTemplate)`.
2. Rule 2, old: "The server writes 184 distinct envelope codes at the pinned sha: 174 passed as a
   string literal at a call site, 7 that belong to the choice-list settings (each setting has its
   own code, written by `refuseChoice`) and 3 for SAML metadata" -> new: "The server writes 185
   distinct envelope codes at the pinned sha: 174 passed as a string literal to `Error` or
   `apierr.Write`, 7 that belong to the ten choice-list settings (the four staff email overrides
   share one; written by `refuseChoice`), 3 for SAML metadata, and `invalid_template`, written
   by `invalidTemplate`".
3. Add the table row: `invalid_template` | `400` | (composed at run time) |
   `handler_admin_email_templates.go#invalidTemplate`. Change "184" to "185" in the open question.
4. Rule 9: say the four staff email overrides share one code.
5. `invalid_client` row: add `handler_oauth_token.go#Server.grantClientCredentials`.
6. MCP list: add `internal_error`.
7. Security note 2, old: "Every other `500` uses a fixed message." -> new: "Every other `500`
   uses a message written for the caller that carries no error text."
8. Add a `> [!question]` that DESIGN.md says six choice-list settings and the code has ten.

## What could not be checked

- No Go test was run. Test bodies were read.
- Example messages were sampled (8 of 184), not all compared.
