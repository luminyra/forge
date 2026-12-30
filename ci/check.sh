#!/usr/bin/env bash
set -euo pipefail

# This check is intentionally read-only. It validates the manifest model and
# plan without invoking any language SDK generator or rewriting service output.
# The language-generator check is read-only and skips standalone Forge checkouts.
generator_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
manifest_dir="$generator_dir/manifests"
schema="$generator_dir/schemas/manifest.schema.json"

command -v go >/dev/null || { echo "::error::go is required" >&2; exit 1; }
command -v python3 >/dev/null || { echo "::error::python3 is required" >&2; exit 1; }

python3 - "$schema" <<'PY'
import json
import sys
from pathlib import Path

schema_path = Path(sys.argv[1])
with schema_path.open(encoding="utf-8") as stream:
    schema = json.load(stream)
if schema.get("type") != "object" or not isinstance(schema.get("properties"), dict):
    raise SystemExit(f"invalid manifest schema: {schema_path}")
required = {"service", "contract", "transports", "targets"}
missing = required - set(schema.get("required", []))
if missing:
    raise SystemExit(f"manifest schema is missing required fields: {sorted(missing)}")
print(f"manifest schema OK: {schema_path}")
PY

# Catalog and golden-matrix checks are read-only. Tool probing is informational
# by default because an execution runner may intentionally omit OpenAPI CLI.
"$generator_dir/ci/check-backends.sh"
"$generator_dir/ci/check-drift.sh"
"$generator_dir/ci/probe-tools.sh"
"$generator_dir/ci/check-source-paths.sh"
"$generator_dir/ci/check-language-generators.sh"

before_bell=""
bell_generated="$PWD/api/gen/go"
if [[ -d "$bell_generated" ]]; then
  before_bell="$(mktemp)"
  trap '[[ -z "${before_bell:-}" ]] || rm -f "$before_bell"' EXIT
  find "$bell_generated" -type f -print0 | sort -z | xargs -0 shasum > "$before_bell"
fi

plan_one="$(mktemp)"
plan_two="$(mktemp)"
trap 'rm -f "$plan_one" "$plan_two"; [[ -z "${before_bell:-}" ]] || rm -f "$before_bell"' EXIT

(cd "$generator_dir" && GOWORK=off go test ./...)
(cd "$generator_dir" && GOWORK=off go run ./cmd/luminyra-forge -manifest-dir "$manifest_dir" -json > "$plan_one")
(cd "$generator_dir" && GOWORK=off go run ./cmd/luminyra-forge -manifest-dir "$manifest_dir" -json > "$plan_two")
cmp -s "$plan_one" "$plan_two" || {
  echo "::error::SDK generation plan is not deterministic" >&2
  diff -u "$plan_one" "$plan_two" >&2 || true
  exit 1
}

python3 - "$plan_one" <<'PY'
import json
import sys

expected = ["atoll", "beacon", "bell", "berth", "coffer", "crate", "lark", "mast", "murmur", "parley", "pier", "till", "ward", "weir"]
with open(sys.argv[1], encoding="utf-8") as stream:
    plan = json.load(stream)
services = [item.get("service") for item in plan]
if services != expected:
    raise SystemExit(f"unexpected SDK plan services/order: {services!r}")
print(f"SDK plan OK: {len(plan)} services in stable order")
PY

if [[ -n "$before_bell" ]]; then
  after_bell="$(mktemp)"
  trap 'rm -f "$plan_one" "$plan_two" "$after_bell"; [[ -z "${before_bell:-}" ]] || rm -f "$before_bell"' EXIT
  find "$bell_generated" -type f -print0 | sort -z | xargs -0 shasum > "$after_bell"
  cmp -s "$before_bell" "$after_bell" || {
    echo "::error::Bell api/gen/go changed while checking the SDK plan" >&2
    exit 1
  }
  # GitHub Actions has a checkout here, while tug's isolated sync intentionally
  # omits .git metadata. The checksum comparison above remains authoritative in
  # either context, and this diff adds the normal checkout's path-level guard.
  if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    git diff --exit-code -- "$bell_generated"
  else
    echo "Git metadata not present, checksum-only Bell artifact check"
  fi
  echo "Bell api/gen/go unchanged"
else
  echo "Bell api/gen/go not present in this checkout, skipping artifact check"
fi

# Public-method drift is enabled in the monorepo checkout. A per-service sparse
# checkout may not contain all fourteen repositories, so it keeps the normal
# plan check and leaves this opt-in command for the full workspace.
if [[ "${FORGE_CHECK_DRIFT:-0}" == "1" ]]; then
  (cd "$generator_dir" && GOWORK=off go run ./cmd/luminyra-forge check-drift \
    -manifest-dir "$manifest_dir" -workspace-root "${FORGE_WORKSPACE_ROOT:-$generator_dir/..}")
fi
