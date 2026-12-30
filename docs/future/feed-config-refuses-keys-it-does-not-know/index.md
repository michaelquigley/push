---
title: feed config refuses keys it does not know
state: inbox
created: 2026-12-29
tags: [enhancement]
log:
  - stamp: 2026-12-29
    note: seen while adopting `asset` for zrok, when the feed's host was one release behind its config
---

`push feed` ignores a config key it does not recognize. Make an unknown key, at the top level or in a feed entry, a config error that names the key and the entry it is in.

## why

A host running v0.2.2 was given an entry with `asset`, which arrived in v0.2.3. It ignored the key, looked for the built-in name and reported `the release 'v2.0.13' has no 'zrok2-v2.0.13-linux-amd64.tar.gz'`. That read as a naming problem in the release. A misspelled or mis-indented key fails the same way.

The feed's host is the last machine to get a new push, because the feed is what delivers it. A config ahead of its binary is the ordinary case after a release.

## notes

`dd` binds unmatched keys into a `map[string]any` field tagged `+extra`. That may be enough to notice them without a change to `dd`.

Only a push that has this check can refuse a key added after it, so the first benefit comes one release later.
