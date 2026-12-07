---
title: "Review: pkg-siteicon (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-siteicon (recheck)

Second-pass accuracy review of [[pkg-siteicon]] at the pinned commit, after the fixes for the first review ([[pkg-siteicon-review]]). Reviewer: Fable. Not a zero-tolerance area; its two security notes were checked.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. All four first-round fixes are applied and true, the migration is now in the frontmatter, and the constants the first review listed as gaps are stated with the right values. One sentence the fixer added to rule 6 is IMPRECISE: it says the serving handler compares `v` with the stored version "before it answers" and does not say what the comparison decides. It decides only the cache header; the file is served either way. One Tests line is out of date.

Counts: 24 claims checked, 0 wrong, 2 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No Go test was run. Files opened: `siteicon.go` (whole), `render.go` (`MasterFrom`, `Render`, `Recolour` and their comments), `siteicon_test.go` (`TestParseBackground`), `render_test.go` (`TestRender_FaviconsKeepTransparency`, `TestRender_HomeScreenIconsAreOpaque`, `TestRecolour`), `server/handler_site_icon.go` (`handleServeSiteIcon` whole; the URL builders), `server/spa_shell_test.go`, `siteiconstore.go`, `siteiconstore_test.go`, `cmd/server/main.go`, migration `000070`.

## First-round findings

| # | First-round finding | Fixed | Evidence in code |
|---|---|---|---|
| 1 | Imports: the scaler and the full standard-library list | yes | `render.go` imports `golang.org/x/image/draw`; `siteicon.go` imports `context`, `crypto/sha256`, `encoding/hex`, `errors`, `fmt`, `strings`, `time`, `audit` |
| 2 | Edge 1: `TestCheckSide` pins 511, 512, 4096, 4097 | yes | first-round evidence stands; the callout is gone |
| 3 | Edge 2: `TestParseBackground` pins `#fff` | yes | the refusal list in the test holds `"#fff"` and nine others |
| 4 | Edge 3: who returns `ErrUnchanged` and which test pins the store side | yes | `handler_site_icon.go` line 567, inside `handleUpdateSiteIcon`'s decide function; `siteiconstore.go` line 113; `TestUpdate` requires "ErrUnchanged is not an error" |
| 5 | Rule 6 citation (the URL builders) | yes, with claim 9 below | `buildManifest` line 154, `shellHeadBlock` lines 252 to 255, `siteIconStatusOf` line 311 |
| 6 | Frontmatter migration | yes | `000070_site_icon.up.sql` creates `site_icon` and `site_icon_files` |

