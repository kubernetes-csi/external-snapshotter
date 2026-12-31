/*
Copyright 2024 The Kubernetes Authors.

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

package common_controller

import (
	"testing"

	groupsnapshotv1 "github.com/kubernetes-csi/external-snapshotter/client/v8/apis/volumegroupsnapshot/v1"
	crdv1 "github.com/kubernetes-csi/external-snapshotter/client/v8/apis/volumesnapshot/v1"
	"github.com/kubernetes-csi/external-snapshotter/v8/pkg/utils"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestGroupSnapshotFinalizer(t *testing.T) {
	tests := []controllerTest{
		{
			name: "3-1 - finalizer is added on dynamically provisioned group contents if the volume group snapshot class specify a Deletion retain policy",
			initialGroupSnapshots: newGroupSnapshotArray(
				"group-snap-1-1", "group-snapuid1-1", map[string]string{
					"app.kubernetes.io/name": "postgresql",
				},
				"", classGold, "groupsnapcontent-group-snapuid1-1", &False, nil, nil, false, false, nil,
			),
			expectedGroupSnapshots: withGroupSnapshotFinalizers(
				newGroupSnapshotArray(
					"group-snap-1-1", "group-snapuid1-1", map[string]string{
						"app.kubernetes.io/name": "postgresql",
					},
					"", classGold, "groupsnapcontent-group-snapuid1-1", &False, nil, nil, false, false, nil,
				),
				utils.VolumeGroupSnapshotBoundFinalizer,
			),
			initialGroupContents: newGroupSnapshotContentArray(
				"groupsnapcontent-group-snapuid1-1", "group-snapuid1-1", "group-snap-1-1", "group-snapshot-handle", classGold, []string{
					"1-pv-handle6-1",
					"2-pv-handle6-1",
				}, "", deletionPolicy, nil, false, false,
			),
			expectedGroupContents: newGroupSnapshotContentArray(
				"groupsnapcontent-group-snapuid1-1", "group-snapuid1-1", "group-snap-1-1", "group-snapshot-handle", classGold, []string{
					"1-pv-handle6-1",
					"2-pv-handle6-1",
				}, "", deletionPolicy, nil, false, false,
			),
			initialClaims: withClaimLabels(
				newClaimCoupleArray("claim1-1", "pvc-uid6-1", "1Gi", "volume6-1", v1.ClaimBound, &classGold),
				map[string]string{
					"app.kubernetes.io/name": "postgresql",
				}),
			initialVolumes: newVolumeCoupleArray("volume6-1", "pv-uid6-1", "pv-handle6-1", "1Gi", "pvc-uid6-1", "claim1-1", v1.VolumeBound, v1.PersistentVolumeReclaimDelete, classGold),
			errors:         noerrors,
			test:           testSyncGroupSnapshot,
			expectSuccess:  true,
		},
		{
			name: "3-2 - finalizer is not added on dynamically provisioned group contents if the volume group snapshot class specify the Retain retain policy",
			initialGroupSnapshots: newGroupSnapshotArray(
				"group-snap-1-1", "group-snapuid1-1", map[string]string{
					"app.kubernetes.io/name": "postgresql",
				},
				"", classSilver, "groupsnapcontent-group-snapuid1-1", &False, nil, nil, false, false, nil,
			),
			expectedGroupSnapshots: withGroupSnapshotFinalizers(
				newGroupSnapshotArray(
					"group-snap-1-1", "group-snapuid1-1", map[string]string{
						"app.kubernetes.io/name": "postgresql",
					},
					"", classSilver, "groupsnapcontent-group-snapuid1-1", &False, nil, nil, false, false, nil,
				),
				utils.VolumeGroupSnapshotBoundFinalizer,
			),
			initialGroupContents: newGroupSnapshotContentArray(
				"groupsnapcontent-group-snapuid1-1", "group-snapuid1-1", "group-snap-1-1", "group-snapshot-handle", classSilver, []string{
					"1-pv-handle6-1",
					"2-pv-handle6-1",
				}, "", deletionPolicy, nil, false, false,
			),
			expectedGroupContents: newGroupSnapshotContentArray(
				"groupsnapcontent-group-snapuid1-1", "group-snapuid1-1", "group-snap-1-1", "group-snapshot-handle", classSilver, []string{
					"1-pv-handle6-1",
					"2-pv-handle6-1",
				}, "", deletionPolicy, nil, false, false,
			),
			initialClaims: withClaimLabels(
				newClaimCoupleArray("claim1-1", "pvc-uid6-1", "1Gi", "volume6-1", v1.ClaimBound, &classSilver),
				map[string]string{
					"app.kubernetes.io/name": "postgresql",
				}),
			initialVolumes: newVolumeCoupleArray("volume6-1", "pv-uid6-1", "pv-handle6-1", "1Gi", "pvc-uid6-1", "claim1-1", v1.VolumeBound, v1.PersistentVolumeReclaimDelete, classSilver),
			errors:         noerrors,
			test:           testSyncGroupSnapshot,
			expectSuccess:  true,
		},
		{
			name: "3-3 - dynamic group snapshot have been deleted, retention policy set to Delete - the finalizer will be removed",
			initialGroupSnapshots: withGroupSnapshotFinalizers(
				newGroupSnapshotArray(
					"group-snap-1-1", "group-snapuid1-1", map[string]string{
						"app.kubernetes.io/name": "postgresql",
					},
					"", classGold, "groupsnapcontent-group-snapuid1-1", &False, nil, nil, false, false, &timeNowMetav1,
				),
				utils.VolumeGroupSnapshotBoundFinalizer,
			),
			expectedGroupSnapshots: newGroupSnapshotArray(
				"group-snap-1-1", "group-snapuid1-1", map[string]string{
					"app.kubernetes.io/name": "postgresql",
				},
				"", classGold, "groupsnapcontent-group-snapuid1-1", &False, nil, nil, false, false, &timeNowMetav1,
			),
			initialGroupContents: newGroupSnapshotContentArray(
				"groupsnapcontent-group-snapuid1-1", "group-snapuid1-1", "group-snap-1-1", "group-snapshot-handle", classGold, []string{
					"1-pv-handle6-1",
					"2-pv-handle6-1",
				}, "", crdv1.VolumeSnapshotContentRetain, nil, false, false,
			),
			expectedGroupContents: withGroupContentAnnotations(
				newGroupSnapshotContentArray(
					"groupsnapcontent-group-snapuid1-1", "group-snapuid1-1", "group-snap-1-1", "group-snapshot-handle", classGold, []string{
						"1-pv-handle6-1",
						"2-pv-handle6-1",
					}, "", crdv1.VolumeSnapshotContentRetain, nil, false, false,
				),
				map[string]string{
					utils.AnnVolumeGroupSnapshotBeingDeleted: "yes",
				},
			),
			initialClaims: withClaimLabels(
				newClaimCoupleArray("claim1-1", "pvc-uid6-1", "1Gi", "volume6-1", v1.ClaimBound, &classGold),
				map[string]string{
					"app.kubernetes.io/name": "postgresql",
				}),
			initialVolumes: newVolumeCoupleArray("volume6-1", "pv-uid6-1", "pv-handle6-1", "1Gi", "pvc-uid6-1", "claim1-1", v1.VolumeBound, v1.PersistentVolumeReclaimDelete, classGold),
			errors:         noerrors,
			test:           testSyncGroupSnapshot,
			expectSuccess:  true,
		},
	}
	runSyncTests(t, tests, nil, groupSnapshotClasses)
}

func withSnapshotOwnerReferences(snapshots []*crdv1.VolumeSnapshot, ownerRefs ...metav1.OwnerReference) []*crdv1.VolumeSnapshot {
	for i := range snapshots {
		snapshots[i].OwnerReferences = ownerRefs
	}
	return snapshots
}

func TestVolumeSnapshotInGroupFinalizerOnDelete(t *testing.T) {
	parentGroup := newGroupSnapshotArray(
		"group-snap-1-1", "group-snapuid1-1", map[string]string{
			"app.kubernetes.io/name": "postgresql",
		},
		"", classGold, "groupsnapcontent-group-snapuid1-1", &False, nil, nil, false, false, nil,
	)
	parentOwnerRef := utils.BuildVolumeGroupSnapshotOwnerReference(parentGroup[0])

	tests := []controllerTest{
		{
			name: "failed group snapshot deleted with nil status.volumeGroupSnapshotName removes in-group and as-source finalizers",
			initialSnapshots: withSnapshotOwnerReferences(
				withSnapshotFinalizers(
					newSnapshotArray("member-snap-1", "member-snap-uid-1", "claim1-1", "", classGold, "", &False, nil, nil, nil, false, false, &timeNowMetav1),
					utils.VolumeSnapshotInGroupFinalizer,
					utils.VolumeSnapshotAsSourceFinalizer,
				),
				parentOwnerRef,
			),
			expectedSnapshots: withSnapshotOwnerReferences(
				newSnapshotArray("member-snap-1", "member-snap-uid-1", "claim1-1", "", classGold, "", &False, nil, nil, nil, false, false, &timeNowMetav1),
				parentOwnerRef,
			),
			initialClaims:  newClaimArray("claim1-1", "pvc-uid1-1", "1Gi", "volume1-1", v1.ClaimBound, &classGold),
			expectedEvents: noevents,
			errors:         noerrors,
			test:           testSyncSnapshot,
			expectSuccess:  true,
		},
		{
			name: "failed group snapshot deleted with only in-group finalizer remaining removes finalizer",
			initialSnapshots: withSnapshotOwnerReferences(
				withSnapshotFinalizers(
					newSnapshotArray("member-snap-2", "member-snap-uid-2", "claim1-2", "", classGold, "", &False, nil, nil, nil, false, false, &timeNowMetav1),
					utils.VolumeSnapshotInGroupFinalizer,
				),
				parentOwnerRef,
			),
			expectedSnapshots: withSnapshotOwnerReferences(
				newSnapshotArray("member-snap-2", "member-snap-uid-2", "claim1-2", "", classGold, "", &False, nil, nil, nil, false, false, &timeNowMetav1),
				parentOwnerRef,
			),
			initialClaims:  newClaimArray("claim1-2", "pvc-uid1-2", "1Gi", "volume1-2", v1.ClaimBound, &classGold),
			expectedEvents: noevents,
			errors:         noerrors,
			test:           testSyncSnapshot,
			expectSuccess:  true,
		},
		{
			name: "parent group snapshot still exists with nil status.volumeGroupSnapshotName blocks member deletion",
			initialGroupSnapshots: []*groupsnapshotv1.VolumeGroupSnapshot{
				parentGroup[0].DeepCopy(),
			},
			expectedGroupSnapshots: []*groupsnapshotv1.VolumeGroupSnapshot{
				parentGroup[0].DeepCopy(),
			},
			initialSnapshots: withSnapshotOwnerReferences(
				withSnapshotFinalizers(
					newSnapshotArray("member-snap-3", "member-snap-uid-3", "claim1-3", "", classGold, "", &False, nil, nil, nil, false, false, &timeNowMetav1),
					utils.VolumeSnapshotInGroupFinalizer,
					utils.VolumeSnapshotAsSourceFinalizer,
				),
				parentOwnerRef,
			),
			expectedSnapshots: withSnapshotOwnerReferences(
				withSnapshotFinalizers(
					newSnapshotArray("member-snap-3", "member-snap-uid-3", "claim1-3", "", classGold, "", &False, nil, nil, nil, false, false, &timeNowMetav1),
					utils.VolumeSnapshotInGroupFinalizer,
					utils.VolumeSnapshotAsSourceFinalizer,
				),
				parentOwnerRef,
			),
			initialClaims:  newClaimArray("claim1-3", "pvc-uid1-3", "1Gi", "volume1-3", v1.ClaimBound, &classGold),
			expectedEvents: []string{"Warning SnapshotDeletePending"},
			errors:         noerrors,
			test:           testSyncSnapshotError,
			expectSuccess:  false,
		},
	}
	runSyncTests(t, tests, snapshotClasses, groupSnapshotClasses)
}
