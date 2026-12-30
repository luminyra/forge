#!/bin/sh
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
golden=$root/golden/backend-matrix.txt
tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT

(cd "$root" && GOWORK=off go run ./ci/check-drift "$root/manifests" "$root/backends.yaml" >"$tmp")

if [ ! -f "$golden" ]; then
    echo "missing backend matrix golden file: $golden" >&2
    exit 1
fi
if ! cmp -s "$tmp" "$golden"; then
    echo "SDK backend matrix drift detected" >&2
    diff -u "$golden" "$tmp" >&2 || true
    exit 1
fi

echo "SDK backend matrix drift check passed"
