#!/usr/bin/env bash
set -euo pipefail

generator_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
mode="${1:-}"
if [[ -n "$mode" && "$mode" != "--strict" ]]; then
  echo "usage: $0 [--strict]" >&2
  exit 2
fi
(
  cd "$generator_dir"
  GOWORK=off go run ./ci/probe-tools tool-versions.yaml ${mode:+"$mode"}
)
