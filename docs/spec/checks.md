# Built-in checks

No assertion predicts the success of an entire rollout.

| Assertion | Status |
|---|---|
| `kubelet.nonroot`, `oci.platform` | Implemented |
| `storage.continuity` | Implemented in the [MVP](../mvp.md#storage-continuity) |
| `service.transition`, `helm.dependency`, `deployment.selector`, `config.refresh`, `storage.data-path`, `image.rollback`, `placement.same-node`, `storage.writer-overlap` | Implemented for [rendered upgrades](#rendered-upgrades) |
| `statefulset.update`, `storage.retention`, `storage.pvc-update` | Implemented for [stateful upgrades](#statefulset-updates) |
| `schema.upgrade`, `schema.rollback` | Implemented for [schema readers](#schema-readers) |
| `data.upgrade` | Implemented for [forward data compatibility](#forward-data-compatibility) |
| `storage.permissions` | Implemented for [PostgreSQL remount permissions](#postgresql-remount-permissions) |
| `storage.rollback`, `helm.rollback`, `config.rollback`, `data.rollback` | Implemented for [rollback prerequisites](#rollback-prerequisites) |
| `linux.dac.read` | Not scheduled |

```mermaid
flowchart TD
    A["Select image by placement"] --> B{"Compatible image?"}
    B -->|Yes| C["Resolve non-root requirement"]
    B -->|No| D["Block dependent startup checks"]
    B -->|Unknown| E["List missing platform facts"]
    C -->|Startup allowed| F["Evaluate required file reads"]
    C -->|Startup rejected| D
    R["Compare release objects"] --> G["Check ConfigMap consumers independently"]
    R --> S["Check persistent paths independently"]
```

## Platform coverage

`oci.platform` checks for a compatible runnable descriptor per required OS, architecture and variant.

- The [platform decision table](#platform-decision-table) defines the implemented results and reason codes.
- Verify the [image index](https://kubernetes.io/docs/concepts/containers/images/#multi-architecture-images-with-image-indexes), manifest and selected config against their descriptors. Ignore attestations.
- A complete index with only AMD64 entries fails a required ARM64 check. Several AMD64 entries still represent one architecture.
- Missing evidence leaves coverage unknown. Ambiguous selection leaves dependent identity and file checks unknown.
- Report registry reachability and pull authorization as unassessed. The offline checker cannot verify them.

### Platform incident

In [Prometheus Operator #8953](https://github.com/prometheus-operator/prometheus-operator/issues/8953), the `v0.95.1` operator image index listed five entries, all `linux/amd64`. ARM64 nodes could not pull the image and the rollout stalled with `ImagePullBackOff`. No cluster has confirmed that the check predicts this failure.

### Platform decision table

Rows are evaluated in order for each container. The first match applies.

| # | Condition | Result | Reason code |
|---|---|---|---|
| 1 | Object has the Helm hook `test` as its only hook. [Hook names](../mvp.md#decision-table) are compared as Helm does. | inapplicable | `HELM_TEST_HOOK` |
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

`kubelet.nonroot` checks the relevant platform behavior before the process starts. The [MVP decision table](../mvp.md#decision-table) defines its implemented results and reason codes. An image that cannot be selected yields unknown in the MVP, not a blocked result.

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

## Storage continuity

`storage.continuity` checks whether each persistent path of the baseline still leads to the same folder on the same claim in the candidate. The [MVP](../mvp.md#storage-continuity) defines the decision table, the cases and the limits.

- It evaluates the pair of releases and does not depend on a pool, image or node.
- A failure describes unreachable data. Whether the data matters remains a decision of the operator.
- The [data survival scan](../background/data-scan.md) contains the supporting evidence.

## ConfigMap refresh

`config.refresh` compares required ConfigMap inputs used by Deployments, DaemonSets and StatefulSets. It covers environment references, environment imports and subPath mounts including projected sources.

1. Identify the changed ConfigMap key and its consuming container without persisting values.
2. Compare the [Pod templates](https://kubernetes.io/docs/concepts/workloads/controllers/deployment/#updating-a-deployment) in memory. A paused Deployment, OnDelete strategy or positive StatefulSet partition can leave old Pods running.
3. Warn when a surviving replica may retain the previous value. [ConfigMap-backed environment variables require a restart](https://kubernetes.io/docs/concepts/configuration/configmap/#mounted-configmaps-are-updated-automatically).
4. Return unknown for absent objects, missing keys or a stale configuration risk. A pass means unchanged inputs or an automatic replacement plan.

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
- Volume ownership, directory creation, writes and renames are outside the proposed file read check. PostgreSQL has a separate [remount check](#postgresql-remount-permissions).

## Rendered upgrades

`--upgrade` compares two Helm renders. Install-only, test, delete and rollback hooks are excluded from the startup checks. Target pre-rollback Jobs contribute dependency evidence for rollback. Pre-upgrade and post-upgrade workloads retain startup checks. Temporary hooks never establish application storage continuity. The checks assume the submitted labels, ports, hooks and resource identities reach Kubernetes unchanged.

### Same-node dependencies

`placement.same-node` reads literal `DEPENDENCY_POD_JSON` arrays in candidate init containers. For each entry with `requireSameNode: true`, its nonempty `labels` must select exactly one other ordinary DaemonSet in the same namespace. The waiting workload must also be a DaemonSet. The report records the entry index, provider identity and label set counts. It omits environment values.

- `SAME_NODE_COVERED` means the provider selector covers every eligible consumer label set.
- `SAME_NODE_GAP` means at least one eligible set lacks a provider. Compare the two node selectors with the target inventory.
- `SAME_NODE_UNRESOLVED` covers absent inventory, zero eligible sets, ambiguous providers, unsupported placement and malformed or indirect declarations. The input limit is 64 KiB and 64 entries per declaration.

Only `nodeSelector` and `spec.os.name` are compared. Node pinning, affinity, topology spread constraints and custom schedulers leave coverage unknown. The check assumes the supplied labels and dependency declarations take effect unchanged. Taints, capacity, readiness and the behavior of the init binary are outside this check.

### StatefulSet updates

`statefulset.update` compares ordinary apps/v1 sets with the same namespace and name, anchored to the first baseline application container. The [update validator](https://github.com/kubernetes/kubernetes/blob/v1.37.0/pkg/apis/apps/validation/validation.go) protects four fields.

| Field | Compared evidence |
|---|---|
| `serviceName` | Governing Service name |
| `podManagementPolicy` | Omission defaults to `OrderedReady` |
| `selector` | Label map and ordered expressions |
| `volumeClaimTemplates` | Number, order, names, labels, annotations, storage class, access modes, volume mode and storage requests |

`STATEFULSET_IMMUTABLE` identifies the first known changed field. Changing a template request is forbidden even if the existing PVC can expand. `STATEFULSET_UNRESOLVED` covers missing selectors, unavailable requests and differences outside the supported template fields. Otherwise `STATEFULSET_STABLE` covers this comparison only. Values in annotations and labels stay out of the evidence.

`storage.retention` checks a baseline set with claim templates. The [two retention policies](https://kubernetes.io/docs/concepts/workloads/controllers/statefulset/#persistentvolumeclaim-retention) default to `Retain`. `RETENTION_DELETE` warns when a policy changes to `Delete`, when replicas fall under `whenScaled: Delete`, or when a set with `whenDeleted: Delete` disappears. `RETENTION_UNRESOLVED` covers unsupported policies and changed starting ordinals. `RETENTION_STABLE` means no new exposure was identified. A pre-existing delete policy can remain active. Controller reconciliation, owner references, actual deletion and PV reclamation are unverified.

### PVC updates

`storage.pvc-update` compares ordinary core PVCs rendered in both revisions and mounted by an ordinary container on either side. The first consumer in lexical order anchors one result per namespace and claim. The profile must include `volumes` in `admissionUnchanged`. The check assumes the healthy claim is bound and compares positive [Kubernetes quantities](https://kubernetes.io/docs/reference/kubernetes-api/common-definitions/quantity/) by value. Input is limited to 64 characters and two exponent digits.

| Result | Meaning |
|---|---|
| `PVC_CLASS_IMMUTABLE` | Two explicit classes differ, including an explicit empty class. |
| `PVC_EXPANSION_DISABLED` | The request increases and the [profile](inputs.md#target-profile) records disabled expansion for this class. |
| `PVC_EXPANSION_UNVERIFIED` | A larger request still needs [driver and capacity verification](https://kubernetes.io/docs/concepts/storage/persistent-volumes/#expanding-persistent-volumes-claims). |
| `PVC_REQUEST_REDUCED` | A smaller request may be recovery from a failed expansion. The bound capacity is unknown. |
| `PVC_UPDATE_UNRESOLVED` | A class may be defaulted differently, an old class annotation is present, or request or admission evidence is missing. |
| `PVC_UNCHANGED` | The rendered class and request are unchanged. |

### Overlapping writers

`storage.writer-overlap` compares ordinary apps/v1 Deployments by namespace and name. It reports once per PVC mounted writable in a regular container on both sides, keyed to the first candidate writer in lexical order. Either an entry in `exclusiveClaims` or a rendered claim with a single [access mode](https://kubernetes.io/docs/concepts/storage/persistent-volumes/#access-modes) of `ReadWriteOnce` or `ReadWriteOncePod` brings a claim into scope. Read-only sources and read-only mounts are excluded.

- `WRITER_SINGLE_POD` requires `ReadWriteOncePod` in both renders, positive surge, zero permitted unavailability and a changed template. The original healthy Pod holds the claim until its replacement becomes ready. This assumes CSI enforcement of single-Pod use. `ReadWriteOnce` permits multiple Pods on the same node and cannot establish this conflict.
- `WRITER_OVERLAP` requires an explicit lock declaration, a changed Pod template, positive surge, zero permitted unavailability and a readiness probe on every candidate writer. The application owner must confirm each probe requires the lock. Given a healthy original replica, the replacement must become ready while the original still holds the lock. Review a `Recreate` strategy and its downtime.
- `WRITER_SERIALIZED` covers an unchanged Pod template or a [Recreate upgrade](https://kubernetes.io/docs/concepts/workloads/controllers/deployment/#recreate-deployment).
- `WRITER_UNRESOLVED` covers missing volume admission evidence, paused or non-singleton Deployments, unsupported strategies and uncertain lock or termination ordering. Without a [readiness probe](https://kubernetes.io/docs/concepts/workloads/pods/probes/), a running container can appear ready before it takes the lock. Allowing unavailability or disabling surge cannot establish when a terminating process releases its lock.

The check assumes a steady baseline and a controller-driven update. One replica and RollingUpdate are the defaults. The [default 25% budgets](https://github.com/kubernetes/kubernetes/blob/v1.37.0/pkg/apis/apps/v1/defaults.go) allow one surge replica and zero unavailable replicas after [rounding](https://github.com/kubernetes/kubernetes/blob/v1.37.0/pkg/controller/deployment/util/deployment_util.go#L819-L841). Other controllers, concurrent operators and process-level lock discovery are outside coverage.

### Service compatibility

For each baseline Service port, match by namespace, Service name, port name (number when unnamed) and protocol. Evaluate the [Service selector and target port](https://kubernetes.io/docs/concepts/services-networking/service/) against regular, non-hook Pod templates outside Jobs and CronJobs.

| Service | Old Pods | New Pods |
|---|---|---|
| Old | Baseline reachability | Pods change first |
| New | Service changes first | Candidate reachability |

A match requires one matching template. A named target also requires a regular container with that port name and protocol. A numeric target routes directly. Kubernetes [defaults](https://github.com/kubernetes/kubernetes/blob/v1.37.0/pkg/apis/core/v1/defaults.go#L124-L126) an omitted target, integer zero or empty string to the Service port number. When the target changes, the matrix compares declared port numbers and protocols. Missing numeric declarations leave compatibility unknown because processes can listen on undeclared ports. The check cannot establish that a process listens or that any endpoint is ready. The result uses the first matching workload subject in lexical order as its report key. A port without a matching template on either side has no subject and is outside coverage.

- `SERVICE_COMPATIBLE` means all four combinations match.
- `SERVICE_TRANSITION_GAP` means both steady states match and at least one mixed state has no match. This is an ordering risk. Keep a shared selector or accept both port names during the rollout.
- `SERVICE_BACKEND_LOST` means a previously routable Service now has no matching rendered backend. `SERVICE_UNRESOLVED` covers missing baseline routing, an absent Service port or missing selector evidence.

### Hook dependencies and selectors

`helm.dependency` compares nonoptional Secret and ConfigMap references from pre-upgrade Jobs, including init containers, environment imports, volumes and projected items. It checks object and key presence without inspecting Secret values. It assumes ordinary candidate resources are managed by the release.

An ordinary baseline object or earlier pre-upgrade hook can provide the dependency. [Helm 4.3.3](https://github.com/helm/helm/blob/v4.3.3/pkg/action/hooks.go) orders equal weights by resource name and performs success cleanup after the hook group finishes. An unresolved tie or external provider yields unknown. A newly introduced ordinary resource or later pre-upgrade provider cannot supply the input in time. Output created by a Job is outside coverage.

`deployment.selector` compares the rendered selectors of same-namespace, same-name apps/v1 Deployments for an [in-place update](https://kubernetes.io/docs/concepts/workloads/controllers/deployment/#label-selector-updates). Explicit recreation and server defaulting are outside coverage.

### Image paths and history

`storage.data-path` checks continuing application containers with a PVC on either side. It selects image configs for the pool, resolves the deepest covering mount and compares declared volume paths and the image's [PGDATA default](https://www.postgresql.org/docs/current/runtime-config-file-locations.html). PGDATA overrides and environment imports leave its effective location unresolved. The reader accepts up to 64 volume declarations and literal absolute paths up to 256 characters. Unchanged declarations away from claims on both sides are ignored. A nested declaration below a PVC can indicate masking. Such warnings require runtime confirmation.

`image.rollback` looks up each ordinary baseline container's original reference in both snapshots. A different digest fails the exact-image requirement. A match also needs a current platform selection and readable config. A missing reference can mean incomplete collection or denied access. The check cannot establish image retention, layer availability, a safe data downgrade or that an earlier release actually ran the supplied digest.

### Forward data compatibility

`data.upgrade` compares the baseline writer with the candidate reader under `--upgrade`. The requirement is the declared mount path. A [dataFormats](inputs.md#target-profile) entry applies when its application container appears in either ordinary release. Subjects absent from both releases and hooks are skipped.

Require independent baseline image evidence and two unambiguous platform selections. Both index digests must match declarations. The target must attest unchanged images and volumes through admission. The declared path must identify the same PVC and resolved folder, with a writable baseline mount. A candidate reading a read-only mount can satisfy this requirement.

| Evidence | Verdict | Reason |
|---|---|---|
| A prerequisite is unresolved or the folder differs | unknown | `UPGRADE_FORMAT_UNRESOLVED` |
| The candidate reads the format the baseline writes | pass | `UPGRADE_FORMAT_READABLE` |
| The candidate's complete reader list excludes that format | fail | `UPGRADE_FORMAT_INCOMPATIBLE` |

This models opening existing data directly. It assumes the baseline actually wrote the declared format. It cannot verify volume contents or the success of a conversion job. The [reverse check](#persistent-data-formats) evaluates a different reader and writer. A failure in either direction blocks the default gate.

### PostgreSQL remount permissions

Under `--upgrade`, `storage.permissions` uses [profile evidence](inputs.md#postgresql-permission-evidence) for an application container present in either ordinary release. The requirement is the declared data directory and the pool is `_`. Undeclared subjects and hooks produce no result.

Require a supported kubelet and runtime, unchanged admission, both reviewed index digests with independent history and unambiguous platform selections, the same explicit non-root UID and one literal matching `PGDATA` in each release. The same writable PVC root must cover the directory. A subpath, intervening mount, additional writer in the Pod or `envFrom` leaves the check unknown.

A direct launch sets `command` to `["postgres"]`. The normal image entrypoint has no command override and uses the default arguments or an explicit `postgres` argument. Supported server options are pairs for `-k`, `-p` or `-c` with `listen_addresses`, `port` or `unix_socket_directories`. Other commands, directory overrides and unresolved startup evidence remain unknown.

| First matching condition | Verdict | Reason |
|---|---|---|
| Missing prerequisite, unsupported startup or unknown group handling | unknown | `VOLUME_MODE_UNRESOLVED` |
| No Pod `fsGroup` or verified unchanged storage behavior | pass | `VOLUME_MODE_PRESERVED` |
| `OnRootMismatch` with missing root evidence | unknown | `VOLUME_MODE_UNRESOLVED` |
| `OnRootMismatch` with matching root GID, setgid and all owner and group access bits | pass | `VOLUME_MODE_PRESERVED` |
| Recursive change and direct server launch or verified absence of a repair | fail | `VOLUME_MODE_CONFLICT` |
| Recursive change and verified entrypoint repair | pass | `VOLUME_MODE_RESTORED` |
| Recursive change and unknown entrypoint behavior | unknown | `VOLUME_MODE_UNRESOLVED` |

For a kubelet-managed remount, an omitted change policy defaults to `Always`. The [Linux implementation](https://github.com/kubernetes/kubernetes/blob/master/pkg/volume/volume_linux.go) adds group write permission to directories on a recursive writable mount. The rule assumes these operations succeed. It does not predict ownership failures, initial database creation, general file access or concurrent mounts. See the [lab observations](../testing/accuracy.md#observed-modes).

### Schema readers

Under `--upgrade`, compare [trusted migration evidence](inputs.md#schema-migration-evidence) for a regular application container present in either release. Each result uses the subject, pool `_` and requirement `<mountPath>#<feature>`. `schema.upgrade` tests the new reader after migration. `schema.rollback` tests the previous reader after restoring the earlier workload while leaving the migrated schema in place.

Require the declared image indexes, independent baseline evidence, unambiguous platform selections, both reviewed Pod template revisions and unchanged admission for images and volumes. Require the same resolved PVC folder on both sides and a writable candidate mount. Hooks and undeclared subjects contribute no schema results.

| Condition | Verdict | Reason |
|---|---|---|
| Any prerequisite missing, mismatched or unresolved, or no complete feature inventory | unknown | `SCHEMA_UNRESOLVED` |
| The required feature is provided | pass | `SCHEMA_FEATURE_PRESENT` |
| The candidate requires a missing feature | fail | `UPGRADE_SCHEMA_MISSING` |
| The previous reader requires a missing feature | fail | `ROLLBACK_SCHEMA_MISSING` |

This comparison assumes the reviewed migration completes. KubePact cannot verify its implementation, execution order, a down migration or a remote database. A physical format can remain readable after a required column disappears.

### Rollback prerequisites

`--upgrade` treats the baseline as the Helm rollback target after a successful forward upgrade. The findings describe separate requirements for an in-place release with hooks enabled. They assume that release ownership, referenced resource identities and submitted policies match the stored objects. A pass on one requirement leaves all others independent.

#### Claim identity

`storage.rollback` checks an ordinary PVC rendered on only one side with an ordinary container mount on either side. One result per namespace and claim uses the first consumer in lexical order. [Helm 4.3.3](https://github.com/helm/helm/blob/v4.3.3/pkg/kube/client.go#L605-L640) attempts to delete resources absent from the target unless the live object has the exact annotation `helm.sh/resource-policy: keep`.

| Reason | Interpretation |
|---|---|
| `ROLLBACK_CLAIM_PRUNED` | The forward operation prunes a baseline claim. A same-name object created on rollback cannot restore the original claim identity. |
| `ROLLBACK_CLAIM_NEW` | A claim introduced by the upgrade is subject to pruning during rollback. New writes may need recovery. |
| `ROLLBACK_CLAIM_KEPT` | The rendered annotation requests retention. Verify ongoing ownership and any manual adoption. |
| `ROLLBACK_CLAIM_UNRESOLVED` | Volume admission is unverified. |

Deletion finalizers, storage reclamation, backups and external reconciliation remain unverified. StatefulSet-generated claims have a [separate retention check](#statefulset-updates). `storage.continuity` still reports a removed mount even if Helm retains the claim.

#### Hook inputs

[Helm executes pre-rollback hooks from the target](https://github.com/helm/helm/blob/v4.3.3/pkg/action/rollback.go#L213-L228) before updating ordinary resources. `helm.rollback` resolves required Secret and ConfigMap references for each target pre-rollback Job. The upgraded revision supplies the starting state. Optional references are excluded.

- `ROLLBACK_HOOK_READY` requires an available ordinary input and key or an earlier target hook that supplies them. The [pre-upgrade ordering rules](#hook-dependencies-and-selectors) also apply here.
- `ROLLBACK_HOOK_BLOCKED` identifies an earlier provider missing the required key or a required input supplied too late by the target.
- `ROLLBACK_HOOK_UNRESOLVED` covers external resources, ambiguous hook lifetimes, retained resources with uncertain state and unresolved order.

The check does not run Job code, inspect Secret content or verify rollback hook images.

#### Restoring configuration

`config.rollback` checks ordinary ConfigMaps and Secrets present in both renders with a required reference from an ordinary workload. It compares immutability settings and information already available for each object. ConfigMap changes compare rendered entries. Secret changes compare key sets only. Unchanged settings with no observable entry changes emit no result.

- `ROLLBACK_CONFIG_FROZEN` means the upgraded resource is [immutable](https://kubernetes.io/docs/concepts/configuration/configmap/#configmap-immutable) and restoration requires changing entries or explicitly clearing the flag. The same [restriction applies to Secrets](https://kubernetes.io/docs/concepts/configuration/secret/#immutable-secrets).
- `ROLLBACK_CONFIG_MUTABLE` covers the absence of an immutability barrier. Consumers may still need restarting.
- `ROLLBACK_CONFIG_UNRESOLVED` covers unsupported flags and an omitted target flag with no observable entry change. Changes to Secret values under unchanged keys are outside coverage.

#### Persistent data formats

`data.rollback` uses the profile's [dataFormats](inputs.md#target-profile) entries. A declaration applies when the subject is present in either ordinary release. The checker requires an independent baseline image snapshot, both exact image index digests with unambiguous platform selections, unchanged image and volume admission, the same PVC and resolved subpath at the declared mount, and a writable candidate mount. Missing evidence gives `ROLLBACK_FORMAT_UNRESOLVED`.

`ROLLBACK_FORMAT_READABLE` means the declared old reader accepts the candidate's written format. An unsupported written format fails with `ROLLBACK_FORMAT_INCOMPATIBLE`. This is conditional on the supplied writer behavior. The checker cannot discover external databases, infer migrations, establish transaction consistency or verify a restore. See the [rollback lab](../testing/lab.md#rollback-recovery) for a synthetic example of a restored image with unreadable data.
