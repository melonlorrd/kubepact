# Implementation guide

These pages specify KubePact v1alpha1. They describe intended behavior unless a section explicitly identifies a runnable experiment. No Kubernetes version has been certified.

```mermaid
flowchart TD
    Start{"What are you working on?"}
    Start -->|Product| Design["Design and decisions"]
    Start -->|Checker| Architecture["Architecture and inputs"]
    Start -->|Validation| Lab["Disposable lab"]
    Architecture --> Model["Model and checks"]
    Model --> Rules["Rules and reports"]
    Lab --> Tests["Compatibility and performance"]
    Design --> Roadmap["Milestones"]
    Tests --> Roadmap
```

## Find the owning document

| Document | Decisions it owns |
|---|---|
| [Design](design.md) | User workflows, supported scope, predictions and limits |
| [Decisions](decisions.md) | Why the design took this shape, tradeoffs and when to revisit them |
| [Architecture](architecture.md) | Components, dependency direction, execution, caching and replay |
| [Inputs](inputs.md) | Planned commands, artifact layout, profiles and app contracts |
| [Model](model.md) | Stable identities, provenance, fact states, placement and comparison |
| [Checks](checks.md) | The four built-in checks and their failure boundaries |
| [Rules](rules.md) | Go and OPA responsibilities, pack format, imports and updates |
| [Reporting](reporting.md) | Verdicts, changes, coverage, CI gates and exceptions |
| [Security](security.md) | Credential isolation, sensitive data, untrusted inputs and lab ownership |
| [Performance](performance.md) | Resource limits, benchmark fixtures and proposed budgets |
| [First lab](lab.md) | The first end-to-end experiment, controls and independent observations |
| [Validation](validation.md) | Test matrix, support claims, incident fixtures and release criteria |
| [Roadmap](roadmap.md) | Build sequence, exit criteria and deferred capabilities |

## Working with the specification

- Start with [the runnable experiments](../README.md#run-the-experiments) or the [first milestone](roadmap.md#milestones).
- Change the page that owns the behavior. Record a changed tradeoff in [decisions](decisions.md) and update the relevant acceptance test.
- Use the [original proposal](../IDEA.md) and [feasibility review](../REVIEW.md) for history. These pages supersede their earlier implementation suggestions.
