#!/bin/sh
# End-to-end test of hesk-import against a REAL Go Help Desk, in Docker. Needs only Docker (with compose).
#
#   sh test/run-e2e.sh
#
# What it does (the same as the manual recipe in test/README.md, automated):
#   - starts Go Help Desk (IMAGE, default the published image; docker/docker-compose.yml plus an override file kept
#     in a temp dir), with email off and guest submission off, on a free host port; first-run setup; the objects the
#     fixtures need; an API key;
#   - starts MariaDB with test/fixtures.sql, fixtures-e2e.sql and fixtures-batch.sql;
#   - runs, and checks, in order:
#       A  dry run against the live app: map file, no write call, no ticket created, manual edits survive
#       B  real run: every group, mapping, header text, replies, tags, truncation, HTML, UTF-8, no mail
#       C  idempotency: rerun, adopt by search after a lost state entry, SIGKILL mid-run then resume
#       D  attachments: --attachments-only, refused .exe, orphan, missing file, rerun, scanner unavailable (503)
#       E  back-off: 429, 503, 500 and a lost answer through test/mock-ghd.php; 401 aborts with exit 5
#       F  safety: no --yes refuses, no key in any output, --db-pass refused, the dry-run guard of api()
#       G  SMTP on and guest submission off: the importer refuses (3) with the guest message, or the email one
#   - removes everything it created (containers, network, volumes, the test image, the temp dir).
#
# Environment:
#   PHP=8.3-cli | 7.4-cli   PHP image for the importer (default 8.3-cli)
#   NOCURL=1                run the importer with curl switched off (tests the streams fallback)
#   E2E_PORT=18080          host port for the app (127.0.0.1 only); pick another one if it is taken
#   IMAGE=hio-ghd:858       Go Help Desk image to run (default: the published ghcr.io image at GHD_VERSION). Use an
#                           image built from the repo, for code newer than the published tag (see test/README.md)
#   GHD_VERSION=1.3.0-beta  tag of the published Go Help Desk image, used when IMAGE is not set
#   KEEP=1                  do not clean up (the script prints what to remove by hand)
#   SKIP_SCANNER=1          skip the scanner-unavailable check (it restarts the app and waits for a 60 s answer)
#
# Exit 0 when every check passed, 1 otherwise. Containers are named hiofl-e2e-<pid>-*.
set -eu

HERE=$(cd "$(dirname "$0")/.." && pwd)
REPO=$(cd "$HERE/../.." && pwd)
COMPOSE_FILE=${COMPOSE_FILE:-$REPO/docker/docker-compose.yml}
DOCKER=${DOCKER:-docker}
PHPV=${PHP:-8.3-cli}
PORT=${E2E_PORT:-18080}
GHD_IMAGE=${IMAGE:-ghcr.io/publiciallc/go-help-desk:${GHD_VERSION:-1.3.0-beta}}
P="hiofl-e2e-$$"
NET="${P}_backend"
IMG="hiofl-e2e-php-$$:$PHPV"
DB="$P-hesk"
W=$(mktemp -d "${TMPDIR:-/tmp}/hiofl-e2e.XXXXXX")
USR="$(id -u):$(id -g)"   # containers write into $W as this user, so cleanup and the key checks work on Linux too
PHPFLAGS=""
[ "${NOCURL:-}" = 1 ] && PHPFLAGS="-d disable_functions=curl_init"
RESULTS="$W/results.txt"
: > "$RESULTS"

[ -f "$COMPOSE_FILE" ] || { echo "no compose file at $COMPOSE_FILE (set COMPOSE_FILE)" >&2; exit 2; }

cleanup() {
    if [ "${KEEP:-}" = 1 ]; then
        echo "KEEP=1: left project $P (docker compose -p $P down -v), containers $DB $P-mock, image $IMG, dir $W"
        return
    fi
    for c in "$DB" "$P-mock" "$P-kill" "$P-scan"; do
        "$DOCKER" rm -f "$c" >/dev/null 2>&1 || true
    done
    if [ -f "$W/env" ]; then
        "$DOCKER" compose -p "$P" --env-file "$W/env" -f "$COMPOSE_FILE" -f "$W/override.yml" down -v --remove-orphans >/dev/null 2>&1 || true
    fi
    "$DOCKER" network rm "$NET" >/dev/null 2>&1 || true
    "$DOCKER" rmi "$IMG" >/dev/null 2>&1 || true
    rm -rf "$W"
}
trap cleanup EXIT

