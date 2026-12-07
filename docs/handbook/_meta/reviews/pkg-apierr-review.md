---
title: "Review: pkg-apierr"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-apierr

Accuracy review of [[pkg-apierr]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files.

## Verdict

**PASS WITH FIXES.** 10 claims checked: 0 wrong, 1 imprecise, 0 unverifiable.

A one-function package described correctly. One description of the OAuth error body is loose.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Imports `encoding/json` and `net/http` only (Imports) | TRUE | `apierr.go`. | none |
| 2 | Header, then status, then body (rule 1, diagram) | TRUE | `Write`. | none |
| 3 | Body shape: `error` with `code` and `message` (rule 2) | TRUE | `envelope`. | none |
| 4 | `Encode` error discarded with `_ =` (rule 5) | TRUE | Last line of `Write`. | none |
| 5 | `respond.go#Error` wraps `Write`; the router 404 calls `Error` (Who calls it) | TRUE | `apiNotFound` calls `Error` with `no_such_route`. | none |
| 6 | Six middlewares write through it (Who calls it) | TRUE | `apierr.Write` appears in `auth.go`, `connection.go`, `guestauth.go`, `actorlimit.go`, `reauth.go`, `viewer.go` and no other middleware file. | none |
| 7 | `internal/mcp` writes refusals through it (Who calls it) | TRUE | Four calls in `mcp/server.go`. | none |
| 8 | OAuth errors use another shape with `Cache-Control: no-store` (Open questions) | IMPRECISE | `oauthError` adds `error_description` only when the description is not empty, and also sets `Pragma: no-cache`. | See fixes. |
| 9 | `oauthError` logs the encode failure (Open questions) | TRUE | `slog.Warn("oauth error body could not be written")`. | none |
| 10 | Two tests, named (Tests) | TRUE | Both exist in `apierr_test.go`; it is the only test file. | none |

## Gaps

None material.

## Diagram check

The sequence diagram matches `Write`.

## Required fixes

1. Old text:

   ````text
   `{"error": code, "error_description": desc}`, with `Cache-Control: no-store`
   ````

   New text:

   ````text
   `{"error": code}`, plus `"error_description": desc` when the description is not empty, with `Cache-Control: no-store` and `Pragma: no-cache`
   ````

## Not checked

Nothing material was left unchecked in the sample.
