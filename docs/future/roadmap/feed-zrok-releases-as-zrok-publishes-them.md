---
title: feed zrok releases as zrok publishes them
state: evaluating
created: 2026-12-29
tags: [feature]
log:
  - stamp: 2026-12-29
    note: shaped with Michael, who chose the Latest release over main builds, `asset` as the way out of the archive contract and the feed taking over the depot's `zrok2`. docs/journal/2026-12-29.md has what was set aside and what was tried.
  - stamp: 2026-12-29
    note: built, and tried against zrok's v2.0.13 in a throwaway depot. Michael accepted it. Adoption waits on a published push and the entry in push-hq's config.
  - stamp: 2026-12-29
    note: adopted. push v0.2.3 is out, and the feed took over the real `zrok2` entry with v2.0.13.
---

Let [push feed](../../current/feed.md) follow the Latest release of a project that packs its own archive, starting with `openziti/zrok`. Give a feed entry an optional `asset`: the release asset's name, with `{version}` for the tag without its leading `v` and `{tag}` for the tag as it is.

```yaml
feeds:
  - repository: openziti/zrok
    binary: zrok2
    release: zrok2
    asset: zrok_{version}_linux_amd64.tar.gz
```

An entry with `asset` is outside the [archive contract](../../current/feed.md#what-a-project-supplies). Take `<binary>` from the root of the tarball and expect no `build.json`. Record the tag as the version, `refs/tags/<tag>` as the ref and `linux/amd64` as the target. An entry without `asset` keeps every check it has today, including the refusal of an archive that has no record.

## why

zrok reaches a depot by hand, through `push vendor`, and falls behind: three releases came out after the last one vendored. Its releases already suit the release source. The workflow drafts with every asset attached, and a stable release is marked Latest.

Only the packaging differs. v2.0.13 offers `zrok_2.0.13_linux_amd64.tar.gz`, holding `zrok2` beside a changelog, a license and a readme. The feed looks for `zrok2-v2.0.13-linux-amd64.tar.gz` with a `build.json` inside. zrok's pipeline belongs to openziti and also supplies packages, images and Homebrew, so the feed is the side that adapts.

## what stands in for the record

GitHub's account of the release is the only one. Michael accepted that for an entry that names its asset.

- Require `{version}` or `{tag}` in the template and match the expanded name exactly. The asset's name is then the one place the bytes state a version, and it has to be the release's own.
- `asset` needs `release` and refuses `ci`. The CI source still reads the push archive.
- A `build.json` in such an archive is another project's file. Ignore it like the rest.

The digest check, the single regular file named `<binary>`, the draft and prerelease refusals and the asset id comparison apply unchanged.

## how to check it

In the [fixture](../../../internal/feed/feed_test.go), publish a release whose tarball holds the binary and other files but no record, and follow it to an installed file with a stock client. Show that the same tarball under the house name, in an entry without `asset`, is still refused. Cover a template with no placeholder, `asset` beside `ci` or without `release`, and an asset the release does not have.

Say in [docs/current/feed.md](../../current/feed.md) which checks an entry with `asset` gives up.

Keep a test of the takeover that adoption depends on. Seed an entry the way `push vendor` leaves one, with the binary under the entry's name and a record in capitalized keys, and let a client install it. After one poll the release is the entry's latest and the client has it.

Then poll the real repository into a disposable depot. It needs no token. v2.0.13's asset is 35 MB and `zrok2` is 104 MB unpacked, against the two minutes a source gets.

## adoption

The entry goes in push-hq's feed config once a published push has this. It takes over the `zrok2` entry that is vendored by hand today. Machines following it change nothing, since both routes keep the same layout and install `zrok2`.

- The first publication prunes the entry to five builds, and the oldest vendored ones go.
- A build vendored into `zrok2` afterwards lasts until the next poll, which downloads the release again to replace it. Vendor a local build under another name.
- Each release source spends one anonymous request a poll, and GitHub allows an address 60 an hour. Count the sources against the timer before adding this one.

## deferred (and why)

- **Main builds of zrok.** Michael chose the release. The journal entry lists what `ci-build.yml` would need.
- **Checking the binary's architecture.** The target rests on the name the operator wrote. Reading the ELF header would check it without running anything, but a wrong name shows itself the first time the entry is used.
- **The commit in the depot record.** Nothing reads it, and the tag names the source. Resolving a tag costs one more request.
