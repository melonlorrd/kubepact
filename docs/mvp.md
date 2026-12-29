# MVP

The MVP predicts one published upgrade failure from release artifacts, before rollout. This page defines its scope, contracts, tasks and acceptance criteria.

| Part | Status |
|---|---|
| Command, comparison, reports, `kubelet.nonroot` and `oci.platform` | Implemented |
| Lab harness | Planned |

## Reference incident

The Dex image changed its user from `1001:1001` to `dex:dex` in `v2.45.0` ([dexidp/dex#4517](https://github.com/dexidp/dex/pull/4517)). Under `runAsNonRoot: true` without `runAsUser`, the kubelet cannot verify that a named user is not root and refuses to create the container. A [public report](https://github.com/infrabytes/homelab-kubernetes/pull/314) describes a rollout that stalled on the upgrade to chart `0.25.2` and was repaired with `runAsUser: 1001`.

| Dex chart | Image | Image user | Chart archive digest |
|---|---|---|---|
| `0.24.1` | `ghcr.io/dexidp/dex:v2.44.0` | `1001:1001` | `sha256:0940d77f3de5e03992d83281ba8923db1dc9eafff8d215a440bc49ddb2b8481c` |
| `0.25.2` | `ghcr.io/dexidp/dex:v2.45.1` | `dex:dex` | `sha256:8092493d4fa87096d9ca6062f9b3ae351c728d8366088ec259eb1fba03f61426` |

| Image index | Digest |
|---|---|
| `v2.44.0` | `sha256:5d0656fce7d453c0e3b2706abf40c0d0ce5b371fb0b73b3cf714d05f35fa5f86` |
| `v2.45.1` | `sha256:8499afd690c437f52301efd2b05b2455da5bd2dfc20332cd697dc9937f808462` |

- Registry contents and chart renders were inspected on 2026-12-29. The image user is the same on every published platform.
- The two renders differ only in the image tag, version labels and a config checksum. The changed user is visible only in the image config.
- The chart does not set `runAsNonRoot` by default. The incident requires a release that sets it.

## Acceptance cases

The baseline is chart `0.24.1` with `runAsNonRoot: true` in every case. Outcomes refer to `kubelet.nonroot` for the `dex` container. Exit codes are ordered as default and strict.

| Case | Candidate | Baseline → candidate | Reason code | Exit codes |
|---|---|---|---|---|
| `broken` | `0.25.2`, `runAsNonRoot: true` | pass → fail | `IMAGE_USER_NAMED` | 1 / 1 |
| `repaired` | `0.25.2`, `runAsNonRoot: true`, `runAsUser: 1001` | pass → pass | `NONROOT_UID` | 0 / 0 |
| `unenforced` | `0.25.2`, no security context | pass → inapplicable | `NONROOT_NOT_REQUIRED` | 0 / 0 |
| `withheld` | `broken` with the image config omitted | pass → unknown | `IMAGE_CONFIG_MISSING` | 0 / 2 |

- `oci.platform` passes for both releases in every case.
- The cases run on a `linux/arm64` and a `linux/amd64` profile with identical outcomes and exit codes. The lab confirms them on ARM64 only.
- The values are set through `securityContext` in the chart, which applies to the container.

## Scope

| Included | Excluded |
|---|---|
| `kubelet.nonroot` and `oci.platform` checks | All other checks |
| Baseline and candidate comparison | Stored reports as baselines |
| Pod, Deployment, StatefulSet, DaemonSet, Job and CronJob | Custom resource interpretation |
| Regular and init containers | Injected and ephemeral containers |
| One required Linux pool, amd64 or arm64 | Multiple pools and scheduling |
| Image indexes, manifests and the user in image configs | Layers, passwd files and registry access |
| Kubelet 1.37 with containerd for `kubelet.nonroot` | Other kubelet versions and runtimes |
| Terminal and JSON reports | Exceptions, contracts and external packs |
| Embedded Rego v2 rules | Additional policy engines |

`oci.platform` remains in the checker with its [cases and tests](spec/checks.md#platform-coverage). Its predictions are not confirmed on clusters and are not part of the exit criteria.

A `kubelet.nonroot` pass means that the kubelet non-root check accepts the container. It does not predict that the process starts or becomes ready.

## Command

```sh
kubepact check <candidate-dir> --baseline <baseline-dir> --profile <file> \
  [--format terminal|json] [--as-of <UTC time>] [--strict]
```

- `--profile` is required. `--baseline` is optional. Without it, the report contains no changes.
- An unsupported option or value exits 3. An empty `--baseline` value is unsupported, so an unset CI variable cannot silently disable the comparison.
- `--as-of` takes an RFC 3339 time ending in `Z`. The default is the start time in whole seconds.
- Exit 3 leaves stdout empty in both formats and prints one error on stderr. A failed run may not know the release or profile identity that a report requires.
- A release directory contains `release.json`, `rendered.yaml`, the index files and optional image blobs. [Inputs](spec/inputs.md#release-manifest) defines the format.
- Artifact collection happens before the check, in a separate script with network access.

## Decision table

Rows for `kubelet.nonroot` are evaluated in order for each container. The first match applies. `oci.platform` has a [separate table](spec/checks.md#platform-decision-table).

| # | Condition | Result | Reason code |
|---|---|---|---|
| 1 | Object has the Helm hook `test` as its only hook | inapplicable | `HELM_TEST_HOOK` |
| 2 | Profile does not list `securityContext` in `admissionUnchanged` | unknown | `ADMISSION_UNRESOLVED` |
| 3 | Effective `runAsNonRoot` is false or unset | inapplicable | `NONROOT_NOT_REQUIRED` |
| 4 | Pool kubelet is not 1.37, or its runtime is not `containerd` | unknown | `RUNTIME_UNSUPPORTED` |
| 5 | Pod template restricts OS or architecture to values that exclude the pool | unknown | `PLACEMENT_UNSUPPORTED` |
| 6 | Effective `runAsUser` is 0 | fail | `RUN_AS_ROOT` |
| 7 | Effective `runAsUser` is above 0 | pass | `NONROOT_UID` |
| 8 | Profile does not list `image` in `admissionUnchanged` | unknown | `ADMISSION_UNRESOLVED` |
| 9 | Index, manifest or image config not supplied | unknown | `IMAGE_CONFIG_MISSING` |
| 10 | Index does not identify exactly one manifest for the pool | unknown | `IMAGE_UNSELECTED` |
| 11 | Image user is empty or 0 | fail | `IMAGE_USER_ROOT` |
| 12 | Image user is a name | fail | `IMAGE_USER_NAMED` |
| 13 | Image UID is negative or above 2147483647 | fail | `IMAGE_USER_INVALID` |
| 14 | Any other numeric image UID | pass | `NONROOT_UID` |

- A container value of `runAsNonRoot` or `runAsUser` overrides the Pod value. The two fields are resolved independently.
- The image user is the part of `config.User` before the first colon. It is a name when it does not parse as a 64-bit integer. The group is ignored.
- `runAsNonRoot` that is not a boolean, or `runAsUser` that is not an integer from 0 to 2147483647, is a tool error.
- An index entry matches when its OS and architecture equal the pool and its variant is absent or the default of the [platform check](spec/checks.md#platform-decision-table).
- Row 10 covers an index without a match, several matching entries with different digests, an entry without a platform, an entry with another variant of the pool architecture, a supplied single-image manifest and a matching entry that is not an image manifest.
- Go resolves rows 1–5 and 8–10. Rego decides rows 6, 7 and 11–14.

The rows follow the [kubelet check](https://github.com/kubernetes/kubernetes/blob/v1.37.0/pkg/kubelet/kuberuntime/security_context_others.go) and the [containerd image status](https://github.com/containerd/containerd/blob/v2.1.0/internal/cri/server/images/image_status.go). The kubelet treats an image without a user as root.

## Unassessed images

Operators can start Pods with images that no Pod template in the chart contains. The checker reports these references without a verdict. The examples come from the [platform cases](spec/checks.md#platform-cases). The Dex chart has none.

| Location | Example |
|---|---|
| Custom resource or unsupported built-in kind with an `image` string at any depth in its spec | `Prometheus`, `Alertmanager` |
| Container argument whose value is an image reference | `--prometheus-config-reloader=quay.io/prometheus-operator/prometheus-config-reloader:v0.95.1` |

An argument value is the whole argument or the part after its last `=`. It is an image reference if it has a registry host, repository and tag or digest. A registry host contains a dot or port, or is `localhost`. The report contains only the matched reference, never the full argument.

Each entry has a `subject`, a `location` and a `reference`:

| Source | `subject` | `location` |
|---|---|---|
| Container argument | Container subject, such as `monitoring/Deployment/gateway/app/api` | `args` |
| Custom resource or unsupported kind | `namespace/Kind.group/name`, such as `monitoring/Prometheus.monitoring.coreos.com/kps-kube-prometheus-stack-prometheus` | Field path, such as `spec.image` |

- The namespace is `_` when the manifest omits it. The render does not show whether the resource is cluster-scoped.
- The group of a core kind is `core`, such as `prod/ReplicationController.core/web`.
- Arguments of workloads with the Helm hook `test` as their only hook are not reported.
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

The example shows `oci.platform`. The block for `kubelet.nonroot` has the same layout:

```text
FAIL   kubelet.nonroot   dex/Deployment/dex/app/dex
       pass → fail    pool=general   IMAGE_USER_NAMED

       Required       non-root user
       Baseline       ghcr.io/dexidp/dex:v2.44.0
                      image user 1001:1001
       Candidate      ghcr.io/dexidp/dex:v2.45.1
                      image user dex:dex
```

An effective `runAsUser` replaces the image user line, such as `runAsUser 1001`. When the check does not apply, the line shows `runAsNonRoot false` or `runAsNonRoot not set`.

- One block appears for each failed, unknown or changed result. Unchanged passes and exclusions appear only in the counts.
- The label is `FAIL`, `WARN` for unknown, `PASS`, `SKIP` for inapplicable or `GONE` for a container absent from the candidate.
- Without a baseline, the second line shows only the current outcome and the `Baseline` entry is omitted.
- After the blocks, the report lists the unassessed images, the assumptions, the compared releases with the profile, the counts and the exit code.
- Control characters from the inputs are replaced, so a release cannot alter the terminal.

### JSON

The example shows one container of the platform case `broken`. Angle brackets mark values computed by the run.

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
- Each `oci.platform` result cites only the facts that decide it. Rows refer to its [decision table](spec/checks.md#platform-decision-table):

  | Fact | Rows | State |
  |---|---|---|
  | `<release>/<subject>#helm.hook` | 1 | `known` |
  | `profile#admissionUnchanged` | 2 | `known`, or `missing` when the profile omits the list |
  | `<release>/<subject>#placement` | 3 | `unsupported` |
  | `<release>/<subject>#image.platforms` | 4–8 | `missing` in row 4, `unsupported` in row 5 and in row 7 when an entry has no platform, otherwise `known` |
  | `pool/<id>#platform` | 3–8 | `known` |

- Each `kubelet.nonroot` result cites only the facts that decide it. Rows refer to the [decision table](#decision-table):

  | Fact | Type | Rows | State |
  |---|---|---|---|
  | `<release>/<subject>#helm.hook` | string | 1 | `known` |
  | `profile#admissionUnchanged` | string list | 2, 8 | `known`, or `missing` when the profile omits the list |
  | `<release>/<subject>#securityContext.runAsNonRoot` | boolean | 3–14 | `known`, or `absent` when neither level sets it |
  | `pool/<id>#kubelet`, `pool/<id>#runtime` | string | 4 | `known` or `missing` |
  | `pool/<id>#platform` | string | 5, 9–14 | `known` |
  | `<release>/<subject>#placement` | string list | 5 | `unsupported` |
  | `<release>/<subject>#securityContext.runAsUser` | integer | 6–14 | `known`, or `absent` when neither level sets it |
  | `<release>/<subject>#image.user` | string | 9–14 | `missing` in row 9, `unsupported` in row 10, `absent` when the config sets no user, otherwise `known` |

- `<release>` is `baseline` or `candidate`. Platform lists omit attestations and write equivalent variants without the variant.
- Platform lists are unique and sorted. Facts are sorted by ID and results by key.
- Unknown results, unassessed images and a release without any evaluated container count as unresolved required checks. [Exit codes](spec/reporting.md#exit-codes) defines the priority.

## Code layout

| Path | Contents |
|---|---|
| `cmd/kubepact` | Flags, streams and exit code |
| `internal/model` | Fact, subject, key, result and report types |
| `internal/input` | Release, profile, manifest and index readers |
| `internal/resolve` | Image platforms, image users, security contexts, unassessed images and fact states |
| `internal/policy` | Embedded Rego and response validation |
| `internal/compare` | Baseline and candidate matching |
| `internal/report` | Coverage, gate, terminal and JSON output |
| `lab` | `collect.sh` for artifact collection and the kind harness, never imported by the checker |
| `schemas` | JSON schemas for release, profile and report |
| `testdata/nonroot` | Dex releases, profiles and expected outcomes for the acceptance cases |
| `testdata/mvp` | Releases, profiles and expected outcomes for the [platform cases](spec/checks.md#platform-cases) |

## Fixtures

### Non-root cases

| Path in `testdata/nonroot` | Contents |
|---|---|
| `cases.json` | Inputs, exit codes and the expected outcome of both checks per case and profile |
| `profiles/` | One ARM64 and one AMD64 profile. Both list `image` and `securityContext` in `admissionUnchanged`. |
| `releases/` | Rendered charts, raw indexes, manifests, image configs and `release.json` |
| `reports/` | Expected JSON and terminal reports per case on ARM64, in default mode at `2026-12-29T12:00:00Z` |

- `cases.json` was written from the artifacts and the decision table before the check existed. A disagreement requires investigation, not regeneration.
- `lab/dex-values.yaml` holds the synthetic values: in-memory storage and a local issuer. The security context is set per release.
- `withheld` keeps the image manifests and omits the image configs.
- Secret values in the renders are replaced with the base64 form of `KUBEPACT_SECRET_MARKER`.

### Platform cases

| Path in `testdata/mvp` | Contents |
|---|---|
| `cases.json` | Inputs, exit codes and the expected `oci.platform` outcome of every container per case |
| `profiles/` | One ARM64 and one AMD64 profile |
| `reports/` | Expected JSON and terminal reports per case, in default mode at `2026-12-29T12:00:00Z` |
| `releases/` | Output of `lab/collect.sh`: rendered charts, raw indexes and `release.json` |

- The chart generates a random Grafana password on each render, which also changes a Pod template checksum. The script sets a fixed marker to keep renders comparable.
- Every nonempty Secret value is the base64 form of `KUBEPACT_SECRET_MARKER`.
- `cases.json` was derived from the artifacts before the checker existed.
- `reports/` predates `kubelet.nonroot` and is no longer compared with the output.
- Task 12 removes this directory.

### Collection

- `sh lab/collect.sh` regenerates `releases/` in both directories. It requires Helm, curl, jq and network access.
- `lab/collect.lock` pins chart archives and indexes by digest. Manifests and configs are verified against the digests that reference them. A mismatch stops the script and preserves the existing output.

## Tasks

Tasks are sequential. Each ends with passing tests.

Tasks 1–7 are done. They delivered the command, the comparison, the reports, `oci.platform` and the boundary tests.

8. **Fixtures.** Done. Extend `lab/collect.sh`, collect the Dex releases and write `testdata/nonroot/cases.json`. No checker code changes.
9. **Readers.** Done. Read the security context fields and the [image blobs](spec/inputs.md#image-blobs). Extend the release schema. A digest mismatch, malformed blob or invalid field exits 3.
10. **Resolver.** Done. Produce the security context and image user facts, with boolean and integer fact types. Cover rows 1–5 and 8–10, every supported workload kind and init containers.
11. **Rule and reports.** Done. Add the Rego rule for rows 6, 7 and 11–14, and the terminal block. Match every outcome and exit code in `testdata/nonroot/cases.json`. Add the expected reports.
12. **Cleanup.** Move the remaining tests from `testdata/mvp` to the non-root cases or inline inputs. Then remove `testdata/mvp`, its part of `lab/collect.sh` and the platform cases in the docs. `oci.platform` and its rule tests stay. Coverage does not drop.
13. **Boundaries.** Run the boundary tests on the non-root cases. Automate exit 3 for a corrupted image blob.
14. **Lab.** Run the [lab protocol](testing/lab.md) on ARM64.

Task 8 requires Helm, curl, jq and network access. Tasks 9–13 require Go. Task 14 requires kind, a container engine and network access.

The boundary tests block networking with `sandbox-exec` on macOS and with user and network namespaces on Linux. They skip where neither is available.

## Exit criteria

| Gate | Criterion |
|---|---|
| Correctness | All four `kubelet.nonroot` predictions match the observed ARM64 clusters. The report names tested versions and skipped work. |
| Usefulness | At least 3 of 10 [public failure reports](background/incidents.md#usefulness-gate) are detectable from release artifacts and are not identified by a manifest diff, Kyverno or Conftest. |

Report selection can start immediately. No further check is implemented before both gates pass. If the usefulness gate fails, the project stops or changes scope.
