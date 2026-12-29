# Image availability proposal

Status: proposal, not scheduled. The [MVP](../mvp.md) remains the implemented scope.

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
