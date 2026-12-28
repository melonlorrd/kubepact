# Product design

A release can be healthy for one client and fail for another. KubePact checks what changed for the client about to deploy. The unit of work is a release evaluated against one target, with an optional healthy baseline.

## Where it runs

| User | Inputs they control | Useful outcome |
|---|---|---|
| Homelab operator | Local manifests, images and a small profile | Check an upgrade before replacing a working service |
| Application team | Candidate artifacts and synthetic or approved target profiles | Catch incompatibilities before handoff |
| Client deployment team | Final overlay, mirrored images, local requirements and policy | Check what will actually be delivered while keeping evidence on site |

All three use one unprivileged CLI. Each site can keep its own source control, registry and deployment workflow. The initial check needs no account, central service, agent or authored contract.

## Release workflow

```mermaid
flowchart TD
    A["Last healthy release"] --> C["Evaluate on current profile"]
    B["Candidate after local rendering"] --> D["Evaluate on current profile"]
    T["Same target and rule revisions"] --> C
    T --> D
    C --> E["Match assertions and compare"]
    D --> E
    E --> F["Explain changes and evidence gaps"]
    F --> G{"Local CI allows release?"}
    G -->|No| K["Retain previous baseline"]
    G -->|Yes| H["Site runs its deployment process"]
    H --> I{"Health confirmed by operator?"}
    I -->|Yes| J["Record a new baseline"]
    I -->|No| K
```

- The baseline belongs to the workload and environment. Record its immutable release identity and the health criterion used to accept it.
- Without a baseline, report current incompatibilities. Leave regression status unavailable.
- Keep the report local. During an offline handoff the recipient can add the real overlay, mirror evidence and profile before checking.
- A successful check never advances the baseline or applies a deployment.

## What the first release checks

| Question | Example trigger |
|---|---|
| Can the target select a compatible image? | An upgrade drops ARM64 from the image index. |
| Will the kubelet accept the configured identity? | The image replaces a numeric UID with a user name. |
| Could existing replicas keep the old configuration? | A ConfigMap changes without a replacement plan for environment consumers. |
| Can the initial process read a required image file under Unix permissions? | A new UID loses owner access. |

The [checks reference](checks.md) specifies evidence and limits. The initial scope is rendered Linux Pods and Deployments including regular, init and restartable init containers. The planned CLI produces terminal and JSON reports. See the [roadmap](roadmap.md) for implementation status.

## What makes a prediction useful

| Source of variation | Response |
|---|---|
| Different renders or mutable image tags | Identify the exact artifacts checked. Surface any difference at delivery. |
| Client-specific defaults, policies or injection | Record the assumptions and the stage of evidence. Leave dependent claims unknown if mutation is unresolved. |
| Several eligible node pools | Report outcomes per pool and whether the failing placement is required or merely possible. |
| Old and new replicas coexist | Check the transition as well as the candidate's static configuration. |
| A fact changes after the check | Re-evaluate time-sensitive evidence before promotion. |

A pass covers the named assertion and assumptions. Future scheduler decisions, controller timing, credential validity, storage contents, load, transaction safety and service availability remain outside that promise. Rollout safeguards and recovery belong to the site's deployment process.

## Discovery without mandatory onboarding

1. Infer prerequisites from supported Kubernetes and image semantics.
2. Let a team declare a single application requirement, such as a startup read, in a [contract](inputs.md#application-contract).
3. In a later version, use sandbox observations to propose more requirements. A developer reviews each proposal.

For example, an application might write to `/tmp` opportunistically and tolerate denial. A successful write suggests a useful test. A reviewed requirement establishes that failure to write matters.

See [design decisions](decisions.md) for alternatives and [reporting](reporting.md) for handling incomplete evidence.
