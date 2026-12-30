# Incidents

## Usefulness gate

The gate evaluates 10 public Kubernetes failure reports. The threshold is defined in the [MVP exit criteria](../mvp.md#exit-criteria).

### Selection

1. Fix the search queries, date range and sort order, and record them on this page.
2. Take the first 10 reports in which a release, cluster or configuration change preceded a workload failure.
3. Record all 10 before evaluating any of them. Unfavorable reports are not replaced.

The reports under [Public reports](#public-reports) were chosen while designing the checks and do not count.

### Search rules

Fixed on 2026-12-29, before the first search.

- Source: GitHub issue search over all public repositories.
- Query, once per symptom: `"<symptom>" "helm upgrade" is:issue is:closed reason:completed comments:>0 created:2025-12-01..2026-11-30`
- Symptoms: `CrashLoopBackOff`, `ImagePullBackOff`, `CreateContainerConfigError`, `CreateContainerError`, `FailedScheduling`, `OOMKilled`, `FailedCreate`.
- Order: the results of all queries merged, newest creation date first, duplicates removed.
- A report qualifies when a real user or maintainer describes a workload that failed in a cluster after a release, cluster or configuration change, and the issue or its linked fix states the cause.
- At most one report per repository. Automated issues, feature requests, test-suite failures and issues without a stated cause are skipped. Each skipped issue is recorded with a reason.
- Detectability is not considered during selection.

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

### Selected reports

The numbers give the position in the [screening record](gate-screening.md).

| Number | Report | Created | Workload | Change | Symptom |
|---|---|---|---|---|---|
| 11 | [defilantech/infercost #116](https://github.com/defilantech/infercost/issues/116) | 2026-11-25 | InferCost controller | Chart upgrade with a persistent sample store | New Pod in `CrashLoopBackOff`, rollout never completes |
| 18 | [vadimzharov/agenthive #306](https://github.com/vadimzharov/agenthive/issues/306) | 2026-11-23 | AgentHive clone Job | Upgrade to `v0.5.4`, which enforces the `restricted` Pod Security level | `FailedCreate`, new agents never start |
| 20 | [openbkn-ai/openbkn-deploy #105](https://github.com/openbkn-ai/openbkn-deploy/issues/105) | 2026-11-23 | OpenBKN project service | Installer upgrade selected a chart of another edition | `Init:ImagePullBackOff` |
| 33 | [gke-labs/kube-agents #6226](https://github.com/gke-labs/kube-agents/issues/6226) | 2026-11-17 | kube-agents companion images | Upgrade `v0.21.0` to `v0.33.0` with a private registry | `ImagePullBackOff`, and admission rejected the NATS image |
| 36 | [NVIDIA/NVSentinel #2410](https://github.com/NVIDIA/NVSentinel/issues/2410) | 2026-11-16 | NVSentinel MongoDB | Node kernel update to 6.19 or newer | `CrashLoopBackOff` with empty logs |
| 41 | [kaito-project/kaito #2534](https://github.com/kaito-project/kaito/issues/2534) | 2026-11-13 | KAITO RAG engine | Release `v0.13.0` | `ImagePullBackOff` |
| 45 | [Niecke/lumios #623](https://github.com/Niecke/lumios/issues/623) | 2026-11-11 | Lumios workers | First install on a new cluster | Workers exit with code 1, install never completes |
| 55 | [Azure/taugrid #527](https://github.com/Azure/taugrid/issues/527) | 2026-11-04 | TauGrid portal | Release `0.4.8` | `ImagePullBackOff` |
| 56 | [krateo-blueprints/krateo-openstack-blueprint #159](https://github.com/krateo-blueprints/krateo-openstack-blueprint/issues/159) | 2026-11-04 | OpenStack blueprint, neutron agents | Install on two node pools with separate labels | Twelve Pods stay in `Init:0/2` |
| 60 | [langfuse/langfuse-k8s #454](https://github.com/langfuse/langfuse-k8s/issues/454) | 2026-11-02 | Langfuse ClickHouse and Keeper | Chart update of the bundled image tags | `ImagePullBackOff` |

### Evaluation

Evaluated on 2026-12-29 from the issue text, comments and public chart sources. No report was reproduced. "Counts" requires that KubePact could detect the failure and that a manifest diff, Kyverno and Conftest do not.

| Number | Decisive fact | Available before rollout | Alternatives | Counts |
|---|---|---|---|---|
| 11 | The store takes an exclusive file lock, so two Pods cannot overlap | No. The lock is application behavior. | A policy can flag `RollingUpdate` with a `ReadWriteOnce` volume | No |
| 18 | The clone container lacks `runAsNonRoot` in a `restricted` namespace | Yes, manifest and namespace label | Kyverno Pod Security policies identify it | No |
| 20 | The image reference cannot be pulled from the registry | Only by asking the registry | Kyverno can look up images in a registry | No |
| 33 | An operator derives an image tag that does not exist | No. The operator creates the workload. | None from the manifests | No |
| 36 | The `mongod` version refuses kernels from 6.19 | Partly. The profile can hold the kernel version, the image does not declare the limit. | None without the same knowledge | No |
| 41 | The image tag was never published | Only by asking the registry | Kyverno can look up images in a registry | No |
| 45 | Workers need a schema that a hook creates after they are ready | No. The dependency is application behavior. | None | No |
| 55 | The image tag was never published | Only by asking the registry | Kyverno can look up images in a registry | No |
| 56 | An init container requires a Pod on the same node, and the node labels never overlap | Yes, manifests and node labels. Requires a new check for one init container convention. | None joins manifests with node labels by default | Yes |
| 60 | The image tag was never published | Only by asking the registry. The image is set in a custom resource. | Kyverno needs a policy for that resource | No |

**Result:** 1 of 10. The threshold is 3.

- Missing or unusable image references cause 5 of the 10 failures: 20, 33, 41, 55 and 60. The [platform check](../spec/checks.md#platform-coverage) treats registry availability as unassessed, and an absent index yields `unknown`.
- If a registry lookup at collection time counted as release evidence and custom Kyverno registry policies did not count as an alternative, 20, 41 and 55 would also count. The result would be 4 of 10.
- The Kyverno [`imageRegistry` context](https://kyverno.io/docs/policy-types/cluster-policy/external-data-sources/) also reads the image user. A custom policy with registry access could therefore express the [MVP incident](../mvp.md#reference-incident).
- None of the 10 reports is a `kubelet.nonroot` or `oci.platform` failure.
- The sample favors small, recently active repositories, because the rules order issues by creation date.

## Upgrade check reassessment

The 2026-12-30 review kept the original ten reports, evidence requirements and comparison tools. The eight [upgrade checks](../mvp.md#upgrade-checks) add no qualifying case. The result remains 1 of 10 against the threshold of 3. The original point now has a check for the same-node init convention. The lock check requires an application contract outside the original evidence set.

| Reports | Remaining gap |
|---|---|
| [11](https://github.com/defilantech/infercost/issues/116) | The claim survives. `storage.writer-overlap` needs an explicit site declaration of the application lock to predict a conflict. |
| [18](https://github.com/vadimzharov/agenthive/issues/306) | Restricted admission policy already identifies the clone Job violation. |
| [20](https://github.com/openbkn-ai/openbkn-deploy/issues/105), [33](https://github.com/gke-labs/kube-agents/issues/6226), [41](https://github.com/kaito-project/kaito/issues/2534), [55](https://github.com/Azure/taugrid/issues/527), [60](https://github.com/langfuse/langfuse-k8s/issues/454) | Publication and generated tags require registry or controller evidence. A changed historical digest and an unavailable candidate tag have different meanings. |
| [36](https://github.com/NVIDIA/NVSentinel/issues/2410) | The image does not declare the kernel compatibility rule. |
| [45](https://github.com/Niecke/lumios/issues/623) | The workers require a database schema before a post-install hook runs. The implemented hook check models ConfigMap and Secret dependencies of pre-upgrade Jobs. |
| [56](https://github.com/krateo-blueprints/krateo-openstack-blueprint/issues/159) | An init container waits for another Pod on the same node. `placement.same-node` checks disjoint label sets given the literal dependency and complete node inventory. |

The [upgrade lab](../testing/lab.md#synthetic-upgrades) tests mechanics with synthetic controls. None of those cases enters this sample.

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
