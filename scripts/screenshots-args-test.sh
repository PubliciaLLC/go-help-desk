#!/usr/bin/env bash
# Asserts that scripts/screenshots.sh refuses the --vault invocations it must
# refuse, before it builds or starts anything.
#
# Each case runs a copy of the script inside a throwaway git repository, so the
# checkout's own product tree is never touched. Every case stops before the
# build: either a --vault refusal, or the preflight (Linux only, or the rig
# files missing from the fixture). Runs on macOS too.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
script="$here/screenshots.sh"
fail=0
work=""
trap 'if [ -n "$work" ]; then rm -rf "$work"; fi' EXIT

# make_fixture DIR: a repository with a product tree, the rig and a handbook vault.
make_fixture() {
  local d="$1"
  mkdir -p "$d/scripts" "$d/backend" "$d/frontend/src" "$d/frontend/scripts/screenshots" "$d/docs/handbook"
  cp "$script" "$d/scripts/screenshots.sh"
  printf 'package main\n' > "$d/backend/main.go"
  printf 'export {}\n' > "$d/frontend/src/app.ts"
  printf '// rig\n' > "$d/frontend/scripts/screenshots/capture.mjs"
  printf '# vault\n' > "$d/docs/handbook/README.md"
  git -C "$d" init -q
  git -C "$d" add -A
  git -C "$d" -c user.email=test@example.com -c user.name=test commit -qm fixture
}

# expect NAME WANT_EXIT GREP_PATTERN_OR_- ARGS...: runs the script in fixture $fix
# with ARGS. Fails if the exit status is not WANT_EXIT ("nonzero" or 0), or if the
# output lacks the pattern (or contains it, when the pattern starts with "!").
expect() {
  local name="$1" want="$2" pat="$3" fix="$4"
  shift 4
  local out rc=0
  out="$(cd "$fix" && bash "$fix/scripts/screenshots.sh" "$@" 2>&1)" || rc=$?
  local ok=1
  if [ "$want" = nonzero ]; then
    [ "$rc" -ne 0 ] || ok=0
  else
    [ "$rc" -eq "$want" ] || ok=0
  fi
  if [ "$pat" != - ]; then
    if [[ "$pat" == !* ]]; then
      grep -qF -- "${pat#!}" <<< "$out" && ok=0
    else
      grep -qF -- "$pat" <<< "$out" || ok=0
    fi
  fi
  if [ "$ok" = 1 ]; then
    printf '  ok   %s\n' "$name"
  else
    printf '  FAIL %s (exit %s)\n%s\n' "$name" "$rc" "$(sed 's/^/       /' <<< "$out")"
    fail=1
  fi
}

work="$(mktemp -d "${TMPDIR:-/tmp}/shots-args.XXXXXX")"

# --help documents the flag.
if bash "$script" --help | grep -qF -- '--vault'; then
  printf '  ok   --help documents --vault\n'
else
  printf '  FAIL --help does not mention --vault\n'
  fail=1
fi

clean="$work/clean"
make_fixture "$clean"
expect "--vault with --only is refused before anything else" \
  nonzero "--only" "$clean" --vault --only 05
expect "--vault on a clean tree passes the vault checks (stops at preflight)" \
  nonzero "!clean product tree" "$clean" --vault
expect "--vault on a clean tree does not complain about the vault folder" \
  nonzero "!docs/handbook is not" "$clean" --vault

backend="$work/backend"
make_fixture "$backend"
printf '// edit\n' >> "$backend/backend/main.go"
expect "--vault refuses uncommitted backend/" \
  nonzero "clean product tree" "$backend" --vault

frontend="$work/frontend"
make_fixture "$frontend"
printf '// edit\n' >> "$frontend/frontend/src/app.ts"
expect "--vault refuses uncommitted frontend/src" \
  nonzero "clean product tree" "$frontend" --vault

rig="$work/rig"
make_fixture "$rig"
printf '// rig edit\n' >> "$rig/frontend/scripts/screenshots/capture.mjs"
expect "--vault allows uncommitted rig files (frontend/scripts)" \
  nonzero "!clean product tree" "$rig" --vault
expect "a plain run with a dirty product tree is not refused by the vault checks" \
  nonzero "!clean product tree" "$backend"

novault="$work/novault"
make_fixture "$novault"
git -C "$novault" rm -rq docs/handbook
git -C "$novault" -c user.email=test@example.com -c user.name=test commit -qm 'no vault'
rm -rf "$novault/docs/handbook"
expect "--vault refuses a checkout without docs/handbook" \
  nonzero "docs/handbook is not a directory" "$novault" --vault

# The vault copy is byte-identical to what the rig captured, so the vault import
# must run before optimise (which rewrites png/ in place for --publish). The
# script's main sequence is the only place both calls appear as statements.
v_line="$(grep -n '^  if \[ "\$vault" = 1 \]; then run_logged "\$out/import.log" import_vault; fi$' "$script" | cut -d: -f1 || true)"
o_line="$(grep -n '^  optimise$' "$script" | cut -d: -f1 || true)"
if [ -n "$v_line" ] && [ -n "$o_line" ] && [ "$v_line" -lt "$o_line" ]; then
  printf '  ok   --vault imports the raw PNGs before optimise\n'
else
  printf '  FAIL --vault import must run before optimise (import line: %s, optimise line: %s)\n' "${v_line:-missing}" "${o_line:-missing}"
  fail=1
fi

if [ "$fail" = 0 ]; then
  printf 'all screenshot argument tests passed\n'
else
  printf 'screenshot argument tests FAILED\n' >&2
  exit 1
fi
