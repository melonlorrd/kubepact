# Image availability proposal

Status: not adopted. The [demand test](#result) did not pass. The later [image data](../mvp.md#image-data) collection supplies evidence for the existing checks and adds no availability check.

## Question

Can the target pull and start every image in a release, and did the candidate change that?

The [usefulness gate](incidents.md#evaluation) found missing or unusable image references in 5 of 10 reports. The MVP does not detect them.

## Demand test

The test precedes implementation. The rules are fixed before the search results are read.

- Reports: the next 10 qualifying issues from number 61 of the recorded search, under the same [search rules](incidents.md#search-rules). Repositories already selected are skipped.
- A report counts when all of the following hold:
  1. The rendered manifests, a registry lookup or the target profile contain the decisive fact before rollout.
  2. The scope below covers the failure.
  3. No manifest diff, Conftest policy or published Kyverno policy identifies it.
- Each counted report also records whether a script that renders the chart and looks up every container image would find it.
- The test passes when at least 3 reports count and at least 1 of them is missed by that script.
- If the test fails, the project stops with the MVP as its final state.

### Selected reports

The numbers give the position in the [screening record](gate-screening.md#demand-test).

| Number | Report | Created | Workload | Change | Symptom |
|---|---|---|---|---|---|
| 71 | [eshu-hq/eshu #9201](https://github.com/eshu-hq/eshu/issues/9201) | 2026-10-26 | Eshu API | Release with new database migrations | New Pods fail readiness, rollout exceeds its deadline |
| 75 | [charchess/vixens #4185](https://github.com/charchess/vixens/issues/4185) | 2026-10-23 | Hermes on iSCSI volumes | Storage server migration with a new address | Init container fails on a read-only filesystem |
| 79 | [telepresenceio/telepresence #4348](https://github.com/telepresenceio/telepresence/issues/4348) | 2026-10-21 | Telepresence migration Job | First Argo CD sync of chart `2.32` | `FailedCreate`, the sync never finishes |
| 80 | [oramasearch/orama-operator #677](https://github.com/oramasearch/orama-operator/issues/677) | 2026-10-20 | Orama operator | Upgrade to `v0.7.1` | `OOMKilled` 20 seconds after start |
| 85 | [gpustack/gpustack #6511](https://github.com/gpustack/gpustack/issues/6511) | 2026-10-20 | GPUStack worker | Upgrade from `v2.2.3` to `v2.3.0rc3` | Worker registration and inference are rejected |
| 88 | [rancher/rancher #58093](https://github.com/rancher/rancher/issues/58093) | 2026-10-19 | Rancher server | Upgrade from 2.15 to 2.16 | `CrashLoopBackOff`, rollout never completes |
| 93 | [NVIDIA/cluster-readiness-engine #504](https://github.com/NVIDIA/cluster-readiness-engine/issues/504) | 2026-10-16 | NVCRE manager | Install of `v0.7.0` on 2,678 nodes | `OOMKilled` within 15 seconds of every start |
| 95 | [argoproj/argo-cd #30215](https://github.com/argoproj/argo-cd/issues/30215) | 2026-10-15 | Argo CD repo-server | Upgrade from `v3.5.3` to `v3.5.4` | Every Kustomize build with Helm charts is killed |
| 97 | [Hazmi35/turnfleet #46](https://github.com/Hazmi35/turnfleet/issues/46) | 2026-10-14 | Turnfleet controller | Release `0.1.0` | `ImagePullBackOff` |
| 101 | [ongridio/ongrid #494](https://github.com/ongridio/ongrid/issues/494) | 2026-10-13 | Ongrid edge agent | Upgrade to `v0.18.0` on nodes with kernel 5.4 | `CrashLoopBackOff` on every node |

Correction: the first selection skipped 95 as a report without an established cause and included [104](https://github.com/giantswarm/kagent-upstream/issues/464). The last comment on 95 states the cause and was read only after a provisional evaluation. The rules therefore select 95 and end at 101. 104 would not count: a removed chart value caused it, which the proposed scope does not cover.

### Result

Evaluated on 2026-12-29 from the issue text and comments. No report was reproduced.

| Number | Decisive fact | Available before rollout | In proposed scope | Counts |
|---|---|---|---|---|
| 71 | The database lacks migrations that the new version needs | No. It is database state. | No | No |
| 75 | The storage server lost its iSCSI configuration and changed its address | No. It is storage server state. | No | No |
| 79 | A `pre-upgrade` hook Job uses a ServiceAccount that Argo CD creates in a later phase | Yes, rendered manifests | No | No |
| 80 | Memory use at startup exceeds the limit | No. It is runtime behavior. | No | No |
| 85 | The new version misreads tokens created by the old version | No. It is application behavior. | No | No |
| 88 | The webhook of the old version rejects a setting that the new version writes | No. It is application behavior. | No | No |
| 93 | Memory use grows with the number of Pods in the cluster | No. It is runtime behavior. | No | No |
| 95 | A runtime security policy kills programs started from `/tmp` | No. The new use of `/tmp` is application behavior. | No | No |
| 97 | The image tag was never published | Yes, registry lookup | Yes | Yes |
| 101 | The agent requires capabilities that kernels before 5.8 lack | Partly. The profile can hold the kernel version, the manifests do not declare the requirement. | No | No |

**Result:** 1 of 10 counts, and the lookup script would also find it. The test requires 3 reports, at least 1 of them missed by the script. It did not pass.

- 97 counts because no policy in the [Kyverno policy library](https://github.com/kyverno/policies) has the purpose of finding missing images. Some of its policies look up images for other reasons. Their behavior on a missing image was not tested.
- The first sample had 5 missing or unusable image references in 10 reports. This sample has 1.
- The sample is small, and one evaluator judged all reports.

## Proposed scope

| Part | Behavior |
|---|---|
| `kubepact collect` | New command. Looks up each image reference and writes a release directory with indexes, manifests, configs and lookup results. The only command with network access. |
| `kubepact check` | Unchanged and offline. Reads the recorded lookup results. |
| `oci.available` | New check on the lookup result |
| Images in custom resources | References found as an `image` string or as `repository` and `tag` fields are checked and reported without a workload |
| Images started by operators | Listed by the release owner in `release.json`. They are not discovered. |

| Lookup result | `oci.available` |
|---|---|
| Found | pass |
| Not found | fail |
| Access denied | unknown. Some registries give this answer for absent images, and the cluster can hold other credentials. |
| Network error or rate limit | Collection stops with an error |
| Not looked up | unknown |

- `oci.platform` and `kubelet.nonroot` keep their decision tables.
- Collection reads no cluster credentials. Registry credentials are out of scope for the first version, so private images yield unknown.
- A lookup result has a timestamp. A tag can be published, moved or deleted after collection.

## Expected coverage of the first sample

These reports motivated the proposal and do not count toward the demand test.

| Report | Expected result |
|---|---|
| 41, 55 | fail |
| 60 | fail, through custom resource fields |
| 20 | unknown, because the registry denied access |
| 33 | Detected only if the release owner lists the operator image |

A lookup script would also find 41 and 55. The proposal adds custom resources, platform and user checks, and the comparison with a baseline.

## Work after a passed test

1. Specification and fixtures, including expected results.
2. Lookup results in the release format and `oci.available`.
3. `kubepact collect` for public registries.
4. Custom resource and listed operator images.
5. Lab run with a missing image, a platform mismatch and a repaired release.
