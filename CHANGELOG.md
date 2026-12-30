# CHANGELOG

## Unreleased

FIX: `make clean` removes the installed `push` and the local `./push` while preserving other tools in `GOBIN`.

## v0.2.3

FEATURE: A `push feed` entry can name its release asset with `asset`, such as `zrok_{version}_linux_amd64.tar.gz`, to follow the releases of a project that packs its own archive without a `build.json`. See [a project that packs its own archive](docs/current/feed.md#a-project-that-packs-its-own-archive) for the checks this gives up.

## v0.2.2

FEATURE: New `push feed --config FILE` imports a public project's GitHub builds into a depot, so machines can follow its CI or its releases with no runner on your network. It polls once, checks every download without running it, and publishes CI builds and stable releases as separate depot entries. See [feeding a depot from GitHub](docs/current/feed.md).

FEATURE: [`ci/archive.sh`](ci/AGENT_CONTEXT.md#building-on-github-for-a-private-depot) checks a stamped Linux amd64 binary and packs it with its build record and your choice of files. Push's own CI now keeps that archive on pushes to main and version tags, and attaches the same bytes to a tag's draft release.

## v0.2.1

CHANGE: Release management improvements.

## v0.2.0

Initial public release.
