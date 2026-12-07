---
title: "Review: branding-and-site-icon (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: branding-and-site-icon (recheck)

Second-pass accuracy review of [[branding-and-site-icon]] at the pinned commit, after the first
review ([[branding-and-site-icon-review]], PASS WITH FIXES) and a fixer. Reviewer: Fable. Each
first-round finding was checked in the code, and a new sample was drawn, weighted to the text the
fixer added.

## Summary verdict

**PASS WITH FIXES.** The three required fixes are applied and true. The fixer also wrote several
of the first round's gaps into the rules; all but one are true. The one that is not is rule 37:
it now says the three icon writes answer `500 storage_error` without a store "when their body is
otherwise valid". That holds for the background `PATCH` only. The upload and the delete test for
the store first and answer `500` whatever the body holds.

Counts: 16 new claims checked, 0 wrong, 1 imprecise, 0 unverifiable. First-round findings: 3 of
3 applied, 3 true.

Method: code read at the worktree HEAD. No Go test was run. Files opened:
`handler_site_icon.go` (`handleServeSiteIcon`, `buildManifest`, `handleServeManifest`,
`shellHeadBlock`, `siteIconStatusOf`, `writeSiteIconStatus`, `refuseIconStorage`, the order of
`handleUploadSiteIcon`, `handleUpdateSiteIcon`, `handleDeleteSiteIcon`), `siteicon/ico.go`,
`siteicon/siteicon.go` (`ParseBackground`, `Version`), `siteiconstore.go` (`Replace`, `lock`),
`queries/site_icon.sql`, `handler_site_icon_test.go` lines 801 to 804, `spa_shell_test.go`
(`TestSiteIcon_WithoutAStore`).

## First-round findings

| # | First-round finding | State now | Is the fix true in the code? |
|---|---|---|---|
| 1 | Rule 35: the exact shell block | added | Yes. `shellHeadBlock` starts `lines` with `<!-- ghd:head -->`, adds each tag line with four spaces in front, appends `    <!-- /ghd:head -->` and joins with `\n` |
| 2 | Rule 22: the ICO directory entry | rewritten | Yes. `EncodeICO`: header `[3]uint16{0, 1, count}`; entry bytes width, height, 0, 0; `[2]uint16{1, 32}`; `[2]uint32{length, offset}`; all little-endian; first offset `6 + 16*len(entries)`; an empty list is an error |
| 3 | Edge case 8: the test's order | rewritten | Yes. The test sends `#ABCDEF`, reads `#abcdef` back, then sends `#abcdef` |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| N1 | The served page keeps both markers; four-space indent; line feeds (rule 35) | TRUE | `shellHeadBlock` |
| N2 | With an icon: four links, then the manifest link, `theme-color`, the title lines (rule 35) | TRUE | same function, in that order; every value through `html.EscapeString` |
| N3 | A side outside 1 to 255, or a payload that is not a PNG of that side, is refused (rule 22) | TRUE | `EncodeICO` loop |
| N4 | `PATCH`: the body is checked before the store is looked at (rule 25) | TRUE | `decodeJSON`, `ParseBackground`, then `if s.siteIcons == nil` |
| N5 | A missing, null, non-string or malformed value is `400 invalid_background` (rule 25) | TRUE | the raw member is unmarshalled into a string with the error dropped; `ParseBackground("")` fails on the length |
| N6 | A colour equal to the stored one writes nothing (rule 25) | TRUE | `prev.Background == background` returns `ErrUnchanged`; `ParseBackground` lower-cases first |
| N7 | "the three admin writes answer `500 storage_error` when their body is otherwise valid (a bad background colour is still `400 invalid_background`, rule 25)" (rule 37) | IMPRECISE | True for the `PATCH`. `handleUploadSiteIcon` and `handleDeleteSiteIcon` test `s.siteIcons == nil` as their first statement, before the body is read: an upload with no file, or a bad colour, is `500 storage_error` without a store, not `400` |
| N8 | Without a store the icon routes answer `404` and the status says not set (rule 37) | TRUE | `!ok || s.siteIcons == nil` gives `http.NotFound`; `siteIconStatusOf` returns `none` |
| N9 | `files[].bytes` leaves the master out (rule 28) | TRUE | `ListSiteIconFileSizes ... WHERE name <> 'master.png'`; the loop is over `Served` anyway |
| N10 | A store read error on the status `GET` is `500 storage_error` "reading the icon" (rule 28) | TRUE | `writeSiteIconStatus` |
| N11 | A `304` carries the same headers and no body; a full answer sets `Content-Length` (rule 30) | TRUE | the four headers are set before the `If-None-Match` test; `Content-Length` after it |
| N12 | `immutable` only when `v` equals the version, else `no-cache` (rule 30) | TRUE | `handleServeSiteIcon` |
| N13 | With no row, `LockSiteIcon` locks nothing (rule 24) | TRUE | `lock` returns `nil, false, nil` on `sql.ErrNoRows`; `site_icon.sql` line 14 is the `FOR UPDATE` statement |
| N14 | Manifest: field order, type, `no-cache`, ETag of 16 hex of the body's SHA-256 (rule 31) | TRUE | `webManifest`, `handleServeManifest` |
| N15 | Manifest without an icon: `/favicon.svg`, `#ffffff`, no `theme_color` (rule 32) | TRUE | `buildManifest`; `ThemeColor` is `omitempty`; `currentIcon` returns nil on a read error |
| N16 | The version digest (rule 23) | TRUE | `Version`: name, zero byte, file digest, for each of `Served`; first 16 hex |

## Gap list

1. Rule 37 (N7).
2. Still open from the first round and not asked for: `iconBackground` reads the stored icon
   once before the slot is taken.

## Diagram check

Both sequences are unchanged and right.

## Required fixes

1. Rule 37, old text: "and the three admin writes answer `500 storage_error` when their body is
   otherwise valid (a bad background colour is still `400 invalid_background`, rule 25)."
   New text: "and the three admin writes answer `500 storage_error`. The upload and the delete
   test for the store before they read anything, so they answer `500` whatever the request
   holds. The background `PATCH` reads and checks its body first, so a body it cannot read or a
   bad colour is still `400` there (rule 25)."

## What I could not check

- No Go test was run. `TestSiteIcon_WithoutAStore` was read only far enough to see that it
  sends valid requests for the three writes; it does not pin the order N7 describes.
- The frontend sections were not re-read in this round.
