#!/bin/sh
set -eu

# Read-only check for the shared language generator and its service copies.
# The check accepts a full Luminyra workspace, a .github checkout, or a
# standalone Forge checkout. A standalone checkout has no canonical language
# generator and is therefore reported as a deliberate skip.

generator_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
workspace_root=${FORGE_WORKSPACE_ROOT:-}
clients_root=${FORGE_CLIENTS_ROOT:-}
canonical=
service_root=

# FORGE_CLIENTS_ROOT is the explicit integration point for reusable workflows.
# It must point at a directory containing generate.mjs.
if test -n "$clients_root"; then
  canonical="$clients_root/generate.mjs"
  if test -n "$workspace_root"; then
    service_root="$workspace_root"
  fi
# This layout is used when Forge is checked out below the .github repository.
elif test -f "$generator_dir/../clients/generate.mjs"; then
  canonical="$generator_dir/../clients/generate.mjs"
  service_root=$(CDPATH= cd -- "$generator_dir/../../" && pwd)
# This is the normal local Luminyra workspace layout.
elif test -f "$generator_dir/../.github/clients/generate.mjs"; then
  canonical="$generator_dir/../.github/clients/generate.mjs"
  service_root=${workspace_root:-$(CDPATH= cd -- "$generator_dir/.." && pwd)}
elif test -n "$workspace_root" && test -f "$workspace_root/.github/clients/generate.mjs"; then
  canonical="$workspace_root/.github/clients/generate.mjs"
  service_root="$workspace_root"
fi

if test -z "$canonical" || ! test -f "$canonical"; then
  echo "language generator check skipped: canonical generator is not present in this Forge checkout"
  exit 0
fi

fail() {
  echo "language generator check failed: $*" >&2
  exit 1
}

command -v node >/dev/null 2>&1 || fail "node is required"

check_text() {
  file=$1
  needle=$2
  grep -F "$needle" "$file" >/dev/null 2>&1 || fail "$file is missing: $needle"
}

check_generator() {
  file=$1
  test -f "$file" || fail "missing generator: $file"
  node --check "$file" >/dev/null
  check_text "$file" "const clients = new URL('../../', import.meta.url)"
  check_text "$file" "const outputRoot = process.env.SDK_OUTPUT_DIR"
  check_text "$file" "const protos = new URL('../api/proto/', clients)"
  check_text "$file" "new URL('rpc.json', clients)"
  check_text "$file" "new URL('runtime/' + file, import.meta.url)"
  check_text "$file" "const path = new URL(file, outputRoot)"
}

check_generator "$canonical"

# An explicit clients root validates only the canonical generator unless a
# workspace root is supplied as well. This keeps reusable Forge CI independent
# from the set of service repositories checked out by its caller.
if test -z "$service_root"; then
  echo "language generator check passed: canonical only (service repositories are not in this checkout)"
  exit 0
fi

services='atoll beacon bell berth coffer crate lark mast murmur till ward weir'
present=0
for service in $services; do
  test -d "$service_root/$service" && present=$((present + 1))
done
if test "$present" -eq 0; then
  echo "language generator check passed: canonical only (service repositories are not in this checkout)"
  exit 0
fi
test "$present" -eq 12 || fail "expected all 12 standard service repositories, found $present"
for service in $services; do
  file="$service_root/$service/clients/typescript/tool/generate.mjs"
  check_generator "$file"
  cmp -s "$canonical" "$file" || fail "$file differs from $canonical"
done

echo "language generator check passed: canonical + 12 service copies"
