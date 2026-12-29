# Data survival scan

Status: research. The resulting check is [implemented in the MVP](../mvp.md#storage-continuity). The rules were fixed on 2026-12-29 before any chart of the sample was rendered. The [result](#result) follows them.

Outcome: passed. The two findings without a known report were [reproduced in the lab](#lab-confirmation). The other two were not tested.

## Question

For every container path on a persistent volume: after the upgrade, does the application still use the same path on the same claim?

The scan tests the [candidate direction](failure-scenarios.md#candidate-direction) on current public charts. It downloads charts and image configs. It runs nothing on a cluster.

## Selection

- Source: [Artifact Hub](https://artifacthub.io/packages/search?kind=0&sort=stars), Helm charts without the deprecated mark, sorted by stars.
- Charts are read in that order until 50 qualify. At most 5 charts come from one repository.
- Each chart is rendered twice: with default values, and with storage enabled. The second render sets `persistence.enabled=true` and turns on bundled databases through the `condition` of the chart dependency. Bundled databases are PostgreSQL, MySQL, MariaDB, MongoDB, Redis, Valkey, ClickHouse, Elasticsearch, OpenSearch, RabbitMQ, Kafka, ZooKeeper, etcd, Cassandra, MinIO and InfluxDB.
- A chart qualifies when one of the renders mounts a claim in a container that is not an init container. A flag from either render counts.
- A chart that does not render without further values is skipped. Each skipped chart is recorded with a reason.
- Versions: the newest stable version, compared with the newest version at least 180 days older and with the last version of the previous major version.

## Flags

| Flag | Condition |
|---|---|
| `hidden` | The image declares a volume below a persistent mount, and no other mount covers it |
| `moved` | Persistent mounts cover every declared volume of the old image but not of the new image |
| `detached` | A claim used by the old release is not used by the new release |
| `relocated` | The same claim is mounted at another path or `subPath` |

## Review

Each flagged chart is reviewed by reading its templates, image config and documentation.

| Term | Meaning |
|---|---|
| Real | With the same values, the application no longer uses earlier data after the upgrade, or its data is not stored on the claim |
| Documented | The upgrade notes, changelog or chart output describe the effect |
| Reported | An issue in the tracker of the chart describes the effect |

"Real" is a prediction from the artifacts. Only a lab run demonstrates data loss.

## Pass mark

The direction continues when all of the following hold. Otherwise it is dropped.

1. At least 3 charts have a real finding.
2. At least 1 real finding is neither documented nor reported.
3. At least half of the flagged charts have a real finding.

## Controls

The script must flag two known cases before the scan starts. They do not count toward the pass mark.

| Control | Expected |
|---|---|
| SigNoz chart `0.151.0` and the first later version with the fix, PostgreSQL enabled | `hidden` in the first, not in the second |
| GitLab chart `4.7.4` to `4.8.0` with Praefect enabled | `detached` |

Correction before the scan: the first SigNoz control run used default values and raised no flag, because the bundled PostgreSQL is off by default. The second render was added for this reason, before any chart of the sample was rendered.

## Result

The scan ran on 2026-12-29. It read 190 charts to reach 50 that qualify. 7 of the 50 were flagged.

| Condition | Result | Met |
|---|---|---|
| At least 3 charts with a real finding | 4 | Yes |
| At least 1 real finding neither documented nor reported | 2, both reproduced | Yes |
| At least half of the flagged charts have a real finding | 4 of 7 | Yes |

### Real findings

| Chart | Change | Consequence | Known |
|---|---|---|---|
| [mail](https://github.com/bokysan/docker-postfix) `3.6.1` to `4.0.0`, default values | The queue volume is mounted with the new `subPath` `spool` | Unsent mail in the old folder is no longer visible to Postfix. A stop hook first tries to empty the queue for up to 120 seconds. | No |
| [uptime-kuma](https://github.com/dirsigler/uptime-kuma-helm) `3.0.0` to `4.0.0`, `mariadb.enabled=true` | The bundled MariaDB is removed, and the old value is ignored without an error | The database server is deleted. Its claim remains and nothing uses it. | No. The [change](https://github.com/dirsigler/uptime-kuma-helm/pull/226) is marked as breaking and does not mention existing data. |
| [nexus3](https://github.com/stevehipwell/helm-charts) `4.45.1` to `5.28.0`, `persistence.enabled=true` | A Deployment with claim `app-nexus3-data` becomes a StatefulSet with claim `data-app-nexus3` | Nexus starts with an empty volume. The old claim is no longer part of the release, so Helm deletes it. | [Reported](https://github.com/stevehipwell/helm-charts/issues/1061). The changelog does not mention the claim. |
| [graylog](https://github.com/KongZ/charts) `2.4.4` to `3.1.3`, default values | Bitnami MongoDB is replaced by a MongoDB operator resource with new claims | Graylog connects to an empty database | [Pull request](https://github.com/KongZ/charts/pull/187) states the incompatibility. The upgrade notes do not. |

### Other flagged charts

| Chart | Reason for exclusion |
|---|---|
| gitea `11.0.1` to `12.7.0` | Redis is replaced by Valkey. The notes state that the cache refills and no migration is needed. |
| oauth2-proxy `8.5.1` to `10.7.4` | The Redis claim is renamed. The upgrade notes describe the change and how to keep the old name. |
| artifact-hub `0.20.0` to `1.26.0` | Between `1.21.0` and `1.22.0` the database folder moves from `pgdata` to `data` on the same claim. The StatefulSet selector also changes, so Kubernetes rejects the upgrade first. The data is missed only after the StatefulSet is deleted and created again. |

Under the literal definition, gitea and oauth2-proxy also count as real. The outcome is the same.

### Observations

- `hidden` and `moved` raised no flag. All findings come from comparing the manifests of two releases, and none needs an image config.
- Every finding crosses a major version. The comparison with a version at least 180 days older raised no flag.
- Three of the four real findings replace or remove a workload. One changes a folder on the same claim.

### Deviations and gaps

- A first run was stopped after 24 charts. It read partly downloaded files and skipped charts wrongly. The script was corrected and the scan restarted from the first chart.
- Charts that failed to download were tried again. Airflow then qualified and moved the end of the sample forward.
- Bitnami images that left their original repository were read from `bitnamilegacy`.
- Artifact Hub and Dagster were compared without schema validation, because their schemas refer to external files.
- 8 images could not be read. Two older releases of Kafka and one of Apache Airflow were not compared in at least one render.
- A moved data folder inside an unchanged mount is not detected.
- "Not reported" for mail and uptime-kuma means that no open or closed issue, pull request or comment in the project describes the effect. The full lists were searched on 2026-12-29.

## Lab confirmation

Both findings without a known report were tested on 2026-12-29. Each case ran in a fresh k3s VM under the [lab isolation rules](../spec/security.md#disposable-lab), with a separate script and not with `lab/run.sh`. The predictions were written and hashed before the VM started.

| Step | mail `3.6.1` to `5.2.1` | uptime-kuma `3.0.0` to `4.0.0` |
|---|---|---|
| Synthetic data | One queued message. The relay is a closed local port, so no mail leaves the VM. | One row in the bundled MariaDB |
| Plain restart, no upgrade | Message still queued | Row present, application ready |
| `helm upgrade` | Succeeds without a warning | Succeeds without a warning |
| After the upgrade | Pod ready, queue empty | Database deleted. The application restarts in a loop with `getaddrinfo ENOTFOUND app-mariadb`. |
| Old data | Message file still in the old folder of the same claim | Database files still on the claim, which no Pod uses |
| `helm rollback` | Message queued again | Row present again |

All predictions matched. In both cases the data is out of reach and not deleted. The mail failure is silent. The uptime-kuma failure stops the application.

### Notes

- The mail case first targeted `4.0.0`. The first attempt ended early because of an error in the test script. In the second, the Pod never became ready: its startup probe calls `ps`, which the new image does not contain. This is known as [#150](https://github.com/bokysan/docker-postfix/issues/150) and fixed in `4.0.1`. A manual check of that Pod showed the same empty queue and the same file in the old folder.
- The target was then changed to `5.2.1`, with new predictions written before the run.
- MariaDB used the image `bitnamilegacy/mariadb:12.0.2-debian-12-r0`, because the image of the chart is no longer published at its original address.
- Tested: kubelet `v1.37.0+k3s1`, containerd `2.3.4-k3s1`, Debian 13, ARM64, Helm `4.3.3`, local-path storage. Other platforms and storage drivers were not tested.

### Reproduction

Values for mail, in `mail.yaml`:

```yaml
config:
  general:
    ALLOWED_SENDER_DOMAINS: example.com
    RELAYHOST: "[127.0.0.1]:2525"
```

```sh
repo=https://bokysan.github.io/docker-postfix/
helm install app mail --repo $repo --version 3.6.1 -f mail.yaml --wait --timeout 10m
kubectl exec app-mail-0 -c mail -- sh -c 'printf "From: a@example.com\nTo: user@example.org\nSubject: test\n\ntest\n" | sendmail -f a@example.com user@example.org'
kubectl exec app-mail-0 -c mail -- mailq
helm upgrade app mail --repo $repo --version 5.2.1 -f mail.yaml
kubectl exec app-mail-0 -c mail -- mailq
```

The upgrade replaces the Pod after up to 120 seconds, because the stop hook waits for the queue to drain.

uptime-kuma: install `3.0.0` with `mariadb.enabled=true` and a database password, then upgrade to `4.0.0` with the same values.
