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
  sed 's|kubepact/0.9.0 opa/|kubepact/0.12.0 opa/|' "$recorded" > "$tmp/expected"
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

schema=lab/results/20270101T042918Z-schema
refused "$tmp/score" verify-schema "$formats"
refused "$tmp/score" verify-formats "$schema"
"$tmp/score" schema "$schema" > "$tmp/scores"
cmp "$schema/results.tsv" "$tmp/scores"

go build -o "$tmp/kubepact" ./cmd/kubepact
tail -n +2 lab/accuracy/postgres.tsv > "$tmp/cases"
for run in "$formats" "$schema"; do
  while read -r name version claim migration _; do
    annotate=no
    old=$pg/old.yaml
    if [ "$run" = "$schema" ] && [ "$migration" != none ]; then
      annotate=yes
      old=$pg/schema/old.yaml
    fi
    jq -ne --arg version "$version" --arg claim "$claim" --arg migration "$migration" --arg schema "$annotate" \
      -f lab/accuracy/postgres.jq > "$tmp/new.yaml"
    if [ "$name" = major ]; then cmp "$pg/new.yaml" "$tmp/new.yaml"; fi
    if [ "$annotate" = yes ]; then cmp "$pg/schema/$name.yaml" "$tmp/new.yaml"; fi
    jq --arg name "$name" '.dataFormats[0].subject=($name+"/Pod/db/app/db")' "$pg/profile.json" > "$tmp/base"
    if [ "$run" = "$schema" ]; then
      jq -s 'add' "$tmp/base" "$pg/schema/profile.json" > "$tmp/$name.json"
      sed 's|kubepact/0.11.0 opa/|kubepact/0.12.0 opa/|' "$run/predictions/$name.json" > "$tmp/expected"
    else
      cp "$tmp/base" "$tmp/$name.json"
      sed 's|kubepact/0.10.0 opa/|kubepact/0.12.0 opa/|' "$run/predictions/$name.json" > "$tmp/expected"
    fi
    code=0
    "$tmp/kubepact" check "$tmp/new.yaml" --baseline "$old" --upgrade --namespace "$name" \
      --profile "$tmp/$name.json" --baseline-images "$pg/baseline" --images "$pg/current" \
      --format json --as-of 2027-01-01T00:00:00Z > "$tmp/report" || code=$?
    [ "$code" = "$(cat "$run/predictions/$name.exit")" ]
    cmp "$tmp/expected" "$tmp/report"
  done < "$tmp/cases"
done
permissions=lab/results/20270101T101428Z-permissions
remount=lab/results/20270101T100527Z-remount
refused "$tmp/score" verify-permissions "$remount"
refused "$tmp/score" verify-remount "$permissions"
"$tmp/score" permissions "$permissions" > "$tmp/scores"
cmp "$permissions/results.tsv" "$tmp/scores"
cmp "$remount/observations.tsv" "$permissions/observations.tsv"
cp -R "$permissions" "$tmp/swapped"
chmod u+w "$tmp/swapped/predictions/host-entrypoint.json"
cp "$permissions/predictions/host-direct.json" "$tmp/swapped/predictions/host-entrypoint.json"
refused "$tmp/score" verify-permissions "$tmp/swapped"
"$tmp/score" remount "$remount" > "$tmp/scores"
cmp "$remount/results.tsv" "$tmp/scores"
refused "$tmp/score" verify-postgres "$remount"
refused "$tmp/score" verify-remount "$database"
tail -n +2 lab/accuracy/remount.tsv > "$tmp/cases"
remount_pod() {
  jq -ne --arg version "$1" --arg claim records --arg migration none -f lab/accuracy/postgres.jq > "$tmp/pod"
  jq -e --arg group "$2" --arg policy "$3" --arg startup "$4" -f lab/accuracy/remount.jq "$tmp/pod"
}
remount_pod 17.6 70 default seed > "$tmp/old.yaml"
jq 'del(.postgresPermissions)' "$pg/permissions/profile.json" > "$tmp/without.json"
while read -r name storage group policy startup; do
  remount_pod 17.7 "$group" "$policy" "$startup" > "$tmp/new.yaml"
  "$tmp/kubepact" check "$tmp/new.yaml" --baseline "$tmp/old.yaml" --upgrade --namespace "$name" \
    --profile testdata/storage/profiles/arm64.json --format json --as-of 2027-01-01T00:00:00Z > "$tmp/report"
  sed 's|kubepact/0.11.0 opa/|kubepact/0.12.0 opa/|' "$remount/predictions/$name.json" > "$tmp/expected"
  cmp "$tmp/expected" "$tmp/report"
  jq -e --arg name "$name" --arg storage "$storage" -f lab/accuracy/permissions.jq "$pg/permissions/profile.json" > "$tmp/$name.json"
  code=0
  "$tmp/kubepact" check "$tmp/new.yaml" --baseline "$tmp/old.yaml" --upgrade --namespace "$name" \
    --profile "$tmp/$name.json" --baseline-images "$pg/baseline" --images "$pg/current" \
    --format json --as-of 2027-01-01T00:00:00Z > "$tmp/report" || code=$?
  [ "$code" = "$(cat "$permissions/predictions/$name.exit")" ]
  cmp "$permissions/predictions/$name.json" "$tmp/report"
  "$tmp/kubepact" check "$tmp/new.yaml" --baseline "$tmp/old.yaml" --upgrade --namespace "$name" \
    --profile "$tmp/without.json" --baseline-images "$pg/baseline" --images "$pg/current" \
    --format json --as-of 2027-01-01T00:00:00Z > "$tmp/control"
  jq -e -s '.[0].gate.exitCode == 0 and (.[0].results == [.[1].results[] | select(.key.assertion!="storage.permissions")])' \
    "$tmp/control" "$tmp/report" >/dev/null
done < "$tmp/cases"
echo "Incident replay, PostgreSQL predictions, scoring and isolation guards passed"
