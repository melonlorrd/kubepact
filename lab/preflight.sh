#!/bin/sh
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
prog=preflight
out=$tmp/check
profile=$root/testdata/storage/profiles/arm64.json
vf_home= live= leftover= finished=
die() { echo "$prog: $*" >&2; exit 3; }
. "$root/lab/vm.sh"
host_checks awk jq nix
build_vf
start_home
vm=kubepact-$run-upgrade
start_vm offline
read_node
node_matches || die "profile mismatch"
printf '%s\n' "$node"
kc get nodes -o json | jq -e 'any(.items[0].status.conditions[]; .type == "Ready" and .status == "True")' >/dev/null
destroy_vm "$vm"
[ -z "$leftover" ] || die "cleanup failed"
finished=1
