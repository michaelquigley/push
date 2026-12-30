# feeding a depot from GitHub

`push feed --config FILE` brings a public project's GitHub builds into a push depot. It polls every configured source once and exits, so a scheduler decides how often. It needs one machine that can write the depot and reach GitHub. Nothing on GitHub needs to know the depot exists, and the machines that install from it need no GitHub access.

It imports one binary per project, for Linux amd64.

## Config

The publisher has a config of its own. It is not the one `push sync` and `push daemon` read, so `--config` is required.

```yaml
depot: /mnt/push
github_token_file: /etc/push/github-token
feeds:
  - repository: michaelquigley/mega
    workflow: ci.yml
    binary: mega
    ci: mega-ci
    release: mega-release
```

- `depot`: the depot root. It must exist. The feed never creates it, since a missing one is probably an unmounted one.
- `github_token_file`: a file holding a token with Actions read access to the repositories. Only `ci` sources use it, because GitHub asks for authentication to download an artifact even from a public repository.
- `repository`: `owner/name`.
- `workflow`: the workflow's filename. Needed with `ci`.
- `binary`: the program inside the archive and the filename that clients install. Without `asset`, it is also the stem of the artifact's name.
- `ci` and `release`: the depot entry each source publishes into. Give one or both. No entry may appear twice in the file.
- `asset`: the name of the release asset, for [a project that packs its own archive](#a-project-that-packs-its-own-archive). Needs `release` and cannot be combined with `ci`.

A leading `~/` is expanded in `depot` and `github_token_file`.

A machine follows one source by naming its entry in the ordinary config. Both install the same filename, so choose one for a given `install_path`:

```yaml
builds:
  - name: mega-ci
    install_path: ~/bin
```

## What each source takes

The two sources are independent. One never fills in for the other.

**`ci`** takes the highest numbered successful run of the workflow that supplied a build for a push to `main` or a `v*` tag. Only the run number decides. A tag has no priority over `main`, even on the same commit, and neither a late finish nor a rerun matters. Runs without the artifact are skipped, as are runs for pull requests, forks and other branches. If the highest run's artifact has expired, is ambiguous or fails a check, the source stops there for this poll and does not fall back to an older run.

GitHub returns at most the 1,000 newest successful push runs of a workflow, on every branch together. A build older than those is not found.

GitHub lists a branch and a tag by the same bare name, so a branch whose name starts with `v` is looked at as a possible tag. Without the artifact it is skipped like any other. If it supplies one, the build's `ref` gives it away, and that failed check stops the poll. A project should keep the artifact only for `main` and `v*` tags.

**`release`** takes the release GitHub marks Latest. A draft, a prerelease or a tag alone never counts. It asks GitHub without the token, so an expired token stops `ci` sources only.

Before the first release or the first CI build, the source says it is waiting. That is not a failure.

## What a project supplies

This is the contract for every feed without `asset`.

- An Actions artifact named `<binary>-linux-amd64`, holding `<binary>-linux-amd64.tar.gz`. For releases, an asset named `<binary>-<tag>-linux-amd64.tar.gz`.
- In that archive, at the root, the program as `<binary>` and a `build.json`. Other files are ignored.

```json
{"version":"v0.1.4","commit":"<full commit>","ref":"refs/tags/v0.1.4","target":"linux/amd64"}
```

`version` is what the program says of itself, as [ci/ldflags.sh](../../ci/ldflags.sh) stamped it. `ref` is the full `GITHUB_REF`. A build of `main` can carry a tag's version when the tag is on the same commit, and `ref` is what tells them apart.

### Packaging and publishing

After the stamped build, run `_push/ci/archive.sh ./myapp README.md` from the project root. Give extra files and directories as project-relative paths such as `docs/current`. One leading `./` is allowed. Omit other `.` and `..` components. At the root, the executable's name, `build.json` and the output tarball's name are reserved.

The helper needs a Linux amd64 runner with Bash, Git, GNU coreutils, GNU tar, gzip and jq. GitHub Actions supplies the required `GITHUB_REF`. To try it locally with a stamped build of main, run `GITHUB_REF=refs/heads/main _push/ci/archive.sh ./myapp README.md`.

The helper runs `myapp version` in an empty directory with a fresh home. It reads the `version:`, `commit:` and `target:` lines from `build.Detail()`. The commit must match the project's `HEAD`, the target must be `linux/amd64` and a tag must match the stamped version.

The [example workflow](../../ci/AGENT_CONTEXT.md#building-on-github-for-a-private-depot) keeps one Actions artifact per eligible run, replacing it on reruns. On a version tag it renames the same tarball and attaches it to a draft release. It creates a draft only after successfully listing releases and finding none for the tag. A rerun replaces the draft's asset and refuses a release it finds already published. The status check and upload are separate, so wait for the job to finish before publishing the draft.

## A project that packs its own archive

Some projects publish good releases in a shape of their own. Name the asset, and the feed adapts to it:

```yaml
feeds:
  - repository: openziti/zrok
    binary: zrok2
    release: zrok2
    asset: zrok_{version}_linux_amd64.tar.gz
```

`{tag}` stands for the release's tag, and `{version}` for the tag without its leading `v`. The name must use at least one of them, and the release must have an asset with exactly the resulting name. The asset must be a gzipped tarball with the program at its root as `<binary>`. Every other file is ignored, including a `build.json`.

There is no build record, so GitHub's account of the release is the only one. The tag is recorded as the version, and no commit is recorded. These checks are given up:

- that the build is for `linux/amd64`. The feed takes your word for it, so name the right asset;
- that the program was stamped with the release's version, and is not a developer build;
- that it was built from the release's tag, and from which commit.

The digest, the single regular file named `<binary>` and the refusal of drafts and prereleases still apply.

## Taking over a vendored entry

The feed can take over an entry that `push vendor` filled. Linux amd64 clients can keep their configuration as long as `binary` is the filename they already install. The first publication writes `latest` and prunes the entry to five builds even when the vendored binary already matches the release. A change in the timestamp in `latest` causes clients to reinstall those bytes once.

Upgrade the publisher before handing it an entry written by the new `push vendor`. With lowercase metadata and identical bytes, the v0.2.3 feed can replace the record but skip updating `latest` and pruning.

The feed owns the entry from then on. Its next publication replaces a different build vendored into that entry, so vendor a local build under another name. A poll can succeed without publishing anything.

## What is checked

These are the checks for a feed without `asset`.

The downloaded program is never run. The feed checks that:

- the download matches the SHA-256 digest GitHub publishes for it;
- the archive has exactly one regular file under each of the two names;
- the target is `linux/amd64` and the commit is a full one;
- the recorded version starts with `v` and is not marked `[developer build]`;
- `ref` is the one the run or release was for, and a tag's name equals the version;
- a CI build's commit is the run's.

This trusts the project's own CI to have recorded the version truthfully.

## What is published

```text
mega-ci/
  latest
  builds/<first 8 of the program's sha-256>/
    build.json
    linux-amd64/mega
```

The depot's `build.json` carries the verified fields, or what stands in for them with `asset`, the GitHub page the build came from as `source`, and `run_number` or `asset_id`. The next poll reads that record through `latest` to know what it already has.

Once the feed has published a build, a later run or release with the same bytes replaces only the record. The feed leaves `latest` alone, so clients do not reinstall. Each entry keeps its last five builds. Entries the config does not name are never touched.

Run numbers belong to one workflow. When a project's workflow file or repository is renamed, its numbers may start again below the published one, and the entry would then stand still. Feed the new workflow into a new entry.

## When it fails

A source that fails does not stop the others. Each has two minutes for everything it asks of GitHub. The error is logged, and the command exits non-zero once every source has been tried.

Download and verification failures leave the last good build in place. During publication, the feed writes the binary, then `build.json`, then `latest`, and prunes last. Two failures can leave work that the next poll skips.

- When the feed takes over identical vendored bytes, `latest` already points at the directory where the feed writes `build.json`. If writing `latest` fails, the new record is visible under the old identity. The next poll can recognize the run or asset as published and skip both the update to `latest` and pruning.
- If pruning fails, the new build stays published. The next publication that writes `latest` tries pruning again.

The feed does not take a lock. Let one scheduler run it, one poll at a time.
