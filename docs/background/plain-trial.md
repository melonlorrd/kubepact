# Plain file trial

The [trial](../mvp.md#trial) ran on 2026-12-30 on 10 published charts. Its rules were fixed before any chart was rendered.

Outcome: passed. Every pair produced a report, and no reviewed result was a wrong pass or a wrong failure. No chart of the sample has a failure, so the trial shows the absence of false alarms and not the detection of problems.

## Sample

| Position | Chart | Versions | Claims | Exit code | Blocks |
|---|---|---|---|---|---|
| 195 | hashicorp/vault-secrets-operator | `1.6.2` to `2.0.0` | No | 0 | 4 |
| 196 | bitnami/cassandra | `11.4.2` to `12.3.11` | Yes | 0 | 0 |
| 197 | bitnami/discourse | `16.0.7` to `17.0.1` | Yes | 0 | 0 |
| 198 | enapter/keydb | `0.42.1` to `0.48.0` | Yes | 0 | 0 |
| 199 | rocketchat-server/rocketchat | `6.32.1` to `7.1.0` | Yes | 0 | 0 |
| 201 | linkerd2/linkerd-viz | `2.11.5` to `30.12.11` | No | 0 | 12 |
| 203 | cloudpirates-postgres/postgres | `0.19.5` to `0.24.2` | Yes | 0 | 0 |
| 205 | redpanda-data/redpanda | `25.3.14` to `26.3.2` | Yes | 0 | 3 |
| 206 | cert-manager/trust-manager | `0.22.1` to `0.26.0` | No | 0 | 2 |
| 207 | gatekeeper/gatekeeper | `3.22.2` to `3.24.0` | No | 0 | 0 |

- Skipped: positions 191–194 were read by the scan. Positions 200 and 202 exceed the limit of 2 charts from Bitnami. Position 204, crowdsec, does not render with default values.
- keydb, postgres, trust-manager and gatekeeper have no previous major version. They use the version at least 180 days older.
- Each file was produced with `helm template` for Kubernetes `1.37.0`, release name `app` and namespace `apps`. The profile is the [example](../spec/inputs.md#profile-for-an-existing-cluster) with `linux/amd64`.

## Review

The expected results of all containers and paths were derived with a separate script from the decision tables and stored before the checker ran. They contain 99 results.

| Comparison | Result |
|---|---|
| Results equal to the expectation | 97 of 99. The other 2 belong to one test Pod, see [open points](#open-points). |
| Failed results | None |
| Changed results | 29 in 3 charts, all confirmed in the manifests |
| Persistent paths | 9 in 6 charts, all kept |

The changed results are the removed container `kube-rbac-proxy` in vault-secrets-operator, `runAsNonRoot` newly set in redpanda, and the workloads of linkerd-viz.

## Missing image data

| Check | Results | Unknown for lack of image data |
|---|---|---|
| `kubelet.nonroot`, where a non-root user is required | 28 | 5, in vault-secrets-operator and trust-manager |
| `oci.platform` | 45 | 44. The other one belongs to a test Pod. |

For 8 of the 10 charts, the manifests alone decide `kubelet.nonroot`.

## Deviation

The first selection rendered every candidate with `--is-upgrade`. Charts that require the passwords of the installed release then fail, so cassandra, discourse and rocketchat were skipped. The rules ask only for default values. The selection was repeated before the checker ran, and these three candidates are rendered without the option.

## Open points

| Point | Detail |
|---|---|
| Helm hook `test-success` | Resolved by [task 25](../mvp.md#tasks). Helm treats it as `test`: `--skip-tests` omits the Pod. The checker evaluated such a Pod as a normal workload. 30 of 268 releases of the [scan](data-scan.md) contain the hook. None of them failed because of it. |
| Report without blocks | Resolved by [task 26](../mvp.md#tasks). It showed only counts, and did not state which checks ran or that persistent paths were kept. |
| Changed namespace | The old linkerd-viz chart sets the namespace `linkerd-viz`, the new one uses the release namespace. The report lists every container as removed and as new, and does not name the move. |
| Assumption without evidence | `tagsResolveToSuppliedDigests` is listed although a plain file supplies no digest. |

With evaluator `kubepact/0.3.1`, all 99 results equal the expectation.

## Not tested

- Files from `helm get manifest` and `helm get hooks` on a real cluster. A later test used stored releases on a [local stand-in](../guide.md#limits).
- Values other than the defaults
- Any prediction on a cluster
