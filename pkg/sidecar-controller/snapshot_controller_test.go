/*
Copyright 2019 The Kubernetes Authors.
Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at
    http://www.apache.org/licenses/LICENSE-2.0
Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package sidecar_controller

import (
	"errors"
	"fmt"
	"testing"

	crdv1 "github.com/kubernetes-csi/external-snapshotter/client/v8/apis/volumesnapshot/v1"
	"github.com/kubernetes-csi/external-snapshotter/v8/pkg/utils"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/cache"
)

var deletionPolicy = crdv1.VolumeSnapshotContentDelete

func storeVersion(t *testing.T, prefix string, c cache.Store, version string, expectedReturn bool) {
	content := newContent("contentName", "snapuid1-1", "snap1-1", "sid1-1", classGold, "", "pv-handle-1-1", deletionPolicy, nil, nil, false, nil)
	content.ResourceVersion = version
	ret, err := utils.StoreObjectUpdate(c, content, "content")
	if err != nil {
		t.Errorf("%s: expected storeObjectUpdate to succeed, got: %v", prefix, err)
	}
	if expectedReturn != ret {
		t.Errorf("%s: expected storeObjectUpdate to return %v, got: %v", prefix, expectedReturn, ret)
	}

	// find the stored version

	contentObj, found, err := c.GetByKey("contentName")
	if err != nil {
		t.Errorf("expected content 'contentName' in the cache, got error instead: %v", err)
	}
	if !found {
		t.Errorf("expected content 'contentName' in the cache but it was not found")
	}
	content, ok := contentObj.(*crdv1.VolumeSnapshotContent)
	if !ok {
		t.Errorf("expected content in the cache, got different object instead: %#v", contentObj)
	}

	if ret {
		if content.ResourceVersion != version {
			t.Errorf("expected content with version %s in the cache, got %s instead", version, content.ResourceVersion)
		}
	} else {
		if content.ResourceVersion == version {
			t.Errorf("expected content with version other than %s in the cache, got %s instead", version, content.ResourceVersion)
		}
	}
}

// TestControllerCache tests func storeObjectUpdate()
func TestControllerCache(t *testing.T) {
	// Cache under test
	c := cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc)

	// Store new PV
	storeVersion(t, "Step1", c, "1", true)
	// Store the same PV
	storeVersion(t, "Step2", c, "1", true)
	// Store newer PV
	storeVersion(t, "Step3", c, "2", true)
	// Store older PV - simulating old "PV updated" event or periodic sync with
	// old data
	storeVersion(t, "Step4", c, "1", false)
	// Store newer PV - test integer parsing ("2" > "10" as string,
	// while 2 < 10 as integers)
	storeVersion(t, "Step5", c, "10", true)
}

func TestControllerCacheParsingError(t *testing.T) {
	c := cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc)
	// There must be something in the cache to compare with
	storeVersion(t, "Step1", c, "1", true)
	content := newContent("contentName", "snapuid1-1", "snap1-1", "sid1-1", classGold, "", "pv-handle-1-1", deletionPolicy, nil, nil, false, nil)
	content.ResourceVersion = "xxx"
	_, err := utils.StoreObjectUpdate(c, content, "content")
	if err == nil {
		t.Errorf("Expected parsing error, got nil instead")
	}
}

// TestShouldDelete tests logic for deleting VolumeSnapshotContent objects.
func TestShouldDelete(t *testing.T) {
	// Use an empty controller, since there's no struct
	// state we need to use in this test.
	ctrl := &csiSnapshotSideCarController{}

	tests := []struct {
		name           string
		expectedReturn bool
		content        *crdv1.VolumeSnapshotContent
	}{
		{
			name:           "DeletionTimeStamp is nil",
			expectedReturn: false,
			content:        newContent("test-content", "snap-uuid", "snapName", "desiredHandle", "default", "desiredHandle", "volHandle", crdv1.VolumeSnapshotContentDelete, nil, &defaultSize, false, nil),
		},
		{
			name:           "Content is not bound",
			expectedReturn: true,
			content:        newContent("test-content-not-bound", "", "", "snapshotHandle", "", "", "", crdv1.VolumeSnapshotContentDelete, nil, &defaultSize, false, &timeNowMetav1),
		},
		{
			name:           "AnnVolumeSnapshotBeingDeleted annotation is set. ",
			expectedReturn: true,
			// DeletionTime means that annotation is set, and being bound means the other cases are skipped.
			content: newContent("test-content", "snap-uuid", "snapName", "desiredHandle", "default", "desiredHandle", "volHandle", crdv1.VolumeSnapshotContentDelete, nil, &defaultSize, false, &timeNowMetav1),
		},
		{
			name:           "If no other cases match, then should not delete",
			expectedReturn: false,
			// Use an object that does not conform to newContent's logic in order to skip the conditionals inside shouldDelete
			content: &crdv1.VolumeSnapshotContent{
				ObjectMeta: metav1.ObjectMeta{
					Name:              "test-content",
					DeletionTimestamp: &timeNowMetav1,
				},
			},
		},
	}

	for _, test := range tests {
		result := ctrl.shouldDelete(test.content)

		if result != test.expectedReturn {
			t.Errorf("Got %t but expected %t for test: %s", result, test.expectedReturn, test.name)
		}

	}
}

func TestErrorStatusMessage(t *testing.T) {
	// createError mimics what createSnapshotWrapper returns for the error err
	// returned by the snapshotter.
	createError := func(err error) error {
		wrapped := fmt.Errorf("failed to take snapshot of the volume vol-1: %q", err)
		return markCreateError(wrapped, err, isCSIFinalError(unwrapCreateRPCError(err)))
	}
	rpcError := func(err error) error {
		return &utils.CreateRPCError{Err: err}
	}

	tests := []struct {
		name     string
		err      error
		expected string
	}{
		{
			name:     "final CSI error",
			err:      createError(rpcError(status.Error(codes.InvalidArgument, "bad parameter"))),
			expected: `[Final] Failed to create snapshot: failed to take snapshot of the volume vol-1: "rpc error: code = InvalidArgument desc = bad parameter"`,
		},
		{
			name:     "timeout is not final",
			err:      createError(rpcError(status.Error(codes.DeadlineExceeded, "context deadline exceeded"))),
			expected: `[NonFinal] Failed to create snapshot: failed to take snapshot of the volume vol-1: "rpc error: code = DeadlineExceeded desc = context deadline exceeded"`,
		},
		{
			name:     "aborted is not final",
			err:      createError(rpcError(status.Error(codes.Aborted, "operation pending"))),
			expected: `[NonFinal] Failed to create snapshot: failed to take snapshot of the volume vol-1: "rpc error: code = Aborted desc = operation pending"`,
		},
		{
			name:     "non-gRPC error from the create RPC is not final",
			err:      createError(rpcError(errors.New("connection not ready"))),
			expected: `[NonFinal] Failed to create snapshot: failed to take snapshot of the volume vol-1: "connection not ready"`,
		},
		{
			name:     "wrapped create error keeps the marker",
			err:      fmt.Errorf("wrapped: %w", createError(rpcError(status.Error(codes.Internal, "boom")))),
			expected: `[Final] Failed to create snapshot: wrapped: failed to take snapshot of the volume vol-1: "rpc error: code = Internal desc = boom"`,
		},
		{
			// For example the driver name lookup failing before the RPC is
			// sent. It must not be reported as final even though it is an
			// Internal gRPC error, an earlier call may still be in progress.
			name:     "gRPC error from before the create RPC has no marker",
			err:      createError(status.Error(codes.Internal, "failed to get driver name")),
			expected: `Failed to create snapshot: failed to take snapshot of the volume vol-1: "rpc error: code = Internal desc = failed to get driver name"`,
		},
		{
			name:     "error unrelated to the CSI create call has no marker",
			err:      errors.New("failed to get input parameters"),
			expected: "Failed to create snapshot: failed to get input parameters",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := errorStatusMessage("Failed to create snapshot", test.err)
			if got != test.expected {
				t.Errorf("expected message %q, got %q", test.expected, got)
			}
		})
	}
}

func TestUnwrapCreateRPCError(t *testing.T) {
	inner := status.Error(codes.DeadlineExceeded, "timeout")
	if got := unwrapCreateRPCError(&utils.CreateRPCError{Err: inner}); got != inner {
		t.Errorf("expected the wrapped error to be returned, got %v", got)
	}
	plain := errors.New("plain")
	if got := unwrapCreateRPCError(plain); got != plain {
		t.Errorf("expected the error itself to be returned, got %v", got)
	}
}
