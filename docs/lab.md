# First end-to-end demo

This is the planned acceptance protocol for M0. The checker and harness are still to be built.

Can the checker predict a startup read failure caused by an image change, identify a working control and abstain when evidence is withheld?

```mermaid
sequenceDiagram
    participant H as Lab harness
    participant C as Offline checker
    participant K as Temporary kind cluster
    participant P as File probe
    H->>K: Create isolated lab and verify profile
    H->>C: Supply synthetic cases A through D
    C-->>H: Return the predictions
    H->>H: Freeze reports before any test Pod starts
    loop Each case in isolation
        H->>K: Load verified image and create Pod
        K->>P: Start with effective credentials
        P-->>H: Report identity and open outcome
        K-->>H: Return admitted fields, image ID and events
        H->>H: Match observations to frozen prediction
    end
    H->>K: Remove resources owned by this run
```

## Lab profile

| Item | Initial target |
|---|---|
| Runner | Disposable Linux runner, one native architecture, bounded lifetime |
| Cluster | [kind v0.33.0](https://github.com/kubernetes-sigs/kind/releases/tag/v0.33.0), Kubernetes 1.37.0, bundled containerd |
| Node image | `kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5` |
| Logical subject | `lab/Pod/gateway/app/api` |
| Requirement | `startup.config` reads `/etc/app/config` during startup |
| Safety | Private generated kubeconfig, dedicated namespace, synthetic inputs, no production connectivity |

Pin the kind binary for the runner architecture. Record actual kubelet and runtime versions, kernel, architecture, feature gates and admission settings. Stop if cluster identity or profile differs. Follow the [lab isolation rules](security.md#disposable-lab).

## Controlled inputs

- Build two images with the same statically linked probe and identical filesystem layers. Change only OCI `User` from `1000:1000` to `1001:1001`. Confirm the config digests differ.
- Use a regular synthetic file owned by `1000:1000`, mode `0400`, searchable parents and an executable probe. Avoid any mount over that path.
- Drop all capabilities and disallow privilege escalation. Use digest-pinned images, `restartPolicy: Never` and `imagePullPolicy: Never`.
- Have the probe report its initial UID, GID and groups and a fixed result for its file open. Never print file contents.

## Expected outcomes

Each row assumes no unrelated gate failures. Exit codes are ordered as default and strict.

| Case | Change | Predicted read | Exit codes | Expected independent observation |
|---|---|---|---|---|
| A | Healthy image | Pass | 0 / 0 | UID 1000 opens the file |
| B | Rebuilt image | Fail | 1 / 1 | UID 1001 starts and gets `EACCES` |
| C | Image B with explicit UID and GID 1000 | Pass | 0 / 0 | Same digest as B, UID 1000 opens the file |
| D | Withhold the local layout from the checker only | Unknown | 0 / 2 | Same Pod spec as B, UID 1001 still gets `EACCES` |

Case C tests the explanation in isolation. It does not prescribe a production UID. Case D supplies a valid image reference with no layout. A corrupted layout would test an integrity error.

## Independent verification

1. Generate all inputs. Assign each case a run ID. Freeze predictions and evaluation context before starting test Pods. Preserve expected nonzero statuses as data.
2. Load the same images into the cluster. Verify the preloaded digests are resolvable. Run Pods serially and remove the previous Pod before reusing its name.
3. Record admitted fields, image identity, status, events and probe output by Pod UID. Allow 90 seconds per case. If the runtime reports a config ID, verify the descriptor chain.
4. Match by case ID, assertion key and verified input identity. Record what was deliberately withheld in D. Use the observed file open to judge the prediction.
5. Save a sanitized results table. Tear down only resources created by this run on success, failure or interruption. Confirm cleanup.

## Acceptance

| Observation | Classification |
|---|---|
| A–C match their predictions and D abstains with the correct gate behavior | Required controls satisfied if the input identities and cleanup also check out |
| Predicted access differs from the probe result | Mismatch. Investigate both false passes and false failures. |
| Pull failure, wrong image, admission rejection, unrelated security denial, timeout or probe crash | Inconclusive read comparison. Preserve the stage and evidence. |

Any skipped or inconclusive required case prevents success. Reduce each discrepancy to a regression fixture before extending support.

[Check semantics](checks.md#file-access-at-startup) · [Validation](validation.md) · [Milestones](roadmap.md#milestones)
