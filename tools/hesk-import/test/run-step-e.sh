#!/bin/sh
# Step E of run-e2e.sh (back-off: 429, 503, 500, a lost answer through mock-ghd.php; bad key -> exit 5) on its own, as many
# times as you like, WITHOUT Go Help Desk: the upstream is test/fake-ghd.php. Needs only Docker.
#
#   sh test/run-step-e.sh                 one run
#   N=40 sh test/run-step-e.sh            forty runs in a row, each from scratch
#
# Environment:
#   N=1                     iterations
#   PHP=8.3-cli | 7.4-cli   PHP image for the importer; MOCK_IMAGE (default php:$PHP) for the mock
#   LIMIT=300  WINDOW=60    the fake's per-account write budget (the real app: 300 writes a minute); LIMIT=0 turns it off
#   PRELOAD=K PRELOAD_STEP=1      spend K attempts of the budget before iteration 1, K+STEP before iteration 2, and so on.
#                           This is how the budget is "used up by the steps before E". With PRELOAD_STEP=1 and K from LIMIT-W
#                           to LIMIT (W is the number of writes of one run, about 8), the budget runs out at every
#                           write of the run in turn.
#   MOCK_FILE=mock-ghd.php  the mock script (in test/)
#   E2E_PREFIX=hiofl-e2e-e-$$   prefix of the container, network and image names
#   E2E_OUT=DIR             where the evidence of a failing iteration goes (default $TMPDIR/hiofl-e2e-failed-<prefix>)
#   KEEP=1                  do not clean up
#
# Exit 0 when every iteration passed. Prints one line per iteration and a summary; for a failing iteration it also prints
# the mock's attempt list and keeps the logs (see step-e.sh).
set -eu

HERE=$(cd "$(dirname "$0")/.." && pwd)
DOCKER=${DOCKER:-docker}
PHPV=${PHP:-8.3-cli}
N=${N:-1}
P=${E2E_PREFIX:-hiofl-e2e-e-$$}
NET="${P}_net"
IMG="$P-php:$PHPV"
DB="$P-hesk"
APP="$P-app"
APPURL="http://$APP:8080"
MOCK_IMAGE=${MOCK_IMAGE:-php:$PHPV}
LIMIT=${LIMIT:-300}
WINDOW=${WINDOW:-60}
W=$(mktemp -d "${TMPDIR:-/tmp}/hiofl-e2e-e.XXXXXX")
chmod 777 "$W"
USR="$(id -u):$(id -g)"
RESULTS="$W/results.txt"
: > "$RESULTS"
KEYTEXT=GHD_1111111111111111111111111111111111111111
printf '%s\n' "$KEYTEXT" > "$W/key"; chmod 600 "$W/key"

cleanup() {
    if [ "${KEEP:-}" = 1 ]; then
        echo "KEEP=1: left $DB $APP $P-mock, network $NET, image $IMG, dir $W"
        return
    fi
    for c in "$DB" "$APP" "$P-mock"; do
        "$DOCKER" rm -f "$c" >/dev/null 2>&1 || true
    done
    "$DOCKER" network rm "$NET" >/dev/null 2>&1 || true
    "$DOCKER" rmi "$IMG" >/dev/null 2>&1 || true
    rm -rf "$W"
}
trap cleanup EXIT

STEP=E
pass() { echo "PASS $STEP: $*" >> "$W/checks.txt"; echo "PASS $STEP" >> "$RESULTS"; }
fail() { echo "FAIL $STEP: $*"; echo "FAIL $STEP: $*" >> "$W/checks.txt"; echo "FAIL $STEP" >> "$RESULTS"; }
eq() { if [ "$2" = "$3" ]; then pass "$1 ($2)"; else fail "$1: got '$2', wanted '$3'"; fi; }
has() { if grep -qF -- "$3" "$2"; then pass "$1"; else fail "$1: '$3' not in $2"; fi; }
hasnt() { if grep -qF -- "$3" "$2"; then fail "$1: '$3' found in $2"; else pass "$1"; fi; }

