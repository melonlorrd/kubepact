# Image trial repeat

The 2026-12-30 repeat used the two latest stable chart versions listed by the podinfo and metrics-server Helm repositories and three positive or regression controls. The [sample](../mvp.md#upgrade-checks) was fixed before rendering. This exercise is separate from the original 33 pairs and the ten-report usefulness gate.

Helm rendered release `app` in namespace `apps` for Kubernetes 1.37.0. The collector read both renders together for the ARM64 storage profile. The checker used default enforcement and the original snapshot checks. No workloads ran.

| Chart | Versions | Images collected | Exit | Failed | Unknown |
|---|---|---:|---:|---:|---:|
| podinfo | 7.0.0 → 7.1.0 | 2/2 | 0 | 0 | 0 |
| metrics-server | 3.13.1 → 3.14.0 | 2/2 | 0 | 0 | 0 |
| openldap-stack-ha | 3.0.2 → 4.3.3 | 5/6 | 0 | 0 | 4 |
| in-falcone | [590b7b1](https://github.com/gntik-ai/falcone-charts/tree/590b7b166ca04ca193c2e0111844144f43767ff8/charts/in-falcone) → [0.4.1](https://github.com/gntik-ai/falcone-charts/tree/7c2775f4d84589018c31fe63b937ce88dead5fc4/charts/in-falcone) | 24/24 | 1 | 7 | 6 |
| octopus-argocd-gateway-chart | 1.25.0 → 1.26.0 | 3/3 | 1 | 1 | 0 |

- The Octopus renders used placeholder Secret names, registration values and example.invalid addresses. Default values were used for the other charts.
- The registry denied anonymous access to `tiredofit/self-service-password:5.2.3`. OpenLDAP's three persistent paths, including `/var/lib/ldap`, returned `STORAGE_PATH_CHANGED`. The configuration folder also remains undecided.
- A separate Python reader checked the SHA-256 digests and followed the referenced manifests to their configs for all six user failures. Both [wait-for-documentdb](https://github.com/gntik-ai/falcone-charts/issues/12) and [helm-update](https://github.com/OctopusDeploy/Issues/issues/10045) had an empty image user. The other four users were apisix, node, nobody and node.
- The two remaining failures were missing ARM64 descriptors in the control plane and webhook credential images. Both supplied indexes had only amd64 and unknown architectures.

These observations establish consistency with the supplied artifacts. They do not confirm runtime behavior or whether the current versions of the two fresh pairs would fail in production.

## AMD64 repeat and upgrade mode

A second collection used the same renders with an AMD64 pool. The same 36 of 37 references were collected. All six image-user failures reproduced and were verified from the selected configs. The two missing platform failures were specific to ARM64.

Both sets of renders were checked again with `--upgrade`. In OpenLDAP the Deployment `app-ltb-passwd` changed its selector label `app.kubernetes.io/name` from `app` to `app-ltb`. The in-place selector check failed. Both steady-state Service checks matched and neither mixed combination matched. In in-falcone the credential Job at weight −43 could use the ConfigMap at weight −44. The API gateway had a changed ConfigMap and an unchanged template, producing a refresh warning.

The synthetic cases in `sh lab/examples.sh` also test independent snapshots. The same image tag with a different digest fails the rollback check, and the new PGDATA path lies outside the PVC. With no current evidence the digest comparison stays unknown. The script runs no cluster and contacts no registry.

## Broader trial results

On 2026-12-30 the [13-pair run](upgrade-results.tsv) and a clean replay produced identical counts and exit codes. Helm 4.3.3 and Go 1.27.5 ran on an ARM64 Mac. Each architecture supplied metadata for 66 of 67 image references counted per chart pair. Anonymous access to the same OpenLDAP dependency was denied in both collections.

| Pool | Mode | Results | Failed | Unknown |
|---|---|---:|---:|---:|
| ARM64 | Standard | 184 | 8 | 11 |
| ARM64 | Upgrade | 293 | 9 | 15 |
| AMD64 | Standard | 184 | 6 | 9 |
| AMD64 | Upgrade | 293 | 7 | 13 |

All 52 replay reports validated against `report.schema.json`. The checks covered 62 Service matrices per architecture, including the OpenLDAP gap. The eight additional pairs introduced no new failed predictions. Solr's ZooKeeper operator used a single-image manifest, so the platform stayed unknown.

During the initial collection the harness changed before it wrote its summary. The summary was reconstructed from the 52 complete reports and checked against the replay. A separate reader verified the collected blobs against their digests and reviewed image failures against the selected manifests and users. Neither the repeated checks nor the counts establish runtime accuracy.

## Reproduce the broader trial

The [trial lock](../../lab/trial.lock) adds eight pairs to the original five. Each added pair uses the two most recent stable chart entries from its repository at selection time. The sample includes controllers and operators, stateful applications and Jobs. It is a regression sample selected for coverage.

The harness requires Go, Helm, curl, jq, tar and sha256sum or shasum. Use a runner isolated from internal services. The preview downloads and verifies chart archives and shows the workload image references. Review those references before starting the registry collection.

```sh
sh lab/trial.sh preview
sh lab/trial.sh run trial-results
sh lab/trial.sh replay trial-results replay-results
```

- Each run requires a new output directory. `results.tsv` appears only after all checks and positive controls complete. A predicted failure is a report outcome. A tool error or a missed control stops the trial.
- The run saves local image metadata, collection errors, profiles and JSON reports for each pair and pool. Rendered manifests remain in a private temporary directory removed on exit.
- Replay uses the original run's metadata and verifies the lock and profiles. The chart archives are downloaded again unless `KUBEPACT_ARCHIVES` names a directory containing the verified files as `<name>-<version>.tgz`. For in-falcone the version is the full commit in the lock.
- With those archives and Go dependencies available locally, preview and replay need no network. Helm may generate different names or checksums between renders. Compare assertions and evidence, allowing for render changes and the run timestamp.
- Real registry contents can change between collections. The harness checks for the two published image-user failures and the OpenLDAP storage regression. It does not automatically classify other findings as correct.

## Repeat of the original 33 pairs

The [33-pair lock](../../lab/trial-33.lock) follows the [original selection](../mvp.md#trial-with-image-data). Use the AMD64 profile and compare the snapshot and upgrade reports separately.

```sh
sh lab/trial.sh --repeat-33 preview
sh lab/trial.sh --repeat-33 run sample-33
sh lab/trial.sh --repeat-33 replay sample-33 replay-33
```

The historical trial did not preserve all chart archives, overrides and registry snapshots. The repeat pins the new downloads. These choices affect comparability.

| Case | Repeat inputs |
|---|---|
| Budibase | Chart 3.0.343 with the CouchDB tag `v3.3.3-sqs` followed by the chart default `v3.3.3-sqs-v2.1.1` |
| Mortise | Operator-only `mortise-core` subchart from both source tags with image tags matching the releases |
| Longhorn | Chart 1.1.0 with the default replica count followed by a count of two |
| Rancher and PostHog | Helm targets Kubernetes 1.23 for chart compatibility. PostHog sets `cloud=private`. The evaluator still uses the 1.37 profile. |
| Rancher, Trident, Longhorn, Secrets Store CSI Driver and Rook | The profile omits the guarantee that admission preserves the security context. |
| TRS-Filer | Deployment charts from the v0.3.0 release and the specified candidate commit |

The first collection stopped on Redpanda's integer zero Service target. Kubernetes defaults this field to the Service port. Evaluator 0.5.1 applies the same rule to zero and the empty string. The repeat starts from the first pair after that fix.

### Recorded 33-pair repeat

The [2026-12-30 results](upgrade-33-results.tsv) cover all 33 AMD64 pairs with evaluator 0.5.1. The three image-trial conditions held for this repeat. Each pair produced both reports, both published non-root controls failed on the expected container, and review found no wrong failure. The original trial retains its historical result.

| Mode | Assertions | Failures | Unknowns | Replay unknowns |
|---|---:|---:|---:|---:|
| Snapshot | 512 | 9 | 67 | 67 |
| Upgrade | 1,545 | 10 | 249 | 248 |

- The collector supplied 211 of 234 image references counted per pair. Thirteen were missing, eight were rate limited and two denied access. This sample has different overrides and registry contents from the original 242-reference trial.
- Image data decided 22 snapshot non-root results, with 16 passes and six failures. Both `wait-for-documentdb` and `helm-update` had an empty user. The four other failures used the names `apisix`, `node`, `nobody` and `node` under non-root enforcement.
- TRS-Filer replaced the `mongodb` claim with `mongodb-trs-filer`. TimescaleDB renamed the StatefulSet from `app-timescaledb` to `app`, changing claim identity for both data and WAL. The same three paths failed in both modes.
- The additional upgrade failure was OpenLDAP's immutable Deployment selector. Its three storage paths remained unknown, including the previously misclassified `/var/lib/ldap` path. Both OpenLDAP and the TimescaleDB Patroni Service lost selector matches in the two mixed states.
- K10 accounted for 152 `CONFIG_UNRESOLVED` results. Many consumers referred to the same ConfigMap. The count measures affected references, not independent incidents.
- All 132 reports from collection and replay passed schema validation. The two failure lists were identical. The only count change was the in-falcone gateway refresh warning. [The chart](https://github.com/gntik-ai/falcone-charts/blob/7c2775f4d84589018c31fe63b937ce88dead5fc4/charts/in-falcone/templates/runtime-configmaps.yaml#L29) joins unordered map values. Four renders produced three orderings of the same seven header names. Five checks of fixed files and a fixed time returned byte-identical reports.

`sh lab/review-trial.sh sample-33 [replay-33]` verifies collection counts and reads the selected manifests and configs for image-user failures independently. It checks both digests and prints the non-image failures for manual review. A modified manifest stopped verification with exit 3.

### Placement and writer replay

On 2026-12-30 evaluators 0.6.0 and 0.6.1 each replayed all 33 AMD64 pairs with the same archived charts, profiles and saved image evidence. All 132 reports passed schema validation. The failure lists matched the recorded collection.

| Evaluator | Snapshot results | Snapshot failures | Snapshot unknowns | Upgrade results | Upgrade failures | Upgrade unknowns |
|---|---:|---:|---:|---:|---:|---:|
| 0.6.0 | 512 | 9 | 67 | 1,558 | 10 | 253 |
| 0.6.1 | 512 | 9 | 67 | 1,558 | 10 | 252 |

The in-falcone gateway ConfigMap changed from `CONFIG_STALE` to `CONFIG_REFRESHED` across renders, consistent with the previously observed variation in header ordering. The [readiness correction](lab.md#unprobed-writer-discrepancy) left all 13 writer verdicts unchanged.

- The [13 writer results](upgrade-33-writers.tsv) include nine `Recreate` passes and four unknowns. Discourse, in-falcone and two Harbor Deployments used surge while requiring one available replica. None of the profiles declared application locks. Only three of the four Deployments had a readiness probe on their writers. Check the lock behavior with the application owner before changing rollout strategy.
- No pair contained an applicable same-node declaration. The [synthetic lab](lab.md#synthetic-upgrades) covers that convention separately.
- K10 produced one terminal block for `apps/ConfigMap/k10-config`. Its 152 unresolved results covered 17 consumers and 20 distinct references. JSON retained all 152 and both formats exited 0 in default mode.

### Partial image collection

On 2026-12-30 the built `kubepact-images` collected three references from a [plain Pod manifest](../../testdata/collection/demo.yaml) for the ARM64 profile. It exited 2 with a [partial directory manifest](../../testdata/collection/partial.json). These observations describe that anonymous request and may change.

| Reference | Collection result | Affected container |
|---|---|---|
| `ghcr.io/dexidp/dex:v2.44.0` | Verified metadata, platform matched | `app/identity` |
| `docker.io/bitnami/cassandra:5.0.5-debian-12-r7` | Top-level manifest returned 404 | `app/database` |
| `tiredofit/self-service-password:5.2.3` | Manifest access denied | `init/setup` |

Evaluator 0.7.0 ran with networking denied. It produced [two unknowns](../../testdata/collection/report.json) with exit 0 by default and 2 with `--strict`. Only the gate changed. No Pod was created. Anonymous responses cannot establish whether the cluster can pull the image.

`sh lab/examples.sh` reconstructs the directory with the matching Dex fixture, compares the full JSON report byte for byte and checks the terminal diagnostics. A separate synthetic rate-limit case exercises strict enforcement. Local HTTPS tests cover authorization, redirects, failure stages and redaction.

The same evaluator replayed the 33 AMD64 pairs with their original image directories. All 66 reports passed schema validation. Counts and failures matched the 0.6.1 replay. Those directories predate the failure records, so the reports omitted `collectionFailures`. No reasons were inferred from the old logs.

### Supplemental Budibase case

The [Budibase report](https://github.com/Budibase/budibase/issues/17857) used a PVC. The default CouchDB render in the 33-pair repeat used `emptyDir`. A separate render of the same pair enabled `couchdb.persistentVolume.enabled=true` in both versions and reused the collected AMD64 metadata.

The mounted claim stayed at `/opt/couchdb/data`, so `storage.continuity` passed. The two verified image configs changed their declared volume from that path to `/data`. The new volume produced `DATA_PATH_UNCOVERED`. This warning identifies a location to inspect. The trial did not run CouchDB or demonstrate data loss.
