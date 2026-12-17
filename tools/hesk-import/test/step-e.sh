# Step E of run-e2e.sh (back-off through mock-ghd.php, and the 401 abort), as a function. Sourced by run-e2e.sh (against the
# real app) and by run-step-e.sh (against test/fake-ghd.php, many times over). Not run by itself.
#
# The caller defines: DOCKER P NET W HERE USR IMG DB RESULTS APPURL, and the functions hi step pass fail eq has hasnt count.
#   APPURL      where the importer and the mock reach the app (http://app:8080 in run-e2e.sh)
#   MOCK_IMAGE  PHP image of the mock (default php:8.3-cli)   MOCK_FILE  the mock script in test/ (default mock-ghd.php)
#   E2E_OUT     directory that receives the evidence when a check of this step fails (default $TMPDIR/hiofl-e2e-failed-$P)
#
# When a check fails the step prints the attempt list (every call the mock saw: counter, method, path, Idempotency-Key,
# answer) and the importer's verbose output, and copies mock.log, the importer output and (if there is one) the app's own
# log into E2E_OUT, because the work directory is removed at exit and a flaky failure leaves nothing else to look at.
step_e() {
    E_FAILS_BEFORE=$(grep -c '^FAIL E$' "$RESULTS" || true)
    BEFORE=$(count)
    rm -f "$W/mock-state" "$W/mock.log"
    "$DOCKER" run -d --user "$USR" --name "$P-mock" --network "$NET" -e MOCK_UPSTREAM="$APPURL" -e MOCK_STATE=/work/mock-state -e MOCK_LOG=/work/mock.log \
        -v "$HERE/test:/mocksrc:ro" -v "$W:/work" -w /mocksrc "${MOCK_IMAGE:-php:8.3-cli}" php -S 0.0.0.0:8099 "${MOCK_FILE:-mock-ghd.php}" >/dev/null
    sleep 2
    URL="http://$P-mock:8099"
    rc=0; hi runE --db-name hesk2 --since 2018-01-01 --only BOF-0001-XYZ --only BOF-0002-XYZ --dry-run > "$W/runE0.out" 2>&1 || rc=$?
    eq "dry run through the mock: exit code" "$rc" 0
    # --timeout 120: the mock may hold a request while the app's write budget (a 429 it will not pass on) recovers.
    rc=0; hi runE --db-name hesk2 --since 2018-01-01 --only BOF-0001-XYZ --only BOF-0002-XYZ --yes -v --timeout 120 > "$W/runE1.out" 2>&1 || rc=$?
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
    # The mock answers 502 whatever the app said, so this is the check that the app really made the ticket (a 429 or an
    # error from the app on that call would make the "lost answer" lose nothing, and there would be nothing to replay).
    has "call 5 was a committed create (the app answered 201, the client got 502)" "$W/mock.log" "-> upstream 201, client gets 502 (lost answer)"
    has "the server replayed the lost answer (no duplicate)" "$W/mock.log" "Idempotent-Replayed: true"
    eq "exactly 2 new tickets" "$(( $(count) - BEFORE ))" 2
    printf 'GHD_0000000000000000000000000000000000000000\n' > "$W/badkey"; chmod 600 "$W/badkey"
    rc=0; (KEYF=/work/badkey; hi runF --dry-run > "$W/runE-401.out" 2>&1) || rc=$?
    eq "bad key: exit code 5" "$rc" 5
    has "bad key: says the key is revoked or expired" "$W/runE-401.out" "the API key is revoked or expired"
    "$DOCKER" rm -f "$P-mock" >/dev/null 2>&1 || true
    if [ "$(grep -c '^FAIL E$' "$RESULTS" || true)" -gt "$E_FAILS_BEFORE" ]; then
        OUT=${E2E_OUT:-${TMPDIR:-/tmp}/hiofl-e2e-failed-$P}
        mkdir -p "$OUT"
        for f in mock.log runE0.out runE1.out runE-401.out fake/fake.log; do
            [ -f "$W/$f" ] && cp "$W/$f" "$OUT/$(echo "$f" | tr / -)"
        done
        echo "== step E failed. The attempts the mock saw (counter method path key -> answer):"
        sed 's/^/    /' "$W/mock.log" 2>/dev/null || echo "    (no mock.log)"
        echo "== the importer's waits and retries:"
        grep -E 'waiting|retry in|POST /tickets' "$W/runE1.out" | sed 's/^/    /' || true
        echo "== evidence saved in $OUT"
    fi
}
