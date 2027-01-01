#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
umask 077
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
archive=lab/results/20270101T105545Z-holdout
go build -o "$tmp/kubepact" ./cmd/kubepact
while read -r id; do
  folder=$archive/bundle/$id
  code=0
  "$tmp/kubepact" check "$folder/new.yaml" --baseline "$folder/old.yaml" --namespace "$id" \
    --profile testdata/storage/profiles/arm64.json --upgrade --as-of 2027-01-01T00:00:00Z \
    --format json > "$tmp/result" || code=$?
  cmp "$archive/predictions/$id.json" "$tmp/result"
  jq -e --argjson code "$code" '.gate.exitCode==$code' "$tmp/result" >/dev/null
done < "$archive/bundle/cases"
score() {
  awk -f lab/holdout/score.awk "$archive/predictions.tsv" "$1"
}
score "$archive/observations.tsv" > "$tmp/scored"
cmp "$archive/results.tsv" "$tmp/scored"
sed '$d' "$archive/observations.tsv" > "$tmp/partial"
if score "$tmp/partial" >/dev/null; then exit 1; fi
sed 's/immutable/timeout/' "$archive/observations.tsv" > "$tmp/invalid"
if score "$tmp/invalid" >/dev/null; then exit 1; fi
echo 'Replayed holdout predictions and API decisions'
