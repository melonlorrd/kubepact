#!/bin/sh
# Build both CLIs and check synthetic upgrades with local evidence only.
set -eu
umask 077
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
. "$root/lab/common.sh"
go build -o "$tmp/" ./cmd/kubepact ./cmd/kubepact-images
old=$root/testdata/upgrade/old.yaml
new=$root/testdata/upgrade/new.yaml
profile=$root/testdata/storage/profiles/arm64.json
fixture=$root/testdata/nonroot/releases/0.24.1
mkdir "$tmp/images"
cp -R "$fixture/indexes" "$fixture/blobs" "$tmp/images/"
jq '{apiVersion,images,blobs}' "$fixture/release.json" > "$tmp/images/images.json"
[ "$("$tmp/kubepact-images" --list "$old" "$new")" = ghcr.io/dexidp/dex:v2.44.0 ]

check_case() {
  label=$1 expected=$2 reason=$3 baseline=$4 candidate=$5
  shift 5
  status=0
  "$tmp/kubepact" check "$candidate" --baseline "$baseline" --namespace apps --profile "$profile" \
    --upgrade --strict --format json --as-of 2026-12-30T00:00:00Z "$@" > "$tmp/report.json" || status=$?
  [ "$status" -eq "$expected" ]
  jq -e --arg reason "$reason" --argjson code "$expected" \
    '.gate.exitCode == $code and any(.results[]; .reasonCode == $reason)' "$tmp/report.json" >/dev/null
  printf '%-24s %s  %s\n' "$label" "$status" "$reason"
}

check_case unchanged 0 SERVICE_COMPATIBLE "$old" "$old" --images "$tmp/images"
check_case mixed 2 SERVICE_TRANSITION_GAP "$old" "$new" --images "$tmp/images"
jq -e '[.facts[] | select(.id | contains("#service.transition")) | .value] | sort |
  (map(select(.=="matched"))|length)==2 and (map(select(.=="port-missing"))|length)==2' "$tmp/report.json" >/dev/null
{ cat "$old"; echo '---'; cat testdata/upgrade/hook.yaml; } > "$tmp/migration.yaml"
check_case pre-upgrade 1 HOOK_TOO_LATE "$old" "$tmp/migration.yaml" --images "$tmp/images"
sed 's/app: gateway/app: replacement/g' "$old" > "$tmp/selector.yaml"
check_case immutable 1 SELECTOR_IMMUTABLE "$old" "$tmp/selector.yaml" --images "$tmp/images"
cat > "$tmp/db.yaml" <<'YAML'
apiVersion: v1
kind: Pod
metadata: {name: db}
spec:
  containers:
  - name: db
    image: example.invalid/db:stable
    volumeMounts: [{name: data, mountPath: /var/lib/db}]
  volumes: [{name: data, persistentVolumeClaim: {claimName: database}}]
YAML

capture() {
  dir=$tmp/$1
  mkdir -p "$dir/blobs"
  jq -nc --arg path "$2" --arg version "${3:-v1}" '{config:{Env:["PGDATA="+$path,"BUILD="+$version]}}' > "$tmp/config"
  config=$(sha "$tmp/config")
  cp "$tmp/config" "$dir/blobs/$config"
  jq -nc --arg hash "sha256:$config" --argjson size "$(wc -c < "$tmp/config")" \
    '{schemaVersion:2,config:{digest:$hash,size:$size,mediaType:"application/vnd.oci.image.config.v1+json"},layers:[]}' > "$tmp/manifest"
  manifest=$(sha "$tmp/manifest")
  cp "$tmp/manifest" "$dir/blobs/$manifest"
  jq -nc --arg hash "sha256:$manifest" --argjson size "$(wc -c < "$tmp/manifest")" \
    '{schemaVersion:2,manifests:[{digest:$hash,size:$size,mediaType:"application/vnd.oci.image.manifest.v1+json",platform:{os:"linux",architecture:"arm64"}}]}' > "$dir/index"
  jq -nc --arg hash "sha256:$(sha "$dir/index")" \
    '{apiVersion:"kubepact.dev/v1alpha1",blobs:"blobs",images:[{reference:"example.invalid/db:stable",index:"index",digest:$hash}]}' > "$dir/images.json"
}
capture historical /var/lib/db/data
capture stable /var/lib/db/data
capture republished /srv/db
check_case rollback 0 ROLLBACK_DIGEST_MATCH "$tmp/db.yaml" "$tmp/db.yaml" --baseline-images "$tmp/historical" --images "$tmp/stable"
check_case republished 1 ROLLBACK_DIGEST_CHANGED "$tmp/db.yaml" "$tmp/db.yaml" --baseline-images "$tmp/historical" --images "$tmp/republished"
jq -e 'any(.results[]; .reasonCode=="DATA_PATH_UNCOVERED")' "$tmp/report.json" >/dev/null
check_case no-current-evidence 2 ROLLBACK_UNRESOLVED "$tmp/db.yaml" "$tmp/db.yaml" --baseline-images "$tmp/historical"

