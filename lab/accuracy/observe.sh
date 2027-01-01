#!/bin/sh
set -efu
case "${1:-}" in
  kubepact-*-upgrade) [ "$(hostname)" = "$1" ] || exit 3 ;;
  *) exit 3 ;;
esac
/usr/local/sbin/kubepact-isolate check offline
die() { echo "PostgreSQL lab: $*" >&2; exit 3; }
while read -r version digest; do
  /usr/local/bin/k3s ctr images import --base-name docker.io/library/postgres "$version.tar" >/dev/null
  /usr/local/bin/k3s ctr images ls > images
  awk -v ref="docker.io/library/postgres:$version-alpine" -v digest="$digest" \
    '$1==ref && $3==digest {found=1} END {exit !found}' images || die "import mismatch $version"
done < postgres.lock

kc() {
  /usr/local/bin/k3s kubectl --kubeconfig=/etc/rancher/k3s/k3s.yaml --request-timeout=90s -n "$ns" "$@"
}
db() { kc exec db -c db -- "$@"; }
sql() { db psql -XqAt -v ON_ERROR_STOP=1 -v VERBOSITY=verbose -U postgres -d postgres -c "$1"; }
uid() { kc get pvc "$1" -o 'jsonpath={.metadata.uid}'; }

launch() {
  kc create -f "$ns/$1.yaml" >/dev/null
  kc wait --for=condition=Ready --timeout=75s pod/db >/dev/null
  check_image "$2"
  [ "$(db postgres --version)" = "postgres (PostgreSQL) $2" ] || die "$ns: binary version mismatch"
}
check_image() {
  image=$(kc get pod db -o "jsonpath={.status.${2:-containerStatuses}[0].imageID}")
  manifest=$(awk -v v="$1" '$1==v {print $2}' postgres.lock)
  config=$(cat "$1.config")
  case "$image" in
    "$manifest"|*@"$manifest"|"$config") ;;
    *) die "$ns: image identity mismatch" ;;
  esac
}

initialize() {
  db initdb -U postgres -A trust --no-locale >/dev/null
}
boot() {
  db pg_ctl -w -t 30 -l /tmp/server.log -o "-c listen_addresses= -k /tmp" start >/dev/null 2>start.err
}
start() {
  first=unchanged
  if boot; then
    return 0
  fi
  if db grep -q 'has invalid permissions' /tmp/server.log 2>/dev/null; then
    mode=$(db stat -c %a /data/pg) || die "$ns: cannot read data mode"
    [ "$mode" = 2770 ] || die "$ns: unexpected directory mode"
    first=rejected-2770
    db sh -ec 'chmod 0700 "$PGDATA" && : > /tmp/server.log' || die "$ns: unable to normalize permissions"
    boot
  else
    return 1
  fi
}
stop() {
  db pg_ctl -w -t 30 -m fast stop >/dev/null
}
remove() {
  kc delete pod db --timeout=75s --wait=true >/dev/null
}
verify_server() {
  listeners=$(sql 'SHOW listen_addresses')
  [ "$(sql 'SHOW server_version')" = "$1" ] && [ -z "$listeners" ] ||
    die "$ns: unexpected server configuration"
}
read_marker() {
  [ "$(sql "SELECT $1 FROM records")" = marker ] || die "$ns: missing record"
}
reject_query() {
  if sql 'SELECT payload FROM records' >/dev/null 2>query.err; then die "$ns: unexpected read"; fi
  grep -Eq "ERROR: +$1:" query.err || die "$ns: unexpected SQL error"
}

if [ -f remount.sh ]; then
  . ./remount.sh
  exit 0
fi

printf 'case\tbaseline\tcandidate\tclaim\ttransition\trecovery\tcandidateMode\trollbackMode\n'
while read -r ns version claim migration; do
  echo "Observing $ns" >&2
  kc create namespace "$ns" >/dev/null
  kc create -f claim.yaml >/dev/null
  if [ "$claim" = replacement ]; then
    sed 's/name: records/name: replacement/' claim.yaml | kc create -f - >/dev/null
  fi
  launch old 17.6
  original=$(uid records)
  [ -n "$original" ] || die "$ns: missing baseline claim"
  initialize
  start
  [ "$first" = unchanged ] || die "$ns: initial permissions rejected"
  verify_server 17.6
  sql "CREATE TABLE records(payload text); INSERT INTO records VALUES ('marker')" >/dev/null
  read_marker payload
  stop
  remove

  launch new "$version"
  current=$(uid "$claim")
  [ -n "$current" ] || die "$ns: missing candidate claim"
  if [ "$current" = "$original" ]; then identity=same; else identity=different; fi
  if db test -f /data/pg/PG_VERSION 2>/dev/null; then
    [ "$(db cat /data/pg/PG_VERSION)" = 17 ] || die "$ns: unexpected on-disk version"
    if start; then
      verify_server "$version"
      read_marker payload
      db sh -ec 'if [ -n "$MIGRATION" ]; then psql -Xq -v ON_ERROR_STOP=1 -U postgres -d postgres -c "$MIGRATION"; fi'
      case "$migration" in
        rename) read_marker body ;;
        add) [ "$(sql 'SELECT count(body) FROM records')" = 0 ] || die "$ns: additive migration failed" ;;
        none) ;;
        *) die "unknown migration" ;;
      esac
      outcome=visible
      stop
    else
      db grep -q 'database files are incompatible with server' /tmp/server.log ||
        die "$ns: unexpected startup failure"
      outcome=incompatible
    fi
  else
    [ "$identity" = different ] && db test ! -e /data/pg || die "$ns: original directory missing"
    initialize
    start
    verify_server "$version"
    reject_query 42P01
    stop
    outcome=empty
  fi
  candidate_mode=$first
  remove

  launch old 17.6
  [ "$(uid records)" = "$original" ] || die "$ns: original claim changed"
  start
  verify_server 17.6
  if [ "$migration" = rename ]; then
    read_marker body
    reject_query 42703
    outcome=undefined-column
    sql 'ALTER TABLE records RENAME COLUMN body TO payload' >/dev/null
  fi
  read_marker payload
  stop
  remove
  printf '%s\t17.6\t%s\t%s\t%s\tvisible\t%s\t%s\n' "$ns" "$version" "$identity" "$outcome" "$candidate_mode" "$first"
done < cases
