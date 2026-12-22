package sidecar_controller

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/container-storage-interface/spec/lib/go/csi"
	groupsnapshotv1 "github.com/kubernetes-csi/external-snapshotter/client/v8/apis/volumegroupsnapshot/v1"
	v1 "github.com/kubernetes-csi/external-snapshotter/client/v8/apis/volumesnapshot/v1"
	"github.com/kubernetes-csi/external-snapshotter/client/v8/clientset/versioned/fake"
	groupsnapshotlisters "github.com/kubernetes-csi/external-snapshotter/client/v8/listers/volumegroupsnapshot/v1"
	"github.com/kubernetes-csi/external-snapshotter/v8/pkg/utils"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/record"
)

type fakeContentLister struct {
}

func (f *fakeContentLister) List(selector labels.Selector) (ret []*v1.VolumeSnapshotContent, err error) {
	return nil, nil
}
func (f *fakeContentLister) Get(name string) (*v1.VolumeSnapshotContent, error) {
	return &v1.VolumeSnapshotContent{}, nil
}

func TestDeleteCSIGroupSnapshotOperation(t *testing.T) {
	ctrl := &csiSnapshotSideCarController{
		contentLister: &fakeContentLister{},
		handler:       &csiHandler{},
		eventRecorder: &record.FakeRecorder{},
	}

	defer func() {
		if r := recover(); r != nil {
			t.Errorf("deleteCSIGroupSnapshotOperation() panicked with: %v", r)
		}
	}()
	err := ctrl.deleteCSIGroupSnapshotOperation(nil)
	if err == nil {
		t.Errorf("expected deleteCSIGroupSnapshotOperation to return error when groupsnapshotContent is nil: %v", err)
	}
	gsc := groupsnapshotv1.VolumeGroupSnapshotContent{
		Status: &groupsnapshotv1.VolumeGroupSnapshotContentStatus{
			VolumeSnapshotInfoList: []groupsnapshotv1.VolumeSnapshotInfo{
				{
					VolumeHandle:   "test-pv",
					SnapshotHandle: "test-vsc",
				},
			},
		},
	}
	err = ctrl.deleteCSIGroupSnapshotOperation(&gsc)
	if err == nil {
		t.Errorf("expected deleteCSIGroupSnapshotOperation to return error when groupsnapshotContent is empty: %v", err)
	}
}

// fakeGroupSnapshotHandler implements Handler for group snapshot tests.
type fakeGroupSnapshotHandler struct {
	createGroupSnapshotResult func() (driverName, groupSnapshotID string, snapshots []*csi.Snapshot, timestamp time.Time, readyToUse bool, err error)
	createGroupSnapshotErr    error
	getGroupSnapshotStatusErr error
	getGroupSnapshotStatus    func() (readyToUse bool, creationTime time.Time, err error)
	deleteGroupSnapshotErr    error
	deletedGroupSnapshotCalls [][]string
}

func (f *fakeGroupSnapshotHandler) CreateSnapshot(_ *v1.VolumeSnapshotContent, _, _ map[string]string, _ *csi.TopologyRequirement) (string, string, time.Time, int64, bool, []*csi.Topology, error) {
	return "", "", time.Time{}, 0, false, nil, errors.NewServiceUnavailable("not implemented")
}
func (f *fakeGroupSnapshotHandler) DeleteSnapshot(_ *v1.VolumeSnapshotContent, _ map[string]string) error {
	return errors.NewServiceUnavailable("not implemented")
}
func (f *fakeGroupSnapshotHandler) GetSnapshotStatus(_ *v1.VolumeSnapshotContent, _ map[string]string) (bool, time.Time, int64, string, error) {
	return false, time.Time{}, 0, "", errors.NewServiceUnavailable("not implemented")
}
func (f *fakeGroupSnapshotHandler) CreateGroupSnapshot(_ *groupsnapshotv1.VolumeGroupSnapshotContent, _ map[string]string, _ map[string]string) (string, string, []*csi.Snapshot, time.Time, bool, error) {
	if f.createGroupSnapshotErr != nil {
		return "", "", nil, time.Time{}, false, f.createGroupSnapshotErr
	}
	if f.createGroupSnapshotResult != nil {
		return f.createGroupSnapshotResult()
	}
	return "driver", "group-id", nil, time.Now(), true, nil
}
func (f *fakeGroupSnapshotHandler) GetGroupSnapshotStatus(_ *groupsnapshotv1.VolumeGroupSnapshotContent, _ []string, _ map[string]string) (bool, time.Time, error) {
	if f.getGroupSnapshotStatusErr != nil {
		return false, time.Time{}, f.getGroupSnapshotStatusErr
	}
	if f.getGroupSnapshotStatus != nil {
		return f.getGroupSnapshotStatus()
	}
	return true, time.Now(), nil
}
func (f *fakeGroupSnapshotHandler) DeleteGroupSnapshot(_ *groupsnapshotv1.VolumeGroupSnapshotContent, snapshotIDs []string, _ map[string]string) error {
	f.deletedGroupSnapshotCalls = append(f.deletedGroupSnapshotCalls, snapshotIDs)
	return f.deleteGroupSnapshotErr
}

