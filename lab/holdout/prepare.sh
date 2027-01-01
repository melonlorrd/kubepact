#!/usr/bin/env bash
set -euo pipefail
umask 077
cd "$(dirname "$0")/../.."
dest=$1
mkdir "$dest"
dest=$(cd "$dest" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
unset HELM_KUBEAPISERVER HELM_KUBECONTEXT HELM_KUBETOKEN
export HELM_CONFIG_HOME="$tmp/config" HELM_CACHE_HOME="$tmp/cache" HELM_DATA_HOME="$tmp/data" HELM_PLUGINS="$tmp/plugins" KUBECONFIG=/dev/null
go build -o "$tmp/project" ./lab/holdout
go build -o "$tmp/kubepact" ./cmd/kubepact
mkdir "$dest/bundle" "$dest/predictions"
cp lab/holdout/observe.sh "$dest/bundle"
printf 'pair\tchart\tbaseline\tcandidate\tstatus\tdeployments\n' > "$dest/pairs.tsv"
printf 'case\tdeployment\tverdict\treason\texit\n' > "$dest/predictions.tsv"
: > "$dest/bundle/cases"
member() {
  local side=$1 digest=$2 url=$3 archive="$tmp/archive.tgz"
  local flags=(--kube-version 1.37.0)
  if [ -n "${KUBEPACT_ARCHIVES:-}" ]; then
    cp "$KUBEPACT_ARCHIVES/${digest#sha256:}" "$archive" || return 10
  else
    curl -qfsSL --proto '=https' --max-time 60 --max-filesize 33554432 "$url" -o "$archive" || return 10
  fi
  [ "sha256:$(shasum -a 256 "$archive" | cut -c1-64)" = "$digest" ] || return 11
  if [ "$side" = new ]; then flags+=(--is-upgrade); fi
  helm template app "$archive" -n apps "${flags[@]}" 2>/dev/null |
    "$tmp/project" > "$tmp/$side" || return 12
}
i=0
while read -r chart before hash1 url1; do
  read -r other after hash2 url2
  test "$chart" = "$other"
  i=$((i+1))
  pair=$(printf '%02d' "$i")
  status=checked count=0
  for side in old new; do
    code=0
    if [ "$side" = old ]; then member old "$hash1" "$url1" || code=$?
    else member new "$hash2" "$url2" || code=$?
    fi
    case "$code" in
      0) continue ;;
      10) status=$side-fetch ;;
      11) status=$side-digest ;;
      12) status=$side-render ;;
      *) exit 3 ;;
    esac
    break
  done
  if [ "$status" = checked ]; then
    "$tmp/project" "$tmp/old" "$tmp/new" "$dest/bundle" "$pair" > "$tmp/names"
    while read -r id name; do
      count=$((count+1))
      echo "$id" >> "$dest/bundle/cases"
      report="$dest/predictions/$id.json"
      code=0
      "$tmp/kubepact" check "$dest/bundle/$id/new.yaml" --baseline "$dest/bundle/$id/old.yaml" \
        --upgrade --namespace "$id" --profile testdata/storage/profiles/arm64.json \
        --format json --as-of 2027-01-01T00:00:00Z > "$report" || code=$?
      test "$code" -le 1
      jq -er --arg id "$id" --arg name "$name" --argjson code "$code" '
        [.results[]|select(.key.assertion=="deployment.selector" and .key.subject==($id+"/Deployment/sample/app/app") and .key.requirement=="spec.selector")] as $r |
        select(.gate.exitCode==$code and ($r|length)==1) |
        [$id,$name,$r[0].verdict,$r[0].reasonCode,$code]|@tsv' "$report" >> "$dest/predictions.tsv"
    done < "$tmp/names"
    if [ "$count" = 0 ]; then status=no-match; fi
  fi
  printf '%s\t%s\t%s\t%s\t%s\t%s\n' "$pair" "$chart" "$before" "$after" "$status" "$count" >> "$dest/pairs.tsv"
done < lab/holdout/charts.lock
shasum -a 256 "$tmp/kubepact" | cut -c1-64 > "$dest/binary.sha256"
