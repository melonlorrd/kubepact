# Image trial repeat

The 2026-12-30 repeat used the two latest stable chart versions listed by the podinfo and metrics-server Helm repositories and three positive or regression controls. The [sample](../mvp.md#upgrade-checks) was fixed before rendering. This exercise is separate from the original 33 pairs and the ten-report usefulness gate.

Helm rendered release `app` in namespace `apps` for Kubernetes 1.37.0. The collector read both renders together for the ARM64 storage profile. The checker used default enforcement and the original snapshot checks. No workloads ran.

| Chart | Versions | Images collected | Exit | Failed | Unknown |
|---|---|---:|---:|---:|---:|
| podinfo | 7.0.0 → 7.1.0 | 2/2 | 0 | 0 | 0 |
| metrics-server | 3.13.1 → 3.14.0 | 2/2 | 0 | 0 | 0 |
| openldap-stack-ha | 3.0.2 → 4.3.3 | 5/6 | 0 | 0 | 4 |
| in-falcone | [590b7b1](https://github.com/gntik-ai/falcone-charts/tree/590b7b166ca04ca193c2e0111844144f43767ff8/charts/in-falcone) → [0.4.1](https://github.com/gntik-ai/falcone-charts/tree/7c2775f4d84589018c31fe63b937ce88dead5fc4/charts/in-falcone) | 24/24 | 1 | 7 | 6 |
| octopus-argocd-gateway-chart | 1.25.0 → 1.26.0 | 3/3 | 1 | 1 | 0 |

- The Octopus renders used placeholder Secret names, registration values and example.invalid addresses. Default values were used for the other charts.
- The registry denied anonymous access to `tiredofit/self-service-password:5.2.3`. OpenLDAP's three persistent paths, including `/var/lib/ldap`, returned `STORAGE_PATH_CHANGED`. The configuration folder also remains undecided.
- A separate Python reader checked the SHA-256 digests and followed the referenced manifests to their configs for all six user failures. Both [wait-for-documentdb](https://github.com/gntik-ai/falcone-charts/issues/12) and [helm-update](https://github.com/OctopusDeploy/Issues/issues/10045) had an empty image user. The other four users were apisix, node, nobody and node.
- The two remaining failures were missing ARM64 descriptors in the control plane and webhook credential images. Both supplied indexes had only amd64 and unknown architectures.

These observations establish consistency with the supplied artifacts. They do not confirm runtime behavior or whether the current versions of the two fresh pairs would fail in production.

## AMD64 repeat and upgrade mode

A second collection used the same renders with an AMD64 pool. The same 36 of 37 references were collected. All six image-user failures reproduced and were verified from the selected configs. The two missing platform failures were specific to ARM64.

Both sets of renders were checked again with `--upgrade`. In OpenLDAP the Deployment `app-ltb-passwd` changed its selector label `app.kubernetes.io/name` from `app` to `app-ltb`. The in-place selector check failed. Both steady-state Service checks matched and neither mixed combination matched. In in-falcone the credential Job at weight −43 could use the ConfigMap at weight −44. The API gateway had a changed ConfigMap and an unchanged template, producing a refresh warning.

The synthetic cases in `sh lab/examples.sh` also test independent snapshots. The same image tag with a different digest fails the rollback check, and the new PGDATA path lies outside the PVC. With no current evidence the digest comparison stays unknown. The script runs no cluster and contacts no registry.
