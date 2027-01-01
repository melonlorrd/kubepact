# Reports and CI

The evaluator answers a question about a workload. The gate decides whether CI may proceed. Changing the gate must leave the facts and per-check verdicts intact.

## Findings

The [MVP](../mvp.md#terminal) defines the terminal format. A finding identifies the workload and container, phase, assertion and requirement, applicable placement, decisive facts, origins and a way to verify a correction. Distinguish a modeled explanation from a confirmed incident cause.

## Review summary

`--format markdown` uses the same validated report as the terminal. It shows failures first and warnings second. Within each section, results sharing an assertion and reason are grouped in first occurrence order. Each group includes the same impact and action as the terminal, the first three examples in result order and a count of remaining results. Storage continuity examples show the baseline claim when known. Immutable StatefulSet updates identify the first changed field. Mixed-version Service warnings show both rollout orders. An incompatible format includes the baseline writer format for `data.upgrade` or the candidate writer format for `data.rollback`. The review lists up to three rollback image collection failures with the stage and reason. These diagnostics leave verdicts unchanged.

The heading distinguishes failures, incomplete coverage and a run with no failed checks. Empty evaluations, a baseline with no applicable workloads, unassessed images, blocked checks and unknowns keep coverage incomplete even with exit 0. Strict mode changes the gate only.

Dynamic fields appear as inline code. The summary limits each to 128 input bytes, marks truncation with an ellipsis and escapes bytes outside ASCII letters, digits, dot, underscore, slash and hyphen as `\xNN`. This prevents input from introducing markup, new lines or runner commands. The summary still identifies workloads, paths, resources and the profile. Restrict its audience accordingly. Use JSON for exact identifiers, individual results and evidence.

## Coverage

| Disposition | Meaning |
|---|---|
| `evaluated` | One verdict, either `pass`, `fail` or `unknown` |
| `blocked` | A proven failed prerequisite prevents this step. Name that prerequisite. |
| `unassessed` | An image or operation was found but no check covers it. |
| `inapplicable` | A known exclusion removes the check from this scenario. Cite the reason. |

- Unknown applicability stays unknown. A lack of evidence cannot justify exclusion.
- Count passes, failures, unknowns, blocked and excluded work. Break out unsupported areas without double-counting them.
- Show unassessed needs, assumptions and scope. An empty applicable set is incomplete.
- In JSON mode, emit one [report](model.md#identity-and-records) on stdout. Send sanitized diagnostics to stderr. An evaluator error makes partial output incomplete.

### Image collection diagnostics

For a partial [image directory](inputs.md#image-directory), `coverage.collectionFailures` groups affected subjects by source and exact reference. Each group includes the `attempt` record and at least one nonempty list. Lists are sorted by subject. Groups are sorted by source and reference.

| Source | Subjects |
|---|---|
| `images` | `candidate` and any `baseline` using the shared directory. With independent historical evidence, `rollback` identifies baseline consumers whose original reference was checked against the current directory. |
| `baseline-images` | `baseline` subjects using the independent historical snapshot |

The terminal shows the failed stage, reason, a suggested check and one example for each list with the remaining count. An anonymous 404 at the token service or a missing config blob cannot establish tag availability. Missing evidence stays unknown under the existing checks. Diagnostics add no verdicts or counts and do not change exit codes. The field and terminal section are omitted when no recorded attempt applies.

## Comparing releases

Evaluate both inputs with the same evaluator, rule revisions, target and evaluation instant. Match logical assertion keys. If stored reports are incompatible, replay the inputs under one revision.

| Previous → candidate | Interpretation |
|---|---|
| Pass → fail | Demonstrated regression |
| Fail → fail | Pre-existing failure. Show changes in decisive evidence. |
| New or unknown → fail | Confirmed current failure with uncertain history |
| Pass or fail → unknown or blocked | Lost coverage. Keep the earlier failure visible if unresolved. |
| Fail → pass | Resolved under comparable assumptions |
| Added, removed or renamed subject or requirement | Inventory change. Require mapping or approval before claiming resolution. |

A check that evaluates both releases together, such as `storage.continuity`, reports the transition as one result. It has no separate baseline outcome. Upgrade findings use the subject of the relevant workload container, pool `_` and the resource or path as the requirement. Their facts use `transition/<subject>#<assertion>[<requirement>].<field>`. The terminal groups repeated `CONFIG_UNRESOLVED` results by namespace and ConfigMap name. One block lists the total result count, distinct container subjects, distinct references and up to three example subjects in key order. A whole-map reference counts separately from a named key. Individual stale settings, single unresolved references and failures retain their own blocks. JSON keeps each result, its evidence and compatible matrices. Grouping leaves coverage and the gate unchanged. A baseline with no applicable workloads prevents strict exit 0. A baseline containing no objects exits 3 before evaluation.

## Conflicting evidence

| Situation | Response |
|---|---|
| A trace records an optional write | Advisory until the operation is established as necessary. |
| The app needs temporary storage and the site requires a read-only root | Check for a separate writable mount. Unresolved mount facts leave access unknown. |
| Equally credible sources disagree about the same fact | Preserve both origins and mark dependent conclusions unknown. |
| A current observation contradicts a prediction | Preserve both stages, flag the discrepancy and withhold a passing gate decision for that claim. Create a minimized fixture. |
| Site policy forbids an app requirement | Show both owners and the incompatibility. Never relax a policy automatically. |

## Exit codes

```mermaid
flowchart TD
    E{"Tool or integrity error?"} -->|Yes| X["3 · incomplete run"]
    E -->|No| F{"Unwaived required failure?"}
    F -->|Yes| Y["1 · blocked"]
    F -->|No| S{"Strict mode and unresolved required checks?"}
    S -->|Yes| Z["2 · blocked"]
    S -->|No| W["0 · continue with any warnings"]
```

| Priority | Exit | Condition |
|---|---|---|
| 1 | 3 | Tool, input integrity, policy execution or configuration error |
| 2 | 1 | At least one unwaived required failure |
| 3 | 2 | Strict mode with unresolved required checks |
| 4 | 0 | No blocking condition. Warnings and incomplete coverage remain visible. |

- Default behavior warns on unknowns. With one required unknown and no failures, CI continues with exit 0. Strict mode returns 2 for the same report.
- Trusted configuration selects required scope. Applicable built-in checks and approved mandatory requirements are required by default. An empty or incomplete required inventory counts as unresolved.
- Follow blocked checks back to the failing prerequisite. If the required gap remains unresolved, count it for strict mode.
- A confirmed required failure blocks even without a baseline. A client may explicitly tolerate a scoped pre-existing issue.
- An approved exception records policy, subject, owner, justification and expiry. Keep the original finding. Integrity errors cannot be waived.
- CLI options may tighten trusted policy. Candidate inputs cannot relax it.
