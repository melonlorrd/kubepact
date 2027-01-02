KubePact compares rendered Kubernetes releases offline. This preview is intended for advisory upgrade reviews.

The [recorded PostgreSQL results](https://github.com/melonlorrd/kubepact/blob/main/docs/testing/postgresql.md) compare eight upgrade plans, including rollback after a column rename, volume changes and startup permissions.

Download `kubepact` for your OS and architecture. The optional `kubepact-images` command collects public registry metadata separately. Verify the selected binary against `SHA256SUMS`. macOS builds target Apple silicon and have no Apple notarization.

See the [installation instructions](https://github.com/melonlorrd/kubepact/blob/main/README.md#install), [examples](https://github.com/melonlorrd/kubepact/blob/main/README.md#try-an-upgrade), [selector validation](https://github.com/melonlorrd/kubepact/blob/v0.0.1/docs/testing/holdout.md) and [coverage limits](https://github.com/melonlorrd/kubepact/blob/v0.0.1/docs/testing/accuracy.md). A successful check cannot establish application health or data integrity. The reports retain evaluator ID 0.12.0 for replay.