// TestCreateGroupSnapshotErrorPath tests createGroupSnapshot when createGroupSnapshotWrapper returns error.
func TestCreateGroupSnapshotErrorPath(t *testing.T) {
	content := newGroupSnapshotContent(
		"create-err", "uid", "snap", testNamespace,
		"", "class-a", []string{"vol-1"},
		v1.VolumeSnapshotContentDelete, nil, false, nil,
	)
	classIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	_ = classIndexer.Add(newVolumeGroupSnapshotClass("class-a", mockDriverName))
	client := fake.NewSimpleClientset(content)
	store := cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc)
	ctrl := &csiSnapshotSideCarController{
		clientset:                 client,
		contentStore:              cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc),
		groupSnapshotContentStore: store,
		groupSnapshotClassLister:  groupsnapshotlisters.NewVolumeGroupSnapshotClassLister(classIndexer),
		handler:                   &fakeGroupSnapshotHandler{createGroupSnapshotErr: fmt.Errorf("csi create failed")},
		eventRecorder:             record.NewFakeRecorder(10),
	}

	requeue, err := ctrl.createGroupSnapshot(content)
	if err == nil {
		t.Error("createGroupSnapshot expected error when handler returns error")
	}
	if !requeue {
		t.Error("expected requeue when createGroupSnapshotWrapper returns error")
	}
	// Error path should call updateGroupSnapshotContentErrorStatusWithEvent
	updated, _ := client.GroupsnapshotV1().VolumeGroupSnapshotContents().Get(context.Background(), "create-err", metav1.GetOptions{})
	if updated.Status == nil || updated.Status.Error == nil {
		t.Error("expected error status to be set on content after createGroupSnapshot failure")
	}
}

// TestCheckandUpdateGroupSnapshotContentStatusErrorPath tests checkandUpdateGroupSnapshotContentStatus when operation fails.
func TestCheckandUpdateGroupSnapshotContentStatusErrorPath(t *testing.T) {
	content := newGroupSnapshotContentWithHandles(
		"check-err", "uid", "snap", testNamespace,
		"group-h", []string{"snap-1"}, "class-a",
		v1.VolumeSnapshotContentDelete, nil, false, nil,
	)
	classIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	_ = classIndexer.Add(newVolumeGroupSnapshotClass("class-a", mockDriverName))
	client := fake.NewSimpleClientset(content)
	store := cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc)
	ctrl := &csiSnapshotSideCarController{
		clientset:                 client,
		contentStore:              cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc),
		groupSnapshotContentStore: store,
		groupSnapshotClassLister:  groupsnapshotlisters.NewVolumeGroupSnapshotClassLister(classIndexer),
		handler:                   &fakeGroupSnapshotHandler{getGroupSnapshotStatusErr: fmt.Errorf("get status failed")},
		eventRecorder:             record.NewFakeRecorder(10),
	}

	requeue, err := ctrl.checkandUpdateGroupSnapshotContentStatus(content)
	if err == nil {
		t.Error("checkandUpdateGroupSnapshotContentStatus expected error when GetGroupSnapshotStatus fails")
	}
	if !requeue {
		t.Error("expected requeue when GetGroupSnapshotStatus fails")
	}
	updated, _ := client.GroupsnapshotV1().VolumeGroupSnapshotContents().Get(context.Background(), "check-err", metav1.GetOptions{})
	if updated.Status == nil || updated.Status.Error == nil {
		t.Error("expected error status to be set after checkandUpdateGroupSnapshotContentStatus failure")
	}
}

