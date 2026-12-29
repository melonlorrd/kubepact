# Incidents

## Usefulness gate

The gate evaluates 10 public Kubernetes failure reports. The threshold is defined in the [MVP exit criteria](../mvp.md#exit-criteria).

### Selection

1. Fix the search queries, date range and sort order, and record them on this page.
2. Take the first 10 reports in which a release, cluster or configuration change preceded a workload failure.
3. Record all 10 before evaluating any of them. Unfavorable reports are not replaced.

The reports under [Public reports](#public-reports) were chosen while designing the checks and do not count.

### Record

| Field | Content |
|---|---|
| Report | Link and date |
| Change | Release, cluster or configuration change that preceded the failure |
| Symptom | Observed Kubernetes state or error |
| Decisive fact | Input that explains the failure |
| Available before rollout | Whether release artifacts or a target profile contained that fact |
| Alternatives | Whether a manifest diff, Kyverno or Conftest identifies the failure |
| Result | Detectable or not detectable by KubePact, with the required check |

No reports have been selected.

### Direct observations

Failures seen by project users are recorded in the same format as they occur, without client names, hostnames, credentials or private image names. They inform the order of later checks and do not count toward the gate.

## Public reports

These reports are candidates for reproduction. #8953 is the [platform incident](../spec/checks.md#platform-incident). Neither it nor the [MVP incident](../mvp.md#reference-incident) counts toward the gate. The current Cloud SQL Proxy `1.17` image has a numeric user, so that tag no longer reproduces #386.

| Report | What a useful test would distinguish |
|---|---|
| [Prometheus Operator #8953](https://github.com/prometheus-operator/prometheus-operator/issues/8953) | An index lost ARM64 coverage. Multiple AMD64 entries must not count as multiple platforms. |
| [Cloud SQL Proxy #386](https://github.com/GoogleCloudPlatform/cloud-sql-proxy/issues/386) | Named image user fails the kubelet check. A different numeric UID can still fail on the working directory. |
| [Jaeger #105](https://github.com/jaegertracing/helm-charts/issues/105) | Image defaults to root under a non-root requirement. Test with a valid override. |
| [OpenTelemetry Operator #2053](https://github.com/open-telemetry/opentelemetry-operator/issues/2053) | Injection adds an incompatible container. Compare rendered and admitted Pod evidence. |
| [Headlamp #4830](https://github.com/kubernetes-sigs/headlamp/issues/4830) | Required startup directory creation on a read-only filesystem. |
| [Grafana in kube-prometheus #1623](https://github.com/prometheus-operator/kube-prometheus/issues/1623) | A conditional plugin installation needs temporary storage. Turn the feature off as a control. |
| [Bitnami PostgreSQL HA #22990](https://github.com/bitnami/charts/issues/22990) | Separate mount writability from UID-based denial on the same path. |
| [Traefik #164](https://github.com/traefik/traefik-helm-chart/issues/164) | An app rejects permissions that are too broad even when the kernel allows access. |
| [Kubernetes #98656](https://github.com/kubernetes/kubernetes/issues/98656) | Quota blocks Pod creation during rollout. A retry delay differs from permanent incompatibility. |
| [Elastic Cloud on Kubernetes #2853](https://github.com/elastic/cloud-on-k8s/issues/2853) | A workload requires a higher node setting. Check the configured mode and per-node evidence. |
