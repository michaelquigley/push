---
title: shared CI archive script for push feed
state: evaluating
created: 2026-12-22
tags: [feature]
log:
  - stamp: 2026-12-22
    note: The archive contract and the first Ranger trial are in docs/journal/2026-12-22.md. Mega's run 179 has since reached a stock client through push feed.
  - stamp: 2026-12-22
    note: The helper passed a local Ranger main build. A published push revision and Ranger's first live pickup are still ahead.
---

Generalize [mega's archive script](https://github.com/michaelquigley/mega/blob/ecf5c6f3700ce4feca7f586c4089a30de36a6e20/ci/archive.sh) into `ci/archive.sh` alongside [ldflags.sh](../../../ci/ldflags.sh). Give a project that already stamps its Go binary one command to produce the archive [push feed reads](../../current/feed.md#what-a-project-supplies). Start with one Linux amd64 executable and the project's own accompanying files.

Use it in [push's own workflow](../../../.github/workflows/ci.yaml). Show another project how to pin the scripts, package its build and publish the same bytes to Actions and a draft release in [ci/AGENT_CONTEXT.md](../../../ci/AGENT_CONTEXT.md). Prove both routes with the [feed fixture](../../../internal/feed/feed_test.go) and a stock client.

## why

[Mega run 179](https://github.com/michaelquigley/mega/actions/runs/51102718226) made it from GitHub to an installed binary without a rebuild. Ranger's v0.1.2 release passed the digest check but had no `build.json`. Push, Ranger, scry and pane already use the archive names the feed expects. Sharing the packing step keeps the four fields and their checks in one place.

## suggested interface

Run from the project root. The executable's basename supplies the archive stem and installed filename. Extra paths keep their layout.

```bash
ci/archive.sh ./push README.md CHANGELOG.md LICENSE
_push/ci/archive.sh ./ranger CHANGELOG.md docs/current
```

- Run the built program's `version` command in an empty directory with a fresh home. Take the version, full commit and target from [the stamp](../../../build/metadata.go). Reject a missing or developer stamp, a commit other than the calling project's `HEAD`, a target other than `linux/amd64`, or a tag that differs from the version. The scripts in `_push` have their own unrelated `HEAD`.
- Write `<binary>-linux-amd64.tar.gz` with the executable and `build.json` at the root, plus the requested files. The record contains exactly `version`, `commit`, `target` and `ref`. Copy the full `GITHUB_REF` into `ref`. A push to `main` and a tag on the same commit can report the same version.
- Keep project tests and smoke checks in the workflow. Follow [mega's upload condition](https://github.com/michaelquigley/mega/blob/ecf5c6f3700ce4feca7f586c4089a30de36a6e20/.github/workflows/ci.yml#L97-L114). Only a push to `main` or a `v*` tag that was not deleted keeps the Actions artifact `<binary>-linux-amd64`. Keep one copy on reruns. On a tag, attach that tarball unchanged as `<binary>-<tag>-linux-amd64.tar.gz` to the draft.

## how to check it

Run the helper from a separate checkout against a stamped test project. Exercise `main` and a tag on the same commit, the refusal cases above and a nested documentation directory. Pass the actual tarball through the fixture both inside the Actions ZIP and as a published release asset. In a disposable depot, check that each source installs the original bytes under the same filename. Run `make test`.

Keep pull requests and ordinary branches building without uploading the feed artifact. [Ranger's workflow](https://github.com/michaelquigley/ranger/blob/fedd86532ff6f9ac2e8852d50c01ab3b77cfe96d/.github/workflows/ci.yml#L94-L114) builds every branch. If a branch like `v2` uploads the artifact, the feed considers it a possible tag and stops that poll when it reads `refs/heads/v2`.

## adoption

Keep this change in push. Leave `ci/deploy.sh`, the feed reader and the clients alone. Other projects can adopt the published helper individually, starting with Ranger. Enable each source once it has a compatible build. Existing releases without a build record still need the manual route.
