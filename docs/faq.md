# KubePact FAQ

KubePact compares the last healthy Kubernetes release with a proposed upgrade. It runs offline and reports which workload requirements pass, fail or lack evidence. Start with an advisory review of a stateful upgrade.

## What does KubePact add to Helm Diff, Kyverno or Conftest?

[Helm Diff](https://github.com/databus23/helm-diff) shows what a Helm upgrade changes. [Kyverno](https://kyverno.io/docs/subprojects/kyverno-cli/) evaluates policies against resources. [Conftest](https://www.conftest.dev/) runs Rego tests on structured configuration. KubePact supplies built-in checks that connect resources across two releases and explain the operational consequence of a change.

In the [Nexus example](../README.md#try-an-upgrade), the replacement Pod still mounts `/nexus-data`. The claim backing that path changes. KubePact names the previous claim and flags the need to preserve it or migrate the data. In the [ARM64 lab](testing/lab.md#recorded-storage-run), Helm succeeded and the Pod became ready, but the previous administrator login stopped working. The lab used a substitute baseline image.

Custom policies can cover some of the same cases. If a team's existing checks already identify the affected workload, consequence and corrective action, the additional value may be small.

## How much configuration needs maintenance?

The [current CLI](mvp.md#command) requires a local profile even for checks that use only rendered resources. The minimum for an upgrade review is two renders and one profile.

| Input | When to update it |
|---|---|
| Last healthy render | After verifying a deployment. A merged commit alone does not establish health. |
| Candidate render | For each proposal. Match the intended release name, namespace, values and rendering options. |
| [Target profile](guide.md#4-describe-the-cluster) | When the platform, runtime, admission behavior or relevant storage assumptions change. The current model supports one Linux pool. |
| Optional image snapshots and application declarations | When image digests, migration plans, reader requirements or startup behavior change. Keep the historical snapshot with the healthy release. |

Start with one workload and its real target profile. Add optional evidence only for decisions the team needs to make. The [example profile](../testdata/storage/profiles/arm64.json) describes the lab.

## Which checks work without image evidence?

| Evidence available | Examples of decisions |
|---|---|
| Both renders and the target profile | Deployment selector changes, immutable StatefulSet fields, claim continuity, mixed-version Service routing and hook dependencies |
| Image metadata | Platform selection, image user and declared data paths. Independent historical evidence also enables rollback digest comparisons. |
| Image history and reviewed declarations | Physical data format compatibility, schema reader requirements and PostgreSQL remount permissions |

Some decisions need additional facts even with both renders. Claim continuity requires confirmation that admission preserves volumes. An explicit `runAsUser` can resolve a non-root check without image metadata on a supported runtime.

An omitted optional declaration can leave a check out of scope entirely. For example, without `schemaMigrations` there are no schema results. A configured migration with missing evidence yields `unknown`. Review [check coverage](spec/checks.md#rendered-upgrades) alongside the exit code.

## How many false positives should a team expect?

The production rate is unknown. The [PostgreSQL remount repeat](testing/accuracy.md#repeat-with-permission-declarations) blocked three failed starts and zero of six working controls. These were known cases with reviewed declarations on one ARM64 cluster.

Missed failures matter too. A [separate study](testing/accuracy.md#public-results) using evaluator 0.9.0, plain manifests and a lab profile identified one cause in 13 reduced public failure reports. That sample had no healthy controls, so it cannot measure false positives.

To evaluate a pilot, record findings before deployment and compare them with verified outcomes. Count incorrect blocks on healthy upgrades, missed failures, unresolved checks and tool errors separately. An incompletely assessed upgrade can exit 0 in default mode.

## How does KubePact fit into Argo CD or Flux?

Run a separate CI job before reconciliation. Supply the final rendered Kubernetes resources for both revisions. KubePact does not interpret an `Application`, `HelmRelease` or `Kustomization` as the workloads it generates.

- **Argo CD** uses [Helm for rendering](https://argo-cd.readthedocs.io/en/stable/user-guide/helm/). Preserve the effective release name, values and overrides. Review hook ordering separately because Argo CD controls the sync lifecycle.
- **Flux** users should include [Helm post-renderers](https://fluxcd.io/flux/components/helm/helmreleases/#post-renderers) and relevant substitutions. [Dry-run Kustomization builds](https://fluxcd.io/flux/cmd/flux_build_kustomization/) skip substitutions sourced from Secrets and ConfigMaps. Flag any resulting gaps in the review.

The following command produces a Markdown review for the `apps` namespace.

```sh
kubepact check candidate.yaml --baseline healthy.yaml --upgrade \
  --namespace apps --profile site.json --format markdown
```

The CLI returns 1 for a failed check and 3 for a tool error. With `--strict`, incomplete coverage returns 2 when no check fails. The [GitHub Actions example](ci.md#result-handling) keeps findings advisory and fails the job on tool errors. The review script runs in temporary repositories locally and on GitHub-hosted runners. Live pull request events, hosted summary rendering and end-to-end reconciliation with either controller remain untested.

## Does the checker need cluster credentials or private infrastructure access?

No. `kubepact check` reads local files. Preparing a baseline from a live release or verifying a target profile can require separate access. A review job can use previously prepared artifacts without a kubeconfig.

The optional [image collector](guide.md#5-collect-image-data) contacts registries anonymously. It cannot authenticate to a private registry. Omit collection or provide compatible local image evidence through a trusted process. Keep credentials and Secret values out of review artifacts and restrict access to reports, which include workload and resource names.
