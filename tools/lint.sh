#!/usr/bin/env bash
# Runs the pinned golangci-lint from the workspace so it can read the module
# cache and type-check the project.
set -euo pipefail

tool="$(realpath "$1")"
shift
cd "${BUILD_WORKSPACE_DIRECTORY:?run this with bazel run //:lint}"

exec "$tool" run ./... "$@"
