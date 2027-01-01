# HESK to Go Help Desk importer

`hesk-import.php` copies tickets, replies, notes and attachments from a HESK 3.x help desk
into a Go Help Desk (GHD) instance. It reads the HESK database and attachment files directly,
and writes to GHD only through the REST API.

Run it on the HESK host, or anywhere that can reach the HESK database and the attachment directory.

Requirements: PHP 7.4 or later with `mysqli`, `json`, and either `curl` or `allow_url_fopen`.
No Composer packages and no `mbstring`.

## 1. What it does and what is lost

The import keeps the ticket text, the replies, the internal notes, the attachments, the status,
the category, the priority and the assignee.

What does not survive as data:

- **Dates.** GHD stamps every object with the import time. The HESK dates appear as text in the
  ticket header (`HESK-Opened`, `HESK-Last-Change`, `HESK-Closed`) and in each reply's first line.
  Reports, SLA history and "created" filters show the import time.
- **Authors.** Every reply and note is written by the key owner, "HESK Import". The real HESK author
  is written in the first line of the reply (`staff: Bob Smith (bob)` or `customer: Jane Doe`).
- **CC and other customers.** GHD cannot take recipients through the API. They appear as an
  `Also on the ticket:` line in the header.
- **Attachments.** GHD attaches files to the ticket only. A file that belonged to a reply or a note
  is uploaded to the ticket, and the reply or note names it in `HESK-Attachments:`.
- **Time tracking, ratings, IP addresses, HESK history events.** Time worked is a header line.
  Ratings are a line on the reply. The HESK history column is one internal note.
- **Collaborators and linked tickets.** Written as header lines (`Collaborators:`, `Linked HESK tickets:`).
- **Knowledge base, canned replies, ticket templates.** Not migrated. Recreate the ones you need in GHD.
- **Customer logins.** HESK customers have no password in GHD. A customer with an account uses
  their GHD account. A guest gets a new link from `/track`.

Each imported ticket also gets the tag `hesk-import` (change it with `--tag`, or `--tag ""` for none).
Archived HESK tickets also get `hesk-archived`.

## 1a. How each requester is filed

A ticket filed for a customer with no account (`reporter_email`) counts against a limit of 40 tickets an
hour. On a GHD build that contains #857 (1.3.0-beta) the requester can be changed after the ticket is created
(see below), but the importer does not rely on that. It picks the path per ticket, from the GHD status the
ticket maps to (see section 5):

| Requester | Target status | Path | Limit |
|---|---|---|---|
| has a GHD account | any | filed for the account (`reporter_user_id`) | none |
| no account | Resolved or Closed | filed for the import account; the header carries `HESK-Requester: Name <email>` so staff can search for it | none |
| no account | open (anything else) | guest ticket (`reporter_email`) | 40 per hour |
| no usable address | any | filed for the import account | none |

Use `--closed-requester guest` to send the closed no-account tickets down the guest path too. That makes
the import slower and gives the customer a guest link to a closed ticket.

