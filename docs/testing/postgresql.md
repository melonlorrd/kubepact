# PostgreSQL upgrade and rollback results

KubePact 0.0.1 flagged seven of eight proposed PostgreSQL 17.6 to 17.7 upgrades. Only the plan that kept the original volume, added a column and retained the image entrypoint avoided a confirmed failure. That plan still had two gaps in image evidence.

These are offline predictions for a synthetic Pod, recorded with evaluator 0.12.0 on Linux ARM64. The separate [PostgreSQL lab study](accuracy.md#schema-evidence-follow-up) measured application behavior with live queries.

## Inputs

The baseline reader requires `records.payload` and stores data in `/data/pg`. The candidate reader requires `records.body`. Each plan changes three choices independently.

| Choice | First option | Second option |
|---|---|---|
| Claim at `/data` | Reuse `records` | Mount `replacement` |
| Column migration | Add `body` and retain `payload` | Rename `payload` to `body` |
| Startup | Let the image entrypoint restore permissions | Start `postgres` directly |

The [permission profile](../../testdata/upgrade/postgres/permissions/profile.json) declares a fresh remount where kubelet applies `fsGroup`. The [migration profile](../../testdata/upgrade/postgres/schema/profile.json) declares the columns available after migration. Both declarations apply to the original data. The checker assumes the migration completes. Column presence alone cannot establish that values were copied correctly.

## Recorded checks

| Claim | Column | Startup | Mount | Mode | New reader | Old reader | Exit | Strict |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| records | Add | Entrypoint | pass | pass | pass | pass | 0 | 2 |
| records | Add | Direct | pass | fail | pass | pass | 1 | 1 |
| records | Rename | Entrypoint | pass | pass | pass | fail | 1 | 1 |
| records | Rename | Direct | pass | fail | pass | fail | 1 | 1 |
| replacement | Add | Entrypoint | fail | unknown | unknown | unknown | 1 | 1 |
| replacement | Add | Direct | fail | unknown | unknown | unknown | 1 | 1 |
| replacement | Rename | Entrypoint | fail | unknown | unknown | unknown | 1 | 1 |
| replacement | Rename | Direct | fail | unknown | unknown | unknown | 1 | 1 |

### Reason codes

| Assertion | Verdict | Recorded reason |
|---|---|---|
| `image.rollback` | unknown | `ROLLBACK_UNRESOLVED` |
| `kubelet.nonroot` | pass | `NONROOT_UID` |
| `oci.platform` | pass | `PLATFORM_MATCH` |
| `schema.rollback` | fail | `ROLLBACK_SCHEMA_MISSING` |
| `schema.rollback` | pass | `SCHEMA_FEATURE_PRESENT` |
| `schema.rollback` | unknown | `SCHEMA_UNRESOLVED` |
| `schema.upgrade` | pass | `SCHEMA_FEATURE_PRESENT` |
| `schema.upgrade` | unknown | `SCHEMA_UNRESOLVED` |
| `storage.continuity` | fail | `STORAGE_UNUSED` |
| `storage.continuity` | pass | `STORAGE_KEPT` |
| `storage.data-path` | unknown | `DATA_PATH_UNRESOLVED` |
| `storage.permissions` | fail | `VOLUME_MODE_CONFLICT` |
| `storage.permissions` | pass | `VOLUME_MODE_RESTORED` |
| `storage.permissions` | unknown | `VOLUME_MODE_UNRESOLVED` |

## Interpretation

- **Mount** checks whether the old claim is still in use. A replacement disconnects the original data. Permission and schema evidence for the old volume cannot establish what is on the new one. Verify any migration separately.
- **Mode** checks the permissions on the data directory. Direct startup bypasses the repair needed after the declared remount.
- **New reader** and **old reader** check the declared columns after migration. Renaming the column satisfies the new reader and breaks rollback. Keep the old column through the rollback window and verify both queries against real data.
- **Exit** gives the default exit code. **Strict** gives the code with `--strict`. A failure returns 1 in either mode. When no check fails, incomplete evidence returns 0 by default and 2 in strict mode. Both modes produce the same findings.

All eight plans passed the platform and non-root checks. The supplied image snapshots left image rollback and the image data path unresolved in every plan. None of the eight plans demonstrated a successful application rollback.

## Replay

Use a checkout containing this report, Python 3 and the [standalone checker](../../README.md#install). From the repository root, run the following command.

```sh
python3 lab/postgres_results.py "$(command -v kubepact)"
```

The [replay script](../../lab/postgres_results.py) uses the checked-in manifests and image snapshots, fixes the evidence time at `2027-01-01T00:00:00Z` and runs the checker 16 times. It verifies both exit codes, checks that strict mode preserves each finding and compares both tables with this file. It needs no cluster or registry access.
