---
title: Update check
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/updatecheck/**
  - backend/cmd/server/main.go
  - backend/internal/server/handler_admin_settings.go
  - backend/internal/domain/admin/settings.go
  - backend/internal/version/version.go
  - frontend/src/lib/updateCheck.ts
  - frontend/src/components/InsecureConfigBanner.tsx
  - frontend/src/lib/adminHealth.ts
  - frontend/src/pages/admin/settings/sections/UpdatesSection.tsx
design_sections:
  - "Update check (opt-in, #170)"
migrations: ["000001"]
openapi_tags: ['Admin: Settings']
aliases: [release check, new release notice, issue 170]
---
# Update check

An administrator can have the server ask GitHub, at most once every 7 days, which release of
Go Help Desk is the latest. When a newer stable release is stored, administrators see an
information notice with a link to its release notes. The check is off unless an administrator
turns it on, and while it is off the server makes no request at all. Nothing is ever installed.

**Spec:** `DESIGN.md`, section "Update check (opt-in, #170)". This note maps the spec to the
code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the `update_check_enabled` switch, the background checker, the one outbound request, how a
release tag is parsed and stored, the `update_check_result` record, the `update` field of
`GET /admin/security-warnings`, and the notice in the server notice bar and the dashboard
health card.
Out: the setup question that first writes the switch ([[setup-and-first-run]]); the wizard step
that asks it on an upgraded install ([[post-upgrade-wizard]]); the settings registry that
decides who may write the two keys ([[settings]], [[settings-keys]]); the other fields of the
security warnings response ([[threat-model]]); the hourly goroutine as one of the server's
background jobs ([[background-jobs]]).

## Concepts

- **Update check switch**: the session-written boolean `update_check_enabled`. See
  [[settings-keys#update_check_enabled]] and [[glossary#Setting]].
- **Check record**: the server-kept JSON value `update_check_result`, holding `checked_at`
  (when a request was last attempted) and `latest` (the newest stable version seen, no leading
  `v`). See [[settings-keys#update_check_result]].
- **Window**: `Interval`, 7 days (`7 * 24 * time.Hour`). A request is made only when no attempt is
  recorded, the recorded attempt is at least this old, or the recorded time is in the future.
- **Canonical version**: `MAJOR.MINOR.PATCH` rebuilt from the parsed numbers with `%d.%d.%d`,
  never the tag's own text.
- **Claim**: writing `checked_at = now` before the request is sent, so the window is taken
  whatever happens next.

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `settings` | reads `update_check_enabled`; reads and writes `update_check_result` (`value` JSONB) | [[data-instance-and-misc#settings]] |

The record is JSON `{"checked_at": "<RFC 3339 time>", "latest": "1.4.0"}`; `latest` is omitted
while empty (src: backend/internal/updatecheck/updatecheck.go#Record). No migration seeds either
key (migration 000001 only creates the `settings` table and seeds other keys): both are absent
until setup, the wizard, a settings save or the checker writes them. The checker writes the
record with `admin.Service.SetRaw`, which is an unconditional upsert
(src: backend/queries/settings.sql:4).

## Rules

1. The switch is off unless an administrator chose it: the checker reads it with
   `admin.Service.GetBool`, which returns an error for an absent row or a value of another JSON type (a stored `null` reads `false` with no error, which is also off), and the checker treats any error as off, without logging. (src: backend/internal/updatecheck/updatecheck.go#Checker.Check) (src: backend/internal/domain/admin/service.go#Service.GetBool) (spec: DESIGN.md, section "Update check (opt-in, #170)") (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_OffMeansNoRequestEver) That test pins the absent and `false` cases only; no test pins that a stored `null` reads `false` or that a value of another JSON type is an error.
2. `run`, which `main` calls, starts one checker goroutine with `updatecheck.New(adminSvc, slog.Default()).Run(sweepCtx)`; `Run` calls `Check` once at start and then once per hour from a `time.Ticker`, and returns when the context ends. (src: backend/cmd/server/main.go#run) (src: backend/internal/updatecheck/updatecheck.go#Checker.Run) `TestRun_StartsEveryBackgroundJob` pins that `run` starts it.
   > [!question] No test pins the hourly ticker.
3. `Check` makes a request only when the switch is on and the stored `checked_at` is at least 7 days in the past (a `checked_at` exactly 7 days old is due), and returns true exactly when it made one. A `checked_at` in the future (a clock set back) does not block the check: the request is made at the next tick. (src: backend/internal/updatecheck/updatecheck.go#Checker.Check) (src: backend/internal/updatecheck/updatecheck.go#Interval) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_AtMostOncePerInterval_AcrossRestarts)
4. When the settings cannot be listed, `Check` logs one INFO line ("skipping the update check; could not read when it last ran") and skips that tick; it does not treat the failure as "never checked", so a database outage makes no request. The next tick that can read the settings goes on as normal. (src: backend/internal/updatecheck/updatecheck.go#Load) (src: backend/internal/updatecheck/updatecheck.go#Checker.Check) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_UnreadableRecordSkipsTheTick)
5. A stored record that does not decode into the record (the column is `jsonb`, so this is a value of the wrong shape, such as a string or a `checked_at` that is not a time), or an absent one, reads as the zero record (never checked), and the next check overwrites it. (src: backend/internal/updatecheck/updatecheck.go#Load)
   > [!question] No test pins this.
6. `Check` writes `checked_at = now` before it sends the request, and every write of the record (the claim and the later answer) uses a context detached from the caller's (`context.WithoutCancel`), so a process killed mid-request, or a shutdown that cancels the context, does not lose the claim. (src: backend/internal/updatecheck/updatecheck.go#Checker.save) (spec: DESIGN.md, section "Update check (opt-in, #170)") (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_WindowIsClaimedBeforeTheRequest) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_ClaimSurvivesACancelledContext)
7. The request is `GET https://api.github.com/repos/PubliciaLLC/go-help-desk/releases/latest` with exactly two headers set by the code, `User-Agent: go-help-desk` (no version) and `Accept: application/vnd.github+json`, and no query string, body, cookie or `Authorization`; Go's transport adds `Accept-Encoding` itself. (src: backend/internal/updatecheck/updatecheck.go#ReleasesURL) (src: backend/internal/updatecheck/updatecheck.go#Checker.fetch) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_RequestIsExactlyTheFixedOne) (test: backend/internal/updatecheck/updatecheck_test.go#TestReleaseURLConstant)
8. One request is bounded at 10 seconds twice over: the production `http.Client` has `Timeout: DefaultTimeout`, and `fetch` wraps the call in `context.WithTimeout` with `Checker.Timeout`, or `DefaultTimeout` when that is zero. A timeout is a failure (rule 14) and consumes the window. (src: backend/internal/updatecheck/updatecheck.go#New) (src: backend/internal/updatecheck/updatecheck.go#DefaultTimeout) (test: backend/internal/updatecheck/new_test.go#TestNew_IsWiredToTheRealEndpoint) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_TimeoutIsQuiet)
9. Any final status other than `200` is a failure, and so is a body that is not JSON: the body is decoded for `tag_name`, `draft` and `prerelease` only. (src: backend/internal/updatecheck/updatecheck.go#Checker.fetch) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_FailuresAreQuietAndConsumeTheWindow)
10. The body is read through a 1 MiB (`1 << 20` bytes) `io.LimitReader`, so a JSON value that is not complete within the first 1 MiB is a decode error and so a failure. (src: backend/internal/updatecheck/updatecheck.go#Checker.fetch) (src: backend/internal/updatecheck/updatecheck.go#maxBody)
    > [!question] No test pins this.
11. A response flagged `draft` or `prerelease` is no answer: nothing is stored beyond the claim, the previous `latest` stays, and no error is logged. The flags are tested before the tag, so a flagged response with a bad tag is also silent. (src: backend/internal/updatecheck/updatecheck.go#Checker.fetch) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_PrereleaseAndDraftAreIgnored)
12. A tag is accepted only when it matches `^v?(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`: an optional `v`, three numbers of at most nine digits with no leading zeros, no prerelease and no `+build` part. Anything else, an empty tag included, is a failure. (src: backend/internal/updatecheck/semver.go#tagPattern) (src: backend/internal/updatecheck/semver.go#Canonical) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_TagIsCanonicalisedAndStrict)
13. What is stored as `latest` is rebuilt from the parsed numbers (`%d.%d.%d`), never copied from the tag. (src: backend/internal/updatecheck/semver.go#Canonical) (spec: DESIGN.md, section "Update check (opt-in, #170)") (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_TagIsCanonicalisedAndStrict)
14. A failed check (transport error, timeout, non-200, bad JSON, a tag that is not a version) logs one INFO line, "checking for a new release failed; will try again next week", keeps the previous `latest`, and still consumes the 7-day window. (src: backend/internal/updatecheck/updatecheck.go#Checker.Check) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_FailureIsLoggedAtInfoOnce) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_FailureKeepsThePreviousAnswer) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_FailuresAreQuietAndConsumeTheWindow)
15. A failed write of the record logs "recording the update check failed" at INFO and is otherwise ignored; the check goes on. (src: backend/internal/updatecheck/updatecheck.go#Checker.save)
    > [!question] No test pins this.
16. `Notice` reads only the stored record, so rendering a page never causes a request; it answers nothing while the switch is off (or unreadable), while the stored record cannot be read (the settings cannot be listed), while `latest` is empty, while the stored `latest` is not already in canonical form, or while the stored version is not newer than the running one (which includes a running version that is not a semantic version, edge case 8). (src: backend/internal/updatecheck/updatecheck.go#Notice) (test: backend/internal/updatecheck/updatecheck_test.go#TestNotice_HiddenWhenTheCheckIsTurnedOff) (test: backend/internal/updatecheck/updatecheck_test.go#TestNotice_DoesNotTrustWhatIsStored) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_SameAndOlderGiveNoNotice)
17. Versions compare by semantic-version precedence: the numeric core first, a release outranks any prerelease of the same core, prerelease identifiers compare one by one, and with equal leading identifiers the longer list is higher. So `1.3.0-beta` is behind `1.3.0`, `1.10.0` is ahead of `1.9.0`, `1.3.0-beta.10` is ahead of `1.3.0-beta.2` and build metadata is ignored. `Newer` parses more loosely than the tag pattern (rule 12): an optional `v`, a `+build` part dropped, a `-prerelease` part, three numbers (no leading zeros) that fit in 64 bits; a value that does not parse, or has an empty prerelease identifier, is an error, which `Notice` treats as no notice. (src: backend/internal/updatecheck/semver.go#Newer) (src: backend/internal/updatecheck/semver.go#parse) (src: backend/internal/updatecheck/semver.go#version.cmp) (test: backend/internal/updatecheck/semver_test.go#TestNewer)
18. Inside a prerelease, an identifier made only of digits compares numerically and sorts below any identifier that is not, and two non-numeric identifiers compare in ASCII order. (src: backend/internal/updatecheck/semver.go#cmpIdent) (test: backend/internal/updatecheck/semver_test.go#TestNewer) The numeric order and the ASCII order are pinned (`beta.10 beats beta.2 numerically`, `alpha before beta`); that a numeric identifier sorts below a non-numeric one is not.
19. The release link is `https://github.com/PubliciaLLC/go-help-desk/releases/tag/v` followed by the canonical version; the response's own `html_url` is never read. (src: backend/internal/updatecheck/updatecheck.go#releasePage) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_NewerVersionIsRecorded)
20. `GET /api/v1/admin/security-warnings` carries `update: {current, latest, url}` only when `Notice` answers; `current` is `version.Version` (the string `1.3.0-beta.2` until the change that precedes the `v1.3.0` tag). The field is omitted otherwise (`omitempty`). (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSecurityWarnings) (src: backend/internal/server/handler_admin_settings.go#securityWarnings) (src: backend/internal/version/version.go#Version) (test: backend/internal/server/update_check_test.go#TestSecurityWarnings_UpdateNotice)
21. The switch is a session write and the record is server-kept (`settingPolicy`: `update_check_enabled` is writer `session`, shown in the dump; `update_check_result` is writer `server`, hidden from the dump). `PATCH /admin/settings` refuses an API key or OAuth client with `403` before it reads the body, and refuses `update_check_result` with `400 readonly_setting`. (src: backend/internal/domain/admin/settings.go#settingPolicy) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (spec: DESIGN.md, section "Update check (opt-in, #170)") (test: backend/internal/domain/admin/settings_policy_test.go#TestUpdateCheckKeys) (test: backend/internal/server/update_check_test.go#TestSettings_UpdateCheckNeedsASession) (test: backend/internal/server/update_check_test.go#TestSettings_TheCheckRecordIsServerKept)
22. `update_check_enabled` must be a JSON boolean on `PATCH /admin/settings`; a string, number, object, array or null is `400 bad_request` and the whole body is refused, nothing stored. The switch is not a step-up key: a signed-in administrator session changes it without a fresh proof. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/domain/admin/settings.go#settingPolicy) (test: backend/internal/server/update_check_test.go#TestSettings_UpdateKeysRefuseNonBooleans) (test: backend/internal/server/update_check_test.go#TestSettings_SeenFlagAndCheckRoundTrip)

## Edge cases

1. The switch was never written, or was written `false`: no request is made, however much time passes, and `checked_at` stays zero. (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_OffMeansNoRequestEver)
2. A restart 6 days 23 hours after a check: the new process finds the stored time and does not ask; one hour later (exactly 7 days) it does. (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_AtMostOncePerInterval_AcrossRestarts)
3. GitHub answers 503 or 403, an HTML page, or `{}`: the check counts as done, nothing is stored as `latest`, and the next hourly tick makes no request. (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_FailuresAreQuietAndConsumeTheWindow)
4. A hostile tag such as `v99.0.0+/../../../../attacker/repo/releases`, `v099.00.0`, `v99.0.0-rc.1` or a number of twenty digits: refused, nothing stored, no notice. (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_TagIsCanonicalisedAndStrict)
5. A stored `latest` edited by hand to `v99.0.0`, `099.0.0` or `<script>`: no notice, because the stored text must equal its own canonical form. (test: backend/internal/updatecheck/updatecheck_test.go#TestNotice_DoesNotTrustWhatIsStored)
6. The administrator turns the switch off after a newer release was stored: the notice disappears at once; no code path deletes the record, so it stays and reappears if the switch is turned on again before a new check replaces it. (src: backend/internal/updatecheck/updatecheck.go#Notice) (test: backend/internal/server/update_check_test.go#TestSecurityWarnings_UpdateNotice)
7. A staff member or requester asks for the security warnings: `403`, and no `update` field. (test: backend/internal/server/update_check_test.go#TestSecurityWarnings_UpdateNoticeIsAdminOnly)
8. The running version is not a semantic version (for example `Version` were `dev`): `Newer` returns an error and `Notice` answers nothing, so no notice is ever shown. (src: backend/internal/updatecheck/updatecheck.go#Notice) (test: backend/internal/updatecheck/semver_test.go#TestNewer) `TestNewer` pins the error for `dev` (the case `garbage current`); that `Notice` then answers nothing is not pinned.
9. Two replicas share one database: each has its own checker. `Check` reads the record and then writes it with an unconditional upsert, with no lock between, so two replicas that tick in the same moment can both read an old `checked_at` and both send the request. (src: backend/internal/updatecheck/updatecheck.go#Checker.Check)
   > [!question] No test pins this.
10. A stored `checked_at` in the future: the check runs at the next tick, and the claim then overwrites the future time with now. (src: backend/internal/updatecheck/updatecheck.go#Checker.Check)
    > [!question] No test pins this.
11. The stored `update_check_enabled` is of another JSON type than a boolean (a row written straight into the database): `GetBool` fails (a stored `null` is the exception: it reads `false` with no error), so the checker makes no request and `Notice` answers nothing; no line is logged. (src: backend/internal/domain/admin/service.go#Service.GetBool) (src: backend/internal/updatecheck/updatecheck.go#Checker.Check)
    > [!question] No test pins this.
12. GitHub answers with a release older than or equal to the one running: the version is stored as `latest`, and no notice is shown. (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_SameAndOlderGiveNoNotice)

## Flows

```mermaid
sequenceDiagram
    participant R as Checker.Run (hourly)
    participant S as admin.Service (settings table)
    participant G as api.github.com
    R->>S: GetBool(update_check_enabled)
    alt absent, false or unreadable
        S-->>R: off: return, no request
    else on
        R->>S: ListAll (Load the record)
        alt list fails
            S-->>R: error: log INFO, skip tick
        else now - checked_at is 0 to under 7 days
            R-->>R: return, no request
        else due
            R->>S: SetRaw(update_check_result, checked_at=now) detached
            R->>G: GET /repos/PubliciaLLC/go-help-desk/releases/latest
            alt 200, not draft or prerelease, tag canonical
                G-->>R: tag_name
                R->>S: SetRaw(update_check_result, checked_at, latest) detached
            else 200, draft or prerelease
                R-->>R: nothing stored beyond the claim, nothing logged
            else any failure
                R-->>R: log INFO once, keep previous latest
            end
        end
    end
```

Caption: one tick of the checker, in the order `Check` runs it; the claim is written before the
request. (src: backend/internal/updatecheck/updatecheck.go#Checker.Check)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/api/v1/admin/security-warnings` | `getSecurityWarnings` | `admin.settings.read`, Administrator cell Yes: the admin router asks for the administrator role and `RequireMFA` (a machine credential counts as having passed it), then the settings read scope (a session needs none; an API key or OAuth client needs `settings:read`). Carries `update`. |
| GET | `/api/v1/admin/settings` | `getSettings` | `admin.settings.read`: same callers; shows `update_check_enabled` when a row exists and never shows `update_check_result` |
| PATCH | `/api/v1/admin/settings` | `updateSettings` | `admin.settings.write`: administrator session only (cell `SessionOnly`); writes `update_check_enabled` |
| POST | `/api/v1/setup` | `setup` | public until the first user exists (`409` after); the body field `update_check` (absent means false) sets the switch (see [[setup-and-first-run]]) |

(src: backend/internal/domain/capability/routes.go#RouteCaps) (src: backend/internal/domain/capability/table.go#table) (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/middleware/auth.go#RequireMFA) (src: backend/internal/middleware/auth.go#DenyMachineCredentials) (src: docs/api/openapi.yaml#getSecurityWarnings) (test: backend/internal/server/update_check_test.go#TestSetup_StoresTheUpdateCheckChoice)

The outbound request is the only other interface: see rule 7.

### MCP tools

Not applicable: no MCP tool reads the notice or writes the switch, and no capability row for these routes names a tool.

### UI

- `frontend/src/lib/updateCheck.ts`: `UPDATE_CHECK_LABEL`, the one wording used by setup, the
  wizard and the settings page: "Check for new releases (contacts GitHub once a week; sends
  nothing about your server)", and `UPDATE_CHECK_DETAIL`, the longer text. (src: frontend/src/lib/updateCheck.ts#UPDATE_CHECK_LABEL)
- `frontend/src/pages/admin/settings/sections/UpdatesSection.tsx`: the "Updates" section on
  System → General (`/admin/settings/general`), a toggle bound to `update_check_enabled`; it is
  read as off when the key is absent from the dump. (src: frontend/src/pages/admin/settings/sections/UpdatesSection.tsx#UpdatesSection) (src: frontend/src/pages/admin/settings/GeneralSettingsPage.tsx#GeneralSettingsPage)
- `frontend/src/components/InsecureConfigBanner.tsx`: an `info` notice with id
  `update:<latest>`, title "Version X is available (you run Y)", a body that repeats the title
  with a full stop and a "Release notes" link opening in a new tab (`rel="noopener noreferrer"`),
  and a Hide button named "Hide until the next release: <title>". Hide stores the version in
  `localStorage` key `ghd.update-notice-dismissed`, so the notice returns only for a different
  version. If storage is blocked, Hide lasts for the page view. The query runs only for an
  administrator, and a lone update notice is announced as a status (`role="status"`), not an
  alert, and is not counted as a problem. The query shares `securityWarningsQuery`, which is
  stale after 5 minutes and refetches on window focus, so a newly stored release shows within
  that time, not instantly. (src: frontend/src/components/InsecureConfigBanner.tsx#InsecureConfigBanner) (src: frontend/src/components/InsecureConfigBanner.tsx#DISMISSED_UPDATE_KEY) (src: frontend/src/api/admin.ts#securityWarningsQuery) (test: frontend/src/components/InsecureConfigBanner.update.test.tsx#"is a lone info notice, announced politely as a status and not an alert") (test: frontend/src/components/InsecureConfigBanner.update.test.tsx#"names both versions and links to the release in a new tab") (test: frontend/src/components/InsecureConfigBanner.update.test.tsx#"works when storage is blocked: hidden for this page view only")
- `frontend/src/lib/adminHealth.ts`: the dashboard health card's first item, `id: 'update'`,
  severity `info`, text "Version X is available (you run Y).", linking externally to the release
  page under the place name "Release notes". It has no Hide: the card says what is true now.
  (src: frontend/src/lib/adminHealth.ts#adminHealthItems) (src: frontend/src/components/dashboard/AdminHealthCard.tsx#AdminHealthCard) (test: frontend/src/lib/adminHealth.test.ts#"gives all five in the table order")

## Configuration

- [[settings-keys#update_check_enabled]]: boolean, session writer, shown in the dump; absent
  means off.
- [[settings-keys#update_check_result]]: server writer, hidden from the dump.
- No environment variable configures the check. The production client uses Go's default HTTP
  transport (no `Transport` is set in `New`), so Go's standard proxy environment variables apply
  to it. (src: backend/internal/updatecheck/updatecheck.go#New)

## Events and audit

No event is raised and no audit entry is written by the checker; it only calls
`admin.Service.SetRaw`. Its log lines are listed in rules 4, 14 and 15. A change of the switch
through `PATCH /admin/settings` writes no audit entry either: it is not a step-up setting, and only
those and `audit_mask_requester_names` are audited (see [[settings]]).

## Security notes

- **No egress unless chosen.** Off is the absence of a row, so an air-gapped install needs no
  configuration ([[adr-0014-fail-closed-defaults]]).
- **Nothing identifying is sent.** A fixed User-Agent with no version, so GitHub learns only
  that an IP address fetched the file. The test that pins the headers is the guard; the
  wording in `UPDATE_CHECK_LABEL` promises it, and a change to the request must change both.
- **A hostile response cannot choose a link.** Only canonical numbers are stored and the link is
  built from them; the stored value is re-checked when read.
- **Not through the outbound address guard.** The checker uses a plain `http.Client`, not the
  `safehttp` dialer that guards webhook and reputation calls ([[adr-0027-outbound-address-checks]]).
  The destination is a compile-time constant, so no setting can point it elsewhere. The client
  sets no `CheckRedirect`, so Go's default redirect policy applies (up to ten redirects): a
  redirect is followed and its target is not address-checked, and Go's client copies the
  original request's headers (`User-Agent` and `Accept`) onto it and adds a `Referer`. Only
  the final response is judged by rule 9. DESIGN.md does not state a redirect policy.
  (src: backend/internal/updatecheck/updatecheck.go#New)
- **Who may turn it on.** A session only, because it decides what leaves the server; see
  [[settings]] for the writer classes.

## Tests that pin it

- `backend/internal/updatecheck/updatecheck_test.go#TestCheck_RequestIsExactlyTheFixedOne`: the method, path, and exactly the headers sent.
- `backend/internal/updatecheck/updatecheck_test.go#TestCheck_OffMeansNoRequestEver`: absent and false both mean no request.
- `backend/internal/updatecheck/updatecheck_test.go#TestCheck_AtMostOncePerInterval_AcrossRestarts`: the window survives a restart, and exactly 7 days is due.
- `backend/internal/updatecheck/updatecheck_test.go#TestCheck_WindowIsClaimedBeforeTheRequest` and `#TestCheck_ClaimSurvivesACancelledContext`: the claim comes first and is detached.
- `backend/internal/updatecheck/updatecheck_test.go#TestCheck_TagIsCanonicalisedAndStrict` and `#TestNotice_DoesNotTrustWhatIsStored`: strict tags, canonical storage.
- `backend/internal/updatecheck/updatecheck_test.go#TestCheck_FailureIsLoggedAtInfoOnce`: one INFO line.
- `backend/internal/updatecheck/updatecheck_test.go#TestCheck_UnreadableRecordSkipsTheTick`: a settings read failure makes no request.
- `backend/internal/updatecheck/semver_test.go#TestNewer`: precedence.
- `backend/internal/server/update_check_test.go#TestSecurityWarnings_UpdateNotice` and `#TestSecurityWarnings_UpdateNoticeIsAdminOnly`: the REST field.
- `backend/internal/server/update_check_test.go#TestSettings_UpdateCheckNeedsASession`, `#TestSettings_TheCheckRecordIsServerKept` and `#TestSettings_UpdateKeysRefuseNonBooleans`: who may write, what is refused.
- `frontend/src/components/InsecureConfigBanner.update.test.tsx#"Hide is remembered for that version across a reload, not just the session"`: the per-version Hide.

## Rebuild checklist

- [x] C1 tables listed and linked (`settings` only)
- [x] C2 routes listed with operationId and capability cell
- [x] C3 MCP twins listed (none)
- [x] C4 settings keys linked; no environment variable
- [x] C5 rules and edge cases numbered and cited
- [x] C6 events and audit actions listed (none)
- [x] C7 UI pages and components named
- [x] C8 pinning tests named
- [x] C9 related ADRs linked ([[adr-0014-fail-closed-defaults]], [[adr-0027-outbound-address-checks]], [[adr-0019-settings-one-table]])
- [x] C10 open questions flagged, not guessed
- [x] C11 every fact a rebuilder needs is stated here, not only cited
- [x] Feature-specific: the outbound request shape is stated exactly (rule 7) and the test that pins it is named

## Open questions

Three places where DESIGN.md or a code comment says something other than the code does. Each
quotes both sides and decides nothing.

> [!question] DESIGN.md, section "Update check (opt-in, #170)", says: "A background goroutine started in `cmd/server/main.go` wakes hourly and does nothing unless the setting is on and the stored `checked_at` is more than 7 days old." The code in `Checker.Check` returns without a request only when `since >= 0 && since < Interval`, so a `checked_at` exactly 7 days old is due (rule 3), and `TestCheck_AtMostOncePerInterval_AcrossRestarts` pins that boundary.

> [!question] The doc comment of `Checker.Check` says: "Check makes a request if and only if the setting is on and no request has been made in the last Interval. It reports whether it did. A failure is one logged warning and is otherwise silent." The code logs a failed check with `InfoContext`, under its own comment "INFO, not WARN (#170): a project site or GitHub being down is not the operator's problem.", and DESIGN.md says "one log line at INFO". `TestCheck_FailureIsLoggedAtInfoOnce` pins INFO.

> [!question] The comment above `TestNew_IsWiredToTheRealEndpoint` says: "The production wiring points at GitHub's API and sends the running version. Nothing here makes a request." The code sets only `User-Agent: go-help-desk` and `Accept` (rule 7), and `TestCheck_RequestIsExactlyTheFixedOne` pins that no version is sent.
