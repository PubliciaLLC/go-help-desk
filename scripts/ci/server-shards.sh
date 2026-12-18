#!/usr/bin/env bash
#
# Partitions the top-level tests of backend/internal/server across three CI
# jobs, so no single job runs the whole package under -race.
#
#   parity  every test whose name contains "Parity" or "RoutePolicy". They stay
#           together because the parity REST record is computed once per process.
#   a, b    everything else, dealt round-robin in name order.
#
# Nothing is hard-coded per test. The list comes from `go test -list` on every
# run, so a new test is assigned without anyone editing this file. The check
# mode proves that the three -run patterns CI uses select every test exactly
# once, which is what stops a test from falling through the cracks.
#
# Usage:
#   scripts/ci/server-shards.sh regex SHARD [LISTFILE]
#       print the anchored -run pattern for SHARD (parity, a or b)
#   scripts/ci/server-shards.sh assign [LISTFILE]
#       print one "SHARD<TAB>NAME" line per test
#   scripts/ci/server-shards.sh check [LISTFILE [ASSIGNFILE]]
#       exit 1 unless the three patterns select every test exactly once and the
#       parity shard is exactly the pinned tests
#
# LISTFILE holds `go test -list` output; the test lines are picked out of it.
# Without LISTFILE the script runs `go test -list '.*' ./internal/server/` in
# backend/. ASSIGNFILE is the output of `assign`; check runs assign itself when
# it is not given.
#
# Exit status: 0 on success, 1 when check finds a problem, 2 when invoked
# incorrectly.

set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
backend="$here/../../backend"
pin='Parity|RoutePolicy'

usage() {
  echo "usage: server-shards.sh regex SHARD [LISTFILE] | assign [LISTFILE] | check [LISTFILE [ASSIGNFILE]]" >&2
  exit 2
}

# names [LISTFILE]: the sorted top-level test names, one per line. An empty
# list is not an error here: check reports it, with its message. The list is
# taken with -race, the flag the test runs use, so a test in a race-tagged file
# is in it and gets a shard.
names() {
  local listing
  if [ -n "${1:-}" ]; then
    listing="$(cat -- "$1")"
  else
    listing="$(cd "$backend" && go test -race -list '.*' ./internal/server/)" ||
      { echo "server-shards: go test -list failed" >&2; return 1; }
  fi
  printf '%s\n' "$listing" | { grep -E '^(Test|Fuzz|Example)' || true; } | LC_ALL=C sort
}

# assign [LISTFILE]: "SHARD<TAB>NAME" for every test.
assign() {
  names "${1:-}" | awk -v pin="$pin" '
    $0 ~ pin { print "parity\t" $0; next }
    { rest[n++] = $0 }
    END { for (i = 0; i < n; i++) print (i % 2 == 0 ? "a" : "b") "\t" rest[i] }
  '
}

# pattern SHARD < ASSIGNFILE: the anchored -run pattern for SHARD. Exits 1
# when SHARD has no tests, so an empty shard cannot pass for a valid one.
pattern() {
  awk -F'\t' -v s="$1" '
    $1 == s { out = out (n++ ? "|" : "") $2 }
    END { if (n == 0) exit 1; print "^(" out ")$" }
  '
}

regex() {
  case "${1:-}" in
    parity | a | b) ;;
    *) echo "server-shards: unknown shard '${1:-}' (want parity, a or b)" >&2; exit 2 ;;
  esac
  local re
  re="$(assign "${2:-}" | pattern "$1")" ||
    { echo "server-shards: shard '$1' has no tests" >&2; exit 1; }
  printf '%s\n' "$re"
}

