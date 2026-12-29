# Usefulness gate screening

Screening record for the [usefulness gate](incidents.md#usefulness-gate) and the later [demand test](#demand-test). The searches ran on 2026-12-29 and returned 351 distinct issues. Issues are numbered in search order. The tenth qualifying report for the gate is number 60.

## Results per query

| Symptom | Matches | Retrieved |
|---|---|---|
| `CrashLoopBackOff` | 270 | 100 |
| `ImagePullBackOff` | 135 | 100 |
| `CreateContainerConfigError` | 67 | 67 |
| `CreateContainerError` | 3 | 3 |
| `FailedScheduling` | 37 | 37 |
| `OOMKilled` | 71 | 71 |
| `FailedCreate` | 21 | 21 |

The newest 100 results per query were retrieved. This covers the full range of the 60 issues read.

## Skipped issues

| Number | Issue | Reason |
|---|---|---|
| 1 | [0xc0-labs/gitops #774](https://github.com/0xc0-labs/gitops/issues/774) | Task or plan, no failure reported |
| 2 | [myota-platform/myota-new #43](https://github.com/myota-platform/myota-new/issues/43) | Reports a blocked Helm release. The cause of the workload failure is not stated |
| 3 | [abhishekpcnair/keelson #169](https://github.com/abhishekpcnair/keelson/issues/169) | Task or plan, no failure reported |
| 4 | [Harmostes/harmostes #969](https://github.com/Harmostes/harmostes/issues/969) | Namespace deletion, not a workload failure |
| 5 | [help-chair/help-chair #372](https://github.com/help-chair/help-chair/issues/372) | Task or plan, no failure reported |
| 6 | [AgoraIO-Extensions/agent-infra #4665](https://github.com/AgoraIO-Extensions/agent-infra/issues/4665) | Task or plan, no failure reported |
| 7 | [saxeum/godough #115](https://github.com/saxeum/godough/issues/115) | Task or plan, no failure reported |
| 8 | [PerishLab/manifests #33](https://github.com/PerishLab/manifests/issues/33) | Configuration drift, no workload failure |
| 9 | [PerishLab/folio #24](https://github.com/PerishLab/folio/issues/24) | Migration task. An earlier crash is mentioned without the change that preceded it |
| 10 | [stardelt/stardelt #1722](https://github.com/stardelt/stardelt/issues/1722) | End-to-end test run on a throwaway server |
| 12 | [rh-aiservices-bu/agents-jukebox #253](https://github.com/rh-aiservices-bu/agents-jukebox/issues/253) | Validation request, no occurrence reported |
| 13 | [liverty-music/cloud-provisioning #818](https://github.com/liverty-music/cloud-provisioning/issues/818) | Automated alert or report |
| 14 | [vadimzharov/agenthive #322](https://github.com/vadimzharov/agenthive/issues/322) | Feature request |
| 15 | [egovernments/DIGIT-DevOps #5762](https://github.com/egovernments/DIGIT-DevOps/issues/5762) | Task or plan, no failure reported |
| 16 | [AgoraIO-Extensions/agent-infra #4519](https://github.com/AgoraIO-Extensions/agent-infra/issues/4519) | Task or plan, no failure reported |
| 17 | [vadimzharov/agenthive #315](https://github.com/vadimzharov/agenthive/issues/315) | Timeout found while verifying a pull request, no preceding change |
| 19 | [AgoraIO-Extensions/agent-infra #4456](https://github.com/AgoraIO-Extensions/agent-infra/issues/4456) | Task or plan, no failure reported |
| 21 | [djosh34/cnpg-e2e #45](https://github.com/djosh34/cnpg-e2e/issues/45) | Task or plan, no failure reported |
| 22 | [vadimzharov/agenthive #281](https://github.com/vadimzharov/agenthive/issues/281) | Feature request |
| 23 | [vinhthang/oci #343](https://github.com/vinhthang/oci/issues/343) | Automated alert or report |
| 24 | [stardelt/stardelt #932](https://github.com/stardelt/stardelt/issues/932) | End-to-end test run on a throwaway server |
| 25 | [krateo-platformops/installer #1093](https://github.com/krateo-platformops/installer/issues/1093) | Documentation mismatch, no failure reported |
| 26 | [corekraft/kore #1688](https://github.com/corekraft/kore/issues/1688) | The CLI stops at its own check, no workload failed |
| 27 | [AgoraIO-Extensions/agent-infra #4296](https://github.com/AgoraIO-Extensions/agent-infra/issues/4296) | Task or plan, no failure reported |
| 28 | [vinhthang/oci #335](https://github.com/vinhthang/oci/issues/335) | Automated alert or report |
| 29 | [vinhthang/oci #334](https://github.com/vinhthang/oci/issues/334) | Automated alert or report |
| 30 | [ainsel-project/ainsel #374](https://github.com/ainsel-project/ainsel/issues/374) | Documentation task |
| 31 | [stardelt/stardelt-docs #898](https://github.com/stardelt/stardelt-docs/issues/898) | Documentation task |
| 32 | [corekraft/kore #1109](https://github.com/corekraft/kore/issues/1109) | Task or plan, no failure reported |
| 34 | [AgoraIO-Extensions/agent-infra #4186](https://github.com/AgoraIO-Extensions/agent-infra/issues/4186) | Task or plan, no failure reported |
| 35 | [AgoraIO-Extensions/agent-infra #4178](https://github.com/AgoraIO-Extensions/agent-infra/issues/4178) | Task or plan, no failure reported |
| 37 | [vadimzharov/agenthive #42](https://github.com/vadimzharov/agenthive/issues/42) | Feature request |
| 38 | [ferry133/jg-base #248](https://github.com/ferry133/jg-base/issues/248) | Task or plan, no failure reported |
| 39 | [agbossjs/agboss #1104](https://github.com/agbossjs/agboss/issues/1104) | Task or plan, no failure reported |
| 40 | [nexburst/nauvi #83](https://github.com/nexburst/nauvi/issues/83) | Task or plan, no failure reported |
| 42 | [C5C3/c5c3 #1703](https://github.com/C5C3/c5c3/issues/1703) | Consistency defect that no change preceded |
| 43 | [NCodeGroup/Identity #784](https://github.com/NCodeGroup/Identity/issues/784) | Documentation task |
| 44 | [dan-petty/devops-cli #4750](https://github.com/dan-petty/devops-cli/issues/4750) | Feature request |
| 46 | [ferrum-edge/ferrum-edge #7299](https://github.com/ferrum-edge/ferrum-edge/issues/7299) | Code audit, not observed on a cluster |
| 47 | [zelytra/Librarius #345](https://github.com/zelytra/Librarius/issues/345) | Automated alert or report |
| 48 | [chase-sets/chase-sets #11162](https://github.com/chase-sets/chase-sets/issues/11162) | Task or plan, no failure reported |
| 49 | [rchouinard/pressfleet #317](https://github.com/rchouinard/pressfleet/issues/317) | Task or plan, no failure reported |
| 50 | [h1epnh/fullstack-engineering-learning #131](https://github.com/h1epnh/fullstack-engineering-learning/issues/131) | Feature task, failure is hypothetical |
| 51 | [AgoraIO-Extensions/agent-infra #4000](https://github.com/AgoraIO-Extensions/agent-infra/issues/4000) | Acceptance task |
| 52 | [prometheus-operator/prometheus-operator #8953](https://github.com/prometheus-operator/prometheus-operator/issues/8953) | Listed under Public reports, excluded by the rules |
| 53 | [gabrianoo/owl-mast #21](https://github.com/gabrianoo/owl-mast/issues/21) | Task or plan, no failure reported |
| 54 | [dis-bzh/OpenAether-apps #203](https://github.com/dis-bzh/OpenAether-apps/issues/203) | Alerting gap found in an induced failure |
| 57 | [liofal/streamlink #169](https://github.com/liofal/streamlink/issues/169) | Code audit, not observed on a cluster |
| 58 | [Back-End-Cloud-Computing/shopping-cart #14](https://github.com/Back-End-Cloud-Computing/shopping-cart/issues/14) | Task or plan, no failure reported |
| 59 | [defilantech/LLMKube #2361](https://github.com/defilantech/LLMKube/issues/2361) | Release timing found by review, no occurrence reported |

## Demand test

The [demand test](image-scope.md#demand-test) continues from number 61. The tenth qualifying report is number 101. Issues 102 to 104 were read before a [correction](image-scope.md#selected-reports) and are not part of the sample.

| Number | Issue | Reason for skipping |
|---|---|---|
| 61 | [vinhthang/oci #321](https://github.com/vinhthang/oci/issues/321) | Automated alert or report |
| 62 | [Systemorph/MeshWeaver #7678](https://github.com/Systemorph/MeshWeaver/issues/7678) | Automated alert or report |
| 63 | [krateo-platformops/core-provider #261](https://github.com/krateo-platformops/core-provider/issues/261) | Wrong status on a custom resource, no workload failure |
| 64 | [spatiumnorth/spatiumddi #3110](https://github.com/spatiumnorth/spatiumddi/issues/3110) | Excess replicas, no workload failure |
| 65 | [eshu-hq/eshu #9522](https://github.com/eshu-hq/eshu/issues/9522) | Task or plan, no failure reported |
| 66 | [rchouinard/pressfleet #228](https://github.com/rchouinard/pressfleet/issues/228) | Task or plan, no failure reported |
| 67 | [hiero-ledger/hiero-block-node #3944](https://github.com/hiero-ledger/hiero-block-node/issues/3944) | Feature request |
| 68 | [shikanime-labs/manifests #3174](https://github.com/shikanime-labs/manifests/issues/3174) | Incomplete client configuration, no workload failure |
| 69 | [curie-eng/curie #5077](https://github.com/curie-eng/curie/issues/5077) | Test-suite failures |
| 70 | [anthony-spruyt/spruyt-labs #3892](https://github.com/anthony-spruyt/spruyt-labs/issues/3892) | Feature request |
| 72 | [mission-simulator/mission-apps #5](https://github.com/mission-simulator/mission-apps/issues/5) | Task or plan, no failure reported |
| 73 | [openbkn-ai/openbkn-deploy #69](https://github.com/openbkn-ai/openbkn-deploy/issues/69) | Repository already selected |
| 74 | [anthony-spruyt/spruyt-labs #3858](https://github.com/anthony-spruyt/spruyt-labs/issues/3858) | Feature request |
| 76 | [eshu-hq/eshu #8871](https://github.com/eshu-hq/eshu/issues/8871) | Task or plan, no failure reported |
| 77 | [C5C3/c5c3 #1535](https://github.com/C5C3/c5c3/issues/1535) | Feature request |
| 78 | [anthony-spruyt/spruyt-labs #3718](https://github.com/anthony-spruyt/spruyt-labs/issues/3718) | Automated alert or report |
| 81 | [stardelt/stardelt #48](https://github.com/stardelt/stardelt/issues/48) | Task or plan, no failure reported |
| 82 | [AgoraIO-Extensions/agent-infra #3054](https://github.com/AgoraIO-Extensions/agent-infra/issues/3054) | Task or plan, no failure reported |
| 83 | [rh-aiservices-bu/agents-jukebox #52](https://github.com/rh-aiservices-bu/agents-jukebox/issues/52) | Task or plan, no failure reported |
| 84 | [Harri-Llewelyn/Aber #1007](https://github.com/Harri-Llewelyn/Aber/issues/1007) | Task or plan, no failure reported |
| 86 | [spatiumnorth/spatiumddi #2190](https://github.com/spatiumnorth/spatiumddi/issues/2190) | Duplicate server record, no workload failure |
| 87 | [rancher/rancher #58105](https://github.com/rancher/rancher/issues/58105) | Automated backport of 88 |
| 89 | [AgoraIO-Extensions/agent-infra #2857](https://github.com/AgoraIO-Extensions/agent-infra/issues/2857) | Task or plan, no failure reported |
| 90 | [h1epnh/fullstack-engineering-learning #54](https://github.com/h1epnh/fullstack-engineering-learning/issues/54) | Field ownership conflict in Helm, no workload failure |
| 91 | [h1epnh/fullstack-engineering-learning #53](https://github.com/h1epnh/fullstack-engineering-learning/issues/53) | Task or plan, no failure reported |
| 92 | [itsankoff/incident-copilot #3](https://github.com/itsankoff/incident-copilot/issues/3) | Task or plan, no failure reported |
| 94 | [gke-labs/kube-agents #3275](https://github.com/gke-labs/kube-agents/issues/3275) | Repository already selected |
| 96 | [benhastings/clickhouse-observability-stack #199](https://github.com/benhastings/clickhouse-observability-stack/issues/199) | Test-suite failure |
| 98 | [vreid/idol-appreciation.club_old #163](https://github.com/vreid/idol-appreciation.club_old/issues/163) | Task or plan, no failure reported |
| 99 | [Hazmi35/turnfleet #39](https://github.com/Hazmi35/turnfleet/issues/39) | Task or plan, no failure reported |
| 100 | [anthony-spruyt/spruyt-labs #3543](https://github.com/anthony-spruyt/spruyt-labs/issues/3543) | Automated alert or report |
