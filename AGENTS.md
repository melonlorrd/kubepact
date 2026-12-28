# KubePact agent reference

KubePact is an offline checker for Kubernetes releases. Prose uses `KubePact`. The CLI is `kubepact`. The repository contains the design, the MVP fixtures, the model types and the schemas.

## Scope

[docs/mvp.md](docs/mvp.md) defines the current work: scope, contracts, tasks and acceptance criteria. Work outside that page is out of scope. It takes precedence over `docs/spec/` for MVP work. Report any conflict.

| Change | Reference |
|---|---|
| Release, profile or index parsing | [inputs](docs/spec/inputs.md), [security](docs/spec/security.md) |
| Fact, subject or assertion types | [model](docs/spec/model.md) |
| Check behavior | [checks](docs/spec/checks.md) |
| Rego evaluation | [invocation contract](docs/spec/rules.md#invocation-contract) |
| Report, gate or exit code | [reporting](docs/spec/reporting.md) |
| Component boundaries or execution order | [architecture](docs/spec/architecture.md) |
| kind harness | [lab](docs/testing/lab.md), [lab isolation](docs/spec/security.md#disposable-lab) |

`docs/background/` covers product rationale and is not required for implementation.

## Rules

- Go performs resolution and orchestration. Embedded OPA with Rego v2 makes decisions.
- A check never discovers cluster credentials, fetches dependencies or executes workloads.
- Active tests run only in a disposable lab owned by the run.
- Secret values never enter facts, fixtures, logs, caches or reports. Inputs are synthetic or public.
- Missing evidence yields `unknown`. Tool errors remain errors. Strict mode changes enforcement only.
- IDs are stable, evidence is traceable and output is deterministic.
- Predictions are recorded before any lab upgrade. Observations never feed back into them.

## Code style

- Code is self-explanatory through names and types. Comments are the exception.
- A comment states a reason or constraint the code cannot show, in one line where possible.
- Comments do not restate names, signatures, control flow or test case names. Exported identifiers need no doc comment when the name is sufficient.
- Comments do not mention tasks, reviews or change history.

## Verification

```sh
gofmt -l .
go vet ./...
go test ./...
```

- `gofmt -l .` prints nothing.
- Each check has healthy, broken and missing-evidence tests.
- Reports of completed work state what remains untested. Only the lab demonstrates runtime behavior.

## Documentation

- Update the page that owns the changed behavior. Mark planned features as planned.
- Use a neutral reference tone with short sections, bullets and tables. Avoid rhetorical questions and conversational phrasing.
- Do not end pages with a row of related links.
