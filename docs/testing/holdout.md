# Unseen chart upgrades

## Scope and selection

Freeze evaluator 0.12.0 at `c8e1499` before inspecting the holdout. Measure one operator decision, whether the Kubernetes API will accept an in-place change to the selector on the same Deployment. This exercise tests predictions against an independent API server. The project author selected the protocol.

Use the public Traefik, Jetstack, Grafana and Prometheus Community Helm indexes. Within each repository take the first six chart pairs, ordered by chart name then newest major boundary first. Include only stable numeric versions with an HTTPS archive and a SHA-256 digest. Pair the last release in one major with the first in the next major. Exclude names and version pairs already present in the project's chart locks. Fix the selection before rendering. Do not replace a failed download, digest mismatch, failed render or pair without a comparable Deployment.

Use release name `app`, namespace `apps`, default values and Kubernetes 1.37.0. Render the candidate with upgrade semantics. For every ordinary apps/v1 Deployment with the same identity on both sides, retain the selector and Pod labels. Replace the rest with the same synthetic zero-replica template on both sides. Send no public chart code, credentials or images to a running workload.

## Independent observation

Seal predictions before starting the offline guest. Create each reduced baseline in isolation. Submit the matching candidate as a server-side dry-run update in that guest. Count an accepted update or an immutable selector rejection as conclusive. Treat every other result separately. Record the exact decision for `deployment.selector`, unknowns, tool errors, missed rejections and incorrect blocks. Verify guest deletion and the sealed inputs before scoring.

This study excludes new or removed workloads, application health, rollout order, storage behavior and other API fields. It cannot establish accuracy for a complete Helm upgrade.
