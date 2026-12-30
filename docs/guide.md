# Check a Helm upgrade

This page checks the upgrade of an installed Helm release before it runs. The examples use the release `myapp` in the namespace `apps`. The [MVP](mvp.md) defines the checks and their limits.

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
- The storage checks need `volumes` in `admissionUnchanged`.
- For a same-node init wait, supply `nodeLabelSets` only with a complete inventory of relevant labels for the pool. A missing key means that label is absent.
- For a Deployment writer, add a claim to `exclusiveClaims` only if both versions must acquire the same exclusive lock before readiness and hold it for their lifetime. Confirm that the replacement's readiness probe requires that lock. Without a probe, a rolling replacement can appear ready early. For example, `["apps/database"]` covers the claim `database` in namespace `apps`. The [example profile](../testdata/upgrade/profile.json) includes both options.
- The non-root check supports kubelet `1.37` with containerd. For other versions it returns unknown for each container that requires a non-root user.
- [Inputs](spec/inputs.md#profile-for-an-existing-cluster) describes every field.

## 5. Collect image data

The continuity check uses manifests alone. The data path and rollback checks use image evidence. Review the preview before running the collector on an isolated network.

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
./kubepact check new.yaml --baseline old.yaml --namespace apps \
  --profile site.json --images images --upgrade
```

Omit `--images images` when step 5 was skipped. Include `--strict` to stop CI on unresolved evidence. A mixed-version routing warning warrants checking both rollout orders. Retain a common named port or selector through the transition.

For `SAME_NODE_GAP`, compare the node selectors of the waiting DaemonSet and its provider for each eligible label set. For `WRITER_OVERLAP`, review whether a `Recreate` update and its downtime are acceptable. Repeated unresolved ConfigMap references share a terminal block. Use `--format json` to inspect each consumer.

For a historical comparison, keep the image directory from the last healthy release alongside its rendered file. Set `saved_snapshot` to that directory. Run step 5 on both old and new references today, then supply the original directory separately.

```sh
./kubepact check new.yaml --baseline old.yaml --namespace apps --upgrade \
  --profile site.json --images images --baseline-images "$saved_snapshot"
```

The two directories must differ. A freshly collected copy cannot reconstruct the earlier digest. A rollback match covers the reference, index and selected configuration only. Registry retention, layers and database downgrade safety remain outside this check.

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
