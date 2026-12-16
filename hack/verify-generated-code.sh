#!/usr/bin/env bash

# Copyright 2026 The Kubernetes Authors.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

set -o errexit
set -o nounset
set -o pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."

changes=$(git status --porcelain -- client)
if [[ -n "${changes}" ]]; then
    echo "Code generation checks HEAD. Commit or stash changes under client/ first:" >&2
    echo "${changes}" >&2
    exit 1
fi

# Only the client module is needed. Keep Git checks scoped to that subtree.
worktree=$(mktemp -d -t verify-codegen.XXXXXX)
# client-gen and Go must agree on the module path when TMPDIR is a symlink.
worktree=$(cd "${worktree}" && pwd -P)
git worktree add --quiet --detach --no-checkout "${worktree}" HEAD
trap 'git worktree remove --force "${worktree}"' EXIT
git -C "${worktree}" restore --source=HEAD --staged --worktree -- client

# Prow may set -mod=vendor for the root module, but client has no vendor tree.
GOFLAGS='' "${worktree}/client/hack/update-generated-code.sh"

changes=$(git -C "${worktree}" status --porcelain -- client)
if [[ -n "${changes}" ]]; then
    echo "Generated client code is out of date. Run ./client/hack/update-generated-code.sh and go mod vendor." >&2
    echo "${changes}" >&2
    git -C "${worktree}" diff HEAD -- client
    exit 1
fi
