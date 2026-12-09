#!/bin/sh
# Export a synthetic-test source context only; never invokes Docker or deployment.
set -eu
if [ "$#" -ne 2 ]; then
    echo "usage: $0 normal|users|ultra <new absolute directory>" >&2
    exit 2
fi
variant=$1
case "$variant" in normal|users|ultra) ;; *) exit 2 ;; esac
case "$2" in /*) ;; *) echo 'Output must be an absolute path' >&2; exit 2 ;; esac
out=$(realpath -m "$2")
[ ! -e "$out" ] && [ ! -L "$2" ]
repo=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
patch="$repo/integrations/harness-reconciled"
base=d264f8950f6640da68fdd940dcb182090ea32d6a
git -C "$repo" cat-file -e "$base^{commit}"
mkdir -m 700 -- "$out"
# Archive the pinned public tree; local untracked config and user data are excluded.
git -C "$repo" archive -o "$out/source.tar" "$base"
tar -xf "$out/source.tar" -C "$out"
rm -- "$out/source.tar"
export GIT_CEILING_DIRECTORIES="$(dirname -- "$out")"
git -C "$out" apply --check "$patch/$variant.patch"
git -C "$out" apply "$patch/$variant.patch"
if [ "$variant" != ultra ]; then
    git -C "$out" apply --check "$patch/build-inputs.patch"
    git -C "$out" apply "$patch/build-inputs.patch"
fi
printf '%s\n' "Exported $variant review source from $base to $out"