// TestDeleteCSIGroupSnapshotOperationSuccess tests the success path: DeleteGroupSnapshot succeeds,
// clearGroupSnapshotContentStatus, then updateGroupSnapshotContentInInformerCache.
func TestDeleteCSIGroupSnapshotOperationSuccess(t *testing.T) {
	content := newGroupSnapshotContent(
		"delete-ok", "uid", "snap", testNamespace,
		"group-h", "class-a", []string{"vol-1"},
		v1.VolumeSnapshotContentDelete, nil, true, &timeNowMetav1,
	)
	content.Status = &groupsnapshotv1.VolumeGroupSnapshotContentStatus{
		VolumeGroupSnapshotHandle: ptrString("group-handle-1"),
		VolumeSnapshotInfoList: []groupsnapshotv1.VolumeSnapshotInfo{
			{VolumeHandle: "vol-1", SnapshotHandle: "snap-1"},
		},
	}
	metav1.SetMetaDataAnnotation(&content.ObjectMeta, utils.AnnVolumeGroupSnapshotBeingDeleted, "yes")
	client := fake.NewSimpleClientset(content)
	store := cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc)
	_ = store.Add(content)
	classIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	_ = classIndexer.Add(newVolumeGroupSnapshotClass("class-a", mockDriverName))
	ctrl := &csiSnapshotSideCarController{
		clientset:                 client,
		groupSnapshotContentStore: store,
		groupSnapshotClassLister:  groupsnapshotlisters.NewVolumeGroupSnapshotClassLister(classIndexer),
		handler:                   &fakeGroupSnapshotHandler{}, // DeleteGroupSnapshot returns nil
		eventRecorder:             record.NewFakeRecorder(10),
	}
	err := ctrl.deleteCSIGroupSnapshotOperation(content)
	if err != nil {
		t.Fatalf("deleteCSIGroupSnapshotOperation failed: %v", err)
	}
	updated, _ := client.GroupsnapshotV1().VolumeGroupSnapshotContents().Get(context.Background(), "delete-ok", metav1.GetOptions{})
	if updated.Status != nil && updated.Status.VolumeGroupSnapshotHandle != nil {
		t.Error("expected VolumeGroupSnapshotHandle to be cleared after successful delete")
	}
}