STEP=-
step() { STEP=$1; echo; echo "== $1: $2"; }
pass() { echo "PASS $STEP: $*"; echo "PASS $STEP" >> "$RESULTS"; }
fail() { echo "FAIL $STEP: $*"; echo "FAIL $STEP" >> "$RESULTS"; }
eq() { # eq LABEL GOT WANT
    if [ "$2" = "$3" ]; then pass "$1 ($2)"; else fail "$1: got '$2', wanted '$3'"; fi
}
has() { # has LABEL FILE PATTERN (fixed string)
    if grep -qF -- "$3" "$2"; then pass "$1"; else fail "$1: '$3' not in $2"; fi
}
hasnt() {
    if grep -qF -- "$3" "$2"; then fail "$1: '$3' found in $2"; else pass "$1"; fi
}

# Importer inside the PHP container. hi RUNDIR [args]. URL overrides the target. Writes /work/RUNDIR/*.
hi() {
    run=$1; shift
    mkdir -p "$W/$run"
    "$DOCKER" run --rm --user "$USR" ${CNAME:+--name "$CNAME"} --network "$NET" -v "$HERE:/t:ro" -v "$W:/work" -w /t \
        -e HESK_DB_HOST="$DB" "$IMG" \
        php $PHPFLAGS hesk-import.php --hesk-dir test/fakehesk --url "${URL:-http://app:8080}" --allow-http \
        --api-key-file "${KEYF:-/work/key}" --since 2019-01-01 \
        --map "/work/$run/map.json" --state "/work/$run/state.jsonl" --report "/work/$run/report.json" "$@"
}
tool() {
    "$DOCKER" run --rm --user "$USR" --network "$NET" -v "$HERE:/t:ro" -v "$W:/work" -w /t/test "$IMG" php e2e-tool.php "$@"
}
lines() { n=$(wc -l 2>/dev/null < "$1" | tr -d ' '); echo "${n:-0}"; }
count() { tool count http://app:8080 /work/key; }
compose() { "$DOCKER" compose -p "$P" --env-file "$W/$ENVF" -f "$COMPOSE_FILE" -f "$W/override.yml" "$@"; }
wait_app() {
    n=0
    until curl -fsS "http://127.0.0.1:$PORT/api/v1/site" >/dev/null 2>&1; do
        n=$((n + 1))
        [ "$n" -lt 90 ] || { echo "the app did not answer on port $PORT" >&2; exit 2; }
        sleep 2
    done
}
app_with() { # app_with ENVFILE: recreate only the app container with that env file
    ENVF=$1
    compose up -d app >/dev/null 2>&1
    sleep 3
    wait_app
}

echo "importer on php:$PHPV${NOCURL:+ (curl off)}, app on 127.0.0.1:$PORT ($GHD_IMAGE), project $P, work dir $W"

# ------------------------------------------------------------------ setup
step SETUP "app, database, fixtures"
SECRET=$(head -c 64 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | cut -c1-48)
printf 'BASE_URL=http://localhost:%s\nSESSION_SECRET=%s\n' "$PORT" "$SECRET" > "$W/env"
# Email off for the whole run (env). env.smtp is for step G only: SMTP to a dead loopback address.
cp "$W/env" "$W/env.smtp"
printf 'SMTP_HOST=127.0.0.1\nSMTP_PORT=2525\nSMTP_FROM=noreply@t.test\n' >> "$W/env.smtp"
cp "$W/env" "$W/env.clam"
printf 'CLAMAV_ADDR=tcp://nosuchscanner:3310\n' >> "$W/env.clam"
# Named volumes instead of the repo's ./data bind mounts, a loopback port, no published database port.
cat > "$W/override.yml" <<EOF
services:
  db:
    ports: !reset []
    volumes:
      - pgdata:/var/lib/postgresql/data
  attachments-init:
    image: $GHD_IMAGE
    volumes:
      - attdata:/data/attachments
  app:
    image: $GHD_IMAGE
    ports: !override
      - "127.0.0.1:$PORT:8080"
    volumes:
      - attdata:/data/attachments
volumes:
  pgdata:
  attdata:
EOF
ENVF=env
compose up -d >"$W/compose.log" 2>&1 || { cat "$W/compose.log" >&2; echo "compose up failed" >&2; exit 2; }
wait_app

"$DOCKER" build -q --build-arg "PHP=$PHPV" -t "$IMG" -f "$HERE/test/Dockerfile.php" "$HERE/test" >/dev/null
"$DOCKER" run -d --name "$DB" --network "$NET" -e MARIADB_ROOT_PASSWORD=r -e MARIADB_DATABASE=hesk mariadb:10.6 >/dev/null
tool setup http://app:8080 /work || { echo "first-run setup failed" >&2; exit 2; }
n=0
until "$DOCKER" exec "$DB" mariadb -uroot -pr -h127.0.0.1 -e 'SELECT 1' >/dev/null 2>&1; do
    n=$((n + 1))
    [ "$n" -lt 90 ] || { echo "MariaDB did not start" >&2; exit 2; }
    sleep 2
done
for f in fixtures.sql fixtures-e2e.sql fixtures-batch.sql; do
    "$DOCKER" exec -i "$DB" mariadb -uroot -pr < "$HERE/test/$f" || { echo "loading $f failed" >&2; exit 2; }
done
pass "app up (email off, guest submission off), fixtures loaded"
eq "no ticket yet" "$(count)" 0

# ------------------------------------------------------------------ A
step A "dry run against the live app"
rc=0; hi runA --dry-run -v > "$W/runA.out" 2>&1 || rc=$?
eq "dry run exit code" "$rc" 0
hasnt "dry run sent no POST/PATCH/PUT/DELETE" "$W/runA.out" "POST /"
hasnt "dry run sent no PATCH" "$W/runA.out" "PATCH /"
hasnt "dry run sent no PUT" "$W/runA.out" "PUT /"
hasnt "dry run sent no DELETE" "$W/runA.out" "DELETE /"
has "dry run printed the target" "$W/runA.out" "Target: Go Help Desk"
has "dry run printed the guest path estimate" "$W/runA.out" "Guest path estimate"
has "dry run wrote the map" "$W/runA.out" "Map written"
eq "app still has 0 tickets" "$(count)" 0
tool check-map /work/runA/map.json auto > "$W/a-map.txt" 2>&1 && pass "automatic matches in the map file" || { cat "$W/a-map.txt"; fail "automatic matches in the map file"; }
tool edit-map /work/runA/map.json >/dev/null
rc=0; hi runA --dry-run > "$W/runA2.out" 2>&1 || rc=$?
eq "second dry run exit code" "$rc" 0
tool check-map /work/runA/map.json edited > "$W/a-map2.txt" 2>&1 && pass "manual map edits survive a dry run" || { cat "$W/a-map2.txt"; fail "manual map edits survive a dry run"; }
eq "app still has 0 tickets after the second dry run" "$(count)" 0

# ------------------------------------------------------------------ B
step B "real run, no attachments"
mkdir -p "$W/runB"; cp "$W/runA/map.json" "$W/runB/map.json"
rc=0; hi runB --yes > "$W/runB.out" 2>&1 || rc=$?
eq "real run exit code" "$rc" 0
has "10 tickets created" "$W/runB.out" "tickets created 10, adopted 0, skipped 0, failed 0"
# Guest submission is off, and email is off: every open no-account ticket is a guest ticket with no link (#858).
GUESTN=$(sed -n 's/.*"open_guest": *\([0-9]*\).*/\1/p' "$W/runB/report.json" | head -1)
NOLINK=$(sed -n 's/.*"guest_tickets_filed_without_link": *\([0-9]*\).*/\1/p' "$W/runB/report.json" | head -1)
[ "${GUESTN:-0}" -gt 0 ] && eq "open no-account tickets are guest tickets (guest submission off)" "$NOLINK" "$GUESTN" || fail "no open no-account tickets in the fixtures: '$GUESTN'"
has "the run output counts them once, as guest tickets filed without a link" "$W/runB.out" "Guest tickets filed without a link (email off, expected): $GUESTN"
hasnt "no per-ticket warning note for no_link_sent" "$W/runB/report.json" '"warning:reporter_email"'
eq "guest submission is still off in the app" "$(curl -fsS "http://127.0.0.1:$PORT/api/v1/site" | sed -n 's/.*"guest_submission_enabled": *\([a-z]*\).*/\1/p')" false
has "6 replies and 6 notes created (the history notes count as notes)" "$W/runB.out" "replies created 6 failed 0; notes created 6 failed 0"
tool verify-b http://app:8080 /work/key --examples > "$W/verify-b.txt" 2>&1 && pass "verify-b: every check" || fail "verify-b"
grep -E '^(ok|FAIL):' "$W/verify-b.txt" | sed 's/^/    /'
OUTBOX=$("$DOCKER" exec "$P-db-1" psql -U helpdesk -tAc 'select count(*) from notification_outbox' | tr -d ' ')
HOOKS=$("$DOCKER" exec "$P-db-1" psql -U helpdesk -tAc 'select count(*) from webhook_deliveries' | tr -d ' ')
eq "notification outbox is empty (email off: nothing was queued to send)" "$OUTBOX" 0
eq "no webhook delivery" "$HOOKS" 0
"$DOCKER" logs "$P-app-1" 2>&1 | grep -q 'email disabled' && pass "app log says email is disabled" || fail "app log does not say email is disabled"

# ------------------------------------------------------------------ C
step C "idempotency"
cp "$W/runB/state.jsonl" "$W/runB/state.before"
rc=0; hi runB --yes > "$W/runC1.out" 2>&1 || rc=$?
eq "rerun exit code" "$rc" 0
has "rerun: 0 created, 10 skipped" "$W/runC1.out" "tickets created 0, adopted 0, skipped 10, failed 0"
eq "rerun: ticket count unchanged" "$(count)" 10
cmp -s "$W/runB/state.jsonl" "$W/runB/state.before" && pass "rerun wrote nothing to the state file" || fail "rerun changed the state file"
# Lose every state record of one ticket (HESK id 1): it must be adopted by search, with its replies.
cp "$W/runB/state.jsonl" "$W/runB/state.good"
grep -v -e '"kind":"ticket","hesk":1,' -e '"t":1,' "$W/runB/state.good" > "$W/runB/state.jsonl" || true
rc=0; hi runB --yes > "$W/runC2.out" 2>&1 || rc=$?
eq "adopt run exit code" "$rc" 0
has "ticket adopted by search" "$W/runC2.out" "tickets created 0, adopted 1, skipped 9, failed 0"
has "no reply was created again" "$W/runC2.out" "replies created 0 failed 0; notes created 0 failed 0"
eq "adopt: ticket count unchanged" "$(count)" 10
eq "adopt: Y8Z-PHV-7RW1 still has 4 replies" "$(tool replies http://app:8080 /work/key Y8Z-PHV-7RW1)" 4
# A state file where only the `ticket` record of one ticket is gone (hand edit).
grep -v -e '"kind":"ticket","hesk":3,' "$W/runB/state.good" > "$W/runB/state.jsonl" || true
rc=0; hi runB --yes > "$W/runC3.out" 2>&1 || rc=$?
eq "hand-edited state: exit code" "$rc" 0
hasnt "hand-edited state: no PHP warning" "$W/runC3.out" "Warning:"
eq "hand-edited state: ticket count unchanged" "$(count)" 10
cp "$W/runB/state.good" "$W/runB/state.jsonl"
# SIGKILL in the middle of a batch of 40 tickets, then resume.
mkdir -p "$W/runC"
hi runC --db-name hesk2 --dry-run > "$W/runC0.out" 2>&1 || true
CNAME="$P-kill" hi runC --db-name hesk2 --yes > "$W/runC-kill.out" 2>&1 &
n=0
until [ "$(lines "$W/runC/state.jsonl")" -ge 60 ] || [ "$n" -ge 200 ]; do
    n=$((n + 1)); sleep 0.1
done
"$DOCKER" kill -s KILL "$P-kill" >/dev/null 2>&1 || true
wait || true
KILLED=$(count)
if [ "$KILLED" -lt 50 ] && [ "$KILLED" -gt 10 ]; then
    pass "killed in the middle of the batch ($((KILLED - 10)) of 40 tickets existed)"
else
    fail "the run was not killed in the middle ($KILLED tickets in the app); the kill test proves nothing"
fi
rc=0; hi runC --db-name hesk2 --yes > "$W/runC-resume.out" 2>&1 || rc=$?
eq "resume exit code" "$rc" 0
eq "resume: 50 tickets in all" "$(count)" 50
tool verify-batch http://app:8080 /work/key 40 > "$W/verify-batch.txt" 2>&1 && pass "resume: 40 batch tickets, one each, 3 replies each" || { cat "$W/verify-batch.txt"; fail "resume left duplicates or gaps"; }

# ------------------------------------------------------------------ D
step D "attachments"
rc=0; hi runB --yes --attachments-only -v > "$W/runD1.out" 2>&1 || rc=$?
eq "--attachments-only exit code" "$rc" 0
tool verify-att http://app:8080 /work/key > "$W/verify-att.txt" 2>&1 && pass "files are on the right tickets (a.pdf, b.txt, c.png; the cut message as a .txt)" || { cat "$W/verify-att.txt"; fail "attachments on the wrong tickets"; }
has "the .exe is refused and reported, not fatal" "$W/runB/report.json" "unsupported_type .exe"
has "the missing file is reported" "$W/runB/report.json" "missing_file"
has "the orphan is reported" "$W/runB/report.json" '"reason": "orphan"'
rc=0; hi runB --yes --attachments-only > "$W/runD2.out" 2>&1 || rc=$?
eq "second --attachments-only exit code" "$rc" 0
has "second --attachments-only uploads nothing" "$W/runD2.out" "files uploaded 0 adopted 0"
# Scanner configured but unreachable: the app answers 503 scanner_unavailable with Retry-After: 60.
if [ "${SKIP_SCANNER:-}" != 1 ]; then
    mkdir -p "$W/runS"; cp "$W/runC/map.json" "$W/runS/map.json"
    hi runS --db-name hesk2 --since 2018-01-01 --only BOF-0003-XYZ --yes > "$W/runS1.out" 2>&1 || true
    app_with env.clam
    CNAME="$P-scan" hi runS --db-name hesk2 --since 2018-01-01 --only BOF-0003-XYZ --yes --attachments-only -v > "$W/runS2.out" 2>&1 &
    n=0
    until grep -q 'waiting 60s' "$W/runS2.out" 2>/dev/null || [ "$n" -ge 150 ]; do
        n=$((n + 1)); sleep 0.2
    done
    "$DOCKER" kill -s KILL "$P-scan" >/dev/null 2>&1 || true
    wait || true
    has "scanner down: the app answered 503 to the upload" "$W/runS2.out" "attachments -> 503"
    has "scanner down: the importer waits for Retry-After (60 s)" "$W/runS2.out" "waiting 60s"
    app_with env
    rc=0; hi runS --db-name hesk2 --since 2018-01-01 --only BOF-0003-XYZ --yes --attachments-only > "$W/runS3.out" 2>&1 || rc=$?
    eq "scanner back: exit code" "$rc" 0
    has "scanner back: the file is uploaded" "$W/runS3.out" "files uploaded 1"
    tool verify-att http://app:8080 /work/key > "$W/verify-att2.txt" 2>&1 && pass "BOF-0003-XYZ has its file" || { cat "$W/verify-att2.txt"; fail "BOF-0003-XYZ lacks its file"; }
fi

# ------------------------------------------------------------------ E
step E "back-off and 401"
BEFORE=$(count)
"$DOCKER" run -d --user "$USR" --name "$P-mock" --network "$NET" -e MOCK_UPSTREAM=http://app:8080 -e MOCK_STATE=/work/mock-state -e MOCK_LOG=/work/mock.log \
    -v "$HERE/test:/mocksrc:ro" -v "$W:/work" -w /mocksrc php:8.3-cli php -S 0.0.0.0:8099 mock-ghd.php >/dev/null
sleep 2
URL="http://$P-mock:8099"
rc=0; hi runE --db-name hesk2 --since 2018-01-01 --only BOF-0001-XYZ --only BOF-0002-XYZ --dry-run > "$W/runE0.out" 2>&1 || rc=$?
eq "dry run through the mock: exit code" "$rc" 0
rc=0; hi runE --db-name hesk2 --since 2018-01-01 --only BOF-0001-XYZ --only BOF-0002-XYZ --yes -v > "$W/runE1.out" 2>&1 || rc=$?
URL=
eq "run through the faulty server: exit code" "$rc" 0
has "429 -> waits 2 s" "$W/runE1.out" "waiting 2s (rate limit: injected 429)"
has "503 -> waits 1 s" "$W/runE1.out" "waiting 1s (rate limit: injected 503)"
has "500 -> retries" "$W/runE1.out" "retry in 2s after HTTP 500"
has "lost answer (502) -> retries" "$W/runE1.out" "retry in 2s after HTTP 502"
has "the create was sent 4 times for ticket 1" "$W/mock.log" "4 POST /api/v1/tickets"
K1=$(grep -c ' POST /api/v1/tickets hesk-[0-9a-f]*-t-3001 ' "$W/mock.log" || true)
K2=$(grep -c ' POST /api/v1/tickets hesk-[0-9a-f]*-t-3002 ' "$W/mock.log" || true)
eq "ticket 1: 4 attempts, one Idempotency-Key" "$K1" 4
eq "ticket 2: 2 attempts, one Idempotency-Key" "$K2" 2
KEYS=$(grep ' POST /api/v1/tickets hesk-' "$W/mock.log" | awk '{print $4}' | sort -u | wc -l | tr -d ' ')
eq "two keys in all (the same key on every retry)" "$KEYS" 2
has "the server replayed the lost answer (no duplicate)" "$W/mock.log" "Idempotent-Replayed: true"
eq "exactly 2 new tickets" "$(( $(count) - BEFORE ))" 2
printf 'GHD_0000000000000000000000000000000000000000\n' > "$W/badkey"; chmod 600 "$W/badkey"
rc=0; (KEYF=/work/badkey; hi runF --dry-run > "$W/runE-401.out" 2>&1) || rc=$?
eq "bad key: exit code 5" "$rc" 5
has "bad key: says the key is revoked or expired" "$W/runE-401.out" "the API key is revoked or expired"

# ------------------------------------------------------------------ F
step F "safety"
mkdir -p "$W/runF"; cp "$W/runB/map.json" "$W/runF/map.json"
BEFORE=$(count)
rc=0; hi runF > "$W/runF1.out" 2>&1 || rc=$?
eq "real run without --yes: exit code 3" "$rc" 3
has "real run without --yes: says why" "$W/runF1.out" "without --yes"
eq "real run without --yes: nothing created" "$(count)" "$BEFORE"
rc=0; hi runF --db-pass secret --dry-run > "$W/runF2.out" 2>&1 || rc=$?
eq "--db-pass is refused: exit code 2" "$rc" 2
rc=0; hi runF --api-key "$(cat "$W/key")" --dry-run > "$W/runF3.out" 2>&1 || rc=$?
has "--api-key on the command line warns" "$W/runF3.out" "warning: --api-key puts the key in the process list"
"$DOCKER" run --rm --user "$USR" -v "$HERE:/t:ro" -w /t/test "$IMG" php check-guards.php > "$W/guards.txt" 2>&1 && pass "api() refuses every non-GET in a dry run, and every call offline (exit 70)" || { cat "$W/guards.txt"; fail "dry-run guard"; }
KEYTEXT=$(cat "$W/key")
LEAK=$(grep -rlF -- "$KEYTEXT" "$W" 2>/dev/null | grep -v -e '/key$' || true)
if [ -z "$LEAK" ]; then pass "the API key appears in no output, report, state, map or log file"; else fail "the key is in: $LEAK"; fi

# ------------------------------------------------------------------ G
step G "SMTP on, guest submission off"
BEFORE=$(count)
app_with env.smtp
mkdir -p "$W/runG"; cp "$W/runB/map.json" "$W/runG/map.json"
rc=0; hi runG --dry-run --allow-email > "$W/runG1.out" 2>&1 || rc=$?
eq "--allow-email with guest submission off: exit code 3" "$rc" 3
has "--allow-email with guest submission off: names the guest setting and email" "$W/runG1.out" "guest submission is off in Go Help Desk and email is on"
rc=0; hi runG --dry-run > "$W/runG2.out" 2>&1 || rc=$?
eq "email on without --allow-email: exit code 3" "$rc" 3
has "email on without --allow-email: the email refusal" "$W/runG2.out" "email is on in Go Help Desk"
app_with env
eq "app back with email off: no ticket added by step G" "$(count)" "$BEFORE"

# ------------------------------------------------------------------ summary
echo
echo "== printed examples (full ticket text as it is in the app)"
sed -n '/^==== EXAMPLE/,$p' "$W/verify-b.txt" | head -150
echo
echo "== summary (importer on php:$PHPV${NOCURL:+, curl off})"
BAD=0
for s in SETUP A B C D E F G; do
    p=$(grep -c "^PASS $s\$" "$RESULTS" || true)
    f=$(grep -c "^FAIL $s\$" "$RESULTS" || true)
    [ "$f" -gt 0 ] && BAD=1
    printf '%-6s %3s passed %3s failed\n' "$s" "$p" "$f"
done
if [ "$BAD" -eq 0 ]; then echo "ALL PASS"; exit 0; fi
echo "SOME CHECKS FAILED"
exit 1
