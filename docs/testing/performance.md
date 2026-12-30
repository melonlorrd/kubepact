# Performance and resource limits

These are proposed engineering budgets for the offline pilot. Measurements are pending. Lab startup and image transfer are separate costs.

## Measurement plan

```mermaid
flowchart LR
    Fixture["Pinned fixture"] --> Cold["Fresh CLI runs"]
    Fixture --> Warm["Warm in-process runs"]
    Cold --> Profile["Measure each stage"]
    Warm --> Profile
    Profile --> Compare["Compare latency, memory and coverage"]
```

- Use a Linux reference host with four available cores, 8 GiB RAM and a local SSD.
- Record host details, tool and rule versions, worker count and fixture digests.
- Run at least 30 repetitions per workload. Separate fresh processes from repeated evaluations.
- Report p50, p95, peak resident memory and allocations. Record completed, unknown and missing assertions alongside timings.
- Break down parsing, OCI extraction, planning, policy preparation, evaluation and serialization. Use [OPA benchmarks](https://www.openpolicyagent.org/docs/policy-performance/) to isolate rule cost.

## Pilot budgets

| Workload | Initial target |
|---|---|
| 10 Deployments, 20 containers, one pool, five local image configs | Fresh CLI p95 ≤ 2 s and peak RSS ≤ 256 MiB |
| 100 Deployments, 200 containers, two pools, two releases, 20 local image configs | Fresh CLI p95 ≤ 10 s and peak RSS ≤ 512 MiB |
| 100 containers needing the same path in a shared 256 MiB expanded layer | One metadata scan per unique layer for all planned paths. Peak RSS ≤ 512 MiB. Record latency separately. |

## Input limits

| Resource | Proposed ceiling |
|---|---|
| Rendered input | 32 MiB per release |
| Release manifest, profile, index or blob file | 32 MiB per file |
| YAML and JSON nesting | 256 levels |
| Containers | 10,000 per rendered release |
| Image data | 512 references and 256 MiB per evidence directory or collection. The collector allows 32 MiB per image. |
| Comparisons | 250,000 claim and mount comparisons, 1,000,000 Service and workload combinations and 20,000 upgrade results |
| Objects | 10,000 per run, counted across candidate and baseline |
| Expanded layer data | 1 GiB per image |
| Layer entries | 250,000 per image |
| Evaluation time | 60 seconds per check run |

The CLI deadline covers reading, resolution, policy execution and formatting. The layer limits are planned. The checker currently reads no layers. Enforce streaming limits before allocation where possible. For hard memory limits, bound the process externally.

## Exceeded limits

- Exceeding an input or execution ceiling is a tool error. Preserve the incomplete status and any safe partial results.
- Missing a pilot performance target calls for profiling. Check for duplicate layer reads, repeated policy preparation and large projections.
- Recheck coverage and replay equality after optimization. Skipping work invalidates the benchmark.
