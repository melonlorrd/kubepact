#!/bin/sh
# Records the checker's predictions, then performs the Dex upgrade in one fresh
# single-node k3s VM per case and compares the observations with them.
# Requires Apple silicon macOS, Nix, Go, Helm, jq and network access.
# Usage: sh lab/run.sh [output-dir]
#
# Exit codes: 0 gate passed, 1 mismatch, 2 inconclusive, 3 harness error.
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
lock=$root/lab/collect.lock
data=$root/testdata/nonroot
profile=$data/profiles/arm64.json
tool_commit=d9bae288d96eeeaa7e0eac8441cbc551b79c28a4
wait=${KUBEPACT_WAIT:-300} poll=${KUBEPACT_POLL:-5} settle=${KUBEPACT_SETTLE:-30}

out=${1:-$root/lab/results/$(date -u +%Y%m%dT%H%M%SZ)}
tmp=$(mktemp -d)
vf_home= live= leftover= finished=
exec </dev/null

die() { echo "run: $*" >&2; exit 3; }
. "$root/lab/common.sh"

now() { date -u +%Y-%m-%dT%H:%M:%SZ; }
field() { printf '%s' "$1" | jq -r "$2"; }

destroy_vm() {
  pid=$(cat "$vf_home/$1/vfkit.pid" 2>/dev/null || true)
  "$vf" "$1" destroy || true
  if [ -e "$vf_home/$1" ] || { [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; }; then
    echo "run: $1 was not deleted" >&2
    leftover=1
  elif [ "$live" = "$1" ]; then
    live=
  fi
}

cleanup() {
  [ -z "$vf_home" ] || [ -z "$live" ] || destroy_vm "$live"
  [ -n "$vf_home" ] || return 0
  if [ -z "$leftover" ] && [ -z "$(find "$vf_home" -mindepth 1 -maxdepth 1 -type d ! -name images ! -name net)" ]; then
    rm -rf "$vf_home"
    vf_home=
  else
    echo "run: kept $vf_home; delete its VMs, then remove it" >&2
    leftover=1
  fi
}

finish() {
  status=$?
  trap '' HUP INT TERM
  cleanup || leftover=1
  rm -rf "$tmp"
  if [ -n "$leftover" ] || [ -z "$finished" ]; then status=3; fi
  exit "$status"
}
trap finish EXIT
trap 'exit 3' HUP INT TERM

# Nothing may reach a cluster other than the lab VMs.
unset KUBECONFIG HELM_KUBECONTEXT VF_INFO VF_BUILT VF_FLAKE
export HELM_CACHE_HOME=$tmp/helm/cache HELM_CONFIG_HOME=$tmp/helm/config HELM_DATA_HOME=$tmp/helm/data

[ "$(uname -s)-$(uname -m)" = Darwin-arm64 ] || die "Apple silicon macOS is required"
for tool in awk base64 go helm jq nix; do
  command -v "$tool" >/dev/null || die "$tool is required"
done
[ ! -e "$out" ] || die "$out exists"
mkdir -p "$(dirname "$out")"
out=$(cd "$(dirname "$out")" && pwd)/$(basename "$out")

vf=$(nix build --no-link --print-out-paths "github:melonlorrd/vfkit-nix/$tool_commit#vf")/bin/vf

mkdir -p "$tmp/render"
render_release() {
  dir=$1 version=$2
  shift 2
  render "$version" "$tmp/render/$dir.yaml" "$@"
  mask_secrets < "$tmp/render/$dir.yaml" | cmp -s - "$data/releases/$dir/rendered.yaml" ||
    die "$dir: the render differs from the checked fixture"
}
nonroot="--set securityContext.runAsNonRoot=true"
render_release 0.24.1 0.24.1 $nonroot
render_release 0.25.2 0.25.2 $nonroot
render_release 0.25.2-repaired 0.25.2 $nonroot --set securityContext.runAsUser=1001
render_release 0.25.2-unenforced 0.25.2

case_field() { jq -r --arg c "$1" ".cases[] | select(.name == \$c) | $2" "$data/cases.json"; }
baseline_dir=$(case_field broken '.baseline | ltrimstr("releases/")')

(cd "$root" && go build -o "$tmp/kubepact" ./cmd/kubepact)
as_of=$(now)
mkdir -p "$out/predictions" "$out/observations"
for name in broken repaired unenforced withheld; do
  code=0
  (cd "$root" && "$tmp/kubepact" check "testdata/nonroot/$(case_field "$name" .candidate)" \
    --baseline "testdata/nonroot/$(case_field "$name" .baseline)" \
    --profile testdata/nonroot/profiles/arm64.json --format json --as-of "$as_of") \
    > "$out/predictions/$name.json" || code=$?
  [ "$code" -le 1 ] || die "$name: the checker exited $code"
  echo "$code" > "$out/predictions/$name.exit"
done

hashes() {
  (cd "$out" && for f in predictions/*; do echo "$(sha "$f")  $f"; done)
  (cd "$root" && { printf '%s\n' lab/run.sh lab/common.sh lab/vf.nix lab/collect.lock lab/dex-values.yaml \
    testdata/nonroot/cases.json testdata/nonroot/profiles/arm64.json
    find testdata/nonroot/releases -type f; } | LC_ALL=C sort |
    while read -r f; do echo "$(sha "$f")  $f"; done)
  echo "$(sha "$tmp/kubepact")  kubepact"
  echo "$tool_commit  vfkit-nix"
}
hashes > "$out/predictions.sha256"
chmod a-w "$out"/predictions/* "$out/predictions.sha256"

run=$(date -u +%Y%m%d%H%M%S)
export KUBEPACT_RUN=$run VF_FILE=$root/lab/vf.nix
vf_home=$(mktemp -d /tmp/kubepact-lab.XXXXXX)
export VF_HOME=$vf_home
[ -z "$("$vf" list | awk 'NR > 1 && $3 != "absent"')" ] || die "$vf_home already contains VMs"

vm_k3s() { "$vf" "$vm" ssh "sudo k3s $*"; }
kc() { vm_k3s kubectl "$@"; }

# observe SNAPSHOT SKIPPED-REVISION: the dex container of the Pod of the current Deployment revision.
observe() {
  jq -c --arg skip "$2" '
    def ready: any(.status.conditions[]?; .type == "Ready" and .status == "True");
    ([.items[] | select(.kind == "Deployment")] | first // {}) as $d
    | ($d.metadata.annotations["deployment.kubernetes.io/revision"] // "") as $rev
    | ([.items[] | select(.kind == "ReplicaSet" and .metadata.annotations["deployment.kubernetes.io/revision"] == $rev)
        | .metadata.labels["pod-template-hash"]] | first // "") as $hash
    | [.items[] | select(.kind == "Pod")] as $pods
    | ([$pods[] | select(.metadata.labels["pod-template-hash"] == $hash)] | first) as $pod
    | (($pod.status.containerStatuses // []) | map(select(.name == "dex")) | first // {}) as $c
    | {
      pod: $pod.metadata.name,
      revision: $rev,
      previousReady: any($pods[] | select(.metadata.labels["pod-template-hash"] != $hash); ready),
      conditions: [$d.status.conditions[]? | {type, status, reason}],
      image: ($c.image // null),
      imageID: ($c.imageID // ""),
      outcome: (
        if $pod == null or $rev == $skip then "inconclusive"
        elif ($c.containerID // "") != "" or $c.state.running != null or $c.state.terminated != null then "started"
        elif $c.state.waiting.reason == "CreateContainerConfigError" and (($c.state.waiting.message // "") | contains("runAsNonRoot")) then "rejected"
        else "inconclusive" end),
      waitingReason: ($c.state.waiting.reason // null),
      message: ($c.state.waiting.message // null),
      ready: ($pod | if . == null then false else ready end)
    }' "$1"
}

snapshot() { kc get deployment,replicaset,pod -n dex -o json > "$tmp/snapshot"; }

# digest_ok CONTAINER DIGEST: the image ID, or the runtime's record of the image, contains the index digest.
digest_ok() {
  id=$(field "$1" .imageID)
  if [ -z "$id" ]; then
    rm -f "$tmp/image"
    vm_k3s crictl inspecti "$(field "$1" .image)" > "$tmp/image" 2>/dev/null || :
    id=$(jq -r '[.status.repoDigests[]?] | join(" ")' "$tmp/image" 2>/dev/null || :)
  fi
  case $id in *"$2"*) return 0 ;; esac
  return 1
}

observe_case() {
  kc get nodes -o json > "$tmp/nodes"
  node=$(jq -c '.items[0].status.nodeInfo | {kubeletVersion, containerRuntimeVersion, kernelVersion, osImage, architecture}' "$tmp/nodes")
  node_name=$(jq -r '.items[0].metadata.name' "$tmp/nodes")
  printf '%s' "$node" | jq -e --arg arch "$(jq -r '.pools[0].platform | ltrimstr("linux/")' "$profile")" --arg kubelet "v$(jq -r '.pools[0].kubelet' "$profile")" \
    '.architecture == $arch and (.kubeletVersion | split("+")[0]) == $kubelet and (.containerRuntimeVersion | startswith("containerd://"))' \
    > /dev/null || { why="the node does not match the profile"; return 0; }
  kc create namespace dex
  kc apply -n dex -f - < "$tmp/render/$baseline_dir.yaml" > /dev/null
  kc -n dex wait --for=condition=Available deployment/dex "--timeout=${wait}s" > /dev/null ||
    { why="the baseline did not become available"; return 0; }
  snapshot
  baseline=$(observe "$tmp/snapshot" "")
  baseline_rev=$(field "$baseline" .revision)
  [ "$(field "$baseline" .outcome)" = started ] || { why="the baseline container did not start"; return 0; }
  digest_ok "$baseline" "$(jq -r '.images[0].digest' "$data/releases/$baseline_dir/release.json")" ||
    { why="the baseline image digest differs from release.json"; return 0; }

  kc apply -n dex -f - < "$tmp/render/$candidate_dir.yaml" > /dev/null
  deadline=$(( $(date +%s) + wait ))
  while :; do
    snapshot
    candidate=$(observe "$tmp/snapshot" "$baseline_rev")
    case $(field "$candidate" .outcome) in
      rejected) break ;;
      started) [ "$(field "$candidate" .ready)" != true ] || break ;;
    esac
    [ "$(date +%s)" -lt "$deadline" ] || break
    sleep "$poll"
  done
  if [ "$(field "$candidate" .outcome)" = rejected ]; then
    sleep "$settle"
    snapshot
    candidate=$(observe "$tmp/snapshot" "$baseline_rev")
    if [ "$(field "$candidate" .outcome)" != rejected ] || [ "$(field "$candidate" .previousReady)" != true ]; then
      why="the rejection did not hold or the previous Pod stopped"
    fi
  fi
  kc get events -n dex -o json > "$tmp/events"
  events=$(jq -c --arg pod "$(field "$candidate" .pod)" --arg node "$node_name" '
    [.items[] | select(.involvedObject.kind == "Pod" and .involvedObject.name == $pod)
     | {type, reason, message: (.message | split($node) | join("<node>"))}] | sort_by([.reason, .message])' "$tmp/events")
  [ -n "$why" ] || [ "$(field "$candidate" .outcome)" = inconclusive ] ||
    digest_ok "$candidate" "$(jq -r '.images[0].digest' "$data/releases/$candidate_dir/release.json")" ||
    why="the candidate image digest differs from release.json"
}

run_case() {
  name=$1 vm=kubepact-$run-$1
  candidate_dir=$(case_field "$name" '.candidate | ltrimstr("releases/")')
  why= node='{}' baseline=null candidate=null events='[]'
  started=$(now)
  live=$vm
  "$vf" "$vm" up
  observe_case
  destroy_vm "$vm"
  jq -n --arg case "$name" --arg why "$why" --arg started "$started" --arg ended "$(now)" \
    --argjson node "$node" --argjson baseline "$baseline" --argjson candidate "$candidate" --argjson events "$events" '
    {case: $case, node: $node,
     baseline: ($baseline | if . then del(.pod, .revision, .conditions, .previousReady) else . end),
     candidate: ($candidate | if . then del(.pod, .revision, .conditions) else . end),
     conditions: ($candidate.conditions // []), events: $events,
     inconclusive: (if $why == "" then null else $why end), startedAt: $started, endedAt: $ended}
    | walk(if type == "string" then
        gsub("[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}"; "<uid>") | gsub("[0-9]+([.][0-9]+){3}"; "<ip>")
      else . end)' > "$out/observations/$name.json"
  [ -z "$leftover" ] || die "cleanup failed"
}

for name in broken repaired unenforced; do run_case "$name"; done
cleanup
[ -z "$leftover" ] || die "cleanup failed"

hashes | cmp -s - "$out/predictions.sha256" || die "the recorded predictions or inputs changed"

# Observed outcome per prediction: fail is rejected, pass and inapplicable are started.
: > "$tmp/rows"
for name in broken repaired unenforced withheld; do
  source=$name
  [ "$name" != withheld ] || source=broken
  jq -n --arg case "$name" --slurpfile p "$out/predictions/$name.json" --slurpfile o "$out/observations/$source.json" '
    def seen: {fail: "rejected", pass: "started", inapplicable: "started"}[.];
    def verdict($want; $got):
      if $got == "inconclusive" or $got == null then "inconclusive"
      elif ($want | seen) == $got then "match" else "mismatch" end;
    def claim($want; $got):
      if ($want == "unknown") != ($case == "withheld") then "mismatch"
      elif $want == "unknown" and $got != "inconclusive" and $got != null then "match"
      else verdict($want; $got) end;
    ($p[0].results[] | select(.key.assertion == "kubelet.nonroot")) as $r
    | ($r.verdict // $r.disposition) as $candidate
    | ([$p[0].changes[] | select(.key.assertion == "kubelet.nonroot") | .from][0] // $candidate) as $baseline
    | (if $o[0].inconclusive != null then "inconclusive" else $o[0].candidate.outcome end) as $seen_candidate
    | [claim($candidate; $seen_candidate), verdict($baseline; $o[0].baseline.outcome)] as $v
    | {case: $case, baselinePredicted: $baseline, baselineObserved: $o[0].baseline.outcome,
       predicted: $candidate, observed: $seen_candidate,
       result: (if $v | index("mismatch") then "mismatch" elif $v | index("inconclusive") then "inconclusive" else "match" end)}' \
    >> "$tmp/rows"
done

jq -s '[.[].node] | unique' "$out"/observations/*.json > "$tmp/tested"
jq -s --slurpfile n "$tmp/tested" --arg commit "$tool_commit" '
  {rows: ., skipped: ["linux/amd64"], toolCommit: $commit, tested: $n[0], gate: all(.[]; .result == "match")}' "$tmp/rows" > "$out/summary.json"
jq -r '"# Lab summary\n\n| Case | Predicted | Observed | Result |\n|---|---|---|---|",
  (.rows[] | "| \(.case) | \(.predicted) | \(.observed) | \(.result) |"),
  "\nTested: \(.tested | map("kubelet \(.kubeletVersion), \(.containerRuntimeVersion), \(.osImage), \(.architecture)") | join("; "))",
  "Skipped: AMD64",
  "Correctness gate: \(if .gate then "passed" else "not passed" end)"' "$out/summary.json" > "$out/summary.md"

finished=1
! jq -e 'any(.rows[]; .result == "mismatch")' "$out/summary.json" > /dev/null || exit 1
jq -e .gate "$out/summary.json" > /dev/null || exit 2
exit 0
