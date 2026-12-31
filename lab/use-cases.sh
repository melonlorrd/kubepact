#!/bin/sh
# Usage: sh lab/use-cases.sh cases | survey | lab NEW_DIRECTORY
set -eu
umask 077
root=$(cd "$(dirname "$0")/.." && pwd)
die() { echo "use-cases: $*" >&2; exit 3; }
case "$#:${1:-}" in
  1:cases|1:survey|2:lab) ;;
  *) die "expected cases, survey or lab NEW_DIRECTORY" ;;
esac
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 3' HUP INT TERM
. "$root/lab/common.sh"
unset HELM_KUBECONTEXT HELM_KUBEAPISERVER HELM_KUBETOKEN HELM_KUBECAFILE HELM_REGISTRY_CONFIG
export KUBECONFIG=/dev/null DOCKER_CONFIG="$tmp/docker" HELM_PLUGINS="$tmp/plugins"
export HELM_CACHE_HOME="$tmp/cache" HELM_CONFIG_HOME="$tmp/config" HELM_DATA_HOME="$tmp/data"
mkdir "$tmp/docker"
for tool in helm jq curl; do
  command -v "$tool" >/dev/null || die "$tool is required"
done
(cd "$root" && go build -o "$tmp/kubepact" ./cmd/kubepact)
profile=$root/testdata/storage/profiles/arm64.json
report=$tmp/report.json

render_member() (
  side=$1 release=$2 chart=$3 version=$4 digest=$5 url=$6
  shift 6
  file=${chart##*/}-$version.tgz
  archive=$tmp/$file
  if [ -n "${KUBEPACT_ARCHIVES:-}" ]; then
    archive=$KUBEPACT_ARCHIVES/$file
    [ -f "$archive" ] || exit 10
  elif [ ! -f "$archive" ]; then
    curl -qfsSL --proto '=https' --max-time 90 --max-filesize 33554432 \
      "$url" -o "$tmp/fetch" 2>/dev/null || exit 10
    mv "$tmp/fetch" "$archive" || exit 3
  fi
  [ "sha256:$(sha "$archive")" = "$digest" ] || exit 11
  if [ "$side" = new ]; then set -- --is-upgrade "$@"; fi
  helm template "$release" "$archive" -n apps --kube-version 1.37.0 "$@" \
    > "$tmp/$side.yaml" 2>"$tmp/helm.err" || exit 12
)

check_pair() {
  code=0
  "$tmp/kubepact" check "$tmp/new.yaml" --baseline "$tmp/old.yaml" --upgrade \
    --namespace apps --profile "$profile" --as-of 2026-12-31T00:00:00Z \
    --format json >"$report" 2>"$tmp/check.err" || code=$?
  if [ "$code" -gt 1 ]; then return 1; fi
  jq -e --argjson code "$code" '.gate.exitCode == $code and (.results | type == "array")' \
    "$report" >/dev/null || die "invalid checker output"
}

survey_member() {
  result=0
  render_member "$1" app "$2" "$3" "$4" "$5" || result=$?
  case "$result" in
    0) ;;
    10) problem=$1-fetch ;;
    11) problem=$1-digest ;;
    12) problem=$1-render ;;
    *) die "unexpected render error for $2 $3" ;;
  esac
}

survey() {
  printf 'chart\tbaseline\tcandidate\tstatus\tpass\tfail\tunknown\n'
  while read -r chart old old_digest old_url; do
    read -r next new new_digest new_url || die "missing candidate for $chart"
    [ "$next" = "$chart" ] || die "mismatched chart pair"
    problem=
    survey_member old "$chart" "$old" "$old_digest" "$old_url"
    if [ -z "$problem" ]; then survey_member new "$chart" "$new" "$new_digest" "$new_url"; fi
    if [ -z "$problem" ]; then check_pair || problem=check-error; fi
    printf '%s\t%s\t%s\t' "$chart" "$old" "$new"
    if [ -n "$problem" ]; then
      printf '%s\t-\t-\t-\n' "$problem"
    else
      jq -r '
        def reasons($v):
          map(select(.verdict==$v)) | group_by(.reasonCode)
          | map(.[0].reasonCode+"="+(length|tostring)) | join(",") | if .=="" then "-" else . end;
        .results | map(select(.verdict != null)) |
        [(if length==0 then "no-verdict" else "checked" end),
         (map(select(.verdict=="pass"))|length), reasons("fail"), reasons("unknown")] | @tsv
      ' "$report"
    fi
  done < "$root/lab/major-upgrades.lock"
}

