# MVP

The MVP predicts published upgrade failures from release artifacts, before rollout. This page defines its scope, contracts, tasks and acceptance criteria.

| Part | Status |
|---|---|
| Command, comparison, reports, `kubelet.nonroot` and `oci.platform` | Implemented |
| `storage.continuity` | Implemented. See [storage continuity](#storage-continuity). |
| [Plain files](#plain-files) as input | Implemented. The [trial](background/plain-trial.md) passed. |
| [Image data](#image-data) for plain files | Implemented. The [original trial](background/image-trial.md) had one wrong storage failure. The [33-pair repeat](testing/upgrade-trial.md#recorded-33-pair-repeat) passed its review. |
| [Upgrade checks](#upgrade-checks) | Implemented. [Artifact trial](testing/upgrade-trial.md) and [27 synthetic ARM64 runtime cases](testing/lab.md#recorded-stateful-run) completed. |
| [Rollback safety](#rollback-safety) | Implemented. [Eight ARM64 recovery cases](testing/lab.md#rollback-recovery) recorded. |
| [Forward data compatibility](#forward-data-compatibility) | Implemented. [Six PostgreSQL transitions](testing/accuracy.md#observed-results-with-declarations) recorded with declared formats. |
| [Database schema migrations](#database-schema-migrations) | Implemented. [PostgreSQL reader observations](testing/accuracy.md#schema-evidence-follow-up) recorded for a rename and an additive change. |
| [Volume permissions](#volume-permissions) | Implemented. [Nine remount predictions](testing/accuracy.md#repeat-with-permission-declarations) verified on ARM64. |
| [Upgrade accuracy](testing/accuracy.md) | Evaluator 0.9.0 measured on 13 public incident reductions and six PostgreSQL transitions. |
| Lab harness | Implemented. One [non-root run](testing/lab.md#recorded-run) and one [storage run](testing/lab.md#recorded-storage-run) recorded. |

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
- The cases run on a `linux/arm64` and a `linux/amd64` profile with identical outcomes and exit codes. The lab covers ARM64 only.
- The values are set through `securityContext` in the chart, which applies to the container.

## Scope

| Included | Excluded |
|---|---|
| `kubelet.nonroot`, `oci.platform` and `storage.continuity`, plus [upgrade checks](#upgrade-checks) | Other checks |
| Baseline and candidate comparison | Stored reports as baselines |
| Release directories and [plain files](#plain-files) | Chart rendering and standard input |
| [Image data](#image-data) from public registries, collected by a separate program | Private registries and network access of the checker |
| Pod, Deployment, StatefulSet, DaemonSet, Job and CronJob | Custom resource interpretation |
| Regular and init containers | Injected and ephemeral containers |
| One required Linux pool, amd64 or arm64 | Multiple pools and scheduling |
| Image indexes, manifests and the user and volume declarations in image configs | Layers and passwd files |
| Kubelet 1.37 with containerd for `kubelet.nonroot` | Other kubelet versions and runtimes |
| Terminal, JSON and Markdown reports, [advisory CI examples](ci.md) | Exceptions, contracts and external packs |
| Claims mounted by regular containers, for `storage.continuity` | Other volume types and the content of volumes |
| Embedded Rego v2 rules | Additional policy engines |

`oci.platform` remains in the checker with its [decision table](spec/checks.md#platform-decision-table) and rule tests. Its predictions are not confirmed on clusters and are not part of the exit criteria.

A `kubelet.nonroot` pass means that the kubelet non-root check accepts the container. It does not predict that the process starts or becomes ready.

## Command

```sh
kubepact check <candidate-dir|file> --baseline <dir|file> --profile <file> \
  [--namespace <name>] [--images <dir>] [--upgrade] [--baseline-images <dir>] [--format terminal|json|markdown] [--as-of <UTC time>] [--strict]
```

- `--profile` is required. `--baseline` is optional. Without it, the report contains no changes.
- A supplied baseline with no rendered objects exits 3. A release with objects and no applicable baseline workloads records `baselineHasNoApplicableWorkloads` and prevents strict exit 0.
- An unsupported option or value exits 3. An empty `--baseline` value is unsupported, so an unset CI variable cannot silently disable the comparison.
- `--as-of` takes an RFC 3339 time ending in `Z`. The default is the start time in whole seconds.
- Exit 3 leaves stdout empty in all formats and prints one error on stderr. A failed run may not know the release or profile identity that a report requires.
- The candidate and the baseline are each a release directory or a [plain file](#plain-files). `--namespace` and [`--images`](#images-in-the-checker) apply only to plain files.
- A release directory contains `release.json`, `rendered.yaml`, the index files and optional image blobs. [Inputs](spec/inputs.md#release-manifest) defines the format.
- Artifact collection happens before the check, outside the checker. The fixtures use a script. A separate program collects [image data](#image-data) for plain files.

## Plain files

The candidate and the baseline can each be one YAML file with rendered objects in place of a release directory. [Inputs](spec/inputs.md#plain-rendered-file) shows how Helm produces the files.

```sh
kubepact check new.yaml --baseline old.yaml --namespace apps --profile site.json
```

- A plain file supplies no image evidence. The option [`--images`](#images-in-the-checker) adds it. A file and a release directory can be combined.
- The release ID and the origin of its facts use the base name of the file. The report contains no hash of the file, because the file can contain Secret values.
- `--namespace` applies to workloads of plain files that set no namespace. It corresponds to `namespace` in `release.json`. Without the option, such a workload exits 3 with an error that names the option.
- `--namespace` takes a valid Kubernetes namespace name. Any other value, an empty value and the option without a plain file exit 3.
- An input that is neither a directory nor a regular file exits 3. Standard input and pipes are not read.
- The [input limits](testing/performance.md#input-limits) apply. The behavior of release directories does not change.

### Results without image evidence

| Check | Result |
|---|---|
| `storage.continuity` | Complete. It needs only manifests and the profile. |
| `kubelet.nonroot` | The same as with image evidence when rows 1–8 of the [decision table](#decision-table) decide, for example through `runAsUser`. Otherwise unknown with `IMAGE_CONFIG_MISSING`. |
| `oci.platform` | Unknown with `INDEX_MISSING`, unless an earlier row of its [decision table](spec/checks.md#platform-decision-table) applies |

Strict mode never returns 0 for a plain file without image evidence, because required evidence is missing.

### Missing indexes in the terminal report

Without image evidence, `oci.platform` is unknown for almost every container. One summary replaces the blocks that would state only the missing index. For `nexus3` it replaces 7 of 15 blocks:

```text
Missing evidence
  oci.platform   5 results unknown, no image index
       Impact         Platform support is unknown without the image index.
       Action         Supply the index for the exact image reference and target platform.
```

- An `oci.platform` block is omitted when its result is unknown with `INDEX_MISSING` or `INDEX_UNSUPPORTED` in every release that contains the container.
- The block remains when one of the two releases has any other result, so lost coverage stays visible.
- The number counts the omitted results of the candidate. The line is absent when there are none.
- The rule also applies to release directories. Counts, exit codes and the JSON report do not change.

### Trial

The trial runs the checker on published charts through plain files. These rules were fixed before any chart was rendered. The [result](background/plain-trial.md) is recorded separately.

- Source: the [list](background/data-scan.md#selection) of the data survival scan, read from position 191. Charts that the scan read and charts used in fixtures or lab runs are skipped.
- Sample: the first 10 charts that render both versions with default values, at most 2 from one repository. Once 5 charts without a claim in a regular container are included, further ones are skipped. Each skipped chart is recorded with a reason.
- Versions: the newest stable version and the last version of the previous major version, or the newest version at least 180 days older when there is none.
- Review: every failed or changed result is compared with the manifests by hand.

The trial passes when both conditions hold:

1. Every pair produces a report. An exit code of 3 for a file that Helm rendered is a defect of the reader.
2. No reviewed result is a wrong pass or a wrong failure.

Unclear report blocks are recorded and do not decide the trial. Results that are unknown for lack of image evidence are counted. The count informs a later decision about collecting image data. The trial predicts nothing about a cluster and does not count toward the usefulness gate.

## Image data

Status: implemented. The [trial](background/image-trial.md) did not pass. A separate program collects the image data that plain files lack. The checker reads the result and stays offline.

```sh
kubepact-images --profile site.json --out images new.yaml old.yaml
kubepact check new.yaml --baseline old.yaml --namespace apps \
  --images images --profile site.json
```

### Image collection

```sh
kubepact-images --list <file>...
kubepact-images --profile <file> --out <new-dir> <file>...
```

- `--list` uses the same parser, prints sorted unique references and makes no requests. Invalid references are redacted.
- Every file is a [plain file](#plain-files). The program reads the image references of all containers and init containers of the supported workload kinds. It needs no namespace.
- For each reference it requests the index or manifest, the manifest for the platform of the profile, and the image config. It requests no layers.
- All content is verified against its digest. The digest of a tag is computed from the content that the registry returns.
- Access is anonymous and uses direct HTTPS on port 443. The [network controls](spec/security.md#image-collection) also cover token services and redirects. The program reads no registry credentials, so a private image stays without data.
- `--out` names a directory that does not exist. It appears only when it is complete and is readable only by its owner.
- The files of an image are written only when all of them were received and verified. Otherwise the image has no data, and the checker reports missing evidence. For valid references the collector also records the failed stage, platform and reason in the optional `failures` array of `images.json`.
- An index without an entry for the platform is data. The checker has results for it.
- stdout states how many images have data. stderr names each image without data and its reason.
- Failed requests are not repeated. All requests for one image together can take 2 minutes.

| Reason | Cause |
|---|---|
| `not found` | The requested resource returned HTTP 404. The failed stage identifies the resource. |
| `access denied` | The registry or its token service refuses anonymous access. Docker Hub gives this answer for repositories that do not exist. |
| `rate limited` | The registry or its token service limits the requests. |
| `unreachable` | Failed connection, timeout, redirect away from HTTPS or an unexpected HTTP status |
| `unsupported` | Invalid image reference, digest other than SHA-256, or content that is neither an index nor an image manifest |
| `invalid content` | Digest mismatch, malformed content or more than 32 MiB for one image |

| Exit code | Meaning |
|---|---|
| 0 | Every image has data |
| 2 | The directory is written, and at least one image has no data |
| 3 | Invalid option, unreadable input, failed write or interruption. No directory is written. |

### Images in the checker

- `--images` names a directory in the [image directory format](spec/inputs.md#image-directory). It applies to plain files only. An empty value and the option without a plain file exit 3.
- By default the candidate and the baseline share the directory, so a tag has the same digest in both. An image that was published again under the same tag between the two releases is not visible. The report lists `tagsResolveToSuppliedDigests`.
- A reference that the directory does not contain is missing evidence. References that no file uses are ignored.
- Show recorded collection failures for the matching platform and exact image spelling under `coverage.collectionFailures` and in the terminal. Keep the source directory role and the affected candidate, baseline and rollback subjects separate. Omit diagnostics when unavailable.
- Anonymous responses describe the collection attempt only. They cannot establish the cluster's pull permissions or current registry state. They leave existing check decisions, counts and enforcement unchanged. Invalid failure metadata, duplicate references and success/failure conflicts exit 3.
- A malformed directory or a digest mismatch exits 3. Each matching platform descriptor requires a manifest media type, a positive integral size and a SHA-256 digest, even without blobs. A supplied manifest must match its declared size.
- With complete image data, a plain file gives the same results as a release directory with the same objects and images.

### Single-image manifests

Some references lead to a single manifest and not to an index. On 2026-12-30 this was the case for 31 of the 133 reachable images of the [plain file trial](background/plain-trial.md) and the [known failures](background/known-failures.md).

- `kubelet.nonroot` uses the config of the manifest in rows 9 and 11–14 of the [decision table](#decision-table). For a manifest that is referenced directly, containerd [does not compare platforms](https://github.com/containerd/containerd/blob/v2.1.0/core/images/image.go#L153).
- `oci.platform` stays unknown with `INDEX_UNSUPPORTED`.
- An unsupported media type of the config gives `IMAGE_UNSELECTED`, as for a manifest inside an index.
- The [line for missing indexes](#missing-indexes-in-the-terminal-report) also covers `INDEX_UNSUPPORTED`.
- The same rules apply to release directories.

### Repeated keys

A chart can render an object that contains the same key twice. Helm `4.3.3` uses the last value, which was verified offline. The checker does the same.

- In rendered YAML, the last value of a repeated key applies. A repeated block replaces the earlier block as a whole.
- The report lists the assumption `repeatedKeysUseLastValue` when a release contains a repeated key. A tool other than Helm can behave differently.
- Keys are compared by their text, so a quoted and an unquoted spelling are equal. A repeated merge key (`<<`) or a repeated key that is not a scalar is invalid YAML and exits 3.
- `release.json`, the profile, `images.json` and image data refuse repeated keys.

### Trial with image data

These rules were fixed before the collection. The [result](background/image-trial.md) is recorded separately. The trial collects image data and runs the checker on:

1. the 10 charts of the plain file trial
2. the next 10 charts of the same [list](background/data-scan.md#selection) from position 208, selected by the same [rules](#trial) without the condition on claims
3. the 13 [known failures](background/known-failures.md)

It passes when all of the following hold:

1. Every image has data or a stated reason, and no file that Helm rendered exits 3.
2. in-falcone and octopus-argocd-gateway-chart fail for the containers named in their reports.
3. No failed result is wrong. The image user behind each failure is read with a separate script.

The results of the third group are known in advance, so they confirm the program and not the check. The number of `kubelet.nonroot` results that image data decides is recorded. The trial runs nothing on a cluster.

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

- Hook names are compared as Helm compares them: surrounding spaces and letter case are ignored, and `test-success` is the same hook as `test`. This applies to every check and to the unassessed images. The fact value is `test` for both names.
- A container value of `runAsNonRoot` or `runAsUser` overrides the Pod value. The two fields are resolved independently.
- The image user is the part of `config.User` before the first colon. It is a name when it does not parse as a 64-bit integer. The group is ignored.
- `runAsNonRoot` that is not a boolean, or `runAsUser` that is not an integer from 0 to 2147483647, is a tool error.
- An index entry matches when its OS and architecture equal the pool and its variant is absent or the default of the [platform check](spec/checks.md#platform-decision-table).
- Row 10 covers an index without a match, several matching entries with different digests, an entry without a platform, an entry with another variant of the pool architecture and a matching entry that is not an image manifest. It also covers a manifest whose config has an unsupported media type. A [single-image manifest](#single-image-manifests) needs no selection.
- Go resolves rows 1–5 and 8–10. Rego decides rows 6, 7 and 11–14.

The rows follow the [kubelet check](https://github.com/kubernetes/kubernetes/blob/v1.37.0/pkg/kubelet/kuberuntime/security_context_others.go) and the [containerd image status](https://github.com/containerd/containerd/blob/v2.1.0/internal/cri/server/images/image_status.go). The kubelet treats an image without a user as root.

## Storage continuity

`storage.continuity` answers one question for each persistent path of the baseline: does the application still find the same folder on the same claim after the upgrade?

It compares the two releases directly. It needs only their manifests and the profile. Without a baseline it produces no results.

| Term | Meaning |
|---|---|
| Claim | A PersistentVolumeClaim, identified by namespace and name. A StatefulSet template uses its start ordinal and replica count. Partial overlap and scaled-to-zero templates yield unknown. |
| Folder | The part of the claim that a mount exposes: its `subPath`, or `/` when unset |
| Persistent path | The mount path of a claim in a regular container of the baseline |
| Found folder | The claim and folder that a path leads to in a container. The deepest mount that contains the path decides. A path below that mount adds the remaining directories to the folder. |

Mounts of init containers are ignored in both releases. Zero replicas or partial ordinal overlap yield `STORAGE_ORDINALS_UNRESOLVED` after the admission and folder checks. The report lists overlapping candidate claims in `#overlap` when present. Containers of a candidate object whose only Helm hook is `test` are ignored as well. A StatefulSet claim template replaces a Pod volume with the same name.

### Storage decision table

Rows are evaluated in order for each baseline container and persistent path. The first match applies.

| # | Condition | Result | Reason code |
|---|---|---|---|
| 1 | Baseline object has the Helm hook `test` as its only hook | inapplicable | `HELM_TEST_HOOK` |
| 2 | Profile does not list `volumes` in `admissionUnchanged` | unknown | `ADMISSION_UNRESOLVED` |
| 3 | Baseline mount uses `subPathExpr` | unknown | `STORAGE_FOLDER_UNRESOLVED` |
| 4 | The same container finds the same folder of the claim at the path | pass | `STORAGE_KEPT` |
| 5 | The container does not exist in the candidate, and another container finds the same folder of the claim at the path | unknown | `STORAGE_PATH_CHANGED` |
| 6 | The candidate mounts the same folder of the claim at another path or in another container, or it mounts a [parent folder](#mounted-parent-folders) | unknown | `STORAGE_PATH_CHANGED` |
| 7 | The candidate mounts the claim with `subPathExpr` | unknown | `STORAGE_FOLDER_UNRESOLVED` |
| 8 | The candidate mounts the claim, but not the folder | fail | `STORAGE_FOLDER_CHANGED` |
| 9 | The candidate does not mount the claim | fail | `STORAGE_UNUSED` |

- "The same container" has the same subject: namespace, workload kind and name, and container name.
- `volumes` in `admissionUnchanged` states that admission changes no Pod volume, claim template or volume mount.
- Row 6 is unknown because the application setting for its data directory decides whether the data is found.
- A profile without `volumes` gives one unknown result per persistent path. Strict mode then returns 2 unless a result fails.
- Go resolves rows 1–3 and the found folders. Rego decides rows 4–9.

### Mounted parent folders

A mount of a parent folder also exposes the old folder, below another path. `/` is the parent of every other folder.

| Candidate | Result |
|---|---|
| The parent folder is mounted, and the application does not find the claim at the persistent path | Row 6 applies, for example `/data` at `/var/lib/ldap` in the baseline and `/` at `/bitnami/openldap` in the candidate. |
| The application finds the claim at the persistent path, but another folder of it | Row 6 does not apply because of a parent folder. Row 8 fails, for example when a chart removes `subPath` and keeps the path. |

"The application" is the same container, or any container when the baseline container does not exist in the candidate.

### Storage cases

The baseline and candidate are rendered from published charts with the listed values. The expected results were derived from the manifests before the check existed.

| Case | Chart | Values | Container and path | Result | Reason code | Exit codes |
|---|---|---|---|---|---|---|
| `mail` | `3.6.1` to `5.2.1` | Defaults | `mail`, `/var/spool/postfix` | fail | `STORAGE_FOLDER_CHANGED` | 1 / 1 |
| `uptime-kuma` | `3.0.0` to `4.0.0` | `mariadb.enabled=true` | `mariadb`, `/bitnami/mariadb` | fail | `STORAGE_UNUSED` | 1 / 1 |
| | | | `uptime-kuma`, `/app/data` | pass | `STORAGE_KEPT` | |
| `nexus3` | `4.45.1` to `5.28.0` | `persistence.enabled=true` | `nexus3`, `/nexus-data` | fail | `STORAGE_UNUSED` | 1 / 1 |
| `pgadmin4` | `1.62.0` to `1.72.0` | Defaults | `pgadmin4`, `/var/lib/pgadmin` | pass | `STORAGE_KEPT` | 0 / 2 |
| `mail-withheld` | As `mail`, profile without `volumes` | Defaults | `mail`, `/var/spool/postfix` | unknown | `ADMISSION_UNRESOLVED` | 0 / 2 |

- Exit codes are ordered as default and strict. The cases supply no image evidence, so `oci.platform` is unknown and strict mode never returns 0.
- Before this check, KubePact exits 0 for `mail`, `uptime-kuma` and `nexus3`.
- Rows 1, 3, 5, 6 and 7 are tested with small inline releases.

### Storage results

- The key uses the baseline container as subject, `_` as pool and the persistent path as requirement.
- Each result is already a comparison. It appears in `results` and never in `changes`.
- A result cites only the facts that decide it:

  | Fact | Type | Rows | State |
  |---|---|---|---|
  | `baseline/<subject>#helm.hook` | string | 1 | `known` |
  | `profile#admissionUnchanged` | string list | 2 | `known`, or `missing` when the profile omits the list |
  | `baseline/<subject>#storage[<path>].claim` | string | 3–9 | `known` |
  | `baseline/<subject>#storage[<path>].folder` | string | 3–9 | `unsupported` in row 3, otherwise `known` |
  | `candidate/<subject>#present` | boolean | 4–9 | `known` |
  | `candidate/<namespace>/<claim>#mounts` | string list | 4–9 | `known`, or `absent` when no container mounts the claim |
  | `candidate/<namespace>/<claim>#found[<path>]` | string list | 4–9 | `known`, or `absent` when no container finds the claim at the path |

- An entry in `mounts` or `found` is `<container> <path> <folder>`, where the container is the subject. A folder set by `subPathExpr` is written `subPathExpr`. A space in the path or folder is written `%20` and `%` is written `%25`. The terminal block shows the path, the baseline claim and folder, and the mounts of that claim in the candidate:

```text
FAIL   storage.continuity   apps/StatefulSet/app-mail/app/mail
       fail            STORAGE_FOLDER_CHANGED

       Path           /var/spool/postfix
       Baseline       claim app-mail-app-mail-0
                      folder /
       Candidate      apps/StatefulSet/app-mail/app/mail
                      /var/spool/postfix, folder /spool
       Impact         The claim is mounted but the previous folder may be inaccessible.
       Action         Preserve the original folder or verify a migration to the new subpath.
```

A block appears for each failed or unknown result. Passes and inapplicable results appear only in the counts. The second line shows only the outcome and the reason code. `Path` is the requirement of the key.

- A folder set by `subPathExpr` is shown as `folder set by subPathExpr`, in the baseline and in the candidate.
- When no container mounts the claim, the candidate entry is `claim not mounted`.
- The `Baseline` and `Candidate` entries are omitted when the result cites no claim or mounts, as with `ADMISSION_UNRESOLVED`. `STORAGE_FOLDER_UNRESOLVED` for a baseline `subPathExpr` has no `Candidate` entry.
- The report lists `admissionUnchanged:volumes` among the assumptions when the profile lists `volumes`.

### Storage limits

- A failure means that the candidate no longer mounts the earlier folder. It does not mean that the data is deleted or that it matters. The check cannot tell a cache from a database.
- In the [scan](background/data-scan.md#result) of 50 charts, the table fails 6 charts and 4 of them had a real finding. It returns unknown for one more.
- Not covered: volumes other than claims, raw block devices, claims mounted by Pods that an operator creates, new mounts below a persistent path, application-specific data locations outside the upgrade checks, and claims that Helm deletes.
- A parent mounted elsewhere or another consumer retaining a folder cannot establish application continuity. Both cases return unknown.

## Unassessed images

Operators can start Pods with images that no Pod template in the chart contains. The checker reports these references without a verdict. The Dex chart has none.

| Location | Example |
|---|---|
| Unsupported kind with a valid reference in `spec.image`, `spec.containers[].image` or `spec.initContainers[].image` | `Widget` with `spec.image` |
| Container argument whose value is an image reference | `--reloader=example.invalid/app/reloader:1` |

An argument value is the whole argument or the part after its last `=`. It is an image reference if it has a registry host, repository and tag or digest. A registry host contains a dot or port, or is `localhost`. The report contains only the matched reference, never the full argument.

Each entry has a `subject`, a `location` and a `reference`:

| Source | `subject` | `location` |
|---|---|---|
| Container argument | Container subject, such as `prod/Deployment/gateway/app/api` | `args` |
| Custom resource or unsupported kind | `namespace/Kind.group/name`, such as `prod/Widget.example.invalid/w` | Field path, such as `spec.image` |

- Other image strings and all image strings in kinds whose names contain `secret` produce one opaque `spec.redacted.image` entry. Arbitrary field paths and values are discarded. Test-only hooks are omitted.
- The namespace is `_` when the manifest omits it. The render does not show whether the resource is cluster-scoped.
- The group of a core kind is `core`, such as `prod/ReplicationController.core/web`.
- Arguments of workloads with the Helm hook `test` as their only hook are not reported.
- An image split across fields, such as `repository` and `tag`, is not reported. Each custom resource combines such fields in its own way.
- The three-part form is valid only in `unassessed`, never in a result key.

## Report

### Terminal

```text
FAIL   kubelet.nonroot   dex/Deployment/dex/app/dex
       pass → fail    pool=general   IMAGE_USER_NAMED

       Required       non-root user
       Baseline       ghcr.io/dexidp/dex:v2.44.0
                      image user 1001:1001
       Candidate      ghcr.io/dexidp/dex:v2.45.1
                      image user dex:dex
       Impact         The kubelet cannot verify a named image user under runAsNonRoot.
       Action         Verify the application's numeric UID and permissions, then set runAsUser.
```

The `oci.platform` block has the same layout, with the pool platform, such as `linux/arm64`, after `Required` and the index platforms, such as `linux/amd64, linux/arm64`, under each image.

An effective `runAsUser` replaces the image user line, such as `runAsUser 1001`. When the check does not apply, the line shows `runAsNonRoot false` or `runAsNonRoot not set`.

- One block appears for each failed, unknown or changed result, except for [missing indexes](#missing-indexes-in-the-terminal-report) and repeated `CONFIG_UNRESOLVED` results for the same namespaced ConfigMap. The latter share one block with counts and up to three example consumers. Unchanged passes and exclusions appear only in the counts.
- A failure or warning ends with `Impact` and `Action`. Grouped warnings share one explanation. Guidance is fixed text selected by reason code. It leaves facts, verdicts, JSON and enforcement unchanged.
- The label is `FAIL`, `WARN` for unknown, `PASS`, `SKIP` for inapplicable or `GONE` for a container absent from the candidate.
- Without a baseline, the second line shows only the current outcome and the `Baseline` entry is omitted.
- After the blocks, the report lists the [checks](#checks-in-the-terminal-report), the missing evidence, any [image collection diagnostics](spec/reporting.md#image-collection-diagnostics), the unassessed images, the assumptions, the compared releases with the profile, the counts and the exit code.
- Control characters from the inputs are replaced, so a release cannot alter the terminal.

### Checks in the terminal report

One section states what was checked, also when the report has no block:

```text
Checks
  kubelet.nonroot      4 containers, pass 2, inapplicable 2
  oci.platform         4 containers, unknown 4
  storage.continuity   4 paths, pass 4
```

- The three checks always appear in this order. The section follows the last block.
- The first number counts the results of the check in `results`: containers of the candidate, or persistent paths of the baseline for `storage.continuity`. One result is written `1 container` or `1 path`.
- The outcomes follow in the order of the counts line: pass, fail, unknown, blocked, inapplicable. Outcomes without a result are omitted.
- A check without results states the reason in place of the numbers:

  | Check | Condition | Text |
  |---|---|---|
  | `kubelet.nonroot`, `oci.platform` | The candidate has no container | `no containers` |
  | `storage.continuity` | No baseline is given | `not checked, no baseline` |
  | `storage.continuity` | The baseline mounts no claim in a regular container | `no persistent paths in the baseline` |

- The JSON report does not contain the section. Its results and coverage hold the same data.

### Markdown

`--format markdown` prints a [review summary](spec/reporting.md#review-summary) with counts, the exit code, grouped failures and warnings, impact and action. Each group shows up to three examples. Terminal and JSON remain the detailed formats. Output selection does not change enforcement.

### JSON

The example shows the `kubelet.nonroot` result of the `broken` case for one container. Angle brackets mark values computed by the run.

```json
{
  "apiVersion": "kubepact.dev/v1alpha1",
  "run": {
    "evaluatorID": "<evaluator>",
    "releaseID": "0.25.2",
    "baselineID": "0.24.1",
    "profileID": "lab-arm64",
    "profileRevision": "1",
    "asOf": "2026-12-29T12:00:00Z",
    "policyID": "builtin",
    "assumptions": [
      "admissionUnchanged:image",
      "admissionUnchanged:securityContext",
      "tagsResolveToSuppliedDigests"
    ]
  },
  "facts": [
    {
      "id": "baseline/dex/Deployment/dex/app/dex#image.user",
      "type": "string",
      "state": "known",
      "value": "1001:1001",
      "origin": "sha256:a967bd4f383d97fd4a0d83a9b4c2ada31284b473b7f44ea5de4db27f80c02650"
    },
    {
      "id": "baseline/dex/Deployment/dex/app/dex#securityContext.runAsNonRoot",
      "type": "boolean",
      "state": "known",
      "value": true,
      "origin": "rendered.yaml#dex/Deployment/dex"
    },
    {
      "id": "baseline/dex/Deployment/dex/app/dex#securityContext.runAsUser",
      "type": "integer",
      "state": "absent",
      "origin": "rendered.yaml#dex/Deployment/dex"
    },
    {
      "id": "candidate/dex/Deployment/dex/app/dex#image.user",
      "type": "string",
      "state": "known",
      "value": "dex:dex",
      "origin": "sha256:b79cf220951b3851b322a85ac9eeacdc38cfcca49dbe3cdbc55d2b2020f35feb"
    },
    {
      "id": "candidate/dex/Deployment/dex/app/dex#securityContext.runAsNonRoot",
      "type": "boolean",
      "state": "known",
      "value": true,
      "origin": "rendered.yaml#dex/Deployment/dex"
    },
    {
      "id": "candidate/dex/Deployment/dex/app/dex#securityContext.runAsUser",
      "type": "integer",
      "state": "absent",
      "origin": "rendered.yaml#dex/Deployment/dex"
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
        "subject": "dex/Deployment/dex/app/dex",
        "pool": "general",
        "assertion": "kubelet.nonroot",
        "requirement": "_"
      },
      "disposition": "evaluated",
      "verdict": "fail",
      "reasonCode": "IMAGE_USER_NAMED",
      "evidenceRefs": [
        "candidate/dex/Deployment/dex/app/dex#image.user",
        "candidate/dex/Deployment/dex/app/dex#securityContext.runAsNonRoot",
        "candidate/dex/Deployment/dex/app/dex#securityContext.runAsUser",
        "pool/general#platform"
      ],
      "blockingPrerequisites": []
    }
  ],
  "changes": [
    {
      "key": {
        "subject": "dex/Deployment/dex/app/dex",
        "pool": "general",
        "assertion": "kubelet.nonroot",
        "requirement": "_"
      },
      "from": "pass",
      "to": "fail",
      "evidenceRefs": [
        "baseline/dex/Deployment/dex/app/dex#image.user",
        "baseline/dex/Deployment/dex/app/dex#securityContext.runAsNonRoot",
        "baseline/dex/Deployment/dex/app/dex#securityContext.runAsUser",
        "candidate/dex/Deployment/dex/app/dex#image.user",
        "candidate/dex/Deployment/dex/app/dex#securityContext.runAsNonRoot",
        "candidate/dex/Deployment/dex/app/dex#securityContext.runAsUser"
      ]
    }
  ],
  "coverage": {
    "pass": 0, "fail": 1, "unknown": 0, "blocked": 0, "inapplicable": 0,
    "unassessed": []
  },
  "gate": {"strict": false, "exitCode": 1},
  "errors": []
}
```

- `verdict` is present only when the disposition is `evaluated`. `value` is present only when the fact is `known`.
- `results` describes the candidate. `changes` lists every key whose outcome differs from the baseline. [Storage results](#storage-results) are the exception.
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
| `cmd/kubepact-images` | Command for [image data](#image-data) |
| `internal/registry` | Registry requests, imported only by `cmd/kubepact-images` |
| `internal/model` | Fact, subject, key, result and report types |
| `internal/input` | Release, profile, manifest and index readers |
| `internal/imageref` | Offline parsing and display of image references |
| `internal/resolve` | Upgrade evidence, image platforms, image users, security contexts, storage locations, unassessed images and fact states |
| `internal/policy` | Embedded Rego and response validation |
| `internal/compare` | Baseline and candidate matching |
| `internal/report` | Coverage, gate, terminal and JSON output |
| `lab` | `collect.sh` for artifact collection, `run.sh` and `storage.sh` for the VM harnesses and `vf.nix` for their VMs, never imported by the checker |
| `schemas` | JSON schemas for release, profile and report |
| `lab/results` | Predictions and observations of recorded lab runs |
| `testdata/nonroot` | Dex releases, profiles and expected outcomes for the acceptance cases |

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

### Storage fixtures

| Path in `testdata/storage` | Contents |
|---|---|
| `cases.json` | Inputs, exit codes and the expected outcome of `storage.continuity` per case |
| `profiles/` | `arm64.json` lists `image`, `securityContext` and `volumes` in `admissionUnchanged`. `arm64-withheld.json` omits `volumes`. |
| `releases/` | Two versions each of `mail`, `uptime-kuma`, `nexus3` and `pgadmin4`, named `<chart>-<version>` |
| `reports/` | Expected JSON and terminal reports per case, in default mode at `2026-12-29T12:00:00Z` |

- Each release directory contains only `release.json` and `rendered.yaml`. It has no indexes and no blobs.
- Charts are rendered with release name `app`, namespace `apps` and the values in the [storage cases](#storage-cases).
- The `mail` charts write the render time into the annotation `date/deploy-date`. The collection script replaces that value with `2026-12-29`.
- `uptime-kuma` `3.0.0` sets the MariaDB passwords to `KUBEPACT_SECRET_MARKER`. They are synthetic.
- Secret values in the renders are replaced with the base64 form of `KUBEPACT_SECRET_MARKER`.
- `cases.json` was written from the manifests and the decision table before the check existed. A disagreement requires investigation, not regeneration.

### Collection

- `sh lab/collect.sh` regenerates the `releases/` directories of `testdata/nonroot` and `testdata/storage`. It requires Helm, curl, jq and network access.
- `lab/collect.lock` pins chart archives and indexes by digest. Manifests and configs are verified against the digests that reference them. A mismatch or any other failure stops the script and preserves the existing output of both sets.

Other behaviors, such as several workload kinds, init containers and unassessed images, are tested with small releases that the tests write inline.

## Tasks

Tasks are sequential. Each ends with passing tests.

Tasks 1–7 are done. They delivered the command, the comparison, the reports, `oci.platform` and the boundary tests.

8. **Fixtures.** Done. Extend `lab/collect.sh`, collect the Dex releases and write `testdata/nonroot/cases.json`. No checker code changes.
9. **Readers.** Done. Read the security context fields and the [image blobs](spec/inputs.md#image-blobs). Extend the release schema. A digest mismatch, malformed blob or invalid field exits 3.
10. **Resolver.** Done. Produce the security context and image user facts, with boolean and integer fact types. Cover rows 1–5 and 8–10, every supported workload kind and init containers.
11. **Rule and reports.** Done. Add the Rego rule for rows 6, 7 and 11–14, and the terminal block. Match every outcome and exit code in `testdata/nonroot/cases.json`. Add the expected reports.
12. **Cleanup.** Done. Move the remaining tests to the non-root cases or inline inputs. Then remove the old platform fixtures, their part of `lab/collect.sh` and the platform cases in the docs. `oci.platform` and its rule tests stay. Coverage does not drop.
13. **Boundaries.** Done. Run the boundary tests on the non-root cases. Automate exit 3 for a corrupted image blob.
14. **Lab.** Done. Run the [lab protocol](testing/lab.md) on ARM64.

Tasks 15–20 add `storage.continuity`:

15. **Scope.** Done. Define the [decision table](#storage-decision-table), the cases, the results and the limits.
16. **Storage fixtures.** Done. Extend `lab/collect.sh`, render the charts and write `testdata/storage/cases.json`. No checker code changes.
17. **Storage reader.** Done. Read claims, claim templates and volume mounts, including `subPath` and `subPathExpr`. An invalid field exits 3.
18. **Storage rule.** Done. Produce the facts, add the Rego rule and evaluate the pair of releases. Cover every row and every supported workload kind.
19. **Storage reports.** Done. Add the terminal block, extend the report schema and match every case. Add the expected reports. Repeat the boundary tests on the storage cases.
20. **Storage lab.** Done. Record predictions for `nexus3` and `pgadmin4`, then perform both upgrades in fresh VMs with the [storage protocol](testing/lab.md#storage-protocol).

Tasks 21–24 add [plain files](#plain-files):

21. **Plain file scope.** Done. Define the input form, the results without image evidence, the report change and the trial.
22. **Plain file input.** Done. Accept a YAML file as candidate and as baseline, and add `--namespace`. A plain file gives the same results as a release directory with the same objects and no images. Cover the combination of both forms, a missing namespace, invalid options and invalid files. Repeat the boundary tests with plain files.
23. **Missing indexes.** Done. Replace the blocks with one line. Update the expected terminal reports of the storage cases. The JSON reports do not change.
24. **Trial.** Done. Run the [trial](#trial) and record the result.

Tasks 25 and 26 resolve two [open points](background/plain-trial.md#open-points) of the trial:

25. **Test hooks.** Done. Compare hook names as Helm does. The evaluator version changes, because the same input can give another result.
26. **Checks in the report.** Done. Add the [section](#checks-in-the-terminal-report) to the terminal report. The JSON reports change only in the evaluator version.

Tasks 27–31 add [image data](#image-data):

27. **Image data scope.** Done. Define the collection, the directory, single-image manifests, repeated keys and the trial.
28. **Repeated keys.** Done. Accept them in rendered YAML and list the [assumption](#repeated-keys). Cover nested objects, objects in lists, repeated blocks and null values. The evaluator version changes.
29. **Image directory.** Done. Add `--images`, its reader and schema, and [single-image manifests](#single-image-manifests). A plain file with images matches the release directory in every non-root case. Repeat the boundary tests with the option. The evaluator version changes.
30. **Collection.** Done. Add `kubepact-images`. The tests use a local registry and no public one. They cover every reason, every exit code, a wrong digest, a redirect and an interrupted run.
31. **Trial with image data.** Done. Run the [trial](#trial-with-image-data) and record the result.

Task 32 resolves the [wrong failure](background/image-trial.md#mounted-parent-folder) of that trial:

32. **Parent folders.** Done. Return unknown when the candidate mounts a [parent folder](#mounted-parent-folders) elsewhere. A path that leads to another folder of the claim still fails. The evaluator version changes.

Task 8 requires Helm, curl, jq and network access. Tasks 9–13, 17–19, 22, 23, 25, 26, 28–30 and 32 require Go. Task 16 has the requirements of task 8. Tasks 14 and 20 require an Apple silicon Mac, Nix, Go, Helm, jq and network access. They use [vfkit-nix](https://github.com/melonlorrd/vfkit-nix) at a pinned commit. Task 14 runs `lab/run.sh` and task 20 runs `lab/storage.sh`. Tasks 24 and 31 require Go, Helm and network access and run nothing on a cluster.

The boundary tests block networking with `sandbox-exec` on macOS and with user and network namespaces on Linux. They skip where neither is available.

33. Done. Harden image collection, reporting, storage identity, evidence validation, resource limits and lab scoring.
34. Done. Run the [five-pair image repeat](testing/upgrade-trial.md) separately from the original gates. Extend the repeat with eight adjacent stable pairs and pin the chart archives for replay.
35. Done. Add upgrade checks for Helm hook dependencies, Service transitions, immutable Deployment selectors and stale ConfigMap consumers.
36. Done. Compare image volume declarations with PVC coverage.
37. Done. Compare independently captured image evidence and report rollback coverage.

38. Done. Harden the disposable vfkit-nix guests, bound their lifetime and verify isolation before testing.
39. Done. Exercise both Service and Pod rollout orders and an OpenLDAP-derived selector change on ARM64 k3s.
40. Done. Exercise pre-upgrade Job dependencies with Helm and static ConfigMap consumers with and without Pod replacement.
41. Done. Check PVC markers across image data path changes and actual pulls after a local tag moves.
42. Done. Repeat the [33-pair image trial](testing/upgrade-trial.md#recorded-33-pair-repeat) and [reassess the fixed ten-report usefulness sample](background/incidents.md#upgrade-check-reassessment).

43. Done. Check same-node init dependencies between rendered DaemonSets against complete node label sets for the single pool.
44. Done. Check for overlapping writers during a single-replica Deployment upgrade, using an explicit profile declaration for exclusive application locks.
45. Done. Group repeated unresolved ConfigMap references in the terminal. Preserve per-consumer facts, JSON, counts and enforcement.
46. Done. Run 14 built examples, [19 disposable ARM64 cases](testing/lab.md#recorded-upgrade-run) and the [public chart replay](testing/upgrade-trial.md#placement-and-writer-replay). Retain the [unprobed writer discrepancy](testing/lab.md#unprobed-writer-discrepancy).

47. Done. Save bounded, sanitized image collection failures alongside verified images. Distinguish top-level manifests, platform manifests, configs, token requests, redirects and content validation.
48. Done. Surface collection diagnostics in both report formats, preserving prior snapshots and isolation between historical and current evidence.
49. Done. Verify both commands with synthetic registry responses, a [public partial collection](testing/upgrade-trial.md#partial-image-collection), built examples and offline replay. Check redaction, determinism, legacy inputs and unchanged enforcement.

50. Done. Select and pin [100 major chart upgrades](testing/use-cases.md) before evaluating them. Keep unavailable and unrenderable pairs in the results.
51. Done. Run the built checker on the pinned pairs and review [concrete findings](testing/use-cases.md#survey-results) against the rendered changes.
52. Done. Replay additional public upgrade problems with controls. Document the operator decision, the evidence and the limits of each example.
53. Done. Test the rendered selector changes, Loki claim identities, Tractus-X configuration and Tempo rollout orders in an [isolated upgrade guest](testing/lab.md#chart-cases). Use synthetic workloads and retain the predictions before boot. Limit conclusions to the fields exercised.

54. Done. Explain impact and mitigation for failures and unknowns in terminal reports. Preserve reason codes, evidence, JSON, verdicts and enforcement.
55. Done. Add a bounded Markdown review summary with failure priority, counts, example subjects and the same guidance. Keep untrusted fields out of active markup and workflow commands.
56. Done. Provide a reusable [GitHub Actions workflow](ci.md) for pre-rendered upgrades. Keep the baseline and profile separate from candidate changes. Verify built examples, strict unknowns, tool errors and output safety. Do not grant write access, post comments or deploy workloads.

57. Done. Resolve StatefulSet update fields, mounted PVC requests and optional site evidence for StorageClass expansion. Compare Kubernetes quantities by value and keep opaque template data out of reports.
58. Done. Evaluate in-place StatefulSet changes, claim retention, PVC class and size changes, and single-Pod writer conflicts. Add healthy, broken and withheld-evidence cases, evidence validation and operator guidance. Bump the evaluator version.
59. Done. Run built examples and reproduce the StatefulSet resize pattern in [Bitnami Kafka #21787](https://github.com/bitnami/charts/issues/21787). Exercise controls, admission rejections and PVC retention in a disposable offline guest. Record predictions before boot, verify deletion and document untested boundaries.

60. Done. Resolve rollback evidence from both releases and optional digest-specific format declarations in the target profile. Preserve the existing image snapshot and collection contracts.
61. Done. Check Helm claim removal, pre-rollback Job dependencies, irreversible configuration and data format compatibility. Exercise controls, failures and missing evidence with the built CLI. Verify redaction, projection, isolation and enforcement.
62. Done. Record predictions before an isolated Helm install, upgrade and rollback. Compare exit status, PVC identity, data markers, hook outcomes and configuration. Distinguish successful rollback from application recovery. Preserve the observations and verify deletion.

63. Done. Freeze an [independent incident sample](testing/accuracy.md) and paired PostgreSQL experiments before evaluation. Keep exclusions, unsupported cases and unknowns visible.
64. Done. Score the built checker against the frozen inputs. Distinguish default gate misses, incorrect blocks, attribution, unknowns and tool errors without adjusting checks to the sample.
65. Done. Observe real PostgreSQL upgrades and recovery in the disposable offline guest. Seal predictions before boot, verify deletion and report separate denominators and limitations.

66. Done. Resolve the declared baseline writer and candidate reader on a continuing PVC for [forward data compatibility](#forward-data-compatibility). Preserve the reverse comparison.
67. Done. Evaluate both directions independently in Rego, update report contracts and guidance, and exercise failures, healthy controls and missing evidence with the built CLI.
68. Done. Recheck the frozen PostgreSQL transitions with digest-specific evidence in an offline disposable guest. Retain the original study, seal predictions before boot, score the forward assertion separately and record limitations.

69. Done. Validate trusted migration evidence and bind it to the two image indexes, Pod template schema revisions and continuing PVC folder without retaining untrusted annotation contents or SQL.
70. Done. Check both candidate and rollback reader requirements against the declared post-migration schema in Rego. Test independent failures, controls, missing evidence, redaction, report formats and enforcement with the built CLI.
71. Done. Repeat the six PostgreSQL transitions with explicit evidence for the two SQL changes. Seal predictions before boot, verify candidate and restored reads and guest deletion, and report limitations separately from the frozen study.

72. Done. Isolate the PostgreSQL remount failure in a disposable guest. Compare volume plugins, group settings and normal versus direct startup. Record predictions before boot, directory modes before and after startup, the actual failure or query result and recovery.
73. Done. Use the comparison to bound an offline volume permission check. Require evidence for concrete decisions and leave uncertain outcomes unknown. Exercise the built CLI with failures, controls and missing evidence.
74. Done. Repeat the permission cases in a fresh guest with the new predictions sealed before boot. Score the specific check separately from the gate and document the remaining limits.

75. Done. Prepare the [0.0.1 preview](#binary-preview) with an MIT license, a GitHub Actions check and downloadable binaries.
76. Done. Provide an [interactive offline demonstration](demo.html) of upgrade decisions and verify it in a disposable guest.
77. Done. Freeze the evaluator and select previously unused public chart pairs. Compare update predictions with an independent Kubernetes API observation in the isolated lab.
78. Planned. Verify the release assets, installation instructions and checksums for the preview.

### Binary preview

Publish version `0.0.1` as an advisory preview. This distribution milestone leaves the [exit criteria](#exit-criteria) and the [production validation targets](testing/validation.md#release-criteria) open. The binary version identifies the distribution. The evaluator ID continues to identify decision behavior in archived reports.

- Build standalone `kubepact` and optional `kubepact-images` binaries for Linux AMD64, Linux ARM64 and macOS ARM64. Verify the version with `--version`. Distribute SHA-256 checksums.
- Run tests on GitHub Actions before publication. Tagged releases must match the source version. Keep pull request review advisory.
- The demo uses fixed synthetic or public evidence. It requires no cluster credentials or remote terminal access. The Linux job compares all eight plans with the built CLI in both modes using `python3 lab/demo.py PATH_TO_BINARY`, then exercises the controls in Chrome with `python3 lab/demo_browser_test.py`.

### Upgrade lab acceptance

- Use a fresh, egress-blocked single-node guest for the synthetic upgrade suite. Record the predictions, inputs, checker and harness hashes before boot. Verify those hashes after confirmed deletion.
- Compare both steady Service states and both intermediate states using ready EndpointSlice backends and HTTP requests. Test the immutable selector separately so rejection cannot hide a routing gap.
- Require a specific missing input error for a blocked Job, an observed value for each ConfigMap consumer, a plain restart control for persistence, and observed image identity for tag reuse.
- Compare settled DaemonSet placement against an init container's local request. Observe lock acquisition, contention and the original writer's state separately. A replacement without a readiness probe is a timing-dependent control. Retain any discrepancy alongside the repeat.
- Include healthy controls. Score concrete predictions against observations. Report warnings and missing evidence separately from verified failures. A missing control, unrelated error or unverified observation cannot confirm a prediction.
- Retain historical gates and report the repeat separately. Keep CI advisory while accuracy or usefulness remains unestablished.

## Upgrade checks

`--upgrade` requires a baseline. It selects a Helm upgrade and evaluates the rendered transition. Startup checks cover ordinary workloads and upgrade hooks. The rollback model also considers the dependencies of target pre-rollback Jobs. Hooks do not establish persistent storage continuity. Pair results are separate from the two release snapshots. Unknown results affect enforcement only under strict mode.

| Assertion | Contract |
|---|---|
| `placement.same-node` | Compare a DaemonSet init container's literal `DEPENDENCY_POD_JSON` entries requiring the same node against one matching DaemonSet. Any uncovered eligible label set fails. Unsupported placement, ambiguous providers and absent inventory stay unknown. |
| `storage.writer-overlap` | A required overlap of single-replica Deployment writers fails for ReadWriteOncePod or a declared exclusive lock required by every writer readiness probe. ReadWriteOnce alone leaves attachment and lock behavior unknown. |
| `service.transition` | Resolve baseline Service ports against both generations of Pod templates. A working baseline with a lost rendered backend fails. A mixed-only gap or insufficient routing evidence is unknown. |
| `helm.dependency` | A required pre-upgrade Job dependency supplied too late by this release fails. External or ambiguous producers are unknown. |
| `deployment.selector` | A changed selector on the same apps/v1 Deployment fails. Missing selectors are unknown. |
| `config.refresh` | A changed static ConfigMap input without a replacement plan is unknown. |
| `storage.data-path` | Inspect declared volumes and image PGDATA defaults for continuing PVC consumers. Moves, potential masking and missing coverage are unknown. |
| `image.rollback` | With independent evidence, a baseline reference resolving to a different index fails. Missing current evidence is unknown. |

The optional profile fields `nodeLabelSets` and `exclusiveClaims` supply placement and application evidence. The first lists complete sets of node labels in the one pool. The second lists `namespace/claim` identities whose writers must hold the same exclusive lock for their lifetime. The optional `storageClassExpansion` map supplies StorageClass settings. The checker performs no live discovery.

[Check details](spec/checks.md#rendered-upgrades) define matching and scope. A plain baseline can use `--baseline-images` independently of `--upgrade`. With `--upgrade`, a bundled baseline also enables rollback checks. Shared plain-file evidence alone cannot establish tag history.

The [repeat](testing/upgrade-trial.md) covers two adjacent stable pairs, podinfo and metrics-server, the OpenLDAP regression and the two published positive controls. A broader replay adds eight adjacent releases from the published chart lists. The 33-pair image gate and the original usefulness gate retain their historical results.

### Stateful upgrades

Evaluator 0.8.0 adds [stateful checks](spec/checks.md#statefulset-updates) for `--upgrade` on ordinary resources. Assume a healthy baseline and in-place updates. Replacement, admission rewriting, CSI driver behavior, actual capacity, backups and the fate of backing storage are outside the prediction.

- `statefulset.update` compares the selector, governing Service, Pod management policy and volume claim templates of the same apps/v1 StatefulSet. Fail on known immutable changes, including a template request increase. Missing selectors and unsupported differences remain unknown.
- `storage.retention` warns on a switch to automatic claim deletion, removal under a delete policy or scale-down with automatic deletion. This predicts exposure to PVC deletion. A warning does not establish data loss.
- `storage.pvc-update` compares ordinary PVCs present in both releases with a rendered container mount. Explicit class changes and request growth on a class declared non-expandable fail. An optional profile map `storageClassExpansion` records named StorageClass settings. Reduced requests, defaulting ambiguity and unverified expansion remain unknown.
- `storage.writer-overlap` additionally detects a required surge when both manifests specify ReadWriteOncePod. ReadWriteOnce alone cannot establish a multi-node attachment conflict.

### Rollback safety

Evaluator 0.9.0 adds [rollback prerequisites](spec/checks.md#rollback-prerequisites) to `--upgrade`. The baseline is the rollback target. Assume ordinary in-place Helm updates and enabled hooks. The checks evaluate specific prerequisites. They cannot certify recovery.

- `storage.rollback` identifies ordinary mounted PVCs Helm would prune on upgrade or rollback. A removed baseline claim fails the identity requirement. New claims exposed to deletion on rollback raise a warning. Respect the exact `helm.sh/resource-policy: keep` annotation. Missing volume admission evidence stays unknown.
- `helm.rollback` checks required ConfigMap and Secret references of baseline pre-rollback Jobs against resources present after upgrade and the target's hook order. Target resources restored too late fail. External dependencies remain unknown.
- `config.rollback` checks whether a newly immutable ConfigMap or Secret prevents restoring its earlier configuration. Compare only key names for Secrets. Do not retain any Secret content.
- `data.rollback` compares the candidate writer format on an unchanged PVC mount to the formats the previous application reads. Use explicit site evidence tied to exact image digests, subject and path. Missing evidence for a configured mount stays unknown. Never infer migrations from names, SQL, command lines or version numbers.
- `image.rollback` retains its digest comparison. Surface the exact stage of a failed current collection attempt in the advisory review. Anonymous lookup failures remain unknown.

### Forward data compatibility

Evaluator 0.10.0 adds forward data compatibility. Under `--upgrade`, `data.upgrade` checks whether the candidate can read the baseline writer's declared format. Use the existing trusted `dataFormats` records for exact subject, mount and image index digests. The baseline is healthy and has written its declared format. The candidate opens that directory directly, without a separate conversion or restore.

- Require independent baseline image evidence, unambiguous platform selection, unchanged image and volume admission, a writable baseline mount and the same resolved folder on the same PVC. A read-only candidate can still be evaluated as a reader.
- For a configured subject seen in either ordinary release, absent or insufficient evidence gives `unknown`. Undeclared subjects get no format check. Never infer a format from names, versions or SQL.
- Keep `data.rollback` independent. A candidate's ability to read old data does not establish that the original application will read new writes. Neither verdict establishes schema compatibility or recovery.

### Database schema migrations

Evaluator 0.11.0 adds two schema checks. Under `--upgrade`, an optional trusted profile field `schemaMigrations` identifies a continuing database mount, the baseline and candidate reader requirements and the complete set of features available after a reviewed migration. A feature is a public identifier for a required schema property. Compare each required feature with Rego. `schema.upgrade` checks the candidate after migration and `schema.rollback` checks the previous reader after restoration without reversing the migration.

- Scope each entry to a regular application container and absolute PVC mount. Require independent baseline image evidence, two declared index digests with unambiguous platform selections, and the exact reviewed `kubepact.dev/schema-revision` annotation on both Pod templates. Require unchanged image and volume admission and a writable candidate on the same resolved PVC folder.
- Missing prerequisites or an omitted feature inventory give `unknown` on configured subjects. No declaration means no schema check. The checker never infers effects from SQL, annotations, tags or command lines.
- The application owner attests the migration plan and requirements. An annotation alone cannot attest the actual schema. Schema checks remain independent of the physical format checks and assume a completed migration.

### Volume permissions

Investigate the [observed remount rejections](testing/accuracy.md#startup-on-remount) on a continuing writable PVC. Use the same pinned database versions and non-root identity. Compare the K3s provisioner with explicitly selected volume plugins. Keep the directory owner fixed. Vary Pod `fsGroup`, change policy and the server startup path independently. Do not repair the directory in the observer before scoring. A generic startup error cannot confirm a mode rejection.

Under `--upgrade`, evaluator 0.12.0 adds [`storage.permissions`](spec/checks.md#postgresql-remount-permissions). This check concerns a PostgreSQL data directory on a continuing PVC at replacement. A group setting alone cannot establish the storage implementation, previous directory mode or startup behavior. Keep historical gates separate.

- Require an optional trusted `postgresPermissions` entry for each reviewed regular application subject. Bind both index digests, the claim, mount and literal data directory. Assume a healthy baseline followed by a fresh exclusive remount. Require a stable explicit non-root UID, unchanged admission and a recognized startup path.
- Compare the declared volume behavior with the Pod's group and change policy. For `OnRootMismatch`, require the previous volume root GID and mode when a recursive change is possible. Distinguish the root from the data directory.
- Fail if a recursive change adds group write permission and startup leaves it in place. Pass for preserved or restored permissions. Keep unsupported or missing evidence unknown. Never discover volumes or execute commands in the checker.

## Demonstrated usefulness

The [independent API comparison](testing/holdout.md) found one selector rejection and 37 accepted updates across 19 previously unused chart pairs. All 38 predictions matched. One pair lacked a comparable Deployment.

The [operational study](testing/use-cases.md) covers five additional public reports and 100 pinned major upgrades. Of the 80 pairs with verdicts, five had concrete failures and four more had mixed-version routing warnings. The [ARM64 observations](testing/use-cases.md#lab-observations) confirm specific decisions about Deployment replacement, claim reuse, configuration refresh and Service rollout order. The evidence supports advisory review of these transitions. The separate coverage criterion below remains unmet.

The [accuracy study](testing/accuracy.md) identified one cause in 13 reduced public reports. The [PostgreSQL experiment](testing/accuracy.md#postgresql-results) found two missed failures among three broken cases and no incorrect blocks among three working controls after permission repair. A separate [repeat with declared physical formats](testing/accuracy.md#format-evidence-follow-up) identified the server incompatibility and still missed a broken query. With [reviewed schema declarations](testing/accuracy.md#schema-evidence-follow-up), the gate also caught the rollback query failure and allowed all three controls after permission repair. The [remount repeat](testing/accuracy.md#repeat-with-permission-declarations) blocked three PostgreSQL mode rejections and allowed six working controls with reviewed storage and entrypoint evidence. These samples do not estimate production error rates. Keep enforcement advisory.

## Exit criteria

| Gate | Criterion | Status |
|---|---|---|
| Correctness | All four `kubelet.nonroot` predictions match the observed ARM64 clusters. The report names tested versions and skipped work. | [Passed](testing/lab.md#recorded-run) |
| Usefulness | At least 3 of 10 [public failure reports](background/incidents.md#usefulness-gate) are detectable from release artifacts and are not identified by a manifest diff, Kyverno or Conftest. | Below threshold at [1 of 10 after reassessment](background/incidents.md#upgrade-check-reassessment) |
| Storage correctness | Every [storage case](#storage-cases) matches, and the predictions for `nexus3` and `pgadmin4` match the observed upgrades. | [Passed](testing/lab.md#recorded-storage-run) |
| Upgrade lab | Concrete predictions match, warnings are recorded separately and cleanup succeeds. | [Passed on ARM64](testing/lab.md#recorded-stateful-run) |
| Plain files | The [trial](#trial) of 10 published charts passes. | [Passed](background/plain-trial.md) |
| Image data | The [trial with image data](#trial-with-image-data) passes. | [Original trial](background/image-trial.md#mounted-parent-folder) failed. [Repeat](testing/upgrade-trial.md#recorded-33-pair-repeat) passed. |

The usefulness gate did not pass, and the first [proposed scope change](background/image-scope.md#result) did not pass its demand test. `storage.continuity` was added on 2026-12-29 as an explicit [decision](background/decisions.md#storage-continuity). It does not satisfy the usefulness gate:

- Its reports come from a targeted scan and not from the random sample.
- A manifest diff shows the changed lines, although not their consequence.

The upgrades of `mail` and `uptime-kuma` were [observed](background/data-scan.md#lab-confirmation) before the check existed. They are regression cases and do not confirm its predictions. The storage gate rests on `nexus3` and `pgadmin4`, whose predictions were recorded before the upgrades.

Plain files came before another check. The [decision](background/decisions.md#plain-files) gives the reasons. The trial left [open points](background/plain-trial.md#open-points). The trial with image data found a [gap](background/image-trial.md#mounted-parent-folder) in the storage decision table. Task 32 closed it. The result of the trial does not change.
