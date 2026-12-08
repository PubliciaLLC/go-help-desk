---
title: "Review: error-codes (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: error-codes (recheck)

Second-pass accuracy review of [[error-codes]] at the pinned commit, after the note failed its
first review ([[error-codes-review]]) and a fixer applied the findings. Reviewer: Fable. Zero
tolerance on counts. Each first-round finding was checked against the code, not against the first
review; every number was recounted with a new program; and a new sample was drawn, weighted to the
text the fixer added.

## Summary verdict

**PASS WITH FIXES.** The note does not fail a second time. All eight first-round fixes are applied
and all eight are true in the code. Every count is right: 185 envelope codes, 11 OAuth codes, 483
calls, and every status and "Where" cell. No claim is WRONG. Three sentences are IMPRECISE, two of
them in text the fixer added by copying the first review's wording: the list of who writes
`internal_error` on the MCP chain is two functions short, and an open question now says the count
of 185 leaves out `invalid_template` when rule 2 counts it in.

Counts: 227 claims checked (the 185 envelope rows, 11 OAuth rows and 2 consent rows by script; 8
first-round fixes; 21 newly sampled claims), 0 wrong, 3 imprecise, 0 unverifiable.

Method: a new `go/ast` program (written for this recheck, kept outside the worktree) parsed every
non-test `.go` file under `backend/internal` and `backend/cmd`, listed every call of `Error` in
package `server`, `server.Error`, `apierr.Write` and `oauthError` with its status, code, file and
enclosing function, and a script compared that list with every row of the note's two code tables
(code set, status set, function set, and each "N functions in M files" and "and N more" count).
The eight call sites that pass the code as a variable were read by hand. The tree was then
searched again for an envelope written any other way (a literal `"error"` or `"code"` key, `JSON`
with a non-2xx status, `http.Error`, `http.NotFound`, `WriteHeader`). No Go test was run.

## First-round fixes, checked in the code

| # | First-round finding | Applied | True in the code |
|---|---|---|---|
| 1 | Rule 1: `invalid_template` is written without `apierr.Write` | yes | TRUE. `invalidTemplate` calls `JSON(w, http.StatusBadRequest, ...)` with `code`, `message`, `field`, `line`, `col`, `errors`. The search found no other envelope written through `JSON`: it is the only non-2xx `JSON` call in the tree |
| 2 | Rule 2: 185, not 184 | yes | TRUE. 174 literal codes, 7 in `choiceSettings`, 3 in `samlSettings.metadataRefusal`, 1 in `invalidTemplate` |
| 3 | Table row for `invalid_template`; 185 in the open question | yes | TRUE. `400`, composed message, `invalidTemplate` |
| 4 | Rule 9: the four staff email overrides share one code | yes | TRUE. `choiceSettings` has ten keys; four point at `staffEmailOverrideSetting` |
| 5 | `invalid_client` row: add `grantClientCredentials` | yes | TRUE. Three `refuse(http.StatusUnauthorized, "invalid_client", ...)` calls; `readBasic` writes the fourth |
| 6 | MCP list: add `internal_error` | yes | TRUE that the chain writes it. The list of writers the fixer added is incomplete; see N6 |
| 7 | Security note 2: "a message written for the caller that carries no error text" | yes | TRUE. Of the 39 envelope calls with a `500` status, the only ones whose message is not a string literal are the nine of rule 7 and `writeDoorError` |
| 8 | Open question: DESIGN.md says six choice-list settings, the code has ten | yes | TRUE. DESIGN.md, section "REST API", "Settings dump and choice-list settings": "Six settings take one value from a fixed list", then six names |

## Recount

