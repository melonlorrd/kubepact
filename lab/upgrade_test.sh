#!/bin/sh
set -eu
cd "$(dirname "$0")/upgrade"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
jq -Rn '[inputs | split(" ") | {case:.[0],outcome:(if .[0]=="unprobed" then "acquired" else .[4] end)}]' < plan > "$tmp/complete"

score() {
  jq "$1" "$tmp/complete" > "$tmp/observed"
  jq -n --arg commit test --argjson node '{}' --rawfile plan plan --slurpfile data "$tmp/observed" -f score.jq
}

score '.' | jq -e '.gate and (.rows | length)==27 and ([.rows[] | select(.result=="warning-observed")] | length)==4' >/dev/null
score '.[-1].outcome="contended"' | jq -e '.gate and .rows[-1].result=="unresolved"' >/dev/null
score '.[-1].outcome="unexpected"' | jq -e '(.gate|not) and .rows[-1].result=="mismatch"' >/dev/null
score '.[-2].outcome="acquired"' | jq -e '(.gate|not) and .rows[-2].result=="mismatch"' >/dev/null
score '.[0].outcome="lost"'  | jq -e '(.gate|not) and .rows[0].result=="mismatch"' >/dev/null
score '.[0].outcome="inconclusive"' | jq -e '(.gate|not) and .rows[0].result=="inconclusive"' >/dev/null
if score '.[1:]' >/dev/null 2>&1 || score '.[1]=.[0]' >/dev/null 2>&1; then exit 1; fi
jq -Rn '[inputs | split(" ") | {case:.[0],outcome:.[4]}]' <recovery.plan > "$tmp/recovered"
recovery_score() {
  jq "$1" "$tmp/recovered" > "$tmp/observed"
  jq -n --arg commit test --argjson node '{}' --rawfile plan recovery.plan --slurpfile data "$tmp/observed" -f score.jq
}
recovery_score '.' | jq -e '.gate and (.rows | length)==8 and all(.rows[]; .result=="match")' >/dev/null
recovery_score '(.[] | select(.case=="format-blocked")).outcome="readable"' | jq -e '(.gate|not)' >/dev/null
recovery_score '(.[] | select(.case=="claim-prune")).outcome="inconclusive"' | jq -e '(.gate|not)' >/dev/null
echo "Upgrade and rollback scoring passed"
