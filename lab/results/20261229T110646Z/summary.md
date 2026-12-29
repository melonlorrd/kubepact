# Lab summary

| Case | Predicted | Observed | Result |
|---|---|---|---|
| broken | fail | rejected | match |
| repaired | pass | started | match |
| unenforced | inapplicable | started | match |
| withheld | unknown | rejected | match |

Tested: kubelet v1.37.0+k3s1, containerd://2.3.4-k3s1, Debian GNU/Linux 13 (trixie), arm64
Skipped: AMD64
Correctness gate: passed
