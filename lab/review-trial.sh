#!/bin/sh
# Independently inspect image evidence from a 33-pair collection and its optional replay.
set -eu
umask 077
root=$(cd "$(dirname "$0")/.." && pwd)
die() { echo "review: $*" >&2; exit 3; }
[ "$#" = 1 ] || [ "$#" = 2 ] || die "expected COLLECTION [REPLAY]"
collection=$1
reports=${2:-$1}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
. "$root/lab/common.sh"
for dir in "$collection" "$reports"; do
  cmp -s "$dir/trial.lock" "$root/lab/trial-33.lock" || die "unexpected trial lock"
  [ -f "$dir/results.tsv" ] || die "incomplete trial"
done
awk 'NR%2 {print $1}' "$root/lab/trial-33.lock" > "$tmp/charts"
[ "$(sort -u "$tmp/charts" | wc -l)" -eq 33 ] || die "expected 33 charts"

blob() {
  printf '%s\n' "$1" | grep -Eq '^sha256:[a-f0-9]{64}$' || die "invalid blob digest"
  path=$images/blobs/${1#sha256:}
  [ "sha256:$(sha "$path")" = "$1" ] || die "blob mismatch"
  printf '%s\n' "$path"
}

while read -r chart; do
  evidence=$collection/$chart/amd64
  images=$evidence/images
  read -r have _ total rest < "$evidence/collection.txt"
  [ "$have" -eq "$(jq '.images|length' "$images/images.json")" ] || die "$chart image count"
  [ "$total" -eq "$((have + $(wc -l < "$evidence/missing.txt")))" ] || die "$chart missing reasons"
  for mode in snapshot upgrade; do
    report=$reports/$chart/amd64/$mode.json
    jq -r '
      (.facts | INDEX(.id)) as $facts |
      .results[] | select(.verdict=="fail") |
      [.key.subject,.key.requirement,.reasonCode,
       ([.evidenceRefs[] | select(endswith("#image.user")) | $facts[.].origin] | first // "_")] | @tsv' \
       "$report" > "$tmp/failures"
    while IFS="$(printf '\t')" read -r subject requirement reason digest; do
      case $reason in
        IMAGE_USER_ROOT|IMAGE_USER_NAMED)
          manifest=$(blob "$digest")
          config=$(jq -er .config.digest "$manifest")
          file=$(blob "$config")
          jq -e --arg reason "$reason" '
            ((.config.User // "") | split(":") | first // "") as $user |
            if $reason=="IMAGE_USER_ROOT" then $user=="" or $user=="0"
            else $user!="" and ($user | test("^[0-9]+$") | not) end' "$file" >/dev/null ||
            die "$chart image user disagrees with $reason"
          status=verified ;;
        *) status=review ;;
      esac
      printf '%s\t%s\t%s\t%s\t%s\t%s\n' "$chart" "$mode" "$subject" "$requirement" "$reason" "$status"
    done < "$tmp/failures"
  done
done < "$tmp/charts"