case_member() (
  side=$1 release=$2 chart=$3 version=$4
  shift 4
  lock=$root/lab/operator-cases.lock
  case "$chart" in */*) lock=$root/lab/major-upgrades.lock ;; esac
  entry=$(awk -v c="$chart" -v v="$version" '$1==c && $2==v {print $3, $4; exit}' "$lock")
  [ -n "$entry" ] || die "missing lock entry for $chart $version"
  render_member "$side" "$release" "$chart" "$version" "${entry%% *}" "${entry#* }" "$@" \
    || die "could not verify and render $chart $version (status $?)"
  if [ "$side" = new ]; then check_pair || die "checker error for $chart $version"; fi
)

expect_result() {
  assertion=$1
  shift
  jq -e --arg assertion "$assertion" --arg subject "$1" --arg requirement "$2" --arg verdict "$3" --arg reason "$4" '
    .gate.exitCode == (if $verdict == "fail" then 1 else 0 end) and
    ([.results[] | select(.key.assertion == $assertion and .key.subject == $subject and .key.requirement == $requirement)] |
      length == 1 and .[0].verdict == $verdict and .[0].reasonCode == $reason)
  ' "$report" >/dev/null || die "expected $4 for $1 $2"
  printf '%s\t%s\t%s\t%s\t%s\n' "$5" "$1" "$2" "$3" "$4"
}

tempo_ports() {
  chart=grafana/lgtm-distributed
  case_member old app "$chart" 2.1.0
  case_member new app "$chart" 3.0.0
  jq -e '[.results[] | select(.reasonCode=="SERVICE_TRANSITION_GAP"
    and .verdict=="unknown" and (.key.requirement | startswith("apps/Service/app-tempo-"))) | .key]
    | if length==6 then . else error("expected six Tempo port gaps") end' "$report" > "$tmp/ports"
  expect_result service.transition apps/Deployment/app-tempo-querier/app/querier \
    apps/Service/app-tempo-querier/http-metrics/TCP unknown SERVICE_TRANSITION_GAP direct
  mv "$tmp/new.yaml" "$tmp/candidate"
  awk '
    /^---/ {kind=name=""}
    /^kind: / {kind=$2}
    /^  name: / {name=$2}
    kind=="Service" && name ~ /^app-tempo-/ && $1=="targetPort:" && $2==3100 {
      sub(/3100/, "http-metrics")
      count++
    }
    {print}
    END {if (count!=6) exit 1}
  ' "$tmp/old.yaml" > "$tmp/new.yaml" || die "unexpected Tempo Service layout"
  for step in named upgrade; do
    if [ "$step" = upgrade ]; then
      mv "$tmp/new.yaml" "$tmp/old.yaml"
      mv "$tmp/candidate" "$tmp/new.yaml"
    fi
    check_pair || die "checker error in Tempo $step"
    jq -e --slurpfile ports "$tmp/ports" '
      [.results[] | select(.reasonCode=="SERVICE_COMPATIBLE" and .verdict=="pass") | .key] as $ok |
      .gate.exitCode==0 and ($ports[0] - $ok | length)==0
    ' "$report" >/dev/null || die "incompatible port in Tempo $step"
    expect_result service.transition apps/Deployment/app-tempo-querier/app/querier \
      apps/Service/app-tempo-querier/http-metrics/TCP pass SERVICE_COMPATIBLE "$step"
  done
}

cases() {
  printf 'step\tsubject\trequirement\tverdict\treason\n'
  chart=opensearch-dashboards
  subject=apps/Deployment/opensearch-dashboards/app/dashboards
  case_member old "$chart" "$chart" 2.27.0
  case_member new "$chart" "$chart" 2.27.1
  expect_result deployment.selector "$subject" spec.selector fail SELECTOR_IMMUTABLE upgrade
  case_member new "$chart" "$chart" 2.27.0 --set replicaCount=2
  expect_result deployment.selector "$subject" spec.selector pass SELECTOR_STABLE scale

  subject=apps/Job/app-authup-server-migration/app/migration
  requirement=apps/ConfigMap/app-authup-server-provisioning
  set -- --set server.provisioning.enabled=true --set-string 'server.provisioning.files.setup\.yaml=example: true'
  case_member old app authup 0.2.2
  case_member new app authup 0.2.2 "$@" --set server.migration.enabled=true
  expect_result helm.dependency "$subject" "$requirement" fail HOOK_TOO_LATE together
  case_member new app authup 0.3.0 "$@" --set server.migration.enabled=true
  jq -e --arg subject "$subject" --arg requirement "$requirement" '
    all(.results[]; .key.subject != $subject or .key.requirement != $requirement)
  ' "$report" >/dev/null || die "Authup migration still depends on provisioning"
  expect_result helm.dependency "$subject" 'apps/Secret/app-authup-postgresql[password]' pass HOOK_READY 0.3.0
  case_member old app authup 0.2.2 "$@"
  case_member new app authup 0.2.2 "$@" --set server.migration.enabled=true
  expect_result helm.dependency "$subject" "$requirement" pass HOOK_READY staged

  chart=tractusx-issuerservice
  subject=apps/Deployment/is-tractusx-issuerservice/app/tractusx-issuerservice
  requirement=apps/ConfigMap/is-tractusx-issuerservice-config
  case_member old is "$chart" v0.5.0-rc1
  case_member new is "$chart" v0.5.0-rc1 --set vault.hashicorp.timeout=31
  expect_result config.refresh "$subject" "$requirement" unknown CONFIG_STALE timeout
  case_member new is "$chart" v0.5.0-rc1 --set vault.hashicorp.timeout=31 \
    --set-string issuerservice.podAnnotations.revision=two
  expect_result config.refresh "$subject" "$requirement" pass CONFIG_REFRESHED restart

  subject=apps/Deployment/kubeshark-hub/app/hub
  requirement=apps/kubeshark-snapshots-pvc
  set -- --set tap.snapshots.local.storageClass=gp2,tap.snapshots.local.storageSize=100Gi
  case_member old kubeshark kubeshark 53.2.5 "$@"
  case_member new kubeshark kubeshark 53.3.0 "$@"
  expect_result storage.writer-overlap "$subject" "$requirement" unknown WRITER_UNRESOLVED 53.3.0
  case_member new kubeshark kubeshark 53.5.0 "$@"
  expect_result storage.writer-overlap "$subject" "$requirement" pass WRITER_SERIALIZED 53.5.0

  case_member old app argo/argo-rollouts 1.0.4
  case_member new app argo/argo-rollouts 2.0.0
  expect_result deployment.selector apps/Deployment/app-argo-rollouts/app/argo-rollouts spec.selector fail SELECTOR_IMMUTABLE upgrade
  case_member old app elastic/metricbeat 6.8.22
  case_member new app elastic/metricbeat 7.3.0
  expect_result deployment.selector apps/Deployment/app-metricbeat-metrics/app/metricbeat spec.selector fail SELECTOR_IMMUTABLE upgrade
  expect_result deployment.selector apps/Deployment/app-kube-state-metrics/app/kube-state-metrics spec.selector fail SELECTOR_IMMUTABLE dependency

  chart=prometheus/jiralert
  for release in app jiralert; do
    case_member old "$release" "$chart" 0.2.0
    case_member new "$release" "$chart" 1.0.0
    if [ "$release" = app ]; then
      expect_result deployment.selector apps/Deployment/app-jiralert/app/jiralert spec.selector fail SELECTOR_IMMUTABLE app
    else
      expect_result deployment.selector apps/Deployment/jiralert/app/jiralert spec.selector pass SELECTOR_STABLE jiralert
    fi
  done

  chart=grafana/loki-simple-scalable
  case_member old app "$chart" 0.4.0
  for step in defaults names replicas; do
    case "$step" in
      defaults) set --; verdict=fail; reason=STORAGE_UNUSED ;;
      names) set -- --set nameOverride=loki-simple-scalable
        verdict=unknown; reason=STORAGE_ORDINALS_UNRESOLVED ;;
      replicas) set -- "$@" --set read.replicas=1,write.replicas=1
        verdict=pass; reason=STORAGE_KEPT ;;
    esac
    case_member new app "$chart" 1.0.0 "$@"
    for component in read write; do
      expect_result storage.continuity "apps/StatefulSet/app-loki-simple-scalable-$component/app/loki" /var/loki "$verdict" "$reason" "$step"
    done
  done
  tempo_ports

  subject=apps/StatefulSet/app-logstash/app/logstash
  case_member old app elastic/logstash 6.8.22 --show-only templates/statefulset.yaml
  case_member new app elastic/logstash 7.5.0 --show-only templates/statefulset.yaml
  expect_result statefulset.update "$subject" spec fail STATEFULSET_IMMUTABLE service-removed
  jq -e 'any(.facts[]; (.id | endswith("#statefulset.update[spec].changedField")) and
    .value=="spec.serviceName")' "$report" >/dev/null || die "unexpected Logstash field change"
  awk '/^  selector:/ {print "  serviceName: app-logstash-headless"; count++}
    {print} END {if (count!=1) exit 1}' "$tmp/new.yaml" > "$tmp/fixed" || die "unexpected Logstash layout"
  mv "$tmp/fixed" "$tmp/new.yaml"
  check_pair || die "checker error in Logstash control"
  expect_result statefulset.update "$subject" spec pass STATEFULSET_STABLE service-restored

  subject=apps/StatefulSet/kafka-controller/app/kafka
  set -- --show-only templates/controller-eligible/statefulset.yaml \
    --set sasl.existingSecret=external-auth,kraft.existingClusterIdSecret=external-id
  case_member old kafka kafka 26.4.4 "$@" --set controller.persistence.size=8Gi
  case_member new kafka kafka 26.4.4 "$@" --set controller.persistence.size=16Gi
  expect_result statefulset.update "$subject" spec fail STATEFULSET_IMMUTABLE resize
  jq -e 'any(.facts[]; (.id | endswith("#statefulset.update[spec].changedField")) and
    .value=="spec.volumeClaimTemplates[0].spec.resources.requests.storage")' "$report" >/dev/null ||
    die "unexpected Kafka template change"
  case_member new kafka kafka 26.4.4 "$@" --set controller.persistence.size=8192Mi
  expect_result statefulset.update "$subject" spec pass STATEFULSET_STABLE equivalent
}

case "$1" in
  survey) survey ;;
  cases) cases ;;
  lab) . "$root/lab/cases/run.sh" ;;
esac
