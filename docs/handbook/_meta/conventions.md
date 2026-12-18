---
title: Handbook conventions
type: meta
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
aliases: [conventions, rule book]
---
# Handbook conventions

This note is the rule book for every note in the handbook. Authors follow it, reviewers check
against it, and the checker (`tools/handbookcheck`) enforces the parts marked **(checked)**.
If a rule here and a template disagree, this note wins; fix the template.

## Purpose and the one hard constraint

The handbook is a design notebook for Go Help Desk. Its job is that a capable team could
rebuild the application from these notes alone. It indexes the specification
(`docs/DESIGN.md`), maps the specification to the code, and adds what the specification does
not hold: architecture, data model, code map, operations, testing and how to rebuild.

The handbook is opened as an Obsidian vault whose root is `docs/handbook/` and nothing
above it. So **every note must stand on its own**:

- A note never depends on a link the reader must follow out of the vault. Files outside the
  vault (DESIGN.md, the OpenAPI file, upgrade notes, code) are cited in plain text, never as
  markdown links. See [[conventions#Citations]].
- Where a reader needs a fact to rebuild the feature, the note states it, with a citation
  that says where the fact comes from. A citation is evidence, not a substitute for the fact.
- `docs/DESIGN.md` remains the specification. Where a note summarises a DESIGN rule,
  DESIGN wins on conflict; fix the note.

## File names and folders

- File names are kebab-case, unique across the whole vault, and carry no numbers. The one
  exception is an ADR, named `adr-NNNN-slug`. Obsidian resolves `[[name]]` by file name, so
  renaming a folder must never break a link. **(checked)**
- Folders carry two-digit numbers only to order them (`10-architecture`). A note never
  relies on its folder for meaning.
- The complete list of notes, planned and written, is [[note-inventory]]. A new note is
  added to the inventory and to exactly one map of content in the same change.
  A map of content lists each note once. **(checked)** Its line for the note is also that
  note's line in [[toc]], so write it for a reader scanning the contents.
- Obsidian's own folder `docs/handbook/.obsidian/` is ignored by git. Do not commit it.
  Obsidian's default location for new notes is `_inbox/`; nothing in `_inbox/` is committed.

## Frontmatter

Every note starts with YAML frontmatter. Keys are flat. Values are scalars or lists of
strings; nested maps are refused. Indent with spaces, never tabs. An unquoted value may not
contain `: ` or ` #`; quote the value, and do not write comments in frontmatter. A list item
may not be a map. **(checked)**

```yaml
---
title: Ticket lifecycle
type: chapter
area: features
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/domain/ticket/**
  - backend/internal/server/handler_tickets.go
design_sections:
  - Ticket Lifecycle
migrations: ["000008", "000047"]
openapi_tags: [Tickets]
aliases: []
---
```

| Key | Required on | Values |
|---|---|---|
| `title` | every note | Human title. Matches the H1. |
| `type` | every note | `home`, `moc`, `chapter`, `note`, `package`, `table-group`, `adr`, `glossary`, `meta`, `template` |
| `area` | every note | `meta`, `overview`, `architecture`, `data-model`, `features`, `security`, `api`, `frontend`, `operations`, `testing`, `code-map`, `decisions`, `rebuild` |
| `status` | every note | See [[conventions#Status values]]. |
| `verified_at` | every note | Full 40-character commit sha. See [[conventions#How verified_at works]]. |
| `reviewed_by` | every note | `""`, `fable`, `opus` or `owner`. Set only to match a recorded review verdict. |
| `owner_area` | chapter, note, package, table-group, adr | `backend`, `frontend`, `ops`, `security`, `data` |
| `code_sources` | chapter, note, package, table-group, adr | Repo-relative paths or globs (`**` allowed) of the code the note describes. Drives the source map and the staleness warning. May be `[]`. |
| `design_sections` | chapter, note, package, table-group, adr | Exact DESIGN.md heading text, without the `#` marks. May be `[]`. |
| `migrations` | chapter, note, package, table-group, adr | Migration numbers as **quoted** six-digit strings (`"000008"`); unquoted numbers with leading zeros are not portable YAML. May be `[]`. |
| `openapi_tags` | chapter, note, package, table-group, adr | Tag names exactly as in `docs/api/openapi.yaml`. May be `[]`. |
| `aliases` | optional | Obsidian aliases. |
| `unverified_terms` | glossary only, optional | List of strings. Terms in a glossary entry that could not be verified in code. |

Rules for the values:

- `design_sections`: DESIGN.md has headings that repeat (for example two headings named
  `Audit`, one under "MCP connections: OAuth authorization code with PKCE (1.3.0)" and one
  under "Custom Fields"). For a repeated heading write the nearest unique ancestor, then
  ` > `, then the heading: `Custom Fields > Audit`. **(checked)**
- `code_sources` lists what the note describes, not every file it mentions.
- Templates (`type: template`) carry placeholder values. The checker validates their YAML
  shape only and skips link and citation checks.

## Status values

| Status | Meaning | Who sets it |
|---|---|---|
| `planned` | The note is named in [[note-inventory]] but not written, or is a stub that lists what it will hold (maps of content start here). Links to a planned note may be unresolved. | A1, or whoever adds a row to the inventory |
| `draft` | Written; the checker passes; not yet reviewed. | Author |
| `reviewed` | One accuracy review passed (see [[conventions#Review protocol]]). | Reviewer |
| `verified` | A second, later accuracy review or an owner read passed. | Reviewer or owner |
| `stale` | Code in `code_sources` changed and the note has not been re-checked. The body starts with a `> [!warning] Stale:` callout giving the reason and the change. | Anyone who changes covered code without updating the note |

A note moves `planned -> draft -> reviewed -> verified`. Any status can move to `stale`;
`stale` returns to `draft` when the note is updated, then goes through review again.

ADR notes also carry a decision status in their body (`Proposed`, `Accepted`, `Superseded
by ...`, `Rejected`). That is separate from the note status above. Every ADR starts
`Proposed` and stays `Proposed` until the owner marks it `Accepted`. No author or reviewer
may set `Accepted`.

## How verified_at works

`verified_at` records the commit at which the author (or reviewer) read the code and
DESIGN.md. Every claim in the note is true at that commit.

- It is a full 40-character sha. **(checked)**
- It must be a commit on the **target branch** (`v1.3.0-beta` for this programme):
  `git merge-base --is-ancestor <sha> origin/v1.3.0-beta` must hold. **(checked)** Record the
  tip of the target branch that you read from, never a commit on your own feature branch:
  squash merges delete feature-branch commits and would orphan the sha.
- The programme pins `e732b69b64130313d8a4959069e1ff855a217956`. All work packages read at
  this sha unless the coordinator moves the pin.
- Citations are checked at `verified_at`: a cited path must exist and a cited symbol must be
  declared in that file **at that commit**. **(checked)**
- When the code in `code_sources` changes after `verified_at`, the checker warns that the
  note may be stale. Re-reading the note against the new code and moving `verified_at`
  forward is the fix. Moving `verified_at` without re-reading is not allowed.
- A reviewer who re-checks a note at a later commit updates `verified_at` to that commit.

## Citations

A citation says where a fact comes from so that a reviewer can check it at `verified_at`.
Citations are plain text in parentheses. They are never markdown links.

| Kind | Form | Example |
|---|---|---|
| Go symbol (preferred) | `(src: <path>#<Symbol>)` | `(src: backend/internal/domain/ticket/service.go#Service.Close)` |
| TypeScript symbol | `(src: <path>#<name>)` | `(src: frontend/src/lib/theme.ts#applyTheme)` |
| Line, declarative files only | `(src: <path>:<line>)` | `(src: backend/internal/database/migrations/000046_ticket_followers.up.sql:12)` |
| OpenAPI operation | `(src: docs/api/openapi.yaml#<operationId>)` | `(src: docs/api/openapi.yaml#getOIDCConfig)` |
| Go test | `(test: <path>#<TestName>)` | `(test: backend/internal/database/reopen_test.go#TestReopen_EachFailingStepRollsEverythingBack)` |
| TypeScript or Playwright test | `(test: <path>#"<test title>")` | `(test: frontend/src/lib/auditDoors.test.ts#"names every door the filter offers, in its order, and nothing else")` |
| The specification | `(spec: DESIGN.md, section "<heading>")` | `(spec: DESIGN.md, section "SLA Tracking (v1)")` |
| Another repo document | `(doc: <path>, section "<heading>")` | `(doc: CONTRIBUTING.md, section "The parity matrix (routes, tools, and who may call them)")` |

Rules:

1. Paths are repo-relative. `DESIGN.md` in a `spec:` citation always means `docs/DESIGN.md`.
2. Symbol forms: `Func`, `Type`, `Type.Method` (method on a value or pointer receiver),
   `Type.Method` for an interface method, `Type.Field` for a named struct field, `Const`,
   `Var` for Go. For TypeScript, a top-level `function`, `const`, `let`, `var`, `class`,
   `type`, `interface` or `enum` declaration, optionally exported. The checker matches the
   declaration in that file at `verified_at`. A use in a body, a comment or a string does
   not count. **(checked)**
3. Line numbers are allowed only for declarative files whose lines do not drift in meaning:
   `.sql` (migrations, `queries/*.sql`), `.yaml`, `.yml`, `.toml`, `.json` and `Dockerfile`.
   Never cite Go or TypeScript by line. Never cite Markdown by line, `src:` or symbol:
   **DESIGN.md and every other note are cited by heading** (`spec:` or `doc:`), because lines
   in DESIGN.md move with every edit. **(checked)**
4. A citation sits on one line and is well formed. An opener such as `(src: ` or `(spec: `
   that no complete citation closes is an error, so a citation the checker cannot read is
   never silently skipped. **(checked)**
5. The heading in a `spec:` or `doc:` citation is the exact heading text. A heading that
   repeats must use the `Ancestor > Heading` form from [[conventions#Frontmatter]]; the bare
   text is refused. A heading with inline code is cited with the code in it. **(checked)**
6. Do not paste more than 10 lines of code into a note. Prefer a symbol citation and one
   sentence saying what the code does. Schema details belong in a column table, not in
   pasted SQL.
7. Wikilinks and citations inside inline code or fenced code blocks are not checked; use
   that only for examples, as this note does. A code fence must be closed. A fence of four
   backticks is closed only by a fence of at least four backticks of the same kind. An open
   fence at the end of a note is an error. **(checked)**
8. A `test:` citation names a test. A Go test is `#TestName` (or `Benchmark`, `Fuzz` or
   `Example`) in a `_test.go` file. A TypeScript or Playwright test is `#"title"` in a
   `.test.` or `.spec.` file, or under `e2e/`. **(checked)**

### How a rule or an edge case must be cited

Every list item under `## Rules` and `## Edge cases` in any note carries at least one
`src:`, `test:` or `spec:` citation that the checker can read. **(checked)**

- A **rule** is one sentence in the present tense saying what the system does. It cites the
  code that does it (`src:`). Where DESIGN.md states the rule, it also cites the spec
  (`spec:`). Where a test pins the rule, cite the test too.
- An **edge case** is one input or situation and the system's answer. It cites the test that
  pins it (`test:`). If no test pins it, cite the code and add
  `> [!question] No test pins this.` below the item.
- Rules and edge cases are numbered so other notes can refer to them as
  `[[ticket-lifecycle#Rules]] rule 4`.
- If code and DESIGN.md disagree, write what the code does, cite both, and add a
  `> [!question]` saying they disagree. Do not decide which is right.

Example of a correctly cited rule (shown as code so the checker skips it):

```markdown
1. A requester cannot set a ticket's status directly, and only an administrator may set Closed by hand. (src: backend/internal/domain/ticket/ticket.go#CanTransitionStatus) (spec: DESIGN.md, section "Ticket Lifecycle")
```

## Links

- Between notes: `[[note-name]]`, `[[note-name#Heading]]`, `[[note-name|display text]]`.
  No paths inside wikilinks. A wikilink must resolve to exactly one note and the heading
  must exist, unless the target is listed `planned` in [[note-inventory]]. **(checked)**
- To a glossary term: `[[glossary#Term]]`.
- Out of the vault: no markdown links to repo files. Name the file in a citation or in
  inline code (`backend/internal/config/config.go`). The one relative path allowed is a
  screenshot image (see [[conventions#Screenshots]]).
- External sites: a full URL in a markdown link, only where the reader needs it (for
  example an RFC). GitHub issues: `[#165](https://github.com/PubliciaLLC/go-help-desk/issues/165)`.
- GitHub shows `[[...]]` as plain text. That is accepted; the vault is read in Obsidian.

## Diagrams

- Diagrams are Mermaid only; Mermaid renders in Obsidian and on GitHub. No images of
  diagrams. The only images in the vault are product screenshots, under
  [[conventions#Screenshots]].
- `erDiagram` for data, `stateDiagram-v2` for lifecycles, `sequenceDiagram` for flows,
  `flowchart` for context and request paths.
- At most about 25 nodes per diagram. Split a crowded diagram into two.
- Every diagram has a one-line caption directly below it saying what it shows and what it
  was drawn from, with a citation: `Ticket states and the edges between them.
  (src: backend/internal/domain/ticket/ticket.go#CanTransitionStatus)`.

## Screenshots

Product screenshots are the only images in the vault. Each one is a picture of a real screen
of the running product, taken by the capture rig. A drawing is never a screenshot.

- **Folder.** `assets/screenshots/` holds a copy of each shot in the latest full capture run,
  under the same file name (`05-ticket-detail.png`), and one text file, `capture.txt`. It holds
  the product commit the run built (`sha`) and the date (`captured`). Nothing else lives there.
  **(checked)**
- **Never by hand.** Do not add, edit or delete a file in `assets/screenshots/`. To refresh the
  set, run `scripts/screenshots/docker.sh --vault` on macOS or `scripts/screenshots.sh --vault`
  on Linux. Use a full run only (`--only` is refused), from a clean product tree: `backend/` and
  `frontend/` with no uncommitted changes, `frontend/scripts/` excepted. The run refuses to
  import if a note refers to a shot it did not take, and writes nothing in that case.
- **Cadence.** Refresh the set once per release candidate, not per pull request.
- **Re-read after a refresh.** The import prints the notes whose shot changed. Re-read the alt
  text and captions of those notes before you commit: a new picture can make old words false.
- **Reference form.** A screenshot sits under `### UI` in a note's `## Interfaces`, as a standard
  markdown image. The path is relative to the note: count the folders from the note up to
  `docs/handbook/`, write one `../` for each, then `assets/screenshots/<file>.png`. From a note in
  `30-features/<group>/` that is `../../assets/screenshots/<file>.png`. The file must be in the
  manifest of the latest run and end `.png`. **(checked)** An Obsidian embed (`![[...]]`), an HTML
  `<img>`, a reference-style image or a path that starts with `/` is refused; use the one form
  above. **(checked)**
- **Alt text.** Required. It says what the reader should see, not "screenshot". **(checked)**
- **Caption.** The first non-blank line after the image is the caption, in exactly this form, and
  it names the same file as the image. **(checked)** The caption sha is rewritten by the import, so
  never write it by hand. The caption says nothing else; a claim about the picture goes in the
  prose above, with a citation. The form is shown below.
- **Layout.** Put a blank line between the image and the caption. Keep to four screenshots per
  note at most (writing rule, not checked). The same shot may appear in several notes.
- **A screen with no shot.** If a screen a note describes has no shot, ask for a capture step in
  `frontend/scripts/screenshots/capture.mjs`. Do not draw an image, and do not add a picture from
  another source.
- **Checked by the checker:** the form, the folder contents and the caption. Warnings only: a
  shot that no note references (coverage), and a change to the UI since the capture (staleness).

Caption form (a code block, so the checker skips it):

```text
*Screen: <screen name>, <signed in as NAME (role) | signed out>, <empty instance | main seed | extras seed>. Shot <file>.png, captured at <12 hex>.*
```

A complete example, also shown as code so the checker skips it:

```markdown
![Ticket detail for staff: the description, the reply composer and the side panel with status, assignee and followers](../../assets/screenshots/05-ticket-detail.png)

*Screen: ticket detail, signed in as Jordan Blake (staff), main seed. Shot 05-ticket-detail.png, captured at e732b69b6413.*
```

## Writing standard

Write:

- Plain language. Short sentences. One idea per paragraph.
- Active voice, with the actor named: "The outbox worker retries a failed delivery", not
  "Failed deliveries are retried".
- Present tense for what the code does.
- Numbers with units: "50,000 bytes", "15 minutes".
- British spelling, as DESIGN.md uses it.

Do not write:

- Marketing words ("powerful", "seamless", "robust").
- Speculation or promises about the future beyond DESIGN.md's versioning table.
- A line-by-line walkthrough of code.
- Anything you cannot cite.
- Secrets, real host names, or anyone's personal data.
- Details of a security defect that is not yet fixed (follow `SECURITY.md`).

When unsure, write a question callout and stop. Never guess:

```markdown
> [!question] DESIGN.md says the token lives 24 hours; the code uses 48. Which is meant?
```

## Note types and templates

| Type | Template | Used for |
|---|---|---|
| `chapter` | [[template-chapter]] | One feature (folder `30-features/`). |
| `note` | [[template-chapter]] | Cross-cutting notes (architecture, security, API, frontend, operations, testing, overview, rebuild, some data-model notes). A section that does not apply stays, with one line saying why: `Not applicable: this note describes the build, not a feature.` |
| `package` | [[template-package]] | One Go package or one frontend source folder (folder `90-code-map/`). |
| `table-group` | [[template-table-group]] | A group of database tables (`data-*` notes). Every table is an H2 in exactly one group note. |
| `adr` | [[template-adr]] | One decision (folder `95-decisions/`), named `adr-NNNN-slug`. |
| `moc` | none | A map of content: a short introduction, an ordered list of its notes with one line each, then related DESIGN.md sections as plain-text references. A map of content holds no rules. Each line is copied into [[toc]]. |
| `meta` | none | Notes about the handbook itself (folder `_meta/`). |

## What "rebuildable" means: the per-chapter checklist

A chapter or note is rebuildable when someone who has never seen the code could build the
part it covers, from the handbook alone, so that the existing tests for that part pass. Each
note ends with a `## Rebuild checklist`. The common items apply to every feature chapter;
cross-cutting notes tick the ones that apply and mark the rest `n/a` with a reason.

Common checklist:

- **C1** Every table the feature reads or writes is listed and linked to its data note
  (`[[data-tickets#tickets]]`).
- **C2** Every route is listed with method, path, OpenAPI `operationId`, and who may call it
  (capability row and cell).
- **C3** Every MCP tool twin is listed with its REST twin.
- **C4** Every settings key and environment variable it reads is linked
  (`[[settings-keys#...]]`, `[[env-vars#...]]`).
- **C5** Every rule and edge case is numbered and cited (see
  [[conventions#How a rule or an edge case must be cited]]).
- **C6** Events raised and audit actions written are listed.
- **C7** UI pages and components are named by path.
- **C8** The tests that pin the behaviour are named.
- **C9** Related ADRs are linked.
- **C10** Open questions are written as `> [!question]` callouts, not guessed.
- **C11** Every fact a rebuilder needs is stated in the note itself; a `spec:` citation
  supports a statement and never replaces it.

Area checklists, in addition:

- **Architecture**: every goroutine started by `main` is listed with its stop condition; the
  middleware order is a numbered list matching the code; one sequence diagram follows an
  authenticated write (PATCH ticket) end to end, including the transaction and the outbox.
- **Data model**: every table is an H2 in exactly one `data-*` note; each column has type,
  null, default, constraint and introducing migration; every index, CHECK and foreign key
  (with ON DELETE) is listed; the chapters that use the table are linked.
- **Security**: every trust boundary in the threat model diagram has a note that defends
  it; every accepted risk has an ADR.
- **API**: every OpenAPI tag maps to a chapter; every error code in use appears in
  [[error-codes]].
- **Frontend**: every top-level `frontend/src/` folder has a code-map note; every route in
  the router is listed with its guard.
- **Operations**: every environment variable read by the config package is an H3 in
  [[env-vars]]; every compose service and profile is described.
- **Testing**: a new engineer can run each suite from the note alone.

Feature-specific items are listed in each chapter's brief and copied into its checklist.

## Review protocol

1. **Author** writes from the work package brief, using only the named sources, with a
   citation on every rule and edge case and a `> [!question]` instead of a guess. The author
   runs the checker locally; it must pass. Status: `draft`.
2. **Accuracy review** (a fresh reviewer, not given the author's reasoning). Sample
   N = max(5, 20% of cited claims), capped at 15, at least half from `## Rules` and
   `## Edge cases`, plus every claim under `## Security notes`. For each sampled claim, open
   the cited source at `verified_at` and record correct, wrong or unsupported. Also read the
   DESIGN.md sections in `design_sections` and list anything material the note omits.
   - Zero-tolerance areas: security, data model, authorisation (viewer layer, capability
     table, parity matrix), MCP connections, attachments. Pass = 0 wrong.
   - Elsewhere: pass = at most 1 wrong, and it is fixed.
   - Fail: the author fixes; the reviewer draws a **new** sample. A second fail sends the
     whole note to a full re-verification by Opus.
   - The verdict is recorded in the body of the pull request that carries the reviewed note
     (not in the repository), with the claims sampled, the verdicts and the omissions. The
     frontmatter (`reviewed_by`, `status: reviewed`) is set in that pull request after the
     verdict, and only to match the recorded verdict. No review record file is kept in
     `_meta/`: the pull request body is the record. (Review records written before this rule
     were deleted from `_meta/reviews/`; the commit history of that folder has them.)
3. **Opus first pass** (outline and rules list before the author writes) for: architecture,
   the security spine, the data-model spine and ERD, viewer layer and capability table, MCP
   connections, events and outbox, and the rebuild guide.
4. **Owner** samples spine notes and ADRs. Only the owner moves an ADR to `Accepted`.
5. `status: verified` only after a second, later accuracy review or an owner read.

## Keeping it current

- A change to files named in a note's `code_sources` updates that note in the same pull
  request, or sets `status: stale` with a reason.
- `go run ./tools/handbookcheck -write-source-map` regenerates [[source-map]] (code path to
  notes). The checker errors when the committed map differs from the notes' `code_sources`.
- `go run ./tools/handbookcheck -write-status-board` regenerates [[status-board]] (every note,
  its status and `verified_at`). The checker errors when the committed board differs from the
  notes.
- `-write-toc` regenerates [[toc]] from [[home]] and the maps of content; `-write-index`
  regenerates [[index]] from titles, aliases, the glossary and the reference notes named in
  `indexSources`. The checker errors when either committed file differs. **(checked)**
- After any change to a title, an alias, a map-of-content line, a glossary term, a settings
  key, an environment variable heading, an error code, a capability or a migration row, or to
  a status or `verified_at`, run all four from `tools/handbookcheck`:
  `go run . -root ../../docs/handbook -repo ../.. -write-source-map -write-toc -write-index -write-status-board`.
- A merge conflict in a generated file is never resolved by hand: take either side, rerun the
  command above, commit the result.
- On every pull request the Handbook job lists the notes whose code the PR changes. This is
  a prompt, not an error: update the note, or set `status: stale` with a reason.
- Before a release, every stale note is re-verified or listed as stale in the release notes.

## What the checker enforces

Errors from day one: frontmatter shape and values; file names; `verified_at` is a full sha on
the target branch; wikilinks resolve (or target a `planned` inventory row); citations resolve
at `verified_at` and are well formed; markdown links to repo files are refused in every form
(inline, reference-style, HTML); screenshot references follow [[conventions#Screenshots]];
code fences are closed; every Rules and Edge cases item
carries a citation; the committed source map, status board, table of contents and index match the notes; a map
of content lists each note once. Coverage is
an error (the CI job runs the checker with `-errors structural,coverage`): every DESIGN.md
heading is in [[design-map]]; every table is in one `data-*` note; every package under
`backend/internal`, `backend/internal/domain` and `backend/cmd` has a code-map note named
`pkg-<folder>` (`pkg-cmd-server` for `backend/cmd/server`); every OpenAPI tag is in some
note's `openapi_tags`; every environment variable is an H3 in [[env-vars]]; every screenshot
is referenced by a note. Staleness is always a warning, and that includes a UI change since
the screenshots were captured (see [[conventions#Screenshots]]).
