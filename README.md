# KubePact

Which requirements did the last healthy Kubernetes release meet that the next one could break?

KubePact is a planned offline checker for rendered workloads, container images and target environments. It aims to explain a failure before rollout, including the evidence behind the prediction and what remains unknown.

The repository contains the v1alpha1 design and three runnable experiments. The CLI and disposable-cluster harness are still to be built.

## A change worth catching

An image rebuild changes the process UID from 1000 to 1001. The manifest stays the same. The app must read a file owned by UID 1000 with mode `0400`.

```mermaid
flowchart LR
    F["Same required file · owner 1000 · mode 0400"]
    F --> A["Healthy image · UID 1000"]
    F --> B["Candidate · UID 1001"]
    F --> C["Image user unavailable"]
    A --> P["Pass · owner can read"]
    B --> D["Fail · other users cannot read"]
    C --> U["Unknown · supply image evidence"]
```

This example assumes ordinary Linux permissions, searchable parent directories and no access bypass. The [first lab](docs/lab.md) will compare all three predictions and a controlled repair with actual Pods in a throwaway kind cluster.

## Run the experiments

Run any row independently from the repository root. Each uses local synthetic inputs. No kubeconfig or cluster is needed.

| Tool | Command | What it exercises |
|---|---|---|
| Go | `go test -v experiments/model_test.go` | Evidence dependencies, replay, scenario identity and CI exit codes |
| Helm and a POSIX shell | `sh experiments/helm-replay.sh` | Six comparisons of rendered charts, including a ConfigMap change |
| jq | `jq -ner -f experiments/report-diff.jq` | Seven checks of synthetic reports across releases and targets |

Go and jq start from supplied rule outcomes. Helm compares rendered files. Passing these experiments establishes no runtime compatibility claim.

## Read the design

| Goal | Start here |
|---|---|
| Understand the problem and scope | [Product design](docs/design.md) · [Decision rationale](docs/decisions.md) |
| Build the first check | [Architecture](docs/architecture.md) · [First lab](docs/lab.md) |
| Interpret a finding | [Checks](docs/checks.md) · [Reports and CI](docs/reporting.md) |
| Work with a private environment | [Inputs](docs/inputs.md) · [Rule packs](docs/rules.md) · [Security](docs/security.md) |
| Find a specific contract or milestone | [Documentation index](docs/README.md) · [Roadmap](docs/roadmap.md) |
