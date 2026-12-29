# Built-in checks

The v1alpha1 design defines four assertions. The [MVP](../mvp.md) implements only `oci.platform`. No assertion predicts the success of an entire rollout.

```mermaid
flowchart TD
    A["Select image by placement"] --> B{"Compatible image?"}
    B -->|Yes| C["Resolve non-root requirement"]
    B -->|No| D["Block dependent startup checks"]
    B -->|Unknown| E["List missing platform facts"]
    C -->|Startup allowed| F["Evaluate required file reads"]
    C -->|Startup rejected| D
    R["Compare release objects"] --> G["Check ConfigMap consumers independently"]
```

## Platform coverage

`oci.platform` checks for a compatible runnable descriptor per required OS, architecture and variant.

- The [platform decision table](#platform-decision-table) defines the implemented results and reason codes.
- Verify the [image index](https://kubernetes.io/docs/concepts/containers/images/#multi-architecture-images-with-image-indexes), manifest and selected config against their descriptors. Ignore attestations.
- A complete index with only AMD64 entries fails a required ARM64 check. Several AMD64 entries still represent one architecture.
- Missing evidence leaves coverage unknown. Ambiguous selection leaves dependent identity and file checks unknown.
- Report registry reachability and pull authorization as unassessed. The offline checker cannot verify them.

### Platform incident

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

### Platform cases

The cases are in `testdata/mvp`. No cluster has confirmed them. The baseline is chart `92.22.0` in every case. Verdicts refer to the operator container. Exit codes are ordered as default and strict.

| Case | Candidate | Pool | Baseline → candidate | Reason code | Exit codes |
|---|---|---|---|---|---|
| `broken` | `93.0.0` | `linux/arm64` | pass → fail | `PLATFORM_MISSING` | 1 / 1 |
| `other-cluster` | `93.0.0` | `linux/amd64` | pass → pass | `PLATFORM_MATCH` | 0 / 2 |
| `repaired` | `93.0.0`, operator and config reloader set to `v0.95.2` | `linux/arm64` | pass → pass | `PLATFORM_MATCH` | 0 / 2 |
| `withheld` | `93.0.0`, operator index omitted | `linux/arm64` | pass → unknown | `INDEX_MISSING` | 0 / 2 |

Strict mode returns 2 for passing cases because the chart contains [unassessed images](../mvp.md#unassessed-images).

The overrides for `repaired` are `prometheusOperator.image.tag` and `prometheusOperator.prometheusConfigReloader.image.tag`.

### Platform decision table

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

## Non-root startup

`kubelet.nonroot` checks the relevant platform behavior before the process starts. It is planned. The [MVP decision table](../mvp.md#decision-table) defines its initial results and reason codes. An image that cannot be selected yields unknown in the MVP, not a blocked result.

| Evidence | Expected interpretation |
|---|---|
| Non-root enforcement explicitly disabled with no applicable requirement | Inapplicable for this assertion. A site policy may still require non-root execution. |
| Effective non-root enforcement with an explicit UID | Use the container override before the Pod override. UID zero fails. |
| No explicit UID, runtime reports a numeric image UID | Validate against the supported kubelet behavior, including rejection of UID zero. |
| No explicit UID, image sets no user | The kubelet treats the user as root and rejects it. |
| No explicit UID, runtime reports a name | A [kubelet enforcing this rule](https://github.com/kubernetes/kubernetes/blob/v1.38.0/pkg/kubelet/kuberuntime/security_context_others.go) can reject the name even when passwd maps it to a non-root UID. |
| Unverified runtime interpretation or relevant mutation | Unknown unless independent evidence settles the check. |

The following rules apply under effective `runAsNonRoot`, in order. They were checked against the [Kubernetes 1.37 kubelet source](https://github.com/kubernetes/kubernetes/blob/v1.37.0/pkg/kubelet/kuberuntime/security_context_others.go).

| Condition | Verdict |
|---|---|
| Effective `runAsUser` is 0 | fail |
| Effective `runAsUser` is above 0 | pass |
| Image config unavailable | unknown |
| Image user empty, a name or 0 | fail |
| Image UID negative or above 2147483647 | fail |
| Any other numeric image UID | pass |

Keep the [CRI image status](https://github.com/containerd/containerd/blob/v2.1.0/internal/cri/server/images/image_status.go#L65-L90) distinct from later process credentials. An explicit UID may solve the first failure while leaving the working directory inaccessible. Recheck dependent assumptions.

## ConfigMap refresh

`config.env-refresh` compares an explicit environment reference across releases.

1. Identify the changed ConfigMap key and its consuming container without persisting values.
2. Determine whether the [Deployment template changed](https://kubernetes.io/docs/concepts/workloads/controllers/deployment/#updating-a-deployment) or a separate restart is planned.
3. Warn when a surviving replica may retain the previous value. [ConfigMap-backed environment variables require a restart](https://kubernetes.io/docs/concepts/configuration/configmap/#mounted-configmaps-are-updated-automatically).
4. Fail only a declared refresh requirement with a known inadequate plan. Missing restart evidence leaves that requirement unknown.

A template revision can cause replacement without guaranteeing that every replica switches at once. With no previous release, transition analysis is unavailable.

## File access at startup

`linux.dac.read` checks ordinary Linux discretionary access control for a reviewed startup read of a regular image file.

| Step | Required evidence |
|---|---|
| Select the path | Absolute path, applied image layer deletions including whiteouts and opaque directories, no symlink or masking mount |
| Resolve credentials | Known initial UID, primary GID and supplementary groups, ordinary executable, dropped capabilities, no relevant credential change |
| Traverse parents | Search permission on every parent directory |
| Read the file | Select owner bits first, otherwise a matching primary or supplementary group, otherwise other bits. Denied owner access never falls through to a more permissive class. |

- A file owned by UID 1000 with mode `0400` is readable by UID 1000 and denied to UID 1001 under the stated assumptions.
- Unresolved file metadata, ACLs, user mapping, bypass capabilities or unsupported path semantics make the affected prediction unknown.
- Keep additional Linux security module restrictions outside the DAC verdict. See [path resolution](https://man7.org/linux/man-pages/man7/path_resolution.7.html) and [capability transitions](https://man7.org/linux/man-pages/man7/capabilities.7.html).
- Volume ownership, directory creation, writes, renames and application-specific mode restrictions require separate controls before support.
