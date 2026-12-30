# Trial with image data

The [trial](../mvp.md#trial-with-image-data) ran on 2026-12-30 on 33 chart pairs: the 10 charts of the [plain file trial](plain-trial.md), 10 further charts and the 13 [known failures](known-failures.md).

Outcome: not passed. The collection works, and every result follows the documented rules. One of the 11 failed results is wrong, because the [storage decision table](../mvp.md#storage-decision-table) did not consider a [mounted parent folder](#mounted-parent-folder).

| Condition | Result |
|---|---|
| Every image has data or a stated reason, and no rendered file exits 3 | Holds |
| in-falcone and octopus-argocd-gateway-chart fail for the containers named in their reports | Holds |
| No failed result is wrong | Does not hold: 1 of 11 is wrong |

## New sample

| Position | Chart | Versions | Claims | Images with data | Exit code | Failed results |
|---|---|---|---|---|---|---|
| 208 | helm-openldap/openldap-stack-ha | `3.0.2` to `4.3.3` | Yes | 5 of 6 | 1 | 2 |
| 209 | piraeus-charts/snapshot-controller | `4.2.0` to `5.4.1` | No | 2 of 2 | 0 | 0 |
| 211 | victoriametrics/victoria-metrics-cluster | `0.45.0` to `0.58.0` | Yes | 6 of 6 | 0 | 0 |
| 212 | zammad/zammad | `21.1.3` to `22.3.5` | Yes | 9 of 9 | 0 | 0 |
| 216 | mariadb-operator/mariadb-operator | `25.10.4` to `26.10.2` | No | 2 of 2 | 0 | 0 |
| 217 | podinfo/podinfo | `6.17.0` to `7.1.0` | No | 5 of 5 | 0 | 0 |
| 219 | atlassian-data-center/confluence | `1.22.9` to `2.0.22` | No | 4 of 4 | 0 | 0 |
| 220 | semaphoreui/semaphore | `16.2.2` to `17.0.0` | Yes | 3 of 3 | 0 | 0 |
| 221 | apache-solr/solr-operator | `0.9.1` to `0.10.0` | No | 4 of 4 | 0 | 0 |
| 222 | kasten/k10 | `8.5.13` to `9.0.13` | Yes | 46 of 46 | 0 | 0 |

- Skipped: positions 210, 213 and 215 exceed the limit of 2 charts from Bitnami, counted over both samples. Positions 214, linkerd-control-plane, and 218, camunda-platform, do not render with default values.
- Files, release name, namespace, Kubernetes version and profile are those of the plain file trial. The known failures keep their own profiles.

## Review

A separate script read the manifests and the images from the registries and derived the expected results from the decision tables. They were stored before the checker ran.

| Comparison | Result |
|---|---|
| Results equal to the expectation | 533 of 533 |
| Image digests equal to those of the separate script | 219 of 219. The other 23 images have no data in either. |
| Failed results | 11 in 5 charts |

| Chart | Failed results | Assessment |
|---|---|---|
| in-falcone | `init/wait-for-documentdb`, `IMAGE_USER_ROOT` | Correct. The report names this container and the same kubelet error. |
| in-falcone | 4 containers, `IMAGE_USER_NAMED` | Correct for the default values, in both versions. The images set a user name and the chart sets no `runAsUser`. |
| octopus-argocd-gateway-chart | `app/helm-update`, `IMAGE_USER_ROOT` | Correct. The report names this container. |
| trs-filer | `/data/db`, `STORAGE_UNUSED` | Correct |
| timescaledb-single | 2 paths, `STORAGE_UNUSED` | Correct |
| openldap-stack-ha | `/etc/ldap/slapd.d`, `STORAGE_FOLDER_CHANGED` | Correct. The configuration moves from the folder `/config-data` to `/slapd.d`. |
| openldap-stack-ha | `/var/lib/ldap`, `STORAGE_FOLDER_CHANGED` | Wrong. The new version finds the same folder. |

With image data, 3 of the first 10 known failures are reported as failures, and 1 of the 3 further cases. These results were known in advance and confirm the program, not the check. They do not count toward the [usefulness gate](incidents.md#usefulness-gate), which has its own sample.

### Mounted parent folder

| Version | Mount of the claim | Database folder on the claim |
|---|---|---|
| `3.0.2` | `/var/lib/ldap` with `subPath: data` | `/data` |
| `4.3.3` | `/bitnami/openldap` without `subPath` | `/data`, because the [start script](https://github.com/jp-gouin/containers/blob/main/bitnami/openldap/2.6/debian-12/rootfs/opt/bitnami/scripts/libopenldap.sh) of the image uses `/bitnami/openldap/data` |

- The candidate mounts the whole claim and therefore also the old folder. Whether the application finds it depends on its data directory, which the manifests do not show.
- Row 6 of the decision table returned unknown only for the same folder at another path. It did not cover a mount of a parent folder, so row 8 applied and failed.
- The chart notes state that the upgrade from `3.x` to `4.x` may not work. The upgrade was not run.
- The 170 release pairs of the [data survival scan](data-scan.md) and the other pairs of this trial contain no further case.

## Image data

| Sample | `kubelet.nonroot` results that image data decides | Pass | Fail |
|---|---|---|---|
| Plain file trial | 5 | 5 | 0 |
| New sample | 1 | 1 | 0 |
| Known failures | 20 | 14 | 6 |

| Images without data | Reason |
|---|---|
| 13 images of Bitnami | `not found`. Docker Hub does not offer these versions under `bitnami`. |
| `minio/minio`, `tiredofit/self-service-password` | `access denied` |
| 6 images from `docker.redpanda.com`, 2 from `registry.rocket.chat` | `rate limited` |

- `docker.redpanda.com` and `registry.rocket.chat` forward to Docker Hub, which counts the requests of all their users together. Their images were not available in any attempt.
- Docker Hub reported a limit of 100 anonymous requests per hour. The Redpanda and RocketChat pairs were repeated for this reason. One further repetition ran while the computer was offline and was discarded.

## Open points

| Point | Detail |
|---|---|
| Mounted parent folder | Resolved by [task 32](../mvp.md#tasks). Both failed results of openldap-stack-ha are now unknown, including the correct one for `/etc/ldap/slapd.d`. The outcome of the trial does not change. |
| Test Pods with random names | podinfo gives its test Pods a new random name in every render. The report lists each one as removed and as new, 12 blocks in total, although test Pods are not evaluated. |

## Not tested

- Private registries and proxies
- The start script inside the OpenLDAP image. It was read from the source repository.
- Values other than the defaults
- Any prediction on a cluster
