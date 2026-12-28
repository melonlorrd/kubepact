# Rules and packs

Go resolves Kubernetes and filesystem facts. Embedded [OPA with Rego v2](https://www.openpolicyagent.org/docs/policy-reference/keywords/import#importing-regov2) evaluates selected rules over those facts. The first implementation uses one engine and no arbitrary executable plugins.

## Rule selection

```mermaid
flowchart TD
    I["A deployment fails"] --> A{"Can an existing check express the need?"}
    A -->|Yes| C["Declare an app requirement"]
    A -->|No| F{"Are the relevant facts available?"}
    F -->|Yes| R["Add a scoped policy or behavior rule"]
    F -->|No| G["Document the gap and extend the resolver"]
    G --> R
    C --> T["Test healthy, broken and missing evidence"]
    R --> T
```

| Kind | Owner | Example |
|---|---|---|
| Platform behavior | First-party rules | How a given kubelet version treats a named image user |
| App requirement | Application team | A specific container must read a file at startup |
| Site policy | Operator | Production workloads must set an explicit UID |

Each remains independently identifiable. A site preference cannot rewrite the predicted platform behavior.

## Pack manifest

The CLI ships first-party defaults. Community packs stay in independent repositories. Operators explicitly select local directories delivered by Git, CI or offline transfer. No global catalog, automatic subscription, remote fetch or update occurs during a check.

The following `pack.json` example declares a policy that requires an explicit UID.

```json
{
  "apiVersion": "kubepact.dev/v1alpha1",
  "id": "example.org/platform",
  "version": "1.0.0",
  "inputSchema": "kubepact.dev/v1alpha1",
  "rules": [{
    "id": "explicit-uid",
    "kind": "policy",
    "scope": "container",
    "entrypoint": "data.platform.explicit_uid.result",
    "requires": ["identity.explicitUID"]
  }]
}
```

## Import and update

1. Review metadata, Rego modules and synthetic fixtures. Each rule needs a working control, a failure and an evidence-loss case.
2. Pin pack ID, version and content digest in trusted configuration. Hash sorted relative paths and regular file bytes with length prefixes.
3. Reject absolute paths, path escapes, links, duplicate entries and unexpected executables. Verify and compile the same bytes.
4. Validate the input schema and unique fully qualified IDs. Reject attempts to shadow built-ins, register commands or write core facts.
5. Replay the same releases with the old and new revisions. Identify changed findings before adopting a pack update.

A missing or altered required pack is a tool error. A neighboring unselected directory has no effect. Approval belongs to the operator. A digest alone establishes content identity.

## Selecting platform behavior

- Select by the owning component's version, runtime support and relevant feature gates. [Kubelet and API server versions can differ](https://kubernetes.io/releases/version-skew-policy/).
- Use one tested implementation across versions until behavior changes. Overlapping matches are a configuration error. No supported match yields unknown.
- A historical example is [Strict supplemental groups](https://kubernetes.io/docs/tasks/configure-pod-container/security-context/#configure-fine-grained-supplementalgroups-control-for-a-pod). With the feature enabled on an unsupported runtime, Kubernetes 1.32 could fall back to Merge. In 1.33 the kubelet rejects the Pod. Check acceptance and isolation separately.

## Invocation contract

| Phase | Host obligation |
|---|---|
| Prepare | Parse every module as Rego v2 by setting `ast.RegoV2` in the Go API. This needs OPA 1.22.0 or later. The Go packages remain under `opa/v1`. Compile each approved pack once. Restrict built-ins and data as described in [security](security.md). |
| Plan | Validate required fields against the versioned fact catalog. Reject undeclared facts. Select only dependencies relevant to the case. |
| Project | Supply an allowlisted set of typed facts, including confirmed absence. An unresolved mandatory dependency yields unknown before invocation. |
| Evaluate | Require exactly one decision per applicable invocation. Enable [strict built-in errors](https://pkg.go.dev/github.com/open-policy-agent/opa/v1/rego#StrictBuiltinErrors). |
| Validate | Check verdict, reason code and evidence references. The host owns the key and retains the full mandatory dependency chain. |

When the evidence proves omission, the policy returns this decision fragment.

```json
{
  "verdict": "fail",
  "reasonCode": "UID_REQUIRED",
  "evidenceRefs": ["identity.explicitUID"]
}
```

Undefined, empty, multiple or malformed responses are tool errors. An empty denial set cannot serve as a pass.
