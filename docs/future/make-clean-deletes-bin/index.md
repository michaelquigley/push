---
title: make clean deletes …/bin/*
state: evaluating
since: 2026-12-30
created: 2026-08-13
tags: [defect]
log:
  - stamp: 2026-12-30
    note: In a disposable checkout, two cleans removed both Push binaries and left neighboring tools and symlinks intact. Also checked the default install path, a Go-configured GOBIN and a Make override.
---

Limit [`make clean`](../../../Makefile) to Push's own build products. Remove the installed `push` and the local `./push` while leaving other tools in the same bin directory alone. A second clean should succeed.

## why

The September Makefile change fixed the expansion to `/bin/*` when `GOPATH` was unset. The wildcard still removed every tool in a shared `GOBIN`.
