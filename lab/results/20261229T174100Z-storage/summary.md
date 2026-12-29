# Storage lab summary

| Case | Predicted | Observed | Old claim | Application before | Application after | Result |
|---|---|---|---|---|---|---|
| nexus3 | fail | missing | deleted | true | false | match |
| pgadmin4 | pass | present | Bound | true | true | match |

Tested: kubelet v1.37.0+k3s1, containerd://2.3.4-k3s1, Debian GNU/Linux 13 (trixie), arm64
Skipped: AMD64
Override: the nexus3 baseline `nexus3-4.45.1` runs `docker.io/xenomorphism/nexus3:3.70.1@sha256:41aa0e45c60885f2712aa3b90832ef1f2c88db45f8d1f39bc9d24fdb3adb269c` in place of `docker.io/sonatype/nexus3:3.70.2-java11-ubi`, which exists only for AMD64. The candidate has no override.
Correctness gate: passed
