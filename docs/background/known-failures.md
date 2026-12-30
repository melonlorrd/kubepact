# Known failures

On 2026-12-30 the checker ran on 13 chart upgrades with a public failure report. The question was how many of them it reports from [plain files](../mvp.md#plain-files).

Outcome: 1 of the first 10 is reported as a failure, and 1 of the 3 further cases. With image data, and with [repeated keys](#repeated-keys) resolved as Helm does, 3 of the first 10 are reported.

## Rules

Fixed before the first search:

- Source: GitHub issue search over all public repositories, first 50 results for each of 7 queries. The queries combine `helm upgrade` with lost data, new claims or empty databases, and with the two `runAsNonRoot` errors of the kubelet.
- A report qualifies when a user or maintainer describes that data was gone or unused, or that the kubelet refused a container for `runAsNonRoot`, after the upgrade of a public Helm chart. Both versions are known and can still be rendered.
- Whether the checker can detect the failure is not a criterion.
- Order: the queries interleaved by rank, duplicates removed. At most one report per chart. Charts used to build the checks are excluded.
- Stop: 10 qualifying reports.

The search returned 257 issues. 55 were opened. The others were screened by title and by a text search over all issue texts. The list of cases with their causes, the values and the profiles was stored before the checker ran.

## Results

`Unknown` means that the affected container is listed as undecided. `Missed` means a pass, or no result for the affected object. `Refused` means exit code 3.

| Report | Chart | Cause | Plain files |
|---|---|---|---|
| [falcone-charts #12](https://github.com/gntik-ai/falcone-charts/issues/12) | in-falcone, before `cf5f176` to `0.4.1` | `runAsUser` removed, image runs as root | Refused: [repeated key](#repeated-keys) |
| [budibase #17857](https://github.com/Budibase/budibase/issues/17857) | budibase `3.0.343`, new CouchDB image | Image keeps its data in another folder | Missed |
| [harbor #24465](https://github.com/goharbor/harbor/issues/24465) | harbor `1.14.2` to `1.19.2` | Start script ignores an older data folder on the same volume | Missed |
| [mortise #288](https://github.com/mortise-org/mortise/issues/288) | mortise `0.1.4` to `1.0.0` | Controller adds `runAsNonRoot` to workloads it creates | Missed |
| [Octopus #10045](https://github.com/OctopusDeploy/Issues/issues/10045) | octopus-argocd-gateway-chart `1.25.0` to `1.26.0` | `runAsNonRoot` added, image of the update job runs as root | Unknown |
| [fleet #1884](https://github.com/rancher/fleet/issues/1884) | rancher `2.7.5` to `2.7.6` | Pod security policy, Job of a chart that Rancher installs | Missed |
| [trident #817](https://github.com/NetApp/trident/issues/817) | trident-operator `22.10.0` to `23.01.1` | Pod security policy, Deployment created by the operator | Missed |
| [longhorn #2292](https://github.com/longhorn/longhorn/issues/2292) | longhorn `1.1.0`, changed values | Pod security policy, hook Job | Unknown |
| [trs-filer #197](https://github.com/elixir-cloud-aai/trs-filer/issues/197) | trs-filer `0.3.0` to `ad7fb87` | Claim renamed | **Failure reported** |
| [secrets-store-csi-driver #706](https://github.com/kubernetes-sigs/secrets-store-csi-driver/issues/706) | secrets-store-csi-driver `0.0.20` to `0.2.0` | Pod security policy, hook Job | Unknown |

Three further reports had already been read when the limit was reached. They are listed separately:

| Report | Chart | Cause | Plain files |
|---|---|---|---|
| [posthog #502](https://github.com/PostHog/charts-clickhouse/issues/502) | posthog `26.0.1` to `26.0.9` | Not known. The database object is identical in both versions. | Missed |
| [rook #6015](https://github.com/rook/rook/issues/6015) | rook-ceph `1.3.9` to `1.4.0` | Pod security policy, Job created by the operator | Refused: [repeated key](#repeated-keys) |
| [timescale #576](https://github.com/timescale/helm-charts/issues/576) | timescaledb-single `0.13.1` to `0.33.1` | Full name changed, new claims | **Failure reported** |

- The two reported failures come from issues that warn about the upgrade. Neither describes a live incident. The harbor issue is of the same kind.
- The unknown results of longhorn and secrets-store-csi-driver apply to every container of the release, because the profile does not claim that admission leaves `securityContext` unchanged. They do not point to the affected Job.

## Effect of image data

Two cases were repeated with release directories that contain the indexes, manifests and configs of the images.

| Chart | Affected container | With image data |
|---|---|---|
| in-falcone, repeated keys resolved | `init/wait-for-documentdb` | fail, `IMAGE_USER_ROOT` |
| octopus-argocd-gateway-chart | `app/helm-update` | fail, `IMAGE_USER_ROOT` |

The budibase case is still missed. Its image configs show the cause: the declared volume is `/opt/couchdb/data` in the old image and `/data` in the new one. The later [Budibase repeat with a PVC](../testing/upgrade-trial.md#supplemental-budibase-case) raised a data path warning.

## Observations

| Group | Cases | Consequence |
|---|---|---|
| Decided by image data | in-falcone, octopus | With [collected image data](image-trial.md), the checker reports both as failures. |
| Visible in image data, no check | budibase | A comparison of declared volumes with mounted folders could report it. |
| Workload created by a controller or operator | mortise, rancher, trident, rook | The workload is not in the rendered files. |
| Pod security policy | rancher, trident, longhorn, secrets-store-csi-driver, rook | Kubernetes `1.25` removed these policies. The checker supports kubelet `1.37`. |
| Not visible in any release artifact that the checker reads | harbor, posthog | Out of reach. |

### Repeated keys

Two rendered files repeat a key within one object. Helm uses the last value. The checker refused such a file and named only the line of an invalid document. [Task 28](../mvp.md#tasks) resolved this. None of the 268 releases of the [scan](data-scan.md) has a repeated key.

## Limits

- 13 cases do not support a detection rate.
- Values are the chart defaults plus required placeholders, not those of the reporters.
- The old side of in-falcone was changed from `0.4.0` to the parent of `cf5f176` before the checker ran, because the published `0.4.0` already contains the defect.
- The image data was collected on 2026-12-30. The tag `alpine/helm:3` can have pointed to another image at the time of the report.
- No upgrade ran on a cluster.
