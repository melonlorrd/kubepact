#!/bin/sh
set -eu
umask 077
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
public=lab/results/20270101T032435Z-incidents
database=lab/results/20270101T033100Z-postgres
refused() {
  code=0
  "$@" >/dev/null 2>&1 || code=$?
  [ "$code" = 3 ]
}
refused sh lab/accuracy/observe.sh wrong-host
refused sh lab/accuracy.sh incidents "$tmp"
sh lab/accuracy.sh incidents "$tmp/public" >/dev/null
for recorded in "$public"/predictions/*.json; do
  name=$(basename "$recorded" .json)
  sed 's|kubepact/0.9.0 opa/|kubepact/0.11.0 opa/|' "$recorded" > "$tmp/expected"
  cmp "$tmp/expected" "$tmp/public/predictions/$name.json"
  cmp "$public/predictions/$name.exit" "$tmp/public/predictions/$name.exit"
done
cmp "$public/results.tsv" "$tmp/public/results.tsv"

go build -o "$tmp/score" ./lab/accuracy
"$tmp/score" postgres "$database" > "$tmp/scores"
cmp "$database/results.tsv" "$tmp/scores"
cp -R "$database" "$tmp/invalid"
sed 's/undefined-column/timeout/' "$database/observations.tsv" > "$tmp/invalid/observations.tsv"
refused "$tmp/score" postgres "$tmp/invalid"
rm -f "$tmp/invalid/predictions/major.exit"
refused "$tmp/score" verify-postgres "$tmp/invalid"
formats=lab/results/20270101T035216Z-formats
pg=testdata/upgrade/postgres
refused "$tmp/score" verify-formats "$database"
refused "$tmp/score" verify-postgres "$formats"
"$tmp/score" formats "$formats" > "$tmp/scores"
cmp "$formats/results.tsv" "$tmp/scores"

go build -o "$tmp/kubepact" ./cmd/kubepact
tail -n +2 lab/accuracy/postgres.tsv > "$tmp/cases"
while read -r name version claim migration _; do
  jq -ne --arg version "$version" --arg claim "$claim" --arg migration "$migration" \
    -f lab/accuracy/postgres.jq > "$tmp/new.yaml"
  if [ "$name" = major ]; then cmp "$pg/new.yaml" "$tmp/new.yaml"; fi
  jq --arg name "$name" '.dataFormats[0].subject=($name+"/Pod/db/app/db")' "$pg/profile.json" > "$tmp/$name.json"
  code=0
  "$tmp/kubepact" check "$tmp/new.yaml" --baseline "$pg/old.yaml" --upgrade --namespace "$name" \
    --profile "$tmp/$name.json" --baseline-images "$pg/baseline" --images "$pg/current" \
    --format json --as-of 2027-01-01T00:00:00Z > "$tmp/report" || code=$?
  [ "$code" = "$(cat "$formats/predictions/$name.exit")" ]
  sed 's|kubepact/0.10.0 opa/|kubepact/0.11.0 opa/|' "$formats/predictions/$name.json" > "$tmp/expected"
  cmp "$tmp/expected" "$tmp/report"
done < "$tmp/cases"
echo "Incident replay, PostgreSQL predictions, scoring and isolation guards passed"