// TestDeleteCSIGroupSnapshotOperationResyncError tests that an error from the
// re-sync triggered after the group snapshot handle is cleared is propagated to
// the caller, so that the worker requeues and retries the remaining cleanup
// (finalizer removal) instead of forgetting the key until the next resync.
func TestDeleteCSIGroupSnapshotOperationResyncError(t *testing.T) {
	content := newGroupSnapshotContent(
		"delete-resync-err", "uid", "snap", testNamespace,
		"group-h", "class-a", []string{"vol-1"},
		v1.VolumeSnapshotContentDelete, nil, true, &timeNowMetav1,
	)
	content.Status = &groupsnapshotv1.VolumeGroupSnapshotContentStatus{
		VolumeGroupSnapshotHandle: ptrString("group-handle-1"),
		VolumeSnapshotInfoList: []groupsnapshotv1.VolumeSnapshotInfo{
			{VolumeHandle: "vol-1", SnapshotHandle: "snap-1"},
		},
	}
	client := fake.NewSimpleClientset(content)
	// Let clearGroupSnapshotContentStatus (UpdateStatus) succeed, but fail the
	// patch that removes the finalizer during the re-sync.
	client.PrependReactor("patch", "volumegroupsnapshotcontents",
		func(action k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, errors.NewInternalError(fmt.Errorf("patch failed"))
		})
	store := cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc)
	_ = store.Add(content)
	classIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	_ = classIndexer.Add(newVolumeGroupSnapshotClass("class-a", mockDriverName))
	ctrl := &csiSnapshotSideCarController{
		clientset:                 client,
		groupSnapshotContentStore: store,
		groupSnapshotClassLister:  groupsnapshotlisters.NewVolumeGroupSnapshotClassLister(classIndexer),
		handler:                   &fakeGroupSnapshotHandler{}, // DeleteGroupSnapshot returns nil
		eventRecorder:             record.NewFakeRecorder(10),
	}

	err := ctrl.deleteCSIGroupSnapshotOperation(content)
	if err == nil {
		t.Fatal("expected deleteCSIGroupSnapshotOperation to propagate the error from the triggered re-sync")
	}

	// The handle must still have been cleared: the group snapshot really is gone
	// from the storage system, only the finalizer removal failed.
	updated, _ := client.GroupsnapshotV1().VolumeGroupSnapshotContents().Get(context.Background(), "delete-resync-err", metav1.GetOptions{})
	if updated.Status != nil && updated.Status.VolumeGroupSnapshotHandle != nil {
		t.Error("expected VolumeGroupSnapshotHandle to be cleared even when the re-sync fails")
	}
}

// TestUpdateGroupSnapshotContentStatusExistingStatus tests updateGroupSnapshotContentStatus when Status already exists.
func TestUpdateGroupSnapshotContentStatusExistingStatus(t *testing.T) {
	content := newGroupSnapshotContent(
		"update-existing", "uid", "snap", testNamespace,
		"", "class-a", []string{"vol-1"},
		v1.VolumeSnapshotContentDelete, nil, false, nil,
	)
	content.Status = &groupsnapshotv1.VolumeGroupSnapshotContentStatus{
		VolumeGroupSnapshotHandle: ptrString("old-handle"),
		ReadyToUse:                ptr(false),
		CreationTime:              &metav1.Time{Time: metav1.Now().Time},
	}
	client := fake.NewSimpleClientset(content)
	ctrl := &csiSnapshotSideCarController{clientset: client}
	handle := "new-handle"
	ready := true
	created := metav1.NewTime(metav1.Now().Time)
	snapList := []*csi.Snapshot{
		{SnapshotId: "snap-1", SourceVolumeId: "vol-1", SizeBytes: 1024, ReadyToUse: true},
	}
	got, err := ctrl.updateGroupSnapshotContentStatus(content, handle, ready, created, snapList)
	if err != nil {
		t.Fatalf("updateGroupSnapshotContentStatus failed: %v", err)
	}
	if got.Status == nil || len(got.Status.VolumeSnapshotInfoList) == 0 {
		t.Error("expected VolumeSnapshotInfoList to be set when snapshotList provided")
	}
}

// TestUpdateGroupSnapshotContentStatusNoUpdate tests when nothing changes (updated=false).
func TestUpdateGroupSnapshotContentStatusNoUpdate(t *testing.T) {
	handle := "same-handle"
	ready := true
	created := metav1.NewTime(metav1.Now().Time)
	content := newGroupSnapshotContent(
		"no-update", "uid", "snap", testNamespace,
		"", "class-a", []string{"vol-1"},
		v1.VolumeSnapshotContentDelete, nil, false, nil,
	)
	content.Status = &groupsnapshotv1.VolumeGroupSnapshotContentStatus{
		VolumeGroupSnapshotHandle: &handle,
		ReadyToUse:                &ready,
		CreationTime:              &created,
	}
	client := fake.NewSimpleClientset(content)
	ctrl := &csiSnapshotSideCarController{clientset: client}
	got, err := ctrl.updateGroupSnapshotContentStatus(content, handle, ready, created, nil)
	if err != nil {
		t.Fatalf("updateGroupSnapshotContentStatus failed: %v", err)
	}
	if got != content && (got.Status == nil || got.Status.VolumeGroupSnapshotHandle == nil) {
		t.Error("expected same object when no update needed")
	}
	for _, action := range client.Actions() {
		if action.GetVerb() == "update" && action.GetSubresource() == "status" {
			t.Errorf("expected no update when the driver returns no snapshots, got %v", action)
		}
	}
}

