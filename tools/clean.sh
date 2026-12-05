#!/usr/bin/env bash
# Removes untracked build output and downloaded tools. Use `bazel clean` for
# Bazel's own output.
set -euo pipefail

cd "${BUILD_WORKSPACE_DIRECTORY:?run this with bazel run //:clean}"
git clean -fdx -- build .mygo 'resources/darwin-*' 'resources/linux-*' 'resources/windows-*'