| Quantity | Note | Recount | Verdict |
|---|---|---|---|
| Calls of `Error` | 426 | 426 | TRUE |
| Calls of `apierr.Write` | 23 | 23 (one of them is inside `Error` itself) | TRUE |
| Calls of `oauthError` | 34 | 34 | TRUE |
| Total calls | 483 | 483 | TRUE |
| Call sites that pass the code as a variable | (ten codes followed by hand) | 8 sites: `writeDoorError`, `refuseChoice` three times, `handleSaveSAMLConfig`, `grantClientCredentials`, `handleOAuthRegister`, and `Error` itself | TRUE |
| Envelope codes passed as a string literal | 174 | 174 | TRUE |
| Choice-list codes, settings | 7, 10 | 7, 10 | TRUE |
| SAML metadata codes | 3 | 3 | TRUE |
| Distinct envelope codes | 185 | 185 (185 table rows, no duplicate, no code in the scan missing from the table) | TRUE |
| OAuth-shape codes | 11 | 11, the same set | TRUE |
| Envelope codes under two statuses | 3 | 3 (`invalid_image`, `tag_deleted`, `unavailable`) | TRUE |
| `500` sites with the error's own text | 9 | 9 (6 in `handler_tags.go`, 3 in `handler_cannedresponses.go`) | TRUE |
| `bad_request`: 78 functions in 29 files | 78, 29 | 78, 29 | TRUE |
| `internal_error`: 12 functions in 12 files | 12, 12 | 12, 12 | TRUE |
| Every other "N functions in M files" and "and N more" cell | as written | equal | TRUE |
| Status of every row | as written | equal on 185 of 185 and 11 of 11 | TRUE |
| "Where" of every row | as written | equal on every row whose code is a literal; the eleven variable codes were read by hand | TRUE |

## New claims sampled

| # | Claim (short) | Where | Verdict | Evidence |
|---|---|---|---|---|
| N1 | `invalidTemplate` writes with `JSON` because the envelope carries four more members | Rule 1 | TRUE | `handler_admin_email_templates.go#invalidTemplate` |
| N2 | The source-scan test refuses `http.Error` and `http.NotFound` outside an allow-list | Rule 1 | TRUE | `TestNoPlainTextErrorWriters`; the three `http.NotFound` calls left are in `handler_logo.go` and `spa.go` |
| N3 | 7 codes for the ten choice-list settings, written by `refuseChoice` | Rule 2 | TRUE | `choiceSettings`, `refuseChoice` |
| N4 | `WWW-Authenticate: Basic realm="go-help-desk"` on a form request that sent Basic | Rule 4 | TRUE | `challengeBasic`; `refuse` in `grantClientCredentials` challenges only when `req.basic` and the status is `401` |
| N5 | `Basic realm="oauth"` on `POST /oauth/token`; `Pragma: no-cache` | Rule 5 | TRUE | `oauth_token.go`; `oauthError` |
| N6 | `internal_error` on the MCP chain is written "on a store or switch fault in `ConnectionAuth`, `mcpChallenge`, `ActorLimit`, and on a handler panic in `jsonRecoverer`" | MCP tools | IMPRECISE | The list reads as complete and is not. `ProtectMCP` also runs `Server.mcpEnabled`, which writes `500 internal_error` when `mcp_enabled` cannot be read, and `BuildViewer`, which writes it when the viewer cannot be built. The fixer copied the first review's list |
| N7 | The transport's own codes: `bad_request`, `request_too_large`, `forbidden`, `too_many_streams` | MCP tools | TRUE | the four calls in `mcp/server.go`: `limitBody`, `writeTooLarge`, `writeSessionRefused`, `sseSessionIDs.serveStream` |
| N8 | Chain codes `origin_not_allowed`, `not_found` (MCP off), `unauthorized`, `mfa_required`, `password_change_required`, `rate_limited` | MCP tools | TRUE | `originGuard.wrap`, `mcpEnabled`, `RequireRole`, `RequireMFA`, `ActorLimit` in `ProtectMCP` |
| N9 | "Every other `500` uses a message written for the caller that carries no error text"; the door's incomplete-filing `500` names the ticket | Security notes | TRUE | scan of all `500` calls; `FiledIncompleteError.Error` |
| N10 | "The count leaves out writes through `JSON`, which the `go/ast` scan does not see; `invalid_template` is one" | Open question 2 | IMPRECISE | The count of 185 in rule 2 includes `invalid_template`. What leaves it out is the program's scan, not the count. As written the question contradicts rule 2 |
| N11 | DESIGN.md names six choice-list settings; the code has ten | Open question 3 | TRUE | DESIGN.md text; `choiceSettings` |
| N12 | Scope, "In: every code written through `apierr.Write` (and its alias `server.Error`) or `oauthError`" | Scope | IMPRECISE (minor) | The table now also holds `invalid_template`, which is written through neither. The sentence was not updated with rule 1 |
| N13 | `invalid_image`: `400` for the logo and site icon, `422` for an attachment | Rule 3 | TRUE | scan: `handleUploadLogo` and `handleUploadSiteIcon` `400`, `storeUploadedAttachment` `422` |
| N14 | `unavailable`: `404` from `connectUnavailable`, `503` from `handleRedeliverWebhook` | Rule 3 | TRUE | scan |
| N15 | Rule 7's four codes of the nine sites | Rule 7 | TRUE | `list_failed` 5, `delete_failed` 2, `restore_failed` 1, `remove_failed` 1 |
| N16 | The five page codes | Rule 6 | TRUE | `PageUnavailable`, `PageRateLimited`, `PageUnknownApp`, `PageBadRedirect`, `PageInvalidRequest` |
| N17 | Example messages: `api_keys_not_allowed`, `email_not_configured`, `reauth_required`, `storage_error`, `read_error` | Table | TRUE | the literals in the handlers |
| N18 | `send_failed` is `502`, composed at run time | Table | TRUE | `handleTestEmailTemplate` passes `err.Error()` |
| N19 | The five tests named under "Tests that pin it" exist | Tests | TRUE | all five declared in the files named |
| N20 | The edge case 5 tests exist | Edge cases | TRUE | `TestCode_ReplayRevokesConnection`, `TestRefresh_GraceWindowRefusesWithoutRevoking` |
| N21 | "No test holds the list of codes in this note to the code" | Tests | TRUE | none found |