// TestCheckandUpdateGroupSnapshotContentStatusOperationSuccess tests GroupSnapshotHandles path when GetGroupSnapshotStatus succeeds.
func TestCheckandUpdateGroupSnapshotContentStatusOperationSuccess(t *testing.T) {
	content := newGroupSnapshotContentWithHandles(
		"check-ok", "uid", "snap", testNamespace,
		"group-h", []string{"snap-1"}, "", // no class so no credentials path
		v1.VolumeSnapshotContentDelete, nil, false, nil,
	)
	content.Spec.VolumeGroupSnapshotClassName = nil
	client := fake.NewSimpleClientset(content)
	store := cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc)
	ctrl := &csiSnapshotSideCarController{
		clientset:                 client,
		groupSnapshotContentStore: store,
		handler:                   &fakeGroupSnapshotHandler{}, // GetGroupSnapshotStatus returns (true, time.Now(), nil)
		eventRecorder:             record.NewFakeRecorder(10),
	}
	got, err := ctrl.checkandUpdateGroupSnapshotContentStatusOperation(content)
	if err != nil {
		t.Fatalf("checkandUpdateGroupSnapshotContentStatusOperation failed: %v", err)
	}
	if got.Status == nil || got.Status.VolumeGroupSnapshotHandle == nil {
		t.Error("expected status to be updated with group snapshot handle")
	}
}

// TestCheckandUpdateGroupSnapshotContentStatusSuccess tests the outer function success path (store update).
func TestCheckandUpdateGroupSnapshotContentStatusSuccess(t *testing.T) {
	content := newGroupSnapshotContentWithHandles(
		"check-status-ok", "uid", "snap", testNamespace,
		"group-h", []string{"snap-1"}, "",
		v1.VolumeSnapshotContentDelete, nil, false, nil,
	)
	content.Spec.VolumeGroupSnapshotClassName = nil
	client := fake.NewSimpleClientset(content)
	store := cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc)
	ctrl := &csiSnapshotSideCarController{
		clientset:                 client,
		groupSnapshotContentStore: store,
		handler:                   &fakeGroupSnapshotHandler{},
		eventRecorder:             record.NewFakeRecorder(10),
	}
	requeue, err := ctrl.checkandUpdateGroupSnapshotContentStatus(content)
	if err != nil {
		t.Fatalf("checkandUpdateGroupSnapshotContentStatus failed: %v", err)
	}
	if requeue {
		t.Error("expected no requeue when the group snapshot became ready to use")
	}
	_, found, _ := store.GetByKey("check-status-ok")
	if !found {
		t.Error("expected content to be in store after successful checkandUpdate")
	}
}

// TestCheckandUpdateGroupSnapshotContentStatusNotReadyRequeues verifies that a
// successful GetGroupSnapshotStatus reporting readyToUse=false asks for a
// rate-limited requeue instead of being forgotten until the next resync.
func TestCheckandUpdateGroupSnapshotContentStatusNotReadyRequeues(t *testing.T) {
	content := newGroupSnapshotContentWithHandles(
		"check-status-not-ready", "uid", "snap", testNamespace,
		"group-h", []string{"snap-1"}, "",
		v1.VolumeSnapshotContentDelete, nil, false, nil,
	)
	content.Spec.VolumeGroupSnapshotClassName = nil
	client := fake.NewSimpleClientset(content)
	store := cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc)
	ctrl := &csiSnapshotSideCarController{
		clientset:                 client,
		groupSnapshotContentStore: store,
		handler: &fakeGroupSnapshotHandler{
			getGroupSnapshotStatus: func() (bool, time.Time, error) {
				return false, time.Now(), nil
			},
		},
		eventRecorder: record.NewFakeRecorder(10),
	}
	requeue, err := ctrl.checkandUpdateGroupSnapshotContentStatus(content)
	if err != nil {
		t.Fatalf("checkandUpdateGroupSnapshotContentStatus failed: %v", err)
	}
	if !requeue {
		t.Error("expected requeue when the group snapshot is not ready to use yet")
	}
}

