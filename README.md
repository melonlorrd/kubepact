# KubePact

KubePact is an offline checker for Kubernetes releases. It compares a candidate release with the last healthy one, for a specific target cluster, and reports requirements the candidate would break. Each finding includes its evidence. Missing evidence is reported as unknown.

**Status:** the command and the platform check are implemented. The non-root check, which is the current MVP, is planned. No prediction is confirmed on a real cluster yet.

## Example

Prometheus Operator `v0.95.1` was published with an image index that lists only `linux/amd64`. Upgrading `kube-prometheus-stack` from `92.22.0` to `93.0.0` therefore fails on ARM64 nodes and succeeds on AMD64 nodes.

| Target | Baseline `92.22.0` | Candidate `93.0.0` | Result |
|---|---|---|---|
| ARM64 | `linux/arm64` available | `linux/arm64` missing | pass → fail |
| AMD64 | `linux/amd64` available | `linux/amd64` available | pass |
| ARM64, index not supplied | `linux/arm64` available | No evidence | unknown |

The current [MVP](docs/mvp.md) adds a second failure: a Dex upgrade that stalls because the new image names its user instead of numbering it. Its predictions will be verified on real clusters.

## Documentation

- [MVP](docs/mvp.md): scope, contracts, tasks and exit criteria
- [Documentation index](docs/README.md): specification, testing and background
- [AGENTS.md](AGENTS.md): reference for coding agents