## Gaps

- The security note on error text covers `500` only. `502 send_failed` from the template test
  route passes the mailer's error text (`err.Error()`) to the administrator who asked for the
  test. It is the same class as rule 7 and is not mentioned.
- The redirect row still cites `Service.Authorize` for `access_denied`, which the deny path writes
  (noted in the first review, not required then, unchanged).
- Which codes travel with a header (`Retry-After`, `Allow`, `WWW-Authenticate`) is still not in
  the table. Minor; other notes hold it.

## Diagram check

The note has no diagram.

## Required fixes

1. MCP tools, old: "`internal_error` (a `500` that the chain writes on a store or switch fault in
   `ConnectionAuth`, `mcpChallenge`, `ActorLimit`, and on a handler panic in `jsonRecoverer`)" ->
   new: "`internal_error` (a `500` that the chain writes on a fault in `Server.mcpEnabled`,
   `ConnectionAuth`, `mcpChallenge`, `ActorLimit` or `BuildViewer`, and on a handler panic in
   `jsonRecoverer`)".
2. Open question 2, old: "The count leaves out writes through `JSON`, which the `go/ast` scan does
   not see; `invalid_template` is one." -> new: "The program does not see a code written through
   `JSON`; `invalid_template` is the only one, found by searching for a literal `\"error\"` key,
   and it is counted in the 185."
3. Scope, old: "In: every code written through `apierr.Write` (and its alias `server.Error`) or
   `oauthError`;" -> new: "In: every code written through `apierr.Write` (and its alias
   `server.Error`) or `oauthError`, and the one envelope code written through `JSON`
   (`invalid_template`);".
4. Optional: add `502 send_failed` to the security note on error text.

## What could not be checked

- No Go test was run. Test names were checked to exist; the bodies were read in the first review.
- Example messages were sampled (6 new, 8 in the first review), not all 185 compared.
