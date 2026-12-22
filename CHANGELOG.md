# CHANGELOG

## Unreleased

FEATURE: New `push feed --config FILE` imports a public project's GitHub builds into a depot, so machines can follow its CI or its releases with no runner on your network. It polls once, checks every download without running it, and publishes CI builds and stable releases as separate depot entries. See [feeding a depot from GitHub](docs/current/feed.md).

## v0.2.1

- CHANGE: Release management improvements.

## v0.2.0

Initial public release.