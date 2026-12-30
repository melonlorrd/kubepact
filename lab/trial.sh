#!/bin/sh
# Usage: sh lab/trial.sh [--repeat-33] preview | run NEW_DIRECTORY | replay PREVIOUS_RUN NEW_DIRECTORY
set -eu
umask 077
root=$(cd "$(dirname "$0")/.." && pwd)
die() { echo "trial: $*" >&2; exit 3; }
trial_lock=$root/lab/trial.lock
architectures="arm64 amd64"
if [ "${1:-}" = --repeat-33 ]; then
  shift
  trial_lock=$root/lab/trial-33.lock
  architectures=amd64
fi
previous=
case "$#:${1:-}" in
  1:preview) out= ;;
  2:run) out=$2 ;;
  3:replay)
    previous=$(cd "$2" && pwd)
    cmp -s "$previous/trial.lock" "$trial_lock" || die "the previous run used a different or incomplete lock"
    [ -f "$previous/results.tsv" ] || die "the previous trial did not finish"
    out=$3 ;;
  *) die "expected preview, run NEW_DIRECTORY or replay PREVIOUS_RUN NEW_DIRECTORY" ;;
esac
if [ "$1" != preview ]; then
  [ -n "$out" ] && mkdir "$out" || die "provide a new directory"
  out=$(cd "$out" && pwd)
fi
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 3' HUP INT TERM
. "$root/lab/common.sh"
unset HELM_KUBECONTEXT HELM_REGISTRY_CONFIG
export KUBECONFIG=/dev/null DOCKER_CONFIG="$tmp/docker"
export HELM_CACHE_HOME="$tmp/cache" HELM_CONFIG_HOME="$tmp/config" HELM_DATA_HOME="$tmp/data"
mkdir "$tmp/docker"
(cd "$root" && go build -o "$tmp/" ./cmd/kubepact ./cmd/kubepact-images)
for arch in $architectures; do
  jq --arg arch "$arch" '.site="trial-"+$arch | .pools[0].platform="linux/"+$arch' \
    "$root/testdata/storage/profiles/arm64.json" > "$tmp/$arch.json"
done

render_pair_member() (
  name=$1 version=$2 expected=$3 url=$4 dest=$5
  file=$name-$version.tgz
  if [ -n "${KUBEPACT_ARCHIVES:-}" ]; then
    cp "$KUBEPACT_ARCHIVES/$file" "$tmp/$file"
  else
    case "$url" in
      https://*) curl -q --proto '=https' --max-time 120 --max-filesize 33554432 -fsSL "$url" -o "$tmp/$file" ;;
      oci://*) helm pull "${url%:*}" --version "$version" -d "$tmp" ;;
      *) die "unsupported archive source" ;;
    esac
  fi
  archive=$tmp/$file
  [ "sha256:$(sha "$archive")" = "$expected" ] || die "$file digest mismatch"
  kube=1.37.0
  set --
  case "$name" in
    mortise|trs-filer)
      if [ "$name" = mortise ]; then
        path=mortise-$version/charts/mortise-core
        set -- --set-string "image.tag=$version"
      else
        path=trs-filer-${url##*/}/deployment
      fi
      tar -xzf "$archive" -C "$tmp" "$path"
      archive=$tmp/$path ;;
    budibase)
      if [ "$dest" = "$tmp/old.yaml" ]; then set -- --set-string couchdb.image.tag=v3.3.3-sqs; fi ;;
    longhorn)
      if [ "$dest" = "$tmp/new.yaml" ]; then set -- --set persistence.defaultClassReplicaCount=2; fi ;;
    rancher) kube=1.23.0 ;;
    posthog) kube=1.23.0; set -- --set cloud=private ;;
    in-falcone)
      path=falcone-charts-$version/charts/in-falcone
      tar -xzf "$archive" -C "$tmp" "$path"
      archive=$tmp/$path ;;
    octopus-argocd-gateway-chart)
      set -- --set 'gateway.octopus.serverGrpcUrl=https://example.invalid,gateway.argocd.serverGrpcUrl=https://example.invalid' \
        --set 'gateway.argocd.authenticationTokenSecretName=example,registration.octopus.serverAccessTokenSecretName=example' \
        --set 'registration.octopus.name=app,registration.octopus.serverApiUrl=https://example.invalid' \
        --set 'registration.octopus.spaceId=Spaces-1,registration.octopus.environments={test}' ;;
  esac
  helm template app "$archive" -n apps --kube-version "$kube" "$@" > "$dest"
  [ -s "$dest" ] || die "$file rendered no objects"
)

