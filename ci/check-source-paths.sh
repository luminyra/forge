#!/bin/sh
set -eu

# Verify manifest source paths when this is run from the complete Luminyra
# workspace. A reusable workflow normally checks out one service repository
# plus the generator repository, so a partial checkout is intentionally
# reported as skipped instead of being treated as a missing contract.
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
workspace=${SDK_GENERATOR_WORKSPACE_ROOT:-$(CDPATH= cd -- "$root/.." && pwd)}

services='atoll beacon bell berth coffer crate lark mast murmur parley pier till ward weir'
expected=14
present=0
for service in $services; do
    if [ -d "$workspace/$service" ]; then
        present=$((present + 1))
    fi
done

if [ "$present" -ne "$expected" ]; then
    echo "SDK source path check skipped: complete service workspace is not present ($present/$expected)"
    exit 0
fi

(cd "$root" && GOWORK=off go run ./ci/check-sources "$root/manifests" "$workspace")
