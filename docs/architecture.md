# Architecture

The offline checker evaluates immutable inputs. A separate lab harness tests its predictions. The proposed components below describe responsibilities, independent of the eventual Go package layout.

```mermaid
flowchart TD
    Release["Rendered release and local OCI layout"] --> Parse
    Profile["Target profile and approved contract"] --> Parse
    Config["Trusted config and pinned packs"] --> Plan
    subgraph Offline["Offline checker"]
        Parse["Validate and project safe fields"] --> Plan["Plan subjects and placements"]
        Plan --> Resolve["Resolve fact dependencies"]
        Resolve --> Rules["Evaluate prepared Rego queries"]
        Rules --> Match["Compare assertions"]
        Match --> Policy["Apply local CI policy"]
        Policy --> Report["Terminal or JSON report"]
    end
    Report --> Frozen["Frozen predictions"]
    Frozen --> Verify["Compare independently"]
    Lab["Disposable kind lab"] --> Observed["Observed Pod results"]
    Observed --> Verify
```

The lab receives its own copy of the synthetic artifacts. It can read frozen predictions to score outcomes. Observed results never flow back into a prediction for the same trial.

## Execution order

| Stage | Responsibility | Failure handling |
|---|---|---|
| 1. Freeze context | Verify schemas, operator approval, pack pins and one UTC evaluation time. Record CLI, resolver, OPA and pack revisions separately from enforcement policy. | Reject invalid configuration before evaluation. |
| 2. Normalize | Stream rendered objects, retain safe fields and source locations, index references and verify image descriptors. | An invalid artifact is a tool error. An explicitly omitted source leaves unresolved facts. |
| 3. Plan | Enumerate expected workloads, placements, operations and applicable checks before any verdicts. Pick the inputs required for each case. | Unknown applicability stays visible. Detect cycles and invalid references. |
| 4. Resolve | Evaluate dependencies in topological order. Compute each derived fact from named parents. Preserve raw and effective values. | Independent work continues if one fact is unavailable. |
| 5. Evaluate | Give each prepared query the minimum approved projection. Validate every decision and ensure all planned assertions have a disposition. | A proven failed prerequisite blocks dependent work. Unresolved prerequisites propagate unknown. |
| 6. Compare | Match stable keys for the baseline and candidate. Evaluate transition checks directly over the pair. | Without a baseline, limit output to absolute checks. Refuse incomparable report revisions. |
| 7. Report | Derive coverage and local gate status. Serialize results and sanitized evidence in stable order. | Errors mark any partial report incomplete. |

## Boundaries between components

| Component | Owns | Hands off |
|---|---|---|
| Input reader | Format, limits, redaction, references | Typed facts and structural change flags |
| Go resolver | Overrides, placement, image layers, path traversal, permission mechanics | Immutable scenario and provenance |
| Policy evaluator | Selected versioned rules, projected inputs, validated response | One decision per applicable invocation |
| Comparison | Subject mapping, key matching, transition analysis | Current and previous outcomes with differing facts |
| Gate and reporters | Required scope, approved exceptions, deterministic output | Report and exit code |
| Lab harness | Disposable resources, independent observations, cleanup | Comparison evidence outside the checker |

## Parallelism and cache keys

- Start at the smaller of four workers and the available CPUs. Keep a bounded queue and coalesce concurrent reads of the same descriptor.
- Collect requested paths before scanning a layer. Share immutable evidence within a single trust domain.
- Keep run-local memory caches bounded. Discard caches on exit. No persistent verdict cache.
- Cancel work that exceeds the configured budget. Missing work remains visible in an incomplete report.

| Cache | Required identity |
|---|---|
| Image facts | Verified digest, platform, requested evidence, extractor revision and schema |
| Derived facts | Resolver revision, all parent identities, relevant target revision and freshness state |
| Prepared queries | OPA version, capability allowlist, entrypoint and pack digest |

## Reproducing a decision

1. Retain the approved inputs, immutable release artifacts, target revision, evaluator identity, pack pins and evaluation instant locally.
2. Replay both releases in the same evaluation context. If the evaluator changes, preserve historical reports and re-evaluate both input sets.
3. Sort results by subject, pool, assertion and requirement. Sort evidence IDs. Keep timings outside deterministic decision data.
4. Recheck freshness and delivery identity before promotion. A sanitized report alone lacks the original inputs needed for a new rule.

[Inputs](inputs.md) · [Model](model.md) · [Rule execution](rules.md) · [Security](security.md) · [Performance](performance.md)
