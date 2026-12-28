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

- The [MVP decision table](../mvp.md#decision-table) defines the initial results and reason codes.
- Verify the [image index](https://kubernetes.io/docs/concepts/containers/images/#multi-architecture-images-with-image-indexes), manifest and selected config against their descriptors. Ignore attestations.
- A complete index with only AMD64 entries fails a required ARM64 check. Several AMD64 entries still represent one architecture.
- Missing evidence leaves coverage unknown. Ambiguous selection leaves dependent identity and file checks unknown.
- Report registry reachability and pull authorization as unassessed. The offline checker cannot verify them.

## Non-root startup

`kubelet.nonroot` checks the relevant platform behavior before the process starts.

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
