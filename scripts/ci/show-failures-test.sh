#!/usr/bin/env bash
#
# Tests the "Show output of failing tests" step in .github/workflows/ci.yml
# against recorded `go test -race -json` streams, so the test pins the program
# the workflow actually runs. Needs bash, awk, sed and jq; no Go, no database.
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
# CI_WORKFLOW may name another workflow file; the mutation check uses it to
# run the test against the previous version of the step.
#
# Usage: scripts/ci/show-failures-test.sh
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
wf="${CI_WORKFLOW:-$here/../../.github/workflows/ci.yml}"
streams="$here/testdata/failures/streams"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

failures=0
pass() { echo "ok    $1"; }
failed() { echo "FAIL  $1" >&2; failures=$((failures + 1)); }

# The program is the text between the line ending in `jq -Rrs '` and the line
# `' test.json`, with the indentation of the jq line taken off (the YAML block
# scalar is literal, so nothing else changes). $2 selects the Nth occurrence.
cat >"$tmp/extract.awk" <<'AWK'
/jq -Rrs '$/ {
  k++
  if (k == want) { on = 1; match($0, /[^ ]/); indent = RSTART - 1; next }
}
on && /^ *' test\.json$/ { exit }
on {
  line = $0
  if (substr(line, 1, indent) ~ /^ *$/) line = substr(line, indent + 1)
  print line
}
AWK

program_from() { awk -v want="$2" -f "$tmp/extract.awk" "$1"; }

# The run script of the first step named "Show output of failing tests", with
# the YAML block's indentation removed.
step_script() {
  awk '
    /name: Show output of failing tests/ { want = 1 }
    want && /^ *run: \|$/ {
      match($0, /[^ ]/); rind = RSTART - 1; on = 1; next
    }
    on && /^[^ ]/ { exit }
    on && NF && (match($0, /[^ ]/) - 1) <= rind { exit }
    on { print }
  ' "$1" >"$tmp/block.raw"
  local min=1000 l n
  while IFS= read -r l; do
    [ -n "$l" ] || continue
    n=$(printf '%s' "$l" | sed 's/[^ ].*//' | awk '{print length}')
    [ "$n" -lt "$min" ] && min=$n
  done <"$tmp/block.raw"
  while IFS= read -r l; do
    printf '%s\n' "${l:$min}"
  done <"$tmp/block.raw"
}

# show_output CASE: runs the program on the case's stream, prints the output.
show_output() {
  local case="$1" prog
  prog="$(program_from "$wf" 1)"
  jq -Rrs "$prog" "$streams/$case.json"
}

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

# The step must be the same in both jobs, and it must extract as one program.
occurrences="$(grep -c "jq -Rrs '$" "$wf" || true)"
if [ "$occurrences" = 2 ]; then pass "both show steps are present"; else
  failed "expected 2 show steps, found $occurrences"
fi
a="$(program_from "$wf" 1)"; b="$(program_from "$wf" 2)"
if [ -n "$a" ] && [ "$a" = "$b" ]; then pass "both show steps run the same program"; else
  failed "show steps differ or do not extract"
fi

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

# The step is skipped by `if: failure()` only when an earlier step failed, and
# then no test.json may exist. The step must still exit 0.
script="$tmp/show.sh"
step_script "$wf" >"$script"
mkdir -p "$tmp/no-json" "$tmp/json"
cp "$streams/early.json" "$tmp/json/test.json"
if (cd "$tmp/no-json" && bash -eo pipefail "$script") >"$tmp/nojson.out" 2>&1; then
  if [ -s "$tmp/nojson.out" ]; then
    failed "without test.json the step prints: $(cat "$tmp/nojson.out")"
  else
    pass "without test.json the step exits 0 and prints nothing"
  fi
else
  failed "without test.json the step exits $?"
  sed 's/^/      | /' "$tmp/nojson.out" >&2
fi
if (cd "$tmp/json" && bash -eo pipefail "$script") >"$tmp/withjson.out" 2>&1 \
   && grep -qF "TestAAA_FailsEarly" "$tmp/withjson.out"; then
  pass "with test.json the step prints the failing test"
else
  failed "with test.json the step does not print the failing test"
fi

if [ "$failures" -gt 0 ]; then
  echo "show-failures: $failures check(s) failed" >&2
  exit 1
fi
echo "show-failures: all checks passed"
