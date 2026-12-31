#!/bin/sh
# Usage: sh review.sh BASE_COMMIT CANDIDATE_COMMIT BASELINE CANDIDATE PROFILE NAMESPACE
set -eu
umask 077

fail_review() {
  printf 'KubePact review incomplete. %s\n' "$1" >&2
  exit 3
}

require_commit() {
  case "$1" in
    ''|*[!0-9a-f]*) fail_review "Expected a commit ID." ;;
  esac
  [ "$(git rev-parse --verify "$1^{commit}" 2>/dev/null)" = "$1" ] ||
    fail_review "Fetch both commits before review."
}

read_input() {
  entry=$(git --literal-pathspecs ls-tree "$1" -- "$2" 2>/dev/null) || fail_review "Cannot read $3."
  case "$entry" in
    "100644 blob "*|"100755 blob "*) ;;
    *) fail_review "Expected a regular file for $3." ;;
  esac
  size=$(git cat-file -s "$1:$2" 2>/dev/null) || fail_review "Cannot inspect $3."
  [ "$size" -le 33554432 ] || fail_review "Input exceeds 32 MiB."
  git cat-file blob "$1:$2" > "$work/$3" 2>/dev/null || fail_review "Cannot extract $3."
}

[ "$#" = 6 ] || fail_review "Expected two commits, three input paths and a namespace."
require_commit "$1"
require_commit "$2"
work=$(mktemp -d /tmp/kubepact-review.XXXXXXXX)
trap 'rm -rf "$work"' EXIT
trap 'exit 3' HUP INT TERM
read_input "$1" "$3" baseline.yaml
read_input "$2" "$4" candidate.yaml
read_input "$1" "$5" profile.json

binary=${KUBEPACT_BIN:-}
if [ -z "$binary" ]; then
  # Never build the proposed revision or load its Go workspace.
  git archive "$1" go.mod go.sum cmd/kubepact internal > "$work/source.tar" ||
    fail_review "Provide KUBEPACT_BIN or the KubePact source in the base commit."
  binary=$work/kubepact
  (cd "$work" && tar -xf source.tar && GOWORK=off go build -mod=readonly -o "$binary" ./cmd/kubepact) ||
    fail_review "The base revision did not build."
fi

set -- check "$work/candidate.yaml" --baseline "$work/baseline.yaml" --namespace "$6" \
  --profile "$work/profile.json" --upgrade --strict --format markdown
if [ -n "${KUBEPACT_IMAGES:-}" ]; then set -- "$@" --images "$KUBEPACT_IMAGES"; fi
if [ -n "${KUBEPACT_BASELINE_IMAGES:-}" ]; then set -- "$@" --baseline-images "$KUBEPACT_BASELINE_IMAGES"; fi
status=0
"$binary" "$@" > "$work/review.md" 2> "$work/diagnostics" || status=$?
case "$status" in
  0|1|2) ;;
  *) fail_review "Checker exited $status. Reproduce locally for private diagnostics." ;;
esac
if ! grep -q '^## KubePact review ' "$work/review.md" ||
   ! grep -q " Exit $status (strict)$" "$work/review.md"; then
  fail_review "The checker produced an incomplete or inconsistent summary."
fi
cat "$work/review.md"