Changing the requester afterwards (#857, GHD 1.3.0-beta and later). A closed ticket filed under the import
account can be given its real requester later, one ticket at a time, from the ticket page (the Change button
on the Requester line), or by script with `PUT /api/v1/tickets/{id}/requester`. The script must read the
name and address from the `HESK-Requester: Name <email>` header line itself; the importer does not make this
call. Nobody is emailed, and the change is audited. A typed address with no account still uses one of the
40-an-hour guest units. This is still not practical by hand for 2,000 closed tickets; use a script for a backlog.

Processing order: accounts first, then the closed and no-address tickets (oldest first), then the guest-path
tickets with the newest last change first. The slow guest path therefore runs last and does not hold up the rest.

## 2. Prepare the target

1. **Back up GHD.** Dump the database with `pg_dump` and copy the attachment directory.
2. **Create the matching objects in GHD first.** The script never creates categories or statuses.
   - Categories: one GHD category for each HESK category you want to keep. HESK 3.6 categories are flat.
   - Statuses: GHD must have active statuses named like the HESK ones it should match. The built-in
     HESK statuses fall back to New, In Progress, Pending and Closed.
   - Staff accounts with the same email addresses as the HESK staff.
3. **Add the attachment types HESK used.** The default list in GHD is `.pdf .docx .xlsx .txt .log .jpg .jpeg .png .bmp`.
   A file of another type is refused by GHD and reported as `unsupported_type`.
4. **Raise the attachment size limit** if you need to (`attachment_max_mb`, 1 to 100). The script reads the limit from GHD.
5. **Guest submission can stay off.** A customer with no GHD account is filed as a guest ticket
   (`--no-account guest`, the default) whatever the setting says, while email is off (step 6). GHD sends no
   link then, and says so with a `no_link_sent` warning on each such ticket. The importer counts those
   warnings once in the run and does not treat them as a problem. Leave the setting as it is.
   If email stays on (`--allow-email`), guest submission must be on for these tickets, or GHD refuses them.
6. **Turn email off for the import.** Unset `SMTP_HOST` or `SMTP_FROM` in the GHD environment and restart.
   A ticket created while mail is on sends "ticket received" mail to the requester. The pre-flight check
   refuses to run while email is on, unless you pass `--allow-email`.
   Restore SMTP after the run.
   **Older builds:** a GHD build from before the #858 fix refuses guest tickets while guest submission is off,
   and GHD will not switch guest submission on while email is off (`email_required`). On such a build the
   order is: SMTP on, guest submission on, then SMTP off and restart. The setting survives the restart.
   The run stops at the first refused guest ticket, so it does not spend the hour's 40 units on refusals.
7. **Disable every webhook.** Admin, then Webhooks, untick Enabled. Enable them again after the run.
   The pre-flight check warns about any enabled webhook.
8. **Consider turning SLA tracking off** until the imported open tickets have been triaged.

## 3. Make the import account and key

1. Create an administrator account named `HESK Import` in the GHD admin screens.
2. Sign in as that account. Open **Your account, then API keys** and create a key with these scopes:
   `tickets:write users:read settings:read webhooks:read`.
   Set an expiry a few weeks away.
3. Store the key in a file that only you can read:

   ```sh
   umask 077
   printf '%s\n' 'GHD_xxxxxxxxxxxxxxxx' > ~/hesk-import.key
   ```

   The script warns if the file is readable by other users.

`users:read` and `settings:read` are needed for the pre-flight checks. If the scopes are missing,
the script warns and goes on, except for the user list and the statuses, which it needs.

HESK database password: put it in a file (`--db-pass-file`) or in the environment variable
`HESK_DB_PASS`. The settings file of HESK is read for the rest.

## 4. Dry run

Run this on the HESK host. It reads everything and writes nothing to GHD.

```sh
php hesk-import.php \
  --hesk-dir /var/www/hesk \
  --url https://help.example.com \
  --api-key-file ~/hesk-import.key \
  --dry-run
```

The dry run writes two files in the current directory:

- `hesk-map.json`: the category, status, priority, owner and custom field mapping. Edit it (see section 5).
- `hesk-import-report-YYYYmmdd-HHMMSS.json`: every ticket with what would happen to it.

Before the mapping, the dry run prints the guest path count:

```
Account (reporter_user_id, no rate limit): 1520
Closed under the importer, no account (filed for the import account, no rate limit): 310
Open, no account (guest path, reporter_email, 40 per hour): 1180
Guest path estimate: 1180 open tickets at 40 per hour, about 29.5 hours.
No usable address, or --no-account self (filed for the import account): 0
```

The guest path is the limit that matters. GHD allows 40 tickets an hour per filing account for requesters with no
account, and the limit cannot be changed. A real run waits on each limit by itself. Plan for the hours, or
create accounts for frequent customers first, so they take the fast path.

Fix every `null` category and status in `hesk-map.json`, or set `--fallback-category` and `--fallback-status`.
Run the dry run again until the mapping is clean. The dry run refreshes the file and keeps your edits.

## 5. Edit the map

Each entry has `"ghd"` and `"source"`. The script matches names automatically, and `source` tells you how each entry was filled:

- `auto`: matched by name.
- `default`: the built-in status table (for example HESK "Waiting reply" becomes In Progress).
- `manual`: you edited it. The dry run keeps manual entries.

To set a target yourself, write the path or the name. You do not need ids:

```json
"categories": {
  "3": { "hesk_name": "Printers", "tickets": 41, "ghd": { "path": "Hardware > Printers" }, "source": "manual" }
}
```

```json
"statuses": {
  "1": { "hesk_name": "Waiting reply", "tickets": 9, "ghd": { "name": "In Progress" }, "source": "manual" }
}
```

Set `"source": "manual"` on every entry you edit, so the next dry run keeps it.

The status target also decides the requester path (section 1a). A HESK status with a target of Resolved or
Closed is a closed ticket. Several HESK statuses can map to one GHD status. The header always keeps the
original HESK status name (for example `HESK-Status: Duplicate (6)`).

- **Categories and statuses** must have a target, or the real run stops with exit 3 and lists what is missing.
- **Owners** with no matching GHD account become unassigned. The header says `- no matching account`.
- **Priorities** with no target become `medium`.
- **Custom fields.** Set `"ghd_field_id"` to the id of a GHD custom field definition to send the value
  as a structured custom field. The value also stays in the header.

The map file must match the target. A real run against a different URL stops with exit 2.

## 6. Trial run

Import a few tickets first. Use `--yes`, and limit the count:

```sh
php hesk-import.php --hesk-dir /var/www/hesk --url https://help.example.com \
  --api-key-file ~/hesk-import.key --yes --limit 20 --attachments
```

Open the tickets in the GHD UI. Check the header, the replies, the status, the assignee and the attachments.
Check the report for any failed or skipped entry.

## 7. Real run

```sh
nohup php hesk-import.php --hesk-dir /var/www/hesk --url https://help.example.com \
  --api-key-file ~/hesk-import.key --yes --attachments > import.log 2>&1 &
```

The import is safe to stop and run again with the same command. The state file
(`hesk-import-state.jsonl` in the current directory) records what was created. A rerun
continues where the last one stopped and never creates a ticket twice. Keep the state file. It
is the record of what was imported.

Rate limits are handled by the script: on `429` or `503` it waits for the `Retry-After` time,
prints a `waiting Ns` line, and continues. Do not stop it to wait. GHD allows 300 writes a minute for one key
(about 50 tickets with replies a minute), so a long run will often print `waiting 60s (rate limit: too many
attempts ...)`. That is normal. A `500`, `502`, `504` or a network error is retried 5 times (2, 4, 8, 16, 32 s)
with the same Idempotency-Key, so a lost answer never makes a second ticket.

Useful options:

- `--since 2019-01-01` takes only tickets opened on or after that date.
- `--open-only` takes only tickets that were not resolved in HESK.
- `--only Y8Z-PHV-7RW1` (repeatable) takes only the listed tickets.
- `--no-account self` files requesters with no account as the import account. There is no rate limit,
  but the customer cannot see the ticket. Use it only for customers you will not follow up with.
- `--closed-requester importer|guest` (default `importer`): how closed tickets with no account are filed (section 1a).
- `--resolved-as resolved` makes HESK "Resolved" tickets Resolved, not Closed. The auto-close sweep
  closes them later, after `reopen_window_days`.

The run mails nobody while SMTP and the webhooks are off. Check that before the real run. The script
refuses to start with SMTP on.

## 8. Verify

1. Compare the report totals with HESK: `SELECT COUNT(*) FROM hesk_tickets` (less any you filtered out).
2. Spot-check ten tickets in the GHD UI.
3. Search GHD for a HESK tracking id, for example `Y8Z-PHV-7RW1`. The header line holds the id, so full text search finds it.

## 9. Attachments after the run

`--attachments-only` uploads the files that are still missing, for tickets already imported.
It creates nothing else, and it works on Closed tickets too:

```sh
php hesk-import.php --hesk-dir /var/www/hesk --url https://help.example.com \
  --api-key-file ~/hesk-import.key --yes --attachments-only
```

Run it again after you widen the allowed types in GHD. A second run uploads nothing that is already there.

## 10. Clean up

1. Turn SMTP back on. Enable the webhooks. Set SLA back as it was.
   Guest tickets filed during the import (the `no_link_sent` count in the run output) get a working link with
   the next mail only while guest submission is on. With it off, that link answers 404 (the guest-link rule of
   #424). Turn guest submission on if those customers should be able to follow their tickets.
2. Revoke the API key in GHD. Disable the `HESK Import` account.
3. Keep the state file and the reports with the migration records.
4. Leave HESK read-only for a while, in case someone needs to check a ticket.

## 11. Troubleshooting

| Symptom | Exit | What to do |
|---|---|---|
| `refusing ... without --yes` | 3 | Add `--yes`, or run the dry run again to see the plan. |
| `no target for: category "X"` | 3 | Fix the category in `hesk-map.json`, or set `--fallback-category`. |
| `email is on in Go Help Desk` | 3 | Unset SMTP and restart GHD. Do not pass `--allow-email` unless you accept the mail. |
| `cannot read the email settings of Go Help Desk` | 3 | The app could not say whether email is on (for example a database error on its side). Fix that and run again. Pass `--allow-email` only if you have checked that email is off or you accept the mail. |
| `guest submission is off` | 3 | Two causes. (a) Email is on and `--allow-email` was given: turn email off (step 6), or turn guest submission on. (b) A GHD build before the #858 fix refused a guest ticket with email off. Then, on that build, use the order SMTP on, guest submission on, SMTP off and restart, and run again (section 2, step 6, older builds). The current build needs none of this. |
| `the state file belongs to another target` | 2 | Use a new `--state` file for a new target. |
| `401 ... key is revoked or expired` | 5 | Create a new key and restart with the same `--state`. |
| `waiting 3600s (rate limit: ...)` | 0 | Normal. The 41st guest ticket in an hour gets this. The script resumes by itself. |
| `422 idempotency_key_reused` in the report | 1 | The HESK data changed after the first attempt. Check the ticket named in the report. |
| `415 unsupported_type` in the report | 1 | Skipped. Add the type in GHD, then run `--attachments-only`. |
| `503 scanner_unavailable` after 10 tries | 1 | The malware scanner is down. Run `--attachments-only` later. |
| `rejected:invalid_file` or `rejected:infected` | 0 | GHD refused the file content. It is not retried. |
| `missing_file` in the report | 0 | The file is not in the attachment directory. Check `attach_dir`. |
| `orphan` in the report | 0 | A file no reply, note or ticket string names. It is reported, not uploaded. |
| `HESK query failed` or `cannot connect` | 4 | Check the database settings and the grant for the HESK user. |

Exit codes: 0 finished, 1 some objects failed (see the report), 2 usage or state error,
3 refused before any write, 4 HESK database or files cannot be read, 5 aborted (401, or GHD did not confirm
that a reply stayed silent), 70 internal error.

## Options

Run `php hesk-import.php --help` for the full list. The main ones are `--hesk-dir`, `--url`,
`--api-key-file`, `--db-pass-file`, `--dry-run`, `--yes`, `--attachments`, `--attachments-only`,
`--since`, `--open-only`, `--only`, `--limit`, `--map`, `--state`, `--report`, `--fallback-category`,
`--fallback-status`, `--no-account`, `--resolved-as`, `--timezone`, `--hesk-charset`, `--tag`.

Environment variables: `GHD_URL`, `GHD_API_KEY`, `HESK_DIR`, `HESK_DB_HOST`, `HESK_DB_PORT`,
`HESK_DB_NAME`, `HESK_DB_USER`, `HESK_DB_PREFIX`, `HESK_DB_PASS`. A flag wins over the environment,
and the environment wins over the HESK settings file.

Do not put the key or the database password on the command line. `--api-key` is accepted for one-off
use but prints a warning, and `--db-pass` is refused.
