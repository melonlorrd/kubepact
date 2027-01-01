# Unseen chart upgrades

## Scope and selection

Freeze evaluator 0.12.0 at `c8e1499` before inspecting the holdout. Measure one operator decision, whether the Kubernetes API will accept an in-place change to the selector on the same Deployment. This exercise tests predictions against an independent API server. The project author selected the protocol.

Use the public Traefik, Jetstack, Grafana and Prometheus Community Helm indexes. Within each repository take the first six chart pairs, ordered by chart name then newest major boundary first. Include only stable numeric versions with an HTTPS archive and a SHA-256 digest. Pair the last release in one major with the first in the next major. Exclude names and version pairs already present in the project's chart locks. Fix the selection before rendering. Do not replace a failed download, digest mismatch, failed render or pair without a comparable Deployment.

Use release name `app`, namespace `apps`, default values and Kubernetes 1.37.0. Render the candidate with upgrade semantics. For every ordinary apps/v1 Deployment with the same identity on both sides, retain the selector and Pod labels. Replace the rest with the same synthetic zero-replica template on both sides. Send no public chart code, credentials or images to a running workload.

## Independent observation

Seal predictions before starting the offline guest. Create each reduced baseline in isolation. Submit the matching candidate as a server-side dry-run update in that guest. Count an accepted update or an immutable selector rejection as conclusive. Treat every other result separately. Record the exact decision for `deployment.selector`, unknowns, tool errors, missed rejections and incorrect blocks. Verify guest deletion and the sealed inputs before scoring.

This study excludes new or removed workloads, application health, rollout order, storage behavior and other API fields. It cannot establish accuracy for a complete Helm upgrade.

## Results

On 2027-01-01 the [isolated ARM64 guest](../../lab/results/20270101T105545Z-holdout/node.json) ran K3s v1.37.0+k3s1. The [selection](../../lab/holdout/charts.lock) includes six pairs each from Traefik, Grafana and Prometheus Community and the one eligible Jetstack pair. Both chart versions had to be absent from the previous locks for that chart. All 38 archives matched their recorded digests and rendered with Helm 4.3.3. The [pair register](../../lab/results/20270101T105545Z-holdout/pairs.tsv) retains Grafana 2.3.5 to 3.0.0 with no comparable Deployment.

| Kubernetes API result | Predicted immutable | Predicted stable | Unknown |
|---|---:|---:|---:|
| Immutable selector rejection | 1 | 0 | 0 |
| Update accepted | 0 | 37 | 0 |

Grafana 4.6.3 to 5.0.0 changed the selector from `app` and `release` to `app.kubernetes.io/name` and `app.kubernetes.io/instance`. The [old](../../lab/results/20270101T105545Z-holdout/bundle/pair11-01/old.yaml) and [new](../../lab/results/20270101T105545Z-holdout/bundle/pair11-01/new.yaml) selectors each match their own Pod template. The API rejected the change on the existing Deployment.

There were no incorrect blocks, missed selector rejections or tool errors in the [38 comparisons](../../lab/results/20270101T105545Z-holdout/results.tsv). Every report also had an unrelated missing image index. Only one update failed. Multiple chart versions share templates and dependencies. This narrow sample cannot establish broad upgrade accuracy or satisfy the original [usefulness gate](../mvp.md#exit-criteria).

## Reproduction

- `sh lab/holdout_test.sh` builds the CLI and replays the saved inputs and scores offline.
- `sh lab/holdout/run.sh` downloads the locked charts, verifies their digests and performs a fresh [isolated lab run](lab.md#guest-safeguards). It requires the lab host, Bash, Go, Helm, curl, shasum and jq. To use local archives, set `KUBEPACT_ARCHIVES` to a directory whose file names are the archive SHA-256 values without a prefix.
- Run revision `f0ff896` recorded [hashes](../../lab/results/20270101T105545Z-holdout/predictions.sha256) before boot and checked them after VM deletion. The evaluator implementation was unchanged from the frozen revision. The guest received the reduced deployments and observer only.
