# Roadmap

The [MVP](../mvp.md) is the only scheduled work. Later checks are ordered by evidence from the [usefulness gate](incidents.md#usefulness-gate).

## Candidate work

| Capability | Evidence required |
|---|---|
| Missing configuration keys: a container references a ConfigMap or Secret key that the target does not provide. Only key names are compared. First candidate after the MVP. | A selected report or direct observation with this failure |
| `config.env-refresh` and `linux.dac.read` | Selected reports that the check would have detected |
| Cluster confirmation of `oci.platform` | Native ARM64 and AMD64 runners |
| Images started by operators | The same blind spot in more than one selected report. The [platform incident](../spec/checks.md#platform-incident) is the first example. Four [known failures](known-failures.md#observations) concern workloads created by a controller or operator. |
| Declared image volumes: a new image keeps its data in a folder that is not on the mounted claim | A passed [trial with image data](../mvp.md#trial-with-image-data). The budibase case of the [known failures](known-failures.md#effect-of-image-data) is the first example. |
| Multiple pools | A mixed-architecture target with a known failure |
| Policy packs | A second team with rules to share |
| Registry credentials for [image data](../mvp.md#image-data) | Releases with private images that a user wants to check |
| Live snapshots and renderer adapters | Repeated missing facts that local inputs cannot supply. Image data from public registries is [implemented](../mvp.md#image-data). In the [plain file trial](plain-trial.md#missing-image-data), `kubelet.nonroot` lacked image data for 5 of 28 results and `oci.platform` for 44 of 45. For the [known failures](known-failures.md#effect-of-image-data), image data turns 2 of 10 cases into reported failures, one of them only after a repeated key is resolved. |
| Admission and scheduling analysis | Reproducible failures caused by injected containers, capacity, quota or placement |
| Volume ownership, writes and node facts | Controls for the runtime, volume driver, paths and operations |
| External scanners and optional AI | Demonstrated value beyond existing tools, within the [security boundaries](../spec/security.md#future-integrations) |

## Infrastructure impact

The model supports the following comparisons. Only the first is in the MVP.

| Comparison | Fixed | Varied |
|---|---|---|
| Release regression | Target and evaluator | Healthy and proposed releases |
| Cluster upgrade impact | Workloads and evaluator | Current, transitional and proposed profiles |
| Environment difference | Release and evaluator | One approved profile per environment |
| Combined change | Evaluator | Both releases on both profiles |

Cross-client analysis requires explicit subject mapping and permission to use both evidence sets.
