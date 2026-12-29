# MVP

The MVP predicts one published upgrade failure from release artifacts, before rollout. This page defines its scope, contracts, tasks and acceptance criteria. The checker is implemented. The lab harness is not.

## Reference incident

[Prometheus Operator #8953](https://github.com/prometheus-operator/prometheus-operator/issues/8953): the `v0.95.1` image index labels all five images `linux/amd64`. ARM64 nodes cannot pull the operator image. The rollout stalls with `ImagePullBackOff`.

| `kube-prometheus-stack` | Operator image | Platforms in the index |
|---|---|---|
| `92.22.0` | `v0.94.2` | amd64, arm/v7, arm64, ppc64le, s390x |
| `93.0.0` | `v0.95.1` | amd64 only, five entries |
| `93.0.0` with overrides | `v0.95.2` | amd64, arm64, arm/v7, ppc64le, s390x |

Registry contents and chart renders were inspected on 2026-12-29. All other container images in the default render list `linux/arm64` and do not change between the two chart versions.

| Operator index | Digest |
|---|---|
| `v0.94.2` | `sha256:c7edf0379b7271ef1705dce258d2bb73820e299cc95559369e9f6fc3321639ec` |
| `v0.95.1` | `sha256:9c2490af910d58ec2abd77642d340e30bd5e2de5c80fd19ab4b49e28dc7bbb83` |
| `v0.95.2` | `sha256:7986c2afa118c9dea07d01c5e1a29555824582e92f6ee8607591d1a7178acf29` |

## Acceptance cases

The baseline is chart `92.22.0` in every case. Verdicts refer to the operator container. Exit codes are ordered as default and strict.

| Case | Candidate | Pool | Baseline → candidate | Reason code | Exit codes |
|---|---|---|---|---|---|
| `broken` | `93.0.0` | `linux/arm64` | pass → fail | `PLATFORM_MISSING` | 1 / 1 |
| `other-cluster` | `93.0.0` | `linux/amd64` | pass → pass | `PLATFORM_MATCH` | 0 / 2 |
| `repaired` | `93.0.0`, operator and config reloader set to `v0.95.2` | `linux/arm64` | pass → pass | `PLATFORM_MATCH` | 0 / 2 |
| `withheld` | `93.0.0`, operator index omitted | `linux/arm64` | pass → unknown | `INDEX_MISSING` | 0 / 2 |

Strict mode returns 2 for passing cases because the chart contains [unassessed images](#unassessed-images).

The overrides for `repaired` are `prometheusOperator.image.tag` and `prometheusOperator.prometheusConfigReloader.image.tag`.

## Scope

| Included | Excluded |
|---|---|
| `oci.platform` check | All other checks |
| Baseline and candidate comparison | Stored reports as baselines |
| Pod, Deployment, StatefulSet, DaemonSet, Job and CronJob | Custom resource interpretation |
| Regular and init containers | Injected and ephemeral containers |
| One required Linux pool, amd64 or arm64 | Multiple pools and scheduling |
| Image index JSON | Image configs, layers and registry access |
| Terminal and JSON reports | Exceptions, contracts and external packs |
| One embedded Rego v2 rule | Additional policy engines |

## Command

```sh
kubepact check <candidate-dir> --baseline <baseline-dir> --profile <file> \
  [--format terminal|json] [--as-of <UTC time>] [--strict]
```

- `--profile` is required. `--baseline` is optional. Without it, the report contains no changes.
- An unsupported option or value exits 3. An empty `--baseline` value is unsupported, so an unset CI variable cannot silently disable the comparison.
- `--as-of` takes an RFC 3339 time ending in `Z`. The default is the start time in whole seconds.
- Exit 3 leaves stdout empty in both formats and prints one error on stderr. A failed run may not know the release or profile identity that a report requires.
- A release directory contains `release.json`, `rendered.yaml` and the index files. [Inputs](spec/inputs.md#release-manifest) defines the format.
- Artifact collection happens before the check, in a separate script with network access.

## Decision table

Rows are evaluated in order for each container. The first match applies.

| # | Condition | Result | Reason code |
|---|---|---|---|
| 1 | Object has the Helm hook `test` as its only hook | inapplicable | `HELM_TEST_HOOK` |
| 2 | Profile does not list `image` in `admissionUnchanged` | unknown | `ADMISSION_UNRESOLVED` |
| 3 | Pod template restricts OS or architecture to values that exclude the pool | unknown | `PLACEMENT_UNSUPPORTED` |
| 4 | No index supplied for the image reference | unknown | `INDEX_MISSING` |
| 5 | Supplied file is a single-image manifest | unknown | `INDEX_UNSUPPORTED` |
| 6 | An entry matches the pool OS and architecture | pass | `PLATFORM_MATCH` |
| 7 | An entry has no platform, or an arm64 or amd64 pool has only a 32-bit entry of the same family | unknown | `PLATFORM_AMBIGUOUS` |
| 8 | No entry matches | fail | `PLATFORM_MISSING` |

- Attestation entries (`unknown/unknown`) are ignored.
- `arm64` and `arm64/v8` are equivalent, as are `amd64` and `amd64/v1`. Any other variant of the pool architecture is ambiguous.
- Row 3 applies when `spec.os`, the node selector or every required node affinity term excludes the pool. An unrecognized affinity operator counts as an exclusion.
- Index lookup requires the exact image reference from the manifest.
- Matching uses the platform in the index descriptor. The image config is not consulted. In this incident the configs name the correct architectures and the pull still fails.
- Go resolves rows 1–5 and 7. Rego decides rows 6 and 8.

The [containerd manifest selection code](https://github.com/containerd/containerd/blob/v2.1.0/core/images/image.go) matches on the descriptor platform when one is present.

## Unassessed images

The operator starts further Pods with images that no Pod template in the chart contains. The checker reports these references without a verdict:

| Location | Example in this chart |
|---|---|
| Custom resource or unsupported built-in kind with an `image` string at any depth in its spec | `Prometheus`, `Alertmanager` |
| Container argument whose value is an image reference | `--prometheus-config-reloader=quay.io/prometheus-operator/prometheus-config-reloader:v0.95.1` |

The config reloader `v0.95.1` index has the same defect as the operator index. The MVP lists the reference as unassessed and does not predict its failure.

An argument value is the whole argument or the part after its last `=`. It is an image reference if it has a registry host, repository and tag or digest. A registry host contains a dot or port, or is `localhost`. The report contains only the matched reference, never the full argument.

Each entry has a `subject`, a `location` and a `reference`:

| Source | `subject` | `location` |
|---|---|---|
| Container argument | Container subject, such as `monitoring/Deployment/gateway/app/api` | `args` |
| Custom resource or unsupported kind | `namespace/Kind.group/name`, such as `monitoring/Prometheus.monitoring.coreos.com/kps-kube-prometheus-stack-prometheus` | Field path, such as `spec.image` |

- The namespace is `_` when the manifest omits it. The render does not show whether the resource is cluster-scoped.
- The group of a core kind is `core`, such as `prod/ReplicationController.core/web`.
- Arguments of workloads excluded by row 1 are not reported.
- An image split across fields, such as `repository` and `tag`, is not reported. Each custom resource combines such fields in its own way.
- The three-part form is valid only in `unassessed`, never in a result key.

## Report

### Terminal

```text
FAIL   oci.platform   monitoring/Deployment/kps-kube-prometheus-stack-operator/app/kube-prometheus-stack
       pass → fail    pool=general   PLATFORM_MISSING

       Required       linux/arm64
       Baseline       quay.io/prometheus-operator/prometheus-operator:v0.94.2
                      linux/amd64, linux/arm/v7, linux/arm64, linux/ppc64le, linux/s390x
       Candidate      quay.io/prometheus-operator/prometheus-operator:v0.95.1
                      linux/amd64
```

- One block appears for each failed, unknown or changed container. Unchanged passes and exclusions appear only in the counts.
- The label is `FAIL`, `WARN` for unknown, `PASS`, `SKIP` for inapplicable or `GONE` for a container absent from the candidate.
- Without a baseline, the second line shows only the current outcome and the `Baseline` entry is omitted.
- After the blocks, the report lists the unassessed images, the assumptions, the compared releases with the profile, the counts and the exit code.
- Control characters from the inputs are replaced, so a release cannot alter the terminal.

### JSON

The example shows one container of the `broken` case. Angle brackets mark values computed by the run.

```json
{
  "apiVersion": "kubepact.dev/v1alpha1",
  "run": {
    "evaluatorID": "<evaluator>",
    "releaseID": "93.0.0",
    "baselineID": "92.22.0",
    "profileID": "lab-arm64",
    "profileRevision": "1",
    "asOf": "2026-12-29T12:00:00Z",
    "policyID": "builtin",
    "assumptions": ["admissionUnchanged:image", "tagsResolveToSuppliedDigests"]
  },
  "facts": [
    {
      "id": "baseline/monitoring/Deployment/kps-kube-prometheus-stack-operator/app/kube-prometheus-stack#image.platforms",
      "type": "string list",
      "state": "known",
      "value": ["linux/amd64", "linux/arm/v7", "linux/arm64", "linux/ppc64le", "linux/s390x"],
      "origin": "sha256:c7edf0379b7271ef1705dce258d2bb73820e299cc95559369e9f6fc3321639ec"
    },
    {
      "id": "candidate/monitoring/Deployment/kps-kube-prometheus-stack-operator/app/kube-prometheus-stack#image.platforms",
      "type": "string list",
      "state": "known",
      "value": ["linux/amd64"],
      "origin": "sha256:9c2490af910d58ec2abd77642d340e30bd5e2de5c80fd19ab4b49e28dc7bbb83"
    },
    {
      "id": "pool/general#platform",
      "type": "string",
      "state": "known",
      "value": "linux/arm64",
      "origin": "arm64.json#pools[0].platform"
    }
  ],
  "results": [
    {
      "key": {
        "subject": "monitoring/Deployment/kps-kube-prometheus-stack-operator/app/kube-prometheus-stack",
        "pool": "general",
        "assertion": "oci.platform",
        "requirement": "_"
      },
      "disposition": "evaluated",
      "verdict": "fail",
      "reasonCode": "PLATFORM_MISSING",
      "evidenceRefs": [
        "candidate/monitoring/Deployment/kps-kube-prometheus-stack-operator/app/kube-prometheus-stack#image.platforms",
        "pool/general#platform"
      ],
      "blockingPrerequisites": []
    }
  ],
  "changes": [
    {
      "key": {
        "subject": "monitoring/Deployment/kps-kube-prometheus-stack-operator/app/kube-prometheus-stack",
        "pool": "general",
        "assertion": "oci.platform",
        "requirement": "_"
      },
      "from": "pass",
      "to": "fail",
      "evidenceRefs": [
        "baseline/monitoring/Deployment/kps-kube-prometheus-stack-operator/app/kube-prometheus-stack#image.platforms",
        "candidate/monitoring/Deployment/kps-kube-prometheus-stack-operator/app/kube-prometheus-stack#image.platforms"
      ]
    }
  ],
  "coverage": {
    "pass": 0, "fail": 1, "unknown": 0, "blocked": 0, "inapplicable": 0,
    "unassessed": [
      {
        "subject": "monitoring/Deployment/kps-kube-prometheus-stack-operator/app/kube-prometheus-stack",
        "location": "args",
        "reference": "quay.io/prometheus-operator/prometheus-config-reloader:v0.95.1"
      },
      {
        "subject": "monitoring/Deployment/kps-kube-prometheus-stack-operator/app/kube-prometheus-stack",
        "location": "args",
        "reference": "quay.io/thanos/thanos:v0.42.5"
      }
    ]
  },
  "gate": {"strict": false, "exitCode": 1},
  "errors": []
}
```

- `verdict` is present only when the disposition is `evaluated`. `value` is present only when the fact is `known`.
- `results` describes the candidate. `changes` lists every key whose outcome differs from the baseline.
- An outcome is the verdict of an evaluated result, otherwise its disposition. A key present in only one release has the outcome `absent` in the other.
- A change cites the facts that only one of its two results uses. Shared facts, such as the pool platform, are left out.
- `errors` is always empty in the MVP, because a run with an error prints no report.
- Each result cites only the facts that decide it:

  | Fact | Rows | State |
  |---|---|---|
  | `<release>/<subject>#helm.hook` | 1 | `known` |
  | `profile#admissionUnchanged` | 2 | `known`, or `missing` when the profile omits the list |
  | `<release>/<subject>#placement` | 3 | `unsupported` |
  | `<release>/<subject>#image.platforms` | 4–8 | `missing` in row 4, `unsupported` in row 5 and in row 7 when an entry has no platform, otherwise `known` |
  | `pool/<id>#platform` | 3–8 | `known` |

- `<release>` is `baseline` or `candidate`. Platform lists omit attestations and write equivalent variants without the variant.
- Platform lists are unique and sorted. Facts are sorted by ID and results by key.
- Unknown results, unassessed images and a release without any evaluated container count as unresolved required checks. [Exit codes](spec/reporting.md#exit-codes) defines the priority.

## Code layout

| Path | Contents |
|---|---|
| `cmd/kubepact` | Flags, streams and exit code |
| `internal/model` | Fact, subject, key, result and report types |
| `internal/input` | Release, profile, manifest and index readers |
| `internal/resolve` | Image platforms, unassessed images and fact states |
| `internal/policy` | Embedded Rego and response validation |
| `internal/compare` | Baseline and candidate matching |
| `internal/report` | Coverage, gate, terminal and JSON output |
| `lab` | `collect.sh` for artifact collection and the kind harness, never imported by the checker |
| `schemas` | JSON schemas for release, profile and report |
| `testdata/mvp` | Releases, profiles and expected outcomes for the four cases |

## Fixtures

| Path in `testdata/mvp` | Contents |
|---|---|
| `cases.json` | Inputs, exit codes and the expected outcome of every container per case |
| `profiles/` | One ARM64 and one AMD64 profile |
| `reports/` | Expected JSON and terminal reports per case, in default mode at `2026-12-29T12:00:00Z` |
| `releases/` | Output of `lab/collect.sh`: rendered charts, raw indexes and `release.json` |

- `sh lab/collect.sh` regenerates `releases/`. It requires Helm, curl, jq and network access.
- `lab/collect.lock` pins chart archives and indexes by digest. A mismatch stops the script and preserves the existing output.
- The chart generates a random Grafana password on each render, which also changes a Pod template checksum. The script sets a fixed marker to keep renders comparable.
- Every nonempty Secret value is the base64 form of `KUBEPACT_SECRET_MARKER`.
- `cases.json` was derived from the artifacts before the checker existed. A disagreement requires investigation, not regeneration.

## Tasks

Tasks are sequential. Each ends with passing tests.

1. **Fixtures.** Done. See [Fixtures](#fixtures).
2. **Types.** Done. Create module `github.com/melonlorrd/kubepact`, the model types and the schemas. Validate the JSON example after filling its placeholders.
3. **Readers.** Done. Parse inputs, apply the relevant [input limits](testing/performance.md#input-limits) and verify index digests. Malformed input, duplicate keys, path escapes and digest mismatches exit 3.
4. **Resolver.** Done. Produce the facts and unassessed references. Cover every supported workload kind.
5. **Rule.** Done. Pin OPA `v1.23.3` and evaluate one prepared Rego v2 query. Cover every decision table row. Undefined or malformed output exits 3.
6. **Comparison and reports.** Done. Match every outcome and exit code in `cases.json` in both modes. Add the full expected reports to `testdata/mvp`. Shuffled input order produces identical output.
7. **Boundaries.** Done. Run with networking denied, a sentinel kubeconfig and Secret markers. The kubeconfig is never read and markers never appear in output.
8. **Lab.** Run the [lab protocol](testing/lab.md) on ARM64 and AMD64.

Tasks 2–7 require Go. Task 8 requires kind and a container engine.

The boundary tests block networking with `sandbox-exec` on macOS and with user and network namespaces on Linux. They skip where neither is available.

## Exit criteria

| Gate | Criterion |
|---|---|
| Correctness | All four predictions match the observed clusters. The report names tested versions and skipped work. |
| Usefulness | At least 3 of 10 [public failure reports](background/incidents.md#usefulness-gate) are detectable from release artifacts and are not identified by a manifest diff, Kyverno or Conftest. |

Report selection can start immediately. No second check is implemented before both gates pass. If the usefulness gate fails, the project stops or changes scope.