rollback=$root/testdata/upgrade/recovery
check_case immutable-config 1 ROLLBACK_CONFIG_FROZEN "$rollback/old.yaml" "$rollback/new.yaml" --images "$tmp/images"
sed 's/immutable: true/immutable: false/' "$rollback/new.yaml" >"$tmp/mutable.yaml"
check_case mutable-config 0 ROLLBACK_CONFIG_MUTABLE "$rollback/old.yaml" "$tmp/mutable.yaml" --images "$tmp/images"

sed 's/pre-upgrade/pre-rollback/' "$tmp/migration.yaml" >"$tmp/recover-job.yaml"
check_case missing-rollback-input 1 ROLLBACK_HOOK_BLOCKED "$tmp/recover-job.yaml" "$old" --images "$tmp/images"
check_case ready-rollback-input 0 ROLLBACK_HOOK_READY "$tmp/recover-job.yaml" "$tmp/recover-job.yaml" --images "$tmp/images"

{ cat "$tmp/db.yaml"; echo '---'; sed '/^---/,$d' testdata/upgrade/writer.yaml; } >"$tmp/managed.yaml"
sed 's/{name: database}/{name: database, annotations: {helm.sh\/resource-policy: keep}}/' "$tmp/managed.yaml" >"$tmp/retained.yaml"
check_case pruned 1 ROLLBACK_CLAIM_PRUNED "$tmp/managed.yaml" "$tmp/db.yaml" --images "$tmp/stable"
check_case retained 0 ROLLBACK_CLAIM_KEPT "$tmp/retained.yaml" "$tmp/db.yaml" --images "$tmp/stable"

