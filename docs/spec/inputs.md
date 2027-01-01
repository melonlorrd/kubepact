# Inputs and planned CLI

The commands below specify the intended interface. Only the [MVP](../mvp.md#command) subset is implemented.

## Check one target

```sh
kubepact check rendered.yaml
kubepact check candidate/ --profile site.json
kubepact check candidate/ --baseline healthy/ --profile site.json \
  --config trusted/check.json --as-of 2026-12-28T12:00:00Z --format json
```

| Option | Effect when supplied | When omitted |
|---|---|---|
| `--baseline` | Evaluate a previously healthy release against the same target | Current assertions only |
| `--profile` | Select local target evidence | The [current CLI](../mvp.md#command) exits 3. Running without a profile is planned. |
| `--config` | Apply explicit trusted policy and pinned packs | Bundled defaults, no pack discovery |
| `--namespace` | Namespace of workloads in a [plain file](#plain-rendered-file) that set none | Such a workload is a tool error |
| `--as-of` | Freeze evidence freshness at a UTC instant for replay | Capture the start time once |
| `--format json` | Emit one report on stdout and sanitized diagnostics on stderr | Human-readable terminal output |
| `--strict` | Block on unresolved required checks | Warn unless the trusted policy already requires strict handling |

A production gate must use current evidence. Replaying an old timestamp answers a historical question.

## Input ownership

```mermaid
flowchart TD
    Build["Release tooling"] --> Bundle["Release manifest, rendered YAML and OCI layout"]
    Owner["App owner"] --> Contract["Reviewed requirements"]
    Site["Target owner"] --> Profile["Site profile"]
    Site --> Policy["Trusted policy and pack pins"]
    Bundle --> Check["Offline check"]
    Contract --> Check
    Profile --> Check
    Policy --> Check
```

- Keep release-relative paths beneath their release directory. An explicitly supplied unreadable path is a tool error. Omitting optional image evidence is valid and limits coverage.
- The release owns its application inputs. The operator controls policy, pack selection, approved requirements, source freshness limits and scoped exceptions.
- Never infer the target from the CLI host, local kubeconfig or current context.

## Plain rendered file

A single YAML file with rendered objects can replace a release directory. The [MVP](../mvp.md#plain-files) defines the behavior. Helm runs outside the checker, with the access of the operator:

```sh
helm get manifest myapp -n apps > old.yaml
helm get hooks myapp -n apps >> old.yaml
helm template myapp repo/chart --version 2.0.0 -n apps \
  --is-upgrade --kube-version 1.37.0 -f values.yaml > new.yaml
```

- `helm get manifest` omits hooks. Without the second command, every hook workload of the candidate appears as new.
- `--kube-version` is the version of the target cluster. A chart that tests for installed APIs also needs `--api-versions`.
- With `--is-upgrade`, some charts require the passwords of the installed release and otherwise do not render. A placeholder value is sufficient for the check.
- `helm template` does not query the cluster. A chart that uses `lookup` can render differently in the real upgrade.
- When an object contains a key twice, the last value applies, [as in Helm](../mvp.md#repeated-keys).
- Both files can contain Secret values. The reader discards them. The files themselves need restrictive permissions and are deleted after the check.

The [profile](#profile-for-an-existing-cluster) describes the target cluster.

## Release directory

| Entry | Purpose |
|---|---|
| `release.json` | Opaque release revision, default namespace, paths, image reference mappings and optional supply-chain evidence references |
| `rendered.yaml` | Final objects after client overlays. Preserve field locations and object identity. |
| `indexes/` | Raw image index files. |
| `blobs/` | Image manifests and configs, named by digest. Optional. |
| `images/gateway/` | Local OCI layout. Verify descriptors against blobs before relying on them. |
| `contract.json` | Optional app requirements. Approval is separate from the candidate files. |

### Release manifest

Each image entry supplies evidence as `layout`, a local OCI layout directory, or `index`, a file containing the raw image index. The MVP supports only `index`. The digest is verified against the file bytes.

```json
{
  "reference": "quay.io/prometheus-operator/prometheus-operator:v0.95.1",
  "index": "indexes/prometheus-operator.json",
  "digest": "sha256:9c2490af910d58ec2abd77642d340e30bd5e2de5c80fd19ab4b49e28dc7bbb83"
}
```

### Image blobs

The optional `release.json` field `blobs` names a directory with raw image manifests and configs. Each file is named by the hexadecimal part of its SHA-256 digest.

```json
"blobs": "blobs"
```

- The reader follows the digests from the image index to the manifest of the pool platform and then to its config. A [single-image manifest](../mvp.md#single-image-manifests) leads directly to its config.
- A file whose bytes do not match its name, or a malformed blob, is a tool error. An absent file is missing evidence. An absent `blobs` directory is a tool error when the field names one.
- Only blobs reachable for the pool are read. The checker retains the user, validated absolute volume paths and a literal PGDATA default. Other environment values, labels, commands and history are discarded. Matching descriptors require a positive integral size, SHA-256 digest and OCI or Docker image manifest media type. Manifest bytes must match both digest and size.
- Each blob is subject to the [input limits](../testing/performance.md#input-limits).

### Image directory

[`kubepact-images`](../mvp.md#image-collection) writes the directory, and `kubepact check --images` reads it for plain files. It contains `images.json` and `blobs/`.

```json
{
  "apiVersion": "kubepact.dev/v1alpha1",
  "images": [{
    "reference": "docker.io/alpine/helm:3",
    "index": "blobs/0000000000000000000000000000000000000000000000000000000000000000",
    "digest": "sha256:0000000000000000000000000000000000000000000000000000000000000000"
  }],
  "blobs": "blobs"
}
```

- `images` and `blobs` have the format of the release manifest. The digest in the example is a placeholder.
- `reference` is the exact text of the rendered manifest, without added defaults.
- `index` names the image index, or the image manifest when the reference has no index.
- An optional `failures` array records unsuccessful anonymous collection attempts. Each record contains only the validated reference, collector platform, stage and [reason](../mvp.md#image-collection). Invalid references are redacted on stderr and omitted from the directory.
- Stages are `manifest` for the top-level request, `platformManifest` for a selected manifest, `config` for a blob, `token` for authorization, `redirect` for a failed redirect or its HTTP response and `validation` for content rejected during inspection.
- At most 512 references are allowed across images and failures. Each reference can appear once. The checker validates the entire directory and applies diagnostics only to exact references collected for the pool platform. An older directory without failures remains valid.
- The directory holds complete image configs. They can contain environment values and build commands of the image. Treat snapshots as confidential. A snapshot supplied through `--baseline-images` belongs exclusively to the plain baseline. The checker cannot verify its date or provenance.

An example from a partial collection follows.

```json
{
  "apiVersion": "kubepact.dev/v1alpha1",
  "images": [],
  "failures": [{
    "reference": "example.org/worker:2",
    "platform": "linux/arm64",
    "stage": "manifest",
    "reason": "rate limited"
  }]
}
```

### Persistent storage

The reader keeps the data that [storage continuity](../mvp.md#storage-continuity) compares, for every workload kind.

- Pod volumes: `spec.volumes` of the pod spec. A volume with `persistentVolumeClaim` has the claim `claimName`. Every other volume type, including `ephemeral` and `emptyDir`, has no claim for storage continuity. Upgrade checks also track ConfigMap and Secret reference names and required keys.
- Claim templates: `spec.volumeClaimTemplates` of a StatefulSet. One replica uses `<template>-<statefulset>-<start>`. Other replica counts use a half-open ordinal range, such as `data-db-[2:5]` for ordinals 2, 3 and 4. Start defaults to zero and replicas to one. A template replaces a pod volume with the same name. Other kinds ignore the field.
- Mounts: `volumeMounts` of every container and init container, in manifest order. Each mount keeps its path, its claim and its folder. `volumeDevices` is not read.
- Path: `path.Clean("/" + mountPath)`, so a relative path resolves against `/`.
- Folder: `/` for an unset or empty `subPath`, otherwise `path.Clean("/" + subPath)`. A non-empty `subPathExpr` leaves the folder unset and its text is discarded. An empty one is ignored.

A tool error (exit 3) with the field path results from:

- a volume or claim template without a name, or with a duplicate name
- a `persistentVolumeClaim` without `claimName`
- a `claimName` or template name outside `^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`
- a mount without `name` or `mountPath`, or with a `name` that matches no volume or claim template
- two mounts of one container with the same path
- a non-empty `subPath` together with a non-empty `subPathExpr`
- an absolute `subPath` or `subPathExpr`, or one with a `..` element

### Layout example

The following complete manifest uses a layout and a placeholder digest. A mutable image tag supports only conditional conclusions until delivery is bound to the verified digest.

```json
{
  "apiVersion": "kubepact.dev/v1alpha1",
  "revision": "gateway-42",
  "manifests": "rendered.yaml",
  "namespace": "prod",
  "images": [{
    "reference": "example.invalid/gateway:42",
    "layout": "images/gateway",
    "digest": "sha256:0000000000000000000000000000000000000000000000000000000000000000"
  }],
  "contract": "contract.json"
}
```

## Target profile

The target owner supplies `site.json`. Each pool records the relevant platform and component versions. Site evidence can also describe admission, observed settings, restart plans, collection scope and timestamps.

For `--upgrade`, optional `nodeLabelSets` lists the complete label combinations represented in the pool for the selectors being checked. Supply 1 to 1024 objects with up to 128 string labels each. Omission of a label from an object means it is absent on those nodes. The pool supplies `kubernetes.io/os` and `kubernetes.io/arch`. Conflicting values are invalid. Omit the field when the inventory is incomplete. See the [two-set profile](../../testdata/upgrade/profile.json).

Optional `dataFormats` lists 1 to 128 unique application container and absolute mount path pairs. Each entry identifies the format written and the complete set of formats readable at each image digest. Since evaluator 0.10.0 the same entry selects both `data.upgrade` and `data.rollback`. Review existing declarations before upgrading the evaluator. The baseline `writes` must describe the data actually left at the mount, even if the baseline image can read other formats. Supply 1 to 32 distinct image index SHA-256 digests per entry. A single-image manifest lacks platform selection evidence and gives an unknown result. Each image must read its own written format and can declare up to 32 distinct readable formats. Use short format IDs from reviewed migration documentation. Omit an image when evidence is incomplete.

```json
{
  "subject": "apps/Deployment/records/app/db",
  "mountPath": "/data",
  "images": [
    {"digest": "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "reads": ["v1"], "writes": "v1"},
    {"digest": "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "reads": ["v1", "v2"], "writes": "v2"}
  ]
}
```

In this example the second image reads the first image’s data. The reverse direction fails after the second image writes `v2`. The digests are illustrative. Use the top-level digests from the two image snapshots. A declaration asserts that this release actually writes that format at the named mount. It must cover the deployment configuration, selected platform and migration mode. Do not supply credentials, queries, configuration values or database contents.

Optional `storageClassExpansion` maps 1 to 1024 StorageClass names to their reviewed `allowVolumeExpansion` booleans, for example `{"local-path":false,"expandable":true}`. Omit unverified classes. The value describes the class setting only. Driver capabilities and actual bound capacity require separate verification.

Optional `exclusiveClaims` lists 1 to 1024 unique `namespace/claim` names. Include a claim only when the application owner confirms that writers in both releases need the same exclusive lock before becoming ready and retain it for the lifetime of the process. The declaration also attests that the candidate writers’ readiness probes cannot succeed before acquiring the lock. A missing probe leaves a surging update unresolved. The list can include claims supplied outside the render. A storage class or access mode alone cannot establish this contract.

The MVP requires `"inventory": "complete"`. Without it, pools missing from the profile would go unnoticed.

`admissionUnchanged` lists the fields that admission does not change. Storage checks use `image`, `securityContext` and `volumes`. The PostgreSQL permission check also requires `startup` for commands, arguments, environment and startup containers.

This illustrative profile assumes only the security context remains unchanged at admission. A file check may still need mount evidence and a precise runtime version.

```json
{
  "apiVersion": "kubepact.dev/v1alpha1",
  "site": "synthetic",
  "revision": "site-7",
  "inventory": "complete",
  "admissionUnchanged": ["securityContext"],
  "pools": [{
    "id": "general",
    "platform": "linux/amd64",
    "necessity": "required",
    "kubelet": "1.37.0",
    "runtime": "containerd"
  }]
}
```

### Schema migration evidence

The optional `schemaMigrations` array has 1 to 64 entries. Each identifies a unique application container and PVC mount. This field can be supplied independently of `dataFormats`. See the [PostgreSQL profile](../../testdata/upgrade/postgres/schema/profile.json) and [reader decisions](checks.md#schema-readers).

| Field | Contract |
|---|---|
| `subject`, `mountPath` | Regular application container subject, at most 1024 bytes, and clean absolute mount path, at most 512 bytes. |
| `baseline`, `candidate` | Each contains the reviewed image index SHA-256 `digest`, a `revision` ID and 1 to 16 unique feature IDs in `requires`. The baseline describes the previous reader. The candidate describes the new reader. |
| `provides` | Complete inventory of relevant features after applying the migration, at most 32 unique IDs. Omit when incomplete. An empty list confirms that none of the required features exist. |

Revision and feature IDs use 1 to 63 ASCII letters, digits, periods, underscores or hyphens, starting with a letter or digit. Use public IDs for reviewed properties, such as `records.payload`. Keep queries, credentials, data and private definitions out of these fields. A changed type or constraint needs a distinct ID if it affects a reader.

Set `kubepact.dev/schema-revision` under `metadata.annotations` on the Pod or on the workload's Pod template. All declarations for the same template share one baseline and candidate revision pair. Change the revision whenever the effective migration or reader requirements change, including when reusing the same image. The input reader keeps only a revision that matches the trusted profile. The annotation alone supplies no features or reader requirements.

### PostgreSQL permission evidence

The optional `postgresPermissions` array has 1 to 64 [reviewed entries](../../testdata/upgrade/postgres/permissions/profile.json). Each entry describes an existing healthy PostgreSQL directory on a PVC that the replacement mounts after the previous Pod has released it. The owner attests to directory identity, the absence of concurrent users and the effective server configuration. The check does not read a live filesystem.

| Field | Contract |
|---|---|
| `subject`, `claim` | Unique regular application container subject, at most 1024 bytes, and the exact PVC name in its namespace. |
| `mountPath`, `dataDirectory` | Clean absolute paths. The data directory must be a child of the mount, at most 512 bytes, with no substitutions. Only approved public paths belong in the profile. |
| `baselineDigest`, `candidateDigest` | SHA-256 index digests of the reviewed PostgreSQL images. Use independent image evidence for the two releases. |
| `fsGroupHandling` | `kubelet` for kubelet-managed recursive changes on this fresh writable mount. `unchanged` for verified preservation of directory permissions. Omit for unsupported or unknown behavior, including unverified CSI delegation. |
| `rootGroup`, `rootMode` | Optional pair for `OnRootMismatch`. Provide the volume root GID from 0 to 2147483647 and four octal digits such as `"2770"` immediately before remount. The server data directory may have a different mode. |
| `entrypointRestoresMode` | Optional boolean. True attests that the candidate's normal entrypoint restores a compatible mode before starting the server. False attests that it leaves the changed mode intact. Omit if unverified. A direct server command bypasses the entrypoint. |

Use `admissionUnchanged` values `image`, `securityContext`, `volumes` and `startup` only when verified. The [permission decisions](checks.md#postgresql-remount-permissions) cover the mode restriction on the declared directory. Other access checks remain separate.

### Profile for an existing cluster

The target owner writes the profile once per cluster and updates it when the cluster changes.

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

| Field | Source |
|---|---|
| `site`, `revision` | Names chosen by the target owner. The report repeats them. |
| `platform`, `kubelet`, `runtime` | `kubectl get nodes -o wide -L kubernetes.io/arch`. The kubelet version is written without the leading `v`, and the runtime without its version. |
| `admissionUnchanged` | A field is listed only when no mutating webhook or mutating admission policy of the cluster changes it. `kubectl get mutatingwebhookconfigurations` lists the webhooks. |

- An omitted `admissionUnchanged` value makes the affected checks unknown.
- `kubelet.nonroot` and [`storage.permissions`](checks.md#postgresql-remount-permissions) support kubelet `1.37` with containerd. Outside that combination, the non-root check returns unknown when `runAsNonRoot` is true and the permission check returns unknown for configured subjects.
- The profile describes one pool. A cluster with nodes of both architectures is not supported.

## Application contract

The application owner declares what the app needs. The resolver must establish whether the target provides it. The example requires a startup read in one Deployment container.

```json
{
  "apiVersion": "kubepact.dev/v1alpha1",
  "requirements": [{
    "id": "startup.config",
    "subject": "prod/Deployment/gateway/app/api",
    "phase": "startup",
    "operation": "read",
    "path": "/etc/app/config"
  }]
}
```

- Preserve each requirement ID across releases. A requirement applies to a subject, phase, operation, argument and optional condition.
- Keep approved mandatory requirements active until an authorized change retires them.
- A new trace may suggest additional requirements. A missing trace cannot remove a reviewed one.

## Validation

| Condition | Response |
|---|---|
| Unknown KubePact schema version, conflicting object identity or invalid type | Tool error |
| Repeated key in a KubePact file, an image index or a blob | Tool error |
| Repeated key in rendered YAML | The last value applies, and the report lists an [assumption](../mvp.md#repeated-keys) |
| Valid evidence source omitted or a field unavailable | Affected assertion is unknown |
| Unfamiliar Kubernetes feature | Preserve object identity and list affected coverage gaps |
| Workload inventory empty or unsupported | Incomplete coverage |

All KubePact-owned JSON documents carry `apiVersion`. Examples illustrate the v1alpha1 design. The implemented readers accept only the [MVP](../mvp.md#scope) subset defined by the files in `schemas/`.

Errors in rendered YAML name the document and the field path or line. They never contain input values.
