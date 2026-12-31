#!/bin/sh
set -efu
case "${1:-}" in
  kubepact-*-upgrade) [ "$(hostname)" = "$1" ] || exit 3  ;;
  *) exit 3  ;;
esac
/usr/local/sbin/kubepact-isolate check offline

guest_kubectl() { /usr/local/bin/k3s kubectl --kubeconfig=/etc/rancher/k3s/k3s.yaml --request-timeout=60s -n "$ns" "$@"; }
apply() { guest_kubectl apply -f "$1.json" >/dev/null; }
ready() { guest_kubectl rollout status --timeout=90s -f "$1.json" >/dev/null; }

for ns in argo jira ksm metric os tx moved kept; do
  guest_kubectl create ns "$ns" >/dev/null
  case "$ns" in
    tx) apply cm0; apply tx0 ;;
    moved|kept) apply read0; apply write0 ;;
    *) apply "${ns}0" ;;
  esac
done
for ns in argo jira ksm metric os; do
  ready "${ns}0"
  if apply "${ns}1" 2>err; then echo "$ns changed accepted"
  elif grep -q 'spec.selector:.*field is immutable' err; then echo "$ns changed immutable"
  else echo "$ns changed unrelated"; fi
  apply "${ns}2"
  ready "${ns}2"
  echo "$ns stable accepted"
done

ns=tx
deploy=deployment/is-tractusx-issuerservice
for i in 0 1 2; do
  apply "cm$i"; apply "tx$i"
  ready "tx$i"
  observed=$(guest_kubectl exec "$deploy" -- env | grep '^edc[.]vault[.]hashicorp[.]timeout[.]seconds=' | cut -d= -f2)
  config=$(guest_kubectl get configmap is-tractusx-issuerservice-config -o 'go-template={{index .data "edc.vault.hashicorp.timeout.seconds"}}')
  id=$(guest_kubectl get pod -o 'jsonpath={.items[?(@.status.phase=="Running")].metadata.uid}')
  [ -n "$id" ] && [ -n "$observed" ] && [ -n "$config" ] || exit 3
  if [ "$i" = 0 ]; then original=$id; fi
  if [ "$id" = "$original" ]; then identity=original; else identity=replaced; fi
  echo "tx $i $identity config=$config env=$observed"
done

for ns in moved kept; do
  for part in read write; do
    ready "${part}0"
    pod="app-loki-simple-scalable-$part-0"
    guest_kubectl exec "$pod" -- sh -ec "echo $part > /var/loki/marker"
    [ "$(guest_kubectl exec "$pod" -- cat /var/loki/marker)" = "$part" ]
    oldid=$(guest_kubectl get pod "$pod" -o 'jsonpath={.metadata.uid}')
    guest_kubectl delete pod "$pod" --wait=true >/dev/null
    guest_kubectl wait --for=create --timeout=90s "pod/$pod" >/dev/null
    guest_kubectl wait --for=condition=Ready --timeout=90s "pod/$pod" >/dev/null
    [ "$(guest_kubectl exec "$pod" -- cat /var/loki/marker)" = "$part" ]
    current=$(guest_kubectl get pod "$pod" -o 'jsonpath={.metadata.uid}')
    [ -n "$oldid" ] && [ -n "$current" ] && [ "$oldid" != "$current" ] || exit 3
    echo "$ns $part restart visible"
  done
  if [ "$ns" = moved ]; then
    apply read1; apply write1
    guest_kubectl delete -f read0.json -f write0.json --wait=true >/dev/null
    ready read1; ready write1
  else
    apply read2; apply write2
    ready read2; ready write2
  fi
  for part in read write; do
    old="app-loki-simple-scalable-$part-0"
    pod=$old
    if [ "$ns" = moved ]; then pod="app-loki-$part-0"; fi
    oldstate=$(guest_kubectl get "pvc/data-$old" -o 'jsonpath={.status.phase}')
    claim=$(guest_kubectl get pod "$pod" -o 'jsonpath={.spec.volumes[?(@.name=="data")].persistentVolumeClaim.claimName}')
    marker=$(guest_kubectl exec "$pod" -- sh -ec 'test -d /var/loki; if test -f /var/loki/marker; then cat /var/loki/marker;else echo absent; fi')
    echo "$ns $part claim=$claim original=$oldstate marker=$marker"
  done
done

name=app-tempo-querier
probe() {
  guest_kubectl rollout status deployment/$name --timeout=60s >/dev/null
  svc=$(guest_kubectl get svc $name -o 'jsonpath={.spec.clusterIP}:{.spec.ports[0].port}')
  sleep 2
  prev=
  for _ in $(seq 1 12); do
    slice=$(guest_kubectl get endpointslice -l kubernetes.io/service-name=$name -o 'jsonpath={range .items[*]}{.ports[0].port}{" "}{range .endpoints[?(@.conditions.ready==true)]}{.addresses[0]}{" "}{end}{end}')
    read -r dest backend extra <<EOF
$slice
EOF
    if [ -z "$backend" ] || [ -n "$extra" ]; then sleep 1; continue; fi
    listen=$(guest_kubectl get deployment $name -o 'jsonpath={.spec.template.spec.containers[0].ports[0].containerPort}')
    direct=$(curl --noproxy '*' --max-time 2 -fs "http://$backend:$listen/") || exit 3
    via=$(curl --noproxy '*' --max-time 2 -fs "http://$svc/") || via=unreachable
    result="$ns port=${svc##*:} endpoint=$dest listener=$listen direct=$direct via=$via"
    if [ "$prev" = "$result" ]; then echo "$result";return; fi
    prev=$result
    sleep 1
  done
  exit 3
}
for ns in pods-first service-first staged; do
  guest_kubectl create namespace "$ns" >/dev/null
  apply pod-old
  apply service-old
done
for ns in pods-first service-first staged; do
  probe
  case "$ns" in
    pods-first) apply pod-new; probe; apply service-new ;;
    service-first) apply service-new; probe; apply pod-new ;;
    staged) apply service-named; probe; apply pod-new; probe; apply service-new ;;
  esac
  probe
done
