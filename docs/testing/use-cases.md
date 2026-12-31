# Operational use cases

This study evaluates decisions an operator can make from two rendered releases. The [ten-report gate](../background/incidents.md#usefulness-gate) measures a separate question about coverage beyond other tools. Its sample and score remain fixed.

## Major upgrades

Selection fixed on 2026-12-31 before rendering.

1. Use the public Helm indexes for Argo, Elastic, Grafana, HashiCorp, ingress-nginx, Jenkins and Prometheus Community. Include non-library charts with numeric `major.minor.patch` versions, HTTPS archives and SHA-256 digests.
2. For each chart, pair the last stable version of a major with the first stable version of the next consecutive major. Use version order. Exclude pairs already in `lab/trial.lock` or `lab/trial-33.lock`.
3. Take each chart's newest boundary first, then each chart's second newest boundary and so on. Break ties by repository then chart name in the order of their ASCII identifiers. Pin the first 100 pairs. Keep failed downloads, renders and checks. Do not substitute pairs.
4. Render defaults with release `app`, namespace `apps`, Kubernetes `1.37.0` and `--is-upgrade` on the candidate. Run `--upgrade` with the ARM64 example profile and no registry evidence.
5. Count pairs separately from individual findings. Distinguish failures, warnings, missing evidence and tool errors. Inspect the named objects for concrete failures. A render alone cannot establish a production incident.

Major boundaries favor breaking changes. Multiple versions of one chart can share a cause. The sample does not estimate the failure rate of ordinary upgrades.

## Operator reports

Select reports by symptom and availability of public inputs. Compare the affected transition with a control using the same baseline where possible. Record any reconstructed values or approximations. Count only the relevant assertion on the affected object. An unrelated failure or a missing image index gives no evidence for the reported symptom.
