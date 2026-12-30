#!/bin/sh
# Records the checker's predictions for nexus3 and pgadmin4, then performs each
# upgrade in one fresh single-node k3s VM and compares the fate of the data with them.
# Requires Apple silicon macOS, Nix, Go, Helm, curl, tar, jq and network access.
# Usage: sh lab/storage.sh [output-dir]
#
# Exit codes: 0 gate passed, 1 mismatch, 2 inconclusive, 3 harness error.
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
lock=$root/lab/collect.lock
data=$root/testdata/storage
profile=$data/profiles/arm64.json
helm_archive=helm-v4.3.3-linux-arm64.tar.gz
# The official image of the nexus3 baseline exists only for AMD64. The files of this ARM64 build are identical to the official 3.70.1 image.
official_image=docker.io/sonatype/nexus3:3.70.2-java11-ubi
arm64_repository=docker.io/xenomorphism/nexus3
arm64_tag=3.70.1@sha256:41aa0e45c60885f2712aa3b90832ef1f2c88db45f8d1f39bc9d24fdb3adb269c
cases="nexus3 pgadmin4"
wait=${KUBEPACT_WAIT:-900} poll=${KUBEPACT_POLL:-5}

out=${1:-$root/lab/results/$(date -u +%Y%m%dT%H%M%SZ)-storage}
tmp=$(mktemp -d)
vf_home= live= leftover= finished=
exec </dev/null

prog=storage
die() { echo "$prog: $*" >&2; exit 3; }
. "$root/lab/common.sh"
. "$root/lab/vm.sh"

host_checks awk base64 curl go helm jq nix tar
build_vf

case_field() { jq -r --arg c "$1" ".cases[] | select(.name == \$c) | $2" "$data/cases.json"; }
case_repository() {
  case $1 in
    nexus3) echo https://stevehipwell.github.io/helm-charts/ ;;
    pgadmin4) echo https://helm.runix.net/ ;;
  esac
}
case_flags() { [ "$1" != nexus3 ] || echo "--set persistence.enabled=true"; }
baseline_flags() {
  case_flags "$1"
  [ "$1" != nexus3 ] || echo "--set image.repository=$arm64_repository --set image.tag=$arm64_tag"
}

dirs=
for c in $cases; do
  for release in baseline candidate; do
    dir=$(case_field "$c" ".$release | ltrimstr(\"releases/\")")
    pull_chart "$c" "$(case_repository "$c")" "${dir#"$c"-}"
    dirs="$dirs $dir"
  done
done
curl -fsSL -o "$tmp/$helm_archive" "https://get.helm.sh/$helm_archive"
verify "$helm_archive" "$tmp/$helm_archive"
mkdir "$tmp/helm-linux"
tar -xzf "$tmp/$helm_archive" -C "$tmp/helm-linux" linux-arm64/helm

mkdir -p "$tmp/render"
render_checked() {
  dir=$1 target=$2
  shift 2
  render_chart "$dir" "$tmp/render/raw.yaml" "$@"
  mask_secrets < "$tmp/render/raw.yaml" > "$tmp/render/$target.yaml"
}
for c in $cases; do
  baseline_dir=$(case_field "$c" '.baseline | ltrimstr("releases/")')
  candidate_dir=$(case_field "$c" '.candidate | ltrimstr("releases/")')
  for dir in $baseline_dir $candidate_dir; do
    render_checked "$dir" "$dir" $(case_flags "$c")
    cmp -s "$tmp/render/$dir.yaml" "$data/releases/$dir/rendered.yaml" ||
      die "$dir: the render differs from the checked fixture"
  done
done
render_checked nexus3-4.45.1 nexus3-4.45.1-arm64 $(baseline_flags nexus3)
awk -v old="$official_image" -v new="$arm64_repository:$arm64_tag" '
  { i = index($0, old); if (i) { $0 = substr($0, 1, i - 1) new substr($0, i + length(old)); n++ } print }
  END { exit n != 1 }' "$data/releases/nexus3-4.45.1/rendered.yaml" > "$tmp/render/expected.yaml" &&
  cmp -s "$tmp/render/nexus3-4.45.1-arm64.yaml" "$tmp/render/expected.yaml" ||
  die "nexus3-4.45.1: the render with the image override differs from the checked fixture"

