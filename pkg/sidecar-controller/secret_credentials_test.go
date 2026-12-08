/*
Copyright 2026 The Kubernetes Authors.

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
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/container-storage-interface/spec/lib/go/csi"
	"github.com/kubernetes-csi/csi-lib-utils/secretcache"
	groupsnapshotv1 "github.com/kubernetes-csi/external-snapshotter/client/v8/apis/volumegroupsnapshot/v1"
	crdv1 "github.com/kubernetes-csi/external-snapshotter/client/v8/apis/volumesnapshot/v1"
	"github.com/kubernetes-csi/external-snapshotter/client/v8/clientset/versioned/fake"
	informers "github.com/kubernetes-csi/external-snapshotter/client/v8/informers/externalversions"
	"github.com/kubernetes-csi/external-snapshotter/v8/pkg/utils"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	kubefake "k8s.io/client-go/kubernetes/fake"
	core "k8s.io/client-go/testing"
	"k8s.io/client-go/tools/record"
	"k8s.io/client-go/util/workqueue"
)

// newTestSecretCache returns the cache the controller needs. ttl 0 disables caching.
func newTestSecretCache(client kubernetes.Interface, ttl time.Duration) *secretcache.Cache {
	c, err := secretcache.New(context.Background(), client, ttl, 10)
	if err != nil {
		panic(err)
	}
	return c
}

// recordingDriver records the value of the Secret key "foo" of every call and fails each call with err.
type recordingDriver struct {
	seen []string
	err  error
}

func (d *recordingDriver) record(secrets map[string]string) error {
	d.seen = append(d.seen, secrets["foo"])
	return d.err
}

func (d *recordingDriver) CreateSnapshot(_ context.Context, _, _ string, _, secrets map[string]string, _ *csi.TopologyRequirement) (string, string, time.Time, int64, bool, []*csi.Topology, error) {
	return "", "", time.Time{}, 0, false, nil, d.record(secrets)
}

func (d *recordingDriver) DeleteSnapshot(_ context.Context, _ string, secrets map[string]string) error {
	return d.record(secrets)
}

func (d *recordingDriver) GetSnapshotStatus(_ context.Context, _ string, secrets map[string]string) (bool, time.Time, int64, string, error) {
	return false, time.Time{}, 0, "", d.record(secrets)
}

func (d *recordingDriver) CreateGroupSnapshot(_ context.Context, _ string, _ []string, _, secrets map[string]string) (string, string, []*csi.Snapshot, time.Time, bool, error) {
	return "", "", nil, time.Time{}, false, d.record(secrets)
}

func (d *recordingDriver) DeleteGroupSnapshot(_ context.Context, _ string, _ []string, secrets map[string]string) error {
	return d.record(secrets)
}

func (d *recordingDriver) GetGroupSnapshotStatus(_ context.Context, _ string, _ []string, secrets map[string]string) (bool, time.Time, error) {
	return false, time.Time{}, d.record(secrets)
}

func testSecret(value string) *v1.Secret {
	return &v1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "secret", Namespace: "default"},
		Data:       map[string][]byte{"foo": []byte(value)},
	}
}

func annotated(name, nameKey, namespaceKey string) metav1.ObjectMeta {
	return metav1.ObjectMeta{Name: name, Annotations: map[string]string{nameKey: "secret", namespaceKey: "default"}}
}

func snapshotContent() *crdv1.VolumeSnapshotContent {
	return &crdv1.VolumeSnapshotContent{
		ObjectMeta: annotated("content", utils.AnnDeletionSecretRefName, utils.AnnDeletionSecretRefNamespace),
		Spec:       crdv1.VolumeSnapshotContentSpec{VolumeSnapshotRef: v1.ObjectReference{UID: "uid", Name: "snap", Namespace: "default"}},
	}
}

func groupContent() *groupsnapshotv1.VolumeGroupSnapshotContent {
	return &groupsnapshotv1.VolumeGroupSnapshotContent{
		ObjectMeta: annotated("groupcontent", utils.AnnDeletionGroupSecretRefName, utils.AnnDeletionGroupSecretRefNamespace),
		Spec:       groupsnapshotv1.VolumeGroupSnapshotContentSpec{VolumeGroupSnapshotRef: v1.ObjectReference{UID: "uid", Name: "group", Namespace: "default"}},
	}
}

// secretOperations has one entry for every way a Secret reaches the CSI driver.
var secretOperations = map[string]func(ctrl *csiSnapshotSideCarController, client *fake.Clientset) error{
	"CreateSnapshot": func(ctrl *csiSnapshotSideCarController, client *fake.Clientset) error {
		c := snapshotContent()
		c.Spec.VolumeSnapshotClassName, c.Spec.Source.VolumeHandle = new("class"), new("volume")
		if err := client.Tracker().Add(c.DeepCopy()); err != nil {
			client.ClearActions() // already added by the first call
		}
		_, err := ctrl.createSnapshotWrapper(c)
		return err
	},
	"DeleteSnapshot": func(ctrl *csiSnapshotSideCarController, _ *fake.Clientset) error {
		c := snapshotContent()
		c.Status = &crdv1.VolumeSnapshotContentStatus{SnapshotHandle: new("handle")}
		_, err := ctrl.deleteCSISnapshotOperation(c)
		return err
	},
	"ListSnapshots with class secret": func(ctrl *csiSnapshotSideCarController, _ *fake.Clientset) error {
		c := snapshotContent()
		c.Annotations = nil
		c.Spec.VolumeSnapshotClassName, c.Spec.Source.SnapshotHandle = new("class"), new("handle")
		_, err := ctrl.checkandUpdateContentStatusOperation(c)
		return err
	},
	"ListSnapshots of group member": func(ctrl *csiSnapshotSideCarController, _ *fake.Clientset) error {
		c := snapshotContent()
		c.Status = &crdv1.VolumeSnapshotContentStatus{SnapshotHandle: new("handle"), VolumeGroupSnapshotHandle: new("group")}
		_, err := ctrl.checkandUpdateContentStatusOperation(c)
		return err
	},
	"CreateVolumeGroupSnapshot": func(ctrl *csiSnapshotSideCarController, client *fake.Clientset) error {
		c := groupContent()
		c.Spec.VolumeGroupSnapshotClassName, c.Spec.Source.VolumeHandles = new("class"), []string{"volume"}
		if err := client.Tracker().Add(c.DeepCopy()); err != nil {
			client.ClearActions() // already added by the first call
		}
		_, err := ctrl.createGroupSnapshotWrapper(c)
		return err
	},
	"DeleteVolumeGroupSnapshot": func(ctrl *csiSnapshotSideCarController, _ *fake.Clientset) error {
		c := groupContent()
		c.Status = &groupsnapshotv1.VolumeGroupSnapshotContentStatus{
			VolumeGroupSnapshotHandle: new("group"),
			VolumeSnapshotInfoList:    []groupsnapshotv1.VolumeSnapshotInfo{{SnapshotHandle: "handle"}},
		}
		return ctrl.deleteCSIGroupSnapshotOperation(c)
	},
	"GetVolumeGroupSnapshot": func(ctrl *csiSnapshotSideCarController, _ *fake.Clientset) error {
		c := groupContent()
		c.Annotations = nil
		c.Spec.VolumeGroupSnapshotClassName = new("class")
		c.Spec.Source.GroupSnapshotHandles = &groupsnapshotv1.GroupSnapshotHandles{VolumeGroupSnapshotHandle: "group", VolumeSnapshotHandles: []string{"handle"}}
		_, err := ctrl.checkandUpdateGroupSnapshotContentStatusOperation(c)
		return err
	},
}

type secretTestEnv struct {
	ctrl       *csiSnapshotSideCarController
	client     *fake.Clientset
	kubeClient *kubefake.Clientset
	driver     *recordingDriver
	reads      atomic.Int32
}

func newSecretTestEnv(t *testing.T, ttl time.Duration) *secretTestEnv {
	e := &secretTestEnv{client: fake.NewSimpleClientset(), kubeClient: kubefake.NewSimpleClientset(testSecret("old")), driver: &recordingDriver{}}
	e.kubeClient.PrependReactor("get", "secrets", func(core.Action) (bool, runtime.Object, error) {
		e.reads.Add(1)
		return false, nil, nil
	})
	factory := informers.NewSharedInformerFactory(e.client, 0)
	classes := factory.Snapshot().V1().VolumeSnapshotClasses()
	groupClasses := factory.Groupsnapshot().V1().VolumeGroupSnapshotClasses()
	e.ctrl = NewCSISnapshotSideCarController(e.client, e.kubeClient, mockDriverName,
		factory.Snapshot().V1().VolumeSnapshotContents(), classes, e.driver, e.driver,
		time.Second, 0, "snapshot", -1, "groupsnapshot", -1, false, false,
		workqueue.NewTypedItemExponentialFailureRateLimiter[string](time.Millisecond, time.Second),
		true, factory.Groupsnapshot().V1().VolumeGroupSnapshotContents(), groupClasses,
		workqueue.NewTypedItemExponentialFailureRateLimiter[string](time.Millisecond, time.Second),
		newTestSecretCache(e.kubeClient, ttl))
	e.ctrl.eventRecorder = record.NewFakeRecorder(100)

	if err := classes.Informer().GetStore().Add(&crdv1.VolumeSnapshotClass{
		ObjectMeta: metav1.ObjectMeta{Name: "class"},
		Driver:     mockDriverName,
		Parameters: map[string]string{utils.PrefixedSnapshotterListSecretNameKey: "secret", utils.PrefixedSnapshotterListSecretNamespaceKey: "default"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := groupClasses.Informer().GetStore().Add(&groupsnapshotv1.VolumeGroupSnapshotClass{
		ObjectMeta: metav1.ObjectMeta{Name: "class"},
		Driver:     mockDriverName,
		Parameters: map[string]string{utils.PrefixedGroupSnapshotterGetSecretNameKey: "secret", utils.PrefixedGroupSnapshotterGetSecretNamespaceKey: "default"},
	}); err != nil {
		t.Fatal(err)
	}
	return e
}

// callTwice runs the operation, rotates the Secret and runs it again.
func (e *secretTestEnv) callTwice(t *testing.T, operation string) {
	t.Helper()
	for i := range 2 {
		if err := secretOperations[operation](e.ctrl, e.client); err == nil {
			t.Fatalf("call %d: expected the driver error", i)
		}
		if i == 0 {
			if _, err := e.kubeClient.CoreV1().Secrets("default").Update(context.Background(), testSecret("new"), metav1.UpdateOptions{}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestSecretCredentials(t *testing.T) {
	for operation := range secretOperations {
		for code, refused := range map[codes.Code]bool{
			codes.Unauthenticated:  true,
			codes.PermissionDenied: true,
			codes.Internal:         false,
			codes.InvalidArgument:  false,
			codes.Unavailable:      false,
		} {
			t.Run(operation+"/"+code.String(), func(t *testing.T) {
				e := newSecretTestEnv(t, time.Hour)
				e.driver.err = status.Error(code, "no")
				e.callTwice(t, operation)
				want, wantReads := []string{"old", "old"}, int32(1)
				if refused {
					want, wantReads = []string{"old", "new"}, 2
				}
				if !slices.Equal(e.driver.seen, want) || e.reads.Load() != wantReads {
					t.Errorf("driver saw %v with %d reads, want %v with %d", e.driver.seen, e.reads.Load(), want, wantReads)
				}
			})
		}
		t.Run(operation+"/cache off", func(t *testing.T) {
			e := newSecretTestEnv(t, 0)
			e.driver.err = status.Error(codes.Internal, "no")
			e.callTwice(t, operation)
			if want := []string{"old", "new"}; !slices.Equal(e.driver.seen, want) || e.reads.Load() != 2 {
				t.Errorf("driver saw %v with %d reads, want %v with 2", e.driver.seen, e.reads.Load(), want)
			}
		})
	}
}

// Content without the deletion Secret annotations has nothing to read or invalidate.
func TestRefusedWithoutSecret(t *testing.T) {
	e := newSecretTestEnv(t, time.Hour)
	e.driver.err = status.Error(codes.Unauthenticated, "no")
	c := snapshotContent()
	c.Annotations = nil
	c.Status = &crdv1.VolumeSnapshotContentStatus{SnapshotHandle: new("handle")}
	if _, err := e.ctrl.deleteCSISnapshotOperation(c); err == nil {
		t.Fatal("expected the driver error")
	}
	if !slices.Equal(e.driver.seen, []string{""}) || e.reads.Load() != 0 {
		t.Errorf("driver saw %v with %d reads", e.driver.seen, e.reads.Load())
	}
}
