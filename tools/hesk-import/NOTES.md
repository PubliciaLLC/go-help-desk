# NOTES for hesk-import

Coder notes for the importer. Read with `hesk-import-design.md` and `hesk-real-schema.md`.

## Status

- Verified: `php -l` on 7.4 and 8.3; `--help` text equal to the design's section 8.5 (checked by diff);
  offline dry run and attachment dry run on the fixtures on both PHP versions (`test/run-offline.sh`).
- **Write paths verified live** against the published Go Help Desk 1.3.0-beta image with `test/run-e2e.sh`:
  create (all three requester shapes), replies, internal notes, history note, PATCH (status, assignee, clear),
  tags, attachment upload, adoption by search, resume after SIGKILL, back-off on 429, 503, 500 and 502, the
  `notify_customer` check, the 401 abort. See "Found by E2E" at the end for the bugs that run found.
- Not implemented: `--create-missing-categories` (the design says it is not part of this tool).

## Changes made because of the real schema (hesk-real-schema.md overrides the design)

1. Tickets use `u_name` and `u_email`. The script reads those, and falls back to `name` and `email` only if the
   `u_` columns are absent (SHOW COLUMNS tolerance for 2.8).
2. Requesters come from `hesk_ticket_to_customer` (`customer_type = 'REQUESTER'`) joined to `hesk_customers`.
   Without a REQUESTER row the script uses `u_email` (first valid address wins, the rest go in the header).
   Design 3.5 said `customer_type='REQUESTER'` too; the join is the same, but the customer table is always
   loaded now, not guessed.
3. The header line for other addresses and customers is **`Also on the ticket: ...`**, as the coordinator
   specified. The design's `HESK-CC:` line is gone, so `ccs_not_imported` counts these addresses.
4. Categories are flat. The parent column logic, the `parent%` detection and the `Hardware > Printers`
   auto-match are removed. A HESK category matches a GHD category by name only, and a HESK category that is
   a type in GHD (e.g. "Printers" under "Hardware") gets no automatic match. Set it in the map file
   (`"ghd": {"path": "Hardware > Printers"}`). The fixtures no longer expect an automatic `Hardware > Printers` match.
5. Customer replies have no `name` column. The name comes from `hesk_customers` through `replies.customer_id`.
   If there is no customer link, the requester's name is used.
