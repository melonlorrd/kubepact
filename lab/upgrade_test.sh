#!/bin/sh
set -eu
cd "$(dirname "$0")/upgrade"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
jq -Rn '[inputs | split(" ") | {case:.[0],outcome:.[4]}]' < plan > "$tmp/complete"

score() {
  jq "$1" "$tmp/complete" > "$tmp/observed"
  jq -n --arg commit test --argjson node '{}' --rawfile plan plan --slurpfile data "$tmp/observed" -f score.jq
}

score '.' | jq -e '.gate and (.rows | length)==18 and ([.rows[] | select(.result=="warning-observed")] | length)==3' >/dev/null
score '.[0].outcome="lost"' | jq -e '(.gate|not) and .rows[0].result=="mismatch"' >/dev/null
score '.[0].outcome="inconclusive"' | jq -e '(.gate|not) and .rows[0].result=="inconclusive"' >/dev/null
if score '.[1:]' >/dev/null 2>&1 || score '.[1]=.[0]' >/dev/null 2>&1; then exit 1; fi
echo "Upgrade scoring passed"
