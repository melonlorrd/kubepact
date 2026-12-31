# Operational use cases

KubePact helps review in-place upgrades that render successfully. The strongest evidence concerns deciding when to replace a Deployment, preserve a storage claim or change the order of a Service rollout.

The [stateful upgrade repeat](#stateful-upgrade-repeat) of the 100-pair survey found five pairs with concrete failures and four more with routing warnings. The [operator reports](#operator-reports) add examples of blocked migrations, stale configuration and a storage attachment risk. The [lab](#lab-observations) tests selected mechanisms on synthetic workloads. These sets overlap and cannot be added together.

The [ten-report gate](../background/incidents.md#usefulness-gate) measures coverage beyond a manifest diff, Kyverno and Conftest. Its score remains 1 of 10. This study does not compare custom policies or estimate production incident rates.

## Replay

From the repository root with Go, Helm, curl, jq and a SHA-256 utility, run either command. Recorded versions were Go 1.27.5 and Helm 4.3.3.

```sh
sh lab/use-cases.sh cases > cases.tsv
diff -u docs/testing/upgrade-cases-0.8.tsv cases.tsv
sh lab/use-cases.sh survey > survey.tsv
diff -u docs/testing/major-upgrades-0.9.tsv survey.tsv
```

- `cases` checks the named results and controls. The [27 rows](upgrade-cases-0.8.tsv) include the [original 23](../../lab/results/20261231T112334Z-cases/predictions.tsv) plus two StatefulSet changes and their controls. The Tempo rows show the querier. The script checks all six affected ports.
- `survey` records the first failed stage for each pair and continues. Inspect the status column even when the process exits successfully.
- The harness downloads public archives over HTTPS and verifies each digest before rendering. With `KUBEPACT_ARCHIVES` set, it reads `<chart>-<version>.tgz` from that directory instead. Missing files are fetch errors. The build needs available Go modules.
- Neither command contacts a cluster, runs a chart workload or collects image metadata. Helm renders stay in a private temporary directory. The checker runs offline.

## Major upgrades

Selection fixed on 2026-12-31 before rendering.

1. Use the public Helm indexes for Argo, Elastic, Grafana, HashiCorp, ingress-nginx, Jenkins and Prometheus Community. Include non-library charts with numeric `major.minor.patch` versions, HTTPS archives and SHA-256 digests.
2. For each chart, pair the last stable version of a major with the first stable version of the next consecutive major. Use version order. Exclude pairs already in `lab/trial.lock` or `lab/trial-33.lock`.
3. Take each chart's newest boundary first, then each chart's second newest boundary and so on. Break ties by repository then chart name in the order of their ASCII identifiers. Pin the first 100 pairs. Keep failed downloads, renders and checks. Do not substitute pairs.
4. Render defaults with release `app`, namespace `apps`, Kubernetes `1.37.0` and `--is-upgrade` on the candidate. Run `--upgrade` with the ARM64 example profile and no registry evidence.
5. Count pairs separately from individual findings. Distinguish failures, warnings, missing evidence and tool errors. Inspect the named objects for concrete failures. A render alone cannot establish a production incident.

Major boundaries favor breaking changes. Multiple versions of one chart can share a cause. The sample does not estimate the failure rate of ordinary upgrades.

### Survey results

The [lock](../../lab/major-upgrades.lock) contains 100 pairs across 70 charts. Two runs on 2026-12-31 produced identical [pair results](major-upgrades.tsv). Counts below are mutually exclusive. A pair with a failure and a warning appears once under failure.

| Pairs | Outcome |
|---:|---|
| 4 | Six failed assertions on four Deployment selectors and two storage mounts |
| 4 | Mixed-version Service gaps without failures |
| 72 | Other unknowns without a failure or mixed-version gap |
| 3 | CRD-only releases with no verdict |
| 2 | Empty Argo CD Apps renders rejected by the checker |
| 8 | Helm could not render defaults |
| 5 | Downloaded bytes differed from the index digest, including one archive used twice |
| 2 | Archive unavailable |

All 80 pairs with verdicts lacked image index evidence. None establishes a fully verified release. Six pairs had 13 Service gaps, including Jiralert and Metricbeat which also failed. The TSV counts verdicts per pair. A dash in a verdict column means no such findings or an incomplete pair as indicated by the status.

| Chart and versions | Evidence from the render | Operator decision |
|---|---|---|
| Argo Rollouts 1.0.4 → 2.0.0 | `app-argo-rollouts` adds `app.kubernetes.io/component=rollouts-controller` to its selector | Preserve the old selector or plan a replacement |
| Jiralert 0.2.0 → 1.0.0 | `app-jiralert` changes the selector's name label from the release name `app` to `jiralert` | Render with the installed name. With `jiralert` on both sides the same versions gave `SELECTOR_STABLE` |
| Metricbeat 6.8.22 → 7.3.0 | `app-metricbeat-metrics` adds chart and heritage labels. Its kube-state-metrics dependency switches from `app.kubernetes.io/name` to `app` | Include the dependency when planning the migration |
| Loki Simple Scalable 0.4.0 → 1.0.0 | Both StatefulSets drop `simple-scalable` from their names. Claim template `data` and mount `/var/loki` stay the same | Preserve identity or migrate state before switching. Review the change from one replica to three separately |

Grafana Sampling, LGTM Distributed, Elasticsearch and Consul account for the four additional pairs with mixed-version gaps. A missing numeric port declaration cannot prove that a process will refuse a connection. Inspect the two rollout orders and actual listeners.

### Stateful upgrade repeat

Evaluator 0.8.0 replayed the same 100 pinned pairs twice with identical [results](major-upgrades-0.8.tsv). All pair statuses were unchanged. The same 80 pairs produced verdicts. Five had concrete failures and four more had mixed-version routing warnings. Two pairs had new failures or warnings.

| Chart | Evidence | Decision |
|---|---|---|
| Elastic Logstash 6.8.22 → 7.5.0 | The StatefulSet `app-logstash` loses `spec.serviceName: app-logstash-headless`. The new check reports `STATEFULSET_IMMUTABLE`. | Preserve the governing Service. Restoring just that field in the candidate StatefulSet gives `STATEFULSET_STABLE`. Verify the Service also exists. |
| Elastic Elasticsearch 6.8.22 → 7.1.0 | The candidate renders a StatefulSet as `apps/v1beta1`. Its update and retention checks remain unknown. | Review the API version and render a supported manifest before relying on this comparison. |

The [stateful lab](lab.md#recorded-stateful-run) confirmed API rejection for removal of the governing Service and for an increased claim template request. The Logstash control patches the isolated rendered StatefulSet for comparison. It does not establish an application migration or verify the chart's other objects.

### Rollback repeat

Evaluator 0.9.0 replayed the same [100 pairs](major-upgrades-0.9.tsv). The stage, failure and unknown columns matched 0.8.0 for every pair. Additional checks on mutable configuration changed some pass counts. This survey supplies neither image history nor application format declarations. The [rollback recovery cases](lab.md#rollback-recovery) test risks absent from the survey.

## Operator reports

These five public reports were selected by symptom and availability of chart inputs. Three produced concrete failures, one a specific warning and one an unresolved result. They are outside the original sample. Each row refers to the affected object. Other checks can still be unknown.

The [operator archives](../../lab/operator-cases.lock) cover all five reports.

| Report | Replay and finding | Control and operator action |
|---|---|---|
| [OpenSearch Dashboards #655](https://github.com/opensearch-project/helm-charts/issues/655) | 2.27.0 → 2.27.1 changes `app` and `release` to Kubernetes name and instance labels on the same Deployment. `SELECTOR_IMMUTABLE` | Scaling 2.27.0 keeps the selector. Plan a compatible release or controlled replacement before attempting the upgrade. Scaling alone does not fix 2.27.1. |
| [Authup #17](https://github.com/authup/helm/issues/17) | Enabling provisioning and migration together on 0.2.2 makes a pre-upgrade Job require the new provisioning ConfigMap. `HOOK_TOO_LATE` | Provisioning in the baseline changes the same dependency to `HOOK_READY`. On 0.3.0 the Job remains and drops that mount. Stage provisioning or review the newer Job. |
| [Tractus-X #378](https://github.com/eclipse-tractusx/tractusx-identityhub/issues/378) | Changing the issuer service Vault timeout from 30 to 31 on v0.5.0-rc1 changes the ConfigMap alone. `CONFIG_STALE` | Adding a Pod annotation gives `CONFIG_REFRESHED`. Arrange Pod replacement for startup-only settings. |
| [Kubeshark #1953](https://github.com/kubeshark/kubeshark/issues/1953) | With local snapshots on a 100 GiB gp2 claim, 53.2.5 → 53.3.0 leaves the hub on a rolling update. `WRITER_UNRESOLVED` | Upgrading to 53.5.0 renders `Recreate` and gives `WRITER_SERIALIZED`. Review downtime. The original multi-node attachment error cannot be predicted from this single-pool profile. |
| [Bitnami Kafka #21787](https://github.com/bitnami/charts/issues/21787) | In chart 26.4.4, increasing `controller.persistence.size` from `8Gi` to `16Gi` changes the controller claim template. `STATEFULSET_IMMUTABLE` | The equivalent `8192Mi` gives `STATEFULSET_STABLE`. Review expansion of the individual claims separately. |

The Kafka replay uses example sizes, references external Secrets by name and selects the controller StatefulSet only. Authup was an upstream audit finding. The replay uses a synthetic provisioning file and versions chosen around the report. Kubeshark uses a reconstructed prior release and the published 53.3.0 archive. The report used a source checkout. No application-specific lock was asserted.

### Candidate-only comparison

In a separate spot check, `helm lint` with Helm 4.3.3, namespace `apps`, Kubernetes 1.37.0 and the same candidate values exited successfully for OpenSearch Dashboards, Authup, Tractus-X, Kubeshark, Argo Rollouts, Jiralert, Loki Simple Scalable and LGTM Distributed. Metricbeat 7.3.0 failed lint because its chart metadata omitted `apiVersion`. These nine candidates were selected after inspection. The comparison illustrates what a baseline adds to a chart review.

## Lab predictions

Record the following before starting the disposable ARM64 guest. Use preloaded BusyBox in place of the public applications. A mismatch or unrelated error stays in the record.

- The API rejects all five same-name Deployment selector changes. The objects are OpenSearch Dashboards, Argo Rollouts, Jiralert and the two Deployments in Metricbeat. A Pod template change preserving each old selector is accepted.
- The Loki 0.4.0 to 1.0.0 transition leaves both original claims unused. With `nameOverride=loki-simple-scalable` and the read and write replica counts held at one, both original markers remain visible. A name override alone leaves ordinal coverage unknown.
- The Tractus-X timeout change without Pod replacement raises a stale configuration warning. A replacement with a new template annotation should receive 31.

### Tempo rollout order

Before the routing run, the LGTM Distributed 2.1.0 to 3.0.0 comparison reported six `SERVICE_TRANSITION_GAP` warnings. For `app-tempo-querier`, expect both steady states to work. Expect the old numeric Service target 3100 to miss a new listener on 3200 and the new named target `http-metrics` to reach an old listener on 3100. Changing the old Service target to the shared name before moving the listener should keep requests working. Use the Service port of each step when probing. This does not test clients that still call the old Service port.

## Lab observations

The [lab protocol](lab.md#chart-cases) uses an egress-blocked single-node ARM64 guest with k3s v1.37.0+k3s1, containerd 2.3.4-k3s1 and preloaded BusyBox. The [observations](../../lab/results/20261231T112334Z-cases/observations) cover only the selected Kubernetes behavior. The public applications never ran in the guest.

| Experiment | Observation | Consequence |
|---|---|---|
| Five Deployment updates | Each changed selector returned an immutable-field error. All five controls with stable selectors rolled out. | Plan for API rejection even when the candidate renders. |
| Loki read and write StatefulSets | Both markers survived a Pod restart. After the name changes, ordinal zero mounted new claims and neither marker was visible. Both original PVCs remained bound. | The risk is losing access through the new mounts. No deletion was observed. |
| Loki control | With the original names and one replica each, replacement Pods read both markers. | Preserving the names alone left `STORAGE_ORDINALS_UNRESOLVED` in the offline check because the count rose to three. Verify scaling separately. |
| Tractus-X timeout | The same Pod read 30 after the ConfigMap changed to 31. A replacement read 31. | The warning corresponded to stale process configuration. |

### Tempo HTTP probes

Each observation required two consecutive matching samples and a ready EndpointSlice backend. The direct request to the Pod succeeded throughout. The old Service used port 3100 and the new Service used port 3200.

| Order | Intermediate state | HTTP through the Service |
|---|---|---|
| Pods first | EndpointSlice still targets 3100, listener now on 3200 | Unreachable despite a ready backend |
| Service first | Named target resolves the old listener on 3100 | Old response |
| Stage the named target | Service port remains 3100 while the target follows the listener from 3100 to 3200 | Old response, then new response |

All three orders returned the old response initially and the new response after completion. The staged control edits the six old Tempo Service targets to `http-metrics` in a temporary render. Both upgrade steps produced `SERVICE_COMPATIBLE` on all six ports. HTTP was tested only on the querier. Settled samples cannot establish zero downtime during reconciliation.

### Run limits

The first guest stopped during a restart control because the wait began before the replacement Pod existed. The repeat waited for creation, readiness and a different Pod UID. Both controls then completed. The routing test used a separate guest.

On 2026-12-31 the [packaged run](../../lab/results/20261231T112334Z-cases) repeated the experiments together in a fresh guest. All 31 observation lines matched the separate runs. They include controls, repeated measurements and intermediate states. Predictions preceded boot, the isolation checks passed, the guest was deleted and the input hashes remained unchanged.

Authup hook execution, Kubeshark multi-node volume attachment, production clients, application data migration, image compatibility and AMD64 runtime remain untested here. The original gates and advisory enforcement are unchanged.
