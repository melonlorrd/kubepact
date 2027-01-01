#!/bin/sh
set -eu
umask 077
prog=holdout
die() { echo "$prog: $*" >&2; exit 3; }
root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$root"
out=${1:-$root/lab/results/$(date -u +%Y%m%dT%H%M%SZ)-holdout}
tmp=$(mktemp -d)
profile=$root/testdata/storage/profiles/arm64.json
vf_home= live= leftover= finished=
. "$root/lab/common.sh"
. "$root/lab/vm.sh"
host_checks go helm jq shasum awk tar curl nix
build_vf
bash lab/holdout/prepare.sh "$out"
test -s "$out/bundle/cases"
hashes() {
  for f in lab/holdout/* lab/common.sh lab/vm.sh lab/vf.nix lab/isolate.sh testdata/storage/profiles/arm64.json; do
    echo "$(sha "$f")  $f"
  done
  (cd "$out" && for f in binary.sha256 pairs.tsv predictions.tsv predictions/*.json bundle/*/*.yaml bundle/cases bundle/observe.sh; do
    echo "$(sha "$f")  $f"
  done)
  echo "$tool_commit  vfkit-nix"
}
hashes > "$out/predictions.sha256"
chmod a-w "$out/predictions.sha256" "$out"/predictions/* "$out"/predictions.tsv
COPYFILE_DISABLE=1 tar --no-xattrs -cf "$tmp/bundle.tar" -C "$out/bundle" .
start_home
vm=kubepact-$run-upgrade
start_vm offline
read_node
node_matches || die "unexpected guest node"
printf '%s\n' "$node" > "$out/node.json"
"$vf" "$vm" ssh 'mkdir cases && tar -C cases -xf -' < "$tmp/bundle.tar"
"$vf" "$vm" ssh "cd cases && sudo timeout 600 sh observe.sh $vm" > "$tmp/observations"
"$vf" "$vm" ssh 'sudo /usr/local/sbin/kubepact-isolate check offline'
destroy_vm "$vm"
cleanup
[ -z "$leftover" ] || die "cleanup failed"
hashes | cmp -s - "$out/predictions.sha256" || die "predictions or inputs changed"
mv "$tmp/observations" "$out/observations.tsv"
awk -f lab/holdout/score.awk "$out/predictions.tsv" "$out/observations.tsv" > "$out/results.tsv"
cat "$out/results.tsv"
finished=1