6. Priorities are `tinyint`. Values 0 to 3 are built in. Other values are looked up in
   `hesk_custom_priorities`, with a name in JSON by language. A custom priority is unmapped, so it becomes
   `medium` and is reported (the design's `priority 'x'` case is now priority 4, "Urgent").
7. Custom fields: only `use <> '0'` is mapped (map file and `map_resolve`). Values are still written in the header.
   `custom_fields.name` is JSON by language, so the English label (or the first value) is used.
8. Statuses 6 and up come from `hesk_custom_statuses`, as before.
9. Collaborators (`hesk_ticket_to_collaborator` joined to `users`) and linked tickets (`hesk_linked_tickets`, mapped to
   trackids) are written as `Collaborators:` and `Linked HESK tickets:` header lines. No other side tables are read.
10. `hesk_users.pass` is never selected. The users query is `id, user, name, email` only.
11. Tables are MyISAM and utf8mb3. The connection still uses utf8mb4, as before.
12. Requester lookup is memoized per ticket (the dry-run summary and the create step both need it).
13. The dry run prints the guest-path count and the hours at 40 per hour, before the mapping, and the report
    gets a `guest_path` object (`tickets`, `hours_at_40_per_hour`). Only tickets not yet complete are counted.
    In a real run the per-ticket line also prints the guest tickets left.
14. `table_exists()` uses `information_schema.TABLES` with a placeholder. The design's `SHOW TABLES LIKE ?` is
    rejected by MariaDB with a placeholder (found by the offline test). Same answer, exact name match.

## Ambiguities (and the reading I took)

- **Orphan attachments are not uploaded.** Design 6 says an orphan row is "owned by the ticket" and reported, which
  suggests an upload. Design 7 says T7 ends with 3 attachments, and the T7 uploads would be 4 with the orphan. I took
  the test count: orphans are reported with reason `orphan` and not uploaded.
- **Status 3 skips the name match.** Design 3.1 has the name match first. A GHD status named "Resolved" would then
  win over `--resolved-as closed`. The `--resolved-as` flag is the stated intent, so status 3 goes straight to the
  built-in table.
- **Built-in status labels are English.** The design says "the label in HESK's language file". The script does not
  read HESK language files, so it uses "New", "Waiting reply", "Replied", "Resolved", "In progress", "On hold".
- **`--map {"custom_fields":...}` in design 3.7** is read as the map file's `custom_fields` section, because `--map`
  takes a file. The design's inline JSON form is not implemented.
- **`--api-key` is accepted with a warning.** The design says there is no plain key flag. The brief asked for a warning
  if the key is on the command line, so the flag exists, hidden from `--help`, and it warns. `--db-pass` is refused with exit 2.
- **Key sources.** `--api-key-file` wins over `GHD_API_KEY`. The design lists both without an order.
- **`--attachments-only` and the map.** It skips the category and status checks, because it creates no ticket.
  It still needs `--yes` for a real run, and a state file (exit 2 if there is none).
- **Header owner match.** `HESK-Owner: ... - no matching account` is decided from GHD's user list by email, not from
  the map file. Otherwise a manual map edit would change a header, and the idempotency key replay would fail (422).
- **`HESK-Owner: (none)`** is written when the ticket has no owner. The design does not give a line for that case.
- **Status name in the state header.** `hesk_db` is `db_name@db_host/db_prefix`. The design's example
  (`hesk@localhost/hesk_`) does not say which part is which.
- **Replies from a customer** (staffid 0) are written as `customer: <name>`. The email is added only when the name
  equals the requester's name. The design does not say more.
- **Reply and note body `format`** is `plain` for both, as the design says.
- **Attachment name collisions** are adopted in order (the first server row for a name is matched to the first HESK
  file with that name). The design does not say how to match duplicates.
- **Zip quarantine.** An adopted file also matches `<name>.zip`, as the design says. An upload that the server
  quarantines is recorded under the file's name.
- **Upload rejections** are reported as `rejected:<code>` for 415 invalid_file and 422 infected. A 415
  `unsupported_type` is `skipped` with the reason. The server decides the type, so the script does not check the
  extension itself. An `.exe` is uploaded, then refused.
- **Unreadable attachment files** are reported as `missing_file`. The design gives no separate reason.
- **Full message file on truncation.** With `--attachments`, a truncated ticket description also uploads the full
  text as `hesk-<trackid>-message.txt`. A refusal (415) is reported as skipped with the reason. The design says "if .txt
  is allowed", and the script cannot read the allowed list, so it tries.
- **503 retries.** The design gives no limit for 503 in general (only for the scanner: 10 tries per file). The script
  stops after 10 answers within one `api()` call.
- **HTTP 400 `reporter_email:` retry** keeps the same Idempotency-Key with a different body (shape 3). The first 400 is
  not expected to be stored. If the server answers 422 instead, the ticket is failed and the report names it.
- **`guest_phone: ""`** is sent with `reporter_email`, because the design's JSON shows it. It is optional.
- **Final PATCH failure** records `status: null` or `assignee: null` in the state file, and the ticket counts as
  complete. A refused status is not retried on a rerun. The report keeps the error. The design says "record the
  failure", so I took the state as final.
- **Assignee refused** on the PATCH: the script clears the assignee and writes a line `assignee_refused:unassigned` in
  the report notes.
- **`resumed` tickets.** A ticket found in the state file but not complete is reported as `created` with the note
  `resumed`. The design lists no `resumed` result in the report enum.
- **Remote adoption** (search by trackid) runs before a create. It is skipped with `--no-remote-check` and in
  `--offline`. It needs `description` on the search result, or a `GET /tickets/{id}`.
- **Dry run and remote search.** The dry run makes no remote search, so a ticket that already exists in GHD
  shows as `would_create`. The design allows GETs in a dry run, so this is a simplification. A real run
  does the search and adopts it.
- **Tag `hesk-archived`** is added whether or not `--tag` is set.
- **Empty subject** becomes `(no subject)`, and it is counted under `truncated_subject` only when cut.
- **`(empty message)`** is used for an empty body, for descriptions as well as replies.
- **Guest name** is the requester name, or the local part of the address. It is cut to 200 bytes.
- **Email address rules.** `clean_email()` uses `filter_var` and the printable ASCII check. The server has the final say.
- **Several addresses in `u_email`:** split on `,` and `;`. The first valid one is the requester. The others go in
  `Also on the ticket:`.
- **`HESK-Attachments` in the header** lists the ticket's own files only (owner `ticket`). The names of reply and note files
  are in those replies.
- **Unknown or orphan references.** A string that names an attachment id with no row is reported as `missing_row` and not uploaded.
- **Reports** include `elapsed_s` and `guest_path`. Both are extra fields in the report, not in the API.
- **Zero-date handling.** `closedat` and `due_date` values starting with `0000` count as unset.
- **Custom date fields** are rendered as `YYYY-MM-DD` when the definition type is `date` and the value is a number.
- **`--tag ""`** disables the import tag. It is not `hesk-import` with an empty name.
- **Stream fallback** reads an attachment into memory (one file at a time). The design asks that no more than one file be
  in memory. A 100 MB file needs a memory limit above that.

## Not implemented (by design or by scope)

- Categories and statuses are never created (design 3.0).
- KB articles, canned replies (`hesk_std_replies`) and ticket templates are not migrated. The README says so.
- Customer logins and passwords are not migrated. HESK `pass` is never read.
- No preview of attachments (design: attachments are download-only in GHD).
- The message file upload and the `hesk-archived` tag are on by default, as described above.

## Not covered by the offline test

- Every API call (see Status).
- The `customers` path with `hesk_ticket_to_customer` rows is covered by the fixture only for the REQUESTER and FOLLOWER
  rows of T1 and the REQUESTER row of T4. The `customer_type` values beyond those two are not tested.
- The header text itself is not checked. The offline dry run writes no description, only counts and notes.
  Reviewing a real ticket's header is part of the first live run.
- Latin-1 and windows-1252 bytes (see test/README.md).
- A truncated reply or note (only the description truncation is in the fixtures, through T6).

## Requester policy (owner decision, applied in a second pass)

Supersedes item 13 above where they differ. The guest-path count is now split by group.

- **Groups are keyed on the GHD target status, not the HESK status.** A ticket is closed when the map resolves
  its HESK status to a GHD status named Resolved or Closed (case-insensitive). This covers HESK "Resolved" (3)
  and any custom status that maps to a closed GHD status. A HESK custom status "Duplicate" (6) mapped to Closed by a
  manual map entry counts as closed. Anything else is open.
- Groups (`ticket_group()`): `account` (GHD account by email, any status); `closed_importer` (closed target, no account,
  importer policy); `self` (no account, `--no-account self`); `none` (no usable address); `open_guest` (open target, no
  account); `closed_guest` (closed target, no account, `--closed-requester guest`).
- Shapes (`group_shape()`): account is shape 1 (`reporter_user_id`); the two guest groups are shape 2 (`reporter_email`
  and `guest_name`); the rest are shape 3 (neither field).
- **Header.** `HESK-Requester: Name <email>` is in every ticket header, so a closed no-account ticket can be found by text search.
  `HESK-Status:` always carries the original HESK status name and number, so several HESK statuses that map to one GHD
  status stay distinguishable.
- **Order** (`import_order()`): (a) account tickets, oldest first; (b) closed_importer, self and none tickets, oldest first;
  (c) guest-path tickets (open_guest and closed_guest), newest `lastchange` first. Group (c) is the only group sorted by
  `lastchange`. The brief said "within a group oldest-first" and also "newest lastchange first" for (c). (c) uses the
  explicit rule. The `--limit` count follows this order.
- **After the import (#857).** On GHD 1.3.0-beta the requester of a ticket can be changed (ticket page Change button, or
  `PUT /api/v1/tickets/{id}/requester`, audited, no email). The policy above does not depend on it, and the importer does
  not make that call. A closed no-account ticket filed under HESK Import can be re-pointed one at a time; a backlog needs a script.
- **Counts and hours.** The dry run and the real run print the account, closed-under-importer and open-guest counts.
  The hours estimate covers the open-guest group only, at 40 per hour, as the brief asked. With
  `--closed-requester guest` a separate line gives the closed guest count and its hours, and those hours are not in the
  estimate. This is a judgement call: confirm it if the estimate should include them. The report's `guest_path` object has
  `account`, `closed_under_importer`, `open_guest`, `closed_guest`, `no_address_or_self`, `hours_at_40_per_hour`.
- **Where `none` goes.** The brief names three groups. Tickets with no usable address file for the key owner and have no
  rate cost, so they sit with the closed group in the order. They are counted separately and not in the closed count.
- **`--closed-requester importer|guest`** (default `importer`) is a visible flag, in `--help` on its own line. Nothing else
  in `--help` changed.
- **Create preview.** `--dry-run --verbose` puts the create request that a real run would send in the report entry as
  `create_request` (group, shape, body). It posts nothing. The offline checks read it to assert the body fields
  (neither `reporter_email` nor `reporter_user_id` for a closed no-account ticket, and the `HESK-Requester` header line).
- **Offline test hook.** `--offline-reference FILE` (hidden from `--help`) reads users, statuses and categories
  from a JSON file instead of the API. Without it an offline run has no accounts and no statuses, and the groups
  could not be tested. `test/ghd-reference.json` holds the test data.
- **Fixtures.** The HESK custom status 6 is now "Duplicate" (1 ticket in the owner's data, terminal for them). T4 has
  this status and no account. `test/set-manual-status.php` maps it to Closed by hand, as a person would. The offline
  run checks that the manual entry survives a dry run and that T4 moves to the closed group. Before the manual edit, T4
  is in the open group. Groups in the main run: account T1; closed_importer T3 (resolved), T4 (Duplicate); none T6;
  open_guest T2, T5, T7, T8, T10.
- **Dry run without GHD categories.** A verbose dry run used to log `create FAIL(no_category)` for a ticket with no
  category target. It is now a note (`no_category_target`), because nothing is posted in a dry run.


## Found by E2E

`test/run-e2e.sh` ran the script for the first time against a real Go Help Desk (the published 1.3.0-beta image).
Every bug below, except number 9 (a test fault), was in the script, was reproduced against the live app, and is fixed. The live app wins over the design.

1. **A fallback never satisfied the refusal rule.** Symptom: `--fallback-category Software` (or `fallback_category`
   in the map) and the same for statuses: the real run still stopped with exit 3 and
   `no target for: category "Legacy"`. Cause: `preflight_map_and_refusal()` listed every unmatched category and status
   whether or not a fallback was set; the fallback was only used later, when the ticket was created. Fix: only an
   unmatched category (or status) with no fallback refuses. The unmatched ones are still counted and reported.
2. **`--attachments-only` called every reply and note file an orphan, and never uploaded it.** Symptom: on T7 `b.txt`
   (a reply file) and `c.png` (a note file) were reported `orphan` and skipped; only the ticket's own file went up.
   Cause: in that mode the script did not read the replies and notes, so no `attachments` string named those files.
   Fix: the replies and notes are always read for the attachment plan (they are still not posted).
3. **`--attachments-only` never uploaded the full text of a cut message.** The `hesk-<trackid>-message.txt` file was
   only made in the same run that created the ticket. A ticket imported without `--attachments` never got it. Fix:
   the already-imported branch uploads it too (once, it is recorded in the state file).
4. **The state file was tied to a target by a run that then refused.** Symptom: a real run without `--yes` (exit 3)
   wrote the state header, and the next run against another `--url` stopped with exit 2
   ("state file belongs to another target"). Fix: the header is written after every refusal, just before the first write.
5. **A state file with a `final` record but no `ticket` record** (a hand edit) printed two PHP warnings per run and
   skipped the ticket without an id. Fix: a ticket counts as complete only with both records; otherwise it is adopted
   by search like a ticket that is not in the state file.
6. **The per-ticket line printed doubled counts** (`replies 2/4 notes 1/2` for 2 replies and 1 note). The totals were
   set before the loop and added to inside it. Fix: only the loop counts.
7. **`Totals: ... skipped 0` after a rerun of 10 skipped tickets.** `tickets.skipped` was never counted. Fix: counted
   where the result is set.
8. **A resumed ticket printed `-` for its tracking number** (`BAT-0050-XYZ -> - created`). Fix: read it from the state
   record.

9. **Step E of `run-e2e.sh` failed once in three runs: ticket 2 had 3 attempts, not 2, and no `Idempotent-Replayed`.**
   Symptom: `ticket 2: 2 attempts, one Idempotency-Key: got '3', wanted '2'`, and no `Idempotent-Replayed: true` in
   `mock.log`; the next two runs passed. Not the importer. Cause: `test/mock-ghd.php` forwards the calls it does not
   fault to the real app, and passed the app's own answer through, including a 429. The app has a per-account write
   budget (`ACTOR_RATE_LIMIT_PER_MINUTE`, 300 a minute, a fixed window opened by the first write, every attempt counted,
   a refused one too), and the steps before E can spend it (B to D write a few hundred times). When the window runs out at the wrong moment, a 429 from the app lands
   on call 5 (ticket 2's create) or call 6 (its retry):
   - 429 on call 5: the mock still answered 502 ("lost answer"), but nothing was committed, so there was nothing to lose.
     Call 6 got 429 again (the window is still shut, `Retry-After` up to 60 s), the importer waited and sent call 7,
     which created the ticket the first time: 3 attempts, no replay header. This is the reported failure.
   - 429 on call 6 only: 3 attempts, and the replay header comes with call 7. Same cause, same failed count.
   The same 429 on call 4 gives ticket 1 six attempts (call 5, the next one, becomes the lost answer). What decides it is where the one-minute window
   falls, so it is rare and does not repeat on request.
   Reproduced without Go Help Desk (`test/run-step-e.sh` against `test/fake-ghd.php`, the same mock and importer).
   With the old mock and an untouched budget, 45 runs on PHP 8.3 and 45 on 7.4 all passed, so the cause is not curl
   timeouts, connection reuse, the mock's counter file, the single-threaded `php -S`, or the importer's retry logic.
   With the budget spent to 290 to 303 of 300 before the run (14 runs, PHP 8.3), 6 failed: at 297 the
   reported failure exactly (ticket 2: 3 attempts, call 5 `upstream 429, client gets 502`, call 7 a plain 201, no
   replay header); at 296 ticket 2 had 3 attempts but the replay header (call 5 committed, call 6 got the 429); at 300
   to 303 ticket 1 had 6 attempts (the 429 landed on call 4). The mock log of the failing run was not kept, so that run
   is explained by this reproduction, not by its own log.
   Fix, in the mock (the importer was right): on `POST /api/v1/tickets` the mock never passes a 429 from the app on. It
   waits `Retry-After` and asks again (up to 90 s; step E runs the importer with `--timeout 120`), so only the faults
   in the mock's header comment reach the importer and call 5 is always a committed create. Step E also checks that
   (`call 5 was a committed create`), saves `mock.log`, the importer output and the attempt list to `E2E_OUT` when a
   check fails, and prints them. The step now lives in `test/step-e.sh`; `test/run-step-e.sh` runs it alone,
   against `test/fake-ghd.php` and `N` times, for this kind of failure (`PRELOAD=K` spends K of the budget first).
   After the fix: the same 16 budget points (288 to 303) on PHP 8.3 and on 7.4, and 45 untouched runs on each, 122 runs,
   all passed (ticket 1: 4 attempts, ticket 2: 2 attempts with the replay header, every time). Not run: the whole of
   `run-e2e.sh` against the real app after moving step E into `step-e.sh` (it needs an image built from the repo, see the
   test README); step E is the same function that ran, against the fake, in those 122 runs.

Wrong in the docs, not in the script: GHD **refuses to switch guest submission on while email is off**
(`email_required`). The README told the operator to unset SMTP (step 6) and to turn guest submission on (step 5)
without an order. The order is: SMTP on, guest submission on, then SMTP off and restart. The setting survives the
restart (the app shows `guest_submission_without_email` in `/admin/security-warnings`, nothing more). README step 6 now says so,
for builds before the #858 fix. On a build with that fix the order is not needed (see "Found by E2E" below, #858).

Changed by #858 (GHD 1.3.0-beta, the fix on the server side): a staff filing for an address with no account while email
is off is no longer refused for the guest switch. The guest ticket is filed with the warning `no_link_sent`. The importer
no longer needs the SMTP-on, switch-on, SMTP-off order on a build that has the fix; that order is kept, in the README, for
builds before it. The preflight refuses on the switch only while email is on (or cannot be read). `no_link_sent` is
counted once per run in the report (`run_notes`), not per ticket. A 400 "guest submission is off" from create stops the run.

Checked live and correct (no change needed): the three requester shapes; `HESK-Requester` for closed tickets filed
for the import account; `notify_customer:false` on every reply, and the server echoes it; 429 with `Retry-After`
(the real limiter answered `waiting 11s`, `waiting 60s` and `waiting 37s` during the batch runs, and `waiting 3600s` for the 41st guest ticket within an hour, as the design says); 503
`scanner_unavailable` with `Retry-After: 60`; 415 `unsupported_type` for `.exe`; Idempotency-Key replay after a lost
answer (`Idempotent-Replayed: true`, no duplicate), also after the state file was deleted and `--no-remote-check` was given;
adoption by search on the trackid; PATCH to Closed, with a Closed ticket still taking tags and uploads;
401 on a bad key (exit 5). Not tested: giving up after 10 answers of 503 (it would take 10 minutes per file).

Also checked live, by hand, outside `run-e2e.sh`: `--no-account self`, `--resolved-as resolved` (HESK Resolved arrives as
Resolved, with Closed untouched), `--subject-prefix`, `--tag ""`, and a structured custom field (`ghd_field_id` in the map,
the field assigned to the category: the value is stored on the ticket, no `warnings`). The 41st guest ticket in an hour gets
`429` with `Retry-After: 3600`.
