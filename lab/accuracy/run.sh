# Sourced by accuracy.sh in a private bundle directory.
pod() {
  jq -ne --arg version "$1" --arg claim "$2" --arg migration "$3" -f "$suite/postgres.jq"
}

cp "$suite/observe.sh" "$suite/postgres.lock" "$suite/claim.yaml" .
tail -n +2 "$suite/postgres.tsv" | cut -f1-4 > cases
while read -r name version claim migration; do
  mkdir "$name"
  pod 17.6 records none > "$name/old.yaml"
  pod "$version" "$claim" "$migration" > "$name/new.yaml"
  predict "$name" "$name"
done < cases
"$tmp/score" verify-postgres "$out"
export DOCKER_CONFIG=$tmp/docker REGISTRY_AUTH_FILE=$tmp/auth.json
mkdir "$DOCKER_CONFIG"
printf '{"auths":{}}\n' > "$REGISTRY_AUTH_FILE"
while read -r version digest; do
  skopeo copy --src-no-creds --preserve-digests --retry-times 2 \
    "docker://docker.io/library/postgres@$digest" "oci-archive:$version.tar:$version-alpine" >/dev/null
  tar -xOf "$version.tar" index.json > "$tmp/index"
  jq -e --arg digest "$digest" --arg tag "$version-alpine" '
    (.manifests|length)==1 and .manifests[0].digest==$digest and
    .manifests[0].annotations["org.opencontainers.image.ref.name"]==$tag' "$tmp/index" >/dev/null ||
    die "unexpected OCI manifest"
  tar -xOf "$version.tar" "blobs/sha256/${digest#sha256:}" > "$tmp/manifest"
  [ "sha256:$(sha "$tmp/manifest")" = "$digest" ] || die "image digest mismatch"
  jq -er '.config.digest' "$tmp/manifest" > "$version.config"
done < postgres.lock
seal
COPYFILE_DISABLE=1 tar --no-xattrs -cf "$tmp/bundle.tar" .
start_home
vm=kubepact-$run-upgrade
start_vm offline
read_node
node_matches || die "the node differs from the profile"
printf '%s\n' "$node" > "$out/node.json"
"$vf" "$vm" ssh 'mkdir lab && tar -C lab -xf -' < "$tmp/bundle.tar"
observation_status=0
"$vf" "$vm" ssh "cd lab && sudo timeout 1200 sh observe.sh $vm" > "$tmp/observations" || observation_status=$?
"$vf" "$vm" ssh 'sudo /usr/local/sbin/kubepact-isolate check offline'
destroy_vm "$vm"
cleanup
[ -z "$leftover" ] || die "cleanup failed"
[ "$observation_status" -eq 0 ] || die "guest measurements failed"
mv "$tmp/observations" "$out/observations.tsv"
