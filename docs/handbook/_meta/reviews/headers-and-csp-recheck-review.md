---
title: Security headers and CSP recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Security headers and CSP recheck review

Second-pass accuracy review of [[headers-and-csp]] at the pinned commit, after the fixer applied the findings of [[headers-and-csp-review]] (PASS WITH FIXES). Reviewer: Fable. Zero-tolerance note. Every first-round finding was traced to the code again, and a new sample was drawn that is weighted to the text the fixer added. The note was not edited.

## Summary verdict

**PASS.** 26 claims checked: 26 true, 0 wrong, 0 imprecise, 0 unverifiable. All five first-round fixes are in the note and match the code. The list of `Cache-Control` overrides in rule 8 was recounted against a grep of the non-test Go code and is now complete.

The CI statement says which commits it holds at, and it holds at both: the pinned sha and `origin/v1.3.0-beta` (`203c9bd1`, the sharded CI change #722, which is not at the pin).

## First-round findings, re-verified

Paths are under `backend/internal/server/` unless shown in full.

| First-round item | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| F1, rule 8: the list of `Cache-Control` overrides | IMPRECISE (incomplete) | adds the web manifest, `/theme-init.js`, every OAuth error, the connection authorize redirect and the connection revoke answer | FIXED, TRUE | grep of non-test Go for `Cache-Control`: `connections.go` 230 (`oauthError`), `handler_attachments.go` 1452, `handler_logo.go` 241, `handler_oauth_token.go` 49, `handler_site_icon.go` 93, 95, 208, `oauth_metadata.go` 45, `oauth_revoke.go` 41, `oauth_authorize.go` 42, `security_headers.go` 53, `spa.go` 105, 137. Thirteen setters; every one is in rule 1 or rule 8 and the rule names no other |
| F2, rule 8: `index.html` is `no-cache` | IMPRECISE | "when it is rendered with the head block (the build's markers are present; a build without markers is served as the file, with no `Cache-Control`)" | FIXED, TRUE | `spa.go`: `serveShell` sets it (line 137); the other path is `http.ServeFileFS(w, r, s.fs, "index.html")` (line 122) |
| F3, rule 12: "which `img-src 'self' data:` allows" | IMPRECISE | no directive governs the download; `img-src data:` is what lets the Reports chart load as a `data:` image | FIXED, TRUE | as the first review traced (`frontend/e2e-csp/reports-image-under-csp.spec.ts`) |
| F4, callout: which commit the CI statement holds at | wording | "at the pinned sha and at `origin/v1.3.0-beta` (203c9bd1, after the sharded CI change #722)" | FIXED, TRUE | `git grep` for `e2e:csp`, `e2e-csp` and `playwright.csp` in `.github` at `e732b69b` and at `origin/v1.3.0-beta` (`203c9bd1`): nothing at either. `ci.yml` runs `npm run lint`, `npm test` and `npm run test:e2e` at both (lines 69, 72, 80) |
| F5: the DESIGN.md difference on `/oauth/` | not flagged | a question callout under Open questions | FIXED, TRUE | `security_headers.go#noStorePath`; the comment on `securityHeaders` lists `/api/`, `/mcp` and `/oauth/` |
| Claim 20, rule 11: the citation `#BUDGET_MS` | citation | `frontend/src/lib/markdownBackend.ts#runFormat` | FIXED | `export function runFormat` at line 138 |
| Gap 2: hashed build assets | gap | "Hashed build assets get no `Cache-Control` from the SPA handler (plain file serving)." | FIXED, TRUE | `spa.go` line 70: `http.FileServer(http.FS(fsys))`; no `Cache-Control` on that path |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| 1 | Rule 8: the web manifest's `no-cache` "replaces the `no-store` default on its path" | TRUE | `handler_site_icon.go`: `manifestPath = "/api/v1/branding/manifest.webmanifest"`, `h.Set("Cache-Control", "no-cache")` at line 208; the path starts `/api/`, so `securityHeaders` had set `no-store` |
| 2 | Rule 8: `/theme-init.js` is `no-cache` | TRUE | `spa.go` line 105, in the `path == themeInitPath` branch |
| 3 | Rule 8: `oauthError`, the authorize redirect and the revoke answer send `no-store` with `Pragma: no-cache` | TRUE | `connections.go` 230 and 231, `oauth_authorize.go` 42 and 43, `oauth_revoke.go` 41 and 42 |
| 4 | Rule 8: the token endpoint and `oauthJSON` send the same pair | TRUE | `handler_oauth_token.go` 49 and 50, `oauth_metadata.go` 45 and 46 |
| 5 | Rule 8: logo `public, max-age=300` | TRUE | `handler_logo.go` line 241 |
| 6 | Rule 8: icon `public, max-age=31536000, immutable`, else `no-cache` | TRUE | `handler_site_icon.go` lines 93 and 95 |
| 7 | Rule 8: attachment `private, no-cache` | TRUE | `handler_attachments.go` line 1452 |
| 8 | Rule 1: `no-store` is set by path in `securityHeaders` | TRUE | `security_headers.go` line 53 |
| 9 | Rule 16: four specs | TRUE | `ls frontend/e2e-csp`: `csp-server-traversal.spec.ts`, `email-template-preview.spec.ts`, `reports-image-under-csp.spec.ts`, `worker-under-csp.spec.ts` |
| 10 | Callout: the CI frontend job runs `npm test` and `npm run test:e2e` | TRUE at the pin and on the target branch | `ci.yml` at both commits, job "Frontend (lint, test, e2e)" |
| 11 | Callout: the Go test of rule 15 is the only part that runs in CI | TRUE at both | it is a test of `internal/server`; at the pin the server tests run in one job, on the target branch in three shards (#722). The note does not describe the shards, and does not need to |
| 12 | Callout citation `.github/workflows/ci.yml:79` | TRUE | at the pin line 79 is the "E2E" step's name and line 80 its `run: npm run test:e2e` |
| 13 | Security notes: no `Permissions-Policy` or `Cross-Origin-*` header | TRUE | grep of non-test Go under `backend/`: nothing |
| 14 | Rule 9: CORS is sent only by the OAuth router | TRUE | first review's grep; text unchanged |
| 15 | Rule 4: four stacks | TRUE | first review; text unchanged; `ProtectMCP` still returns with `securityHeaders` outside the chain |
| 16 | Open questions: DESIGN.md "Other protections" names `/api/` and `/mcp` only | TRUE | as the first review quoted DESIGN.md |
| 17 | Rebuild line: `no-store` on `/api/`, `/oauth/`, `/mcp` | TRUE | `noStorePath` |
| 18 | Diagram | TRUE | unchanged since the first review confirmed it |
| 19 | Rule 13: the preview frame's attributes and its own CSP | TRUE | first review; text unchanged |

## Smaller points (no verdict change)

- Rule 2 cites `TestDefaultCSP_AllowsTheSameOriginMarkdownWorker`, which pins four properties of the policy and not the exact string. The string is pinned by `TestFrontendCSPServerCopiesTheRealPolicy` (rule 15), against the copy. The first review said so; the citation is unchanged.
- The callout says the grep twice ("grep of `.github/` at both ..." and "Checked by grep over the repository ..."). One sentence would do.
- First-round gaps 3 and 4 are still open: `/theme-init.js`'s content type, `ETag` and `404`; and the SPA handler's `404` for `/api/`, `/mcp/`, `/oauth/` and `/.well-known/` paths that reach it.

## Required fixes

None.

## What I could not check

The four Playwright specs were read in the first round, not run. No database-backed test was run (another agent uses the shared database). The note makes no claim about the S1 multi-factor work, which is not merged.
