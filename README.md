# CSI Snapshotter

The CSI snapshotter is part of Kubernetes implementation of [Container Storage Interface (CSI)](https://github.com/container-storage-interface/spec) and implements both the volume snapshot and the volume group snapshot feature.

The volume snapshot feature supports CSI v1.0 and higher. It was introduced as an Alpha feature in Kubernetes v1.12 and has been promoted to a Beta feature in Kubernetes 1.17. In Kubernetes 1.20, the volume snapshot feature moves to GA.

The volume group snapshot feature supports CSI v1.10.0 and higher, and have been introduced in [Kubernetes 1.27 as an alpha feature](https://kubernetes.io/blog/2023/05/08/kubernetes-1-27-volume-group-snapshot-alpha/).

## Overview

With the promotion of Volume Snapshot to GA, the feature is enabled by default on standard Kubernetes deployments and cannot be turned off.

Starting with external-snapshotter v8.7.0, the `CSIVolumeGroupSnapshot` feature gate is enabled by default. Using volume group snapshots requires the Volume Group Snapshot CRDs and a CSI driver that supports group snapshots. For details, see [Volume Group Snapshot Support](#volume-group-snapshot-support).

Blog post for the Snapshot GA feature can be found [here](https://kubernetes.io/blog/2020/12/10/kubernetes-1.20-volume-snapshot-moves-to-ga/).

Blog post for the Volume Group Snapshot Alpha feature can be found [here](https://kubernetes.io/blog/2023/05/08/kubernetes-1-27-volume-group-snapshot-alpha/).

## Compatibility

This information reflects the head of this branch.

| Minimum CSI Version                                                                | Recommended CSI Version                                                                | Container Image                                    | [Min K8s Version](https://kubernetes-csi.github.io/docs/kubernetes-compatibility.html#minimum-version) | [Recommended K8s Version](https://kubernetes-csi.github.io/docs/project-policies.html#recommended-version) |
| ------------------------------------------------------------------------------------------ | ----------------------------|----------------------------------------------------| --------------- |  --------------- |
| [CSI Spec v1.0.0](https://github.com/container-storage-interface/spec/releases/tag/v1.0.0) | [CSI Spec v1.5.0](https://github.com/container-storage-interface/spec/releases/tag/v1.5.0) | k8s.gcr.io/sig-storage/csi-snapshotter             | 1.20         | 1.20         |
| [CSI Spec v1.0.0](https://github.com/container-storage-interface/spec/releases/tag/v1.0.0) | [CSI Spec v1.5.0](https://github.com/container-storage-interface/spec/releases/tag/v1.5.0) | k8s.gcr.io/sig-storage/snapshot-controller         | 1.20     | 1.20         |
| [CSI Spec v1.0.0](https://github.com/container-storage-interface/spec/releases/tag/v1.0.0) | [CSI Spec v1.5.0](https://github.com/container-storage-interface/spec/releases/tag/v1.5.0) | k8s.gcr.io/sig-storage/snapshot-conversion-webhook | 1.20     | 1.20         |

Note: snapshot-controller, snapshot-conversion-webhook, csi-snapshotter v4.1 requires v1 snapshot CRDs to be installed, but it serves both v1 and v1beta1 snapshot objects. Storage version is changed from v1beta1 to v1 in 4.1.0 so v1beta1 is deprecated and will be removed in a future release.

Note: when the volume group snapshot feature is enabled, snapshot-controller, snapshot-conversion-webhook, csi-snapshotter require the v1beta2 volumegroupsnapshot CRDs to be installed.

## Feature Status

The `VolumeSnapshotDataSource` feature gate was introduced in Kubernetes 1.12 and it is enabled by default in Kubernetes 1.17 when the volume snapshot feature is promoted to beta. In Kubernetes 1.20, the feature gate is enabled by default on standard Kubernetes deployments and cannot be turned off.

## Design

Both the snapshot controller and CSI external-snapshotter sidecar follow [controller](https://github.com/kubernetes/community/blob/master/contributors/devel/sig-api-machinery/controllers.md) pattern and uses informers to watch for events. The snapshot controller watches for `VolumeSnapshot` and `VolumeSnapshotContent` create/update/delete events. Similarly, when the volume group snapshot feature is enabled, the snapshot controller watches for `VolumeGroupSnapshot` and `VolumeGroupSnapshotContent` create/update/delete events.

The CSI external-snapshotter sidecar only watches for `VolumeSnapshotContent` create/update/delete events. It filters out these objects with `Driver==<CSI driver name>` specified in the associated VolumeSnapshotClass object and then processes these events in workqueues with exponential backoff. Similarly, when the volume group snapshot feature is enabled, the CSI external-controller sidecar only watches for `VolumeGroupSnapshotContent` create/update/delete events.

The CSI external-snapshotter sidecar talks to CSI over socket (/run/csi/socket by default, configurable by -csi-address).

### Snapshot v1 APIs

In the current release, both v1 and v1beta1 APIs are served while the stored API version is changed from v1beta1 to v1. v1beta1 APIs is deprecated and will be removed in a future release. It is recommended for users to switch to v1 APIs as soon as possible. Any previously created invalid v1beta1 objects have to be deleted before upgrading to version 4.1.

### Volume Group Snapshot v1beta2 APIs

When enabled, the VolumeGroupSnapshot v1beta2 APIs are being served.

## Usage

Volume Snapshot feature contains the following components:

* [Kubernetes Volume Snapshot and Volume Group Snapshot CRDs](https://github.com/kubernetes-csi/external-snapshotter/tree/master/client/config/crd)
* [Volume snapshot and volume group snapshot controller](https://github.com/kubernetes-csi/external-snapshotter/tree/master/pkg/common-controller)
* [Volume group snapshot conversion webhook](https://github.com/kubernetes-csi/external-snapshotter/tree/master/pkg/webhook)
* CSI Driver along with [CSI Snapshotter sidecar](https://github.com/kubernetes-csi/external-snapshotter/tree/master/pkg/sidecar-controller)

The Volume Snapshot feature depends on a volume snapshot controller and the volume snapshot CRDs. Both the controller and the CRDs are independent of any CSI driver. The CSI Snapshotter sidecar must run once per CSI driver. The single snapshot controller deployment works for all CSI drivers in a cluster. With leader election configured, the CSI sidecars and snapshot controller elect one leader per deployment. If deployed with two or more pods and leader election is enabled, the non-leader containers will attempt to get the lease. If the leader container dies, a non-leader will take over.

Therefore, it is strongly recommended that Kubernetes distributors bundle and deploy the controller and CRDs as part of their Kubernetes cluster management process (independent of any CSI Driver).

If your Kubernetes distribution does not bundle the snapshot controller, you may manually install these components by executing the following steps. Note that the snapshot controller YAML files in the git repository deploy into the default namespace for system testing purposes. For general use, update the snapshot controller YAMLs with an appropriate namespace prior to installing. For example, on a Vanilla Kubernetes cluster update the namespace from 'default' to 'kube-system' prior to issuing the kubectl create command.

There is a new conversion webhook server which provides conversion between v1beta1 and v1beta2 group snapshot objects. The cluster admin or Kubernetes distribution admin should install the webhook alongside the snapshot controllers and CRDs if they want to provide group snapshot v1beta1 API. More details [below](#conversion-webhook).).

Install Snapshot and Volume Group Snapshot CRDs:
* With the repo cloned locally: `kubectl kustomize client/config/crd | kubectl create -f -`
* From the repo remotely: `kubectl kustomize https://github.com/kubernetes-csi/external-snapshotter/client/config/crd | kubectl create -f -`
* Do this once per cluster

Install Common Snapshot Controller:
* Update the namespace to an appropriate value for your environment (e.g. kube-system)
* `kubectl -n kube-system kustomize deploy/kubernetes/snapshot-controller | kubectl create -f -`
* Do this once per cluster

Install CSI Driver:
* Follow instructions provided by your CSI Driver vendor.
* Here is an example to install the sample hostpath CSI driver
  * With the repo cloned locally: `kubectl kustomize deploy/kubernetes/csi-snapshotter | kubectl create -f -`
  * From the repo remotely: `kubectl kustomize https://github.com/kubernetes-csi/external-snapshotter/deploy/kubernetes/csi-snapshotter | kubectl create -f -`

### Conversion Webhook


The snapshot conversion webhook is an HTTP callback which responds to
[conversion requests](https://kubernetes.io/docs/tasks/extend-kubernetes/custom-resources/custom-resource-definition-versioning/#webhook-conversion),
allowing the API server to convert between the VolumeGroupSnapshotContent v1beta1 API to and from the v1beta2 API.

Read more about how to install the example webhook [here](deploy/kubernetes/webhook-example/README.md).

####  Conversion Webhook Command Line Options

* `--tls-cert-file`: File containing the x509 Certificate for HTTPS. (CA cert, if any, concatenated after server cert). Required.

* `--tls-private-key-file`: File containing the x509 private key matching --tls-cert-file. Required.

* `--port`: Secure port that the webhook listens on (default 443)

### Distributed Snapshotting

The distributed snapshotting feature is provided to handle snapshot operations for local volumes. To use this functionality, the snapshotter sidecar should be deployed along with the csi driver on each node so that every node manages the snapshot operations only for the volumes local to that node. This feature can be enabled by setting the following command line options to true:

#### Snapshot controller option

* `--enable-distributed-snapshotting`: This option lets the snapshot controller know that distributed snapshotting is enabled and the snapshotter sidecar will be running on each node. Off by default.

#### CSI external snapshotter sidecar option

* `--node-deployment`: Enables the snapshotter sidecar to handle snapshot operations for the volumes local to the node on which it is deployed. Off by default.

Other than this, the NODE_NAME environment variable must be set where the CSI snapshotter sidecar is deployed. The value of NODE_NAME should be the name of the node where the sidecar is running.

### Snapshot Topology Webhook

The `VolumeSnapshotTopology` feature gate (alpha, off by default) enables snapshot topology ([KEP-5943](https://github.com/kubernetes/enhancements/issues/5943)). The CSI external-snapshotter sidecar records where a snapshot can be restored in `VolumeSnapshotContent.spec.nodeAffinity`. The optional snapshot topology webhook makes the default kube-scheduler place pods that restore a WaitForFirstConsumer volume from a snapshot only on nodes that satisfy that topology. It works as follows:

* **Pod admission:** when a pod is created, the webhook merges the content topology into the pod's required node affinity. If the topology is not known yet, for example because the snapshot is not bound or its claim does not exist, the webhook adds the `snapshot.storage.k8s.io/topology` scheduling gate instead. The component's controller waits until all referenced claims exist and their relevant snapshot topologies are known, then merges the combined affinity and removes the gate. After `--gate-warning-after`, pending-dependency events become Warnings identifying the blocker; the gate and managed label remain in place.
* **Node selection:** a validating webhook rejects the scheduler's `volume.kubernetes.io/selected-node` choice on a claim if the node does not satisfy the content's current topology. The scheduler retries the pod, but it is not told which node was rejected and may pick the same one again. While the topology is not known yet (the snapshot is not bound to its content, or the content is not ready and records no topology yet) the webhook rejects every node to avoid accepting an unchecked selection. Informer cache lag can temporarily delay node selection even if the snapshot is already ready in the API server. The pod's `FailedScheduling` events name what it is waiting for. A claim created with the annotation already set, such as one recreated from a saved manifest, is checked the same way, except that while the topology is not known yet, or the node cannot be read (for example because it no longer exists), it is admitted with a warning instead of rejected. If the provisioner clears the stale annotation, the webhook checks the scheduler's next node selection.
* **Topology changes:** `nodeAffinity` is mutable. A change applies to pods created afterwards and to pods that are still gated. A pod that already has the topology in its node affinity keeps it; delete the pod to apply the new topology.

If a gated pod cannot resolve its dependencies, fix the missing or unready objects. As an explicit fail-open override, restart the webhook with `--feature-gates=VolumeSnapshotTopology=false`. This releases managed gates and disables admission enforcement, so different claims can commit to incompatible nodes. In this mode the webhook reads only pods, so it also works when the snapshot CRDs or permission to list them are missing.

To install:

1. Enable `--feature-gates=VolumeSnapshotTopology=true` on the CSI external-snapshotter sidecar in your CSI driver's deployment.
2. Install the CRDs and the snapshot controller as described above.
3. Install the webhook in `kube-system`. Until the first release that includes it, the manifests use the staging canary image `gcr.io/k8s-staging-sig-storage/snapshot-topology-webhook:canary`, built from `master`. With [cert-manager](https://cert-manager.io) installed, run `kubectl kustomize deploy/kubernetes/snapshot-topology-cert-manager | kubectl create -f -`. Otherwise, create the `snapshot-topology-webhook-certs` secret with `deploy/kubernetes/webhook-example/create-cert.sh --service snapshot-topology-webhook --namespace kube-system --secret snapshot-topology-webhook-certs`, run `kubectl kustomize deploy/kubernetes/snapshot-topology | kubectl create -f -`, and set `caBundle` on both webhooks in the `snapshot-topology.snapshot.storage.k8s.io` MutatingWebhookConfiguration and ValidatingWebhookConfiguration.

Both webhooks use `failurePolicy: Ignore`, so failed admission calls do not block requests. Pods already gated still need a running controller to resolve their dependencies or process the explicit override. The Deployment runs two replicas with a PodDisruptionBudget, and on SIGTERM a replica reports unready for `--shutdown-delay` before it stops serving, so rollouts and node drains do not bypass the webhooks.

**Limitations:** the following pods have no snapshot topology in their node affinity. The claim webhook checks each claim independently when available; it is not an atomic pod-wide check. With several snapshot-backed claims, one claim can commit to a node that another rejects, potentially leaving the pod unable to schedule.

* Pods created while the pod webhook is unavailable.
* Pods that get their first claim volume from a later mutating webhook. The pod webhook only matches pods that already have a claim or ephemeral volume, and the API server does not reinvoke a webhook it skipped.
* Pods whose merged node affinity would exceed `--max-affinity-terms`, whose topology exceeds the normalization and merge work budget, or whose topology cannot be merged into their own required node affinity while they are gated. These get a warning or a Warning event.

Claims restored from a VolumeSnapshot in another namespace, through a `dataSourceRef` that names a different namespace (the alpha `CrossNamespaceVolumeDataSource` feature), get no snapshot topology enforcement at all: neither node affinity nor the claim webhook's node check. A `dataSourceRef` that names the claim's own namespace is handled like any other. Any nonempty `dataSourceRef.namespace`, even one matching the claim's namespace, requires `CrossNamespaceVolumeDataSource` to be enabled in both the Kubernetes API server and the CSI external-provisioner.

To uninstall, keep this order, since `kubectl delete -k` deletes everything at once:

1. `kubectl delete mutatingwebhookconfiguration,validatingwebhookconfiguration snapshot-topology.snapshot.storage.k8s.io`
2. Wait until no pod has the scheduling gate: `kubectl get pods -A -o json | jq '[.items[] | select(any(.spec.schedulingGates[]?; .name == "snapshot.storage.k8s.io/topology"))] | length'` returns `0`. Resolve pending dependencies or restart the webhook with the feature gate disabled to remove remaining gates. The warning threshold never removes a gate.
3. Delete the component with the same kustomization you installed it with: `kubectl kustomize deploy/kubernetes/snapshot-topology-cert-manager | kubectl delete -f -` for the cert-manager install, or `kubectl kustomize deploy/kubernetes/snapshot-topology | kubectl delete -f -` otherwise.
4. Delete the objects the manifests do not own: the leader election lease and the certificate secrets, which cert-manager keeps after their Certificates are deleted: `kubectl -n kube-system delete lease snapshot-topology-controller-leader` and `kubectl -n kube-system delete secret snapshot-topology-webhook-certs snapshot-topology-webhook-ca --ignore-not-found`.

#### Snapshot Topology Webhook Command Line Options

* `--tls-cert-file`, `--tls-private-key-file`, `--port`: the same as for the conversion webhook.

* `--feature-gates=VolumeSnapshotTopology=true`: required. When the gate is off, pods and claims are admitted unchanged, and the controller only removes leftover scheduling gates.

* `--leader-election`: runs the controller only in the elected replica. Every replica serves the webhooks. The `--leader-election-*` options are the same as for the snapshot controller.

* `--shutdown-delay`: how long to keep serving after SIGTERM while reporting unready. Default is 10s.

* `--max-affinity-terms`: maximum number of node selector terms in a pod's merged required node affinity. A pod over the limit is admitted without the snapshot topology, with a warning. Must be positive. Default is 32.

* `--gate-warning-after`: time since pod creation before events about unresolved claims, StorageClasses, or snapshot topology become Warnings. Pods remain gated until their dependencies resolve; the threshold never releases them. Must be positive. Default is 5m.

* `--kube-api-qps`, `--kube-api-burst`: client rate limits. Defaults are 20 and 50, since restoring many pods at once means one patch per gated pod.

* `--worker-threads`, `--resync-period`, `--retry-interval-start`, `--retry-interval-max`: the same as for the snapshot controller.

### Volume Group Snapshot Support

The `CSIVolumeGroupSnapshot` feature gate is General Availability (GA) and enabled by default.

To use the volume group snapshot feature, install the Volume Group Snapshot CRDs in the cluster.

**Note:** Because the feature gate is enabled by default, both the snapshot controller and the CSI external-snapshotter sidecar check for the Volume Group Snapshot CRDs at startup. If those CRDs are not found, they log a warning and continue running with volume group snapshot support disabled for that process, rather than failing to start. This applies whether the feature gate is left at its default or explicitly set to `true` -- a CSI driver vendor or cluster admin has no control over whether a given cluster has the Volume Group Snapshot CRDs installed, so a missing CRD is never treated as a fatal startup error. To use volume group snapshots, install the CRDs; to silence the warning when you don't intend to use the feature, pass `--feature-gates=CSIVolumeGroupSnapshot=false`.

### Snapshot controller command line options

#### Important optional arguments that are highly recommended to be used
* `--leader-election`: Enables leader election. This is useful when there are multiple replicas of the same snapshot controller running for the same Kubernetes deployment. Only one of them may be active (=leader). A new leader will be re-elected when current leader dies or becomes unresponsive for ~15 seconds.

* `--leader-election-namespace <namespace>`: The namespace where the leader election resource exists. Defaults to the pod namespace if not set.

* `--leader-election-lease-duration <duration>`: Duration, in seconds, that non-leader candidates will wait to force acquire leadership. Defaults to 15 seconds.

* `--leader-election-renew-deadline <duration>`: Duration, in seconds, that the acting leader will retry refreshing leadership before giving up. Defaults to 10 seconds.

* `--leader-election-retry-period <duration>`: Duration, in seconds, the LeaderElector clients should wait between tries of actions. Defaults to 5 seconds.

* `--kube-api-qps <num>`: QPS for clients that communicate with the kubernetes apiserver. Defaults to `5.0`.

* `--kube-api-burst <num>`: Burst for clients that communicate with the kubernetes apiserver. Defaults to `10`.

* `--http-endpoint`: The TCP network address where the HTTP server for diagnostics, including metrics and leader election health check, will listen (example: `:8080` which corresponds to port 8080 on local host). The default is empty string, which means the server is disabled.

* `--metrics-path`: The HTTP path where prometheus metrics will be exposed. Default is `/metrics`.

* `--worker-threads`: Number of worker threads. Default value is 10.

* `--retry-interval-start`: Initial retry interval of failed volume snapshot creation or deletion. It doubles with each failure, up to retry-interval-max. Default value is 1 second.

* `--retry-interval-max`: Maximum retry interval of failed volume snapshot creation or deletion. Default value is 5 minutes.

* `--retry-crd-interval-max`: Maximum retry duration for detecting the snapshot CRDs on controller startup. Default is 30 seconds.

* `--enable-distributed-snapshotting` : Enables each node to handle snapshots for the volumes local to that node. Off by default. It should be set to true only if `--node-deployment` parameter for the csi external snapshotter sidecar is set to true. See https://github.com/kubernetes-csi/external-snapshotter/blob/master/README.md#distributed-snapshotting for details.

* `--prevent-volume-mode-conversion`: Boolean that prevents an unauthorised user from modifying the volume mode when creating a PVC from an existing VolumeSnapshot. Was present as an alpha feature in `v6.0.0`; Having graduated to beta, defaults to true.

#### Volume Group Snapshot support

* `--feature-gates=CSIVolumeGroupSnapshot=true`: Enables support for Volume Group Snapshots. This feature is GA and enabled by default. If the VolumeGroupSnapshot CRDs are not available on the cluster, this is logged as a warning and volume group snapshot support is disabled, rather than causing a startup failure.

#### Other recognized arguments
* `--kubeconfig <path>`: Path to Kubernetes client configuration that the snapshot controller uses to connect to Kubernetes API server. When omitted, default token provided by Kubernetes will be used. This option is useful only when the snapshot controller does not run as a Kubernetes pod, e.g. for debugging.

* `--resync-period <duration>`: Internal resync interval when the snapshot controller re-evaluates all existing `VolumeSnapshot` instances and tries to fulfill them, i.e. create / delete corresponding snapshots. It does not affect re-tries of failed calls! It should be used only when there is a bug in Kubernetes watch logic. Default is 15 minutes.

* `--automaxprocs`: Automatically set the `GOMAXPROCS` environment variable to match the configured Linux container CPU quota. Defaults to false.

* `--version`: Prints current snapshot controller version and quits.

* All glog / klog arguments are supported, such as `-v <log level>` or `-alsologtostderr`.

### CSI external snapshotter sidecar command line options

#### Important optional arguments that are highly recommended to be used
* `--csi-address <path to CSI socket>`: This is the path to the CSI driver socket inside the pod that the external-snapshotter container will use to issue CSI operations (`/run/csi/socket` is used by default).

* `--leader-election`: Enables leader election. This is useful when there are multiple replicas of the same external-snapshotter running for one CSI driver. Only one of them may be active (=leader). A new leader will be re-elected when current leader dies or becomes unresponsive for ~15 seconds.

* `--leader-election-namespace <namespace>`: The namespace where the leader election resource exists. Defaults to the pod namespace if not set.

* `--leader-election-lease-duration <duration>`: Duration, in seconds, that non-leader candidates will wait to force acquire leadership. Defaults to 15 seconds.

* `--leader-election-renew-deadline <duration>`: Duration, in seconds, that the acting leader will retry refreshing leadership before giving up. Defaults to 10 seconds.

* `--leader-election-retry-period <duration>`: Duration, in seconds, the LeaderElector clients should wait between tries of actions. Defaults to 5 seconds.

* `--kube-api-qps <num>`: QPS for clients that communicate with the kubernetes apiserver. Defaults to `5.0`.

* `--kube-api-burst <num>`: Burst for clients that communicate with the kubernetes apiserver. Defaults to `10`.

* `--secret-cache-ttl <duration>`: How long the data of the Secrets holding snapshotter credentials is cached, so that many snapshots sharing one Secret do not each read it from the API server. An entry expires this long after it was read (use does not extend it). A rotated or deleted Secret is noticed by then, or earlier, possibly after several attempts, when the CSI driver refuses the cached credentials (gRPC `Unauthenticated` or `PermissionDenied`). Expired credentials are not used again, but can stay in memory until the Secret is next read or the cache evicts them. Defaults to `0`, which disables the cache.

* `--secret-cache-max-entries <num>`: Maximum number of Secrets held by the cache. When the cache is full, the least recently used Secret is evicted. Ignored when `--secret-cache-ttl` is `0`, must be at least `1` otherwise. Defaults to `128`.

* `--timeout <duration>`: Timeout of all calls to CSI driver. It should be set to value that accommodates majority of `CreateSnapshot`, `DeleteSnapshot`, and `ListSnapshots` calls. 1 minute is used by default.

* `snapshot-name-prefix`: Prefix to apply to the name of a created snapshot. Default is `snapshot`.

* `snapshot-name-uuid-length`: Length in characters for the generated uuid of a created snapshot. Defaults behavior is to NOT truncate.

* `--worker-threads`: Number of worker threads for running create snapshot and delete snapshot operations. Default value is 10.

* `--node-deployment`: Enables deploying the sidecar controller together with a CSI driver on nodes to manage node-local volumes. Off by default. This should be set to true along with the `--enable-distributed-snapshotting` in the snapshot controller parameters to make use of distributed snapshotting. See https://github.com/kubernetes-csi/external-snapshotter/blob/master/README.md#distributed-snapshotting for details.

* `--retry-interval-start`: Initial retry interval of failed volume snapshot creation or deletion. It doubles with each failure, up to retry-interval-max. Default value is 1 second.

* `--retry-interval-max`: Maximum retry interval of failed volume snapshot creation or deletion. Default value is 5 minutes.

#### Volume Group Snapshot support

* `--feature-gates=CSIVolumeGroupSnapshot=true`: Enables support for Volume Group Snapshots. This feature is GA and enabled by default. If the VolumeGroupSnapshot CRDs are not available on the cluster, this is logged as a warning and volume group snapshot support is disabled, rather than causing a startup failure.

#### Other recognized arguments
* `--kubeconfig <path>`: Path to Kubernetes client configuration that the CSI external-snapshotter uses to connect to Kubernetes API server. When omitted, default token provided by Kubernetes will be used. This option is useful only when the external-snapshotter does not run as a Kubernetes pod, e.g. for debugging.

* `--resync-period <duration>`: Internal resync interval when the CSI external-snapshotter re-evaluates all existing `VolumeSnapshotContent` instances and tries to fulfill them, i.e. update / delete corresponding snapshots. It does not affect re-tries of failed CSI calls! It should be used only when there is a bug in Kubernetes watch logic. Default is 15 minutes.

* `--automaxprocs`: Automatically set the `GOMAXPROCS` environment variable to match the configured Linux container CPU quota. Defaults to false.

* `--version`: Prints current CSI external-snapshotter version and quits.

* All glog / klog arguments are supported, such as `-v <log level>` or `-alsologtostderr`.

#### HTTP endpoint

The external-snapshotter optionally exposes an HTTP endpoint at address:port specified by `--http-endpoint` argument. When set, these two paths are exposed:

* Metrics path, as set by `--metrics-path` argument (default is `/metrics`).

* Leader election health check at `/healthz/leader-election`. It is recommended to run a liveness probe against this endpoint when leader election is used to kill external-provisioner leader that fails to connect to the API server to renew its leadership. See https://github.com/kubernetes-csi/csi-lib-utils/issues/66 for details.

## Upgrade

### Upgrade from v1alpha1 to v1beta1

The change from v1alpha1 to v1beta1 snapshot APIs is not backward compatible.

If you have already deployed v1alpha1 snapshot APIs and external-snapshotter sidecar controller and want to upgrade to v1beta1, you need to do the following:
* <strong>Note: The underlying snapshots on the storage system will be deleted in the upgrade process!!!</strong>
1. Delete volume snapshots created using v1alpha1 snapshot CRDs and external-snapshotter sidecar controller.
2. Uninstall v1alpha1 snapshot CRDs, external-snapshotter sidecar controller, and CSI driver.
3. Install v1beta1 snapshot CRDs, snapshot controller, CSI external-snapshotter sidecar and CSI driver.

### Upgrade from v1beta1 to v1

Validation webhook should be installed before upgrading to v1. Potential impacts of not installing the validation webhook before upgrading to v1 include being unable to delete invalid snapshot objects. See the section on Validation Webhook for details.

* When upgrading to 4.0, change from v1beta1 to v1 is backward compatible because both v1 and v1beta1 are served while the stored API version is still v1beta1. Future releases will switch the stored version to v1 and gradually remove v1beta1 support.
* When upgrading from 3.x to 4.1, change from v1beta1 to v1 is no longer backward compatible because stored API version is changed to v1 although both v1 and v1beta1 are still served. v1beta1 is deprecated in 4.1.
* v1beta1 support will be removed in a future release. It is recommended for users to switch to v1 as soon as possible. Any previously created invalid v1beta1 objects have to be deleted before upgrading to version 4.1.

## Testing

Running Unit Tests:

```bash
go test -timeout 30s  github.com/kubernetes-csi/external-snapshotter/pkg/common-controller

go test -timeout 30s  github.com/kubernetes-csi/external-snapshotter/pkg/sidecar-controller
```

## CRDs and Client Library

Volume snapshot APIs and client library are now in a separate sub-module: `github.com/kubernetes-csi/external-snapshotter/client/v4`.

Use the command `go get -u github.com/kubernetes-csi/external-snapshotter/client/v4@v4.1.0` to get the client library.

### Setting Quota limits with Snapshot custom resources
[`ResourceQuotas`](https://kubernetes.io/docs/concepts/policy/resource-quotas/) are namespaced objects that can be used to set limits on objects of a particular [`Group.Version.Kind`](https://book.kubebuilder.io/cronjob-tutorial/gvks.html). Before we set resource quota, make sure that snapshot CRDs are installed in the cluster. If not please follow [this guide](https://github.com/kubernetes-csi/external-snapshotter#usage).
```
kubectl get crds | grep snapshot
```

Now create a `ResourceQuota` object which sets the limits on number of volumesnapshots that can be created:
```yaml
apiVersion: v1
kind: ResourceQuota
metadata:
  name: snapshot-quota
spec:
  hard:
    count/volumesnapshots.snapshot.storage.k8s.io: "10"
```

If you try to create more snapshots than what is allowed, you will see error like the following:
```
Error from server (Forbidden): error when creating "csi-snapshot.yaml": volumesnapshots.snapshot.storage.k8s.io "new-snapshot-demo" is forbidden: exceeded quota: snapshot-quota, requested: count/volumesnapshots.snapshot.storage.k8s.io=1, used: count/volumesnapshots.snapshot.storage.k8s.io=10, limited: count/volumesnapshots.snapshot.storage.k8s.io=10
```

## Dependency Management

external-snapshotter uses [go modules](https://blog.golang.org/using-go-modules).


## Community, discussion, contribution, and support

Learn how to engage with the Kubernetes community on the [community page](http://kubernetes.io/community/).

You can reach the maintainers of this project at:

* [Slack channel](https://kubernetes.slack.com/messages/sig-storage)
* [Mailing list](https://groups.google.com/forum/#!forum/kubernetes-sig-storage)

### Code of conduct

Participation in the Kubernetes community is governed by the [Kubernetes Code of Conduct](code-of-conduct.md).
