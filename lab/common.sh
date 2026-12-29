# Sourced by collect.sh and run.sh. The caller defines root, lock, tmp and die.

marker=KUBEPACT_SECRET_MARKER

if command -v sha256sum >/dev/null; then
  sha() { sha256sum "$1" | cut -d' ' -f1; }
else
  sha() { shasum -a 256 "$1" | cut -d' ' -f1; }
fi

locked() { awk -v n="$1" '$1 == n { print $2 }' "$lock"; }

# verify NAME FILE: compare a file with the lock. Only collect.sh may add a missing entry.
verify() {
  got=sha256:$(sha "$2")
  want=$(locked "$1")
  if [ -z "$want" ]; then
    [ -n "${lock_append:-}" ] || die "$1: not in the lock"
    echo "$1 $got" >> "$lock"
  elif [ "$want" != "$got" ]; then
    die "$1: expected $want, got $got"
  fi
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

# render VERSION FILE [helm flags]: write the unmasked render of a digest-verified chart archive.
render() {
  version=$1 file=$2
  shift 2
  if [ ! -f "$tmp/dex-$version.tgz" ]; then
    helm pull dex --repo https://charts.dexidp.io --version "$version" -d "$tmp"
    verify "dex-$version.tgz" "$tmp/dex-$version.tgz"
  fi
  helm template dex "$tmp/dex-$version.tgz" -n dex --kube-version 1.37.0 "$@" -f "$root/lab/dex-values.yaml" > "$file"
}
