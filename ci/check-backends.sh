#!/bin/sh
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
catalog=$root/backends.yaml
manifest_dir=$root/manifests

test -s "$catalog"
test -s "$root/tool-versions.yaml"

(
  cd "$root"
  GOWORK=off go run ./ci/check-backends "$catalog" "$manifest_dir"
)