check_pair() (
  pair=$1 arch=$2
  dir=$out/$pair/$arch
  mkdir -p "$dir"
  profile=$tmp/$arch.json
  case $pair in
    rancher|trident-operator|longhorn|secrets-store-csi-driver|rook-ceph)
      jq '.admissionUnchanged -= ["securityContext"]' "$profile" > "$dir/profile.json" ;;
    *) cp "$profile" "$dir/profile.json" ;;
  esac
  profile=$dir/profile.json
  if [ -n "$previous" ]; then
    source_dir=$previous/$pair/$arch
    cmp -s "$profile" "$source_dir/profile.json" || die "profile changed for $arch"
    images=$source_dir/images
    cp "$source_dir/collection.txt" "$source_dir/missing.txt" "$dir/"
  else
    images=$dir/images
    code=0
    "$tmp/kubepact-images" --profile "$profile" --out "$images" "$tmp/old.yaml" "$tmp/new.yaml" \
      > "$dir/collection.txt" 2> "$dir/missing.txt" || code=$?
    [ "$code" = 0 ] || [ "$code" = 2 ] || die "$pair collection failed"
  fi
  for mode in snapshot upgrade; do
    set --
    if [ "$mode" = upgrade ]; then set -- --upgrade; fi
    code=0
    report=$dir/$mode.json
    "$tmp/kubepact" check "$tmp/new.yaml" --baseline "$tmp/old.yaml" --namespace apps \
      --profile "$profile" --images "$images" --format json --as-of "$started" "$@" > "$report" || code=$?
    [ "$code" = 0 ] || [ "$code" = 1 ] || die "$pair $mode failed to produce a report"
    jq -e --argjson code "$code" '.gate.exitCode==$code' "$report" >/dev/null
    jq -r --arg name "$pair" --arg arch "$arch" --arg mode "$mode" --arg images "$(cat "$dir/collection.txt")" \
      '[$name,$arch,$mode,$images,.gate.exitCode,.coverage.fail,.coverage.unknown] | @tsv' "$report" >> "$tmp/results"
    case "$pair" in
      in-falcone) subject=/init/wait-for-documentdb ;;
      octopus-argocd-gateway-chart) subject=/app/helm-update ;;
      openldap-stack-ha)
        jq -e 'any(.results[]; .key.requirement=="/var/lib/ldap" and .reasonCode=="STORAGE_PATH_CHANGED")' "$report" >/dev/null || die "$pair storage regression"
        continue ;;
      *) continue ;;
    esac
    jq -e --arg subject "$subject" 'any(.results[]; (.key.subject | endswith($subject)) and .reasonCode=="IMAGE_USER_ROOT")' \
      "$report" >/dev/null || die "$pair missed the expected container"
  done
)

started=$(date -u +%Y-%m-%dT%H:%M:%SZ)
printf 'chart\tarch\tmode\timages\texit\tfailed\tunknown\n' > "$tmp/results"
while read -r name v1 d1 url1; do
  read -r other v2 d2 url2 || die "incomplete pair"
  [ "$other" = "$name" ] || die "mismatched pair"
  echo "$name $v1 -> $v2" >&2
  render_pair_member "$name" "$v1" "$d1" "$url1" "$tmp/old.yaml" </dev/null
  render_pair_member "$name" "$v2" "$d2" "$url2" "$tmp/new.yaml" </dev/null
  if [ -z "$out" ]; then
    "$tmp/kubepact-images" --list "$tmp/old.yaml" "$tmp/new.yaml"
  else
    for arch in $architectures; do check_pair "$name" "$arch" </dev/null; done
  fi
done < "$trial_lock"
if [ -n "$out" ]; then
  cp "$trial_lock" "$out/trial.lock"
  cp "$tmp/results" "$out/results.tsv"
  cat "$out/results.tsv"
fi
