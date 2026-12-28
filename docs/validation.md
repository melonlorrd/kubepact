# Validation and compatibility

A support claim names the exact check and tested environment. The current repository contains [synthetic experiments](../README.md#run-the-experiments). No Kubernetes version or runtime combination is certified.

## From incident to regression test

```mermaid
flowchart TD
    A["Minimize a reported incident"] --> B["Write expected outcomes before evaluation"]
    B --> C["Healthy control"]
    B --> D["Broken control"]
    B --> E["Withhold a required fact"]
    C --> F["Compare against independent evidence"]
    D --> F
    E --> F
    F -->|Mismatch| G["Record stage and isolate the cause"]
    G --> B
    F -->|All controls agree| H["Publish tested scope and counts"]
```

Record the sanitized case ID, input revisions, expected stage, predicted and observed results, mismatch classification and evidence references. Include the exact evaluator and rule revisions.

## Test matrix

| Area | Required controls |
|---|---|
| Model | Exercise all fact states, dependency cycles, dangling references, profile changes and empty coverage. |
| Policy | Reject duplicate IDs, overlapping behavior rules, unknown schemas, undefined results, missing pins and altered required packs. Ignore unselected packs. |
| Pack composition | Compare bundled rules, a team pack and an additional site restriction. Verify that the restriction changes only its intended decision. |
| CI | Verify required versus advisory findings, exit priority, unknowns in both modes, pre-existing failures and scoped exceptions before and after expiry. |
| Runtime | Run [lab cases A–D](lab.md#expected-outcomes). Add a named image user, numeric control and missing runtime evidence. Compare kubelet events and initial identity. |
| ConfigMap refresh | Compare a surviving replica with a replacement, with and without a Pod-template revision. Include required and optional references. |
| Platform | Use complete, incomplete, ambiguous and attestation-bearing OCI indexes. Inspect AMD64 and ARM64 fixtures. Claim execution only after native testing. |
| Versions | Keep 1.32 and 1.33 Strict as historical fixtures. Add a separately pinned 1.38 lab before extending the initial 1.37 target. |
| Trust | Deny network, supply a sentinel kubeconfig, check for writes to input paths and trace synthetic secret markers through error paths. |
| Replay | Freeze the evaluation instant, shuffle inputs and worker order, and compare normalized decision data. |
| Value | Keep held-out incidents. Compare time to identify the decisive input with the team's existing checks. |

## Release criteria

- Require a healthy, broken and missing-evidence case for every supported check.
- Require zero incorrect passes and zero incorrect failures on the labeled supported suite, no unexplained unknowns on complete controls and no skipped required cases.
- Publish denominators, unknown rates, failures by stage, tested combinations and [performance results](performance.md). Record kubelet, runtime, architecture, kernel, relevant gates and lab image digests.
- Preserve the distinction between inspection fixtures, behavior observed on a real Pod and an unsupported scenario. Version support never rolls forward automatically.
- The [original access trial](../IDEA.md#14-proving-it-is-reliable) reports 6,000 kernel comparisons on a subset of permissions. Before expanding file checks, retain the generator and seeds and compare against real Linux processes as well as the full resolver.

## Incident backlog

These historical reports are candidates for independent reproduction. Start with the Cloud SQL Proxy named-user case and the Prometheus Operator platform case. Keep later capabilities outside the initial release criteria.

| Report | What a useful test would distinguish |
|---|---|
| [Prometheus Operator #8953](https://github.com/prometheus-operator/prometheus-operator/issues/8953) | An index lost ARM64 coverage. Multiple AMD64 entries must not count as multiple platforms. |
| [Cloud SQL Proxy #386](https://github.com/GoogleCloudPlatform/cloud-sql-proxy/issues/386) | Named image user fails the kubelet check. A different numeric UID can still fail on the working directory. |
| [Jaeger #105](https://github.com/jaegertracing/helm-charts/issues/105) | Image defaults to root under a non-root requirement. Test with a valid override. |
| [OpenTelemetry Operator #2053](https://github.com/open-telemetry/opentelemetry-operator/issues/2053) | Injection adds an incompatible container. Compare rendered and admitted Pod evidence. |
| [Headlamp #4830](https://github.com/kubernetes-sigs/headlamp/issues/4830) | Required startup directory creation on a read-only filesystem. |
| [Grafana in kube-prometheus #1623](https://github.com/prometheus-operator/kube-prometheus/issues/1623) | A conditional plugin installation needs temporary storage. Turn the feature off as a control. |
| [Bitnami PostgreSQL HA #22990](https://github.com/bitnami/charts/issues/22990) | Separate mount writability from UID-based denial on the same path. |
| [Traefik #164](https://github.com/traefik/traefik-helm-chart/issues/164) | An app rejects permissions that are too broad even when the kernel allows access. |
| [Kubernetes #98656](https://github.com/kubernetes/kubernetes/issues/98656) | Quota blocks Pod creation during rollout. A retry delay differs from permanent incompatibility. |
| [Elastic Cloud on Kubernetes #2853](https://github.com/elastic/cloud-on-k8s/issues/2853) | A workload requires a higher node setting. Check the configured mode and per-node evidence. |

[First lab](lab.md) · [Decision rationale](decisions.md) · [Roadmap](roadmap.md)
