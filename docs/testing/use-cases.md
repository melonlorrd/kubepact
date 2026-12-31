# Operational use cases

This study evaluates decisions an operator can make from two rendered releases. The [ten-report gate](../background/incidents.md#usefulness-gate) measures a separate question about coverage beyond other tools. Its sample and score remain fixed.

## Major upgrades

Selection fixed on 2026-12-31 before rendering.

1. Use the public Helm indexes for Argo, Elastic, Grafana, HashiCorp, ingress-nginx, Jenkins and Prometheus Community. Include non-library charts with numeric `major.minor.patch` versions, HTTPS archives and SHA-256 digests.
2. For each chart, pair the last stable version of a major with the first stable version of the next consecutive major. Use version order. Exclude pairs already in `lab/trial.lock` or `lab/trial-33.lock`.
3. Take each chart's newest boundary first, then each chart's second newest boundary and so on. Break ties by repository then chart name in the order of their ASCII identifiers. Pin the first 100 pairs. Keep failed downloads, renders and checks. Do not substitute pairs.
4. Render defaults with release `app`, namespace `apps`, Kubernetes `1.37.0` and `--is-upgrade` on the candidate. Run `--upgrade` with the ARM64 example profile and no registry evidence.
5. Count pairs separately from individual findings. Distinguish failures, warnings, missing evidence and tool errors. Inspect the named objects for concrete failures. A render alone cannot establish a production incident.

Major boundaries favor breaking changes. Multiple versions of one chart can share a cause. The sample does not estimate the failure rate of ordinary upgrades.

## Operator reports

Select reports by symptom and availability of public inputs. Compare the affected transition with a control using the same baseline where possible. Record any reconstructed values or approximations. Count only the relevant assertion on the affected object. An unrelated failure or a missing image index gives no evidence for the reported symptom.

The [operator archives](../../lab/operator-cases.lock) cover four reports.

| Report | Transition | Control |
|---|---|---|
| [OpenSearch Dashboards #655](https://github.com/opensearch-project/helm-charts/issues/655) | Upgrade 2.27.0 to 2.27.1 | Change replicas on 2.27.0 |
| [Authup #17](https://github.com/authup/helm/issues/17) | Enable provisioning and migration together on 0.2.2 | Enable both on 0.3.0 from the same baseline |
| [Tractus-X #378](https://github.com/eclipse-tractusx/tractusx-identityhub/issues/378) | Change the issuer service Vault timeout from 30 to 31 on v0.5.0-rc1 | Also change a Pod annotation |
| [Kubeshark #1953](https://github.com/kubeshark/kubeshark/issues/1953) | Enable local snapshot storage on both sides of 53.2.5 to 53.3.0 | Upgrade the same baseline to 53.5.0 |

## Lab predictions

Record the following before starting the disposable ARM64 guest. Use preloaded BusyBox in place of the public applications. A mismatch or unrelated error stays in the record.

- The API rejects all five same-name Deployment selector changes. The objects are OpenSearch Dashboards, Argo Rollouts, Jiralert and the two Deployments in Metricbeat. A Pod template change preserving each old selector is accepted.
- The Loki 0.4.0 to 1.0.0 transition leaves both original claims unused. With `nameOverride=loki-simple-scalable` and the read and write replica counts held at one, both original markers remain visible. A name override alone leaves ordinal coverage unknown.
- The Tractus-X timeout change without Pod replacement raises a stale configuration warning. A replacement with a new template annotation should receive 31.

### Tempo rollout order

Before the routing run, the LGTM Distributed 2.1.0 to 3.0.0 comparison reported six `SERVICE_TRANSITION_GAP` warnings. For `app-tempo-querier`, expect both steady states to work. Expect the old numeric Service target 3100 to miss a new listener on 3200 and the new named target `http-metrics` to reach an old listener on 3100. Changing the old Service target to the shared name before moving the listener should keep requests working. Use the Service port of each step when probing. This does not test clients that still call the old Service port.
