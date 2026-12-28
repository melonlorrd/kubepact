#!/bin/sh
# Collects the MVP fixtures into testdata/mvp/releases. Requires network access.
# Usage: sh lab/collect.sh [output-dir]
#
# lab/collect.lock pins every chart archive and image index by digest. An
# artifact missing from the lock is resolved once and appended. A digest
# mismatch stops the run and leaves the existing output unchanged.
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
out=${1:-$root/testdata/mvp/releases}
lock=$root/lab/collect.lock

repo=https://prometheus-community.github.io/helm-charts
chart=kube-prometheus-stack
operator=quay.io/prometheus-operator/prometheus-operator
marker=KUBEPACT_SECRET_MARKER
accept='application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json'

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM

die() { echo "collect: $*" >&2; exit 1; }

for tool in awk base64 curl helm jq; do
  command -v "$tool" >/dev/null || die "$tool is required"
done
if command -v sha256sum >/dev/null; then
  sha() { sha256sum "$1" | cut -d' ' -f1; }
else
  sha() { shasum -a 256 "$1" | cut -d' ' -f1; }
fi

locked() { awk -v n="$1" '$1 == n { print $2 }' "$lock"; }

# verify NAME FILE: compare a file with the lock, or add it when absent.
verify() {
  got=sha256:$(sha "$2")
  want=$(locked "$1")
  if [ -z "$want" ]; then
    echo "$1 $got" >> "$lock"
  elif [ "$want" != "$got" ]; then
    die "$1: expected $want, got $got"
  fi
}

# fetch_index REFERENCE FILE: save the raw bytes of an image index.
fetch_index() {
  host=${1%%/*}
  rest=${1#*/}
  repository=${rest%:*}
  want=$(locked "$1")
  target=${want:-${rest##*:}}
  [ "$host" != docker.io ] || host=registry-1.docker.io
  url=https://$host/v2/$repository/manifests/$target

  challenge=$(curl -sSI -m 60 -H "Accept: $accept" "$url" | tr -d '\r' |
    awk 'tolower($1) == "www-authenticate:"')
  if [ -n "$challenge" ]; then
    realm=$(printf '%s' "$challenge" | sed -n 's/.*realm="\([^"]*\)".*/\1/p')
    service=$(printf '%s' "$challenge" | sed -n 's/.*service="\([^"]*\)".*/\1/p')
    token=$(curl -fsS -m 60 -G "$realm" --data-urlencode "service=$service" \
      --data-urlencode "scope=repository:$repository:pull" | jq -r '.token // .access_token')
    curl -fsSL -m 60 -H "Accept: $accept" -H "Authorization: Bearer $token" -o "$2" "$url"
  else
    curl -fsSL -m 60 -H "Accept: $accept" -o "$2" "$url"
  fi
  jq -e '.manifests | length > 0' "$2" >/dev/null || die "$1: not an image index"
  verify "$1" "$2"
}

# mask_secrets: replace every nonempty value in Secret data with the marker.
mask_secrets() {
  awk -v v="$(printf '%s' "$marker" | base64)" '
    /^---/                      { secret = 0; data = 0 }
    /^kind: Secret *$/          { secret = 1 }
    /^[^ #]/                    { data = secret && /^(data|stringData): *$/ }
    data && /^  [^ :]+: *[|>]/  { print "multi-line Secret value" > "/dev/stderr"; exit 1 }
    data && /^  [^ :]+: *[^ "]/ || data && /^  [^ :]+: *"[^"]/ {
      sub(/:.*/, ": \"" v "\"")
    }
    { print }
  '
}

# release NAME VERSION [helm flags]: render a chart and collect its indexes.
release() {
  name=$1 version=$2
  shift 2
  dir=$tmp/out/$name
  mkdir -p "$dir/indexes"
  if [ ! -f "$tmp/$chart-$version.tgz" ]; then
    helm pull "$chart" --repo "$repo" --version "$version" -d "$tmp"
    verify "$chart-$version.tgz" "$tmp/$chart-$version.tgz"
  fi
  helm template kps "$tmp/$chart-$version.tgz" -n monitoring --kube-version 1.37.0 \
    --set grafana.adminPassword="$marker" "$@" > "$tmp/rendered.yaml"
  mask_secrets < "$tmp/rendered.yaml" > "$dir/rendered.yaml"

  # Container images only. Custom resources and arguments stay unassessed.
  awk '
    function flush() { if (kind ~ /^(Pod|Deployment|StatefulSet|DaemonSet|Job|CronJob)$/) printf "%s", refs; refs = "" }
    /^---/     { flush(); kind = "" }
    /^kind: /  { kind = $2 }
    /^ +(- )?image: / { r = $NF; gsub(/"/, "", r); refs = refs r "\n" }
    END        { flush() }
  ' "$dir/rendered.yaml" | sort -u > "$tmp/refs"
  [ -s "$tmp/refs" ] || die "$name: no container images found"

  : > "$tmp/images.jsonl"
  while read -r ref; do
    file=$(printf '%s' "$ref" | tr '/:' '__').json
    [ -f "$tmp/$file" ] || fetch_index "$ref" "$tmp/$file"
    cp "$tmp/$file" "$dir/indexes/$file"
    jq -nc --arg r "$ref" --arg i "indexes/$file" --arg d "$(locked "$ref")" \
      '{reference: $r, index: $i, digest: $d}' >> "$tmp/images.jsonl"
  done < "$tmp/refs"

  jq -s --arg rev "$name" '{
    apiVersion: "kubepact.dev/v1alpha1",
    revision: $rev,
    manifests: "rendered.yaml",
    namespace: "monitoring",
    images: .
  }' "$tmp/images.jsonl" > "$dir/release.json"
}

[ -f "$lock" ] || : > "$lock"

release 92.22.0 92.22.0
release 93.0.0 93.0.0
release 93.0.0-repaired 93.0.0 \
  --set prometheusOperator.image.tag=v0.95.2 \
  --set prometheusOperator.prometheusConfigReloader.image.tag=v0.95.2

# The withheld release is 93.0.0 without the operator index.
src=$tmp/out/93.0.0 dst=$tmp/out/93.0.0-withheld
cp -R "$src" "$dst"
rm "$dst/$(jq -r --arg o "$operator:" '.images[] | select(.reference | startswith($o)) | .index' "$src/release.json")"
jq --arg o "$operator:" '.revision = "93.0.0-withheld"
  | .images |= map(select(.reference | startswith($o) | not))' "$src/release.json" > "$dst/release.json"

mkdir -p "$out"
for dir in "$tmp"/out/*; do
  rm -rf "${out:?}/${dir##*/}"
  cp -R "$dir" "$out/"
done
echo "collect: wrote $out"
