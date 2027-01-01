# Sourced by accuracy.sh in a private bundle directory.
pod() {
  jq -ne --arg version "$1" --arg claim "$2" --arg migration "$3" --arg schema "$annotate" -f "$suite/postgres.jq"
}

cp "$suite/observe.sh" "$suite/claim.yaml" .
cp "$suite/postgres.lock" .
annotate=no
if [ "$mode" = formats ] || [ "$mode" = schema ] || [ "$mode" = permissions ]; then
  evidence=$root/testdata/upgrade/postgres
  mkdir "$tmp/profiles"
  while read -r version digest; do
    for snapshot in baseline current; do
      if [ "$snapshot" = baseline ] && [ "$version" != 17.6 ]; then continue; fi
      index=postgres-$version.json
      jq -e --arg index "$index" --arg ref "docker.io/library/postgres:$version-alpine" '
        any(.images[]; .index==$index and .reference==$ref)' "$evidence/$snapshot/images.json" >/dev/null
      jq -e --arg digest "$digest" '
        [.manifests[]|select(.platform.os=="linux" and .platform.architecture=="arm64")|.digest]==[$digest]' \
        "$evidence/$snapshot/$index" >/dev/null || die "index differs from pinned ARM64 manifest"
    done
  done < postgres.lock
fi
if [ "$mode" = remount ] || [ "$mode" = permissions ]; then
  cp "$suite/remount.sh" .
  head -n 2 "$suite/postgres.lock" > postgres.lock
  tail -n +2 "$suite/remount.tsv" > cases
  while read -r name storage group policy startup; do
    mkdir "$name"
    pod 17.6 records none > base
    jq -e --arg startup seed --arg group 70 --arg policy default -f "$suite/remount.jq" base > "$name/old.yaml"
    jq -e --arg startup entrypoint --arg group 70 --arg policy default -f "$suite/remount.jq" base > "$name/recovery.yaml"
    pod 17.7 records none > base
    jq -e --arg startup "$startup" --arg group "$group" --arg policy "$policy" -f "$suite/remount.jq" base > "$name/new.yaml"
    if [ "$mode" = permissions ]; then
      profile=$tmp/profiles/$name.json
      jq -e --arg name "$name" --arg storage "$storage" -f "$suite/permissions.jq" "$evidence/permissions/profile.json" > "$profile"
      predict "$name" "$name" --baseline-images "$evidence/baseline" --images "$evidence/current"
    else
      predict "$name" "$name"
    fi
  done < cases
else
  tail -n +2 "$suite/postgres.tsv" | cut -f1-4 > cases
  while read -r name version claim migration; do
    mkdir "$name"
    annotate=no
    if [ "$mode" = schema ] && [ "$migration" != none ]; then annotate=yes; fi
    pod 17.6 records none > "$name/old.yaml"
    pod "$version" "$claim" "$migration" > "$name/new.yaml"
    if [ "$mode" = formats ] || [ "$mode" = schema ]; then
      profile=$tmp/profiles/$name.json
      if [ "$mode" = schema ]; then
        jq --arg name "$name" --slurpfile site "$evidence/schema/profile.json" '
          .dataFormats[0].subject=($name+"/Pod/db/app/db") | . + $site[0]' "$evidence/profile.json" > "$profile"
      else
        jq --arg name "$name" '.dataFormats[0].subject=($name+"/Pod/db/app/db")' "$evidence/profile.json" > "$profile"
      fi
      predict "$name" "$name" --baseline-images "$evidence/baseline" --images "$evidence/current"
    else
      predict "$name" "$name"
    fi
  done < cases
fi
"$tmp/score" "verify-$mode" "$out"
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