## Claims (new sample)

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | `MaxUploadBytes` is 5 MiB (added row) | TRUE | `5 << 20` | none |
| 2 | The stored master is always 512 pixels square (added row) | TRUE | `MasterSide = 512`; `MasterFrom` makes a 512 x 512 master | none |
| 3 | The maskable picture is 410 pixels with offset 51, 80% of 512 (added row) | TRUE | `MaskableContent = 410`, `MaskableOffset = (512 - 410) / 2` = 51; 80% of 512 is 409.6 | none |
| 4 | The default background is `#ffffff` (added row) | TRUE | constant | none |
| 5 | `Files`: a map from file name to bytes | TRUE | `map[string][]byte`; the comment adds "always all eight" | none |
| 6 | `Store` has six methods; the writes take a function that builds the audit entry | TRUE | `Replace` and `Delete` take `entry func(...) audit.Entry`; `Update`'s decide function returns the entry | none |
| 7 | `MasterFrom` shrinks a large source in steps | TRUE | comment: a source over the threshold is first averaged down by a whole factor (`boxShrink`), then scaled | none |
| 8 | The URLs carry the digest as `?v=`, built in three functions (rule 6) | TRUE | read at the lines above | none |
| 9 | "The serving handler reads `v` and compares it with the stored version before it answers" (rule 6, added text) | IMPRECISE | true as far as it goes. The comparison chooses the cache header only: `Cache-Control: public, max-age=31536000, immutable` when `v` equals the version, `no-cache` otherwise. A request with no `v` or an old `v` is answered with the current file. The handler also sets the version as the `ETag` and answers 304 on a match. A reader could take the sentence to mean a mismatch is refused | see fix 1 |
| 10 | `TestShell_WithAnIcon` pins the shell's `?v=` form (rule 6) | TRUE | the expected head has the four `?v=` links | none |
| 11 | `Version`: 16 lower-case hex characters, same for any map order, master left out (rule 7) | TRUE | iterates `Served`, not the map; `hex...[:16]` | none |
| 12 | Home-screen icons are opaque (rule 9) | TRUE | `TestRender_HomeScreenIconsAreOpaque` checks every pixel of the four files | none |
| 13 | Favicons keep a transparent corner and an opaque centre (rule 9) | TRUE | `TestRender_FaviconsKeepTransparency`, for both PNGs and the three ICO images | none |
| 14 | `Recolour` keeps the files that do not depend on the background and refills the others (rule 10) | TRUE | master and three favicon files carried over byte for byte; four files made again; `TestRecolour` | none |
| 15 | Edge 2 as written (`#fff`) | TRUE | see first-round row 3 | none |
| 16 | Edge 3 as written | TRUE | see first-round row 4 | none |
| 17 | `ContentType` is false for `master.png` (rule 5, Security notes) | TRUE | only the seven served names answer true; the handler answers 404 otherwise | none |
| 18 | The served files are generated by `Render` (Security notes) | TRUE | `Render` builds all eight from the master and the colour | none |
| 19 | `cmd/server/main.go` passes the store with `WithSiteIcons` | TRUE | line 512 | none |
| 20 | Five handlers named (REST) | TRUE | all five declared; `handleServeManifest` is a sixth and is not named | none |
| 21 | Each write goes with its audit entry in one transaction (Events and audit) | TRUE | `Store` doc comments on `Replace`, `Delete`, `Update` | none |
| 22 | Seven served files in the order of rule 4 | TRUE | `Served` | none |
| 23 | "`TestContentTypeAndSizes` and `#TestParseBackground`: named, not read" (Tests) | IMPRECISE | edge case 2 now rests on the body of `TestParseBackground`. The line is out of date | see fix 2 |
| 24 | The open question (tests not all read) | TRUE | still real for `TestRender_Dimensions`, `TestRender_NoFringe`, `TestRender_SameMasterSameOutput`, `TestRender_MaskableSafeZone` and the ICO tests | none |

## Gaps

- Without `WithSiteIcons` the icon routes answer 404 (comment on `WithSiteIcons`). First-round gap, not filled.
- `handleServeManifest` is not named in REST.
- Rules 8 to 10 cite a test and no code. `ContentType`, `Sizes`, `Render` and `Recolour` are the functions.
- The serving handler sets a stricter Content-Security-Policy (`logoCSP`) on every icon response. Not stated.

## Diagram check

No diagram in the note.

## Required fixes

1. Rule 6.

   Old text:

   ````text
   The serving handler reads `v` and compares it with the stored version before it answers
   ````

   New text:

   ````text
   The serving handler reads `v` and compares it with the stored version to choose the cache header: a match is answered `Cache-Control: public, max-age=31536000, immutable`, anything else `no-cache`. It serves the current file in both cases, with the version as the `ETag`
   ````

2. Tests.

   Old text:

   ````text
   - `backend/internal/domain/siteicon/siteicon_test.go#TestContentTypeAndSizes` and `#TestParseBackground`: named, not read.
   ````

   New text:

   ````text
   - `backend/internal/domain/siteicon/siteicon_test.go#TestParseBackground`: four accepted spellings and ten refused ones, `#fff` among them (read).
   - `backend/internal/domain/siteicon/siteicon_test.go#TestContentTypeAndSizes`: named, not read.
   ````

## Not checked

- No test was run. `ico.go` and the bodies of `renderFilled` and `boxShrink` were not read.
