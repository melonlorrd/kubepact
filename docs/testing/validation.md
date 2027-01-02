# Validation and compatibility

A support claim names the exact check and tested environment. The [lab run](lab.md#recorded-run) covers `kubelet.nonroot` for one chart in one environment. No Kubernetes version or runtime combination is certified.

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

The [upgrade accuracy study](accuracy.md) fixes the public selection rule, incident reductions, controls and attribution criteria before evaluation. Unsupported failure modes stay in the operational results. The narrower supported suite remains a separate release criterion.

## Test matrix

| Area | Required controls |
|---|---|
| Model | Exercise all fact states, dependency cycles, dangling references, profile changes and empty coverage. |
| Policy | Reject duplicate IDs, overlapping behavior rules, unknown schemas, undefined results, missing pins and altered required packs. Ignore unselected packs. |
| Pack composition | Compare bundled rules, a team pack and an additional site restriction. Verify that the restriction changes only its intended decision. |
| CI | Verify required versus advisory findings, exit priority, unknowns in both modes, pre-existing failures and scoped exceptions before and after expiry. |
| Runtime | Run the four [lab cases](lab.md#expected-observations). Checks added after the MVP need their own healthy, broken, repaired and missing-evidence cases. Compare kubelet events and initial identity. |
| ConfigMap refresh | Compare a surviving replica with a replacement, with and without a Pod-template revision. Include required and optional references. |
| Platform | Use complete, incomplete, ambiguous and attestation-bearing OCI indexes. Inspect AMD64 and ARM64 fixtures. Claim execution only after native testing. |
| Versions | Keep 1.32 and 1.33 Strict as historical fixtures. Add a separately pinned 1.38 lab before extending the initial 1.37 target. |
| Trust | Deny network, supply a sentinel kubeconfig, check for writes to input paths and trace synthetic secret markers through error paths. |
| Replay | Freeze the evaluation instant, shuffle inputs and worker order, and compare normalized decision data. |

## Binary verification

The [0.0.1 release workflow](https://github.com/melonlorrd/kubepact/actions/runs/53130390061) ran native builds and tests on Linux AMD64, Linux ARM64 and macOS ARM64. An independent build from the tag with the official Go 1.27.5 toolchain reproduced all six published executables byte for byte.

- The macOS ARM64 installation used the [README commands](../../README.md#install) against the public downloads with a temporary home directory.
- An offline Linux ARM64 guest used staged downloads and the same checksum and install steps. The guest ran both binaries, the README examples and the [PostgreSQL replay](postgresql.md) before deletion.
- The Linux AMD64 release job verified the checksums and ran both version commands. The download and install steps were not repeated on a separate AMD64 machine.

These tests cover the CLI and the specified inputs. They establish no Kubernetes compatibility guarantee.

## Release criteria

These criteria apply to a public production release. The [MVP exit criteria](../mvp.md#exit-criteria) come first. The [0.0.1 advisory preview](../mvp.md#binary-preview) leaves both gates open.

- Require a healthy, broken and missing-evidence case for every supported check.
- Require zero incorrect passes and zero incorrect failures on the labeled supported suite, no unexplained unknowns on complete controls and no skipped required cases.
- Publish denominators, unknown rates, failures by stage, tested combinations and [performance results](performance.md). Record kubelet, runtime, architecture, kernel, relevant gates and lab image digests.
- Preserve the distinction between inspection fixtures, behavior observed on a real Pod and an unsupported scenario. Version support never rolls forward automatically.
- Before expanding file checks, compare generated permission cases against real Linux processes as well as the full resolver. Retain the generator and seeds.
