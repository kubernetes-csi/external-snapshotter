#!/bin/bash

# Copyright 2018 The Kubernetes Authors.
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

SCRIPT_ROOT=$(unset CDPATH && cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "${SCRIPT_ROOT}"

# Use the generator selected by client/go.mod, not a workspace or tag override.
export GOWORK=off
unset KUBE_CODEGEN_TAG
# Prow may set -mod=vendor for the root module, but client has no vendor tree.
export GOFLAGS=
export GOBIN="${SCRIPT_ROOT}/../bin/codegen"
CODEGEN_ROOT=$(go list -find -f '{{.Dir}}' k8s.io/code-generator)
# shellcheck source=/dev/null
source "${CODEGEN_ROOT}/kube_codegen.sh"

kube::codegen::gen_helpers \
    --boilerplate "${SCRIPT_ROOT}/hack/boilerplate.go.txt" \
    "${SCRIPT_ROOT}/apis"

kube::codegen::gen_client \
    --output-dir "${SCRIPT_ROOT}" \
    --output-pkg "github.com/kubernetes-csi/external-snapshotter/client/v8" \
    --boilerplate "${SCRIPT_ROOT}/hack/boilerplate.go.txt" \
    --with-watch \
    "${SCRIPT_ROOT}/apis"
