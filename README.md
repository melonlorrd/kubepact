# KubePact

KubePact is an **offline Kubernetes upgrade safety checker**. It compares the last healthy release with a proposed upgrade before rollout. It checks whether workloads will still mount the same data, whether Services can route to both generations of Pods and whether Kubernetes can accept changes to Deployment selectors and StatefulSet fields.

The checker reads rendered manifests, a target cluster profile and optional image evidence. It never connects to a cluster or registry. Each finding includes its evidence. Missing evidence stays `unknown`.

[Download the interactive PostgreSQL demo](https://github.com/melonlorrd/kubepact/releases/download/v0.0.1/kubepact-demo.html) and open the HTML file in a browser. Try changing a volume, renaming a column or bypassing the image entrypoint. The demo replays eight recorded plans offline and needs no installation.

The [FAQ](docs/faq.md) covers setup, comparisons with existing tools, GitOps workflows and accuracy limits.

## Install

Download the [v0.0.1 preview](https://github.com/melonlorrd/kubepact/releases/tag/v0.0.1) for Linux AMD64, Linux ARM64 or macOS ARM64. The checker is a standalone binary. The optional `kubepact-images` command collects public image metadata.

Run this in a POSIX shell with `curl` and either `sha256sum` or `shasum`. It selects the platform, verifies the checksum and installs the checker in `~/.local/bin`. To install the collector as well, repeat with `tool=kubepact-images`.

```sh
(
  set -eu
  tool=kubepact
  case "$(uname -s)-$(uname -m)" in
    Linux-x86_64) target=linux-amd64 ;;
    Linux-aarch64|Linux-arm64) target=linux-arm64 ;;
    Darwin-arm64) target=darwin-arm64 ;;
    *) echo "Unsupported platform" >&2; exit 1 ;;
  esac
  base=https://github.com/melonlorrd/kubepact/releases/download/v0.0.1
  file=$tool-$target
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  cd "$tmp"
  curl -fsSL "$base/$file" -o "$file"
  curl -fsSL "$base/SHA256SUMS" -o SHA256SUMS
  awk -v file="$file" '$2 == file { print $1 "  " file; n++ } END { exit n != 1 }' SHA256SUMS > check
  if command -v sha256sum >/dev/null; then
    sha256sum -c check
  else
    shasum -a 256 -c check
  fi
  mkdir -p "$HOME/.local/bin"
  install -m 755 "$file" "$HOME/.local/bin/$tool"
  "$HOME/.local/bin/$tool" --version
)
```

Add `export PATH="$HOME/.local/bin:$PATH"` to your shell profile if needed. The checker prints `kubepact 0.0.1`. Reports identify the separate decision engine as evaluator 0.12.0. The macOS binary has no Apple notarization. To build from source, use the Go version in [go.mod](go.mod).

## Try an upgrade

In the [ARM64 storage lab](docs/testing/lab.md#recorded-storage-run), Helm reported success and Pods became ready for both Nexus and pgAdmin. Only pgAdmin retained access to the test data. KubePact predicted the difference from the manifests.

The examples use the manifests and profile in the [v0.0.1 source tree](https://github.com/melonlorrd/kubepact/tree/v0.0.1). From its root, use the installed command or build a local copy with Go.

```sh
if ! command -v kubepact >/dev/null; then
  go build -o ./kubepact ./cmd/kubepact
  export PATH="$PWD:$PATH"
fi
kubepact check testdata/storage/releases/nexus3-5.28.0/rendered.yaml \
  --baseline testdata/storage/releases/nexus3-4.45.1/rendered.yaml \
  --upgrade --namespace apps --profile testdata/storage/profiles/arm64.json
```

Expect exit code **1**. The report includes this finding.

```text
FAIL   storage.continuity   apps/Deployment/app-nexus3/app/nexus3
       fail            STORAGE_UNUSED

       Path           /nexus-data
       Baseline       claim app-nexus3-data
                      folder /
       Candidate      claim not mounted
       Impact         Replacement Pods may start without access to the previous data.
       Action         Keep the original claim mounted or verify a migration before rollout.
```

The new Pod uses `data-app-nexus3-0`. Before rolling out, preserve the old claim or plan a data migration. The finding identifies a lost mount. Whether the old claim is deleted depends on the deployment. The [lab run](docs/testing/lab.md#storage-protocol) used a substitute ARM64 baseline image and local-path storage.

## Check the rollout order

```sh
kubepact check testdata/upgrade/new.yaml --baseline testdata/upgrade/old.yaml \
  --upgrade --namespace apps --profile testdata/storage/profiles/arm64.json
```

Both releases work with their own Service. During the upgrade, the old Pods lack the new port name and the new Pods lack the old one. `SERVICE_TRANSITION_GAP` shows both directions. Keep a shared target name through the transition.

This example exits **0** with warnings. Both examples omit image metadata, so platform coverage remains unknown. The [operator guide](docs/guide.md) covers preparing your own inputs, interpreting findings and collecting optional image evidence.

## Check whether a new database can read existing data

This offline example reuses an initialized PostgreSQL 17.6 directory with PostgreSQL 18.1. The [profile](testdata/upgrade/postgres/profile.json) declares the physical formats for three pinned image indexes. Both snapshots are included.

```sh
pg=testdata/upgrade/postgres
kubepact check "$pg/new.yaml" --baseline "$pg/old.yaml" --upgrade \
  --namespace major --profile "$pg/profile.json" \
  --baseline-images "$pg/baseline" --images "$pg/current"
```

Expect exit **1**. `UPGRADE_FORMAT_INCOMPATIBLE` identifies the immediate startup risk. `ROLLBACK_FORMAT_INCOMPATIBLE` applies if the new server writes its own format and the previous version must read it. Test a [supported PostgreSQL upgrade path](https://www.postgresql.org/docs/18/upgrading.html) before switching. The snapshots omit image configs, so data path and image rollback warnings remain.

## Check a database migration

An old query needs `records.payload`. The new query reads `records.body`. Compare a column rename and an additive change with the same database images.

```sh
pg=testdata/upgrade/postgres
kubepact check "$pg/schema/rename.yaml" --baseline "$pg/schema/old.yaml" --upgrade \
  --namespace rename --profile "$pg/schema/profile.json" \
  --baseline-images "$pg/baseline" --images "$pg/current"
```

Expect exit **1** and `ROLLBACK_SCHEMA_MISSING` for `/data#records.payload`. Use `additive.yaml` and `--namespace additive` for the control, which exits **0** with image warnings. The [trusted profile](docs/spec/inputs.md#schema-migration-evidence) declares what remains available after migration. The checker does not parse or execute SQL.

## Check a PostgreSQL remount

The example replaces PostgreSQL 17.6 with 17.7 on a PVC containing an initialized database. The new Pod starts `postgres` directly. The [profile](testdata/upgrade/postgres/permissions/profile.json) declares that the volume supports recursive permission changes and the reviewed image entrypoint restores the directory mode.

```sh
pg=testdata/upgrade/postgres
kubepact check "$pg/permissions/direct.yaml" --baseline "$pg/permissions/old.yaml" \
  --upgrade --namespace apps --profile "$pg/permissions/profile.json" \
  --baseline-images "$pg/baseline" --images "$pg/current"
```

Expect exit **1**. `VOLUME_MODE_CONFLICT` identifies `/data/pg`. The remount adds group write permission and the command bypasses the entrypoint. Substitute `entrypoint.yaml` for `direct.yaml` to get exit **0** with separate image warnings. Add `--format json` to see `VOLUME_MODE_RESTORED` on the passing check. Review the [storage and startup assumptions](docs/guide.md#review-postgresql-remounts) before using this check.

## Check rollback safety

In the [rollback lab](docs/testing/lab.md#rollback-recovery), Helm restored the original image and the same PVC. The old reader could no longer read the upgraded data. KubePact predicted the incompatibility using [declared formats](docs/spec/inputs.md#target-profile) and independent image snapshots.

The following example needs only the two renders and a profile. It changes a ConfigMap value and makes the object immutable.

```sh
kubepact check testdata/upgrade/recovery/new.yaml \
  --baseline testdata/upgrade/recovery/old.yaml --upgrade \
  --namespace apps --profile testdata/storage/profiles/arm64.json
```

Expect exit **1** and `ROLLBACK_CONFIG_FROZEN`. The previous release would need to restore the old value. Use versioned configuration names and preserve the earlier configuration for rollback.

## Review a pull request

Add `--format markdown` to any example for a compact summary with failures first, affected workloads, impact and suggested actions. Use `--format json` for complete machine-readable evidence.

The [advisory CI guide](docs/ci.md) includes an opt-in [GitHub Actions workflow](examples/ci/github-actions.yml). It shows findings without blocking the job. An invalid input or failed checker stops the review.

## Operational use cases

In a [survey of 100 major chart upgrades](docs/testing/use-cases.md#stateful-upgrade-repeat), 80 pairs produced verdicts. Five pairs had concrete failures and four more had routing warnings. The [chart observations](docs/testing/use-cases.md#lab-observations) and [stateful upgrade lab](docs/testing/lab.md#recorded-stateful-run) show how an operator can use those findings.

| Decision | Example |
|---|---|
| Check whether an in-place update is possible | Jiralert 0.2.0 → 1.0.0 changed an immutable selector for release `app`. The same chart versions kept it stable for release `jiralert`. |
| Review a storage increase | Kafka 26.4.4 changes the StatefulSet claim template when the controller request increases. Check expansion on the existing PVCs separately. |
| Plan a storage migration | Loki kept the mount path and changed the StatefulSet names. In the lab, replacement Pods used new claims while both original claims stayed bound. |
| Choose a rollout order | A Tempo listener moved from 3100 to 3200. Updating Pods first broke the lab HTTP probe. Staging a named Service target kept the probe working. |

`sh lab/use-cases.sh cases` builds KubePact and replays these examples and [five public reports](docs/testing/use-cases.md#operator-reports). It downloads pinned chart archives and uses local Helm rendering. No cluster is required.

## Coverage and limits

In a [test of unseen chart upgrades](docs/testing/holdout.md), KubePact predicted one immutable Deployment selector rejection and 37 accepted updates. The Kubernetes API agreed on all 38 reduced updates. This test covered selector changes only.

In the [accuracy study](docs/testing/accuracy.md), the default gate caught one of 13 reduced incident reports. In a separate PostgreSQL lab, plain manifests exposed a changed claim. [Declared physical formats](docs/testing/accuracy.md#observed-results-with-declarations) exposed a major-version startup failure. Adding [reviewed schema evidence](docs/testing/accuracy.md#schema-evidence-follow-up) caught an old query broken by a column rename. The gate allowed all three working controls. Those six cases required the lab to repair a remount issue that the earlier checks missed. In a [separate remount experiment](docs/testing/accuracy.md#repeat-with-permission-declarations), the permission check identified all three failed starts and allowed all six working controls with reviewed evidence.

- [Upgrade checks](docs/mvp.md#upgrade-checks) also cover Helm hook dependencies, stale configuration, image data paths, rollback evidence, same-node dependencies and exclusive writers.
- [Image checks](docs/mvp.md#reference-incident) cover platform availability and kubelet non-root enforcement. The non-root predictions matched a [real Dex upgrade](docs/testing/lab.md#recorded-run). Platform predictions remain unconfirmed on a cluster.
- `kubepact-images` is a separate registry collector. Pass partial results to `kubepact check --images` to see which [image lookups failed](testdata/collection/report.json).
- `sh lab/examples.sh` builds both commands and runs 42 offline cases with local evidence. It requires Go, a POSIX shell and jq.

Use the report for advisory review. A successful check cannot establish application readiness, data integrity or uninterrupted service. The [MVP](docs/mvp.md) defines supported inputs and acceptance criteria. The [documentation index](docs/README.md) covers the specification, testing and design decisions.

## License

KubePact is available under the [MIT License](LICENSE).
