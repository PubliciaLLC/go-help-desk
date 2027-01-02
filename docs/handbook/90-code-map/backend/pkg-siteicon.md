---
title: "Package siteicon"
type: package
area: code-map
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
owner_area: backend
code_sources:
  - backend/internal/domain/siteicon/**
design_sections:
  - Branding
  - Icon and home screen (#708)
migrations: ["000070"]
openapi_tags: []
aliases: [site icon package, favicon renderer]
---
# Package siteicon

`backend/internal/domain/siteicon`

## Responsibility

The package owns the instance's site icon: the square master image an administrator uploads, and the set of files derived from it (favicons, Apple touch icon, home-screen icons, a maskable icon). It checks the upload's shape, renders the derived files from the master with a background colour, names and sizes the files it serves, and gives the set a version digest that cache-busts the URLs. It does not store anything; the `Store` interface does that, and `siteiconstore` implements it.

**Spec:** `DESIGN.md`, section "Branding" and its sub-section "Icon and home screen (#708)". DESIGN.md wins on conflict. The feature chapter is [[branding-and-site-icon]].

## Imports

- Allowed: `internal/domain/audit` (for the audit entry the store writes with a change), `golang.org/x/image/draw` (the scaler `render.go` uses), and the standard library (`bytes`, `context`, `crypto/sha256`, `encoding/binary`, `encoding/hex`, `errors`, `fmt`, `image`, `image/color`, `image/png`, `strings`, `time`). Measured with `go list`.
- Forbidden: the database and the server. The store is the `Store` interface.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `MinSide`, `MaxSide` | const | The shortest and longest side of the upload: 512 and 4096 pixels. (src: backend/internal/domain/siteicon/siteicon.go#MinSide) (src: backend/internal/domain/siteicon/siteicon.go#MaxSide) |
| `Master` | const | The stored file name of the master image: `master.png`. (src: backend/internal/domain/siteicon/siteicon.go#Master) |
| `Served` | var | The seven files the server hands out, in order. (src: backend/internal/domain/siteicon/siteicon.go#Served) |
| `Icon` | type | The stored icon's metadata. (src: backend/internal/domain/siteicon/siteicon.go#Icon) |
| `Files` | type | A map from file name to bytes. (src: backend/internal/domain/siteicon/siteicon.go#Files) |
| `ContentType` | func | The MIME type of a served file; false for `master.png` and anything else. (src: backend/internal/domain/siteicon/siteicon.go#ContentType) |
| `Sizes` | func | The pixel sizes each served file contains. (src: backend/internal/domain/siteicon/siteicon.go#Sizes) |
| `CheckSide` | func | Refuses a non-square image, or one under `MinSide` or over `MaxSide`. (src: backend/internal/domain/siteicon/siteicon.go#CheckSide) |
| `SizeError` | type | The refusal, with a kind: `NotSquare`, `TooSmall` or `TooLarge`. (src: backend/internal/domain/siteicon/siteicon.go#SizeError) |
| `ParseBackground` | func | Accepts `#rrggbb` in either case and returns it lower-case. (src: backend/internal/domain/siteicon/siteicon.go#ParseBackground) |
| `Version` | func | A digest of the served files, shown as 16 lower-case hex characters. (src: backend/internal/domain/siteicon/siteicon.go#Version) |
| `Store` | interface | `Get`, `File`, `FileSizes`, `Replace`, `Delete` and `Update`; the writes take a function that builds the audit entry. (src: backend/internal/domain/siteicon/siteicon.go#Store) |
| `ErrUnchanged` | var | The icon is already as asked (a recolour to the same background). (src: backend/internal/domain/siteicon/siteicon.go#ErrUnchanged) |
| `ErrInvalidBackground` | var | The background is not `#rrggbb`. (src: backend/internal/domain/siteicon/siteicon.go#ErrInvalidBackground) |
| `MasterFrom` | func | Produces the square RGBA master from a source image, shrinking it in steps for large sources. (src: backend/internal/domain/siteicon/render.go#MasterFrom) |
| `Render` | func | Builds the full `Files` set from a master and a background colour. (src: backend/internal/domain/siteicon/render.go#Render) |
| `Recolour` | func | Rebuilds the files from the stored set with a new background. (src: backend/internal/domain/siteicon/render.go#Recolour) |
| `MaxUploadBytes` | const | 5 MiB, the largest upload accepted (src: backend/internal/domain/siteicon/siteicon.go#MaxUploadBytes). |
| `MasterSide`, `MaskableContent`, `MaskableOffset`, `DefaultBackground` | const | The stored master is always 512 pixels square whatever the upload size; the maskable icon's picture is 410 pixels, centred with offset 51 (80% of 512); the default background is `#ffffff` (src: backend/internal/domain/siteicon/siteicon.go#MasterSide) (src: backend/internal/domain/siteicon/siteicon.go#DefaultBackground). |
| `EncodeICO` | func | Writes the `favicon.ico` container from entries. (src: backend/internal/domain/siteicon/ico.go#EncodeICO) |

## Who calls it

- `internal/server/handler_site_icon.go` calls the parsing, checking, rendering and version functions and the `Store`. The upload, update and delete handlers are `handleUploadSiteIcon`, `handleUpdateSiteIcon` and `handleDeleteSiteIcon`; the served files come from `handleServeSiteIcon`. (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) (src: backend/internal/server/handler_site_icon.go#Server.handleServeSiteIcon)
- `internal/database/siteiconstore` implements `Store`, and `cmd/server/main.go` passes it to the server as an option (`WithSiteIcons`). See [[pkg-database-stores]].

## Rules

1. `CheckSide` refuses an image whose width is not its height, with `NotSquare`. (src: backend/internal/domain/siteicon/siteicon.go#CheckSide)
2. `CheckSide` refuses a square under 512 pixels with `TooSmall`, and one over 4096 pixels with `TooLarge`. (src: backend/internal/domain/siteicon/siteicon.go#CheckSide) (src: backend/internal/domain/siteicon/siteicon.go#MinSide)
3. `ParseBackground` accepts exactly seven characters: a `#` and six hexadecimal digits in either case. It returns the lower-case form. (src: backend/internal/domain/siteicon/siteicon.go#ParseBackground)
4. `Sizes` gives `favicon.ico` 16, 32 and 48 pixels; `favicon-16.png` 16; `favicon-32.png` 32; `apple-touch-icon.png` 180; `icon-192.png` 192; and `icon-512.png` and `icon-maskable-512.png` 512. Any other name gives no sizes. (src: backend/internal/domain/siteicon/siteicon.go#Sizes)
5. `ContentType` answers false for `master.png`, so the master is never served. (src: backend/internal/domain/siteicon/siteicon.go#ContentType)
6. The URLs of served files carry the digest as `?v=`, so a changed icon gets new URLs. The URLs are built in `buildManifest`, `shellHeadBlock` and `siteIconStatusOf`. The serving handler reads `v` and compares it with the stored version to choose the cache header: a match is answered `Cache-Control: public, max-age=31536000, immutable`, anything else `no-cache`. It serves the current file in both cases, with the version as the `ETag` (src: backend/internal/server/handler_site_icon.go#buildManifest) (src: backend/internal/server/handler_site_icon.go#shellHeadBlock) (src: backend/internal/server/handler_site_icon.go#Server.siteIconStatusOf) (src: backend/internal/server/handler_site_icon.go#Server.handleServeSiteIcon). The shell's `?v=` form is pinned by `TestShell_WithAnIcon` (test: backend/internal/server/spa_shell_test.go#TestShell_WithAnIcon).

7. A `Version` digest is 16 lower-case hexadecimal characters, the same for the same files in any map order. Changing any served file changes it; the master is not part of it. (src: backend/internal/domain/siteicon/siteicon.go#Version) (test: backend/internal/domain/siteicon/siteicon_test.go#TestVersion)
8. `ContentType` and `Sizes` give the values of Rules 4 and 5 (test: backend/internal/domain/siteicon/siteicon_test.go#TestContentTypeAndSizes).
9. The home-screen icons are opaque, and the favicons keep a transparent corner while their centre is opaque. (test: backend/internal/domain/siteicon/render_test.go#TestRender_HomeScreenIconsAreOpaque) (test: backend/internal/domain/siteicon/render_test.go#TestRender_FaviconsKeepTransparency)
10. `Recolour` keeps the files that do not depend on the background unchanged and fills the others with the new background. (test: backend/internal/domain/siteicon/render_test.go#TestRecolour)

## Edge cases

1. An upload 511 pixels square: `TooSmall`; 512 is accepted; 4096 is accepted; 4097 is `TooLarge`. (src: backend/internal/domain/siteicon/siteicon.go#CheckSide) (test: backend/internal/domain/siteicon/siteicon_test.go#TestCheckSide)

2. A background of three digits (`#fff`): refused with `ErrInvalidBackground`. (src: backend/internal/domain/siteicon/siteicon.go#ParseBackground) (test: backend/internal/domain/siteicon/siteicon_test.go#TestParseBackground)
3. A recolour to the background already stored: the update handler returns `ErrUnchanged` from its decision step, and the store answers it as "nothing written, no error". (src: backend/internal/domain/siteicon/siteicon.go#ErrUnchanged) (src: backend/internal/server/handler_site_icon.go#Server.handleUpdateSiteIcon) (test: backend/internal/database/siteiconstore/siteiconstore_test.go#TestUpdate)

## Flows

Not applicable: the package holds rendering and checking functions and the `Store` interface. The write path is the handler's upload and the store's `Replace`, not traced in this note.

## Interfaces

### REST

The handlers are in `internal/server/handler_site_icon.go`: `handleGetSiteIcon`, `handleUploadSiteIcon`, `handleUpdateSiteIcon`, `handleDeleteSiteIcon`, and `handleServeSiteIcon` for the served files (src: backend/internal/server/handler_site_icon.go#Server.handleGetSiteIcon). The route table and OpenAPI tag were not read for this note. See [[branding-and-site-icon]].

### MCP tools

Not applicable.

### UI

Not applicable here; the admin screen is in [[branding-and-site-icon]].

## Configuration

Not applicable: the package reads no settings or environment variables.

## Events and audit

Each write takes a function that builds the audit entry for the store to write in the same transaction (`Store.Replace`, `Store.Delete`, `Store.Update`). The audit action names are in [[data-audit]].

## Security notes

- The served files are generated from the master by `Render`, not copied from the upload. (src: backend/internal/domain/siteicon/render.go#Render)
- The master is never served (Rule 5).

## Tests that pin it

- `backend/internal/domain/siteicon/siteicon_test.go#TestVersion`: the digest shape, determinism, and the change and master rules (read).
- `backend/internal/domain/siteicon/siteicon_test.go#TestCheckSide`: the refusal kinds (read in part: the `SizeError` kind is compared).
- `backend/internal/domain/siteicon/siteicon_test.go#TestParseBackground`: four accepted spellings and ten refused ones, `#fff` among them (read).
- `backend/internal/domain/siteicon/siteicon_test.go#TestContentTypeAndSizes`: named, not read.
- `backend/internal/domain/siteicon/render_test.go#TestRender_HomeScreenIconsAreOpaque`, `#TestRender_FaviconsKeepTransparency`, `#TestRecolour`: read in part.
- `backend/internal/domain/siteicon/render_test.go#TestRender_Dimensions`, `#TestRender_NoFringe`, `#TestRender_SameMasterSameOutput`, `#TestRender_MaskableSafeZone`: named, not read.
- `backend/internal/domain/siteicon/ico_test.go` and `render_budget_test.go`: the ICO encoding and the memory budget of the master (not read).

## Rebuild checklist

- [ ] C1 the icon table and its file blobs are in [[data-instance-and-misc]] (not re-listed here)
- [ ] C2 routes: see [[branding-and-site-icon]]
- [ ] C3 n/a: no MCP tools
- [ ] C4 n/a: no settings read here
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 audit entries named in [[data-audit]]
- [ ] C7 n/a: no pages here
- [ ] C8 pinning tests named (bodies read for two; the rest named)
- [ ] C9 n/a: no ADR
- [ ] C10 open questions flagged
- [ ] C11 sizes, limits, background format and digest are stated here
- [ ] A rebuild produces the seven served files at the sizes of Rule 4, from a square master of 512 to 4096 pixels.

## Open questions

> [!question] Several rules here are read from function bodies, and the test names that cover them were not all read. Those rules are marked; a reviewer should read `siteicon_test.go` and `render_test.go` before the note moves past draft.
