#!/usr/bin/env bash
#
# Names the failed tests in a `go test -json` stream and prints their output and
# the build output, so the log says what failed. The full stream stays in the
# uploaded artifact. Prints nothing when the file does not exist: a job can fail
# before any test ran.
#
# Usage: scripts/ci/show-failures.sh [test.json]
set -euo pipefail

json="${1:-test.json}"
[ -f "$json" ] || exit 0
jq -Rrs '
  [split("\n")[] | fromjson?] as $ev
  | (reduce ($ev[] | select(.Test and (.Action == "pass" or .Action == "skip"))) as $e ({}; .["\($e.Package) \($e.Test)"] = true)) as $ok
  | ([$ev[] | select(.Action == "fail" and (.Test | not)) | .Package] | unique) as $badpkg
  | ([$ev[] | select(.Action == "run" and (.Package as $p | $badpkg | index($p)) and ($ok["\(.Package) \(.Test)"] | not)) | .Test] | unique) as $failed
  | "Failed or unfinished tests: \($failed | join(", "))",
    ($ev[] | select(.Output and (.Package as $p | $badpkg | index($p)) and ((.Test | not) or ($ok["\(.Package) \(.Test)"] | not))) | .Output | rtrimstr("\n")),
    ($ev[] | select(.Action == "build-output") | .Output | rtrimstr("\n"))
' "$json"
