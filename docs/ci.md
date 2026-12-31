# Advisory upgrade reviews

The [GitHub Actions workflow](../examples/ci/github-actions.yml) and [GitLab CI job](../examples/ci/gitlab-ci.yml) review rendered manifests before a merge. Both use the same [review script](../examples/ci/review.sh). They are opt-in examples. Neither deploys workloads, collects images, uploads reports or posts comments.

## Try it locally

Run from the root of a checkout that contains the examples. The first command checks a Nexus upgrade. The second checks two versions of a Service.

```sh
base=$(git rev-parse HEAD)
sh examples/ci/review.sh "$base" "$base" \
  testdata/storage/releases/nexus3-4.45.1/rendered.yaml \
  testdata/storage/releases/nexus3-5.28.0/rendered.yaml \
  testdata/storage/profiles/arm64.json apps
sh examples/ci/review.sh "$base" "$base" \
  testdata/upgrade/old.yaml testdata/upgrade/new.yaml \
  testdata/storage/profiles/arm64.json apps
```

Both commands read committed files. The Nexus review reports `STORAGE_UNUSED`, names the baseline claim and recommends preserving it or verifying a migration. The Service review shows `SERVICE_TRANSITION_GAP` and both rollout orders. Each command exits 0 after printing the advisory summary.

## Result handling

The checker runs with `--upgrade --strict --format markdown`. Strict mode distinguishes unknown evidence from complete checks. The wrapper keeps these findings advisory.

| Checker exit | Review | Job |
|---|---|---|
| 0 | No failed checks or strict coverage gaps | Continues |
| 1 | One or more requirements fail | Continues with failures visible |
| 2 | Coverage is incomplete without a confirmed failure | Continues with gaps visible |
| 3 or unexpected | The review could not complete | Fails |

The summary includes the original checker exit code. Setup errors, missing files and invalid summaries also fail the job. The wrapper withholds raw checker diagnostics from shared logs. To troubleshoot, reproduce with the same files and the [local CLI](guide.md#6-check). Use `--format json` locally for every finding and its evidence.

## Prepare the inputs

1. Keep a sanitized render of the last healthy release and an operator-reviewed profile in the base commit. A Git revision alone does not establish rollout health. Refresh the baseline only after verifying deployment.
2. Provide the proposed render in the reviewed commit. Use the same release name and namespace and render the candidate with Helm upgrade semantics. See the [rendering guide](guide.md#3-render-the-new-version).
3. Set the baseline, candidate and profile paths relative to the repository root. The two manifest paths can be identical when comparing the same file across revisions. The script reads regular Git blobs up to 32 MiB. It ignores uncommitted files and rejects symlinks.
4. Include `examples/ci/review.sh` in the base before enabling the job. With the KubePact source tree in the base, the script builds from a temporary archive of that revision. The build requires Go and access to its modules. Outside this repository, install a reviewed KubePact binary with Markdown support on the runner and set `KUBEPACT_BIN` to its absolute path. Keep it outside the candidate workspace.

Optional runner variables can point to local evidence directories. `KUBEPACT_IMAGES` supplies current metadata. `KUBEPACT_BASELINE_IMAGES` supplies a separate snapshot saved at the last healthy deployment. Without current image evidence, platform checks normally remain unknown. See [image collection](guide.md#5-collect-image-data).

## GitHub Actions

Copy the [workflow](../examples/ci/github-actions.yml) to `.github/workflows/kubepact.yml`. Set the four fallback values in the review step's `env` block. The default example compares the included Service manifests. The [pull request event](https://docs.github.com/en/actions/reference/events-that-trigger-workflows#pull_request) supplies the base SHA and proposed merge commit. The job writes Markdown to the [job summary](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-commands#adding-a-job-summary).

For a reusable workflow, keep the `workflow_call` trigger and remove the direct `pull_request` trigger to avoid duplicate runs. Invoke it from another pull request workflow in the same repository.

```yaml
name: Review release
on: pull_request
permissions:
  contents: read
jobs:
  upgrade:
    uses: ./.github/workflows/kubepact.yml
    with:
      baseline: deploy/healthy.yaml
      candidate: deploy/rendered.yaml
      profile: deploy/site.json
      namespace: apps
```

## GitLab CI

Copy the [job](../examples/ci/gitlab-ci.yml) into the root `.gitlab-ci.yml`. Adjust its four input variables and use an existing stage if the pipeline has no `test` stage. The [merge request rule](https://docs.gitlab.com/ci/pipelines/merge_request_pipelines/) selects merge request pipelines. The [diff base SHA and pipeline commit](https://docs.gitlab.com/ci/variables/predefined_variables/) supply the two revisions. The job prints the Markdown summary in its log.

## Trust boundary

Use isolated, unprivileged runners without deployment credentials. Restrict access to logs and summaries. They contain workload names, paths and resource identifiers. Never commit Secret values or export private Helm values into a review. Use a separate protected process to prepare sensitive inputs.

The examples read the helper, profile and baseline from the review base. The proposed manifest is data. A contributor may still edit the CI definition itself. Protect workflow changes, review updates to [pinned actions](https://docs.github.com/en/actions/reference/security/secure-use#using-third-party-actions) and the runner image, and keep write tokens and secrets out of untrusted pipelines. These jobs are advisory and cannot authorize deployment.

## Verification

`go test ./examples/ci` runs both YAML shell steps in temporary Git repositories. The tests cover a healthy comparison with image evidence, mixed-version routing, an immutable selector, invalid YAML, a symlink and an absent file. The proposed revision also changes the profile, baseline, build inputs and helper. The tests verify that those replacements do not control the review.

On 2026-12-31 all 12 cases passed on macOS and in a disposable ARM64 Linux VM created with [vfkit-nix](https://github.com/melonlorrd/vfkit-nix). The Linux run used the pinned GitLab image filesystem, Go 1.27.5 and a local module cache with outbound traffic blocked. The test ran both scripts under `sh`. Hosted runners, event delivery and summary rendering remain untested.
