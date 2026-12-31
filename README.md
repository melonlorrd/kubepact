# KubePact

KubePact is an offline checker for Kubernetes releases. It compares a candidate release with the last healthy one, for a specific target cluster, and reports requirements the candidate would break. Each finding includes its evidence. Missing evidence is reported as unknown.

The checker covers non-root enforcement, platforms and storage. The [upgrade checks](docs/mvp.md#upgrade-checks) also examine mixed-version routing, hooks, immutable selectors, configuration refresh, image data paths, rollback evidence, same-node dependencies and exclusive writers. The non-root predictions matched real upgrades on one [tested environment](docs/testing/lab.md#recorded-run). The storage predictions for two charts, `nexus3` and `pgadmin4`, matched [real upgrades](docs/testing/lab.md#recorded-storage-run) on the same platform. A [disposable ARM64 k3s lab](docs/testing/lab.md#recorded-upgrade-run) exercised all eight upgrade checks in 19 synthetic cases. All 15 concrete predictions matched, three warnings were observed and one case remained unresolved. The platform check is not confirmed on a cluster.

## Example

The Dex image changed its user from `1001:1001` to the name `dex:dex` in `v2.45.0`. With `runAsNonRoot: true` and no `runAsUser`, the kubelet cannot verify that a named user is not root and refuses to start the container. Upgrading the Dex chart from `0.24.1` to `0.25.2` therefore stalls the rollout.

| Candidate `0.25.2` | Result |
|---|---|
| `runAsNonRoot: true` | pass → fail, the image user `dex:dex` is a name |
| `runAsNonRoot: true` and `runAsUser: 1001` | pass |
| `runAsNonRoot: true`, image details missing | pass → unknown |

The `oci.platform` check compares the platforms in an image index with the target. An index that lists only `linux/amd64` fails an ARM64 target.

The `storage.continuity` check follows each claim mounted by the baseline and reports when the candidate no longer mounts the same folder of it. With the `mail` chart, `3.6.1` to `5.2.1`, the queue folder moves from `/` to `/spool` on the same claim, so the check fails although `helm upgrade` succeeds and the Pod becomes ready. It needs `volumes` in `admissionUnchanged`. The [MVP](docs/mvp.md) documents the checks.

## Try an upgrade

```sh
go build -o ./kubepact ./cmd/kubepact
./kubepact check testdata/upgrade/new.yaml --baseline testdata/upgrade/old.yaml \
  --upgrade --namespace apps --profile testdata/storage/profiles/arm64.json
```

Both versions resolve their own Service target. The old Pods lack the new port name and the new Pods lack the old name. The report shows both directions under `SERVICE_TRANSITION_GAP`. Without image evidence it also reports the missing index.

`sh lab/examples.sh` builds both commands and runs 16 offline cases with local evidence. It requires Go, a POSIX shell and jq. The [example profile](testdata/upgrade/profile.json) supplies two node label sets and a declared application lock. [Public chart results](docs/testing/upgrade-trial.md) cover both ARM64 and AMD64 metadata.

If image collection is incomplete, pass the partial directory to `kubepact check --images`. The [offline report](testdata/collection/report.json) distinguishes a missing manifest response from an access denial and lists the affected containers. The checker makes no registry requests.

## Operational use cases

In a [survey of 100 major chart upgrades](docs/testing/use-cases.md#survey-results), 80 pairs produced verdicts. Four pairs had concrete failures and four more had routing warnings. The [lab observations](docs/testing/use-cases.md#lab-observations) show how an operator can use those findings.

| Decision | Example |
|---|---|
| Check whether an in-place update is possible | Jiralert 0.2.0 → 1.0.0 changed an immutable selector for release `app`. The same chart versions kept it stable for release `jiralert`. |
| Plan a storage migration | Loki kept the mount path and changed the StatefulSet names. In the lab, replacement Pods used new claims while both original claims stayed bound. |
| Choose a rollout order | A Tempo listener moved from 3100 to 3200. Updating Pods first broke the lab HTTP probe. Staging a named Service target kept the probe working. |

`sh lab/use-cases.sh cases` builds KubePact and replays these examples and [four public reports](docs/testing/use-cases.md#operator-reports). It downloads pinned chart archives and uses local Helm rendering. No cluster is required.

## Documentation

- [Check a Helm upgrade](docs/guide.md): step by step
- [MVP](docs/mvp.md): scope, contracts, tasks and exit criteria
- [Documentation index](docs/README.md): specification, testing and background
- [AGENTS.md](AGENTS.md): reference for coding agents
