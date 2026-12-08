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

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	klog "k8s.io/klog/v2"
)

// getCredentials returns the data of the Secret ref points to, or nil if ref is nil.
func (ctrl *csiSnapshotSideCarController) getCredentials(ref *v1.SecretReference) (map[string]string, error) {
	return ctrl.secretCache.Get(context.TODO(), ref)
}

// annotationSecretRef returns the Secret reference stored in the two annotations, or nil if either is missing.
func annotationSecretRef(meta metav1.ObjectMeta, nameKey, namespaceKey string) *v1.SecretReference {
	name, hasName := meta.Annotations[nameKey]
	namespace, hasNamespace := meta.Annotations[namespaceKey]
	if !hasName || !hasNamespace {
		return nil
	}
	return &v1.SecretReference{Name: name, Namespace: namespace}
}

// isCredentialsRefused reports whether err from a CSI call shows that the driver refused the
// credentials in the request. Keep this set small: each match can cost an API read on the next Get.
func isCredentialsRefused(err error) bool {
	switch status.Code(err) {
	case codes.Unauthenticated, codes.PermissionDenied:
		return true
	}
	return false
}

// invalidateIfRefused asks the cache to drop its copy of the Secret after the driver refused the
// credentials. The copy is dropped only if it still equals used (the map sent to the driver).
func (ctrl *csiSnapshotSideCarController) invalidateIfRefused(err error, ref *v1.SecretReference, used map[string]string) {
	if ref == nil || !isCredentialsRefused(err) {
		return
	}
	klog.V(2).Infof("Driver refused the credentials, dropping any cached copy of Secret %s/%s (code %s)", ref.Namespace, ref.Name, status.Code(err))
	ctrl.secretCache.Invalidate(ref, used)
}
