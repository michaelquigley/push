#!/usr/bin/env bash
#
# From the project root: archive.sh BINARY [FILE_OR_DIRECTORY ...]
# Check the built program's stamp and pack the archive push feed reads.
#
set -euo pipefail
umask 022

die() { printf 'archive: %s\n' "$*" >&2; exit 1; }

(( $# )) || die 'usage: archive.sh BINARY [FILE_OR_DIRECTORY ...]'
[[ ${GITHUB_REF:-} == refs/* ]] || die 'GITHUB_REF must be a full ref'
binary=${1##*/}
[[ $binary =~ ^[A-Za-z0-9_][A-Za-z0-9._-]*$ && $binary != build.json ]] || die "invalid binary name '$binary'"
[[ -f $1 && -x $1 ]] || die "'$1' must be an executable file"
archive="$binary-linux-amd64.tar.gz"

# HEAD belongs to the caller. The scripts may be in a separate checkout.
head=$(git rev-parse HEAD)
scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT
mkdir "$scratch"/{home,empty,stage}
install -m 755 -- "$1" "$scratch/stage/$binary"
shift

# Run the copy going into the archive, away from the project's config and the runner's home.
said=$(cd "$scratch/empty" && env -i PATH=/usr/bin:/bin HOME="$scratch/home" "$scratch/stage/$binary" version)
field() { sed -n "s/^$1: *//p" <<<"$said"; }
version=$(field version)
commit=$(field commit)
target=$(field target)
[[ $version == v* && $version != *'[developer build]'* && $version != *[[:space:]]* ]] || die "invalid version stamp '$version'"
[[ $commit =~ ^[0-9a-f]{40}$ && $commit == "$head" ]] || die "commit '$commit' does not match HEAD '$head'"
[[ $target == linux/amd64 ]] || die "expected linux/amd64, got '$target'"
[[ $GITHUB_REF != refs/tags/* || $GITHUB_REF == "refs/tags/$version" ]] || die "version '$version' does not match '$GITHUB_REF'"

jq -cn --arg version "$version" --arg commit "$commit" --arg target "$target" --arg ref "$GITHUB_REF" \
  '{version: $version, commit: $commit, target: $target, ref: $ref}' >"$scratch/stage/build.json"

# Keep project-relative names and reserve the two root entries for the feed.
extras=()
for path in "$@"; do
  path=${path#./}
  case "/$path/" in
    //*|*/../*|*/./*|/"$binary"/*|/build.json/*|/"$archive"/*) die "invalid archive path '$path'" ;;
  esac
  extras+=("--add-file=$path")
done
tar -czf "$scratch/$archive" --owner=0 --group=0 --numeric-owner \
  "${extras[@]}" -C "$scratch/stage" "$binary" build.json
mv -T -- "$scratch/$archive" "$archive"
printf "packed '%s' ('%s', '%s', '%s')\n" "$archive" "$version" "$commit" "$GITHUB_REF"
