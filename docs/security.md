# Security and privacy

Assume the operator may have administrator credentials and the proposed release may be untrusted. Keep cluster authority outside ordinary evaluation.

```mermaid
flowchart TD
    Candidate["Untrusted release artifacts"] --> Reader["Bounded reader"]
    Reader --> Safe["Allowlisted facts and change flags"]
    Packs["Operator-approved packs"] --> Engine["Restricted policy evaluation"]
    Safe --> Engine
    Engine --> Report["Confidential local report"]
    Report --> Score["Lab comparison"]
    Runner["Isolated runner with private credentials"] --> Lab["Temporary cluster"]
    Lab --> Score
```

## Offline checker

| Boundary | Required controls |
|---|---|
| Files | Read explicitly provided inputs. Reject absolute paths in bundles, escapes, unsafe links, duplicate fields and malformed archives. Write only requested output. |
| Images | Verify descriptors. Inspect bounded metadata without running images or unpacking layer paths onto the host. Apply [resource ceilings](performance.md#input-limits). |
| Identity | No kubeconfig discovery, credential helpers, cluster clients or ambient registry authentication. |
| Execution | No shell hooks, application execution, automatic chart rendering, network fallback, telemetry or executable plugins. |
| Policy | Use operator-approved, pinned packs. Isolate pack data and entrypoints. Expose only deterministic built-ins. Deny network, environment, time, random and print functions. |

A digest identifies content. Review unfamiliar packs in a restricted environment before approval. Candidate-controlled files cannot grant access, change the trusted pack list or remove mandatory checks.

## Sensitive data

1. Restrict fields at ingestion. Drop Secret values, plaintext environment values, arbitrary annotations and free-form payloads before building the model.
2. Compare ConfigMap keys and submitted templates in memory within the input boundary. Retain only structural metadata and change flags. Discard original contents.
3. Never publish hashes of low-entropy secrets. Report unsupported sensitive comparisons as unknown.
4. Treat profiles and detailed reports as confidential. Use restrictive permissions. Export only operator-approved sanitized evidence.
5. Exercise errors as well as the success path with synthetic markers. Check stdout, stderr, caches, reports and temporary files for leaks.

A declared external secret identifies intent. It cannot prove that the correct credential exists or works.

## Delivery identity

Bind the report to trusted release identity, selected image descriptors and target revision. A later re-render, mirror substitution or target change invalidates the binding. When exact binding cannot be established, label the result conditional. A site can require verified delivery identity for promotion.

## Disposable lab

- Use synthetic data on an isolated runner with no production connectivity.
- Generate a private kubeconfig. Confirm the expected cluster identity before any mutation. Refuse an existing context.
- Keep host credentials outside workloads. Bound the runner lifetime and clean up only resources created by that invocation.
- Enforce the [lab protocol](lab.md) on success, failure and interruption.

## Future integrations

| Capability | Boundary |
|---|---|
| Live collection | Separate, explicit read-only identity with allowlisted resources and scope. No Secret reads, exec, proxy or writes. [Secret list and watch can reveal contents](https://kubernetes.io/docs/concepts/security/rbac-good-practices/#listing-secrets). |
| Server dry-run | Separate authorization because [dry-run requires equivalent write permissions](https://kubernetes.io/docs/reference/using-api/api-concepts/#dry-run-authorization). A Deployment dry-run cannot observe future Pod creation. |
| Tracing and smoke tests | Isolate privileged collection from the CLI. Treat test scripts as untrusted. Preserve dropped-event counts and coverage gaps. |
| Optional AI | Use approved sanitized projections only. No credentials, tool authority, suppression, deployment or verdict changes. Recheck proposed patches before review. |

[Architecture](architecture.md) · [Rule packs](rules.md) · [Acceptance tests](validation.md)
