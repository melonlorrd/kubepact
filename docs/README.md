# Documentation index

KubePact v1alpha1 is a design. The [MVP](mvp.md) subset is implemented. The `kubelet.nonroot` and `storage.continuity` predictions each matched one recorded [lab run](testing/lab.md). No Kubernetes version is certified.

| Page | Contents |
|---|---|
| [PostgreSQL demo](demo.html) | Open the downloaded file in a browser to compare upgrade and rollback findings offline |
| [KubePact FAQ](faq.md) | Tool comparisons, setup, evidence, accuracy, GitOps integration and access requirements |
| [Check a Helm upgrade](guide.md) | Steps for checking an installed release |
| [Advisory upgrade reviews](ci.md) | GitHub Actions example, inputs and exit handling |
| [MVP](mvp.md) | Current scope, contracts, tasks and exit criteria |

## Specification

These pages cover the full v1alpha1 design, including features outside the MVP.

| Page | Contents |
|---|---|
| [Architecture](spec/architecture.md) | Components, execution order, caching and replay |
| [Inputs](spec/inputs.md) | Commands, release layout, profiles and application contracts |
| [Model](spec/model.md) | Identities, facts, placement and comparison |
| [Checks](spec/checks.md) | Built-in checks and their limits |
| [Rules](spec/rules.md) | Go and OPA responsibilities, pack format and updates |
| [Reporting](spec/reporting.md) | Verdicts, coverage, CI gates and exit codes |
| [Security](spec/security.md) | Credentials, sensitive data, untrusted input and lab isolation |

## Testing

| Page | Contents |
|---|---|
| [Lab](testing/lab.md) | VM environment, procedures, recorded runs and expected observations |
| [Operational use cases](testing/use-cases.md) | Public reports, 100 major chart upgrades, operator decisions and controlled ARM64 observations |
| [Unseen chart upgrades](testing/holdout.md) | Independent Kubernetes API observations of Deployment updates |
| [Upgrade accuracy](testing/accuracy.md) | Incident selection, gate misses, false positives and PostgreSQL controls |
| [Validation](testing/validation.md) | Test matrix, support claims and release criteria |
| [Performance](testing/performance.md) | Resource limits, benchmarks and budgets |

## Background

| Page | Contents |
|---|---|
| [Design](background/design.md) | Users, workflow and product scope |
| [Decisions](background/decisions.md) | Tradeoffs and conditions for revisiting them |
| [Roadmap](background/roadmap.md) | Candidate work after the MVP |
| [Incidents](background/incidents.md) | Usefulness gate and public failure reports |
| [Failure scenarios](background/failure-scenarios.md) | Catalog of contradictions between images, manifests, releases and clusters |
| [Data survival scan](background/data-scan.md) | Rules and result of a scan of public charts |
| [Plain file trial](background/plain-trial.md) | Result of running the checker on 10 published charts |
| [Trial with image data](background/image-trial.md) | Result of running the checker with image data on 33 chart pairs |
| [Known failures](background/known-failures.md) | Result of running the checker on 13 upgrades with a public failure report |
| [Image availability proposal](background/image-scope.md) | Scope change that was not adopted, and its demand test |

## Maintenance

- Each behavior has one owning page. Changed tradeoffs are recorded in [decisions](background/decisions.md).
- Behavior changes include the matching acceptance test.