capture migrated /var/lib/db/data v2
cp "$tmp/stable"/blobs/* "$tmp/migrated/blobs/"
cp "$tmp/stable/index" "$tmp/migrated/old"
jq -s '.[0] as $old | .[1] as $new | $old | .images[0].index="old" |
  .images+=[($new.images[0] | .reference="example.invalid/db:next")]' \
  "$tmp/stable/images.json" "$tmp/migrated/images.json" >"$tmp/both.json"
mv "$tmp/both.json" "$tmp/migrated/images.json"
sed 's/db:stable/db:next/' "$tmp/db.yaml" >"$tmp/candidate.yaml"
jq --slurpfile snapshot "$tmp/migrated/images.json" '
  .dataFormats=[{subject:"apps/Pod/db/app/db",mountPath:"/var/lib/db",images:[
    {digest:$snapshot[0].images[0].digest,reads:["v1"],writes:"v1"},
    {digest:$snapshot[0].images[1].digest,reads:["v1","v2"],writes:"v2"}]}]' "$profile" >"$tmp/format.json"
profile=$tmp/format.json
check_case migration 1 ROLLBACK_FORMAT_INCOMPATIBLE "$tmp/db.yaml" "$tmp/candidate.yaml" --baseline-images "$tmp/historical" --images "$tmp/migrated"
jq -e 'any(.results[]; .reasonCode=="ROLLBACK_DIGEST_MATCH")' "$tmp/report.json" >/dev/null
jq -e 'any(.results[]; .reasonCode=="UPGRADE_FORMAT_READABLE")' "$tmp/report.json" >/dev/null
check_case no-history 2 ROLLBACK_FORMAT_UNRESOLVED "$tmp/db.yaml" "$tmp/candidate.yaml" --images "$tmp/migrated"
jq -e 'any(.results[]; .reasonCode=="UPGRADE_FORMAT_UNRESOLVED")' "$tmp/report.json" >/dev/null
jq '.dataFormats[0].images[0].reads+=["v2"]' "$profile" >"$tmp/compatible.json"
profile=$tmp/compatible.json
check_case compatible-format 0 ROLLBACK_FORMAT_READABLE "$tmp/db.yaml" "$tmp/candidate.yaml" --baseline-images "$tmp/historical" --images "$tmp/migrated"
jq '.dataFormats[0].images[1].reads=["v2"]' "$profile" > "$tmp/forward.json"
profile=$tmp/forward.json
check_case new-reader 1 UPGRADE_FORMAT_INCOMPATIBLE "$tmp/db.yaml" "$tmp/candidate.yaml" --baseline-images "$tmp/historical" --images "$tmp/migrated"
jq -e '.coverage.fail==1 and any(.results[]; .reasonCode=="ROLLBACK_FORMAT_READABLE") and
  any(.facts[]; (.id|endswith("#data.upgrade[/var/lib/db].baselineWrites")) and .value=="v1")' "$tmp/report.json" >/dev/null
for style in terminal markdown; do
  status=0
  "$tmp/kubepact" check "$tmp/candidate.yaml" --baseline "$tmp/db.yaml" --namespace apps --profile "$profile" \
    --upgrade --baseline-images "$tmp/historical" --images "$tmp/migrated" --format "$style" > "$tmp/$style" || status=$?
  [ "$status" = 1 ]
  grep -q UPGRADE_FORMAT_INCOMPATIBLE "$tmp/$style"
  grep -q 'supported conversion' "$tmp/$style"
done
grep -q 'baseline writes `v1`' "$tmp/markdown"
profile=$root/testdata/storage/profiles/arm64.json

placement=$root/testdata/upgrade/same-node.yaml
check_case missing-nodes 2 SAME_NODE_UNRESOLVED "$placement" "$placement" --images "$tmp/images"
profile=$root/testdata/upgrade/profile.json
check_case partial-coverage 1 SAME_NODE_GAP "$placement" "$placement" --images "$tmp/images"
sed 's/network: enabled/control: enabled/' "$placement" > "$tmp/covered.yaml"
check_case same-node 0 SAME_NODE_COVERED "$placement" "$tmp/covered.yaml" --images "$tmp/images"

writer=$root/testdata/upgrade/writer.yaml
sed 's/revision: first/revision: second/' "$writer" > "$tmp/rolling.yaml"
sed 's/replicas: 1/strategy: {type: Recreate}/' "$tmp/rolling.yaml" > "$tmp/serialized.yaml"
sed '/readinessProbe:/d' "$tmp/rolling.yaml" > "$tmp/unprobed.yaml"
check_case missing-readiness 2 WRITER_UNRESOLVED "$writer" "$tmp/unprobed.yaml" --images "$tmp/stable"
check_case rolling-lock 1 WRITER_OVERLAP "$writer" "$tmp/rolling.yaml" --images "$tmp/stable"
check_case recreate 0 WRITER_SERIALIZED "$writer" "$tmp/serialized.yaml" --images "$tmp/stable"
profile=$root/testdata/storage/profiles/arm64.json
check_case access-mode-only 2 WRITER_UNRESOLVED "$writer" "$tmp/rolling.yaml" --images "$tmp/stable"

sed 's/ReadWriteOnce/ReadWriteOncePod/' "$writer" > "$tmp/single.yaml"
sed 's/ReadWriteOnce/ReadWriteOncePod/' "$tmp/rolling.yaml" > "$tmp/surge.yaml"
check_case single-pod 1 WRITER_SINGLE_POD "$tmp/single.yaml" "$tmp/surge.yaml" --images "$tmp/stable"

sed 's|docker.io/rancher/mirrored-library-busybox:1.37.0|example.invalid/db:stable|;s|mountPath: /data|mountPath: /var/lib/db|' \
  testdata/upgrade/stateful.yaml > "$tmp/set.yaml"
sed 's/32Mi/32768Ki/' "$tmp/set.yaml" > "$tmp/equal.yaml"
sed 's/32Mi/64Mi/' "$tmp/set.yaml" > "$tmp/larger.yaml"
awk '{print} /replicas: 1/ {print "  persistentVolumeClaimRetentionPolicy: {whenScaled: Delete}"}' \
  "$tmp/set.yaml" > "$tmp/delete.yaml"
check_case equivalent 0 STATEFULSET_STABLE "$tmp/set.yaml" "$tmp/equal.yaml" --images "$tmp/stable"
check_case claim-template 1 STATEFULSET_IMMUTABLE "$tmp/set.yaml" "$tmp/larger.yaml" --images "$tmp/stable"
check_case auto-deletion 2 RETENTION_DELETE "$tmp/set.yaml" "$tmp/delete.yaml" --images "$tmp/stable"

awk '{print} /accessModes:/ {print "  storageClassName: local-path"}' "$writer" > "$tmp/claim.yaml"
sed 's/16Mi/32Mi/' "$tmp/claim.yaml" > "$tmp/resize.yaml"
sed 's/local-path/alternate/' "$tmp/claim.yaml" > "$tmp/class.yaml"
check_case expansion-unknown 2 PVC_EXPANSION_UNVERIFIED "$tmp/claim.yaml" "$tmp/resize.yaml" --images "$tmp/stable"
check_case class-change 1 PVC_CLASS_IMMUTABLE "$tmp/claim.yaml" "$tmp/class.yaml" --images "$tmp/stable"
jq '.storageClassExpansion={"local-path":false}' "$profile" > "$tmp/site.json"
profile=$tmp/site.json
check_case expansion-disabled 1 PVC_EXPANSION_DISABLED "$tmp/claim.yaml" "$tmp/resize.yaml" --images "$tmp/stable"
profile=$root/testdata/storage/profiles/arm64.json

demo=$root/testdata/collection
cp "$demo/partial.json" "$tmp/images/images.json"
index=$(jq -r '.images[0].index' "$fixture/release.json")
cp "$fixture/$index" "$tmp/images/blobs/$(sha "$fixture/$index")"
collection_case() {
  "$tmp/kubepact" check "$demo/demo.yaml" --namespace apps --profile "$profile" --images "$tmp/images" \
    --as-of 2026-12-30T16:50:00Z "$@"
}
collection_case --format json > "$tmp/partial.json"
cmp "$demo/report.json" "$tmp/partial.json"
collection_case > "$tmp/partial.txt"
grep -q 'manifest   not found' "$tmp/partial.txt"
grep -q 'manifest   access denied' "$tmp/partial.txt"
printf '%-24s %s  %s\n' partial-collection 0 'not found, access denied'
jq '.failures[0].reason="rate limited"' "$demo/partial.json" > "$tmp/images/images.json"
code=0
collection_case --format json --strict > "$tmp/limited.json" || code=$?
[ "$code" -eq 2 ]
jq -e '.gate.exitCode==2 and .coverage.unknown==2 and
  any(.coverage.collectionFailures[]; .attempt.reason=="rate limited" and .candidate==["apps/Pod/demo/app/database"])' "$tmp/limited.json" >/dev/null
printf '%-24s %s  %s\n' limited-collection "$code" 'rate limited'

postgres=$root/testdata/upgrade/postgres
schema=$postgres/schema
schema_case() {
  label=$1 ns=$2 candidate=$3 expected=$4 reason=$5
  shift 5
  status=0
  "$tmp/kubepact" check "$candidate" --baseline "$schema/old.yaml" --upgrade --namespace "$ns" \
    --profile "$schema/profile.json" --baseline-images "$postgres/baseline" --images "$postgres/current" \
    --format json "$@" > "$tmp/schema.json" || status=$?
  [ "$status" = "$expected" ]
  jq -e --arg reason "$reason" --argjson code "$expected" '
    .gate.exitCode==$code and
    any(.results[]; .key.assertion=="schema.rollback" and .key.requirement=="/data#records.payload" and .reasonCode==$reason)' "$tmp/schema.json" >/dev/null
  if grep -Eq 'ALTER TABLE|PRIVATE_VALUE' "$tmp/schema.json"; then exit 1; fi
  printf '%-24s %s  %s\n' "$label" "$status" "$reason"
}
schema_case schema-rename rename "$schema/rename.yaml" 1 ROLLBACK_SCHEMA_MISSING
jq -e '.coverage.fail==1 and any(.results[]; .key.assertion=="schema.upgrade" and .verdict=="pass")' "$tmp/schema.json" >/dev/null
for style in terminal markdown; do
  status=0
  "$tmp/kubepact" check "$schema/rename.yaml" --baseline "$schema/old.yaml" --upgrade --namespace rename \
    --profile "$schema/profile.json" --baseline-images "$postgres/baseline" --images "$postgres/current" \
    --format "$style" > "$tmp/$style" || status=$?
  [ "$status" = 1 ]
  grep -q 'ROLLBACK_SCHEMA_MISSING' "$tmp/$style"
  grep -q 'records.payload' "$tmp/$style"
  grep -q 'reverse migration' "$tmp/$style"
  if grep -q 'ALTER TABLE' "$tmp/$style"; then exit 1; fi
done
schema_case schema-additive additive "$schema/additive.yaml" 0 SCHEMA_FEATURE_PRESENT
sed 's/records-rename/PRIVATE_VALUE/' "$schema/rename.yaml" > "$tmp/stale.yaml"
schema_case schema-stale rename "$tmp/stale.yaml" 0 SCHEMA_UNRESOLVED
schema_case schema-strict rename "$tmp/stale.yaml" 2 SCHEMA_UNRESOLVED --strict

perm=$postgres/permissions
permission_case() {
  label=$1 candidate=$2 expected=$3 reason=$4
  shift 4
  status=0
  "$tmp/kubepact" check "$candidate" --baseline "$perm/old.yaml" --upgrade --namespace apps \
    --profile "$perm/profile.json" --baseline-images "$postgres/baseline" --images "$postgres/current" \
    --format json "$@" > "$tmp/mode.json" || status=$?
  [ "$status" = "$expected" ]
  jq -e --arg reason "$reason" --argjson code "$expected" '
    .gate.exitCode==$code and
    ([.results[] | select(.key.assertion=="storage.permissions" and .key.requirement=="/data/pg") | .reasonCode]==[$reason])' "$tmp/mode.json" >/dev/null
  if grep -q PRIVATE_VALUE "$tmp/mode.json"; then exit 1; fi
  printf '%-24s %s  %s\n' "$label" "$status" "$reason"
}
permission_case mode-direct "$perm/direct.yaml" 1 VOLUME_MODE_CONFLICT
jq -e '.coverage.fail==1' "$tmp/mode.json" >/dev/null
for style in terminal markdown; do
  status=0
  "$tmp/kubepact" check "$perm/direct.yaml" --baseline "$perm/old.yaml" --upgrade --namespace apps \
    --profile "$perm/profile.json" --baseline-images "$postgres/baseline" --images "$postgres/current" \
    --format "$style" > "$tmp/$style" || status=$?
  [ "$status" = 1 ]
  grep -q VOLUME_MODE_CONFLICT "$tmp/$style"
  grep -q '/data/pg' "$tmp/$style"
  grep -q 'image entrypoint' "$tmp/$style"
done
permission_case mode-entrypoint "$perm/entrypoint.yaml" 0 VOLUME_MODE_RESTORED
sed '/fsGroup: 70/d' "$perm/direct.yaml" > "$tmp/no-group.yaml"
permission_case mode-preserved "$tmp/no-group.yaml" 0 VOLUME_MODE_PRESERVED
sed '/fsGroup: 70/a\
    fsGroupChangePolicy: OnRootMismatch
' "$perm/direct.yaml" > "$tmp/unknown-root.yaml"
permission_case mode-unknown-root "$tmp/unknown-root.yaml" 0 VOLUME_MODE_UNRESOLVED
sed 's/command: .*/command: ["PRIVATE_VALUE"]/' "$perm/direct.yaml" > "$tmp/command.yaml"
permission_case mode-unknown-command "$tmp/command.yaml" 2 VOLUME_MODE_UNRESOLVED --strict
