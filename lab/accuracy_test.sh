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
  sed 's|kubepact/0.9.0 opa/|kubepact/0.10.0 opa/|' "$recorded" > "$tmp/expected"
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
echo "Incident replay, PostgreSQL scoring and isolation guards passed"
