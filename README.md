# KubePact

KubePact is an offline checker for Kubernetes releases. It compares a candidate release with the last healthy one, for a specific target cluster, and reports requirements the candidate would break. Each finding includes its evidence. Missing evidence is reported as unknown.

**Status:** the command, the non-root check and the platform check are implemented. The non-root predictions matched real upgrades on one [tested environment](docs/testing/lab.md#recorded-run). The platform check is not confirmed on a cluster.

## Example

The Dex image changed its user from `1001:1001` to the name `dex:dex` in `v2.45.0`. With `runAsNonRoot: true` and no `runAsUser`, the kubelet cannot verify that a named user is not root and refuses to start the container. Upgrading the Dex chart from `0.24.1` to `0.25.2` therefore stalls the rollout.

| Candidate `0.25.2` | Result |
|---|---|
| `runAsNonRoot: true` | pass → fail, the image user `dex:dex` is a name |
| `runAsNonRoot: true` and `runAsUser: 1001` | pass |
| `runAsNonRoot: true`, image details missing | pass → unknown |

The `oci.platform` check compares the platforms in an image index with the target. An index that lists only `linux/amd64` fails an ARM64 target. The [MVP](docs/mvp.md) documents both checks.

## Documentation

- [MVP](docs/mvp.md): scope, contracts, tasks and exit criteria
- [Documentation index](docs/README.md): specification, testing and background
- [AGENTS.md](AGENTS.md): reference for coding agents
