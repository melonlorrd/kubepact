#!/bin/sh
# Collects the Dex releases into <fixture-root>/nonroot/releases and the
# storage releases into <fixture-root>/storage/releases.
# Requires network access.
# Usage: sh lab/collect.sh [fixture-root]
#
# lab/collect.lock pins every chart archive and image index by digest. An
# artifact missing from the lock is resolved once and appended. A digest
# mismatch stops the run and leaves the existing output unchanged.
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
out=${1:-$root/testdata}
lock=$root/lab/collect.lock

accept='application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json'

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM

die() { echo "collect: $*" >&2; exit 1; }

lock_append=1
. "$root/lab/common.sh"

for tool in awk base64 curl helm jq; do
  command -v "$tool" >/dev/null || die "$tool is required"
done

# fetch_object REFERENCE KIND TARGET FILE: save the raw bytes of a manifest or blob.
fetch_object() {
  host=${1%%/*}
  rest=${1#*/}
  repository=${rest%:*}
  [ "$host" != docker.io ] || host=registry-1.docker.io
  url=https://$host/v2/$repository/$2/$3

  challenge=$(curl -sSI -m 60 -H "Accept: $accept" "$url" | tr -d '\r' |
    awk 'tolower($1) == "www-authenticate:"')
  if [ -n "$challenge" ]; then
    realm=$(printf '%s' "$challenge" | sed -n 's/.*realm="\([^"]*\)".*/\1/p')
    service=$(printf '%s' "$challenge" | sed -n 's/.*service="\([^"]*\)".*/\1/p')
    token=$(curl -fsS -m 60 -G "$realm" --data-urlencode "service=$service" \
      --data-urlencode "scope=repository:$repository:pull" | jq -r '.token // .access_token')
    curl -fsSL -m 60 -H "Accept: $accept" -H "Authorization: Bearer $token" -o "$4" "$url"
  else
    curl -fsSL -m 60 -H "Accept: $accept" -o "$4" "$url"
  fi
}

# fetch_index REFERENCE FILE: save the raw bytes of an image index.
fetch_index() {
  want=$(locked "$1")
  rest=${1#*/}
  fetch_object "$1" manifests "${want:-${rest##*:}}" "$2"
  jq -e '.manifests | length > 0' "$2" >/dev/null || die "$1: not an image index"
  verify "$1" "$2"
}

# fetch_blob REFERENCE KIND DIGEST DIR: save a blob under the hex part of its verified digest.
fetch_blob() {
  printf '%s' "$3" | grep -Eq '^sha256:[0-9a-f]{64}$' || die "$1: invalid digest $3"
  fetch_object "$1" "$2" "$3" "$tmp/blob"
  [ "sha256:$(sha "$tmp/blob")" = "$3" ] || die "$1: $3 does not match its content"
  cp "$tmp/blob" "$4/${3#sha256:}"
}

# collect_blobs REFERENCE INDEX DIR: save the amd64 and arm64 manifests and configs.
collect_blobs() {
  mkdir -p "$3"
  jq -r '.manifests[] | select(.platform.os == "linux" and (.platform.architecture | IN("amd64", "arm64"))) | .digest' "$2" > "$tmp/digests"
  while read -r digest; do
    fetch_blob "$1" manifests "$digest" "$3"
    fetch_blob "$1" blobs "$(jq -r '.config.digest' "$3/${digest#sha256:}")" "$3"
  done < "$tmp/digests"
}

# release NAME VERSION [helm flags]: render the Dex chart and collect its indexes and image blobs.
release() {
  name=$1 version=$2
  shift 2
  dir=$tmp/out/nonroot/$name
  mkdir -p "$dir/indexes"
  render "$version" "$tmp/rendered.yaml" "$@"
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
    collect_blobs "$ref" "$tmp/$file" "$dir/blobs"
    jq -nc --arg r "$ref" --arg i "indexes/$file" --arg d "$(locked "$ref")" \
      '{reference: $r, index: $i, digest: $d}' >> "$tmp/images.jsonl"
  done < "$tmp/refs"

  jq -s --arg rev "$name" '{
    apiVersion: "kubepact.dev/v1alpha1",
    revision: $rev,
    manifests: "rendered.yaml",
    namespace: "dex",
    images: .,
    blobs: "blobs"
  }' "$tmp/images.jsonl" > "$dir/release.json"
}

[ -f "$lock" ] || : > "$lock"

release 0.24.1 0.24.1 --set securityContext.runAsNonRoot=true
release 0.25.2 0.25.2 --set securityContext.runAsNonRoot=true
release 0.25.2-repaired 0.25.2 --set securityContext.runAsNonRoot=true --set securityContext.runAsUser=1001
release 0.25.2-unenforced 0.25.2

# The withheld release is 0.25.2 without the image configs.
src=$tmp/out/nonroot/0.25.2 dst=$tmp/out/nonroot/0.25.2-withheld
cp -R "$src" "$dst"
for file in "$src"/blobs/*; do
  jq -r 'select(.layers) | .config.digest | ltrimstr("sha256:")' "$file"
done | while read -r config; do rm "$dst/blobs/$config"; done
jq '.revision = "0.25.2-withheld"' "$src/release.json" > "$dst/release.json"

# storage_release CHART REPOSITORY VERSION [helm flags]: render a published chart without images or blobs.
storage_release() {
  chart=$1 repository=$2 version=$3
  shift 3
  name=$chart-$version
  dir=$tmp/out/storage/$name
  mkdir -p "$dir"
  pull_chart "$chart" "$repository" "$version"
  render_chart "$name" "$tmp/rendered.yaml" "$@"
  # The mail chart renders the current time.
  sed 's|^\( *date/deploy-date: \).*|\1"2026-12-29"|' "$tmp/rendered.yaml" > "$tmp/dated.yaml"
  mask_secrets < "$tmp/dated.yaml" > "$dir/rendered.yaml"
  jq -n --arg rev "$name" '{
    apiVersion: "kubepact.dev/v1alpha1",
    revision: $rev,
    manifests: "rendered.yaml",
    namespace: "apps",
    images: []
  }' > "$dir/release.json"
}

storage_release mail https://bokysan.github.io/docker-postfix/ 3.6.1
storage_release mail https://bokysan.github.io/docker-postfix/ 5.2.1
storage_release uptime-kuma https://dirsigler.github.io/uptime-kuma-helm 3.0.0 \
  --set mariadb.enabled=true --set mariadb.auth.password=$marker --set mariadb.auth.rootPassword=$marker
storage_release uptime-kuma https://dirsigler.github.io/uptime-kuma-helm 4.0.0 --set mariadb.enabled=true
storage_release nexus3 https://stevehipwell.github.io/helm-charts/ 4.45.1 --set persistence.enabled=true
storage_release nexus3 https://stevehipwell.github.io/helm-charts/ 5.28.0 --set persistence.enabled=true
storage_release pgadmin4 https://helm.runix.net/ 1.62.0
storage_release pgadmin4 https://helm.runix.net/ 1.72.0

for set in nonroot storage; do
  mkdir -p "$out/$set/releases"
  for dir in "$tmp/out/$set"/*; do
    dest=$out/$set/releases/${dir##*/}
    stage=$(mktemp -d "$out/$set/releases/.collect.XXXXXX")
    cp -R "$dir" "$stage/new"
    if [ -e "$dest" ]; then mv "$dest" "$stage/previous"; fi
    if ! mv "$stage/new" "$dest"; then
      [ ! -e "$stage/previous" ] || mv "$stage/previous" "$dest"
      die "failed to publish release"
    fi
    rm -rf "${stage:?}"
  done
done
echo "collect: wrote $out"
