#!/usr/bin/env bash
#
# Tests scripts/ci/show-failures.sh against recorded `go test -race -json`
# streams. Needs bash and jq; no Go, no database.
#
# Each stream in testdata/failures/streams was recorded from the fixture
# packages next to it, with the flags the workflow uses (plus -timeout 3s, so
# the hang fixture ends quickly):
#
#   cd scripts/ci/testdata/failures
#   go test -race -json -timeout 3s ./<case> > streams/<case>.json
#
# Every fixture package has a test that passes and logs PASSMARK before the
# failure. Its output must not appear in the step's output.
#
# Usage: scripts/ci/show-failures-test.sh
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
streams="$here/testdata/failures/streams"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

failures=0
pass() { echo "ok    $1"; }
failed() { echo "FAIL  $1" >&2; failures=$((failures + 1)); }

show_output() { "$here/show-failures.sh" "$streams/$1.json"; }

# expect CASE MUST... -- MUST_NOT...: checks the step output for each case.
expect() {
  local case="$1"; shift
  local out="$tmp/out.$case" line bad=0 mode=must
  show_output "$case" >"$out" 2>&1 || true
  for line in "$@"; do
    if [ "$line" = "--" ]; then mode=mustnot; continue; fi
    if [ "$mode" = must ]; then
      grep -qF -- "$line" "$out" || { echo "      missing: $line" >&2; bad=1; }
    else
      grep -qF -- "$line" "$out" && { echo "      unexpected: $line" >&2; bad=1; }
    fi
  done
  if [ "$bad" = 0 ]; then pass "$case"; else
    failed "$case"; sed 's/^/      | /' "$out" >&2
  fi
}

expect early \
  "Failed or unfinished tests: TestAAA_FailsEarly" \
  "EARLYFAIL marker" "early log line" \
  -- "PASSMARK"
expect subtest \
  "TestParent/bad_child" "SUBFAIL marker" \
  -- "PASSMARK"
expect panic \
  "TestPanics" "PANICMARK boom" \
  -- "PASSMARK"
expect race \
  "TestRace" "WARNING: DATA RACE" \
  -- "PASSMARK"
expect builderr \
  "undefined: undefinedSymbolXYZ" \
  -- "PASSMARK"
expect hang \
  "Failed or unfinished tests: TestHangs" "=== RUN   TestHangs" "running tests:" \
  -- "PASSMARK"
expect testmain \
  "TESTMAIN REASON fixture cannot start" \
  -- "PASSMARK"

# The step runs after any failure, and then no test.json may exist.
if out="$("$here/show-failures.sh" "$tmp/none.json" 2>&1)" && [ -z "$out" ]; then
  pass "without test.json it exits 0 and prints nothing"
else
  failed "without test.json: ${out:-non-zero exit}"
fi

if [ "$failures" -gt 0 ]; then
  echo "show-failures: $failures check(s) failed" >&2
  exit 1
fi
echo "show-failures: all checks passed"
