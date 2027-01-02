#!/usr/bin/env bash
#
# Tests scripts/ci/server-shards.sh against a small fixture list, so it runs in
# seconds with no Go toolchain and no database.
#
# The check mode is the guard against a lost test, so the cases that matter
# most are the ones where it must FAIL: a name dropped from the assignment, a
# name assigned twice, a name in the list that the assignment never saw, a
# pinned test moved out of parity, and a list that names a test twice.
#
# Usage: scripts/ci/server-shards-test.sh
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
script="$here/server-shards.sh"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

failures=0
pass() { echo "ok    $1"; }
failed() { echo "FAIL  $1" >&2; failures=$((failures + 1)); }

# The fixture has the shape of `go test -list` output: a trailing "ok" line,
# which must be ignored, and Fuzz and Example names, which count. Two names are
# pinned (Parity, RoutePolicy) and go to the parity shard.
cat >"$tmp/list" <<'EOF'
TestAlpha
TestBeta_RoutePolicyX
TestCharlie
TestDelta
TestEcho_Parity
TestFoxtrot
TestGolf
TestHotel
ExampleIndia
FuzzJuliet
ok  	example.test/backend/internal/server	0.315s
EOF

# The rest, sorted and dealt round-robin: a takes the even positions, b the odd.
want_parity='^(TestBeta_RoutePolicyX|TestEcho_Parity)$'
want_a='^(ExampleIndia|TestAlpha|TestDelta|TestGolf)$'
want_b='^(FuzzJuliet|TestCharlie|TestFoxtrot|TestHotel)$'

# expect_pass DESCRIPTION COMMAND...
expect_pass() {
  local what="$1"; shift
  if "$@" >"$tmp/out" 2>&1; then pass "$what"; else
    failed "$what (exit $?)"; sed 's/^/      /' "$tmp/out" >&2
  fi
}

# expect_fail DESCRIPTION COMMAND...
# A refusal is exit status 1 with a "server-shards:" message. Any other
# non-zero status (a usage error, a crash) is not the check doing its job.
expect_fail() {
  local what="$1"; shift
  local status=0
  "$@" >"$tmp/out" 2>&1 || status=$?
  if [ "$status" -eq 0 ]; then
    failed "$what: the check passed, but it had to fail"
  elif [ "$status" -eq 1 ] && grep -q '^server-shards: ' "$tmp/out"; then
    pass "$what fails the check"
  else
    failed "$what: exit $status, not a refusal from the check"; sed 's/^/      /' "$tmp/out" >&2
  fi
}

# expect_message DESCRIPTION TEXT COMMAND...
# The refusal must say what went wrong, not only that it went wrong.
expect_message() {
  local what="$1" text="$2"; shift 2
  local status=0
  "$@" >"$tmp/out" 2>&1 || status=$?
  if [ "$status" -eq 1 ] && grep -q "^server-shards: $text" "$tmp/out"; then
    pass "$what"
  else
    failed "$what: exit $status, output:"; sed 's/^/      /' "$tmp/out" >&2
  fi
}

expect_pass "a clean list passes the check" "$script" check "$tmp/list"
expect_pass "the check reports the sizes" \
  bash -c "\"$script\" check \"$tmp/list\" | grep -q 'parity=2 a=4 b=4'"

# expect_equal DESCRIPTION GOT WANT
expect_equal() {
  if [ "$2" = "$3" ]; then pass "$1"; else failed "$1: got $2"; fi
}

expect_equal "parity pattern selects the pinned tests" \
  "$("$script" regex parity "$tmp/list")" "$want_parity"
expect_equal "a pattern is the even round-robin positions" \
  "$("$script" regex a "$tmp/list")" "$want_a"
expect_equal "b pattern is the odd round-robin positions" \
  "$("$script" regex b "$tmp/list")" "$want_b"

if "$script" regex c "$tmp/list" >/dev/null 2>&1; then
  failed "an unknown shard name is refused"
else
  pass "an unknown shard name is refused"
fi

"$script" assign "$tmp/list" >"$tmp/assign"

# Mutations. Each is a doctored assignment (or list) that the check must refuse.
grep -v "	TestCharlie$" "$tmp/assign" >"$tmp/m_drop"
expect_fail "a test dropped from the assignment" \
  "$script" check "$tmp/list" "$tmp/m_drop"

{ cat "$tmp/assign"; printf 'b\tTestAlpha\n'; } >"$tmp/m_dup_other"
expect_fail "a test assigned to two shards" \
  "$script" check "$tmp/list" "$tmp/m_dup_other"

{ cat "$tmp/assign"; printf 'a\tTestAlpha\n'; } >"$tmp/m_dup_same"
expect_fail "a test assigned twice to one shard" \
  "$script" check "$tmp/list" "$tmp/m_dup_same"

# A test added since the assignment was made: the list has it, the assignment does not.
"$script" assign "$tmp/list" | grep -v "	TestHotel$" >"$tmp/m_stale"
expect_fail "a test added after the assignment was made" \
  "$script" check "$tmp/list" "$tmp/m_stale"

sed 's/^parity\tTestEcho_Parity$/a\tTestEcho_Parity/' "$tmp/assign" >"$tmp/m_pin"
expect_fail "a pinned test moved out of parity" \
  "$script" check "$tmp/list" "$tmp/m_pin"

sed 's/^a	TestAlpha$/c\tTestAlpha/' "$tmp/assign" >"$tmp/m_label"
expect_fail "an assignment with an unknown shard label" \
  "$script" check "$tmp/list" "$tmp/m_label"

{ cat "$tmp/list"; printf 'TestAlpha\n'; } >"$tmp/list_dup"
expect_fail "a list that names one test twice" "$script" check "$tmp/list_dup"

expect_message "an empty list is refused with its message" "go test -list named no tests" \
  "$script" check /dev/null

# The list is taken with -race, the flag the test runs use: a test in a
# //go:build race file is in the list only if the list is taken with the tag.
# A fake go records its arguments and prints the fixture list.
mkdir "$tmp/bin"
cat >"$tmp/bin/go" <<FAKEGO
#!/usr/bin/env bash
printf '%s\n' "\$*" >"$tmp/go.args"
cat "$tmp/list"
FAKEGO
chmod +x "$tmp/bin/go"
PATH="$tmp/bin:$PATH" "$script" assign >/dev/null
if grep -q '^test -race -list ' "$tmp/go.args"; then
  pass "the test list is taken with -race, as the test runs are"
else
  failed "the test list is taken without -race: $(cat "$tmp/go.args")"
fi

if [ "$failures" -ne 0 ]; then
  echo "server-shards-test: $failures failure(s)" >&2
  exit 1
fi
echo "server-shards-test: all cases pass"
