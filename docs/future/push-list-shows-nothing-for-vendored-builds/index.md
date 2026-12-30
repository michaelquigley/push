---
title: push list shows nothing for vendored builds
state: evaluating
since: 2026-12-30
created: 2026-12-22
tags: [defect]
log:
  - stamp: 2026-12-22
    note: found while building `push feed`; docs/journal/2026-12-22.md has the two Terminus vetoes this picks up
  - stamp: 2026-12-29
    note: a feed can now take over a vendored entry, and that path changes once the feed can read vendored records; see "`asset` built" in docs/journal/2026-12-29.md
  - stamp: 2026-12-30
    note: verified old and new records together without rewriting the depot. The first feed publication still prunes identical vendored bytes. Terminus 714e01a7c3a5 was not_clean. Both wording fixes were applied after review.
---

`push list <name>` shows a vendored build with no hash, time or message, and `push status` shows it with an empty message. `push vendor` writes `build.json` with capitalized keys (`Short`, `Time`, `Message`), and `config.LoadBuildMeta` reads only the lowercase keys that `ci/deploy.sh` and `push feed` write. Make vendored builds show their metadata, including those already in a depot.

## existing depot records

Read both forms and write lowercase keys for new builds. Keep existing records intact, including when the same binary is vendored again. Check that `push list` sorts an older-format record with the rest by its timestamp.

## background

Two Terminus findings on `cmd/push/vendor.go` were vetoed for the feed's stage, which had to leave vendor's behavior alone. Both belong with this work.

- `vendor-metadata-json-binding` (df-binding): the record is written with `encoding/json` and `json` tags rather than `dd`. Moving to `dd` with lowercase keys settles this and the defect for new builds together.
- `vendor-publication-in-cli` (kernel-centrality): the command itself decides when to skip and orders the binary, metadata and `latest` writes. The suggestion was one vendoring operation in `internal/depot`, with arguments and progress reporting left in the command.