(cd "$root" && go build -o "$tmp/kubepact" ./cmd/kubepact)
as_of=$(now)
mkdir -p "$out/predictions" "$out/observations"
for c in $cases; do
  code=0
  (cd "$root" && "$tmp/kubepact" check "testdata/storage/$(case_field "$c" .candidate)" \
    --baseline "testdata/storage/$(case_field "$c" .baseline)" \
    --profile "testdata/storage/$(case_field "$c" .profile)" --format json --as-of "$as_of") \
    > "$out/predictions/$c.json" || code=$?
  [ "$code" -le 1 ] || die "$c: the checker exited $code"
  echo "$code" > "$out/predictions/$c.exit"
done

hashes() {
  (cd "$out" && for f in predictions/*; do echo "$(sha "$f")  $f"; done)
  (cd "$root" && { printf '%s\n' lab/storage.sh lab/vm.sh lab/isolate.sh lab/common.sh lab/mask/main.go lab/vf.nix lab/collect.lock \
    testdata/storage/cases.json testdata/storage/profiles/arm64.json
    for dir in $dirs; do find "testdata/storage/releases/$dir" -type f; done; } | LC_ALL=C sort |
    while read -r f; do echo "$(sha "$f")  $f"; done)
  for dir in $dirs; do echo "$(sha "$tmp/$dir.tgz")  chart/$dir.tgz"; done
  echo "$(sha "$tmp/$helm_archive")  $helm_archive"
  echo "$(sha "$tmp/kubepact")  kubepact"
  echo "$tool_commit  vfkit-nix"
}
hashes > "$out/predictions.sha256"
chmod a-w "$out"/predictions/* "$out/predictions.sha256"

start_home

printf '%s\n' '{"Servers":{"1":{"Name":"kubepact-lab","Group":"Servers","Host":"localhost","Port":5432,"MaintenanceDB":"postgres","Username":"postgres","SSLMode":"prefer"}}}' > "$tmp/servers.json"
pgadmin_user=chart@domain.com
nexus_password_file=/root/kubepact-nexus-admin

helm_vm() { "$vf" "$vm" ssh "sudo env KUBECONFIG=/etc/rancher/k3s/k3s.yaml lab/helm $*"; }
retry() {
  end=$(( $(date +%s) + wait ))
  until "$@"; do
    [ "$(date +%s)" -lt "$end" ] || return 1
    sleep "$poll"
  done
}
note() { [ -n "$why" ] || why=$1; }

node_ready() {
  kc get nodes -o json 2>/dev/null | jq -e '[.items[0].status.conditions[]? | select(.type == "Ready" and .status == "True")] | length == 1' > /dev/null 2>&1 &&
    kc get storageclass local-path > /dev/null 2>&1
}

# pod_is ready|running: select the one live Pod of the release that is not in seen.
pod_is() {
  need=$1
  kc get pods -n apps -l "app.kubernetes.io/instance=app,app.kubernetes.io/name=$name" -o json > "$tmp/pods" 2>/dev/null || return 1
  pod_json=$(jq -c --arg c "$container" --arg need "$need" --argjson seen "$seen" '
    [.items[] | select(.metadata.deletionTimestamp == null and (.metadata.uid | IN($seen[]) | not))]
    | if length == 1 then .[0] else empty end
    | (.status.containerStatuses // [] | map(select(.name == $c)) | first // {}) as $s
    | select(if $need == "ready" then $s.ready == true else $s.state.running != null end)' "$tmp/pods") || return 1
  [ -n "$pod_json" ] || return 1
  pod=$(field "$pod_json" .metadata.name)
  pod_uid=$(field "$pod_json" .metadata.uid)
  pod_ip=$(field "$pod_json" '.status.podIP // ""')
}

status_of() { printf '%s' "$pod_json" | jq -r --arg c "$container" ".status.containerStatuses[]? | select(.name == \$c) | $1"; }
claim_of() {
  printf '%s' "$pod_json" | jq -r --arg c "$container" --arg p "$path" '
    .spec as $s
    | ([$s.containers[] | select(.name == $c) | .volumeMounts[]? | select(.mountPath as $m | $p == $m or ($p | startswith($m + "/")))]
       | sort_by(.mountPath | length) | last // {} | .name // "") as $v
    | [$s.volumes[]? | select(.name == $v) | .persistentVolumeClaim.claimName // empty] | first // ""'
}

# marker_state: present or missing, or error when the container could not be asked.
marker_state() {
  end=$(( $(date +%s) + wait ))
  while :; do
    got=$(kc exec -n apps "$pod" -c "$container" -- sh -c "'if [ -e $path/kubepact-lab ]; then echo present; else echo missing; fi'" 2>/dev/null) || got=
    case $got in present | missing) echo "$got"; return 0 ;; esac
    [ "$(date +%s)" -lt "$end" ] || break
    sleep "$poll"
  done
  echo error
}

store_application_data() {
  case $name in
    nexus3)
      "$vf" "$vm" ssh "sudo sh -c 'umask 077; k3s kubectl exec -n apps $pod -c $container -- cat $path/admin.password > $nexus_password_file'" || : ;;
    pgadmin4)
      kc exec -i -n apps "$pod" -c "$container" -- sh -c "'cat > /tmp/kubepact-servers.json'" < "$tmp/servers.json" || return 0
      kc exec -n apps "$pod" -c "$container" -- sh -c \
        "'/venv/bin/python3 /pgadmin4/setup.py load-servers /tmp/kubepact-servers.json --user $pgadmin_user'" > /dev/null || : ;;
  esac
}

# application_state: true when the application still has the stored data, false when not, null when unknown.
application_state() {
  case $name in
    nexus3)
      code=$("$vf" "$vm" ssh "sudo sh -c 'test -s $nexus_password_file || { echo 000; exit 0; }; curl -s -m 20 -o /dev/null -w \"%{http_code}\" -u \"admin:\$(cat $nexus_password_file)\" http://$pod_ip:8081/service/rest/v1/security/users'" 2>/dev/null) || code=000
      case $code in 200) echo true ;; 401 | 403) echo false ;; *) echo null ;; esac ;;
    pgadmin4)
      got=$(kc exec -n apps "$pod" -c "$container" -- sh -c "'rm -f /tmp/kubepact-dump.json; /venv/bin/python3 /pgadmin4/setup.py dump-servers /tmp/kubepact-dump.json --user $pgadmin_user > /dev/null 2>&1; if [ -f /tmp/kubepact-dump.json ]; then if grep -q kubepact-lab /tmp/kubepact-dump.json; then echo true; else echo false; fi; fi'" 2>/dev/null) || got=
      case $got in true | false) echo "$got" ;; *) echo null ;; esac ;;
  esac
}

# norm: the documents of a manifest without hooks, one per line and sorted.
norm() {
  awk '
    function flush() { if (doc != "" && !hook) print doc; doc = ""; hook = 0 }
    /^---/ { flush(); next }
    /^[ \t]*$/ { next }
    /helm.sh\/hook/ { hook = 1 }
    { doc = (doc == "" ? "" : doc "\001") $0 }
    END { flush() }' | LC_ALL=C sort
}

installed_matches() {
  helm_vm get manifest app -n apps > "$tmp/installed.raw" || return 1
  mask_secrets < "$tmp/installed.raw" > "$tmp/installed.yaml" || return 1
  norm < "$tmp/installed.yaml" > "$tmp/installed.norm"
  norm < "$1" > "$tmp/expected.norm"
  cmp -s "$tmp/installed.norm" "$tmp/expected.norm"
}

observe_case() {
  read_node || { why="the node could not be read"; return 0; }
  scrub_node=$node_name
  node_matches || { why="the node does not match the profile"; return 0; }
  COPYFILE_DISABLE=1 tar -C "$tmp/bundle/$name" -cf "$tmp/bundle-$name.tar" . &&
    "$vf" "$vm" ssh "mkdir -p lab && tar -C lab -xf -" < "$tmp/bundle-$name.tar" ||
    { why="the charts could not be copied into the VM"; return 0; }
  "$vf" "$vm" ssh "sudo mkdir -p /etc/rancher/k3s && sudo cp lab/registries.yaml /etc/rancher/k3s/ && sudo systemctl restart k3s" ||
    { why="the registry configuration could not be applied"; return 0; }
  retry node_ready || { why="k3s did not become ready after the registry configuration"; return 0; }
  kc apply -f - > /dev/null <<EOF || { why="the StorageClass could not be created"; return 0; }
apiVersion: storage.k8s.io/v1
kind: StorageClass
metadata:
  name: standard
provisioner: rancher.io/local-path
volumeBindingMode: WaitForFirstConsumer
reclaimPolicy: Delete
EOF

  helm_vm install app "lab/$baseline_dir.tgz" -n apps --create-namespace $(baseline_flags "$name") --wait --timeout "${wait}s" > /dev/null ||
    { why="the baseline install failed"; return 0; }
  installed_matches "$tmp/render/$baseline_render.yaml" ||
    { why="the installed manifest differs from the render"; return 0; }
  retry pod_is ready || { why="the baseline Pod did not become ready"; return 0; }
  b_image=$(status_of .image) b_id=$(status_of .imageID) b_claim=$(claim_of)
  kc exec -n apps "$pod" -c "$container" -- sh -c "'printf %s kubepact-lab > $path/kubepact-lab'" ||
    { why="the marker could not be written"; return 0; }
  store_application_data
  b_marker=$(marker_state)
  b_app=$(application_state)
  [ "$b_marker" = present ] || { why="the marker could not be read before the upgrade"; return 0; }

  seen=$(jq -nc --argjson s "$seen" --arg u "$pod_uid" '$s + [$u]')
  kc delete pod "$pod" -n apps > /dev/null || { why="the Pod could not be restarted"; return 0; }
  retry pod_is ready || { why="the Pod did not come back after a plain restart"; return 0; }
  r_marker=$(marker_state)
  r_app=$(application_state)
  case $r_marker in
    present) ;;
    missing) why="the data did not survive a plain restart"; return 0 ;;
    *) why="the marker could not be read after the plain restart"; return 0 ;;
  esac

  seen=$(jq -nc --argjson s "$seen" --arg u "$pod_uid" '$s + [$u]')
  up_exit=0
  helm_vm upgrade app "lab/$candidate_dir.tgz" -n apps $(case_flags "$name") --wait --timeout "${wait}s" > /dev/null || up_exit=$?
  if retry pod_is running; then
    c_image=$(status_of .image) c_id=$(status_of .imageID) c_claim=$(claim_of) c_ready=$(status_of .ready)
    c_marker=$(marker_state)
    c_app=$(application_state)
    [ "$c_marker" != error ] || { c_marker=; note "the marker could not be read after the upgrade"; }
  else
    note "the candidate container did not run"
  fi
  installed_matches "$tmp/render/$candidate_dir.yaml" ||
    note "the installed manifest differs from the render after the upgrade"
  if [ -n "$b_claim" ]; then
    kc get pvc -n apps -o json > "$tmp/pvcs" || { note "the claims could not be listed"; return 0; }
    old_claim=$(jq -r --arg n "$b_claim" '
      [.items[] | select(.metadata.name == $n and .metadata.deletionTimestamp == null)]
      | if length == 0 then "deleted" else .[0].status.phase end' "$tmp/pvcs")
  fi
  kc get events -n apps -o json > "$tmp/events" || { note "the events could not be listed"; return 0; }
  warnings=$(jq -c '[.items[] | select(.type == "Warning") | {reason, message}] | unique' "$tmp/events")
}

run_case() {
  name=$1 vm=kubepact-$run-$1
  baseline_dir=$(case_field "$name" '.baseline | ltrimstr("releases/")')
  candidate_dir=$(case_field "$name" '.candidate | ltrimstr("releases/")')
  baseline_render=$baseline_dir
  [ "$name" != nexus3 ] || baseline_render=$baseline_dir-arm64
  why= node='{}' scrub_node= container= path= seen='[]'
  b_image= b_id= b_claim= b_marker= b_app=null r_marker= r_app=null
  c_image= c_id= c_claim= c_ready=null c_marker= c_app=null up_exit=null old_claim= warnings='[]'
  started=$(now)

  target=$(jq -r '
    [.results[] | select(.key.assertion == "storage.continuity")]
    | if length == 1 then .[0].key | (.subject | split("/")) as $s
        | select(($s | length) == 5 and $s[3] == "app" and ($s[4] | test("^[a-z0-9.-]+$")) and (.requirement | test("^/[A-Za-z0-9._/-]*$")))
        | "\($s[4]) \(.requirement)"
      else empty end' "$out/predictions/$name.json")
  if [ -z "$target" ]; then
    why="the prediction has no usable storage result"
  else
    container=${target% *} path=${target#* }
    bundle=$tmp/bundle/$name
    mkdir -p "$bundle"
    cp "$tmp/helm-linux/linux-arm64/helm" "$tmp/$baseline_dir.tgz" "$tmp/$candidate_dir.tgz" "$bundle"
    printf 'mirrors:\n  docker.io:\n    endpoint: ["https://mirror.gcr.io"]\n' > "$bundle/registries.yaml"
    start_vm pulls
    observe_case
    destroy_vm "$vm"
  fi
  jq -n --arg case "$name" --arg container "$container" --arg path "$path" --arg why "$why" --arg started "$started" --arg ended "$(now)" \
    --argjson node "$node" --argjson warnings "$warnings" --argjson upExit "$up_exit" --arg oldClaim "$old_claim" \
    --arg bImage "$b_image" --arg bId "$b_id" --arg bClaim "$b_claim" --arg bMarker "$b_marker" --argjson bApp "$b_app" \
    --arg rMarker "$r_marker" --argjson rApp "$r_app" \
    --arg cImage "$c_image" --arg cId "$c_id" --arg cClaim "$c_claim" --argjson cReady "$c_ready" --arg cMarker "$c_marker" --argjson cApp "$c_app" '
    def n: if . == "" then null else . end;
    {case: $case, container: ($container | n), path: ($path | n), node: $node,
     baseline: {image: ($bImage | n), imageID: ($bId | n), claim: ($bClaim | n), marker: ($bMarker | n), application: $bApp},
     restart: {marker: ($rMarker | n), application: $rApp},
     candidate: {image: ($cImage | n), imageID: ($cId | n), claim: ($cClaim | n), ready: $cReady, marker: ($cMarker | n), application: $cApp},
     upgradeExit: $upExit, oldClaim: ($oldClaim | n), warnings: $warnings,
     inconclusive: ($why | n), startedAt: $started, endedAt: $ended}' > "$tmp/observation"
  scrub_ids < "$tmp/observation" > "$out/observations/$name.json"
  [ -z "$leftover" ] || die "cleanup failed"
}

for c in $cases; do run_case "$c"; done
cleanup
[ -z "$leftover" ] || die "cleanup failed"

hashes | cmp -s - "$out/predictions.sha256" || die "the recorded predictions or inputs changed"

# A prediction of pass is matched by a present marker and fail by a missing one. Anything else is a mismatch.
: > "$tmp/rows"
for c in $cases; do
  jq -n --arg case "$c" --slurpfile p "$out/predictions/$c.json" --slurpfile o "$out/observations/$c.json" '
    [$p[0].results[] | select(.key.assertion == "storage.continuity")] as $r
    | (if ($r | length) == 1 then $r[0] else null end) as $x
    | ($x | if . == null then null else .verdict // .disposition end) as $predicted
    | (if $predicted == "pass" then "present" elif $predicted == "fail" then "missing" else null end) as $want
    | $o[0] as $o
    | {case: $case, predicted: $predicted, reasonCode: ($x.reasonCode // null), observed: $o.candidate.marker,
       oldClaim: $o.oldClaim, applicationBefore: $o.baseline.application, applicationAfter: $o.candidate.application,
       result: (if $want == null then "mismatch"
                elif $o.inconclusive != null or $o.candidate.marker == null then "inconclusive"
                elif $want == $o.candidate.marker then "match" else "mismatch" end)}' >> "$tmp/rows"
done

jq -s '[.[].node] | unique' "$out"/observations/*.json > "$tmp/tested"
jq -s --slurpfile n "$tmp/tested" --arg commit "$tool_commit" --arg official "$official_image" --arg image "$arm64_repository:$arm64_tag" '
  {rows: ., skipped: ["linux/amd64"], toolCommit: $commit, tested: $n[0],
   imageOverrides: [{case: "nexus3", release: "nexus3-4.45.1", replaces: $official, image: $image}],
   gate: all(.[]; .result == "match")}' "$tmp/rows" > "$out/summary.json"
jq -r 'def s: if . == null then "unknown" else tostring end;
  "# Storage lab summary\n\n| Case | Predicted | Observed | Old claim | Application before | Application after | Result |\n|---|---|---|---|---|---|---|",
  (.rows[] | "| \(.case) | \(.predicted | s) | \(.observed | s) | \(.oldClaim | s) | \(.applicationBefore | s) | \(.applicationAfter | s) | \(.result) |"),
  "\nTested: \(.tested | map("kubelet \(.kubeletVersion), \(.containerRuntimeVersion), \(.osImage), \(.architecture)") | join("; "))",
  "Skipped: AMD64",
  (.imageOverrides[] | "Override: the \(.case) baseline `\(.release)` runs `\(.image)` in place of `\(.replaces)`, which exists only for AMD64. The candidate has no override."),
  "Correctness gate: \(if .gate then "passed" else "not passed" end)"' "$out/summary.json" > "$out/summary.md"

finished=1
! jq -e 'any(.rows[]; .result == "mismatch")' "$out/summary.json" > /dev/null || exit 1
jq -e .gate "$out/summary.json" > /dev/null || exit 2
exit 0
