# Lab protocol

The lab compares the four [MVP acceptance cases](../mvp.md#acceptance-cases) with real upgrades in disposable single-node k3s VMs. One run is [recorded](#recorded-run). The [storage protocol](#storage-protocol) covers `storage.continuity`, also with one [recorded run](#recorded-storage-run).

`sh lab/run.sh [output-dir]` runs the protocol for the acceptance cases. The default output directory is `lab/results/<UTC timestamp>`. An existing directory is refused.

## Environment

| Item | Value |
|---|---|
| Runner | Apple silicon Mac with macOS. Each case runs in a fresh ARM64 Debian 13 guest. No emulation. |
| VM tool | [vfkit-nix](https://github.com/melonlorrd/vfkit-nix) at commit `d9bae288d96eeeaa7e0eac8441cbc551b79c28a4`, built with Nix and called by path |
| VM definition | `lab/vf.nix`: one VM per case named `kubepact-<run>-<case>`, 2 CPUs, 4096 MiB, no shared folders, no data disk |
| Cluster | k3s `v1.37.0+k3s1`, one server that is also the worker. Traefik, the service load balancer, metrics-server and local storage are disabled. |
| Chart | `dex` from `https://charts.dexidp.io`, pinned by archive digest in `lab/collect.lock` |
| Release | Name `dex`, namespace `dex`, same Helm values as the [fixtures](../mvp.md#non-root-cases) |
| Network | The Dex and storage guests use macOS NAT for public registry pulls. Run them on an isolated Mac with no production connectivity. The upgrade guest uses preloaded images and blocks outbound connections. |
| Requirements | Nix, Go, Helm, jq and network access |

- k3s embeds the upstream kubelet and its own containerd build. The profile accepts a kubelet `v1.37.0` with any `+` suffix and a `containerd://` runtime.
- [Lab isolation rules](../spec/security.md#disposable-lab) apply.
- No kubeconfig is written on the Mac and no `kubectl` runs there. Every `kubectl` and `crictl` call runs inside the VM through `vf <node> ssh`. `KUBECONFIG` and `HELM_KUBECONTEXT` are unset for the run.
- Helm runs only as `helm pull` and `helm template` on the Mac, with private `HELM_*_HOME` directories.
- `VF_HOME` is a new directory under `/tmp`, created by the run, so the VMs of the user are never listed or changed. The run refuses a `VF_HOME` that already contains VMs.
- AMD64 is not tested. The report lists it as skipped work.

## Guest safeguards

- `sh lab/preflight.sh` boots and removes the upgrade guest without applying any release. It verifies the firewall, guest shutdown timer, credential permissions, node version, architecture and readiness.
- The host refuses IPv4 tunnel routes and IPv6 tunnel routes other than link-local, multicast and interface-scoped defaults. This check alone cannot establish network isolation.
- The pinned k3s blueprint is wrapped to omit its fixed token. k3s generates its own server token on first boot. The admin kubeconfig is root-owned with mode `0600`. Neither credential leaves the guest.
- Before k3s starts, the guest schedules power-off after 75 minutes and filters the NAT interface. The offline guest permits only SSH replies. The older suites also allow DNS and root HTTPS for pulls, with private IPv4 destinations blocked for HTTPS. Guest-local and Pod traffic stays inside the VM. Guest setup or verification errors stop the run.
- The upgrade VM receives a digest-pinned ARM64 k3s air-gap bundle through a read-only Nix artifact. No user folders are shared. The host needs network access for uncached build inputs.

## Procedure

1. Render the baseline and the three candidates from the digest-verified chart archives. Mask Secret values as `lab/collect.sh` does. The masked render must equal the `rendered.yaml` that the checker reads. The unmasked render is applied, stays in a private temporary directory and is never recorded.
2. Build the checker and run it for all four cases at a fixed `--as-of`. Exit codes 0 and 1 are predictions. Exit code 3 stops the run. Require exactly one expected Dex non-root key in each file before VM startup. The scorer requires the four distinct cases.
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

## Storage protocol

`sh lab/storage.sh [output-dir]` compares the predictions for the [storage cases](../mvp.md#storage-cases) `nexus3` and `pgadmin4` with real Helm upgrades. The default output directory is `lab/results/<UTC timestamp>-storage`. The runner, VM tool, isolation, cleanup and exit codes are those of the protocol above.

### Differences in the environment

| Item | Value |
|---|---|
| VMs | One per case, 4 CPUs, 8192 MiB. The local-path storage of k3s is enabled. |
| Release | Name `app`, namespace `apps`, same values as the fixtures |
| Helm | `4.3.3` for ARM64 Linux, pinned in `lab/collect.lock` and copied into the VM. It performs the install and the upgrade there. |
| Registry | Docker Hub images are requested through `mirror.gcr.io` first, because Docker Hub limits anonymous pulls |
| Storage class | The lab creates a class named `standard` for the local-path provisioner. The `nexus3` baseline requests that name and k3s does not have it. |
| Image override | The `nexus3` baseline runs `docker.io/xenomorphism/nexus3:3.70.1`, pinned by digest |

The official image of the `nexus3` baseline, `3.70.2-java11-ubi`, exists only for AMD64. The first official ARM64 image, `3.78.0`, no longer contains a class that the logging configuration of the old chart requires. The replacement is a community build for ARM64. Its 579 Nexus files are identical to the official `3.70.1` image for Java 8. The override changes one image line. `storage.continuity` does not read images.

### Steps

1. Pull the charts and Helm and verify their digests. Render all four releases. Each masked render must equal its fixture. The render with the image override must equal the fixture except for that image.
2. Record the predictions and `predictions.sha256` as above. No VM starts before.
3. For each case, in a fresh VM:
   1. Install the baseline with Helm and wait until it is ready.
   2. Require the installed manifest to equal the render without test hooks.
   3. Write a marker file into the persistent folder of the predicted container and store application data.
   4. Delete the Pod without an upgrade. The marker must still be present in its replacement. Otherwise the case is inconclusive.
   5. Run `helm upgrade` to the candidate and compare the installed manifest again.
   6. Look for the marker at the same path in the container of the same name. Record the claims and the application data.
   7. Delete the VM.
4. Verify `predictions.sha256` again and compare.

### Storage classification

| Prediction | Matches observation |
|---|---|
| `pass` | Marker present after the upgrade |
| `fail` | Marker missing after the upgrade |
| Any other | None. The case is a mismatch. |

- A command that cannot be executed in the container is inconclusive and never counts as a missing marker.
- The application data, readiness, the Helm exit code and the fate of the old claim are recorded and do not decide the comparison.
- The application data is the generated administrator login for `nexus3` and a saved server entry for `pgadmin4`. The password stays inside the VM.
- The storage gate passes when both cases match and every VM is confirmed deleted.

### Recorded storage run

The run is in `lab/results/20261229T174100Z-storage`. The storage gate passed.

| Case | Predicted | Marker after the upgrade | Old claim | Application data | Result |
|---|---|---|---|---|---|
| `nexus3` | fail | Missing | Deleted by the upgrade | Lost. The previous administrator login was refused. | match |
| `pgadmin4` | pass | Present | Bound | Kept | match |

- Both markers survived the plain restart, and the application data was still readable after it.
- Both upgrades ended with Helm exit code 0 and a ready Pod. Neither Helm nor readiness reported the loss in `nexus3`.
- The new `nexus3` Pod mounts the claim `data-app-nexus3-0` in place of `app-nexus3-data`.
- A container of the `nexus3` baseline restarted with a `BackOff` event. The cause is not recorded. The Pod was ready, and its marker and login were confirmed, before the upgrade.
- Tested: kubelet `v1.37.0+k3s1`, `containerd://2.3.4-k3s1`, Debian 13, kernel `6.12.95`, ARM64, Helm `4.3.3`, local-path storage.
- Not tested: AMD64, the official image of the `nexus3` baseline, other storage drivers and other charts.

## Tests

- `sh lab/run_test.sh` runs `lab/run.sh` against stub commands. It covers matching observations, a missing Dex prediction, a started broken container, `ImagePullBackOff`, an unavailable baseline, a wrong kubelet, a wrong image digest, a tunnel route, an interruption during a case, a failed deletion and a render that differs from the fixture.
- `sh lab/storage_test.sh` does the same for `lab/storage.sh`. It covers matching observations, both kinds of mismatch, data lost in a plain restart, failed setup steps, an unreadable marker, a changed manifest, wrong digests, changed inputs, a tunnel route, an interruption and a failed deletion.

Neither test starts a VM or creates a cluster. Only a real run demonstrates runtime behavior.

## Synthetic upgrades

`sh lab/upgrade.sh [new-output-directory]` builds the CLI and a Linux ARM64 observer. It records each report and checks the plan before startup. A single disposable offline guest runs independent cases in separate namespaces. The guest receives only the test bundle, with no predictions. The host verifies the hashes after teardown. An observed warning remains an unknown in the report.

- The HTTP responder uses BusyBox from the pinned air-gap bundle. Each order starts with a working baseline. Each step waits for rollout and samples the Service twice with fresh HTTP connections and EndpointSlice data. A lost backend requires no ready address on port 8080 and an unreachable HTTP server. The observations describe settled intermediate states. They do not measure outage duration.
- The compatible case changes only the response. The mixed case changes both port names. The lost case targets a nonexistent port. The selector cases use the name and selector labels from the OpenLDAP chart pair and a synthetic container. Only an error naming both `spec.selector` and immutability counts as rejection.
- Helm 4.3.3 installs a baseline chart and upgrades it with a ConfigMap hook weighted before or after a Job. Only a successful Job or a failed upgrade with a matching missing ConfigMap error is conclusive. The guest Helm archive is verified against `lab/collect.lock`. Set `KUBEPACT_HELM_ARCHIVE` to reuse a local copy.
- A ConfigMap update changes both a referenced environment value and a file mounted through `subPath`. The observer verifies the stored value, reads both inputs in the container and compares Pod identity before and after the update. A template annotation triggers replacement in the control.
- The data path and rollback cases serve two synthetic OCI indexes on the guest loopback interface. A small marker program uses the image's PGDATA default. The PVC cases verify a plain restart, change the image and read both the active path and the original path. A marker remaining on the PVC while missing from the new path indicates an application path change.
- The rollback cases install a Helm release, upgrade to another tag and roll back to revision 1 with `imagePullPolicy: Always`. One case changes the original tag in the registry before rollback. The observer verifies each Pod image ID against the served index digest.
- The same-node cases start with a reachable helper behind a Service with `internalTrafficPolicy: Local`. The observer waits for the new helper DaemonSet generation to settle before replacing the consumer. It compares ready provider counts with the new init container state and HTTP outcome. The synthetic init script models a local wait. It does not execute an OpenStack image.
- The writer cases mount a local-path claim. Both generations need an exclusive nonblocking file lock before continuing. The observer checks the original holder, the replacement lock attempt and the original Pod's readiness or removal. Each case supplies an explicit application lock declaration for its claim. The probed cases check a file in the container's own filesystem written only after acquiring the lock. The unprobed control accepts either a verified acquisition after removal or observed contention with a ready original. Its score remains `unresolved` in both cases. Inconclusive observations and contradictions in the probed cases fail the gate.

### Stateful cases

The [eight cases](../../lab/upgrade/plan) use preloaded BusyBox and local-path storage. The [observer](../../lab/observe/stateful.go) requires a healthy baseline and a bound 32 MiB claim in each namespace.

- Compare an equivalent request and a new container command against a larger template request and removal of the governing Service. Verify the command and original PVC identity in the control. Require an immutable-field error identifying the changed StatefulSet field for each rejection.
- Scale from one replica to zero under default retention and with `whenScaled: Delete`. Confirm the Pod is gone. Check for an absent PVC or the same bound claim with no pending deletion after the observation interval.
- Check that the local-path class does not permit expansion. Submit an equivalent request, an increase and a class change against separate bound PVCs. Verify identity and original request after each attempt. Count only a matching rejection for the changed cases.

These cases test the Kubernetes behavior behind the chart examples with synthetic Pods. They do not run Kafka or Logstash, test a CSI driver, or inspect reclaimed disk contents.

### Recorded stateful run

The [27-case repeat](../../lab/results/20261231T174755Z-upgrade/summary.json) on 2026-12-31 used evaluator 0.8.0, k3s `v1.37.0+k3s1`, containerd `2.3.4-k3s1` and Debian 13 on ARM64. All 22 concrete predictions matched. Four warnings corresponded to observed risks. The unprobed writer acquired the lock. The original Pod was gone at observation time. The ordering remains unresolved. The host verified deletion of the guest and the [input and prediction hashes](../../lab/results/20261231T174755Z-upgrade/predictions.sha256) before scoring.

| Case | [Observation](../../lab/results/20261231T174755Z-upgrade/observations.json) |
|---|---|
| StatefulSet control | The new command ran with the original claim after changing `32Mi` to `32768Ki`. |
| Template resize | Doubling the request was rejected on `spec.volumeClaimTemplates`. |
| Governing Service removal | The API server rejected the change on `spec.serviceName`. |
| Scale to zero | The original PVC remained bound under default retention. With `whenScaled: Delete` it disappeared. The checker retains an unknown verdict for that risk. |
| Standalone claims | The equivalent request was accepted. The non-expandable class blocked growth. Changing the class was rejected as an immutable spec change. |

After the run started, the checker gained a regression fix for unsupported baseline StatefulSet API versions. Replaying the eight inputs with the updated binary produced identical JSON reports and exits. All eight guest cases used `apps/v1` for any StatefulSet and `v1` for standalone claims. The guest did not test the unsupported version, ReadWriteOncePod enforcement, successful online expansion, multi-node attachment or AMD64.

### Unprobed writer discrepancy

The [first 18-case run](../../lab/results/20261230T162136Z-upgrade/summary.json) failed its gate. Evaluator 0.6.0 predicted a rolling lock conflict. The [observer](../../lab/results/20261230T162136Z-upgrade/observations.json) found that the replacement acquired the lock and the original Pod was gone. The observation did not establish the order of readiness and lock acquisition. The synthetic writer had no readiness probe. Kubernetes can [report a running container ready](https://github.com/kubernetes/kubernetes/blob/v1.37.0/pkg/kubelet/prober/prober_manager.go) before the application acquires its lock.

Evaluator 0.6.1 leaves this case unknown. Its [offline example](../../lab/examples.sh) removes the readiness probe from the single-replica [writer fixture](../../testdata/upgrade/writer.yaml). A confirmed overlap requires a readiness probe whose success depends on the declared lock.

### Recorded upgrade run

The [19-case repeat](../../lab/results/20261230T162704Z-upgrade/summary.json) on 2026-12-30 used evaluator 0.6.1, k3s `v1.37.0+k3s1`, containerd `2.3.4-k3s1`, Debian 13 and ARM64. All 15 concrete predictions matched. Three unknowns identified risks that the [observations](../../lab/results/20261230T162704Z-upgrade/observations.json) demonstrated. The unprobed replacement acquired the lock with the original Pod gone. Its prediction remains unknown. The host confirmed VM deletion and verified the [sealed inputs and reports](../../lab/results/20261230T162704Z-upgrade/predictions.sha256) before scoring.

The [earlier 14-case run](../../lab/results/20261230T104011Z-upgrade/summary.json) used evaluator 0.5.1 on the same platform. Its 11 concrete predictions matched and the [observer](../../lab/results/20261230T104011Z-upgrade/observations.json) confirmed three warnings.

| Assertion | Control | Changed case |
|---|---|---|
| Service transition | HTTP worked in both orders. Kubernetes stored integer zero as the Service port 8080 in the defaulting control. | Both mixed states lost all usable endpoints and HTTP recovered at convergence. A nonexistent target also failed in the final state. |
| Deployment selector | Unchanged selector accepted | In-place update rejected on `spec.selector` |
| Helm dependency | Earlier ConfigMap hook allowed one successful Job | Later ConfigMap hook blocked the Job with `CreateContainerConfigError` |
| ConfigMap refresh | Replacement Pod read both new values | Existing Pod still read both old values three seconds after rollout |
| Data path | Marker survived restart and upgrade | Original marker remained on the PVC but the changed image default no longer found it |
| Image rollback | Helm rollback pulled the original digest | Helm rollback completed with a different digest after the tag moved |
| Same-node dependency | One provider was ready and the local HTTP request succeeded | No provider was eligible. The new init container was still running and reported a wait. |
| Exclusive writer | The `Recreate` replacement held the lock with the original Pod gone | The probed rolling replacement encountered contention and stayed unready while the original writer was ready |

The selector case uses the two labels and Deployment name from OpenLDAP. The storage cases use a marker program and local-path storage. The full OpenLDAP, OpenStack and InferCost applications, multi-node scheduling, database behavior, external registries, AMD64 runtime and other clusters remain untested in this suite.

`sh lab/upgrade_test.sh` exercises scoring with successful, incomplete, duplicate, inconclusive and contradictory synthetic observations. It does not boot a VM.

## Rollback recovery

Run `sh lab/upgrade.sh --rollback [new-output-directory]` on the [lab host](#environment). It uses the same isolation and cleanup procedures as the upgrade suite. The [plan](../../lab/upgrade/recovery.plan) selects eight assertions. Before boot, the host builds the CLI and records its output for the two renders of each case. The guest receives the [synthetic chart](../../lab/upgrade/recovery/templates/app.yaml) and [observer](../../lab/observe/recovery.go) without the predictions. Each namespace starts with revision 1, upgrades to revision 2 and attempts a Helm rollback to revision 1.

The [recorded run](../../lab/results/20261231T183152Z-rollback/summary.json) on 2026-12-31 UTC used evaluator 0.9.0, Helm 4.3.3, ARM64 Debian 13, k3s `v1.37.0+k3s1` and containerd `2.3.4-k3s1`. All eight selected predictions matched the [observations](../../lab/results/20261231T183152Z-rollback/observations.json). The host verified removal of the egress-blocked guest and checked the [saved hashes](../../lab/results/20261231T183152Z-rollback/predictions.sha256) before scoring. Each result concerns a single assertion. Other checks can also report findings on the same inputs.

| Requirement | Control | Changed case |
|---|---|---|
| Claim identity | Helm retained the annotated PVC. After rollback its UID was unchanged and the marker was readable. | The claim disappeared during upgrade. Helm rollback succeeded with a new claim UID and no marker. |
| Hook input | A required ConfigMap key was available and the pre-rollback Job completed. | The upgraded ConfigMap lacked the key. The Job reported a configuration error and Helm rollback failed. |
| Configuration | The replacement Pod read the original value after rollback. | The upgraded ConfigMap was immutable. The API rejected restoration and the updated value remained. |
| Data format | The old reader accepted the new format after rollback. | Helm succeeded and restored the original image digest on the original PVC. The old reader reported an incompatible format. |

The marker binary embeds its Git revision. To reproduce the saved image digests, build the marker in a clean checkout of `22c4bb2` with Go 1.27.5. With those inputs and the recorded start time, a replay with the final CLI reproduced all eight JSON reports and exit codes byte for byte.

The format test serves two synthetic images on guest loopback. The initial container creates a v1 marker. The upgrade rewrites it as v2. The control configures the old application to read both versions. The observer verifies the original and upgraded reads, image identities and PVC identity before scoring the final read. No real database, backup restore, production credentials, external registry or AMD64 node was exercised.

## Chart cases

`sh lab/use-cases.sh lab NEW_DIRECTORY` runs the [chart cases](use-cases.md#lab-observations) in a fresh offline upgrade guest. The same [environment](#environment) and [guest safeguards](#guest-safeguards) apply. The directory must be new.

1. Build KubePact, render digest-verified archives on the host and save the selected predictions. Generate [synthetic resources](../../lab/cases/resources.jq) from reviewed fields. Only these resources and the guest observer enter the VM.
2. Freeze hashes of the checker, predictions, locks, profile, harness and generated inputs before boot. Verify the node against the profile and enforce offline isolation.
3. Check each Deployment update and control. Compare the ConfigMap value with the Pod environment. Check marker visibility after restarts and both StatefulSet transitions. Probe the Tempo Service and backend separately after each step in three orders.
4. Verify isolation, remove the guest, compare hashes and compare the observations with the [expected record](../../lab/cases/expected). The output includes `predictions.tsv`, `predictions.sha256`, `node.json` and `observations`.

A preparation or observation error prevents confirmation. The synthetic inputs cover only selected fields. Changes to the pinned releases require a fresh comparison of these fields against the renders.

## PostgreSQL accuracy run

`sh lab/accuracy.sh postgres [new-output-directory]` uses the [offline upgrade guest](#guest-safeguards) and requires Skopeo on the Mac. The [study](accuracy.md) defines the frozen inputs and score. The guest only receives the case IDs, versions, claim choices, migration choices, test resources, observer and pinned images. Neither expected outcomes nor predictions go to the VM.

1. Build the CLI and scorer. Generate a baseline and candidate Pod per namespace. Store JSON and process exits for all six predictions at a fixed evaluation time. Reject a strict, malformed or inconsistent report.
2. Copy the [three ARM64 PostgreSQL images](../../lab/accuracy/postgres.lock) anonymously by manifest digest. Preserve the digests, verify the OCI archives and seal the predictions, generated inputs, archives, binaries and harness hashes before boot.
3. Check offline isolation and the node profile. Import the local archives into containerd. Require the expected tag binding, running image identity and PostgreSQL binary version. Each Pod runs as UID and GID 70 with service account token mounting disabled. The external local-path PVCs remain outside the release.
4. Use `initdb` and `pg_ctl` directly. PostgreSQL listens only on a Pod-local Unix socket with local trust authentication. Insert and read a synthetic row, stop the server and replace the Pod. Verify PVC UID equality or inequality and inspect the candidate data directory.
5. Record a PostgreSQL rejection of directory mode `2770` separately. Only for that exact error and mode, reset the directory to `0700` and retry. Require the server's incompatible-files diagnostic for a version rejection. A new empty cluster must reject the query with [SQLSTATE 42P01](https://www.postgresql.org/docs/18/errcodes-appendix.html).
6. On the migration paths run the declared SQL and verify the new schema. Replace the candidate with the original Pod on the original claim. After a rename, require the new column to retain the row and the old query to fail with [SQLSTATE 42703](https://www.postgresql.org/docs/18/errcodes-appendix.html). Reverse the rename and read the row. Every case ends with a successful original query.
7. Recheck isolation, delete the guest, verify hashes and score complete observations. The guest observer has a 20-minute timeout. A failed harness or unrelated error is inconclusive. The runner can exit successfully with missed predictions.

The observer runs controlled Pod replacements. It bypasses the image entrypoint and Helm to isolate database behavior. It does not exercise a production chart, backup restoration, replication, automatic failover, a CSI driver or AMD64.

### Format evidence run

`sh lab/accuracy.sh formats [new-output-directory]` uses the same PostgreSQL guest and six cases with [reviewed physical format declarations](accuracy.md#format-evidence-follow-up). The profile and independent index snapshots stay on the host. The harness checks the selected child manifests against the image lock and adds the snapshot bytes and generated profiles to the preboot hashes. It requires both directional results for each exact Pod, application container and mount. The scorer rejects reports from the plain-file study.

The major case targets the failure to open the old database. An isolated rollback finding cannot satisfy this target. The claim switch still targets `storage.continuity`. Check the last two columns of `results.tsv` for the individual reader decisions. The gate classification uses the entire report.

### Schema evidence run

`sh lab/accuracy.sh schema [new-output-directory]` repeats the [format evidence run](#format-evidence-run). The host adds the [reviewed schema profile](../../testdata/upgrade/postgres/schema/profile.json). Only the rename and additive pairs receive Pod revision annotations. Both use the same baseline and candidate image indexes. The guest receives the annotated Pod manifests and runs the same SQL probes as before. Profile declarations and predictions stay on the host.

- Both candidates must be able to read the new column after migration. The rename probe reads its value. The additive probe counts non-null values in the new column.
- The restored reader queries the original column before any reverse migration. The rename must yield SQLSTATE 42703. The additive control must return the original row.
- The scorer requires the exact reader, mount and feature results before boot. Only `ROLLBACK_SCHEMA_MISSING` for `rename/Pod/db/app/db` and `/data#records.payload` matches the rollback failure. Other causes cannot earn attribution.

The lab models old and new clients with explicit queries in one database Pod. It does not exercise a separate application server or a migration framework.

### PostgreSQL remount experiment

`sh lab/accuracy.sh remount [new-output-directory]` checks [nine replacements](../../lab/accuracy/remount.tsv) with plain manifests. It uses the same offline guest, prediction seal, image lock and deletion checks as the PostgreSQL accuracy run. Each namespace gets a new PVC and one database Pod at a time. No lab path is shared with the Mac.

| Factor | Cases |
|---|---|
| Storage | Dynamic K3s local-path provisioning and two static PV types, `local` and `hostPath`. The latter use separate empty directories under a newly created guest directory. Record the bound PV source in every case. |
| Group | Baseline group 70. The candidate uses the default change policy, explicit `Always`, no `fsGroup`, or `OnRootMismatch` with group 70 or 71. Process UID and primary GID stay 70. |
| Startup | Run `postgres` directly or let the image entrypoint invoke it. Both use a Unix socket and disable TCP listeners. |

1. Initialize PostgreSQL 17.6, write and read a synthetic row, stop the server and measure the volume root and data directory. Delete the Pod.
2. Start 17.7 on the original PVC. A read-only init container records the data directory mode, UID and GID after mount and before server startup. Check the running or terminated image against the pinned manifest or config.
3. Require either a successful query returning the original row or a failed Pod with PostgreSQL's exact data directory permission error. Capture the directory mode again on success. The observer never repairs the database directory.
4. Delete the candidate and start 17.6 through its normal image entrypoint. Require the original PVC UID, server version and row. Record the recovery mode. A missing measurement or unrelated failure stops scoring.

Modes in `observations.tsv` use octal permissions followed by decimal UID and GID. A dash means the server failed before a post-start measurement was possible. The static `hostPath` PV is a single-node test control confined to this disposable guest.

### Remount predictions with declarations

`sh lab/accuracy.sh permissions [new-output-directory]` repeats the nine cases with evaluator 0.12.0. It verifies the ARM64 indexes against the image lock. Only the host receives the [profile](../../testdata/upgrade/postgres/permissions/profile.json) and the resulting predictions. The [profile generator](../../lab/accuracy/permissions.jq) uses the planned storage setup, with no access to observations.

- Both local volume configurations use kubelet-managed permission changes. The static local root starts with owner and group 70 and mode `0770`. The declaration uses group 70 and mode `2770` after the baseline group mount. The static `hostPath` control declares unchanged permissions.
- Every candidate uses the same PostgreSQL index. The reviewed entrypoint restores a compatible mode. The renderer selects the command and group settings independently of the profile.
- Before boot the scorer requires a `storage.permissions` result for the exact case namespace, Pod, application container and directory. After deletion it compares the default gate and that specific prediction separately. The pre-start measurement distinguishes a successful repair from a preserved mode. An unresolved prediction gets no credit for either outcome.

`sh lab/accuracy_test.sh` rebuilds the checker, replays the predictions and rejects reports for the wrong case or evidence mode.