hi() {
    run=$1; shift
    mkdir -p "$W/$run"
    "$DOCKER" run --rm --user "$USR" --network "$NET" -v "$HERE:/t:ro" -v "$W:/work" -w /t \
        -e HESK_DB_HOST="$DB" "$IMG" \
        php hesk-import.php --hesk-dir test/fakehesk --url "${URL:-$APPURL}" --allow-http \
        --api-key-file "${KEYF:-/work/key}" --since 2019-01-01 \
        --map "/work/$run/map.json" --state "/work/$run/state.jsonl" --report "/work/$run/report.json" "$@"
}
count() { n=$(grep -o '"tn"' "$W/fake/tickets.json" 2>/dev/null | wc -l | tr -d ' '); echo "${n:-0}"; }
fakestats() { "$DOCKER" exec "$APP" php -r 'echo file_get_contents("http://127.0.0.1:8080/__fake/stats");'; }

. "$HERE/test/step-e.sh"

echo "step E alone: importer php:$PHPV, mock ${MOCK_IMAGE}/${MOCK_FILE:-mock-ghd.php}, fake budget $LIMIT/$WINDOW s, $N iteration(s), prefix $P"
"$DOCKER" network create "$NET" >/dev/null
"$DOCKER" build -q --build-arg "PHP=$PHPV" -t "$IMG" -f "$HERE/test/Dockerfile.php" "$HERE/test" >/dev/null
"$DOCKER" run -d --name "$DB" --network "$NET" -e MARIADB_ROOT_PASSWORD=r -e MARIADB_DATABASE=hesk mariadb:10.6 >/dev/null
"$DOCKER" run -d --user "$USR" --name "$APP" --network "$NET" -e FAKE_DIR=/work/fake -e FAKE_LIMIT="$LIMIT" -e FAKE_WINDOW="$WINDOW" -e FAKE_KEY="$KEYTEXT" \
    -v "$HERE/test:/fakesrc:ro" -v "$W:/work" -w /fakesrc "${FAKE_IMAGE:-php:8.3-cli}" php -S 0.0.0.0:8080 fake-ghd.php >/dev/null
n=0
until "$DOCKER" exec "$DB" mariadb -uroot -pr -h127.0.0.1 -e 'SELECT 1' >/dev/null 2>&1; do
    n=$((n + 1))
    [ "$n" -lt 90 ] || { echo "MariaDB did not start" >&2; exit 2; }
    sleep 2
done
for f in fixtures.sql fixtures-e2e.sql fixtures-batch.sql; do
    "$DOCKER" exec -i "$DB" mariadb -uroot -pr < "$HERE/test/$f" || { echo "loading $f failed" >&2; exit 2; }
done

BAD=0
i=0
while [ "$i" -lt "$N" ]; do
    i=$((i + 1))
    rm -rf "$W/runE" "$W/runF" "$W/fake/tickets.json" "$W/fake/limit.json" "$W/fake/fake.log" "$W/checks.txt"
    mkdir -p "$W/fake"
    if [ -n "${PRELOAD:-}" ]; then
        K=$((PRELOAD + (i - 1) * ${PRELOAD_STEP:-1}))
        "$DOCKER" exec "$APP" php -r 'file_get_contents("http://127.0.0.1:8080/__fake/preload?n='"$K"'");'
    else
        K=0
    fi
    START=$(date +%s)
    before=$(grep -c '^FAIL E$' "$RESULTS" || true)
    step_e > "$W/iter.out" 2>&1 || echo "step_e exited $?" >> "$W/iter.out"
    after=$(grep -c '^FAIL E$' "$RESULTS" || true)
    SECS=$(( $(date +%s) - START ))
    WRITES=$(grep -c . "$W/fake/fake.log" 2>/dev/null || true)
    if [ "$after" -gt "$before" ]; then
        BAD=$((BAD + 1))
        echo "iteration $i: FAIL (preload $K, ${SECS}s, ticket 1: $K1 attempts, ticket 2: $K2 attempts)"
        cat "$W/iter.out"
    else
        echo "iteration $i: ok   (preload $K, ${SECS}s, ticket 1: $K1 attempts, ticket 2: $K2 attempts, fake saw $WRITES writes, $(grep -c ' -> 429' "$W/fake/fake.log" 2>/dev/null || true) of them refused)"
    fi
done
echo "== summary: $((N - BAD)) of $N iterations passed (importer php:$PHPV, mock $MOCK_IMAGE)"
[ "$BAD" -eq 0 ]
