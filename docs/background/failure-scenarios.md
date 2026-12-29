# Failure scenarios

Status: research. One check from this catalog is [implemented in the MVP](../mvp.md#storage-continuity). The rest is not scheduled.

This catalog lists failures in which two inputs contradict each other although each is valid alone, such as an image and a Pod, or an old and a new release.

## Method and limits

- Collected on 2026-12-29 by targeted search. The search looked for known mechanisms, so the catalog shows that failures exist and not how often they occur. It does not count toward the [usefulness gate](incidents.md#usefulness-gate) or the [demand test](image-scope.md#demand-test).
- The cited text was matched against each linked page. One report, docker-postfix #150, was reproduced.
- Only the reports under [data survival](#data-survival) were read beyond the cited text. Causes in the other groups are as stated by the reporter.
- "None found" marks a plausible mechanism without a confirmed public report.
- Of the 20 reports in the two earlier samples, none is a data survival failure. The closest is [InferCost #116](https://github.com/defilantech/infercost/issues/116), where two Pods overlap on one persistent store.

| Input | Meaning |
|---|---|
| Pod | Rendered manifests |
| Image config | User, declared volumes, entrypoint and environment. The current reader opens this file and keeps only the user. |
| Image files | File owners, modes and contents from the layers. Not read today. |
| Old release | Baseline manifests and image configs |
| Cluster | Facts the target profile would have to record |

## Data survival

The new release is valid and often starts, but it no longer uses the existing data.

| Scenario | Contradiction | Required inputs | Reports |
|---|---|---|---|
| Image volume shadows the mounted volume | The Pod mounts storage at a parent of a path that the image declares as a volume. The runtime puts a temporary volume at that path. | Pod, image config | [SigNoz #834](https://github.com/SigNoz/charts/issues/834), [#865](https://github.com/SigNoz/charts/issues/865): accounts and dashboards lost after node replacement |
| Image moves its data path | `postgres:17` declares `/var/lib/postgresql/data`. `postgres:18` declares `/var/lib/postgresql` and sets `PGDATA` to `/var/lib/postgresql/18/docker`. | Pod, both image configs | [docker-library/postgres #1370](https://github.com/docker-library/postgres/issues/1370), Docker only |
| StatefulSet or claim renamed | Claim names derive from the StatefulSet name. A rename creates empty volumes. | Pod, old release | [GitLab chart #2532](https://gitlab.com/gitlab-org/charts/gitlab/-/issues/2532): repository data missing after `4.7.4` to `4.8.0` |
| Generated password changes | A new random password is rendered while the database keeps the first one | Old release, Pod, knowledge that the Secret protects stored data | [Wiki.js discussion #3844](https://github.com/requarks/wiki/discussions/3844) |
| Database major version changes | The new version refuses data files of the old version | Image tags or configs of both releases | [Bitnami #8025](https://github.com/bitnami/charts/issues/8025), [Meilisearch #159](https://github.com/meilisearch/meilisearch-kubernetes/issues/159) |
| Image replaced by one with another user or layout | Existing files belong to the old user, or expected configuration files are absent | Both image configs, Pod. Ownership of existing files is live state. | [AWX operator #1775](https://github.com/ansible/awx-operator/issues/1775), [Immich chart #55](https://github.com/immich-app/immich-charts/issues/55) |
| Claim deleted with the release | A claim rendered as an ordinary chart object is removed on uninstall | Pod, reclaim policy from the cluster | [Meilisearch #24](https://github.com/meilisearch/meilisearch-kubernetes/issues/24) |
| Storage mounted at the wrong path | The application writes elsewhere | Pod, application knowledge | [Grafana forum](https://community.grafana.com/t/losing-grafana-configurations-on-k8s-when-the-control-plane-is-rebooted/101243) |
| Rollback after a migration | Manifests return to the old version, the schema does not | Application knowledge | Documented by [Flagsmith](https://docs.flagsmith.com/deployment-self-hosting/administration-and-maintenance/upgrades-and-rollbacks) |

The declared volumes and `PGDATA` values of `postgres` 15, 17 and 18 were read from the public registry on 2026-12-29. SigNoz reports that CRI-O keeps the data on the claim in the same configuration, so the first scenario depends on the runtime.

## Image and Pod

| Scenario | Contradiction | Required inputs | Reports |
|---|---|---|---|
| Named user under `runAsNonRoot` | Implemented as [`kubelet.nonroot`](../spec/checks.md#non-root-startup) | Pod, image config | [ssl_exporter #102](https://github.com/ribbybibby/ssl_exporter/issues/102) |
| Probe calls a missing program | A new image removes `/bin/sh` or `curl` that an exec probe uses | Pod, image files | [etcd-operator #6](https://github.com/topfreegames/etcd-operator/pull/6): etcd `3.5.7` removed the shell, Pods never became ready. [docker-postfix #150](https://github.com/bokysan/docker-postfix/issues/150): `4.0.0` lacks `ps`, [seen in the lab](data-scan.md#notes) |
| Entrypoint changes under fixed arguments | The Pod sets `args` only, and the new entrypoint handles them differently | Pod, both image configs | None confirmed. One report could not be opened. |
| Mounted volume hides image files | Files shipped at the mount path become invisible | Pod, image files | [Ignition forum](https://forum.inductiveautomation.com/t/bug-in-the-docker-container-image-ignition-8-preventing-new-volume-mounts-seeding-properly/111259) |
| Pod user cannot use image files | `runAsUser` differs from the owner of application directories | Pod, image files | [HiveMQ forum](https://community.hivemq.com/t/the-runas-user-displays-i-have-no-name/2657), [OpenShift #23369](https://github.com/openshift/origin/issues/23369) |
| Read-only root filesystem | The application writes to a path without a volume | Pod, application knowledge | [OpenSearch chart #369](https://github.com/opensearch-project/helm-charts/issues/369), [Kong](https://developer.konghq.com/support/how-do-i-use-securitycontext-readonlyrootfilesystem-true-when-deploying-kong/) |
| Low port without privileges | A non-root process binds a port below 1024 | Pod, image files, application knowledge | [Traefik forum](https://community.traefik.io/t/error-opening-listener-listen-tcp-bind-permission/27533) |
| Mounted script is not executable | The command is a ConfigMap file without an execute bit | Pod | [Red Hat solution 7024882](https://access.redhat.com/node/7024882), title only |
| Key file mode too open | `fsGroup` adds group access to a key that the program requires to be private | Pod, application knowledge | [StackGres #3014](https://gitlab.com/ongresinc/stackgres/-/issues/3014) |
| Entrypoint changes ownership of a mount | The volume refuses `chown` | Pod, image files | [mongo #127](https://github.com/docker-library/mongo/issues/127) |
| Heap larger than the memory limit | `-Xmx` in the image or Pod exceeds `resources.limits.memory` | Pod, image config | None confirmed |

## Storage and cluster

| Scenario | Contradiction | Required inputs | Reports |
|---|---|---|---|
| StorageClass does not exist | The claim names a class that the cluster lacks | Pod, cluster | [Grafana Loki forum](https://community.grafana.com/t/helm-installation-with-persisistent-storage-does-not-bind-storage/45672) |
| Access mode not supported | `ReadWriteMany` on block storage | Pod, cluster | [Red Hat solution 7013179](https://access.redhat.com/solutions/7013179), title only |
| Two default classes | A claim without a class is rejected by older versions | Pod, cluster | [GKE forum](https://discuss.google.dev/t/gke-standard-cluster-pods-creation-failure-more-than-one-default-storage-class-was-found/127388) |
| Single-node volume used by several Pods | Two workloads or an overlapping rollout share a `ReadWriteOnce` claim | Pod. The nodes are live state. | [Airbyte #16698](https://github.com/airbytehq/airbyte/issues/16698) |
| Storage driver missing after a cluster upgrade | The built-in provisioner now needs a separate driver | Cluster | [EKS operator #106](https://github.com/rancher/eks-operator/issues/106), [GitLab chart #4510](https://gitlab.com/gitlab-org/charts/gitlab/-/issues/4510) |
| Ownership change on a large volume | `fsGroup` without `fsGroupChangePolicy: OnRootMismatch` delays startup | Pod. The file count is live state. | [Cloudflare](https://blog.cloudflare.com/one-line-kubernetes-fix-saved-600-hours-a-year/), [GitLab chart #3819](https://gitlab.com/gitlab-org/charts/gitlab/-/issues/3819) |
| Volume expansion not allowed | The new size needs a class that permits expansion | Old release, cluster | None found |
| Pod Security level | The namespace enforces `restricted`. A Deployment is admitted and its Pods are rejected. | Pod, cluster | [Airflow #27318](https://github.com/apache/airflow/issues/27318) |
| Quota requires limits | One container has no request or limit | Pod, cluster | [Kubernetes forum](https://discuss.kubernetes.io/t/failed-quota-when-limits-cpu-is-set/18494), [Temporal forum](https://community.temporal.io/t/helm-charts-deployment-fails/1685) |
| No node left for the rollout | Required anti-affinity or a host port needs a spare node | Pod, cluster | [Red Hat bug 2024173](https://bugzilla.redhat.com/show_bug.cgi?id=2024173), [Kubernetes forum](https://discuss.kubernetes.io/t/failed-scheduling-when-using-deployment-with-host-port/5111) |
| Class object missing | `PriorityClass` or `RuntimeClass` is absent | Pod, cluster | [approver-policy #403](https://github.com/cert-manager/approver-policy/pull/403), [GPU operator #730](https://github.com/NVIDIA/gpu-operator/issues/730) |
| Runtime too old for the node | An old JVM does not see its memory limit on cgroup v2 nodes | Image files, cluster | [AKS guide](https://learn.microsoft.com/en-us/troubleshoot/azure/azure-kubernetes/create-upgrade-delete/aks-memory-saturation-after-upgrade) |
| Page size | An ARM64 binary built for 4K pages fails on larger pages | Image files, cluster | [Cube #10152](https://github.com/cube-js/cube/pull/10152), [jemalloc #2639](https://github.com/jemalloc/jemalloc/issues/2639) |
| Address family | The application listens on IPv4 only, the cluster uses IPv6 | Cluster, application knowledge | [GitLab chart #4906](https://gitlab.com/gitlab-org/charts/gitlab/-/issues/4906), [Quickwit #5913](https://github.com/quickwit-oss/quickwit/issues/5913) |

## Old and new release

| Scenario | Contradiction | Required inputs | Reports |
|---|---|---|---|
| Immutable field changed | Selector, claim template, Job template or `roleRef` differs under the same name | Old release | [Airflow #28734](https://github.com/apache/airflow/issues/28734), [SonarQube forum](https://community.sonarsource.com/t/new-statefulset-selector-forces-deletion-of-sonarqube-sts-for-every-upgrade/132331), [Falco](https://www.osso.nl/blog/falco-helm-upgrade-labelselector-field-immutable/), [Dapr #5794](https://github.com/dapr/dapr/pull/5794) |
| CRD left at the old version | Helm does not upgrade files in `crds/` | Both chart versions, not only rendered manifests | [Node Feature Discovery #1637](https://github.com/kubernetes-sigs/node-feature-discovery/issues/1637), [Dynatrace forum](https://community.dynatrace.com/t/update-crd-with-new-beta-versions-not-upgrading/52781) |
| Removed API in the stored release | Helm cannot read its own previous manifest | Old release, cluster version | [Kong](https://developer.konghq.com/support/kong-gateway-no-matches-for-kind-horizontalpodautoscaler-in-version-autoscaling-v2beta2/), [Auto Deploy #50](https://gitlab.com/gitlab-org/cluster-integration/auto-deploy-image/-/issues/50) |
| Object already owned elsewhere | Helm refuses to adopt an existing object | Live state | [KEDA](https://keda.sh/troubleshooting/helm-upgrade-crd/), [Kubernetes forum](https://discuss.kubernetes.io/t/having-trouble-to-deploy-kubernetes-dashboard-invalid-ownership-metadata/30077) |
| Configuration changed without a restart | The ConfigMap differs, the Pod template does not. Planned as [`config.env-refresh`](../spec/checks.md#configmap-refresh). | Old release | [Sematic #1094](https://github.com/sematic-ai/sematic/pull/1094) |
| Image no longer published | An unchanged reference stops working | Registry | [Bitnami #36325](https://github.com/bitnami/charts/issues/36325) |

## Links between objects

| Scenario | Contradiction | Required inputs | Reports |
|---|---|---|---|
| Secret key missing | The container references a key that the Secret lacks | Pod, cluster for external Secrets | [New Relic #661](https://github.com/newrelic/helm-charts/issues/661) |
| Hook needs a later object | A hook runs before its Secret or ServiceAccount exists | Pod | [Kong chart #159](https://github.com/Kong/charts/issues/159), [Helm #8694](https://github.com/helm/helm/issues/8694), [Telepresence #4348](https://github.com/telepresenceio/telepresence/issues/4348) |
| Autoscaler and fixed replicas | Each upgrade resets the replica count | Pod | [Auto Deploy #194](https://gitlab.com/gitlab-org/cluster-integration/auto-deploy-image/-/issues/194) |
| Autoscaler without requests | Utilization cannot be computed | Pod | [Kubernetes #124307](https://github.com/kubernetes/kubernetes/issues/124307) |
| Disruption budget blocks node drains | No Pod may be evicted | Pod | [AKS guide](https://learn.microsoft.com/en-us/troubleshoot/azure/azure-kubernetes/error-codes/unsatisfiablepdb-error) |
| Sidecar keeps a Job running | The injected container never exits | Pod, cluster | [Bitnami #5835](https://github.com/bitnami/charts/issues/5835), [YugabyteDB forum](https://forum.yugabyte.com/t/istio-sidecars-cause-setup-credentials-job-to-never-finish/4814) |
| Network policy blocks a webhook | The policy omits the webhook port | Pod, cluster | [cert-manager #5787](https://github.com/cert-manager/cert-manager/issues/5787) |
| Service name overrides a setting | A Service named `redis` injects `REDIS_PORT` | Pod, application knowledge | None found |

## Derived scenarios

These follow from the same method but were not searched for. No report is claimed.

| Scenario | Contradiction | Required inputs |
|---|---|---|
| Storage becomes temporary | A chart default changes, and a path moves from a claim to an `emptyDir` | Old release |
| Same claim, other folder | `subPath` or the mount path changes, and the application starts with an empty folder | Old release |
| Mount hides the entrypoint | A volume covers the directory that holds the entrypoint program | Pod, image config |
| Pod replaces an image variable | The Pod sets `PATH` or `JAVA_HOME` and removes the value that the image needs | Pod, image config |
| Relative command, new working directory | The Pod runs `./start.sh`, and the new image starts in another directory | Pod, both image configs |
| Port moves with a rootless image | The image changes its port from 80 to 8080, and probes and Services keep 80 | Pod, both image configs |
| Architectures differ | One tag has another user or volume on ARM64 than on AMD64 | Pod, image configs of both platforms |
| Containers of one Pod disagree | An init container writes files as root, and the main container runs as another user | Pod, image configs |
| Port clash in one Pod | A sidecar and the application listen on the same port | Pod, image configs |
| Service selects the wrong Pods | A new component carries the labels that an old Service selects | Old release |
| Certificate renewed, server not restarted | Helm renders a new certificate and CA bundle, and the webhook Pod keeps the old one | Old release |
| Protection removed | The new release drops a NetworkPolicy, disruption budget or security setting without an error | Old release |
| Shutdown cut short | A `preStop` delay is as long as the termination grace period | Pod |
| Startup budget shrinks | The probe allows less time than the previous release needed to start | Old release, observed startup time |
| Cluster membership loses its quorum | A StatefulSet default drops from three replicas to one | Old release, application knowledge |

The first two extend the [data survival](#data-survival) group. All of its manifest-based cases reduce to one question: whether a persistent path still leads to the same folder on the same claim. The [scan](data-scan.md) tests that question. It found the second case in the mail and Artifact Hub charts.

## Coverage by existing tools

The published rule lists were read on 2026-12-29. No tool was run.

| Group | Existing coverage |
|---|---|
| Links between objects | Largest overlap. [kube-linter](https://github.com/stackrox/kube-linter/blob/main/docs/generated/checks.md) checks missing Secrets, ServiceAccounts, dangling selectors and disruption budgets. [kube-score](https://github.com/zegl/kube-score/blob/master/README_CHECKS.md) checks fixed replicas under an autoscaler. [Popeye](https://github.com/derailed/popeye) checks references on a live cluster. |
| Old and new release | The API server [dry run](https://kubernetes.io/docs/reference/using-api/api-concepts/#dry-run) runs admission and validation, which covers immutable fields. It needs cluster access. A renamed StatefulSet is a valid new object and is not rejected. [helm-diff](https://github.com/databus23/helm-diff) shows the change without its consequence. |
| Storage and cluster | [Troubleshoot](https://troubleshoot.sh/docs/analyze/storage-class/) preflights check storage classes on a live cluster if the vendor writes the check |
| Image and Pod, data survival | No rule found in kube-linter, kube-score, Polaris, Popeye or the Kyverno policy library that compares image configuration or files with Pod settings. Custom Kyverno policies can read image configuration. |

[chart-testing](https://github.com/helm/chart-testing) installs a chart and can upgrade it from its previous revision. Whether it notices lost data depends on the chart's own tests.

## Frequency evidence

[Configuration Defects in Kubernetes](https://arxiv.org/abs/2512.05062) classifies 719 defects from 185 open source repositories and measures eight static analysis tools.

| Category | Defects | Best recall of the eight tools |
|---|---|---|
| Entity referencing, such as wrong names or labels | 125 | 0.01 |
| Unsatisfied dependency, such as a missing access mode or image | 105 | No tool covers it |
| Version incompatibility | 58 | 0.02 |
| Volume mounting | 30, of which 13 caused an outage | No tool covers it |

- The categories do not map exactly to this catalog. Volume mounting also includes simple naming errors.
- The study covers defects fixed in repositories, not failures of production upgrades.
- The recall values show that a published rule does not imply detection in practice.

## Candidate direction

Data survival is the strongest group: the damage is severe, the release looks healthy, and no reviewed tool states the consequence. The first three scenarios need only manifests and image configs from both releases. In the [scan](data-scan.md#observations), only the comparison of manifests produced findings.

| Open question | Evidence required |
|---|---|
| Do unreported cases exist in current public charts? | Two were found by the [data survival scan](data-scan.md#result) and [reproduced in the lab](data-scan.md#lab-confirmation). |
| Is the false alarm rate acceptable? | 4 of 7 flagged charts had a real finding in the same scan |
| Do users need the check? | Interviews or accepted fixes from chart maintainers |

Part of this group is implemented as [`storage.continuity`](../mvp.md#storage-continuity). No other scenario is scheduled by its inclusion.
