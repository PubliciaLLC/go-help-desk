---
title: Security map of content review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Security map of content review

Accuracy review of [[moc-security]] at the pinned commit. Reviewer: Fable. The note is a map of content with no rules; the check is that its list is complete and its DESIGN.md references exist. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 14 claims checked: 13 true, 0 wrong, 1 imprecise, 0 unverifiable.

## Claims

| # | Claim | Verdict | Evidence |
|---|---|---|---|
| 1 to 9 | The nine written notes are listed | TRUE | `ls docs/handbook/40-security`: `threat-model`, `authn-overview`, `accepted-risks`, `request-policy`, `fresh-proof-reauth`, `credential-lifecycle`, `headers-and-csp`, `xss-and-content`, `ssrf-and-outbound`; each is linked, and no file in the folder is missing from the list |
| 10 | `secrets-and-crypto` is listed and not yet written | TRUE | no such file in the vault; [[note-inventory]] has it as `planned` |
| 11 to 13 | The three DESIGN.md headings exist | TRUE | "Other protections" (line 6394), "API hardening (1.3.0): request policy and credential lifecycle" (line 6482), "MCP hardening (1.3.0)" (line 9081) |
| 14 | The one-line description of [[request-policy]]: "One decoder, origin guard and CSRF, method and content-type rules" | IMPRECISE (minor) | The note has no method rules beyond the guard's safe-method test; it has the error envelope, which the line omits |

## Gaps

1. `status: planned` although nine of its ten notes are written; the conventions say a map starts `planned`, and do not say when it moves.
2. The DESIGN.md list omits sections the notes below it cite: "One request policy", "Fresh proof for actions that make credentials (C-02)", "A credential's life follows its owner's (C-03, F5)" and "Ticket text formatting". The first three are children of a listed heading; the last is not.

## Required fixes

- **F1.** Old: "One decoder, origin guard and CSRF, method and content-type rules." New: "The origin guard (the CSRF defence), one JSON decoder and its refusals, one error envelope."
- **F2.** Add `DESIGN.md, section "Ticket text formatting"` to the related sections.

## What I could not check

Nothing.
