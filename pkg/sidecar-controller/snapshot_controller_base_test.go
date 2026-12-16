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
	"testing"

	crdv1 "github.com/kubernetes-csi/external-snapshotter/client/v8/apis/volumesnapshot/v1"
	snapshotlisters "github.com/kubernetes-csi/external-snapshotter/client/v8/listers/volumesnapshot/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/cache"
)

// A sidecar write (for example removing the being-created annotation after
// CreateSnapshot succeeded) is stored in contentStore right away, but the
// informer may not have delivered it yet. The informer event for that write is
// dropped by ShouldEnqueueContentChange because the sidecar made the change
// itself, so if syncContentByKey drops the key too, nothing will ever look at
// the content again (for example to process its deletionTimestamp).
// syncContentByKey must therefore ask for a requeue when the informer is
// behind the sidecar's own store.
func TestSyncContentByKeyRequeuesWhenInformerIsBehindOwnWrite(t *testing.T) {
	const driverName = "test.csi.k8s.io"
	volumeHandle := "vol-1"

	newContent := func(resourceVersion string) *crdv1.VolumeSnapshotContent {
		return &crdv1.VolumeSnapshotContent{
			ObjectMeta: metav1.ObjectMeta{Name: "content-1", ResourceVersion: resourceVersion},
			Spec: crdv1.VolumeSnapshotContentSpec{
				Driver: driverName,
				Source: crdv1.VolumeSnapshotContentSource{VolumeHandle: &volumeHandle},
			},
		}
	}

	indexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	// The informer still has the older version...
	if err := indexer.Add(newContent("100")); err != nil {
		t.Fatal(err)
	}
	ctrl := &csiSnapshotSideCarController{
		driverName:    driverName,
		contentLister: snapshotlisters.NewVolumeSnapshotContentLister(indexer),
		contentStore:  cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc),
	}
	// ...while the sidecar already stored the newer one it wrote itself.
	if err := ctrl.contentStore.Add(newContent("101")); err != nil {
		t.Fatal(err)
	}

	requeue, err := ctrl.syncContentByKey("content-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !requeue {
		t.Fatalf("expected the key to be requeued when the informer is behind the sidecar's own write, got requeue=false")
	}

	// The store must keep the newer version.
	obj, _, _ := ctrl.contentStore.GetByKey("content-1")
	if got := obj.(*crdv1.VolumeSnapshotContent).ResourceVersion; got != "101" {
		t.Fatalf("contentStore version changed to %s, expected 101", got)
	}
}
