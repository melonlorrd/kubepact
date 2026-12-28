# Build order

The first milestone measures one prediction against an actual Pod. Expand the number of checks only after the controls can distinguish a correct prediction, a mismatch and an invalid experiment.

```mermaid
flowchart TD
    Now["Current · synthetic experiments"] --> M0["M0 · independent Pod verification"]
    M0 --> M1["M1 · release comparison"]
    M1 --> M2["M2 · offline MVP"]
    M2 --> Later{"Which misses justify more work?"}
    Later --> Profiles["Infrastructure impact"]
    Later --> Observe["Better target evidence"]
    Later --> Learn["Learning and hardening"]
```

## Milestones

| Stage | Deliverables | Exit criterion |
|---|---|---|
| Current | Go model, Helm render and jq comparison [experiments](../README.md#run-the-experiments) | Examples expose the modeling questions. No runtime support is claimed. |
| M0 | Go input reader, one local image path, reviewed read requirement, one prepared Rego decision, JSON output, default and strict gate behavior and an isolated kind harness | All [four controls](lab.md#expected-outcomes) match independently observed behavior and expected exit codes. Evidence and teardown verified. |
| M1 | Stable matching, baseline changes, explicit profiles, named-user, platform and ConfigMap checks, terminal explanations and complete CI handling | All required checks have working, broken and incomplete controls. Fixed inputs reproduce the same decision. |
| M2 | Pinned local pack imports, integrity checks, resource limits, isolation tests, compatibility manifest and benchmark results | All [MVP gates](validation.md#release-criteria) pass on published scope. The same artifacts work locally, in an offline handoff and in client CI. |

The offline and credential boundaries apply from M0. M2 verifies the complete distribution and acceptance process.

## Infrastructure impact

Keep this capability possible through the model. Commit to implementation only when the same checker is demonstrably useful on one target.

| Question | Hold fixed | Vary |
|---|---|---|
| Did the application release regress? | Target and evaluator | Healthy and proposed releases |
| Could an upgrade break existing workloads? | Workload inventory and evaluator | Current, transitional and proposed profiles |
| Why do two known profiles differ? | Release and evaluator | One approved profile per environment |
| Is the failure specific to one combination? | Evaluator | Both releases on both profiles |

For a new ARM64 pool, report required incompatibilities, conditional risks during rescheduling, existing failures and lost coverage separately. Keep the original AMD64 results visible. List missing workloads before making an inventory-wide statement.

Cross-client analysis needs explicit subject mapping and permission to use both evidence sets. Users can run checks independently without central access.

## Deferred capabilities

| Capability | Evidence needed to justify it |
|---|---|
| Live snapshots, registry collection and renderer adapters | Repeated missing target facts or artifact identity gaps that local inputs cannot address |
| Admission and scheduling analysis | Reproducible misses caused by injected containers, capacity, quota or placement. Keep the distinction between a modeled state and an eventual rollout. |
| Volume ownership, writes and node facts | Dedicated controls for the runtime, volume driver, paths and requested operations |
| Learning and hardening | Representative sandbox tests with controlled changes, coverage limits and reviewed contract suggestions |
| External scanners and optional AI | Demonstrated value beyond existing tools. Preserve the [security boundaries](security.md#future-integrations) and independent re-evaluation. |

[Architecture](architecture.md) · [First demo](lab.md) · [Incident backlog](validation.md#incident-backlog)
