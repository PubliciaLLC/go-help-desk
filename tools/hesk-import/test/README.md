# Tests for hesk-import

## What runs without Go Help Desk

`run-offline.sh` needs only Docker. It:

1. Runs `php -l hesk-import.php` on PHP 7.4 and 8.3.
2. Starts a MariaDB 10.6 container, loads `fixtures.sql` (the HESK 3.6 layout with the fixture rows).
3. Builds a PHP test image for 7.4 and for 8.3 (`Dockerfile.php`, with `mysqli`).
4. Runs dry runs with `--offline`, so no GHD call is made: a first dry run, a manual map edit (status 6
   "Duplicate" set to Closed, `set-manual-status.php`), a verbose dry run, an attachment dry run, and a dry run with
   `--closed-requester guest`. They read `fakehesk/` and `ghd-reference.json` (users, statuses, categories).
5. Runs `check-offline.php` over the outputs. It checks the request groups and their counts, the processing
   order, the request bodies (a closed no-account ticket has neither `reporter_email` nor `reporter_user_id`),
   the manual map edit, the attachment reasons for T7 (`missing_file`, `orphan`, and the uploads that would happen)
   and the guest policy.

```sh
cd tools/hesk-import
sh test/run-offline.sh
```

It prints `ALL PASS` and exits 0 when everything passes. Otherwise it prints `FAIL: ...` and exits 1.
The containers and the network are removed on exit, even after a failure.

To look at the output by hand, run the same commands with `--map` and `--report` pointing at a
directory that you mount.

## What runs against a real Go Help Desk: `run-e2e.sh`

`run-e2e.sh` needs only Docker (with compose) and `curl` on the host. It starts the published Go Help Desk image
with email off, MariaDB with the fixtures, and runs the importer in a PHP container on the same network. It
checks, with `e2e-tool.php`, what the app really holds, and removes everything it made.

```sh
sh test/run-e2e.sh                       # PHP 8.3
PHP=7.4-cli sh test/run-e2e.sh           # the old floor
NOCURL=1 sh test/run-e2e.sh              # no curl: the streams fallback, including the multipart upload
E2E_PORT=18081 KEEP=1 sh test/run-e2e.sh # another host port; keep the containers to look around
```

| Step | What is checked |
|---|---|
| A | Dry run against the live app: map file, no write call (`-v` log), 0 tickets in the app, manual edits kept on the next dry run |
| B | Real run: ticket count, requester per group, category, priority, status, assignee, closed tickets, header text, replies in order, internal notes, silent replies, tags, the cut 60 KB ticket and reply, HTML to text, UTF-8, no mail (outbox empty) |
| C | Rerun creates nothing; a lost state entry is adopted by search; SIGKILL in the middle of 40 tickets, then resume: no duplicates |
| D | `--attachments-only`: files on the right tickets, `.exe` refused, orphan and missing file reported, second run uploads nothing, scanner unreachable (503, waits 60 s) |
| E | Back-off through `mock-ghd.php`: 429, 503, 500, then a lost answer; same Idempotency-Key, no duplicate; bad key exits 5 |
| F | No `--yes` refuses (3), `--db-pass` refused (2), the key is in no output file, `api()` refuses non-GET in a dry run (exit 70) |

It prints `ALL PASS` and exits 0, or lists the failed checks and exits 1. The fixtures are `fixtures.sql` (shared with
the offline test), `fixtures-e2e.sql` (UTF-8, HTML, a cut reply) and `fixtures-batch.sql` (40 plain tickets in a second
database, and three tickets for the back-off and scanner checks).

Why guest submission needs SMTP for a moment: Go Help Desk refuses to switch guest submission on while email is off.
`run-e2e.sh` starts the app with SMTP set to a dead loopback address, switches guest submission on, then restarts
the app with SMTP unset. The setting survives. No mail can be sent: nothing listens on that address, and no ticket
exists yet.

## What it does not cover

- Anything that calls the GHD API. That is `run-e2e.sh`, above.
- The latin-1 and windows-1252 conversion. The fixture columns are `utf8mb3`, so invalid bytes cannot
  be stored. The fallback in `charset_to_utf8()` is not exercised by the fixtures.
- The stream fallback for HTTP (no `curl`) is covered by `NOCURL=1 sh test/run-e2e.sh`.

## Full recipe against a Go Help Desk (manual)

This follows the design's test plan, with the paths of this directory.

1. Start GHD with SMTP unset, on a network named `ghdt_default`:

   ```sh
   docker compose -p ghdt -f docker/docker-compose.yml up -d --build
   ```

2. Start the HESK database on the same network:

   ```sh
   docker run -d --name heskdb --network ghdt_default \
     -e MARIADB_ROOT_PASSWORD=r -e MARIADB_DATABASE=hesk \
     -v "$PWD/tools/hesk-import/test/fixtures.sql:/docker-entrypoint-initdb.d/fixtures.sql:ro" \
     mariadb:10.6
   ```

3. Set up GHD: `POST /api/v1/setup`, sign in, turn guest submission on, create the `HESK Import` admin key with
   `tickets:write users:read settings:read webhooks:read`, create categories `Hardware` (with a type
   `Printers`) and `Software`, and staff `bob@t.test` plus the requester `jane@t.test`.
   The fixtures use these emails. `alice@t.test` (collaborator) and `old@t.test` (owner with no account)
   are not created in GHD, on purpose.

4. Build the test image and run the script against GHD:

   ```sh
   docker build -q --build-arg PHP=8.3-cli -t hesk-php -f tools/hesk-import/test/Dockerfile.php tools/hesk-import/test
   docker run --rm --network ghdt_default -v "$PWD/tools/hesk-import:/t" -w /t \
     -e GHD_API_KEY="$KEY" hesk-php \
     php hesk-import.php --hesk-dir test/fakehesk --db-host heskdb --url http://app:8080 \
       --allow-http --dry-run --since 2019-01-01 --map /tmp/map.json --state /tmp/state.jsonl --report /tmp/report.json
   ```

   Use `http://app:8080` (the service name on the network), not `localhost`. The origin guard only checks an
   `Origin` header, and the script sends none.

Expected results are in the design's test plan (section 7). The expectations that changed for the 3.6
schema are in `NOTES.md` in the parent directory: the header line `Also on the ticket:` replaces
`HESK-CC:`, and `Hardware > Printers` is no longer matched automatically (HESK categories are flat).
