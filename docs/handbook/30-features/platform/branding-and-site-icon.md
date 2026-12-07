---
title: Branding and site icon
type: chapter
area: features
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/domain/siteicon/**
  - backend/internal/server/handler_site_icon.go
  - backend/internal/server/handler_logo.go
  - backend/internal/server/spa.go
  - backend/internal/database/siteiconstore/**
  - backend/queries/site_icon.sql
  - backend/internal/database/migrations/000070_site_icon.up.sql
  - backend/internal/database/migrations/000070_site_icon.down.sql
  - frontend/src/pages/admin/settings/BrandingSettingsPage.tsx
  - frontend/src/pages/admin/settings/sections/IconSection.tsx
  - frontend/src/pages/admin/settings/sections/IdentitySection.tsx
  - frontend/src/hooks/useSiteBranding.ts
  - frontend/src/lib/branding.ts
design_sections:
  - Branding
  - Icon and home screen (#708)
migrations: ["000003", "000070"]
openapi_tags: ["Site", "Admin: Settings"]
aliases: [branding, site icon, logo, web manifest, home screen name]
---
# Branding and site icon

Branding is how an instance names and marks itself: the site name, the logo in the sidebar, the
icon in the browser tab and on a phone's home screen, and the name under that icon. An
administrator sets all four on **Admin → System → Branding**. Every visitor, signed in or not,
receives them: the sidebar and the login page read the public site config, and the Go server
writes the page title and the icon links into the app shell on each request.

**Spec:** `DESIGN.md`, sections "Branding" and "Icon and home screen (#708)". This note maps the
spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the site name and home screen name settings as branding reads them; the logo upload, delete
and serve routes; the site icon (upload, background colour, delete, status, the seven served
files); the web manifest; the per-request rewrite of the app shell's head; `GET /api/v1/site` as
the branding source for the sidebar and login page; the Branding settings page.

Out: the settings PATCH as a whole and its draft page shell ([[settings]],
[[settings-shell-and-drafts]]); the guest fields of `GET /api/v1/site` ([[guest-access]]); the
site-wide Content-Security-Policy and other headers ([[headers-and-csp]]); the decode budget for
every uploaded image ([[attachment-upload-and-storage]]); the theme script `theme-init.js` and
the light or dark theme ([[appearance-dark-mode]], [[theme-and-no-flash]]).

## Concepts

- **Site name**: the `site_name` setting; the product name in the sidebar header, the browser
  tab and the manifest. Defaults to "Go Help Desk". See [[settings-keys#site_name]].
- **Home screen name**: the `site_short_name` setting; the name a phone prints under an installed
  icon. Empty means "use the site name". See [[settings-keys#site_short_name]].
- **Logo**: a PNG file on disk at `ATTACHMENT_DIR/site/logo.png`, shown in the sidebar instead of
  the site name. Its URL is the server-kept setting [[settings-keys#site_logo_url]].
- **Site icon**: one square image an administrator uploads, kept in the database as a 512 px
  master plus seven generated files.
- **Served file**: one of the seven generated icon files a browser may fetch. The master is
  stored but never served.
- **Version**: a 16-hex-character digest of the seven served files. It goes into every icon URL
  as `?v=` and is the icon routes' ETag.
- **Background colour**: `#rrggbb`, default `#ffffff`. It fills the transparent parts of the four
  home screen files and is the manifest's `background_color` and `theme_color`.
- **Shell head**: the region of `index.html` between `<!-- ghd:head -->` and
  `<!-- /ghd:head -->`, which the server replaces on every response that serves the shell.
- **Machine credential**: an API key or OAuth client ([[glossary#Machine credential]]).

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `site_icon` | one row (`id` is always `TRUE`): `background`, `version`, `source_size`, `source_sha256`, `updated_at`; read by the shell, the manifest, the icon routes and the admin status; written by upload, background change and delete | [[data-instance-and-misc#site_icon]] |
| `site_icon_files` | one row per stored file (`name`, `data`), eight names: `master.png` and the seven served files; `icon_id` references `site_icon (id) ON DELETE CASCADE` | [[data-instance-and-misc#site_icon_files]] |
| `settings` | reads `site_name`, `site_short_name`, `site_logo_url`; the logo upload and delete write `site_logo_url` | [[data-instance-and-misc#settings]] |
| `audit_log` | the three icon writes add one entry each, in the same transaction | [[data-audit#audit_log]] |

The logo image is not in the database. It is the file `ATTACHMENT_DIR/site/logo.png`, so a
database backup does not carry it; the attachments volume does
(src: backend/internal/server/handler_logo.go#Server.handleUploadLogo). The icon is kept in the database
so that the background can be re-applied to the stored master, the audit entry commits with the
change, every replica serves the same bytes, and `pg_dump` carries it
(spec: DESIGN.md, section "Icon and home screen (#708)").

Migration 000070 creates both icon tables empty. Its down step drops `site_icon_files`, then
`site_icon`, and leaves the `site_short_name` settings row
(src: backend/internal/database/migrations/000070_site_icon.up.sql:4)
(src: backend/internal/database/migrations/000070_site_icon.down.sql:5). The table CHECKs
(`background ~ '^#[0-9a-f]{6}$'`, `version ~ '^[0-9a-f]{16}$'`, `source_size BETWEEN 512 AND 4096`,
`source_sha256 ~ '^[0-9a-f]{64}$'`, `name IN (...)` of the eight names) are listed in the data note.

## Rules

### Site name and home screen name

1. The site name is the trimmed `site_name`; unset, blank or unreadable reads as "Go Help Desk". The home screen name is the trimmed `site_short_name`, or the site name when that is empty. `SiteNames` returns both and an error for the caller to log; an unset key is not an error. (src: backend/internal/domain/admin/service.go#Service.SiteNames) (src: backend/internal/domain/admin/service.go#DefaultSiteName) (spec: DESIGN.md, section "Branding")
2. `PATCH /admin/settings` accepts `site_short_name` only as a string of at most 30 characters (runes, counted after trimming) with no control character and no Unicode format, line-separator or paragraph-separator character; anything else, including a number, a boolean or null, is `400 invalid_site_short_name`. Empty is valid. (src: backend/internal/domain/admin/service.go#ValidSiteShortName) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_site_icon_test.go#TestUpdateSettings_SiteShortName)
3. Both names are session-written settings: a machine credential cannot change them, because `PATCH /admin/settings` carries `DenyMachineCredentials`. The name refusal in rule 2 runs inside the handler, after that guard. (src: backend/internal/domain/admin/settings.go#settingPolicy) (src: backend/internal/server/routes.go#Server.adminRouter) (test: backend/internal/server/handler_site_icon_test.go#TestUpdateSettings_SiteShortName)

> [!question] DESIGN.md says the home screen name is "available to an API key with the settings scope". The code refuses every settings write by a machine credential (`403`), and the test asserts it. The code wins here; DESIGN's sentence predates the 1.3.0 hardening.

4. A `site_name` change is refused `400 site_name_too_long_for_email` when, with the new name, a stored email template's HTML part would newly exceed the 100 KiB cap. (src: backend/internal/server/handler_admin_email_templates.go#Server.refuseSiteNameTooLongForEmail)

### Logo

5. The logo upload is `POST /api/v1/admin/settings/logo`, multipart, file field `logo`. The request body is capped at 2 MB plus 4,096 bytes (`2 << 20` + 4096); over the cap, or not multipart, is `400 invalid_form`. A missing `logo` field is `400 missing_field`. A file over 2,097,152 bytes that fits under the body cap is `400 file_too_large`. (src: backend/internal/server/handler_logo.go#Server.handleUploadLogo) (src: backend/internal/server/handler_logo.go#logoMaxBytes) (spec: DESIGN.md, section "Branding")
6. The format is judged from the first bytes only: PNG (`89 50 4E 47`), JPEG (`FF D8 FF`) or GIF (`GIF87a`, `GIF89a`). The file name and the declared part type are ignored. Anything else, SVG included, is `400 invalid_type` "unsupported file type: must be PNG, JPG, or GIF". (src: backend/internal/server/handler_logo.go#detectLogoType) (test: backend/internal/server/handler_logo_svg_test.go#TestUploadLogo_RefusesSVG) (test: backend/internal/server/handler_logo_svg_test.go#TestUploadLogo_JudgesContentNotTheFilename)
7. Before decoding, the logo is held to the decode budget every uploaded image has: at most `25 << 20` pixels and `100 << 20` bytes of decoded image, judged from the header; a JPEG whose header cannot be parsed is refused. A refusal, or a decode failure, is `400 invalid_image`. Decoding runs inside the process-wide limit of four images at once (`imageWork`). (src: backend/internal/server/handler_logo.go#resizeRasterLogo) (src: backend/internal/server/handler_attachments.go#decodedSizeWithin) (src: backend/internal/server/handler_attachments.go#imageWork) (test: backend/internal/server/image_bomb_test.go#TestResizeRasterLogo_RefusesADecompressionBomb)
8. The decoded logo (a GIF's first frame) is scaled with nearest-neighbour sampling to fit inside 320 × 64 pixels, keeping its aspect ratio, and re-encoded as PNG. An image that already fits is not enlarged; it is only re-encoded. EXIF orientation is not applied. (src: backend/internal/server/handler_logo.go#fitWithin) (src: backend/internal/server/handler_logo.go#resizeRasterLogo) (spec: DESIGN.md, section "Branding")

> [!question] No test pins the 320 × 64 fit, the nearest-neighbour scale or the "not enlarged" case.

9. On success the server creates `ATTACHMENT_DIR/site` (mode 0755), deletes any existing `logo.png` and `logo.svg`, writes `logo.png` (mode 0644), stores `site_logo_url = "/api/v1/logo?v=<unix seconds>"` and answers `200 {"url": "<that URL>"}`. A directory or write failure is `500 storage_error`; a settings write failure is `500 settings_error`. (src: backend/internal/server/handler_logo.go#Server.handleUploadLogo) (src: backend/internal/server/handler_logo.go#deleteLogoFile)
10. A refused upload leaves the stored logo and its URL as they were, because every refusal comes before `deleteLogoFile`. (test: backend/internal/server/handler_logo_svg_test.go#TestUploadLogo_RefusedSVGLeavesAnExistingPNGLogoAlone)
11. `DELETE /api/v1/admin/settings/logo` removes `logo.png` and `logo.svg` (a missing file is not an error), sets `site_logo_url` to `""` and answers `204`, also when there was no logo. (src: backend/internal/server/handler_logo.go#Server.handleDeleteLogo)
12. `GET /api/v1/logo` is public. It serves `ATTACHMENT_DIR/site/logo.png` as `image/png` with `Cache-Control: public, max-age=300` and the sandboxed logo policy (`logoCSP`). It never serves an SVG: a `logo.svg` left by an older release is ignored and the route answers a plain-text `404`. It sets no ETag. (src: backend/internal/server/handler_logo.go#Server.handleServeLogo) (src: backend/internal/server/security_headers.go#logoCSP) (spec: DESIGN.md, section "Branding")
13. `site_logo_url` is server-kept: `PATCH /admin/settings` refuses it `400 readonly_setting` whatever its value, and the settings dump hides it. (src: backend/internal/domain/admin/settings.go#settingPolicy) (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_SiteLogoURLIsReadonly)
14. `GET /api/v1/site` reports `logo_url` only when the stored value is exactly `/api/v1/logo`, or `/api/v1/logo?` followed by anything, and the whole value holds no byte below 0x20, no DEL and no backslash; any other stored value reads as `""`. (src: backend/internal/domain/admin/service.go#Service.SiteLogoURL) (test: backend/internal/domain/admin/site_logo_test.go#TestSite_LogoURLOnlyIfSameSitePath)

### Site icon: the upload

15. The icon upload is `POST /api/v1/admin/settings/icon`, multipart, file field `icon`, optional field `background`. The checks run in this order and the first failure ends the request with nothing stored and nothing audited: (1) the body cap of 5 MiB + 1 MiB and multipart parsing (`MaxBytesError` → `400 file_too_large` "The file is larger than 5 MB."; other parse failure → `400 invalid_form`); (2) the `icon` field (`400 missing_field`); (3) a non-empty `background` that is not `#rrggbb` (`400 invalid_background`); (4) the file over 5,242,880 bytes (`400 file_too_large`); (5) the format by its first bytes, as for the logo (`400 invalid_type`); (6) the header (`image.DecodeConfig` failure → `400 invalid_image`); (7) the shape: not square, then under 512, then over 4096 (`icon_not_square`, `icon_too_small`, `icon_too_large`); (8) the decode budget (`400 invalid_image`); (9) the decode (`400 invalid_image`). (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) (src: backend/internal/domain/siteicon/siteicon.go#MaxUploadBytes) (test: backend/internal/server/handler_site_icon_test.go#TestUploadSiteIcon_Refusals) (spec: DESIGN.md, section "Icon and home screen (#708)")
16. The shape rule has no tolerance: width must equal height, from 512 to 4096 pixels inclusive. Each shape refusal names what it saw, for example "The image is 1200 × 800 pixels. The icon must be square: crop it to the same width and height and upload it again." (src: backend/internal/domain/siteicon/siteicon.go#CheckSide) (test: backend/internal/domain/siteicon/siteicon_test.go#TestCheckSide) (test: backend/internal/server/handler_site_icon_test.go#TestUploadSiteIcon_Refusals)
17. A file whose decoded size differs from what its header said is `400 invalid_image`. A GIF contributes its first frame. (src: backend/internal/server/handler_site_icon.go#renderIcon) (test: backend/internal/server/handler_site_icon_test.go#TestUploadSiteIcon_JPEGAndGIF)
18. The background of a new icon is the one sent, else the stored icon's, else `#ffffff`. A sent background is stored in lower case. (src: backend/internal/server/handler_site_icon.go#Server.iconBackground) (src: backend/internal/domain/siteicon/siteicon.go#ParseBackground) (test: backend/internal/server/handler_site_icon_test.go#TestUploadSiteIcon_Background)
19. The upload holds one `imageWork` slot while it decodes and renders and gives it back before it touches the store, so an upload never waits for the row lock while holding a slot. (src: backend/internal/server/handler_site_icon.go#renderIcon)

### Site icon: what is made from it

20. The decoded image becomes a 512 × 512 master (`*image.RGBA`, premultiplied alpha). A source of exactly 512 is copied. A source over 2048 on a side is first box-averaged by a whole factor to at most 1024, then scaled with Catmull-Rom; any other size is scaled with Catmull-Rom directly. EXIF orientation and colour profiles are not read. (src: backend/internal/domain/siteicon/render.go#MasterFrom) (test: backend/internal/domain/siteicon/render_test.go#TestMasterFrom_ExactSizeIsCopiedNotResampled) (test: backend/internal/domain/siteicon/render_budget_test.go#TestMasterFrom_LargeSourceStaysWithinBudget)
21. Eight files are made from the master, each a fresh PNG at the best compression: `master.png` (512, stored only), `favicon.ico` (16, 32 and 48 as three PNGs in one ICO), `favicon-16.png`, `favicon-32.png` (transparency kept), and four filled with the background: `apple-touch-icon.png` (180), `icon-192.png` (192), `icon-512.png` (512), `icon-maskable-512.png` (512, the master scaled to 410 × 410 and centred at offset 51 on a 512 square of the background). (src: backend/internal/domain/siteicon/render.go#Render) (src: backend/internal/domain/siteicon/siteicon.go#Served) (test: backend/internal/domain/siteicon/render_test.go#TestRender_Dimensions) (test: backend/internal/domain/siteicon/render_test.go#TestRender_MaskableSafeZone) (spec: DESIGN.md, section "Icon and home screen (#708)")
22. The ICO is written by hand: a 6-byte header (reserved 0, type 1, count, each a 16-bit little-endian number), one 16-byte directory entry per image (width byte, height byte, a zero colour count, a zero reserved byte, planes 1 and 32 bits per pixel as 16-bit numbers, then the PNG's length and its offset as 32-bit numbers; every number little-endian; the first offset is 6 + 16 × count), then the PNGs. An empty list is refused. A side outside 1 to 255, or a payload that is not a PNG of the side it claims, is refused. (src: backend/internal/domain/siteicon/ico.go#EncodeICO) (test: backend/internal/domain/siteicon/ico_test.go#TestEncodeICO_Format) (test: backend/internal/domain/siteicon/ico_test.go#TestEncodeICO_Refusals)
23. The version is the first 16 hex characters of SHA-256 over, for each of the seven served names in `Served` order, the name, a zero byte and the SHA-256 of that file. The master is left out. A missing served file counts as empty. (src: backend/internal/domain/siteicon/siteicon.go#Version) (test: backend/internal/domain/siteicon/siteicon_test.go#TestVersion)

### Site icon: storage, background change, delete

24. `Replace` locks the `site_icon` row (`SELECT ... FOR UPDATE`), builds the audit entry from what it found, upserts the row and all eight files, and writes the entry, in one transaction; it refuses a set that is not exactly the eight names, each non-empty. With no row yet, `LockSiteIcon` locks nothing, so two first uploads are serialised only by the upsert. The production store retries the whole transaction when Postgres aborts it to break a lock cycle (`dbretry.Do`). (src: backend/internal/database/siteiconstore/siteiconstore.go#Store.Replace) (src: backend/internal/database/siteiconstore/siteiconstore.go#checkSet) (src: backend/internal/database/siteiconstore/siteiconstore.go#Store.inTx) (src: backend/queries/site_icon.sql:14)
25. `PATCH /api/v1/admin/settings/icon` takes `{"background": "#rrggbb"}` through the strict JSON body reader. A missing, null, non-string or malformed value is `400 invalid_background`. With no icon stored it is `404 no_icon`. A colour equal to the stored one (compared after lower-casing) answers `200` with the status and writes nothing. The body is checked before the store is looked at, so without a store a bad colour is still `400 invalid_background`. Otherwise it re-makes the four filled files from the stored master under the row lock, carries the master and the three transparent files over byte for byte, writes only the changed files, and records the entry. (src: backend/internal/server/handler_site_icon.go#Server.handleUpdateSiteIcon) (src: backend/internal/domain/siteicon/render.go#Recolour) (src: backend/internal/database/siteiconstore/siteiconstore.go#Store.Update) (test: backend/internal/server/handler_site_icon_test.go#TestUpdateSiteIconBackground)
26. A background change takes its `imageWork` slot while it holds the row lock; that cannot deadlock because no slot holder ever waits for the row lock (rule 19). (src: backend/internal/server/handler_site_icon.go#withImageSlot) (src: backend/internal/server/handler_site_icon.go#Server.handleUpdateSiteIcon)
27. `DELETE /api/v1/admin/settings/icon` answers `204` whether or not an icon was stored. With one, it deletes the row (the files go by `ON DELETE CASCADE`) and writes the entry in one transaction; with none it writes nothing. (src: backend/internal/database/siteiconstore/siteiconstore.go#Store.Delete) (test: backend/internal/server/handler_site_icon_test.go#TestDeleteSiteIcon)
28. `GET /api/v1/admin/settings/icon` answers `{set, background, version, source_size, updated_at, files}`. With no icon: `{"set": false, "background": "#ffffff", "version": "", "source_size": 0, "updated_at": null, "files": []}`. With one, `updated_at` is RFC 3339 in UTC and `files` lists the seven served files in `Served` order, each `{name, url, sizes, bytes}` with `url` = `/api/v1/branding/icons/<name>?v=<version>`. The `bytes` come from a query that leaves out `master.png`, so the master's size is not reported. A store read error on this `GET` is `500 storage_error` (`reading the icon`). `POST` and `PATCH` answer the same body. (src: backend/internal/server/handler_site_icon.go#Server.siteIconStatusOf) (test: backend/internal/server/handler_site_icon_test.go#TestGetSiteIcon_NotSet) (test: backend/internal/server/handler_site_icon_test.go#TestUploadSiteIcon_PNG1024)

### Site icon: the public files and the manifest

29. `GET /api/v1/branding/icons/{file}` is public. A name that is not one of the seven served names (`master.png` included) is a plain-text `404`; so is every name while no icon is stored. A store read error is `500 storage_error`. (src: backend/internal/server/handler_site_icon.go#Server.handleServeSiteIcon) (src: backend/internal/domain/siteicon/siteicon.go#ContentType) (test: backend/internal/server/handler_site_icon_test.go#TestSiteIconRoutes_Unknown) (test: backend/internal/server/handler_site_icon_faults_test.go#TestSiteIconRoute_StorageFaultIs500)
30. A served icon carries `Content-Type` (`image/x-icon` for the ICO, `image/png` otherwise), `ETag: "<version>"` and the sandboxed `logoCSP`. When the query's `v` equals the current version the answer is `Cache-Control: public, max-age=31536000, immutable`; with no `v` or another one it is `Cache-Control: no-cache` and the same bytes. An `If-None-Match` naming the tag (weak or not, anywhere in a comma list) or `*` is `304`. A `304` carries the same headers and no body; a full answer sets `Content-Length`. (src: backend/internal/server/handler_site_icon.go#Server.handleServeSiteIcon) (src: backend/internal/server/handler_site_icon.go#etagMatches) (test: backend/internal/server/handler_site_icon_test.go#TestSiteIconRoutes_Caching) (spec: DESIGN.md, section "Icon and home screen (#708)")
31. `GET /api/v1/branding/manifest.webmanifest` is public and built on each request: `{"id": "/", "name", "short_name", "start_url": "/", "scope": "/", "display": "standalone", "background_color", "theme_color", "icons"}` in that field order, as `application/manifest+json; charset=utf-8`, `Cache-Control: no-cache`, and an ETag of the first 16 hex characters of the body's SHA-256; a matching `If-None-Match` is `304`. `name` is the site name and `short_name` the home screen name. (src: backend/internal/server/handler_site_icon.go#buildManifest) (src: backend/internal/server/handler_site_icon.go#Server.handleServeManifest) (test: backend/internal/server/handler_site_icon_test.go#TestManifest_Default) (test: backend/internal/server/handler_site_icon_test.go#TestManifest_WithIconAndNames)
32. With no icon (or an unreadable one) the manifest lists one icon, `/favicon.svg` with `sizes: "any"`, `type: "image/svg+xml"`, `purpose: "any"`, has `background_color: "#ffffff"` and has no `theme_color`. With an icon it lists `icon-192.png` and `icon-512.png` (`purpose: "any"`) and `icon-maskable-512.png` (`purpose: "maskable"`), each with `?v=<version>`, and both colours are the background. (src: backend/internal/server/handler_site_icon.go#buildManifest) (test: backend/internal/server/handler_site_icon_test.go#TestManifest_Default) (test: backend/internal/server/spa_shell_test.go#TestShell_StoreErrorFallsBackToTheDefaultBlock)

### The app shell

33. The SPA handler reads `index.html` once and splits it around the markers `<!-- ghd:head -->` and `<!-- /ghd:head -->`. If either marker is missing, appears twice or is out of order, or no head function is given, every response is the file as built. (src: backend/internal/server/spa.go#splitShell) (src: backend/internal/server/spa.go#NewSPAHandler) (test: backend/internal/server/spa_shell_test.go#TestShell_WithoutMarkersIsServedUnchanged)
34. Every response whose body is the shell (`/`, `/index.html` by name, and the fallback for any path that is not a file) gets the region rewritten, `Content-Type: text/html; charset=utf-8` and `Cache-Control: no-cache`, with the security headers. `/index.html` answers `200`, not a redirect. Paths under `/api/`, `/mcp/`, `/oauth/` and `/.well-known/` are `404` from this handler. (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP) (src: backend/internal/server/spa.go#SPAHandler.serveShell) (test: backend/internal/server/spa_shell_test.go#TestShell_WhichResponsesAreRendered)
35. The block holds, each on its own line: with no icon, `<link rel="icon" type="image/svg+xml" href="/favicon.svg" />`; with one, four links (`favicon.ico` with `sizes="16x16 32x32 48x48"`, `favicon-32.png`, `favicon-16.png`, `apple-touch-icon.png`, each `?v=<version>`); then the unversioned manifest link; with an icon, `<meta name="theme-color" content="<background>" />`; then `<meta name="apple-mobile-web-app-title" content="<home screen name>" />` and `<title><site name></title>`. Every value is HTML-escaped. The block begins with the line `<!-- ghd:head -->` and ends with the line `    <!-- /ghd:head -->`, so the served page keeps both markers. Every tag line and the closing marker are indented four spaces, and the lines are joined with a line feed. (src: backend/internal/server/handler_site_icon.go#shellHeadBlock) (test: backend/internal/server/spa_shell_test.go#TestShell_WithAnIcon) (test: backend/internal/server/spa_shell_test.go#TestShell_HostileNamesAreEscaped)
36. The reads behind the block share a 750 ms deadline. A read error or a timeout is logged, and the block uses the built-in name and icon for what could not be read; the shell is always served. The test pins that reads which never return are given up on (the response comes back within 3 seconds) and logged; it does not measure the 750 ms itself. (src: backend/internal/server/handler_site_icon.go#shellHeadTimeout) (src: backend/internal/server/handler_site_icon.go#Server.ShellHead) (test: backend/internal/server/spa_shell_limits_test.go#TestShell_ReadsThatNeverReturnAreCutOff) (test: backend/internal/server/spa_shell_test.go#TestShell_StoreErrorFallsBackToTheDefaultBlock)
37. Without a site icon store (`WithSiteIcons` not given, or given nil) the icon routes answer `404`, the manifest and shell use the built-in icon, the admin status says not set, and the three admin writes answer `500 storage_error`. The upload and the delete test for the store before they read anything, so they answer `500` whatever the request holds. The background `PATCH` reads and checks its body first, so a body it cannot read or a bad colour is still `400` there (rule 25). (src: backend/internal/server/handler_site_icon.go#WithSiteIcons) (test: backend/internal/server/spa_shell_test.go#TestSiteIcon_WithoutAStore)

### Who may call what

38. The public reads (`GET /site`, `/logo`, `/branding/icons/{file}`, `/branding/manifest.webmanifest`) need no credential and are the capability `PublicSite`, allowed to every persona. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/domain/capability/routes.go#RouteCaps)
39. The admin routes sit under the administrator router (`RequireRole(admin)`, `RequireMFA`) and `RequireResource(settings)`. `GET /admin/settings/icon` is open to an administrator's API key or OAuth client with `settings:read`. The five writes (`POST`/`DELETE` logo, `POST`/`PATCH`/`DELETE` icon) carry `DenyMachineCredentials`: a machine credential is `403 session_required` whatever scopes it holds. (src: backend/internal/server/routes.go#Server.adminRouter) (test: backend/internal/server/handler_site_icon_test.go#TestSiteIconAdmin_Auth) (test: backend/internal/server/route_rules_test.go#TestIconRoutes_RefuseKeys)

> [!question] DESIGN.md's "Administration API" paragraph says the icon routes are for "administrators, or a key or client with the settings scope, like the logo". The code and the tests make the three icon writes and both logo writes session only; only the icon `GET` accepts a key. `docs/upgrade-notes-1.3.0.md` (section "What keys and clients can no longer do") agrees with the code.

## Edge cases

1. A 513 × 512 image: `400 icon_not_square` naming "513 × 512". (test: backend/internal/server/handler_site_icon_test.go#TestUploadSiteIcon_Refusals)
2. An upload that breaks two rules gets the code of the one checked first: a bad background with an SVG is `invalid_background`; a file over 5 MB that is also SVG is `file_too_large`; a 300 × 200 image is `icon_not_square`, not `icon_too_small`. (test: backend/internal/server/handler_site_icon_test.go#TestUploadSiteIcon_Refusals)
3. A tiny PNG whose header claims 30000 × 30000, or 4096 × 4096 at 16 bits per channel: refused from the header without decoding (the test bounds allocation under 50 MiB). (test: backend/internal/server/handler_site_icon_test.go#TestUploadSiteIcon_DecompressionBombNeverDecodes)
4. The largest accepted image, 4096 × 4096 RGBA: accepted, and peak heap during the request stays under 100 MiB above the baseline. (test: backend/internal/server/handler_site_icon_test.go#TestUploadSiteIcon_LargestAcceptedImageStaysInTheSlotBudget)
5. An SVG named `icon.png` with type `image/png`: `400 invalid_type`. (test: backend/internal/server/handler_site_icon_test.go#TestUploadSiteIcon_Refusals)
6. A refused upload while an icon is stored: the stored icon, its bytes and its audit trail are unchanged. (test: backend/internal/server/handler_site_icon_test.go#TestUploadSiteIcon_RefusalKeepsPreviousIcon)
7. A second upload with no background field: keeps the stored colour; its audit `before` holds three facts (`icon_sha256`, `icon_background`, `icon_version`). (test: backend/internal/server/handler_site_icon_test.go#TestUploadSiteIcon_ReplacingRecordsWhatWasThere)
8. A background sent in upper case is stored in lower case (`#ABCDEF` becomes `#abcdef`), so sending `#abcdef` next is the same colour: `200`, nothing written, no entry. (test: backend/internal/server/handler_site_icon_test.go#TestUpdateSiteIconBackground)
9. A background change and back to white: the transparent files are byte-identical to before; the filled corner is white again. (test: backend/internal/server/handler_site_icon_test.go#TestUpdateSiteIconBackground) (test: backend/internal/domain/siteicon/render_test.go#TestRecolour)
10. An icon request with an old `v` and the old ETag after a new upload: `200` with `no-cache` and the new bytes. (test: backend/internal/server/handler_site_icon_test.go#TestSiteIconRoutes_Caching)
11. `/api/v1/branding/icons/` (no name) or a path with a slash in the name: the router's JSON `404`, not the handler's plain-text one. (test: backend/internal/server/handler_site_icon_test.go#TestSiteIconRoutes_Unknown)
12. A site name such as `</script><b>"&'` in the manifest: JSON-escaped (no `<` in the bytes) and decodes back exactly. In the shell it is HTML-escaped and adds no `<script`. (test: backend/internal/server/handler_site_icon_test.go#TestManifest_HostileNameIsData) (test: backend/internal/server/spa_shell_test.go#TestShell_HostileNamesAreEscaped)
13. A JPEG straight from a phone that relies on the EXIF orientation tag: the icon comes out as the pixels are stored. (test: backend/internal/domain/siteicon/render_test.go#TestRender_ExifOrientationIgnored)
14. An SVG logo, including one behind an XML declaration, one named `.png`, and a gzipped `.svgz`: `400`, nothing written to disk, `site_logo_url` not set. (test: backend/internal/server/handler_logo_svg_test.go#TestUploadLogo_RefusesSVG)
15. A stored `site_logo_url` from an earlier release such as `https://x` or `/\t/evil.example/x`: `GET /site` reports `logo_url: ""`. (test: backend/internal/domain/admin/site_logo_test.go#TestSite_LogoURLOnlyIfSameSitePath)
16. The logo upload passes every check but writing `logo.png` fails after the old file was deleted: `500 storage_error`, no logo on disk, and `site_logo_url` still names the old URL, so the sidebar falls back to the site name (the image fails to load). (src: backend/internal/server/handler_logo.go#Server.handleUploadLogo)

> [!question] No test pins edge case 16.

17. `site_short_name` of 30 `é` characters (60 bytes): accepted, because the limit counts characters, not bytes. Thirty-one ASCII characters, U+202E, U+200B or U+2028: `400 invalid_site_short_name`. (test: backend/internal/server/handler_site_icon_test.go#TestUpdateSettings_SiteShortName)

## Flows

```mermaid
sequenceDiagram
    participant A as Admin browser
    participant R as Router (admin, MFA, settings resource, DenyMachineCredentials)
    participant H as handleUploadSiteIcon
    participant W as imageWork slot
    participant S as siteiconstore (one transaction)
    A->>R: POST /api/v1/admin/settings/icon (icon, background)
    R->>H: session admin only
    H->>H: body cap, form, field, colour, size, magic bytes
    H->>H: DecodeConfig, CheckSide, decode budget
    H->>W: take slot
    H->>H: decode, MasterFrom, Render (8 files)
    H->>W: give slot back
    H->>S: Replace: lock row, upsert row and 8 files, audit entry
    S-->>H: committed
    H-->>A: 200 status {set, background, version, files}
```

Caption: an icon upload in the code's order; every check before the slot reads only the header,
and the slot is returned before the row lock is taken.
(src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon)
(src: backend/internal/database/siteiconstore/siteiconstore.go#Store.Replace)

```mermaid
sequenceDiagram
    participant B as Browser
    participant P as SPAHandler
    participant S as Server.ShellHead (750 ms)
    participant D as settings and site_icon
    B->>P: GET /tickets/123
    P->>S: head(ctx)
    S->>D: SiteNames, siteIcons.Get
    D-->>S: names, icon (or error or timeout)
    S-->>P: block between ghd:head markers
    P-->>B: 200 text/html, no-cache, head rewritten
    B->>B: theme-init.js, then the app bundle
    B->>P: GET /api/v1/branding/icons/favicon.ico?v=version
```

Caption: how a page load gets its title and icon links; a failed or slow read falls back to the
built-in block. (src: backend/internal/server/spa.go#SPAHandler.serveShell)
(src: backend/internal/server/handler_site_icon.go#Server.ShellHead)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/api/v1/site` | `getSiteConfig` | `PublicSite`: every persona `Yes` |
| GET | `/api/v1/logo` | `serveLogo` | `PublicSite`: every persona `Yes` |
| GET | `/api/v1/branding/icons/{file}` | `serveSiteIcon` | `PublicSite`: every persona `Yes` |
| GET | `/api/v1/branding/manifest.webmanifest` | `getWebManifest` | `PublicSite`: every persona `Yes` |
| POST | `/api/v1/admin/settings/logo` | `uploadLogo` | `AdminSettingsWrite`: Admin `SessionOnly`, others `Refused` |
| DELETE | `/api/v1/admin/settings/logo` | `deleteLogo` | `AdminSettingsWrite`: Admin `SessionOnly` |
| GET | `/api/v1/admin/settings/icon` | `getSiteIcon` | `AdminSettingsRead`: Admin `Yes` (session, or key with `settings:read`) |
| POST | `/api/v1/admin/settings/icon` | `uploadSiteIcon` | `AdminSettingsWrite`: Admin `SessionOnly` |
| PATCH | `/api/v1/admin/settings/icon` | `updateSiteIcon` | `AdminSettingsWrite`: Admin `SessionOnly` |
| DELETE | `/api/v1/admin/settings/icon` | `deleteSiteIcon` | `AdminSettingsWrite`: Admin `SessionOnly` |

The cells come from the capability table rows `PublicSite`, `AdminSettingsRead` and
`AdminSettingsWrite` (src: backend/internal/domain/capability/table.go#table); see
[[capability-table]]. The site name and home screen name are written through `PATCH
/api/v1/admin/settings` ([[settings]]).

`GET /api/v1/site` answers `name` (rule 1), `logo_url` (rule 14), `version` and the guest fields
described in [[guest-access]]; the icon adds nothing to it
(src: backend/internal/server/server.go#Server.handleGetSiteConfig).

Error codes these routes answer, from the handlers read: `invalid_form`, `missing_field`,
`file_too_large`, `invalid_type`, `invalid_image`, `icon_not_square`, `icon_too_small`,
`icon_too_large`, `invalid_background`, `no_icon`, `read_error`, `storage_error`,
`settings_error`, and the strict body reader's `bad_request` and `unknown_field` on the icon
`PATCH`. Router-level refusals (`401`, `403 forbidden`, `403 session_required`) are in
[[error-codes]].

### MCP tools

Not applicable: no MCP tool reads or sets branding; the `PublicSite` row names no tool
(spec: DESIGN.md, section "Icon and home screen (#708)").

### UI

- `frontend/src/pages/admin/settings/BrandingSettingsPage.tsx` (route `/admin/settings/branding`,
  guard `requireAdmin`): the Identity section, its save bar, then the Icon section.
- `frontend/src/pages/admin/settings/sections/IdentitySection.tsx`: the site name field; the
  checkbox **Use a different name on the home screen**, ticked when a short name is stored, and
  unticking it sets the draft to `""`; the **Home screen name** field with a counter of characters
  (code points of the trimmed text) out of 30, a note above 12, and no `maxLength`; the logo
  preview, **Upload logo** / **Replace logo** (picker accepts `.png,.jpg,.jpeg,.gif`), **Remove
  logo** behind a confirmation, the sentence that SVG is not accepted, and a warning when the
  stored logo fails to load. The logo acts at once; the names save with the page's Save.
- `frontend/src/pages/admin/settings/sections/IconSection.tsx`: no draft; each action is one
  request. A colour picker and a hex field are one value; **Apply colour** is shown only with an
  icon and stays inert until the colour differs from the stored one (case-insensitive); upload
  always sends the field's colour; seven previews (favicons on a checkerboard, the iPhone file in
  a rounded frame, the maskable file in a circle); **Remove icon** behind a confirmation; a status
  line that is always in the page; Retry when the status cannot be read.
- `frontend/src/hooks/useSiteBranding.ts` reads `GET /site` (stale after 5 minutes) and sets
  `document.title`; `frontend/src/lib/branding.ts` falls back to "Go Help Desk" for a blank name.
  `frontend/src/components/Layout.tsx` shows the logo, or the site name when there is none or it
  fails to load.

See [[fe-pages-admin]] and [[settings-shell-and-drafts]].

## Configuration

- [[settings-keys#site_name]]: the site name; default "Go Help Desk".
- [[settings-keys#site_short_name]]: the home screen name; empty means the site name.
- [[settings-keys#site_logo_url]]: server-kept; written by the logo upload and delete only.
- [[env-vars#ATTACHMENT_DIR]]: the logo file lives in its `site` subfolder.

The icon itself is not a setting; it is the `site_icon` row.

## Events and audit

No ticket event is raised. The icon writes one audit entry per change, committed with it
(src: backend/internal/server/handler_site_icon.go#iconEntry):

| Action | `before` | `after` |
|---|---|---|
| `site_icon_uploaded` | `null` for a first upload; else `icon_sha256`, `icon_background`, `icon_version` of what was replaced | those three plus `icon_source_size` |
| `site_icon_background_changed` | `icon_background`, `icon_version` | `icon_background`, `icon_version` |
| `site_icon_removed` | `icon_sha256`, `icon_background`, `icon_version` | `null` |

Entity type `setting`, entity id the name-based UUID of `setting:site_icon` (UUID v5 over the OID
namespace), actor the administrator. A delete with nothing stored and a same-colour `PATCH` write
nothing (src: backend/internal/server/handler_admin_audit.go#settingEntityID). The four `icon_*`
keys are on the audit view's allow-list of shown keys
(src: backend/internal/domain/audit/audit.go#shownKeys).

The logo upload and delete, and the name settings, write no audit entry in the paths read: the
logo handlers call `Service.SetString`, which writes the row only
(src: backend/internal/domain/admin/service.go#Service.SetString). See [[audit]].

## Security notes

- **No SVG anywhere.** The logo and the icon are the uploads this origin renders inline. Only
  PNG, JPEG and GIF pass the magic-byte check, and what is served is always a PNG (or ICO of
  PNGs) the server encoded from decoded pixels, so no metadata, colour profile or markup from the
  upload survives. [[adr-0004-attachments-download-only]] records why attachments are never
  rendered; the logo is the stated exception.
- **Sandboxed policy.** Logo and icon responses carry `logoCSP` (`sandbox; default-src 'none';
  style-src 'unsafe-inline'; img-src data:; script-src 'none'`), stricter than the site policy,
  and the security-headers middleware keeps a handler's own policy
  (test: backend/internal/server/security_headers_test.go#TestSecurityHeaders_DoNotOverrideAHandlersOwnPolicy).
  See [[headers-and-csp]].
- **Decompression bombs.** Both uploads are judged from the header before any decode, and decodes
  share four process-wide slots. See [[attachment-upload-and-storage]].
- **Stored names are administrator text.** The shell HTML-escapes them and the manifest
  JSON-escapes them (edge case 12). See [[xss-and-content]].
- **The logo URL cannot point elsewhere.** It is server-kept and read back only in the upload's
  own shape (rules 13 and 14). See [[adr-0019-settings-one-table]].
- **Instance identity is a person's.** No machine credential writes the names, logo or icon
  (rule 39). See [[capability-table]] and [[adr-0015-capability-table]].
- **The public routes are uncredentialed on purpose** and carry nothing but the names and the
  icon's own facts (test: backend/internal/server/handler_site_icon_test.go#TestManifest_WithIconAndNames).

## Tests that pin it

- `backend/internal/server/handler_site_icon_test.go#TestUploadSiteIcon_Refusals`: every refusal code and the check order.
- `backend/internal/server/handler_site_icon_test.go#TestUploadSiteIcon_PNG1024`: the seven files, sizes, types, public serving, master not served, the audit entry.
- `backend/internal/server/handler_site_icon_test.go#TestSiteIconRoutes_Caching`: immutable versus no-cache, ETag, `If-None-Match`.
- `backend/internal/server/handler_site_icon_test.go#TestUpdateSiteIconBackground`: `no_icon`, recolour, same-colour no-op, refusals, no drift.
- `backend/internal/server/handler_site_icon_test.go#TestDeleteSiteIcon`: idempotent `204`, manifest back to default, one entry.
- `backend/internal/server/handler_site_icon_test.go#TestSiteIconAdmin_Auth`: who may call the four icon routes.
- `backend/internal/server/route_rules_test.go#TestIconRoutes_RefuseKeys`: icon and logo writes refuse a key holding `settings:write`.
- `backend/internal/server/handler_site_icon_test.go#TestManifest_Default` and `#TestManifest_WithIconAndNames`: the manifest body, headers, field order.
- `backend/internal/server/spa_shell_test.go#TestShell_WithAnIcon`, `#TestShell_WhichResponsesAreRendered`, `#TestShell_WithoutMarkersIsServedUnchanged`: the shell rewrite.
- `backend/internal/server/spa_shell_limits_test.go#TestShell_ReadsThatNeverReturnAreCutOff`: the 750 ms deadline.
- `backend/internal/domain/siteicon/render_test.go#TestRender_Dimensions`, `#TestRender_MaskableSafeZone`, `#TestRecolour`; `ico_test.go#TestEncodeICO_Format`; `siteicon_test.go#TestCheckSide`, `#TestVersion`: the pure rules.
- `backend/internal/server/handler_logo_svg_test.go#TestUploadLogo_RefusesSVG` and `#TestUploadLogo_RefusedSVGLeavesAnExistingPNGLogoAlone`: no SVG, refusal leaves the logo.
- `backend/internal/domain/admin/site_logo_test.go#TestSite_LogoURLOnlyIfSameSitePath`: the logo URL shape.
- `backend/internal/database/migration_000070_site_icon_test.go#TestMigration_SiteIcon`: the migration (database test).
- `frontend/src/pages/admin/settings/sections/IconSection.test.tsx` and `frontend/src/pages/admin/home-screen-name.test.tsx`: the page; `frontend/e2e/branding-icon.spec.ts`: the page in a browser, for example (test: frontend/e2e/branding-icon.spec.ts#"uploading an icon shows the seven previews and says to reload").

## Rebuild checklist

- [x] C1 tables listed and linked: `site_icon`, `site_icon_files`, `settings`, `audit_log`.
- [x] C2 routes listed with operationId and capability cell (ten routes above).
- [x] C3 MCP twins: none; stated.
- [x] C4 settings keys and `ATTACHMENT_DIR` linked.
- [x] C5 rules and edge cases numbered and cited.
- [x] C6 audit actions listed; no events.
- [x] C7 UI pages and components named.
- [x] C8 pinning tests named.
- [x] C9 related ADRs linked: [[adr-0004-attachments-download-only]], [[adr-0015-capability-table]], [[adr-0019-settings-one-table]], [[adr-0003-atomic-takes-audit-store]] (the same "audit commits with the change" principle).
- [x] C10 open questions flagged.
- [x] C11 facts stated here.
- [ ] Feature-specific: image validation rules. Produce `siteicon` (constants, `CheckSide`, `ParseBackground`, `Version`, `MasterFrom`, `Render`, `Recolour`, `EncodeICO`) and the two handlers so that `TestUploadSiteIcon_Refusals` passes with its check order, `TestSiteIconRoutes_Caching` passes, and the shell tests produce the exact block of rule 35.

## Open questions

> [!question] DESIGN.md says the home screen name is available to an API key with the settings scope, and that the icon routes may be called by "a key or client with the settings scope, like the logo". The code makes all five branding writes and every settings write session only (rules 3 and 39). Which text is meant to stand: is DESIGN's "Icon and home screen (#708)" section due an edit?

> [!question] The logo upload deletes the old file before writing the new one and is not atomic (edge case 16). DESIGN does not say what a failed write should leave. Is the current behaviour (logo gone, URL kept, sidebar falls back to the name) intended?

> [!question] The logo has no audit entry, while the icon has three. DESIGN says the site name and home screen name are "not audited, like the site name", but says nothing about the logo. Is an unaudited logo change intended?

> [!question] `IdentitySection.tsx` appends `?v=<counter>` to `logo_url`, which already carries `?v=<time>`, so the preview requests `/api/v1/logo?v=<time>?v=<n>`. The logo route ignores the query, so it works; is the double query intended?
