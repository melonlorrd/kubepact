# Check a Helm upgrade

KubePact checks a proposed Helm upgrade offline. The steps below prepare the inputs for the release `myapp` in the namespace `apps`. The [included examples](../README.md#try-an-upgrade) use local files and need no cluster access.

Use the last healthy release as the baseline. If the currently installed revision is unhealthy, use the stored artifacts from the last healthy revision in place of the export in step 2. Keep the release name, namespace and target profile consistent across both renders.

| Step | Access |
|---|---|
| 1. Build | None after the Go modules are downloaded |
| 2. Export the installed version | Reads the release from the cluster with the kubeconfig of the operator |
| 3. Render the new version | Chart repository |
| 4. Describe the cluster | Reads nodes and webhooks |
| 5. Collect image data, optional | Registries of the images |
| 6. Check | None |

No step changes the cluster.

## 1. Build

In the repository:

```sh
set -eu
umask 077
work=$(mktemp -d)
go build -o "$work/" ./cmd/kubepact ./cmd/kubepact-images
cd "$work"
```

The files of the next steps can contain passwords. With `umask 077`, only their owner can read them.

## 2. Export the installed version

```sh
helm get manifest myapp -n apps > old.tmp
helm get hooks myapp -n apps >> old.tmp
helm get values myapp -n apps -o yaml > values.tmp
mv old.tmp old.yaml
mv values.tmp values.yaml
```

`values.yaml` contains the values that were set for the release. If the values are kept elsewhere, for example in a Git repository, that file is used instead.

A release that Argo CD deployed is not visible to `helm get`. Its old version is rendered as in step 3, with the installed chart version and its values.

## 3. Render the new version

```sh
helm template myapp repo/chart --version 2.0.0 -n apps \
  --is-upgrade --kube-version 1.37.0 -f values.yaml > new.tmp
mv new.tmp new.yaml
```

- The release name and the namespace are those of the installed release. Other names lead to wrong results, because the names of volumes derive from them.
- `--kube-version` is the version of the cluster.
- Changes that are planned together with the upgrade belong in `values.yaml`.
- [Inputs](spec/inputs.md#plain-rendered-file) describes charts that need further options.

## 4. Describe the cluster

```sh
kubectl get nodes -o wide -L kubernetes.io/arch
kubectl get mutatingwebhookconfigurations
```

The result is written to `site.json`:

```json
{
  "apiVersion": "kubepact.dev/v1alpha1",
  "site": "my-cluster",
  "revision": "1",
  "inventory": "complete",
  "admissionUnchanged": ["image", "securityContext", "volumes"],
  "pools": [{
    "id": "general",
    "platform": "linux/amd64",
    "necessity": "required",
    "kubelet": "1.37.0",
    "runtime": "containerd"
  }]
}
```

- `admissionUnchanged` is a statement of the operator that no webhook changes these fields. Webhooks that only add a container, such as a service mesh sidecar, do not affect the existing containers. A field that a webhook changes is removed from the list, and the affected checks return unknown.
- Claim continuity, PVC updates and writer checks need `volumes` in `admissionUnchanged`.
- For a mounted PVC, add verified StorageClass settings under `storageClassExpansion`, for example `{"local-path":false}`. Leave unverified classes out. Enabling expansion alone cannot guarantee that the driver completes a resize.
- For a same-node init wait, supply `nodeLabelSets` only with a complete inventory of relevant labels for the pool. A missing key means that label is absent.
- For a Deployment writer, add a claim to `exclusiveClaims` only if both versions must acquire the same exclusive lock before readiness and hold it for their lifetime. Confirm that the replacement's readiness probe requires that lock. Without a probe, a rolling replacement can appear ready early. For example, `["apps/database"]` covers the claim `database` in namespace `apps`. The [example profile](../testdata/upgrade/profile.json) includes both options.
- The non-root and [PostgreSQL remount](#review-postgresql-remounts) checks support kubelet `1.37` with containerd. Other versions leave those decisions unknown for containers that require a non-root user or have a configured remount check.
- [Inputs](spec/inputs.md#profile-for-an-existing-cluster) describes every field.

## 5. Collect image data

Claim continuity, retention, configuration and hook checks use manifests. The image history, data path and persistent format checks require image evidence. Review the preview before running the collector on an isolated network.

```sh
./kubepact-images --list old.yaml new.yaml
./kubepact-images --profile site.json --out images old.yaml new.yaml || [ "$?" -eq 2 ]
```

- The first command shows the image names, for review. The second one sends each name to the registry in that name.
- Access is anonymous. Private images have no data, and the checks that need it return unknown.
- Exit 2 leaves a partial directory. Keep it for step 6. The checker shows [collection failures](spec/reporting.md#image-collection-diagnostics) from `images.json` even when collector stderr is unavailable. A missing top-level manifest warrants checking the tag or digest and public visibility. A missing config or platform manifest warrants checking the referenced content. For an access denial, verify how the cluster authenticates. For a rate limit, collect again after the limit resets.
- Older directories lack collection diagnostics. The report time is the evaluation time. Track the collection time and provenance alongside each directory.

## 6. Check

```sh
result=0
./kubepact check new.yaml --baseline old.yaml --namespace apps \
  --profile site.json --images images --upgrade || result=$?
printf 'KubePact exit code %s\n' "$result"
```

Omit `--images images` when step 5 was skipped. This interactive example captures the exit code so the shell can continue to cleanup under `set -e`. In automation, preserve the result for the calling job. Start with advisory review. Include `--strict` to give unknowns a distinct exit code when no check fails.

The terminal gives the impact and a suggested action for each warning and failure. For a compact review, add `--format markdown`. The [CI examples](ci.md) use strict mode to distinguish coverage gaps and handle checker exits 1 and 2 as advisory.

### Review the transition

| Finding | Before rollout |
|---|---|
| `STORAGE_UNUSED` or `STORAGE_FOLDER_CHANGED` | Compare claim names and folders. Preserve the existing mount or verify a migration plan. Check the old claim's deletion policy separately. |
| `STATEFULSET_IMMUTABLE` | Inspect `changedField`. Preserve the StatefulSet selector, governing Service, management policy and claim templates during an in-place update. |
| `RETENTION_DELETE` | Check the ordinals being removed, claim ownership, backups and PV reclaim policy before scaling down or deleting the set. |
| `PVC_CLASS_IMMUTABLE` | Verify migration to a new claim before changing the mount. |
| `PVC_EXPANSION_DISABLED` or `PVC_EXPANSION_UNVERIFIED` | Verify the StorageClass, CSI driver, quota and filesystem expansion. Check the bound capacity before lowering any request. |
| `WRITER_SINGLE_POD` | Account for downtime if the original Pod must release a ReadWriteOncePod claim before replacement. |
| `SELECTOR_IMMUTABLE` | Preserve the Deployment selector or plan a replacement. Check the release name and any subcharts. |
| `SERVICE_TRANSITION_GAP` | Inspect both mixed states. Keep a shared port name or selector through the rollout. Test client access if the Service port itself changes. |
| `HOOK_TOO_LATE` | Make the required input available in an earlier release or remove the dependency from the pre-upgrade Job. |
| `CONFIG_STALE` | Verify how the application reloads its settings. Arrange Pod replacement for startup-only inputs. |

After changing the migration plan, render again and compare against the same healthy baseline. For a staged rollout, check each adjacent pair and verify the intermediate release is healthy before relying on it as the next baseline. The [public case replays](testing/use-cases.md#operator-reports) show examples with controls.

For `SAME_NODE_GAP`, compare the node selectors of the waiting DaemonSet and its provider for each eligible label set. For `WRITER_OVERLAP`, review whether a `Recreate` update and its downtime are acceptable. Repeated unresolved ConfigMap references share a terminal block. Use `--format json` to inspect each consumer.

### Check the new reader

Use the [PostgreSQL example](../testdata/upgrade/postgres/profile.json) as a model for the trusted profile. Review both image index digests against the selected platform and the database owner's migration plan. The same `dataFormats` declarations now select the [forward check](spec/checks.md#forward-data-compatibility) as well as rollback.

- For `UPGRADE_FORMAT_INCOMPATIBLE`, test a supported conversion on a separate copy before switching readers. A direct restart against the old directory conflicts with the declaration.
- For `UPGRADE_FORMAT_UNRESOLVED`, check the original image snapshot, admission assumptions, the baseline writer and the mount and subpath on both sides. Withhold an image declaration if the actual written format or complete reader list is unknown.
- For `UPGRADE_FORMAT_READABLE`, test schema migrations and application queries separately. A physical format declaration only covers access to that format.

### Check a schema migration

Record the [features needed by both readers](spec/inputs.md#schema-migration-evidence) and the features the reviewed migration leaves in place. For the [rename example](../testdata/upgrade/postgres/schema/profile.json), the new reader needs `records.body` and the previous reader needs `records.payload`. Renaming the column breaks the previous reader. Adding the new column while retaining the original satisfies both declared reads.

- For `UPGRADE_SCHEMA_MISSING`, make the required feature available before starting the new reader.
- For `ROLLBACK_SCHEMA_MISSING`, preserve the previous reader's features until its rollback window closes or test a reverse migration with the earlier application.
- For `SCHEMA_UNRESOLVED`, check the profile against the reviewed migration, Pod template revisions, snapshots and shared writable mount. Verify both reader queries on a disposable copy before promoting the change.

A feature ID covers only the behavior attested by the application owner. Check data backfills, writes and transaction safety separately.

### Review PostgreSQL remounts

A container command override can bypass a directory permission repair. Review [the exact image, claim and startup path](spec/inputs.md#postgresql-permission-evidence) when replacing a Pod on a previously initialized database. Use independent image snapshots.

- For `VOLUME_MODE_CONFLICT`, compare the image entrypoint with the rendered command. Exercise both paths on a disposable copy. Verify the effective UID and inspect the directory mode immediately before the server opens it.
- For `VOLUME_MODE_UNRESOLVED`, verify who manages volume permissions. For `OnRootMismatch`, check the volume root's GID, setgid bit and owner and group permissions. A matching `PGDATA` directory alone is insufficient.
- For `VOLUME_MODE_RESTORED`, confirm the entrypoint can still restore the mode with the chosen UID and storage implementation. `VOLUME_MODE_PRESERVED` covers a remount that leaves the previous mode acceptable.

Retain required access controls. Changing `fsGroup` can affect other files or containers sharing the volume. Verify a real read and recovery before rollout.

### Review rollback safety

Use the release that actually ran as the baseline, including its hooks. The checker assumes that Helm restores that revision after a completed upgrade. See the [recovery lab](testing/lab.md#rollback-recovery) for the differences between restoring a release, mounting the original volume and reading its contents.

| Finding | Operator decision |
|---|---|
| `ROLLBACK_CLAIM_PRUNED` or `ROLLBACK_CLAIM_NEW` | Preserve the necessary claims in both directions and test recovery of new writes. A name alone does not identify a volume. |
| `ROLLBACK_HOOK_BLOCKED` | Keep the old pre-rollback Job's required keys available in the upgraded release. |
| `ROLLBACK_CONFIG_FROZEN` | Stage a versioned resource and verify that the old one is available before switching back. |
| `ROLLBACK_DIGEST_CHANGED` or `ROLLBACK_UNRESOLVED` | Verify that the original digest remains available. Review the current lookup stage and reason when supplied. |
| `ROLLBACK_FORMAT_INCOMPATIBLE` | Test restoration of a pre-upgrade backup or choose a migration that the older application can read. |

For a historical comparison, keep the image directory from the last healthy release alongside its rendered file. Set `saved_snapshot` to that directory. Run step 5 on both old and new references today, then supply the original directory separately.

```sh
./kubepact check new.yaml --baseline old.yaml --namespace apps --upgrade \
  --profile site.json --images images --baseline-images "$saved_snapshot"
```

The two directories must differ. A freshly collected copy cannot reconstruct the earlier digest. A rollback match covers the reference, index and selected configuration only. Registry retention, layers and database downgrade safety remain outside the digest check.

For a known persistent format transition, record [dataFormats](spec/inputs.md#target-profile) in the trusted profile. Specify the exact subject, mount and image digests. The old image must be able to read the candidate's written format. A changed or unresolved mount, shared image snapshot or missing declaration for a selected digest leaves the comparison unknown. An undeclared application has no format result.

| Label | Meaning |
|---|---|
| `FAIL` | The new version breaks a requirement that the check covers |
| `WARN` | Unknown. The files do not decide the question. |
| `PASS` | The requirement holds. The line appears only when the result changed. |
| `SKIP`, `GONE` | The check does not apply, or the container no longer exists |

| Exit code | Meaning |
|---|---|
| 0 | No failure. Warnings are possible. |
| 1 | At least one failure |
| 2 | Only with `--strict`: no failure, but unknown results |
| 3 | The check did not run. stderr states the reason. |

### Example

The `mail` chart, `3.6.1` to `5.2.1` with default values:

```text
FAIL   storage.continuity   apps/StatefulSet/myapp-mail/app/mail
       fail            STORAGE_FOLDER_CHANGED

       Path           /var/spool/postfix
       Baseline       claim myapp-mail-myapp-mail-0
                      folder /
       Candidate      apps/StatefulSet/myapp-mail/app/mail
                      /var/spool/postfix, folder /spool
       Impact         The claim is mounted but the previous folder may be inaccessible.
       Action         Preserve the original folder or verify a migration to the new subpath.
```

The old version keeps its mail queue in the top folder of the volume, and the new version reads the folder `/spool`. After the upgrade the new version starts with an empty queue. The old files remain on the volume.

## 7. Clean up

```sh
cd "$HOME"
rm -rf "${work:?}"
```

The report contains names of workloads, namespaces, images and volumes, and no Secret values. The names are reviewed before the report is shared.

## Limits

- An exit code of 0 is not a statement that the upgrade succeeds. The [upgrade checks](spec/checks.md#rendered-upgrades) describe the submitted files. They cannot verify readiness or live mutations.
- Workloads that an operator creates are not in the files and are not checked.
- `helm get` was tested with stored releases on a local stand-in for the Kubernetes API, and not on a real cluster.