// TestCreateGroupSnapshotWrapperSuccess tests full success path: setAnn, CreateGroupSnapshot, updateStatus, removeAnn.
func TestCreateGroupSnapshotWrapperSuccess(t *testing.T) {
	content := newGroupSnapshotContent(
		"wrapper-ok", "uid", "snap", testNamespace,
		"", "class-a", []string{"vol-1"},
		v1.VolumeSnapshotContentDelete, nil, false, nil,
	)
	class := newVolumeGroupSnapshotClass("class-a", mockDriverName)
	class.Parameters = nil
	classIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	_ = classIndexer.Add(class)
	client := fake.NewSimpleClientset(content)
	contentStore := cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc)
	groupStore := cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc)
	ctrl := &csiSnapshotSideCarController{
		clientset:                 client,
		contentStore:              contentStore,
		groupSnapshotContentStore: groupStore,
		groupSnapshotClassLister:  groupsnapshotlisters.NewVolumeGroupSnapshotClassLister(classIndexer),
		handler:                   &fakeGroupSnapshotHandler{},
		eventRecorder:             record.NewFakeRecorder(10),
		extraCreateMetadata:       true,
	}
	got, err := ctrl.createGroupSnapshotWrapper(content)
	if err != nil {
		t.Fatalf("createGroupSnapshotWrapper failed: %v", err)
	}
	if got.Status == nil || got.Status.VolumeGroupSnapshotHandle == nil {
		t.Error("expected status to be set after successful create")
	}
	if metav1.HasAnnotation(got.ObjectMeta, utils.AnnVolumeGroupSnapshotBeingCreated) {
		t.Error("expected AnnVolumeGroupSnapshotBeingCreated to be removed after success")
	}
}

// TestCreateGroupSnapshotWrapperFinalError tests that on a final CSI error the annotation is removed.
func TestCreateGroupSnapshotWrapperFinalError(t *testing.T) {
	content := newGroupSnapshotContent(
		"wrapper-final-err", "uid", "snap", testNamespace,
		"", "class-a", []string{"vol-1"},
		v1.VolumeSnapshotContentDelete, nil, false, nil,
	)
	class := newVolumeGroupSnapshotClass("class-a", mockDriverName)
	class.Parameters = nil
	classIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	_ = classIndexer.Add(class)
	client := fake.NewSimpleClientset(content)
	contentStore := cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc)
	groupStore := cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc)
	ctrl := &csiSnapshotSideCarController{
		clientset:                 client,
		contentStore:              contentStore,
		groupSnapshotContentStore: groupStore,
		groupSnapshotClassLister:  groupsnapshotlisters.NewVolumeGroupSnapshotClassLister(classIndexer),
		handler:                   &fakeGroupSnapshotHandler{createGroupSnapshotErr: status.Error(codes.InvalidArgument, "invalid request")},
		eventRecorder:             record.NewFakeRecorder(10),
	}
	_, err := ctrl.createGroupSnapshotWrapper(content)
	if err == nil {
		t.Fatal("expected createGroupSnapshotWrapper to fail")
	}
	updated, _ := client.GroupsnapshotV1().VolumeGroupSnapshotContents().Get(context.Background(), "wrapper-final-err", metav1.GetOptions{})
	if metav1.HasAnnotation(updated.ObjectMeta, utils.AnnVolumeGroupSnapshotBeingCreated) {
		t.Error("expected AnnVolumeGroupSnapshotBeingCreated to be removed on final error")
	}
}

