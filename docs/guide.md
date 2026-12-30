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
go build -o ~/upgrade-check/ ./cmd/kubepact ./cmd/kubepact-images
cd ~/upgrade-check
umask 077
```

The files of the next steps can contain passwords. With `umask 077`, only their owner can read them.

## 2. Export the installed version

```sh
helm get manifest myapp -n apps > old.yaml
helm get hooks myapp -n apps >> old.yaml
helm get values myapp -n apps -o yaml > values.yaml
```

`values.yaml` contains the values that were set for the release. If the values are kept elsewhere, for example in a Git repository, that file is used instead.

A release that Argo CD deployed is not visible to `helm get`. Its old version is rendered as in step 3, with the installed chart version and its values.

## 3. Render the new version

```sh
helm template myapp repo/chart --version 2.0.0 -n apps \
  --is-upgrade --kube-version 1.37.0 -f values.yaml > new.yaml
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
- The storage check needs `volumes`. It works for every Kubernetes version.
- The non-root check supports kubelet `1.37` with containerd. For other versions it returns unknown for each container that requires a non-root user.
- [Inputs](spec/inputs.md#profile-for-an-existing-cluster) describes every field.

## 5. Collect image data

This step is optional. The storage check does not use image data.

```sh
grep -h 'image:' old.yaml new.yaml | sort -u
./kubepact-images --profile site.json --out images old.yaml new.yaml
```

- The first command shows the image names, for review. The second one sends each name to the registry in that name.
- Access is anonymous. Private images have no data, and the checks that need it return unknown.

## 6. Check

```sh
./kubepact check new.yaml --baseline old.yaml --namespace apps \
  --profile site.json --images images
```

`--images images` is omitted when step 5 was skipped.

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
       Baseline       claim myapp-mail-myapp-mail-*
                      folder /
       Candidate      apps/StatefulSet/myapp-mail/app/mail
                      /var/spool/postfix, folder /spool
```

The old version keeps its mail queue in the top folder of the volume, and the new version reads the folder `/spool`. After the upgrade the new version starts with an empty queue. The old files remain on the volume.

## 7. Clean up

```sh
rm -rf old.yaml new.yaml values.yaml images
```

The report contains names of workloads, namespaces, images and volumes, and no Secret values. The names are reviewed before the report is shared.

## Limits

- An exit code of 0 is not a statement that the upgrade succeeds. The checks cover persistent folders, the non-root rule of the kubelet and image platforms.
- Workloads that an operator creates are not in the files and are not checked.
- `helm get` was tested with stored releases on a local stand-in for the Kubernetes API, and not on a real cluster.
