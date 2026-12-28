# Lab protocol

The lab compares the four [MVP acceptance cases](../mvp.md#acceptance-cases) with real upgrades in disposable kind clusters. The harness is not implemented.

## Environment

| Item | Value |
|---|---|
| Runners | One disposable ARM64 and one disposable AMD64 Linux host or VM. No emulation. |
| Cluster | [kind v0.33.0](https://github.com/kubernetes-sigs/kind/releases/tag/v0.33.0), Kubernetes 1.37.0, bundled containerd |
| Node image | `kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5` |
| Chart | `kube-prometheus-stack` from `https://prometheus-community.github.io/helm-charts` |
| Release | Name `kps`, namespace `monitoring`, same Helm values as `lab/collect.sh` |
| Network | Public registry access for image pulls. No production connectivity. |

[Lab isolation rules](../spec/security.md#disposable-lab) apply.

## Procedure

1. Record hashes of the inputs, predictions and evaluation context for all four cases. No cluster upgrade precedes this step.
2. Create a cluster on each runner with a private kubeconfig. Record kubelet, containerd, kernel and architecture. Stop on a profile mismatch.
3. For each case, install chart `92.22.0` in a fresh cluster and wait for the operator Deployment to become available. A failed baseline makes the case inconclusive.
4. Apply the candidate. Allow 5 minutes for the operator rollout. The Helm exit status is not evidence of a successful rollout.
5. Record the Pod image, image ID, waiting reason, message, events and Deployment conditions.
6. Compare the observations with the recorded predictions.
7. Delete only the clusters created by this run, on success, failure or interruption. Confirm deletion.

`withheld` uses the same cluster state as `broken`. One observation serves both cases.

## Expected observations

| Case | Operator rollout |
|---|---|
| `broken`, `withheld` | New Pod reports `ErrImagePull` or `ImagePullBackOff` with a platform mismatch message |
| `other-cluster` | New Pod becomes ready |
| `repaired` | New Pod becomes ready |

## Classification

| Observation | Result |
|---|---|
| `broken`, `other-cluster` and `repaired` match, and `withheld` returns unknown | Correctness gate passed, subject to verified inputs and cleanup |
| Rollout outcome contradicts a prediction | Mismatch |
| Rate limit, network failure, wrong digest, admission rejection, insufficient resources or unrelated crash | Inconclusive |

A skipped or inconclusive case fails the gate. Each mismatch is reduced to a regression fixture.

Failures of Pods created by the operator are recorded separately. The checker reports their images as [unassessed](../mvp.md#unassessed-images).
