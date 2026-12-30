#!/bin/sh
set -eu

# Read-only check for the shared TypeScript generator and its service copies.
# This is intended for a full Luminyra workspace checkout. It does not invoke
# the generator, install dependencies, or write any generated SDK artifacts.

generator_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
workspace_root=${SDK_GENERATOR_WORKSPACE_ROOT:-$(CDPATH= cd -- "$generator_dir/../.." && pwd)}
# The reusable workflow checks out the .github repository itself, while local
# monorepo checks see .github below the workspace root. Resolve both layouts.
if test -f "$generator_dir/../clients/generate.mjs"; then
  canonical="$generator_dir/../clients/generate.mjs"
  service_root=$(CDPATH= cd -- "$generator_dir/../../" && pwd)
elif test -f "$workspace_root/.github/clients/generate.mjs"; then
  canonical="$workspace_root/.github/clients/generate.mjs"
  service_root="$workspace_root"
else
  echo "language generator check failed: missing canonical generator" >&2
  exit 1
fi
services='atoll beacon bell berth coffer crate lark mast murmur till ward weir'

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
