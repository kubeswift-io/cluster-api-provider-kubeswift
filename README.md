# cluster-api-provider-kubeswift

A [Cluster API](https://cluster-api.sigs.k8s.io/) infrastructure provider (**CAPKS**)
that runs workload-cluster machines as [KubeSwift](https://github.com/kubeswift-io/kubeswift)
virtual machines. Core Cluster API and this provider run on a management cluster
that has KubeSwift installed; each `Machine` is reconciled into a `SwiftGuest` VM,
the same way the Docker provider (CAPD) backs machines with containers.

## Custom Resources

| CRD | Cluster API role | Backs |
|-----|------------------|-------|
| `KubeSwiftCluster` | InfraCluster | cluster-wide infrastructure + control-plane endpoint |
| `KubeSwiftClusterTemplate` | InfraClusterTemplate | ClusterClass |
| `KubeSwiftMachine` | InfraMachine | one `SwiftGuest` VM |
| `KubeSwiftMachineTemplate` | InfraMachineTemplate | MachineDeployment / ClusterClass |

API group: `infrastructure.cluster.x-k8s.io`, version `v1alpha1`.

## How it fits together

```
management cluster (core Cluster API + bootstrap + control-plane + THIS provider + KubeSwift)
  Cluster ── KubeSwiftCluster            control-plane endpoint, readiness
  Machine ── KubeSwiftMachine ── SwiftGuest VM   (a workload-cluster node)
```

The provider is Apache-2.0 and talks to KubeSwift only through the Kubernetes API
(the `swift.kubeswift.io` CRDs), never by importing KubeSwift's Go packages. That
boundary started as a licence requirement: KubeSwift was AGPL-3.0 until v0.26.0, which
relicensed it under Apache-2.0. It is now a design choice: the provider has no Go
dependency on KubeSwift and works across KubeSwift versions. See
[`docs/design/capi-kubeswift-architecture.md`](docs/design/capi-kubeswift-architecture.md).

## Compatibility

| Provider | Cluster API contract | Built against Cluster API | KubeSwift |
|----------|----------------------|---------------------------|-----------|
| v0.6.x | v1beta2 | v1.15 | v0.13.12 or later; v0.15.0+ recommended; `tenant-csi` flavor: v0.31.0+ |
| v0.5.x | v1beta2 | v1.14 | v0.13.12 or later; v0.15.0+ recommended |
| v0.4.x | v1beta2 | v1.14 | v0.13.12 or later; v0.15.0+ recommended |
| v0.3.x | v1beta2 | v1.13 | v0.13.12 or later; v0.15.0+ recommended |
| v0.2.x | v1beta2 | v1.13 | v0.13.x–v0.16.x |

The KubeSwift column for v0.3.x through v0.6.x is checked against the KubeSwift API up to
v0.31.0 (CRDs, admission and changelog; since v0.16.2 the SwiftGuest API only gained
optional fields and the SwiftSeedProfile API is unchanged), and the e2e suite runs against
v0.31.0's CRDs. v0.5.0 also runs against a live KubeSwift v0.30.0 on a development
management cluster, and v0.6.0 has built real default and `multi-node` workload clusters
on KubeSwift v0.31.0 and Cluster API v1.15.0 (with the workaround below).

**Known issue: `mode: Service` needs a KubeSwift release after v0.31.0.** Up to and
including v0.31.0, KubeSwift's port exposure DNATs *every* packet to an exposed port,
including the guest's own outbound traffic, back into the guest
([kubeswift-io/kubeswift#1051](https://github.com/kubeswift-io/kubeswift/issues/1051)).
A control-plane machine exposes 6443 in `mode: Service`, so it cannot reach its own
endpoint Service, and `kubeadm init` times out at `upload-config` (*could not bootstrap
the admin user in file admin.conf ... context deadline exceeded*). The fix
([kubeswift-io/kubeswift#1052](https://github.com/kubeswift-io/kubeswift/pull/1052)) is
merged and ships in the first KubeSwift release after v0.31.0. Until then, use
`mode: External` with an endpoint you provide: the provider exposes no port on the
control-plane machine in that mode, so the bug does not apply.

## Install (clusterctl)

Add the provider to `~/.cluster-api/clusterctl.yaml`:

```yaml
providers:
  - name: kubeswift-io
    url: https://github.com/kubeswift-io/cluster-api-provider-kubeswift/releases/latest/infrastructure-components.yaml
    type: InfrastructureProvider
```

On a management cluster that already runs KubeSwift and cert-manager:

```sh
clusterctl init --infrastructure kubeswift-io
```

Keep the `providers` entry in `clusterctl.yaml` after installing: kubeswift-io is not in
clusterctl's built-in provider list, so `clusterctl upgrade` also needs it to find new
releases (without it, both `plan` and `apply` fail with *failed to get configuration for
the InfrastructureProvider with name kubeswift-io*).

## Upgrade (clusterctl)

See what is installed and what each provider can move to:

```sh
clusterctl upgrade plan
```

Upgrade every provider to the latest release for the contract (what `plan` suggests):

```sh
clusterctl upgrade apply --contract v1beta2
```

Or upgrade only this provider. `upgrade apply` takes `namespace/provider:version`, not
the bare name `init` takes:

```sh
clusterctl upgrade apply --infrastructure capks-system/kubeswift-io:v0.6.0
```

Read the release's [CHANGELOG](CHANGELOG.md) entry first: it lists the minimum KubeSwift
version and anything that changes on upgrade.

Generate a workload cluster. `mode: Service` (the default in the shipped template)
makes the provider mint the control-plane endpoint as a Service, so no OVN or VIP is
required. On KubeSwift v0.31.0 or earlier it hits a KubeSwift bug; see the
[known issue](#compatibility) under Compatibility.

```sh
clusterctl generate cluster my-cluster \
  --infrastructure kubeswift-io \
  --kubernetes-version v1.34.0 \
  --control-plane-machine-count 1 \
  --worker-machine-count 2 | kubectl apply -f -
```

Prerequisites on the management cluster: KubeSwift (v0.13.12 or later, v0.15.0+
recommended; install it before the provider, which watches its CRDs), cert-manager, a Ready `SwiftImage`
(the template defaults to `ubuntu-noble`), and cluster-scoped `SwiftGuestClass`es
(`capi-controlplane`, `capi-worker`). Install a CNI on the workload cluster once its
control plane is up. Workload pod/service CIDRs must not overlap the management
cluster's or the guest NAT range — see [`templates/cluster-template.yaml`](templates/cluster-template.yaml).

### Multi-node workload clusters

When workload nodes must reach each other across management-cluster nodes, use the
`multi-node` flavor. It attaches a secondary routable interface to every node
(`nodeNetworkRef`) and points kubelet `--node-ip` and the apiserver
`--advertise-address` at that address — without which every node advertises the same
node-local NAT IP and worker pods resolving `kubernetes.default` reach their own NAT:

```sh
KUBESWIFT_CONTROL_PLANE_NETWORK=sec-net KUBESWIFT_WORKER_NETWORK=sec-net \
clusterctl generate cluster my-cluster \
  --infrastructure kubeswift-io --flavor multi-node \
  --kubernetes-version v1.34.0 \
  --control-plane-machine-count 1 \
  --worker-machine-count 2 | kubectl apply -f -
```

Point both variables at the same `NetworkAttachmentDefinition` when one L2 segment
spans every node (an OVN-Kubernetes secondary UDN, say), or at different NADs when the
segment is assembled from per-node bridge NADs. Validated on OVN-Kubernetes and on
Calico with a VXLAN-mesh bridge NAD.

On a single-control-plane cluster, pods scheduled on the control plane can hit a
service hairpin reaching the apiserver — see
[single-control-plane-hairpin.md](docs/operations/single-control-plane-hairpin.md).

### Persistent volumes (tenant CSI)

The `tenant-csi` flavor is `multi-node` plus KubeSwift's tenant CSI driver
(`csi.kubeswift.io`): workload-cluster PersistentVolumes backed by the management
cluster's storage, hot-plugged into the node VM that runs the pod. It enables the
KubeSwift guest agent on every machine (`backend.swiftGuest.guestAgent`, installed
from the seed disk at boot), runs the driver's controller plugin next to the
cluster's VMs, and installs the node plugin and a default `kubeswift` StorageClass in
the workload cluster with a ClusterResourceSet.

```sh
KUBESWIFT_CONTROL_PLANE_NETWORK=sec-net KUBESWIFT_WORKER_NETWORK=sec-net \
KUBESWIFT_CSI_IMAGE=ghcr.io/kubeswift-io/kubeswift/kubeswift-csi:<kubeswift-version> \
KUBESWIFT_CSI_STORAGE_CLASS=longhorn \
clusterctl generate cluster my-cluster \
  --infrastructure kubeswift-io --flavor tenant-csi \
  --kubernetes-version v1.34.0 \
  --control-plane-machine-count 1 \
  --worker-machine-count 2 | kubectl apply -f -
```

Needs KubeSwift with volume hotplug enabled (`swiftGuest.volumeHotplug.enabled`) and
the `kubeswift-csi` image, published since KubeSwift v0.31.0.
`KUBESWIFT_CSI_STORAGE_CLASS` must provision Block volumes through CSI;
`KUBESWIFT_CSI_ACCESS_MODE=ReadWriteMany` makes the volumes RWX on the management
side. See KubeSwift's `docs/storage/tenant-csi.md`.

**Deleting a cluster does not delete its volumes.** Cluster API deletes the machines,
but the volumes' claims and the flavor's CSI objects in the management cluster belong to
no Cluster API object, so they stay. To delete the data too, delete the workload
cluster's PersistentVolumeClaims first, while the driver can still detach them and
delete their management-cluster claims. Then delete the cluster and the CSI objects:

```sh
kubectl delete cluster my-cluster -n my-namespace

kubectl delete -n my-namespace \
  deployment/my-cluster-csi-controller serviceaccount/my-cluster-csi-controller \
  role/my-cluster-csi-controller rolebinding/my-cluster-csi-controller \
  configmap/my-cluster-kubeswift-csi clusterresourceset/my-cluster-kubeswift-csi
```

If the cluster is already gone, its claims and stale `SwiftVolumeAttachment`s are still
there, labelled with its name. List them, then delete them. **This destroys the data** if
their StorageClass reclaims with `Delete`:

```sh
kubectl get swiftvolumeattachments,pvc -n my-namespace -l csi.kubeswift.io/cluster=my-cluster
kubectl delete swiftvolumeattachments,pvc -n my-namespace -l csi.kubeswift.io/cluster=my-cluster
```

## Machine options

`spec.backend.swiftGuest` on a `KubeSwiftMachine` (or the `spec.template.spec` of a
`KubeSwiftMachineTemplate`) maps onto the machine's SwiftGuest:

| Field | What it does |
|-------|--------------|
| `imageRef` | The `SwiftImage` the VM boots from, in the machine's namespace. It must be Ready. |
| `guestClassRef` | The cluster-scoped `SwiftGuestClass` that sizes the VM (CPU, memory, root disk). |
| `storageClassName` | Overrides the root disk's StorageClass. Empty inherits the image's. |
| `networkRef` | Puts the VM's **primary** interface on a NetworkAttachmentDefinition instead of the node-local network. |
| `nodeNetworkRef` | Adds a **secondary**, routable interface for the node datapath, used by the `multi-node` flavor. The primary stays node-local, so the control-plane endpoint keeps working. |
| `interfaces` | An explicit NIC list, for machines that need more than the two shapes above. Exclusive with `networkRef` and `nodeNetworkRef`. |
| `nodeName` | Pins the VM to a named node of the management cluster, bypassing the scheduler. Cannot be combined with `gpu`. |
| `gpu` | A whole passthrough GPU (`pcie` tier), allocated through DRA (`resourceClaimTemplateName`, recommended, or `resourceClaimName`) or KubeSwift's native `gpuProfileRef`. |
| `guestAgent.enabled` | Turns on KubeSwift's in-guest agent. The node's bootstrap must install it from the seed disk, as the `tenant-csi` flavor does. |

The API server checks `interfaces` when the object is applied:
- exactly one interface sets `primary: true`, and it carries the default route, on its
  `networkRef` or, without one, on the node-local network;
- every other interface sets a `networkRef`;
- names are unique, and there are at most 16 interfaces.

KubeSwift gives a NAD's IP to at most one secondary interface, so further secondaries
should use NADs without IPAM and be configured by the guest. For example, a worker with a
node-local primary, a routable node interface and a storage interface:

```yaml
apiVersion: infrastructure.cluster.x-k8s.io/v1alpha1
kind: KubeSwiftMachineTemplate
metadata:
  name: my-cluster-md-storage
spec:
  template:
    spec:
      backend:
        type: SwiftGuest
        swiftGuest:
          imageRef: ubuntu-noble
          guestClassRef: capi-worker
          interfaces:
            - name: mgmt
              primary: true              # node-local; keeps the endpoint reachable
            - name: node
              networkRef: node-net       # NAD with IPAM: the routable node address
            - name: storage
              networkRef: storage-net    # NAD without IPAM, configured in the guest
```

`interfaces` with a node-local primary and one routable secondary is the explicit form of
`nodeNetworkRef`, and the `multi-node` flavor's bootstrap handles both. It brings up
every interface that has no address over DHCP, without taking routes or DNS from it. It
then sets kubelet `--node-ip` to the first global address that is not on the
default-route interface. With more than one addressed secondary, list the node interface
first.

## Build

```sh
make generate manifests   # deepcopy + CRDs from the Go types
make build                # compile the manager
make test                 # unit tests (envtest)
make build-installer      # render dist/install.yaml (the release components manifest)
```

The e2e suite (`make test-e2e`) runs in its own Kind cluster, `capks-test-e2e`, through
its own kubeconfig (`bin/capks-test-e2e.kubeconfig`), so it never touches your current
kubectl context. It installs Cluster API with clusterctl and KubeSwift's CRDs — not
KubeSwift itself, so the suite plays KubeSwift's part by writing SwiftGuest status —
then deploys the provider and drives a Machine through it. Remove the cluster with
`make cleanup-test-e2e`. Needs Docker and Kind.

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