check() {
  # Global on purpose: the EXIT trap runs after this function has returned.
  tmp="$(mktemp -d)"
  trap 'rm -rf "${tmp:-}"' EXIT
  local problems=0

  bad() {
    problems=$((problems + 1))
    echo "server-shards: $*" >&2
  }

  names "${1:-}" >"$tmp/names"
  if [ -n "${2:-}" ]; then
    cp -- "$2" "$tmp/assign"
  else
    assign "${1:-}" >"$tmp/assign"
  fi

  if [ ! -s "$tmp/names" ]; then
    bad "go test -list named no tests"
    return 1
  fi
  if grep -vxE '[A-Za-z_][A-Za-z0-9_]*' "$tmp/names" >"$tmp/odd"; then
    bad "test names that are not plain identifiers:"
    sed 's/^/  /' "$tmp/odd" >&2
  fi
  if [ -n "$(uniq -d "$tmp/names")" ]; then
    bad "test names listed more than once:"
    uniq -d "$tmp/names" | sed 's/^/  /' >&2
  fi

  if awk -F'\t' 'NF != 2 || $1 !~ /^(parity|a|b)$/ { bad = 1 } END { exit bad }' "$tmp/assign"; then
    :
  else
    bad "assignment has a line that is not 'parity|a|b<TAB>name'"
  fi

  # Every listed name is assigned exactly once: the sorted names equal the
  # sorted assigned names as multisets. A dropped name or a repeated one differs.
  cut -f2 "$tmp/assign" | LC_ALL=C sort >"$tmp/assigned"
  if ! cmp -s "$tmp/names" "$tmp/assigned"; then
    bad "assignment does not name each test exactly once (dropped or repeated):"
    diff "$tmp/names" "$tmp/assigned" | sed 's/^/  /' >&2 || true
  fi

  # The three -run patterns are what CI runs. Each must select exactly the
  # tests assigned to it, and together they must select every test once.
  : >"$tmp/hits"
  for s in parity a b; do
    if pattern "$s" <"$tmp/assign" >"$tmp/re.$s"; then
      grep -xE "$(cat "$tmp/re.$s")" "$tmp/names" >"$tmp/hit.$s" || true
    else
      bad "shard '$s' has no tests"
      : >"$tmp/hit.$s"
    fi
    awk -F'\t' -v s="$s" '$1 == s { print $2 }' "$tmp/assign" | LC_ALL=C sort >"$tmp/want.$s"
    if ! cmp -s "$tmp/want.$s" <(LC_ALL=C sort "$tmp/hit.$s"); then
      bad "the -run pattern for '$s' does not select the tests assigned to '$s'"
    fi
    cat "$tmp/hit.$s" >>"$tmp/hits"
  done
  if ! cmp -s "$tmp/names" <(LC_ALL=C sort "$tmp/hits"); then
    bad "the three -run patterns together do not select each test exactly once"
  fi

  # The parity job is exactly the pinned group: no pinned test elsewhere, and no
  # other test in parity.
  grep -E "$pin" "$tmp/names" | LC_ALL=C sort >"$tmp/pinned" || true
  awk -F'\t' '$1 == "parity" { print $2 }' "$tmp/assign" | LC_ALL=C sort >"$tmp/parity"
  if [ ! -s "$tmp/parity" ]; then
    bad "the parity shard is empty"
  elif ! cmp -s "$tmp/pinned" "$tmp/parity"; then
    bad "the parity shard is not exactly the tests matching '$pin'"
  fi

  if [ "$problems" -ne 0 ]; then
    echo "server-shards: $problems problem(s); the shards do not cover the list" >&2
    return 1
  fi
  local counts
  counts="$(awk -F'\t' '{ n[$1]++ } END { print "parity=" n["parity"] + 0, "a=" n["a"] + 0, "b=" n["b"] + 0 }' "$tmp/assign")"
  echo "server-shards: $(wc -l <"$tmp/names" | tr -d ' ') tests, $counts; every test in exactly one shard"
}

case "${1:-}" in
  regex) shift; [ "$#" -ge 1 ] || usage; regex "$@" ;;
  assign) shift; assign "$@" ;;
  check) shift; check "$@" ;;
  *) usage ;;
esac
