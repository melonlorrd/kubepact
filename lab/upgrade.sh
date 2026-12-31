#!/bin/sh
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
suite=$root/lab/upgrade
profile=$root/testdata/storage/profiles/arm64.json
tmp=$(mktemp -d)
prog=upgrade
vf_home='' live='' leftover='' finished=''
plan=$suite/plan
mode=upgrade
if [ "${1:-}" = --rollback ]; then
  shift
  mode=rollback
  plan=$suite/recovery.plan
fi
die() { echo "$prog: $*" >&2; exit 3; }
. "$root/lab/common.sh"
. "$root/lab/vm.sh"
[ "$#" -le 1 ] || die "expected [--rollback] [new-output-directory]"
out=${1:-$root/lab/results/$(date -u +%Y%m%dT%H%M%SZ)-$mode}
host_checks awk curl go gzip helm jq nix tar
build_vf
mkdir "$out"
mkdir "$out/predictions" "$tmp/bundle"
cd "$root"
go build -o "$tmp/kubepact" ./cmd/kubepact
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o "$tmp/bundle/observe" ./lab/observe
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o "$tmp/marker" ./lab/marker
lock=$root/lab/collect.lock
helm_archive=helm-v4.3.3-linux-arm64.tar.gz
if [ -n "${KUBEPACT_HELM_ARCHIVE:-}" ]; then
  cp "$KUBEPACT_HELM_ARCHIVE" "$tmp/$helm_archive"
else
  curl -qfsSL --max-time 120 --proto '=https' "https://get.helm.sh/$helm_archive" -o "$tmp/$helm_archive"
fi
verify "$helm_archive" "$tmp/$helm_archive"
tar -xzf "$tmp/$helm_archive" -C "$tmp/bundle" --strip-components=1 linux-arm64/helm
[ "$(helm version --template '{{.Version}}')" = v4.3.3 ] || die "Helm 4.3.3 required"
cd "$tmp/bundle"
. "$suite/images.sh"
if [ "$mode" = rollback ]; then
  . "$suite/recovery.sh"
else
  . "$suite/prepare.sh"
fi

started=$(now)
while read -r name assertion verdict reason outcome; do
  code=0
  report=$out/predictions/$name.json
  set --
  case "$name" in
    format-*) set -- --baseline-images original --images current ;;
    moved|republished) set -- --baseline-images original --images replacement ;;
    kept|retag-control|rolling|recreate|unprobed) set -- --baseline-images original --images retained ;;
  esac
  site=$profile
  if [ -f "$name/profile.json" ]; then site=$name/profile.json; fi
  "$tmp/kubepact" check "$name/new.yaml" --baseline "$name/old.yaml" --upgrade --namespace "$name" \
    --profile "$site" --format json --as-of "$started" "$@" > "$report" || code=$?
  [ "$code" -le 1 ] || die "$name: checker exited $code"
  jq -e --arg a "$assertion" --arg v "$verdict" --arg r "$reason" --argjson code "$code" '
    .gate.exitCode == $code and
    ([.results[] | select(.key.assertion==$a)] |
     length==(if $a=="config.refresh" then 2 else 1 end) and
     all(.[]; .verdict==$v and .reasonCode==$r) and
     (map(.key)|unique|length)==length)' "$report" >/dev/null ||
    die "$name: missing, ambiguous or unexpected prediction"
  echo "$code" > "$out/predictions/$name.exit"
done < "$plan"

hashes() {
  (cd "$root" && { printf '%s\n' lab/upgrade.sh lab/collect.lock lab/common.sh lab/vm.sh lab/vf.nix lab/isolate.sh \
    testdata/storage/profiles/arm64.json testdata/upgrade/stateful.yaml
    find lab/upgrade lab/observe lab/marker -type f; } | LC_ALL=C sort |
    while read -r f; do echo "$(sha "$f")  $f"; done)
  (cd "$out" && for f in predictions/*; do echo "$(sha "$f")  $f"; done)
  (cd "$tmp" && find bundle -type f | LC_ALL=C sort | while read -r f; do echo "$(sha "$f")  $f"; done)
  echo "$(sha "$tmp/kubepact")  kubepact"
  echo "$tool_commit  vfkit-nix"
}
hashes > "$out/predictions.sha256"
awk 'length($1)!=64 && $2!="vfkit-nix" {exit 1}' "$out/predictions.sha256" || die "could not hash inputs"
chmod a-w "$out"/predictions/* "$out/predictions.sha256"
COPYFILE_DISABLE=1 tar --no-xattrs -cf "$tmp/bundle.tar" .
start_home
vm=kubepact-$run-upgrade
start_vm offline
read_node
node_matches || die "the node differs from the profile"
"$vf" "$vm" ssh 'mkdir lab && tar -C lab -xf -' < "$tmp/bundle.tar"
"$vf" "$vm" ssh "cd lab && sudo ./observe $vm $mode" > "$tmp/observations"
"$vf" "$vm" ssh 'sudo /usr/local/sbin/kubepact-isolate check offline'
destroy_vm "$vm"
cleanup
[ -z "$leftover" ] || die "cleanup failed"
hashes | cmp -s - "$out/predictions.sha256" || die "predictions or inputs changed"
jq -s . "$tmp/observations" > "$out/observations.json"
jq -n --arg commit "$tool_commit" --argjson node "$node" --rawfile plan "$plan" \
  --slurpfile data "$out/observations.json" -f "$suite/score.jq" > "$out/summary.json"
jq -r '.rows[] | [.case,.predicted,.observed,.result] | @tsv' "$out/summary.json"
finished=1
if jq -e 'any(.rows[]; .result=="mismatch")' "$out/summary.json" >/dev/null; then exit 1; fi
jq -e .gate "$out/summary.json" >/dev/null || exit 2
