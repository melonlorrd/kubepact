KubePact compares rendered Kubernetes releases offline. This preview is intended for advisory upgrade reviews.

Open the [interactive PostgreSQL demo](https://github.com/melonlorrd/kubepact/releases/download/v0.0.1/kubepact-demo.html) in a browser to explore eight recorded upgrade plans offline.

Download `kubepact` for your OS and architecture. The optional `kubepact-images` command collects public registry metadata separately. Verify the selected binary against `SHA256SUMS`. macOS builds target Apple silicon and have no Apple notarization.

See the [installation instructions](https://github.com/melonlorrd/kubepact/blob/v0.0.1/README.md#install), [examples](https://github.com/melonlorrd/kubepact/blob/v0.0.1/README.md#try-an-upgrade), [selector validation](https://github.com/melonlorrd/kubepact/blob/v0.0.1/docs/testing/holdout.md) and [coverage limits](https://github.com/melonlorrd/kubepact/blob/v0.0.1/docs/testing/accuracy.md). A successful check cannot establish application health or data integrity. The reports retain evaluator ID 0.12.0 for replay.