// TestCreateGroupSnapshotSuccess tests createGroupSnapshot when wrapper succeeds.
func TestCreateGroupSnapshotSuccess(t *testing.T) {
	content := newGroupSnapshotContent(
		"create-ok", "uid", "snap", testNamespace,
		"", "class-a", []string{"vol-1"},
		v1.VolumeSnapshotContentDelete, nil, false, nil,
	)
	class := newVolumeGroupSnapshotClass("class-a", mockDriverName)
	class.Parameters = nil
	classIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	_ = classIndexer.Add(class)
	client := fake.NewSimpleClientset(content)
	contentStore := cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc)
	groupStore := cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc)
	ctrl := &csiSnapshotSideCarController{
		clientset:                 client,
		contentStore:              contentStore,
		groupSnapshotContentStore: groupStore,
		groupSnapshotClassLister:  groupsnapshotlisters.NewVolumeGroupSnapshotClassLister(classIndexer),
		handler:                   &fakeGroupSnapshotHandler{},
		eventRecorder:             record.NewFakeRecorder(10),
	}
	requeue, err := ctrl.createGroupSnapshot(content)
	if err != nil {
		t.Fatalf("createGroupSnapshot failed: %v", err)
	}
	if requeue {
		t.Error("expected no requeue when the group snapshot is created ready to use")
	}
}

// TestCreateGroupSnapshotNotReadyRequeues verifies that a successful
// CreateGroupSnapshot returning readyToUse=false asks for a rate-limited requeue,
// so that readiness is not delayed until the next informer resync.
func TestCreateGroupSnapshotNotReadyRequeues(t *testing.T) {
	content := newGroupSnapshotContent(
		"create-not-ready", "uid", "snap", testNamespace,
		"", "class-a", []string{"vol-1"},
		v1.VolumeSnapshotContentDelete, nil, false, nil,
	)
	class := newVolumeGroupSnapshotClass("class-a", mockDriverName)
	class.Parameters = nil
	classIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	_ = classIndexer.Add(class)
	client := fake.NewSimpleClientset(content)
	ctrl := &csiSnapshotSideCarController{
		clientset:                 client,
		contentStore:              cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc),
		groupSnapshotContentStore: cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc),
		groupSnapshotClassLister:  groupsnapshotlisters.NewVolumeGroupSnapshotClassLister(classIndexer),
		handler: &fakeGroupSnapshotHandler{
			createGroupSnapshotResult: func() (string, string, []*csi.Snapshot, time.Time, bool, error) {
				return "driver", "group-id", nil, time.Now(), false, nil
			},
		},
		eventRecorder: record.NewFakeRecorder(10),
	}
	requeue, err := ctrl.createGroupSnapshot(content)
	if err != nil {
		t.Fatalf("createGroupSnapshot failed: %v", err)
	}
	if !requeue {
		t.Error("expected requeue when CreateGroupSnapshot succeeds with readyToUse=false")
	}
}

