# Scripts User Guide

This README documents:

* What update-crd.sh and update-generated-code.sh do
* When and how to use them
* The CRD CEL rules test suite

## update-generated-code.sh

Run these commands from the repository root. If you're upgrading `k8s.io/code-generator`, first update the client module (replace `vX.Y.Z` with the desired version):

```bash
(cd client && go get k8s.io/code-generator@vX.Y.Z && go mod tidy)
```

After changing API types under `client/apis/` or updating the generator, regenerate the clientset, informers, listers and deepcopy functions, then refresh the vendored copy:

```bash
./client/hack/update-generated-code.sh
go mod vendor
```

The script uses the [code-generator](https://github.com/kubernetes/code-generator) version selected by `client/go.mod` and installs the generators in `bin/codegen/`. No separate checkout is needed. The first run may require network access to download dependencies.

A complete run reports all four stages. For example:

```text
Generating deepcopy code for 4 targets
Generating client code for 4 targets
Generating lister code for 4 targets
Generating informer code for 4 targets
```

Commit both the generated files in `client/` and the updated copy in `vendor/`. Then run `make test-codegen` to verify the generated client at `HEAD` in a temporary Git worktree. `make test` runs this check and `make test-vendor-client`, which verifies the vendored copy.

## update-crd.sh

NOTE: We need to keep both v1beta1 and v1 snapshot APIs but set served and storage version of v1beta1 to false. Please copy back the v1beta1 manifest back to the files as this script will remove it.

This is the script to update CRD yaml files under /client/config/crd/ based on types.go file.

Make sure to run this script after making changes to /client/apis.

Follow these steps to update the CRD:

* Run ./hack/update-crd.sh from client directory, new yaml files should have been created under ./config/crd/

* Add api-approved.kubernetes.io annotation value in all yaml files in the metadata section with the PR where the API is approved by the API reviewers. Refer to https://github.com/kubernetes/enhancements/pull/1111 for details about this annotation.

* Update the restoreSize property to string in snapshot.storage.k8s.io_volumesnapshots.yaml

The generated yaml file contains restoreSize property anyOf as described below: 
 
```bash
            restoreSize:
              anyOf:
              - type: integer
              - type: string
              description: restoreSize represents the complete size of the snapshot
                in bytes. In dynamic snapshot creation case, this field will be filled
                in with the "size_bytes" value returned from CSI "CreateSnapshotRequest"
                gRPC call. For a pre-existing snapshot, this field will be filled
                with the "size_bytes" value returned from the CSI "ListSnapshots"
                gRPC call if the driver supports it. When restoring a volume from
                this snapshot, the size of the volume MUST NOT be smaller than the
                restoreSize if it is specified, otherwise the restoration will fail.
                If not specified, it indicates that the size is unknown.
```

Update the restoreSize property to use type string only:

```bash
   
            restoreSize:
              type: string
              description: restoreSize represents the complete size of the snapshot
                in bytes. In dynamic snapshot creation case, this field will be filled
                in with the "size_bytes" value returned from CSI "CreateSnapshotRequest"
                gRPC call. For a pre-existing snapshot, this field will be filled
                with the "size_bytes" value returned from the CSI "ListSnapshots"
                gRPC call if the driver supports it. When restoring a volume from
                this snapshot, the size of the volume MUST NOT be smaller than the
                restoreSize if it is specified, otherwise the restoration will fail.
                If not specified, it indicates that the size is unknown.

```

## Test suite

The `test-suite` directory contains several test cases that are useful to
validate if the CEL rules that are included in the CRD definitions
are correctly working.

### Prerequisites

- Kubectl access to a cluster with the installed CRDs
- Kubernetes >= 1.30

### How to use it

```
  ./hack/run-cel-tests.sh

  SUCCESS: 108
  FAILURES: 0
```

Adding the `-v` option to `run-cel-tests.sh` will show the output of each
test case.
