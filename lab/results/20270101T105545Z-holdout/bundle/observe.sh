#!/bin/sh
set -efu
case "${1:-}" in
  kubepact-*-upgrade) [ "$(hostname)" = "$1" ] || exit 3 ;;
  *) exit 3 ;;
esac
/usr/local/sbin/kubepact-isolate check offline
kc() {
  /usr/local/bin/k3s kubectl --kubeconfig=/etc/rancher/k3s/k3s.yaml --request-timeout=30s -n "$id" "$@"
}
printf 'case\tobserved\n'
while read -r id; do
  kc create namespace "$id" >/dev/null
  if ! kc create -f "$id/old.yaml" >/dev/null 2>error; then
    outcome=baseline-error
  elif kc replace --dry-run=server -f "$id/new.yaml" >/dev/null 2>error; then
    outcome=accepted
  elif grep -q 'spec.selector:.*field is immutable' error; then
    outcome=immutable
  else
    outcome=other-error
  fi
  printf '%s\t%s\n' "$id" "$outcome"
done < cases
