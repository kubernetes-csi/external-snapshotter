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
	"context"
	"errors"
	"fmt"
	"testing"

	crdv1 "github.com/kubernetes-csi/external-snapshotter/client/v8/apis/volumesnapshot/v1"
	"github.com/kubernetes-csi/external-snapshotter/client/v8/clientset/versioned/fake"
	"github.com/kubernetes-csi/external-snapshotter/v8/pkg/utils"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/record"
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

func TestCreateErrorCode(t *testing.T) {
	// createError mimics what createSnapshotWrapper returns for the error err
	// returned by the snapshotter.
	createError := func(err error) error {
		return newCreateError(fmt.Errorf("failed to take snapshot of the volume vol-1: %q", err), err)
	}
	rpcError := func(err error) error {
		return &utils.CreateRPCError{Err: err}
	}
	code := func(c string) *string {
		return &c
	}

	tests := []struct {
		name            string
		err             error
		expectedCode    *string
		expectedMessage string
	}{
		{
			name:            "final CSI error",
			err:             createError(rpcError(status.Error(codes.InvalidArgument, "bad parameter"))),
			expectedCode:    code("InvalidArgument"),
			expectedMessage: `failed to take snapshot of the volume vol-1: "rpc error: code = InvalidArgument desc = bad parameter"`,
		},
		{
			name:            "timeout",
			err:             createError(rpcError(status.Error(codes.DeadlineExceeded, "context deadline exceeded"))),
			expectedCode:    code("DeadlineExceeded"),
			expectedMessage: `failed to take snapshot of the volume vol-1: "rpc error: code = DeadlineExceeded desc = context deadline exceeded"`,
		},
		{
			name:            "wrapped create error keeps the code",
			err:             fmt.Errorf("wrapped: %w", createError(rpcError(status.Error(codes.Aborted, "operation pending")))),
			expectedCode:    code("Aborted"),
			expectedMessage: `wrapped: failed to take snapshot of the volume vol-1: "rpc error: code = Aborted desc = operation pending"`,
		},
		{
			name:            "non-gRPC error from the create RPC has no code",
			err:             createError(rpcError(errors.New("connection not ready"))),
			expectedMessage: `failed to take snapshot of the volume vol-1: "connection not ready"`,
		},
		{
			// For example the driver name lookup failing before the RPC is
			// sent. Its code says nothing about the outcome of the create call.
			name:            "gRPC error from before the create RPC has no code",
			err:             createError(status.Error(codes.Internal, "failed to get driver name")),
			expectedMessage: `failed to take snapshot of the volume vol-1: "rpc error: code = Internal desc = failed to get driver name"`,
		},
		{
			name:            "error unrelated to the CSI create call has no code",
			err:             errors.New("failed to get input parameters"),
			expectedMessage: "failed to get input parameters",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.err.Error(); got != test.expectedMessage {
				t.Errorf("expected message %q, got %q", test.expectedMessage, got)
			}
			got := createErrorCode(test.err)
			if !sameErrorCode(got, test.expectedCode) {
				t.Errorf("expected error code %s, got %s", formatCode(test.expectedCode), formatCode(got))
			}
		})
	}
}

func formatCode(c *string) string {
	if c == nil {
		return "<nil>"
	}
	return *c
}

func TestUpdateContentErrorStatusWithEvent(t *testing.T) {
	deadlineExceeded := codes.DeadlineExceeded.String()
	internal := codes.Internal.String()

	content := newContent("content-1", "snapuid-1", "snap-1", "", classGold, "", "pv-handle-1", deletionPolicy, nil, nil, false, nil)
	content.Status = nil
	client := fake.NewSimpleClientset(content)
	recorder := record.NewFakeRecorder(10)
	ctrl := &csiSnapshotSideCarController{
		clientset:     client,
		contentStore:  cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc),
		eventRecorder: recorder,
	}

	get := func() *crdv1.VolumeSnapshotContent {
		t.Helper()
		c, err := client.SnapshotV1().VolumeSnapshotContents().Get(context.Background(), content.Name, metav1.GetOptions{})
		if err != nil {
			t.Fatalf("failed to get content: %v", err)
		}
		return c
	}
	update := func(c *crdv1.VolumeSnapshotContent, message string, code *string) *crdv1.VolumeSnapshotContent {
		t.Helper()
		if err := ctrl.updateContentErrorStatusWithEvent(c, v1.EventTypeWarning, "SnapshotCreationFailed", message, code); err != nil {
			t.Fatalf("updateContentErrorStatusWithEvent failed: %v", err)
		}
		return get()
	}
	check := func(c *crdv1.VolumeSnapshotContent, message string, code *string) {
		t.Helper()
		if c.Status == nil || c.Status.Error == nil || c.Status.Error.Message == nil || *c.Status.Error.Message != message {
			t.Fatalf("expected error message %q, got status %+v", message, c.Status)
		}
		if !sameErrorCode(c.Status.Error.ErrorCode, code) {
			t.Errorf("expected error code %s, got %s", formatCode(code), formatCode(c.Status.Error.ErrorCode))
		}
	}

	// The status is initialized with the error code.
	updated := update(content, "timeout", &deadlineExceeded)
	check(updated, "timeout", &deadlineExceeded)
	events := len(recorder.Events)

	// The same message and code is not written again.
	updated = update(updated, "timeout", &deadlineExceeded)
	if len(recorder.Events) != events {
		t.Errorf("expected no new event for the same error, got %d events instead of %d", len(recorder.Events), events)
	}

	// The same message with a different code is written.
	updated = update(updated, "timeout", &internal)
	check(updated, "timeout", &internal)

	// An error without a code clears the code.
	updated = update(updated, "failed to get input parameters", nil)
	check(updated, "failed to get input parameters", nil)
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
