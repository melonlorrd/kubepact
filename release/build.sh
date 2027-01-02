#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
version=$(sed -n 's/^const Version = "\([0-9][0-9.]*\)"$/\1/p' internal/release/version.go)
[ -n "$version" ] && [ "$#" -eq 2 ] && [ "$1" = "v$version" ] || {
  echo "usage: sh release/build.sh v$version NEW_DIRECTORY" >&2
  exit 1
}
mkdir "$2"
out=$(cd "$2" && pwd)
export CGO_ENABLED=0 GOWORK=off
for target in linux-amd64 linux-arm64 darwin-arm64; do
  export GOOS=${target%-*} GOARCH=${target#*-}
  go list -mod=readonly -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}@{{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/... >> "$out/modules"
  for cmd in kubepact kubepact-images; do
    go build -mod=readonly -trimpath -buildvcs=false -ldflags="-s -w" -o "$out/$cmd-$target" "./cmd/$cmd"
  done
done

cp LICENSE "$out"
cp docs/demo.html "$out/kubepact-demo.html"
{
  printf 'Go %s\n\n' "$(go env GOVERSION)"
  cat "$(go env GOROOT)/LICENSE"
  LC_ALL=C sort -u "$out/modules" > "$out/sorted"
  while read -r module dir; do
    [ -n "$module" ] || continue
    printf '\n\n%s\n\n' "$module"
    found=no
    for file in "$dir"/*; do
      case ${file##*/} in
        LICENSE*|License.txt|NOTICE*) ;;
        *) continue ;;
      esac
      [ -f "$file" ] || continue
      cat "$file"
      found=yes
    done
    [ "$found" = yes ] || { echo "Missing license for $module" >&2; exit 1; }
  done < "$out/sorted"
} > "$out/THIRD_PARTY_NOTICES.txt"
rm "$out/modules" "$out/sorted"
cd "$out"
if command -v sha256sum >/dev/null; then
  sha256sum LICENSE THIRD_PARTY_NOTICES.txt kubepact-* > SHA256SUMS
else
  shasum -a 256 LICENSE THIRD_PARTY_NOTICES.txt kubepact-* > SHA256SUMS
fi