// TestSyncGroupSnapshotContentDeleteWithoutMemberSnapshots verifies that deleting a
// VolumeGroupSnapshotContent whose VolumeGroupSnapshotHandle is set but has no recorded
// member snapshots proceeds to DeleteGroupSnapshot and removes the finalizer if the
// driver succeeds, or surfaces the failure via an event and keeps the handle/finalizer.
func TestSyncGroupSnapshotContentDeleteWithoutMemberSnapshots(t *testing.T) {
	newIncompleteContent := func(name string) *groupsnapshotv1.VolumeGroupSnapshotContent {
		content := newGroupSnapshotContent(
			name, "uid", "snap", testNamespace,
			"", "class-a", []string{"vol-1"},
			v1.VolumeSnapshotContentDelete, nil, true, &timeNowMetav1,
		)
		ready := false
		content.Status = &groupsnapshotv1.VolumeGroupSnapshotContentStatus{
			VolumeGroupSnapshotHandle: ptrString("group-handle-empty"),
			ReadyToUse:                &ready,
		}
		metav1.SetMetaDataAnnotation(&content.ObjectMeta, utils.AnnVolumeGroupSnapshotBeingDeleted, "yes")
		return content
	}

	t.Run("driver tolerates empty snapshotIDs", func(t *testing.T) {
		content := newIncompleteContent("delete-no-members-ok")
		client := fake.NewSimpleClientset(content)
		store := cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc)
		_ = store.Add(content)
		classIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
		_ = classIndexer.Add(newVolumeGroupSnapshotClass("class-a", mockDriverName))
		fakeHandler := &fakeGroupSnapshotHandler{}
		ctrl := &csiSnapshotSideCarController{
			clientset:                 client,
			groupSnapshotContentStore: store,
			groupSnapshotClassLister:  groupsnapshotlisters.NewVolumeGroupSnapshotClassLister(classIndexer),
			handler:                   fakeHandler,
			eventRecorder:             record.NewFakeRecorder(10),
		}

		requeue, err := ctrl.syncGroupSnapshotContent(content)
		if err != nil {
			t.Fatalf("expected syncGroupSnapshotContent to succeed, got: %v", err)
		}
		if requeue {
			t.Error("expected requeue=false after successful group snapshot deletion")
		}
		if len(fakeHandler.deletedGroupSnapshotCalls) != 1 || len(fakeHandler.deletedGroupSnapshotCalls[0]) != 0 {
			t.Errorf("expected single DeleteGroupSnapshot call with empty snapshotIDs, got %v", fakeHandler.deletedGroupSnapshotCalls)
		}

		updated, getErr := client.GroupsnapshotV1().VolumeGroupSnapshotContents().Get(context.Background(), "delete-no-members-ok", metav1.GetOptions{})
		if getErr != nil {
			t.Fatalf("failed to get updated content: %v", getErr)
		}
		if updated.Status != nil && updated.Status.VolumeGroupSnapshotHandle != nil {
			t.Errorf("expected VolumeGroupSnapshotHandle to be cleared, got %q", *updated.Status.VolumeGroupSnapshotHandle)
		}
		if slices.Contains(updated.ObjectMeta.Finalizers, utils.VolumeGroupSnapshotContentFinalizer) {
			t.Error("expected VolumeGroupSnapshotContentFinalizer to be removed after deletion")
		}
	})

	t.Run("driver rejects empty snapshotIDs and reports event", func(t *testing.T) {
		content := newIncompleteContent("delete-no-members-err")
		client := fake.NewSimpleClientset(content)
		store := cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc)
		_ = store.Add(content)
		classIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
		_ = classIndexer.Add(newVolumeGroupSnapshotClass("class-a", mockDriverName))
		recorder := record.NewFakeRecorder(10)
		driverErr := status.Error(codes.InvalidArgument, "snapshot_ids must not be empty")
		ctrl := &csiSnapshotSideCarController{
			clientset:                 client,
			groupSnapshotContentStore: store,
			groupSnapshotClassLister:  groupsnapshotlisters.NewVolumeGroupSnapshotClassLister(classIndexer),
			handler:                   &fakeGroupSnapshotHandler{deleteGroupSnapshotErr: driverErr},
			eventRecorder:             recorder,
		}

		requeue, err := ctrl.syncGroupSnapshotContent(content)
		if err == nil || !strings.Contains(err.Error(), "snapshot_ids must not be empty") {
			t.Fatalf("expected driver error to propagate, got: %v", err)
		}
		if !requeue {
			t.Error("expected requeue=true when driver rejects deletion")
		}

		select {
		case event := <-recorder.Events:
			if !strings.Contains(event, "GroupSnapshotDeleteError") || !strings.Contains(event, "snapshot_ids must not be empty") {
				t.Errorf("unexpected event recorded: %q", event)
			}
		default:
			t.Fatal("expected a Warning GroupSnapshotDeleteError event to be recorded")
		}

		updated, getErr := client.GroupsnapshotV1().VolumeGroupSnapshotContents().Get(context.Background(), "delete-no-members-err", metav1.GetOptions{})
		if getErr != nil {
			t.Fatalf("failed to get content: %v", getErr)
		}
		if updated.Status == nil || updated.Status.VolumeGroupSnapshotHandle == nil {
			t.Error("expected VolumeGroupSnapshotHandle to remain set after failed deletion")
		}
		if !slices.Contains(updated.ObjectMeta.Finalizers, utils.VolumeGroupSnapshotContentFinalizer) {
			t.Error("expected VolumeGroupSnapshotContentFinalizer to remain after failed deletion")
		}
	})
}
