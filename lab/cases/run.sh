# Sourced by use-cases.sh for an explicitly requested VM run.
prog=use-cases
vf_home= live= leftover= finished=
out=$2
. "$root/lab/vm.sh"
host_checks awk jq nix tar
build_vf
suite=$root/lab/cases
mkdir "$out" "$tmp/bundle"
cases > "$out/predictions.tsv"
jq -n -f "$suite/resources.jq" > "$tmp/resources"
jq -r 'keys[]' "$tmp/resources" > "$tmp/names"
while read -r resource; do
  case "$resource" in ''|*[!a-z0-9-]*) die "invalid resource name" ;; esac
  jq -e --arg key "$resource" '.[$key]' "$tmp/resources" > "$tmp/bundle/$resource.json"
done < "$tmp/names"
cp "$suite/observe.sh" "$tmp/bundle/"
hashes() {
  (cd "$root" && for file in lab/use-cases.sh lab/operator-cases.lock lab/major-upgrades.lock lab/cases/* \
      lab/common.sh lab/vm.sh lab/isolate.sh lab/vf.nix testdata/storage/profiles/arm64.json; do
    echo "$(sha "$file")  $file"
  done)
  (cd "$tmp" && for file in kubepact bundle/*; do echo "$(sha "$file")  $file"; done)
  echo "$(sha "$out/predictions.tsv")  predictions.tsv"
  echo "$tool_commit  vfkit-nix"
}
hashes > "$out/predictions.sha256"
awk 'length($1)!=64 && $2!="vfkit-nix" {exit 1}' "$out/predictions.sha256" || die "could not hash inputs"
chmod a-w "$out"/predictions.*
COPYFILE_DISABLE=1 tar --no-xattrs -cf "$tmp/bundle.tar" -C "$tmp/bundle" .
start_home
vm=kubepact-$run-upgrade
start_vm offline
read_node
node_matches || die "the node differs from the profile"
printf '%s\n' "$node" > "$out/node.json"
"$vf" "$vm" ssh 'mkdir lab && tar -C lab -xf -' < "$tmp/bundle.tar"
observation_status=0
"$vf" "$vm" ssh "cd lab && sudo sh observe.sh $vm" > "$out/observations" || observation_status=$?
"$vf" "$vm" ssh 'sudo /usr/local/sbin/kubepact-isolate check offline'
destroy_vm "$vm"
cleanup
[ -z "$leftover" ] || die "cleanup failed"
hashes | cmp -s - "$out/predictions.sha256" || die "predictions or inputs changed"
[ "$observation_status" -eq 0 ] || die "guest observations incomplete"
finished=1
diff -u "$suite/expected" "$out/observations"
echo "All chart case observations matched. Guest deleted and inputs verified."
