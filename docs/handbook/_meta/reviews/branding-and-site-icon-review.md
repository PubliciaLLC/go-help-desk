---
title: "Review: branding-and-site-icon"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: branding-and-site-icon

Accuracy review of [[branding-and-site-icon]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run (another agent holds the shared database); test bodies were read. The upload order, the caching rules and the store were traced in the code, statement by statement.

## Verdict

**PASS WITH FIXES.** 40 claims checked: 0 wrong, 3 imprecise, 0 unverifiable.

The upload validation (both uploads), the caching rules, the storage transaction and the route guards are all as the note says. The three fixes are omissions that a rebuilder would trip on: the exact text of the shell block, the ICO directory entry, and one edge case whose cited test shows the reverse order.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Site name trimmed, default "Go Help Desk"; home name falls back to the site name; an unset key is not an error (rule 1) | TRUE | `admin/service.go#Service.SiteNames`: `ErrSettingNotFound` reads as `""` with no error; `errors.Join` of the two read errors. `DefaultSiteName = "Go Help Desk"`. | none |
| 2 | `site_short_name`: string only, at most 30 runes after trimming, no control, `Cf`, `Zl`, `Zp`; else `400 invalid_site_short_name`; empty valid (rule 2) | TRUE | `ValidSiteShortName` (`utf8.RuneCountInString` on the trimmed value; `unicode.IsControl` or `unicode.In(r, Cf, Zl, Zp)`); `handleUpdateSettings` refuses an `unmarshalSetting` failure with the same code. | none |
| 3 | Both names are session-written; the `PATCH` carries `DenyMachineCredentials` (rule 3) | TRUE | `admin/settings.go` line 614: `KeySiteName: session, KeySiteShortName: session`; `routes.go`: `r.With(authmw.DenyMachineCredentials).Patch("/", ...)`. | none |
| 4 | `site_name_too_long_for_email` only when a template is newly over the cap (rule 4) | TRUE | `refuseSiteNameTooLongForEmail`: `was[o.Name]` built with the current name; refused only for `!was[o.Name]`. | none |
| 5 | Logo: field `logo`; body cap `2 << 20` + 4096; `invalid_form`, `missing_field`, `file_too_large` (rule 5) | TRUE | `handleUploadLogo`: `MaxBytesReader(logoMaxBytes+4096)`, `ParseMultipartForm`, `FormFile("logo")`, `len(data) > logoMaxBytes`. | none |
| 6 | Format by magic bytes only; SVG is `invalid_type` (rule 6) | TRUE | `detectLogoType`: `89 50 4E 47`, `FF D8 FF`, `GIF87a`/`GIF89a`; message as quoted. | none |
| 7 | Decode budget `25 << 20` pixels and `100 << 20` bytes from the header; unreadable JPEG header refused; four slots (rule 7) | TRUE | `handler_attachments.go`: `maxImagePixels = 25 << 20`, `maxDecodedBytes = 100 << 20`, `decodedSizeWithin` (the `jpeg` case returns an error when `jpegDecodeBytes` fails), `imageWork = make(chan struct{}, 4)`. `resizeRasterLogo` checks the budget before it takes a slot. | none |
| 8 | Nearest-neighbour fit inside 320 × 64, never enlarged, re-encoded as PNG (rule 8) | TRUE | `fitWithin` returns the source size when it fits; `resizeRasterLogo` samples `src.At(x*srcW/dstW, ...)` and `png.Encode`. | none |
| 9 | Success path: mkdir 0755, delete `logo.png` and `logo.svg`, write 0644, `site_logo_url = /api/v1/logo?v=<unix seconds>`, `200 {"url"}`; error codes (rule 9) | TRUE | `handleUploadLogo`, `deleteLogoFile`. | none |
| 10 | Every refusal comes before `deleteLogoFile` (rule 10) | TRUE | Order in `handleUploadLogo`; the `MkdirAll` failure is also before it. | none |
| 11 | `DELETE` logo: `204` always (rule 11) | TRUE | `handleDeleteLogo`; a settings write failure is `500 settings_error` (in the note's error list). | none |
| 12 | `GET /logo`: `image/png`, `Cache-Control: public, max-age=300`, `logoCSP`, no ETag, PNG only, plain-text 404 (rule 12) | TRUE | `handleServeLogo`: one entry `{"png", "image/png"}`; `http.NotFound`. | none |
| 13 | `site_logo_url` is server-kept (rule 13) | TRUE | `settings.go` line 607: `KeySiteLogoURL: server`. | none |
| 14 | `logo_url` shape rule (rule 14) | TRUE | `Service.SiteLogoURL`: `CutPrefix(v, "/api/v1/logo")`, rest empty or starting `?`, no byte `< 0x20`, `0x7f` or backslash. | none |
| 15 | Icon upload: nine checks in order (rule 15) | TRUE | `handleUploadSiteIcon`, in order: `MaxBytesReader(MaxUploadBytes + 1<<20)` and `ParseMultipartForm` (`MaxBytesError` to `file_too_large`, else `invalid_form`); `FormFile("icon")`; non-empty `background` through `ParseBackground`; `len(data) > MaxUploadBytes`; `detectLogoType`; `image.DecodeConfig`; `CheckSide`; `decodedSizeWithin`; `renderIcon`. `MaxUploadBytes = 5 << 20`. `+` binds looser than `<<` in Go, so the cap is 5 MiB + 1 MiB as the note says. | none |
| 16 | Shape: square first, then under 512, then over 4096; no tolerance (rule 16) | TRUE | `siteicon.CheckSide` switch order; `MinSide = 512`, `MaxSide = 4096`; the three messages in the handler. | none |
| 17 | Decoded size differing from the header is `invalid_image` (rule 17) | TRUE | `renderIcon` compares `src.Bounds()` with `cfg` and returns it as `decodeErr`. | none |
| 18 | Background: sent, else stored, else `#ffffff`; stored lower case (rule 18) | TRUE | `Server.iconBackground`; `ParseBackground` returns `strings.ToLower(s)`. | none |
| 19 | The slot is returned before the store is touched (rule 19) | TRUE | `renderIcon` defers the release and returns before `siteIcons.Replace` is called. | none |
| 20 | Master: copy at 512; over 2048 box-averaged by a whole factor to at most 1024, then Catmull-Rom (rule 20) | TRUE | `MasterFrom`: `bigScale = 2048`, `bigStep = 1024`, factor `(side+1023)/1024`. | none |
| 21 | Eight files, their sizes, the maskable 410 at offset 51, best compression (rule 21) | TRUE | `Render`, `renderFilled`; `MaskableContent = 410`, `MaskableOffset = (512-410)/2 = 51`; `png.BestCompression`. | none |
| 22 | ICO layout (rule 22) | IMPRECISE (omission) | `EncodeICO`: the header is three little-endian `uint16` (0, 1, count). Each entry is width byte, height byte, colour count 0, reserved 0, then `uint16` planes = 1, `uint16` bits = 32, `uint32` length, `uint32` offset, all little-endian; the first offset is `6 + 16 × count`. The note leaves out the two zero bytes, planes = 1, the byte order and the first offset, and that an empty list is refused. `TestEncodeICO_Format` would not pass from the note alone. | See fix 2. |
| 23 | Version digest (rule 23) | TRUE | `siteicon.Version`: for each `Served` name, name, `0x00`, `sha256(file)`; first 16 hex. | none |
| 24 | `Replace`: row lock, upsert row and eight files, entry, one transaction; `checkSet`; `dbretry.Do` (rule 24) | TRUE | `Store.Replace`, `checkSet`, `Store.inTx`; `site_icon.sql` line 14 is `LockSiteIcon ... FOR UPDATE`. The entry is built after the write, from the row the lock read. With no row yet, the lock holds nothing. | none |
| 25 | `PATCH` icon: strict body, `invalid_background`, `404 no_icon`, same colour writes nothing, only changed files written (rule 25) | TRUE | `handleUpdateSiteIcon` (`decodeJSON`, raw `background`, `ParseBackground`); `Store.Update` returns `found` true and no error on `ErrUnchanged`; `write` skips a file whose bytes equal the stored ones; `Recolour` carries `master.png` and the three transparent files over. | none |
| 26 | `DELETE` icon: `204` with or without an icon (rule 27) | TRUE | `Store.Delete`, `handleDeleteSiteIcon`; `site_icon_files.icon_id ... ON DELETE CASCADE` (migration 000070 line 18). | none |
| 27 | Status body, and the not-set body (rule 28) | TRUE | `siteIconStatus`, `siteIconStatusOf`: `none` has `Background: "#ffffff"`, `Files: []`, `UpdatedAt` nil; `time.RFC3339` in UTC. | none |
| 28 | Unknown or `master.png` name is a plain-text 404; store fault is `500 storage_error` (rule 29) | TRUE | `handleServeSiteIcon`; `siteicon.ContentType` has no case for `master.png`. | none |
| 29 | Icon caching: `ETag: "<version>"`; `public, max-age=31536000, immutable` when `v` equals the version, else `no-cache`; `If-None-Match` weak, list or `*` is `304` (rule 30) | TRUE | `handleServeSiteIcon`, `etagMatches`. The `304` carries the same `Cache-Control`, `ETag` and policy headers. | none |
| 30 | Manifest: field order, type, `no-cache`, ETag of 16 hex of the body's SHA-256 (rule 31) | TRUE | `webManifest` struct order; `handleServeManifest`. | none |
| 31 | Manifest with and without an icon (rule 32) | TRUE | `buildManifest`; `ThemeColor` is `omitempty`. | none |
| 32 | Shell split and when it is served unchanged (rule 33) | TRUE | `splitShell`: either marker missing, counted more than once, or close before open gives `nil`; `NewSPAHandler` splits only when `head != nil`. | none |
| 33 | Which responses are the shell; `/index.html` is `200`; four prefixes are 404 (rule 34) | TRUE | `SPAHandler.ServeHTTP`, `serveShell`. | none |
| 34 | The block's lines (rule 35) | IMPRECISE (omission) | The lines and their order are right (`shellHeadBlock`). Not stated: the block begins with the line `<!-- ghd:head -->` and ends with `    <!-- /ghd:head -->`, so the markers are served again; every tag line is indented four spaces; lines are joined with `\n`. The rebuild checklist asks for "the exact block of rule 35", and the rule does not give it. | See fix 1. |
| 35 | 750 ms shared deadline; the test pins only "given up on within 3 seconds" (rule 36) | TRUE | `shellHeadTimeout = 750 * time.Millisecond`; `Server.ShellHead`; `spa_shell_limits_test.go` line 90 asserts under 3 seconds. | none |
| 36 | Admin routes: `RequireRole(admin)`, `RequireMFA`, `RequireResource(settings)`; icon `GET` open to a key; five writes `DenyMachineCredentials` (rule 39) | TRUE | `routes.go#adminRouter` lines 197 to 198 and the `/settings` route block; `TestIconRoutes_RefuseKeys` read: `403 session_required` for the icon and logo writes. | none |
| 37 | Edge case 8: `#ABCDEF` after `#abcdef` is stored writes nothing | IMPRECISE (citation) | True by code (the colour is lower-cased before it is compared). The cited test does the reverse: it sends `#ABCDEF` over `#112233` (a real change, one more entry, stored as `#abcdef`), then sends `#abcdef` and asserts no new entry. | See fix 3. |
| 38 | Audit: three actions, their `before` and `after`, entity id (Events and audit) | TRUE | `iconEntry`, `iconFacts`, the upload's `after["icon_source_size"]`; `settingEntityID` is `uuid.NewSHA1(uuid.NameSpaceOID, "setting:"+key)`; `audit.go` allow-list holds `iconsha256`, `iconsourcesize`, `iconbackground`, `iconversion`. | none |
| 39 | Logo writes are not audited (Events and audit) | TRUE | `Service.SetString` calls `store.Set` only. | none |
| 40 | Capability cells (Interfaces) | TRUE | `capability/table.go`: `PublicSite` yes for all six; `AdminSettingsRead` admin yes; `AdminSettingsWrite` admin session only. `routes.go` maps the ten routes as listed. The rows are built in `buildTable`; the note cites the variable `table`, which holds its result. | none |

Claims 22, 34 and 37 are the three imprecise ones.

## Diagrams

1. Icon upload sequence: matches `handleUploadSiteIcon` and `Store.Replace`. One detail: `iconBackground` reads the stored icon (one `Get`) before the slot is taken, which the diagram does not show. Minor.
2. Page load sequence: matches `SPAHandler.serveShell` and `Server.ShellHead`.

## Gaps a rebuilder would have to guess

1. The exact shell block (claim 34).
2. The ICO entry layout (claim 22).
3. Without a store, the icon `PATCH` still validates its body first: a bad colour is `400 invalid_background`, not `500` (rule 37 reads as if the `500` always wins).
4. The `304` answers of the icon and the manifest carry the caching headers and no body; a full icon answer sets `Content-Length`.
5. `GET /api/v1/admin/settings/icon` answers `500 storage_error` when the store read fails.
6. `ListSiteIconFileSizes` leaves `master.png` out, so `files[].bytes` never counts it.
7. The first upload: `LockSiteIcon` finds no row and locks nothing, so two first uploads are serialised only by the upsert.

## Open questions in the note

All four are real. The two DESIGN passages were found as quoted: "available to an API key with the settings scope, and not audited, like the site name" and "administrators, or a key or client with the settings scope, like the logo". The code refuses a machine credential on all five writes. The double `?v=` is at `IdentitySection.tsx` line 166.

## Required fixes

1. Rule 35, add: "The block starts with the line `<!-- ghd:head -->` and ends with the line `<!-- /ghd:head -->`, so the served page keeps both markers. Every line between them, and the closing marker, is indented four spaces. The lines are joined with a line feed."
2. Rule 22, old: "one 16-byte directory entry per image (side as one byte, 32 bits per pixel, length, offset)" -> new: "one 16-byte directory entry per image (width byte, height byte, a zero colour count, a zero reserved byte, planes 1 and 32 bits per pixel as 16-bit numbers, then the PNG's length and its offset as 32-bit numbers; every number little-endian; the first offset is 6 + 16 × count)". Add: "An empty list is refused."
3. Edge case 8, old: "A background change to the same colour in another case (`#ABCDEF` after `#abcdef` is stored)" -> new: "A background sent in upper case is stored in lower case (`#ABCDEF` becomes `#abcdef`), so sending `#abcdef` next is the same colour".

## What I could not check

- No database-backed test was run. The claims that rest on them (edge cases 3, 4, 6, 7, 9, 10, 11) were checked by reading the test bodies and the handler.
- The frontend beyond the lines named: the 30-character counter, the `accept` list, the five-minute stale time, the checkerboard and the route guard were read; the rest of the two sections was not.
