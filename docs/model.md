# Effective model

A scenario binds one release to one target revision, placement and evaluation context. Multiple placements produce distinct results. Every prediction should be traceable to a requirement and the facts that support it.

## Identity and records

| Record | Fields |
|---|---|
| Run | `apiVersion`, `evaluatorID`, `releaseID`, `profileID`, `profileRevision`, `asOf`, `policyID`, assumptions |
| Subject | Namespace, workload kind, workload name, container class and container name |
| Placement | Pool ID, platform, necessity and evidence references |
| Fact | ID, type, state, optional value, origin, optional observation and expiry times, parent IDs |
| Requirement | ID, subject, phase, operation, argument, optional condition and authority |
| Assertion key | Subject, pool ID, assertion ID and requirement ID |
| Result | Key, disposition, optional verdict, reason code, evidence references and blocking prerequisites |
| Report | Run, results, coverage, changes, gate and errors |

- Use a logical subject such as `prod/Deployment/gateway/app/api`. A replacement Pod should still match its predecessor.
- Use `app` or `init` as container class. Record restartable init behavior separately.
- Reserve `_` for an assertion independent of a pool or requirement. Namespace external assertion IDs by pack.
- Store results under run identity plus assertion key. Keep image digests, release revisions and evaluator versions outside the logical key.
- Require explicit mappings for renames. An unmatched subject must never appear as a fixed regression by accident.

## Evidence dependencies

```mermaid
flowchart TD
    I["OCI User"] --> R["CRI identity"]
    R --> K["Kubelet non-root check"]
    U["Explicit UID override"] --> K
    U --> E["Initial process credentials"]
    I --> E
    G["Group and runtime facts"] --> E
    E --> D["Unix read decision"]
    F["Visible file and parent directories"] --> D
    A["Approved startup read"] --> D
```

Record source artifact, object and field, image descriptor or resolver revision for each fact. Derived facts reference their parents. Preserve raw image user, CRI identity, overrides, resolved credentials and later measurements separately. An expected file owner in a contract cannot supply observed ownership.

| Fact state | Meaning | Effect |
|---|---|---|
| `known` | Value available, including false or zero | Use the typed value |
| `absent` | Complete scope proves omission | Apply a documented default if one exists |
| `missing` | Input was never supplied | Identify the needed source |
| `inaccessible` | Collection was denied | Preserve the access limitation |
| `stale` | Observation outside its validity window | Request fresh evidence |
| `conflicting` | Equally applicable credible sources disagree | Retain both origins |
| `unsupported` | Resolver cannot model the behavior | State the unsupported combination |

Only mandatory dependencies affect a decision. Unresolved mandatory inputs yield unknown. A dangling parent reference or cycle indicates a broken evaluation and yields a tool error.

## Stages and time

- Distinguish rendered, admitted, scheduled and observed facts. A rendered template supports a conditional Pod model.
- When an unknown injector can change the mount or identity, the target claim is unknown. Independent metadata checks can continue.
- A container override takes precedence over the Pod default. A valid override explains the difference.
- Freeze one UTC instant. Observations expire at `asOf >= validUntil`. Treat future observations as unusable. Evidence bound to an immutable digest remains valid for that artifact.

## Placement and aggregation

| Placement | Treatment |
|---|---|
| Required | Evaluate every required platform. A failure dominates. |
| Possible | Show conditional outcomes. A failing or unresolved possible placement prevents an unconditional pass. |
| Excluded | Cite the hard constraint proving exclusion. Leave it out of the applicable set. |

The first release considers declared platform requirements and hard OS or architecture selectors. Flag contradictory inputs. Keep uncertain candidates when unsupported scheduler rules could affect eligibility.

A target can pass only if the relevant set is complete, nonempty and all applicable cases pass. Otherwise, absent a decisive failure, aggregate to unknown. Keep individual pool outcomes visible.

## Three ways to vary the inputs

| Change | Stable identity | What varies |
|---|---|---|
| Rebuild an image | Same workload, pool and `startup.config` | The effective UID changes while the file stays owned by UID 1000. |
| Upgrade a kubelet | Same workload and logical pool | A different platform behavior rule applies to the same request. |
| Add ARM64 capacity | Same release and image index | Separate pool keys preserve both the AMD64 pass and the ARM64 failure. |

[Design examples](../experiments/model_test.go) · [Check semantics](checks.md) · [Report matching](reporting.md)
