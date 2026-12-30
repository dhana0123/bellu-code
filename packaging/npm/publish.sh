#!/usr/bin/env sh
# Publishes the npm packages built by build.py: the per-system packages first, then the launcher,
# so @belluai/cli never points at versions that are not on the registry yet.
#
#   sh packaging/npm/publish.sh <version> <out-dir>
set -eu
version="$1"
out="$2"
tag=latest
case "$version" in *-*) tag=next ;; esac
for d in "$out"/cli-*; do
  (cd "$d" && npm publish --access public --tag "$tag")
done
(cd "$out/cli" && npm publish --access public --tag "$tag")
