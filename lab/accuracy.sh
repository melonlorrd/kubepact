#!/bin/sh
set -eu
prog=accuracy
die() { echo "$prog: $*" >&2; exit 3; }
case "$#:${1:-}" in
  1:permissions|2:permissions|1:remount|2:remount|1:incidents|2:incidents|1:postgres|2:postgres|1:formats|2:formats|1:schema|2:schema) mode=$1 ;;
  *) die "expected incidents|postgres|formats|schema|remount|permissions [new-output-directory]" ;;
esac
umask 077
root=$(cd "$(dirname "$0")/.." && pwd)
suite=$root/lab/accuracy
profile=$root/testdata/storage/profiles/arm64.json
out=${2:-$root/lab/results/$(date -u +%Y%m%dT%H%M%SZ)-$mode}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
vf_home='' live='' leftover='' finished=''
. "$root/lab/common.sh"
if [ "$mode" != incidents ]; then
  . "$root/lab/vm.sh"
  host_checks awk jq go nix skopeo tar
  build_vf
fi
mkdir -p "$(dirname "$out")"
mkdir "$out" || die "expected a new output directory"
out=$(cd "$out" && pwd)
mkdir "$out/predictions" "$tmp/bundle"
cd "$root"
go build -o "$tmp/kubepact" ./cmd/kubepact
go build -o "$tmp/score" ./lab/accuracy
cd "$tmp/bundle"

predict() {
  code=0
  pair=$1 namespace=$2
  shift 2
  "$tmp/kubepact" check "$pair/new.yaml" --baseline "$pair/old.yaml" --upgrade --namespace "$namespace" \
    --profile "$profile" --format json --as-of 2027-01-01T00:00:00Z "$@" > "$out/predictions/$pair.json" || code=$?
  echo "$code" > "$out/predictions/$pair.exit"
}

hashes() {
  (cd "$root" && for f in lab/accuracy.sh lab/accuracy/* lab/common.sh lab/vm.sh lab/isolate.sh lab/vf.nix \
    testdata/storage/profiles/arm64.json; do echo "$(sha "$f")  $f"; done)
  if [ "$mode" = formats ] || [ "$mode" = schema ] || [ "$mode" = permissions ]; then
    (cd "$root" && for f in testdata/upgrade/postgres/*.json testdata/upgrade/postgres/*/*.json; do
      echo "$(sha "$f")  $f"
    done)
    (cd "$tmp" && for f in profiles/*.json; do echo "$(sha "$f")  $f"; done)
  fi
  (cd "$out" && for f in predictions/*; do echo "$(sha "$f")  $f"; done)
  (cd "$tmp" && { printf '%s\n' kubepact score; find bundle -type f; } | LC_ALL=C sort |
    while read -r f; do echo "$(sha "$f")  $f"; done)
  if [ "$mode" != incidents ]; then echo "$tool_commit  vfkit-nix"; fi
}

seal() {
  hashes > "$out/predictions.sha256"
  awk 'length($1)!=64 && $2!="vfkit-nix" {exit 1}' "$out/predictions.sha256" || die "could not hash inputs"
  chmod a-w "$out"/predictions/* "$out/predictions.sha256"
}

if [ "$mode" = incidents ]; then
  awk -F '\t' '$3=="pair" {print $4}' "$suite/incidents.tsv" > "$tmp/cases"
  while read -r name; do
    mkdir "$name"
    jq -ner --arg case "$name" --argjson candidate false -f "$suite/incidents.jq" > "$name/old.yaml"
    jq -ner --arg case "$name" --argjson candidate true -f "$suite/incidents.jq" > "$name/new.yaml"
    predict "$name" apps
  done < "$tmp/cases"
  seal
else
  . "$suite/run.sh"
fi
hashes | cmp -s - "$out/predictions.sha256" || die "predictions or inputs changed"
"$tmp/score" "$mode" "$out" > "$out/results.tsv"
cat "$out/results.tsv"
finished=1
