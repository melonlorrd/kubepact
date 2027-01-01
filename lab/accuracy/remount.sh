# Sourced by the PostgreSQL observer after verifying the guest and importing images.
claim() {
  if [ "$storage" = local-path ]; then
    kc create -f claim.yaml >/dev/null
    return
  fi
  case "$storage" in local|hostPath) ;; *) die "invalid volume plugin" ;; esac
  dir=/var/lib/kubepact-remount/$ns
  mkdir "$dir"
  chown 70:70 "$dir"
  chmod 0770 "$dir"
  kc create -f - >/dev/null <<YAML
apiVersion: v1
kind: PersistentVolume
metadata: {name: $ns}
spec:
  capacity: {storage: 256Mi}
  storageClassName: ""
  accessModes: [ReadWriteOnce]
  persistentVolumeReclaimPolicy: Retain
  claimRef: {namespace: $ns, name: records}
  $storage: {path: $dir}
  nodeAffinity:
    required:
      nodeSelectorTerms:
      - matchExpressions:
        - key: kubernetes.io/hostname
          operator: In
          values: [$(hostname)]
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: records}
spec:
  volumeName: $ns
  storageClassName: ""
  accessModes: [ReadWriteOnce]
  resources: {requests: {storage: 256Mi}}
YAML
}

server() {
  kc create -f "$ns/$1.yaml" >/dev/null
  outcome=
  for i in $(seq 1 75); do
    phase=$(kc get pod db -o 'jsonpath={.status.phase}')
    case "$phase" in
      Failed)
        kc logs db -c db > server.log
        grep -Fq 'data directory "/data/pg" has invalid permissions' server.log || die "$ns: unrelated startup failure"
        outcome=rejected
        break ;;
      Running)
        if db pg_isready -U postgres -d postgres >/dev/null 2>&1; then
          verify_server "$2"
          read_marker payload
          outcome=visible
          break
        fi ;;
    esac
    sleep 1
  done
  [ -n "$outcome" ] || die "$ns: server did not settle"
  check_image "$2"
  check_image "$2" initContainerStatuses
  [ "$(uid records)" = "$original" ] || die "$ns: claim changed"
  before=$(kc logs db -c inspect)
  after=-
  if [ "$outcome" = visible ]; then
    after=$(db stat -c %a:%u:%g /data/pg)
  fi
  remove
}

mkdir /var/lib/kubepact-remount
printf 'case\tplugin\troot\tbaseline\tremounted\tstarted\toutcome\trecovery\n'
while read -r ns storage group policy startup; do
  echo "Observing $ns" >&2
  kc create namespace "$ns" >/dev/null
  claim
  launch old 17.6
  original=$(uid records)
  [ -n "$original" ] || die "$ns: missing baseline claim"
  pv=$(kc get pvc records -o 'jsonpath={.spec.volumeName}')
  plugin=$(kc get pv "$pv" -o go-template='{{if .spec.local}}local{{else if .spec.hostPath}}hostPath{{end}}')
  [ -n "$plugin" ] || die "$ns: unexpected volume type"
  [ "$storage" = local-path ] || [ "$storage" = "$plugin" ] || die "$ns: plugin mismatch"
  initialize
  boot
  verify_server 17.6
  sql "CREATE TABLE records(payload text); INSERT INTO records VALUES ('marker')" >/dev/null
  read_marker payload
  stop
  root_mode=$(db stat -c %a:%u:%g /data)
  baseline=$(db stat -c %a:%u:%g /data/pg)
  remove
  server new 17.7
  mounted=$before started=$after observed=$outcome
  server recovery 17.6
  [ "$outcome" = visible ] || die "$ns: failed recovery"
  printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' "$ns" "$plugin" "$root_mode" "$baseline" "$mounted" "$started" "$observed" "$after"
done < cases
