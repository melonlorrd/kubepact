# Working on KubePact

## Start here

- Use KubePact in prose and `kubepact` for the CLI.
- [docs/README.md](docs/README.md) indexes the specification. Start with the pages relevant to the change. `IDEA.md` and `REVIEW.md` are historical.
- The repo currently has experiments. The first milestone is the [four-case kind lab](docs/lab.md). Follow [the build order](docs/roadmap.md).
- Use Go for resolution and orchestration, embedded OPA/Rego for decisions. Keep external packs opt-in and pinned.

## Preserve these boundaries

```mermaid
flowchart LR
    Inputs --> Offline[Offline checker] --> Predictions
    Lab[Disposable lab] --> Observations
    Predictions --> Compare
    Observations --> Compare
```

- Never discover cluster credentials, fetch dependencies or execute workloads during a check. Run active tests only in a disposable lab owned by this run.
- Keep secret values out of facts, fixtures, logs, caches and reports. Use synthetic inputs.
- Preserve evidence, stable IDs and deterministic replay. Missing evidence yields unknown. Tool errors stay errors. Strict mode changes enforcement only.

## Verify changes

- Add healthy, broken and missing-evidence controls for each check. Freeze predictions before observing Pods.
- Format Go with `gofmt`. Run the [relevant experiments](README.md#run-the-experiments) and report what remains untested.
- Update the owning doc with behavior changes. Use short sections, bullets, tables and Mermaid diagrams. Distinguish planned features from working commands.
