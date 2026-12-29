# Lab protocol

The lab compares the four [MVP acceptance cases](../mvp.md#acceptance-cases) with real upgrades in disposable kind clusters. The harness is not implemented.

## Environment

| Item | Value |
|---|---|
| Runner | One disposable ARM64 Linux VM, such as the VM of a container engine on an Apple silicon Mac. No emulation. |
| Cluster | [kind v0.33.0](https://github.com/kubernetes-sigs/kind/releases/tag/v0.33.0), Kubernetes 1.37.0, bundled containerd |
| Node image | `kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5` |
| Chart | `dex` from `https://charts.dexidp.io` |
| Release | Name `dex`, namespace `dex`, same Helm values as the [fixtures](../mvp.md#non-root-cases) |
| Network | Public registry access for image pulls. No production connectivity. |

- [Lab isolation rules](../spec/security.md#disposable-lab) apply.
- The harness writes a private kubeconfig in its own temporary directory and passes it explicitly to every command. It never reads or changes the default kubeconfig.
- AMD64 is not tested. The report lists it as skipped work.

## Procedure

1. Record hashes of the inputs, predictions and evaluation context for all four cases. No cluster upgrade precedes this step.
2. Create a cluster with a unique name. Record kubelet, containerd, kernel and architecture. Stop on a profile mismatch.
3. Install chart `0.24.1` with `runAsNonRoot: true` and wait for the Deployment to become available. A failed baseline makes the case inconclusive.
4. Apply the candidate. Allow 5 minutes for the rollout. The Helm exit status is not evidence of a successful rollout.
5. Record the Pod image, image ID, waiting reason, message, events and Deployment conditions.
6. Compare the observations with the recorded predictions.
7. Delete only the clusters created by this run, on success, failure or interruption. Confirm deletion.

Steps 2–5 run in a fresh cluster for each of `broken`, `repaired` and `unenforced`. `withheld` uses the same cluster state as `broken`. One observation serves both cases.

## Expected observations

| Case | Dex rollout |
|---|---|
| `broken`, `withheld` | New Pod reports `CreateContainerConfigError` with `image has non-numeric user (dex)`. The previous Pod keeps running. |
| `repaired` | New Pod becomes ready |
| `unenforced` | New Pod becomes ready |

The check predicts only the kubelet decision. A ready Pod confirms more than the check claims.

## Classification

| Observation | Result |
|---|---|
| `broken`, `repaired` and `unenforced` match, and `withheld` returns unknown | Correctness gate passed, subject to verified inputs and cleanup |
| The kubelet decision contradicts a prediction | Mismatch |
| Rate limit, network failure, wrong digest, admission rejection, insufficient resources or unrelated crash | Inconclusive |

A skipped or inconclusive case fails the gate. Each mismatch is reduced to a regression fixture.
