# push

Start with the [README](README.md) and the [system design](docs/current/push-design.md). The [CLI and daemon](cmd/push/) install from a filesystem depot through [internal/sync](internal/sync/). Both [vendoring](docs/current/vendoring.md) and the [GitHub feed](docs/current/feed.md) publish to that depot.

Other Go projects use [push/build](build/) and the [CI scripts](ci/AGENT_CONTEXT.md) independently. Keep the `version`, `commit` and `target` labels in [build.Detail](build/metadata.go) in sync with [ci/archive.sh](ci/archive.sh). The script reads them to write the `build.json` that [internal/feed](internal/feed/) verifies.

## Build and test

- Build locally with `go build -o ./push ./cmd/push`. Use `./push version` for a smoke test. Running `./push` without arguments syncs the configured builds.
- Run `make test` for the Go tests and vet. On Linux amd64 the archive tests also need Git, Bash, jq and GNU tar.
- Plain `make` installs the binary. `make push` also publishes it to the configured depot. Avoid `make clean` because it removes unrelated binaries in `GOBIN`.

## Roadmap

The [roadmap](docs/future/roadmap/) uses Ranger v1. Leave `order.yaml` and item deletion to the operator.
