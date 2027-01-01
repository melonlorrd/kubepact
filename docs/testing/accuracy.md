# Upgrade accuracy study

This study evaluates the default gate of evaluator 0.9.0 on plain release files with the ARM64 lab profile, without image snapshots or site declarations. Freeze the sample and fixtures before evaluating. Keep the evaluator unchanged. The [original usefulness gate](../background/incidents.md#usefulness-gate) measures a different property.

## Public selection

For each of `bitnami/charts`, `grafana/helm-charts` and `prometheus-community/helm-charts`, use GitHub issue search with `is:issue upgrade in:title created:2024-01-01..2025-12-31`, sorted by creation date descending. Retain the first ten per repository regardless of state, chart, symptom or likely coverage. Record all IDs and dispositions. Exclude duplicate incidents and reports already cited in this repository.

Include first-hand reports of a specific failed upgrade with a named affected component, an identifiable change and a failure symptom. Include application, operator and external failures. Exclude requests, general questions, fresh installs and ambiguous accounts. Reduce each included report to the relevant public or synthetic release fields. State which facts are unavailable. No access to users' clusters or private values is assumed. This is a time-bounded convenience sample. The author selecting reports also prepares fixtures.

## Runtime selection

Use three PostgreSQL pairs on fresh PVCs with synthetic data. Vary the server major versus a minor update on an initialized directory, the claim name versus reuse, and a column rename versus an additive migration followed by restoring the old reader. Require the baseline query, check the same query after the transition, and identify the specific failure independently. Verify PVC identity, server version and recovery. Other errors or missing observations invalidate a run. Seal inputs and predictions before boot.

## Scoring

- One default gate decision per transition. A block means exit 1. A non-block means exit 0. Any other exit or malformed report is a tool error, reported separately and never scored as an observation.
- For a reported or observed failure, count a block as a true positive and a non-block as a false negative. Also require a matching cause and subject for attribution. Show unrelated blocks separately. For a successful control, a block is a false positive and a non-block a true negative.
- Report false negatives over failed transitions and false positives over successful transitions. A missing denominator is unavailable. Show missing checks, unknowns and warnings separately. A non-block does not establish safety.
- Keep incident reports separate from runtime observations. Published reports supply positive examples only. Runtime controls are paired and deliberately chosen. Neither set estimates production prevalence or fleet-wide error rates.

## Frozen inputs

The [selection register](../../lab/accuracy/incidents.tsv) contains the 29 returned issues, including all nine Grafana results. Ten exclusions leave 19 reports. Three failed at render time, two lack a defensible release pair, and one changed the cluster alone. These six have no gate decision. The 13 [reductions](../../lab/accuracy/incidents.jq) use synthetic workload names, image references and simplified objects. Version labels can denote chart revisions. Private values, cluster state and runtime internals are unavailable.

| Reduction | Retained evidence and limitation |
|---|---|
| Keycloak | The [old selector](https://github.com/bitnami/charts/blob/keycloak/24.9.0/bitnami/keycloak/templates/statefulset.yaml) and [new selector](https://github.com/bitnami/charts/blob/keycloak/25.2.0/bitnami/keycloak/templates/statefulset.yaml) differ by `app.kubernetes.io/part-of`. The common labels are held fixed. |
| Thanos | Stable PVC class and request with an unrelated query edit. The live volume binding seen in the patch is absent from the releases. |
| Loki and Kafka | Model the reported ingester label collision and quorum property replacement. Scheduling, replica history and effective broker configuration are unavailable. |
| Endpoints and events | The new object and the operator identity are visible. Live ownership and effective RBAC are unavailable. |
| Tempo and webhook | Keep the logical ports stable. An application listener failure or a transient admission outage needs runtime evidence. |
| ClickHouse, Liquibase, login, sidecar and datasource | Workload revision proxies only. The datasource case uses the Grafana dependencies of [79.9.0](https://github.com/prometheus-community/helm-charts/blob/kube-prometheus-stack-79.9.0/charts/kube-prometheus-stack/Chart.yaml) and [79.10.0](https://github.com/prometheus-community/helm-charts/blob/kube-prometheus-stack-79.10.0/charts/kube-prometheus-stack/Chart.yaml). The cause cannot be reconstructed from these fields. |

The [PostgreSQL plan](../../lab/accuracy/postgres.tsv) starts each case from 17.6 with an externally managed claim. The claim pair stays on 17.6. The migration pair upgrades to 17.7 before returning to 17.6. The [image lock](../../lab/accuracy/postgres.lock) pins Linux ARM64 child manifests. All versions use the same explicit PGDATA. This isolates the [server upgrade requirement](https://www.postgresql.org/docs/18/upgrading.html) from changes to image defaults.

[Attribution targets](../../lab/accuracy/targets.tsv) require an exact assertion, subject, requirement and failure reason. A missing target indicates no matching cause in this input mode. A generic storage comparison cannot establish PostgreSQL compatibility. No format declarations are supplied. The sample is frozen before running the checker.
