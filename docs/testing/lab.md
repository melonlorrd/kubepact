# Lab protocol

The lab compares the four [MVP acceptance cases](../mvp.md#acceptance-cases) with real upgrades in disposable single-node k3s VMs. One run is [recorded](#recorded-run).

`sh lab/run.sh [output-dir]` runs the protocol. The default output directory is `lab/results/<UTC timestamp>`. An existing directory is refused.

## Environment

| Item | Value |
|---|---|
| Runner | Apple silicon Mac with macOS. Each case runs in a fresh ARM64 Debian 13 guest. No emulation. |
| VM tool | [vfkit-nix](https://github.com/melonlorrd/vfkit-nix) at commit `d9bae288d96eeeaa7e0eac8441cbc551b79c28a4`, built with Nix and called by path |
| VM definition | `lab/vf.nix`: one VM per case named `kubepact-<run>-<case>`, 2 CPUs, 4096 MiB, no shared folders, no data disk |
| Cluster | k3s `v1.37.0+k3s1`, one server that is also the worker. Traefik, the service load balancer, metrics-server and local storage are disabled. |
| Chart | `dex` from `https://charts.dexidp.io`, pinned by archive digest in `lab/collect.lock` |
| Release | Name `dex`, namespace `dex`, same Helm values as the [fixtures](../mvp.md#non-root-cases) |
| Network | The guest uses macOS NAT, so it reaches every network the Mac reaches. It pulls images from public registries. Disconnect the Mac from private networks before a run. |
| Requirements | Nix, Go, Helm, jq and network access |

- k3s embeds the upstream kubelet and its own containerd build. The profile accepts a kubelet `v1.37.0` with any `+` suffix and a `containerd://` runtime.
- [Lab isolation rules](../spec/security.md#disposable-lab) apply.
- No kubeconfig is written on the Mac and no `kubectl` runs there. Every `kubectl` and `crictl` call runs inside the VM through `vf <node> ssh`. `KUBECONFIG` and `HELM_KUBECONTEXT` are unset for the run.
- Helm runs only as `helm pull` and `helm template` on the Mac, with private `HELM_*_HOME` directories.
- `VF_HOME` is a new directory under `/tmp`, created by the run, so the VMs of the user are never listed or changed. The run refuses a `VF_HOME` that already contains VMs.
- AMD64 is not tested. The report lists it as skipped work.

## Procedure

1. Render the baseline and the three candidates from the digest-verified chart archives. Mask Secret values as `lab/collect.sh` does. The masked render must equal the `rendered.yaml` that the checker reads. The unmasked render is applied, stays in a private temporary directory and is never recorded.
2. Build the checker and run it for all four cases at a fixed `--as-of`. Exit codes 0 and 1 are predictions. Exit code 3 stops the run.
3. Write `predictions.sha256`, which covers the predictions, the input files, the profile, the cases, the lock, `lab/vf.nix`, the scripts, the checker binary and the tool commit. Make the predictions read-only. No VM starts before this file exists.
4. For `broken`, `repaired` and `unenforced`, one after another:
   1. Start a VM. Record kubelet, containerd, kernel, OS image and architecture. Stop the case as inconclusive on a profile mismatch.
   2. Apply the baseline and wait up to 5 minutes for the Deployment to become available. A failed baseline makes the case inconclusive.
   3. Apply the candidate. Poll up to 5 minutes. The new Pod is the one whose `pod-template-hash` belongs to the current Deployment revision, not the youngest.
   4. After a rejection, check again after 30 seconds that the container is still rejected and that the previous Pod is still ready. After a start, record readiness. Readiness does not decide the comparison.
   5. Require every `imageID` to contain the index digest from `release.json`. For a Pod without an `imageID`, read the repository digests through `crictl inspecti`. Another digest makes the case inconclusive.
   6. Write one observation with the Pod results, Deployment conditions and Pod events. Pod IPs, node names, UIDs and Secret data are not recorded.
   7. Delete the VM.
5. Verify `predictions.sha256` again and compare the observations with the predictions.

`withheld` uses the `broken` observation.

The VM is deleted right after its case and on exit, `HUP`, `INT` and `TERM`. Deletion is confirmed: the VM directory is gone and no process with the recorded `vfkit.pid` is alive. `VF_HOME` is removed only after every VM in it is confirmed gone. Otherwise the run keeps the directory, prints its path and exits nonzero. Nothing is stopped by name or pattern.

## Recorded run

The run is in `lab/results/20261229T110646Z`. The correctness gate passed.

| Case | Predicted | Observed | Result |
|---|---|---|---|
| `broken` | fail | Rejected with `CreateContainerConfigError`. The previous Pod stayed ready. | match |
| `repaired` | pass | Started and became ready | match |
| `unenforced` | inapplicable | Started and became ready | match |
| `withheld` | unknown | Uses the `broken` observation | match |

- Tested: kubelet `v1.37.0+k3s1`, `containerd://2.3.4-k3s1`, Debian 13, kernel `6.12.95`, ARM64.
- Not tested: AMD64, other Kubernetes distributions and versions, other charts, and `oci.platform` failures.

## Output

| File | Contents |
|---|---|
| `predictions/` | JSON report and exit code per case |
| `predictions.sha256` | Hashes recorded before the first VM starts |
| `observations/<case>.json` | Node information, baseline and candidate container, conditions, events and times |
| `summary.json`, `summary.md` | Case, predicted, observed and result, tested versions, skipped platforms and the gate |

Paths in the output are relative.

## Expected observations

| Case | Dex rollout |
|---|---|
| `broken`, `withheld` | The new Pod reports `CreateContainerConfigError` with a message that names `runAsNonRoot` and the non-numeric user `dex`. The previous Pod keeps running. |
| `repaired` | The new container starts |
| `unenforced` | The new container starts |

The check predicts only the kubelet decision. A ready Pod confirms more than the check claims.

## Classification

The container outcome is `started` when it has a container ID or a running or terminated state. It is `rejected` when it waits with `CreateContainerConfigError` and a message that contains `runAsNonRoot`. Anything else at the deadline, such as `ImagePullBackOff` or scheduling, is inconclusive and keeps its reason.

| Prediction for the candidate | Matches observation |
|---|---|
| `fail` | `rejected` |
| `pass`, `inapplicable` | `started` |
| `unknown` | Any conclusive observation. Valid only for `withheld`; another case that predicts `unknown` is a mismatch. |

The baseline prediction `pass` must match a started baseline container.

| Result | Meaning |
|---|---|
| Match | The observation agrees with the prediction |
| Mismatch | The kubelet decision contradicts a prediction |
| Inconclusive | Rate limit, network failure, wrong digest, profile mismatch, unavailable baseline, insufficient resources or unrelated crash |

The gate passes only when all four cases match and every VM is confirmed deleted. Each mismatch is reduced to a regression fixture.

| Exit code | Meaning |
|---|---|
| 0 | Gate passed |
| 1 | At least one mismatch |
| 2 | No mismatch, at least one inconclusive case |
| 3 | Harness error, including a failed cleanup |

## Tests

`sh lab/run_test.sh` runs the harness against stub `nix`, `helm` and `vf` commands. It starts no VM and creates no cluster. It covers matching observations, a started broken container, `ImagePullBackOff`, an unavailable baseline, a wrong kubelet, a wrong image digest, an interruption during a case, a failed deletion and a render that differs from the fixture. Only a real run demonstrates runtime behavior.
