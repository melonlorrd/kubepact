# Upgrade accuracy study

This study evaluates the default gate of evaluator 0.9.0 on plain release files with the ARM64 lab profile, without image snapshots or site declarations. Freeze the sample and fixtures before evaluating. Keep the evaluator unchanged. The [format](#format-evidence-follow-up) and [schema](#schema-evidence-follow-up) experiments are separate from this frozen study. The [original usefulness gate](../background/incidents.md#usefulness-gate) measures a different property.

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

## Public results

Run `sh lab/accuracy.sh incidents [new-output-directory]` from the repository root with Go and jq. Once the Go dependencies are available the replay needs no network. The source links are for review. The script builds the checker and scorer, generates the frozen pairs locally and records both exit status and JSON. The evaluation time is fixed at 2027-01-01 00:00 UTC.

| Public reductions | Count |
|---|---:|
| Default blocks matching the reported cause | 1/13 |
| Unrelated blocks | 0/13 |
| Non-blocked failure reports | 12/13 |
| Releases with unknown results | 13/13 |
| Tool errors | 0/13 |
| False positives | Unavailable, no healthy controls |

In the [recorded replay](../../lab/results/20270101T032435Z-incidents/results.tsv), the [Keycloak upgrade](https://github.com/bitnami/charts/issues/36238) produced [STATEFULSET_IMMUTABLE](../../lab/results/20270101T032435Z-incidents/predictions/keycloak.json) on the selector. This was the only attributed block. All 13 reports had `INDEX_MISSING`. Thanos, Kafka and ClickHouse also had `DATA_PATH_UNRESOLVED`. These warnings do not identify the reported failures.

The 12 misses measure what a default gate would let through on these reductions. Five are revision proxies. Removing those five leaves seven misses among eight reductions. No missed report is a demonstrated false pass by a specific supported check. For example, the [Thanos report](https://github.com/bitnami/charts/issues/36248) describes a change to a live binding. A stable rendered request and storage class cannot establish what Helm will patch on the bound object. The study does not estimate full-chart sensitivity.

Selection was committed in `476eb51`, the inputs in `a67cf9f` and the [public predictions](../../lab/results/20270101T032435Z-incidents/predictions.sha256) in `41c41b8`. The checker and its policies stayed at evaluator 0.9.0, OPA 1.23.3 and policy ID `builtin`. A second run reproduced all JSON reports and exit codes byte for byte.

## PostgreSQL results

The [diagnostic run](../../lab/results/20270101T032755Z-postgres/observations.tsv) used PostgreSQL 17.6, 17.7 and 18.1 on one ARM64 k3s node. Each case used a new namespace and fresh synthetic row. The gate saw the two Pod manifests and profile only. The observer controlled startup, SQL and recovery independently. See the [lab protocol](lab.md#postgresql-accuracy-run).

### Startup on remount

The first attempt stopped on an unexpected startup error and was excluded. The diagnostic run identified PostgreSQL rejecting the directory mode after remount. The Pod used `fsGroup: 70` with local-path storage. Kubernetes can [change volume permissions on mount](https://kubernetes.io/docs/tasks/configure-pod-container/security-context/#configure-volume-permission-and-ownership-change-policy-for-pods), and [PostgreSQL checks the resulting mode](https://github.com/postgres/postgres/blob/REL_18_1/src/backend/utils/init/miscinit.c). The same-version restart also failed this way.

The [fresh repeat](../../lab/results/20270101T033100Z-postgres/observations.tsv) recorded five permission rejections at candidate startup and six on return to the original Pod. Only the new, empty claim avoided the initial candidate rejection. Without intervention none of the three planned controls could establish a successful upgrade. The default gate did not identify this permission issue.

The observer restored mode `0700` after a verified rejection of `2770` to measure the planned transitions. This intervention limits the interpretation of successful controls. The experiment bypassed the container entrypoint, which may handle permissions in a normal deployment. It did not vary `fsGroup` independently or establish behavior on other volume drivers.

### Transition results after permission repair

| Transition from 17.6 | Default gate | Independent observation | Classification |
|---|---|---|---|
| Open existing directory with 18.1 | Continue | Server rejected incompatible files. The old server recovered the row. | False negative |
| Open existing directory with 17.7 | Continue | Original query returned the row. | True negative |
| Switch to a new claim on 17.6 | Block | Different PVC UID, initialized database lacked the table. Reattaching the original claim recovered the row. | True positive |
| Restart on the original claim | Continue | Same PVC UID and row. | True negative |
| Rename a column on 17.7 and return to 17.6 | Continue | New column readable. Old query failed until the rename was reversed. | False negative |
| Add a column on 17.7 and return to 17.6 | Continue | Both schema change and old query succeeded. | True negative |

The [scored transitions](../../lab/results/20270101T033100Z-postgres/results.tsv) had **2/3 false negatives** and **0/3 false positives** after permission repair. There was one attributed block (`STORAGE_UNUSED`), no unrelated blocks and no tool errors. Every prediction included both `INDEX_MISSING` and `DATA_PATH_UNRESOLVED`. Strict mode would also block the controls for unresolved evidence. Neither warning tests SQL or server compatibility.

### Reproduction

Both completed runs on 2027-01-01 UTC used [Debian 13, k3s v1.37.0+k3s1 and containerd 2.3.4-k3s1](../../lab/results/20270101T033100Z-postgres/node.json). The upgraded server images ran natively on ARM64. The repeat used harness revision `3bf09e9`. Predictions and exit codes matched the diagnostic run byte for byte. The transition scores matched and the repeat also retained the two permission columns. The harness verified guest deletion and the [sealed inputs](../../lab/results/20270101T033100Z-postgres/predictions.sha256) before scoring. The repeat does not add independent cases to the denominator.

- `sh lab/accuracy_test.sh` replays the public reductions and rescores the recorded PostgreSQL observations offline. It checks invalid observations, missing predictions, existing output directory protection and guest identity.
- `sh lab/accuracy.sh postgres` starts a new [isolated run](lab.md#postgresql-accuracy-run). This mode uses plain manifests without format evidence.
- `go run ./lab/accuracy postgres lab/results/20270101T033100Z-postgres` prints the six classifications from the saved evidence. The earlier diagnostic format requires the scorer at `1a81305`.

### Operator decisions

- Treat a changed claim as a data migration until the workload owner establishes otherwise. The experiment recovered the original row by reattaching the original PVC. It did not demonstrate data deletion.
- Require an upgrade path for an existing database directory and exercise the prior application's queries after a migration. Successful Pod replacement and an unchanged mount establish neither property.
- Use [forward data compatibility](../spec/checks.md#forward-data-compatibility) in evaluator 0.10.0 when the application owner can provide format declarations. Test the [reverse direction](../spec/checks.md#persistent-data-formats) separately.
- Treat remount permissions as a separate research question. Compare normal image startup, direct server startup and storage drivers before proposing a policy. The local observation alone cannot justify a blanket rule on `fsGroup`.

## Format evidence follow-up

This follow-up reuses all six known PostgreSQL scenarios. It tests a new assertion on an existing failure. It supplies no new independent incidents.

The [trusted profile](../../testdata/upgrade/postgres/profile.json) assigns physical format `pg17` to the exact 17.6 and 17.7 indexes and `pg18` to 18.1, following the [PostgreSQL upgrade documentation](https://www.postgresql.org/docs/18/upgrading.html). These declarations describe direct access to an initialized server directory without conversion. They make no claim about application schemas. The checker has no built-in mapping from image names or versions.

The lab changes only the subject namespace for each case. It checks the [baseline](../../testdata/upgrade/postgres/baseline/images.json) and [current](../../testdata/upgrade/postgres/current/images.json) index selections against the ARM64 [manifest lock](../../lab/accuracy/postgres.lock). The snapshots were prepared for the experiment. They do not reconstruct a production tag history. They omit image configs, so `DATA_PATH_UNRESOLVED` and `ROLLBACK_UNRESOLVED` remain separate warnings.

### Comparison with the earlier evaluator

The built binaries from `af9cb9a` and `536160d` evaluated the same six transitions in each input mode. Without declarations or snapshots their JSON reports differed only in the evaluator ID.

| Evidence | Evaluator | Default gate blocks | Major upgrade finding |
|---|---|---|---|
| Plain files | 0.9.0 and 0.10.0 | Claim switch | None |
| Indexes and declarations | 0.9.0 | Claim switch and major upgrade | Conditional rollback incompatibility |
| Indexes and declarations | 0.10.0 | Claim switch and major upgrade | Immediate reader incompatibility and conditional rollback incompatibility |

The extra gate block relative to the original study depends on providing evidence. The new check identifies which reader fails first. The 18.1 server cannot start on the old directory, so this experiment cannot confirm what the old reader would do after a successful conversion. A separate [built example](../../lab/examples.sh) named `new-reader` isolates a forward failure with a passing reverse check.

### Observed results with declarations

The [fresh run](../../lab/results/20270101T035216Z-formats/results.tsv) on 2027-01-01 UTC used evaluator 0.10.0 and the [same ARM64 stack](../../lab/results/20270101T035216Z-formats/node.json). The [observations](../../lab/results/20270101T035216Z-formats/observations.tsv) matched the earlier run, including five candidate and six rollback mode rejections. The [permission repair](#startup-on-remount) remains a condition of the comparison. The harness verified deletion and the [sealed inputs](../../lab/results/20270101T035216Z-formats/predictions.sha256).

| Forward decision | Count | Observation |
|---|---:|---|
| Incompatible | 1 | PostgreSQL 18.1 rejected the 17.6 data files. |
| Readable | 4 | The minor upgrade, restart and both migration cases read the original row before any SQL change. |
| Unresolved | 1 | The replacement PVC had no existing directory. Storage continuity blocked the switch. |

The default gate blocked two of three failed transitions and permitted all three controls. There was **one missed failure in three** and **zero incorrect blocks in three** after permission repair. The missed column rename illustrates the limit of physical formats. PostgreSQL could read the directory, but the old application query failed after rollback. The small, previously observed sample provides no independent estimate of production accuracy.

`sh lab/accuracy_test.sh` rebuilds the CLI and replays the saved format predictions offline. `sh lab/accuracy.sh formats` repeats the [database experiment](lab.md#format-evidence-run) in a fresh guest.

## Schema evidence follow-up

Evaluator 0.11.0 adds [schema reader checks](../spec/checks.md#schema-readers) to the same known cases. The [reviewed migration declarations](../../testdata/upgrade/postgres/schema/profile.json) specify which features exist after each migration. Both candidates require `records.body`. Both previous readers require `records.payload`. These are declarations about the migration's intended result. The checker does not inspect SQL or verify the database contents.

The same annotated rename pair passed both physical format checks and exited 0 when run without schema evidence. Adding schema evidence produced a single failure for the previous reader. This comparison isolates the contribution of the declarations. The experiment reuses known cases and cannot estimate how often real migration plans will be complete and accurate.

### Observed results with schema evidence

The [ARM64 run](../../lab/results/20270101T042918Z-schema/node.json) on 2027-01-01 UTC used harness revision `f517b20`. The [observations](../../lab/results/20270101T042918Z-schema/observations.tsv) matched the format experiment, including five candidate and six rollback startups that required [permission repair](#startup-on-remount). The harness verified the [sealed inputs and predictions](../../lab/results/20270101T042918Z-schema/predictions.sha256) and guest deletion.

Only two of the six transitions had schema declarations. All four reader predictions matched the queries.

| Migration | Candidate on 17.7 | Restored reader on 17.6 |
|---|---|---|
| Rename `payload` to `body` | Pass. The new query returned the original row. | `ROLLBACK_SCHEMA_MISSING`. The old query failed with SQLSTATE 42703 until the rename was reversed. |
| Add `body` and keep `payload` | Pass. The new column was readable and had no non-null values. | Pass. The old query returned the original row without reversing the migration. |

After permission repair the [default gate](../../lab/results/20270101T042918Z-schema/results.tsv) blocked **3 of 3 known failures** and **0 of 3 working controls**, with no tool errors. Physical formats identified the major upgrade, storage continuity identified the claim change and schema evidence identified the rollback query failure. The gate missed the separate remount issue.

`sh lab/accuracy_test.sh` replays the saved predictions offline. `sh lab/accuracy.sh schema` repeats the [database experiment](lab.md#schema-evidence-run) in a fresh guest.

## PostgreSQL remount experiment

The [nine replacements](lab.md#postgresql-remount-experiment) isolate the earlier startup failures. Evaluator 0.11.0 checked plain manifests before the [ARM64 guest](../../lab/results/20270101T100527Z-remount/node.json) started. The [default gate](../../lab/results/20270101T100527Z-remount/results.tsv) allowed all nine. It missed three mode rejections and allowed six working controls. Harness revision `f6aa68f` verified the [preboot hashes](../../lab/results/20270101T100527Z-remount/predictions.sha256) and deletion.

### Observed modes

The [measurements](../../lab/results/20270101T100527Z-remount/observations.tsv) include a read-only probe before the server ran. The baseline process and candidate both ran as UID 70. The data directory was a child of the volume root. None of the cases needed an observer repair.

| Backing volume | Candidate policy and group | Data mode before startup | Startup and result |
|---|---|---|---|
| Dynamic local-path and static `local` | Default or `Always`, 70 | `2700` → `2770` | Both direct launches failed. Both image entrypoints restored `0700` and returned the row. |
| Static `local` | No group | `2700` unchanged | Direct launch returned the row. |
| Static `local` | `OnRootMismatch`, 70 | `2700` unchanged | The volume root had GID 70 and mode `2770`. Direct launch returned the row. |
| Static `local` | `OnRootMismatch`, 71 | `2700` → `2770` | The root group differed. Direct launch failed. |
| Static `hostPath` PV | `Always`, 70 | `0700` unchanged | Both startup paths returned the row. |

K3s provisioned a `local` PV in the two dynamic cases. The two static volume plugins provide distinct controls. The original row was readable through the old image entrypoint on the same PVC in all nine cases.

The [kubelet's Linux implementation](https://github.com/kubernetes/kubernetes/blob/master/pkg/volume/volume_linux.go) adds group write permission during recursive changes to writable directories. [PostgreSQL 17](https://github.com/postgres/postgres/blob/REL_17_STABLE/src/backend/utils/init/miscinit.c) rejects a group-writable data directory. The [image entrypoint](https://github.com/docker-library/postgres/blob/master/docker-entrypoint.sh) attempts to restore its mode. A successful repair here does not establish that another image or UID can do so.

[Kubernetes documents](https://kubernetes.io/docs/tasks/configure-pod-container/security-context/#configure-volume-permission-and-ownership-change-policy-for-pods) that support varies by volume type and a CSI driver may handle the mount group itself. This experiment tested two in-tree plugins on one ARM64 node. It did not exercise CSI, concurrent mounts, network filesystems, AMD64 or a production controller.

### Repeat with permission declarations

The [second ARM64 guest](../../lab/results/20270101T101428Z-permissions/node.json) ran the same cases on 2027-01-01 UTC using harness revision `c05b3e5`. Evaluator 0.12.0 received the two image snapshots and [reviewed storage and startup declarations](lab.md#remount-predictions-with-declarations). The harness sealed the [predictions and inputs](../../lab/results/20270101T101428Z-permissions/predictions.sha256) before boot, confirmed deletion and verified the hashes. The [measurements](../../lab/results/20270101T101428Z-permissions/observations.tsv) were identical to the first run.

| Predicted reason | Cases | Observed outcome |
|---|---:|---|
| `VOLUME_MODE_CONFLICT` | 3 | PostgreSQL stopped with the data directory permission error after remount at `2770`. |
| `VOLUME_MODE_RESTORED` | 2 | The image entrypoint changed `2770` to `0700` before the successful query. |
| `VOLUME_MODE_PRESERVED` | 4 | The mode stayed at `2700` or `0700` through the successful query. |

The [scored results](../../lab/results/20270101T101428Z-permissions/results.tsv) matched all nine specific predictions. The default gate blocked **3 of 3 failed starts** and **0 of 6 working controls**, with no tool errors. All nine recoveries succeeded. Separate data path and image rollback warnings remained because these snapshots omit image configs.

The offline replay removed only `postgresPermissions` from the profile and retained both image snapshots. All nine then exited 0 with identical results for every other assertion. The check depends on evidence supplied by the operator. Reusing these nine cases verifies the implementation on known transitions. It gives no independent estimate of production accuracy.
