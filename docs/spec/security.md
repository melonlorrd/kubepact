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
| Files | Read explicitly provided inputs. Reject absolute paths in bundles, escapes, unsafe links and malformed archives. Reject duplicate fields, except in [rendered YAML](../mvp.md#repeated-keys). Write only requested output. |
| Images | Verify descriptors. Inspect bounded metadata without running images or unpacking layer paths onto the host. Apply [resource ceilings](../testing/performance.md#input-limits). |
| Identity | No kubeconfig discovery, credential helpers, cluster clients or ambient registry authentication. |
| Execution | No shell hooks, application execution, automatic chart rendering, network fallback, telemetry or executable plugins. |
| Policy | Use operator-approved, pinned packs. Isolate pack data and entrypoints. Expose only deterministic built-ins. Deny network, environment, time, random and print functions. |

A digest identifies content. Review unfamiliar packs in a restricted environment before approval. Candidate-controlled files cannot grant access, change the trusted pack list or remove mandatory checks.

## Image collection

[`kubepact-images`](../mvp.md#image-collection) is the only program with network access. The checker does not import its registry code.

| Boundary | Required controls |
|---|---|
| Destinations | The registries that the given files name, the token services that these registries name and the storage hosts to which they redirect. The collector connects directly on HTTPS port 443 and ignores ambient proxy settings. It checks all resolved addresses, rejects private and reserved ranges and dials a checked address with the original TLS server name. It drops authorization on every redirect. |
| Sent data | Image names, tags and digests. No other content of the files, and no name of the target. |
| Identity | Anonymous. Docker configuration, credential helpers and kubeconfig are not read. A token goes only to the registry for which it was requested and never to a redirect target. |
| Received data | Untrusted. Each image is limited to 32 MiB. A collection is limited to 512 references and 256 MiB of evidence, and every digest is verified. Nothing is unpacked or executed. |
| Written data | Only the new directory named by `--out`. The rendered files can contain Secret values and stay outside the directory. Failure metadata is limited to validated references, platforms, stages and fixed reason strings. Never persist error text, responses, challenge parameters, redirect URLs, headers or credentials in failure records. |

Use `kubepact-images --list` to review references offline. Untrusted artifacts can still choose public destinations. Isolate the collector from internal services and restrict egress independently, including public addresses used internally. Protect the complete public image configs on disk.

## Sensitive data

1. Restrict fields at ingestion. Drop Secret values, plaintext environment values, arbitrary annotations and free-form payloads before building the model.
2. Compare ConfigMap keys and submitted templates in memory within the input boundary. Retain only structural metadata and change flags. Discard original contents.
3. Never publish hashes of low-entropy secrets. Report unsupported sensitive comparisons as unknown.
4. Treat profiles and detailed reports as confidential. Use restrictive permissions. Export only operator-approved sanitized evidence.
5. Exercise errors as well as the success path with synthetic markers. Check stdout, stderr, caches, reports and temporary files for leaks.

Schema revision annotations are untrusted. Match them against the reviewed profile inside the input reader and discard unmatched contents. Keep migration declarations under operator control. A candidate can reuse an approved annotation while changing SQL or configuration. Bind the reviewed plan to the actual release in the delivery process. Never derive approval from the annotation alone.

For PostgreSQL remounts, match literal `PGDATA` against the trusted path during input processing. Project the comparison and a bounded startup classification into permission facts. Never include untrusted commands, arguments or environment values in these facts. Keep storage behavior and image entrypoint declarations under operator control. Recheck them when the storage configuration, startup options, initialization or image changes.

A declared external secret identifies intent. It cannot prove that the correct credential exists or works.

## Delivery identity

Bind the report to trusted release identity, selected image descriptors and target revision. A later re-render, mirror substitution or target change invalidates the binding. When exact binding cannot be established, label the result conditional. A site can require verified delivery identity for promotion.

## Disposable lab

- Use synthetic data on an isolated runner with no production connectivity.
- Access the cluster only from inside the lab VM. Never read or write a kubeconfig on the host. Confirm the expected node version and architecture before any mutation.
- Keep host credentials outside workloads. Bound the runner lifetime and clean up only resources created by that invocation.
- Enforce the [lab protocol](../testing/lab.md) on success, failure and interruption.

## Future integrations

| Capability | Boundary |
|---|---|
| Live collection | Separate, explicit read-only identity with allowlisted resources and scope. No Secret reads, exec, proxy or writes. [Secret list and watch can reveal contents](https://kubernetes.io/docs/concepts/security/rbac-good-practices/#listing-secrets). |
| Server dry-run | Separate authorization because [dry-run requires equivalent write permissions](https://kubernetes.io/docs/reference/using-api/api-concepts/#dry-run-authorization). A Deployment dry-run cannot observe future Pod creation. |
| Tracing and smoke tests | Isolate privileged collection from the CLI. Treat test scripts as untrusted. Preserve dropped-event counts and coverage gaps. |
| Optional AI | Use approved sanitized projections only. No credentials, tool authority, suppression, deployment or verdict changes. Recheck proposed patches before review. |
