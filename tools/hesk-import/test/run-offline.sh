#!/bin/sh
# End-to-end offline check for hesk-import.
#   1. php -l on PHP 7.4 and 8.3
#   2. MariaDB with test/fixtures.sql. On PHP 7.4 and 8.3, with --offline (no GHD calls):
#      a dry run, a manual map edit (test/set-manual-status.php), a dry run -v, an attachment
#      dry run, and a dry run with --closed-requester guest. Then check-offline.php.
# Exits non-zero on any failure. Removes its containers and network on exit.
set -eu

HERE=$(cd "$(dirname "$0")/.." && pwd)
DOCKER=${DOCKER:-docker}
RUN="hiofl$$"
NET="$RUN-net"
DB="$RUN-db"

cleanup() {
    "$DOCKER" rm -f "$DB" >/dev/null 2>&1 || true
    "$DOCKER" network rm "$NET" >/dev/null 2>&1 || true
}
trap cleanup EXIT

fail() {
    echo "FAIL: $*" >&2
    exit 1
}

echo "== 1. php -l (7.4 and 8.3)"
for v in 7.4 8.3; do
    "$DOCKER" run --rm -v "$HERE:/w" -w /w "php:$v-cli" php -l hesk-import.php || fail "php -l on $v"
done
echo "PASS: lint"

echo "== 2. offline end to end"
"$DOCKER" network create "$NET" >/dev/null
"$DOCKER" run -d --name "$DB" --network "$NET" \
    -e MARIADB_ROOT_PASSWORD=r -e MARIADB_DATABASE=hesk mariadb:10.6 >/dev/null

n=0
until "$DOCKER" exec "$DB" mariadb -uroot -pr -h127.0.0.1 -e 'SELECT 1' >/dev/null 2>&1; do
    n=$((n + 1))
    [ "$n" -lt 90 ] || fail "MariaDB did not start"
    sleep 2
done
"$DOCKER" exec -i "$DB" mariadb -uroot -pr < "$HERE/test/fixtures.sql" || fail "loading fixtures"
echo "fixtures loaded"

for v in 7.4-cli 8.3-cli; do
    IMG="hesk-import-test:$v"
    "$DOCKER" build -q --build-arg "PHP=$v" -t "$IMG" -f "$HERE/test/Dockerfile.php" "$HERE/test" >/dev/null \
        || fail "building the test image for $v"
    echo "-- php $v"
    "$DOCKER" run --rm --network "$NET" -v "$HERE:/t" -w /t "$IMG" sh -c '
        set -u
        DBH="$1"
        HESK="php hesk-import.php --hesk-dir test/fakehesk --db-host $DBH --url https://help.example.test --offline --since 2019-01-01 --offline-reference test/ghd-reference.json --map /tmp/out/map.json --state /tmp/out/state.jsonl"
        mkdir -p /tmp/out
        $HESK --dry-run --report /tmp/out/report-first.json > /tmp/out/first.txt 2>&1 || { cat /tmp/out/first.txt; exit 1; }
        php test/set-manual-status.php /tmp/out/map.json || exit 1
        $HESK --dry-run -v --report /tmp/out/report.json > /tmp/out/dryrun.txt 2>&1 || { cat /tmp/out/dryrun.txt; exit 1; }
        $HESK --dry-run --attachments --report /tmp/out/report-att.json > /tmp/out/att.txt 2>&1 || { cat /tmp/out/att.txt; exit 1; }
        $HESK --dry-run --closed-requester guest --report /tmp/out/report-guest.json > /tmp/out/guest.txt 2>&1 || { cat /tmp/out/guest.txt; exit 1; }
        php test/check-offline.php /tmp/out/report-first.json /tmp/out/report.json /tmp/out/map.json \
            /tmp/out/report-att.json /tmp/out/report-guest.json || exit 1
        echo "--- dry run output (main)"
        cat /tmp/out/dryrun.txt
    ' sh "$DB" || fail "offline checks on php $v"
    echo "PASS: offline dry runs and checks on php $v"
done

echo "ALL PASS"
