# Design decisions

The original problem came from deploying similar services into independently managed environments. Central access, uniform configuration and permission to export snapshots cannot be assumed.

## Problem structure

```mermaid
flowchart TD
    Incident["A previously healthy service fails"] --> Q{"Which input changed?"}
    Q -->|Release| R["Hold the target fixed"]
    Q -->|Environment| E["Hold the workload fixed"]
    Q -->|Both| B["Evaluate all four combinations"]
    R --> X["Find the first differing assertion"]
    E --> X
    B --> X
    X --> V["Change one input and replay"]
    V --> L["Confirm against an independent observation"]
```

The first release tackles the release-change branch. A stable assertion key keeps the other branches possible without requiring a fleet service.

| Decision | Reason and tradeoff | Revisit when |
|---|---|---|
| Evaluate locally | A client can operate without sharing credentials or exporting data. The client supplies and maintains its own evidence. | A recurring missing fact justifies a narrowly scoped collector. |
| Compare requirements with a healthy baseline | A small change in the effective UID can matter more than hundreds of changed fields. Baselines need independent health confirmation. | Operators cannot establish a comparable baseline. Keep absolute checks useful. |
| Accept rendered objects first | Local renderers and overlays can differ. Consuming the final result keeps KubePact independent of each toolchain. | The render-to-delivery identity cannot be established through existing tooling. |
| Use Go and one embedded Rego v2 evaluator | The resolver owns paths, image semantics and typed evidence. [OPA](https://www.openpolicyagent.org/docs/integration) supplies reusable policy evaluation. Supporting several engines would multiply test cases. | Representative benchmarks or policy requirements justify evaluating [CEL-Go](https://github.com/google/cel-go). |
| Preserve raw and derived identity | A runtime may report a name to the kubelet even when passwd lookup gives a UID. Flattening these values loses the startup failure. | A new runtime needs an additional identity stage or explicit support profile. |
| Combine static, declared and observed needs | Static checks help immediately. Reviewed contracts express intent. Observations cover only exercised paths. | Enough controlled test evidence exists to promote a specific observation to a requirement. |
| Separate prediction from enforcement | A client can require stricter evidence or waive a finding without changing the underlying facts. | A gate decision cannot be reproduced from the report and trusted policy. |
| Keep community rules in independent repositories | Public and internal teams use the same explicit import mechanism. The operator owns review and pinning. | Repeated handoff failures justify better tooling for importing offline packs. |
| Start with one published incident | The Prometheus Operator platform failure has public artifacts, a healthy baseline and a clear dependence on the target. It needs only manifests and index files. | The [usefulness gate](incidents.md#usefulness-gate) fails or the artifacts become unavailable. |
| Start with a real Pod comparison | Synthetic results can validate a report format while missing kubelet or runtime behavior. A lab costs more setup and tests one specific environment. | Each new behavior needs a control on its actual component version. |

## Storage continuity

Decided on 2026-12-29: `storage.continuity` is added to the MVP although the [usefulness gate](incidents.md#evaluation) did not pass.

| For | Against |
|---|---|
| The [scan](data-scan.md#result) found 4 real problems in 50 popular charts, 2 of them without a known report. | The scan searched for this mechanism. It does not show how often users are affected. |
| Two problems were [reproduced](data-scan.md#lab-confirmation). Helm reported success without a warning in both. | In both cases the data could be recovered by a rollback. |
| No reviewed tool states the consequence. | A manifest diff shows the changed lines. |
| The check needs only manifests, which the reader already parses. | It cannot tell a cache from a database, so some failures are harmless. |

Revisit when the predictions do not match the lab, or when harmless failures outnumber real ones on further charts.

## Plain files

Decided on 2026-12-29: [plain files](../mvp.md#plain-files) come before another check.

| For | Against |
|---|---|
| Only the collection script of the lab creates release directories. A user has to write `release.json` by hand. | The change detects no additional failure. |
| `storage.continuity` needs only manifests, so a plain file is enough for it. | `oci.platform` stays unknown, and `kubelet.nonroot` often does. |
| Use on further charts shows which facts are missing in practice. | The [roadmap](roadmap.md#candidate-work) lists missing configuration keys as the next check. It moves after the trial. |

The checker still renders no chart and opens no connection. Collecting image data needs a separate tool with network access and is decided after the trial.

Revisit when the trial fails for a reason that a plain file cannot solve.

## Image data

Decided on 2026-12-30: a separate program [collects image data](../mvp.md#image-data) for plain files.

| For | Against |
|---|---|
| Image data turns 2 of 10 [known failures](known-failures.md#effect-of-image-data) into reported failures. | One of the two also needs [repeated keys](../mvp.md#repeated-keys) resolved. The sample is small. |
| In the [plain file trial](plain-trial.md#missing-image-data), 5 of 28 `kubelet.nonroot` results needed it. | The other 23 did not. |
| Without the program, a user has to assemble indexes, manifests and configs by hand. | The project gains a component with network access. |

| Alternative | Reason against it |
|---|---|
| Command of `kubepact` | The checker would contain registry code. A separate program keeps the offline rule simple to verify. |
| OCI layouts from `skopeo` or `crane` | The user has to list the images and map each reference to a layout. The checker does not read layouts. |
| Registry credentials in the first version | Reading them needs its own security rules. Private images stay unknown until the trial shows that the program is useful. |

The [availability check](image-scope.md) remains not adopted. A missing image is named by the program and is not a result of the checker.

Revisit when the trial finds wrong failures, or when most images of real releases are private.

## Existing tools

| Existing capability | Design choice |
|---|---|
| [Argo CD application diff](https://argo-cd.readthedocs.io/en/latest/user-guide/commands/argocd_app_diff/) and [kube-compare](https://github.com/openshift/kube-compare) | Use a resource diff when the question is which fields changed. KubePact must show the consequence for a workload requirement. |
| [Kyverno CLI](https://kyverno.io/docs/subprojects/kyverno-cli/) and [Conftest](https://www.conftest.dev/) | Keep existing policy suites usable independently. Test whether the resolved facts add value beyond those policies. |
| [Kubescape application profiles](https://kubescape.io/docs/operator/runtime-threat-detection/#application-profiles) | Reuse compatible observations where possible. Preserve the test coverage and configuration that produced them. |

## Design evaluation

- Compare time to identify the decisive fact against the team's existing tools on a held-out incident.
- Repeat with a healthy control and with one important fact withheld. Count false passes, false alarms and abstentions together.
- If existing tools solve the incident equally well, prefer an integration or a contributed rule. Add new core semantics only when the missing information or operation is clear.
- Replaying a changed input demonstrates a dependency in the model. Establishing the cause of a real outage requires independent observations.
