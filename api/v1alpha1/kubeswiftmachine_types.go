package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
)

// MachineBackendType selects the KubeSwift resource that backs a KubeSwiftMachine.
// +kubebuilder:validation:Enum=SwiftGuest
type MachineBackendType string

const (
	// SwiftGuestBackendType backs the machine with a full SwiftGuest VM (disk boot,
	// cloud-init, routable IP, persistent disk) — the only KubeSwift substrate that
	// can be a persistent Kubernetes node. SwiftSandbox / SwiftSandboxPool are not
	// valid node backends (ephemeral rootfs + tmpfs overlay, no cloud-init).
	SwiftGuestBackendType MachineBackendType = "SwiftGuest"
)

// KubeSwiftMachineSpec defines the desired state of KubeSwiftMachine.
type KubeSwiftMachineSpec struct {
	// providerID must match the provider ID on the Node backing this machine, in
	// the form "kubeswift://<guest-namespace>/<guest-name>". The controller sets it
	// once the backing resource is provisioned; the Cluster API Machine controller
	// surfaces it on the Machine. Cluster API infrastructure-provider contract field.
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=512
	ProviderID string `json:"providerID,omitempty"`

	// backend selects and configures the KubeSwift resource that backs this machine.
	// The config matching backend.type must be set. Today only "SwiftGuest" is a
	// valid node backend; the discriminator exists so a future feasible substrate
	// can be added without an API break.
	Backend MachineBackend `json:"backend"`
}

// MachineBackend is a discriminated union selecting the KubeSwift resource that
// backs a KubeSwiftMachine.
type MachineBackend struct {
	// type is the backend kind. Only "SwiftGuest" is currently supported.
	// +kubebuilder:default=SwiftGuest
	Type MachineBackendType `json:"type"`

	// swiftGuest configures the SwiftGuest (full VM) backend. Required when
	// type is "SwiftGuest".
	// +optional
	SwiftGuest *SwiftGuestBackend `json:"swiftGuest,omitempty"`
}

// SwiftGuestBackend configures a machine backed by a SwiftGuest VM.
// +kubebuilder:validation:XValidation:rule="!has(self.interfaces) || size(self.interfaces) == 0 || ((!has(self.networkRef) || size(self.networkRef) == 0) && (!has(self.nodeNetworkRef) || size(self.nodeNetworkRef) == 0))",message="interfaces cannot be combined with networkRef or nodeNetworkRef"
type SwiftGuestBackend struct {
	// imageRef names the SwiftImage the VM boots from (disk boot). It references a
	// SwiftImage by name in the guest namespace, which must be Ready before boot.
	// +optional
	ImageRef string `json:"imageRef,omitempty"`

	// guestClassRef names the cluster-scoped SwiftGuestClass that supplies the VM's
	// CPU, memory, and root-disk sizing (SwiftGuest carries no inline sizing).
	// +optional
	GuestClassRef string `json:"guestClassRef,omitempty"`

	// networkRef optionally attaches the VM's primary interface to a named network
	// (a NetworkAttachmentDefinition). Empty uses the default node-local network.
	// +optional
	NetworkRef string `json:"networkRef,omitempty"`

	// nodeNetworkRef optionally attaches a SECONDARY interface to a named routable
	// network (a NetworkAttachmentDefinition — e.g. an OVN-Kubernetes secondary UDN)
	// that carries the workload node datapath: apiserver<->kubelet and the pod overlay,
	// with unique cross-node-routable IPs. The primary interface stays node-local (nat),
	// so the control-plane endpoint remains reachable from the management cluster (no
	// proxy). Each node's kubelet --node-ip must be set to this interface's address (a
	// bootstrap step). Use this for multi-node clusters when the primary pod network is
	// not itself node-routable. Composes with a Service-backed control-plane endpoint;
	// unlike networkRef (which makes the named network the guest's *primary*), it does
	// not isolate the apiserver from the management controllers.
	// +optional
	NodeNetworkRef string `json:"nodeNetworkRef,omitempty"`

	// interfaces optionally gives the VM an explicit list of NICs, passed through
	// to the SwiftGuest's spec.interfaces, for machines that need more than the two
	// shapes networkRef and nodeNetworkRef cover (e.g. management, storage and a
	// provider trunk). Exactly one interface must be primary: it carries the guest's
	// default route, either on its networkRef or, without one, on the node-local
	// network. Every other interface must set a networkRef. KubeSwift hands a NAD's
	// IP to at most one secondary interface; further secondaries should ride NADs
	// without IPAM and be configured by the guest.
	//
	// Mutually exclusive with networkRef and nodeNetworkRef.
	// +optional
	// +listType=map
	// +listMapKey=name
	// +kubebuilder:validation:MaxItems=16
	// +kubebuilder:validation:XValidation:rule="size(self) == 0 || self.exists_one(i, has(i.primary) && i.primary)",message="exactly one interface must set primary"
	Interfaces []SwiftGuestInterface `json:"interfaces,omitempty"`

	// nodeName pins this machine's VM to a named Kubernetes node in the
	// infrastructure cluster, for the cases where placement is not the scheduler's
	// to choose: a host with the hardware, a licence bound to a machine, storage
	// that only one node can serve, or a node-local network the VM must share with
	// something else.
	//
	// KubeSwift implements it by writing pod.spec.nodeName on the launcher pod, so
	// the scheduler is bypassed entirely and a bad fit is rejected by the kubelet in
	// seconds instead of sitting Pending.
	//
	// That is also why it cannot be combined with gpu: a DRA claim is allocated BY
	// the scheduler, so bypassing it would leave the claim unallocated and the VM
	// with no device, and a native gpuProfileRef is placed by KubeSwift's own
	// allocation, which this would have to agree with by luck. A GPU machine is
	// already pinned — by where its device is.
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	NodeName string `json:"nodeName,omitempty"`

	// gpu optionally gives this machine a whole passthrough GPU, making it a
	// GPU-capable Kubernetes worker.
	//
	// KubeSwift owns the physical device: it binds it to vfio-pci and passes it
	// into the VM. What runs INSIDE the guest — a device plugin, a fractional GPU
	// sharer such as HAMi, a plain CUDA workload — is the workload cluster's
	// business and nothing to do with this provider.
	//
	// A GPU machine is a disk boot (KubeSwift makes GPU passthrough mutually
	// exclusive with kernel boot), and only the pcie tier is supported: the HGX
	// tiers need QEMU plus a host Fabric Manager, and KubeSwift rejects hgx-full at
	// allocation.
	// +optional
	GPU *SwiftGuestGPU `json:"gpu,omitempty"`

	// storageClassName optionally overrides the StorageClass for the VM's root
	// disk. Empty inherits the source SwiftImage's class (KubeSwift's default).
	// Set this when the image's class does not fit the target cluster -- e.g. to
	// pin a 1-replica class on storage that cannot hold the image class's replica
	// count, or to place node disks on a specific backend. Applies to the
	// controller-created root-disk PVC only.
	// +optional
	StorageClassName string `json:"storageClassName,omitempty"`

	// guestAgent enables KubeSwift's in-guest agent on this machine's VM
	// (SwiftGuest spec.guestAgent). KubeSwift adds a vsock device and drops the
	// agent binary onto the NoCloud seed disk; the node's bootstrap must install
	// and start it (the tenant-csi template flavor does, in preKubeadmCommands).
	//
	// The KubeSwift tenant CSI driver (csi.kubeswift.io) needs it: a volume is
	// detached from a node only once the agent reports the disk no longer in use.
	// +optional
	GuestAgent *SwiftGuestAgent `json:"guestAgent,omitempty"`
}

// SwiftGuestAgent configures KubeSwift's in-guest agent.
type SwiftGuestAgent struct {
	// enabled turns the agent on.
	// +optional
	Enabled bool `json:"enabled,omitempty"`
}

// SwiftGuestInterface is one NIC of a SwiftGuest-backed machine.
// +kubebuilder:validation:XValidation:rule="(has(self.primary) && self.primary) || (has(self.networkRef) && size(self.networkRef) > 0)",message="a secondary interface must set networkRef"
type SwiftGuestInterface struct {
	// name is the interface name, unique within the machine.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	Name string `json:"name"`

	// networkRef names the NetworkAttachmentDefinition, in the guest namespace,
	// the interface rides. Empty puts it on the node-local network, which only the
	// primary interface may do.
	// +optional
	NetworkRef string `json:"networkRef,omitempty"`

	// primary marks the interface that carries the guest's address and default
	// route. Exactly one interface must set it.
	// +optional
	Primary bool `json:"primary,omitempty"`
}

// GPUTierPCIe is the only supported GPU tier: Cloud Hypervisor with a flat PCI
// topology. The HGX tiers need QEMU plus a host Fabric Manager, and KubeSwift
// rejects hgx-full at allocation.
const GPUTierPCIe = "pcie"

// SwiftGuestGPU requests a whole passthrough GPU for a machine. Exactly one
// allocation backend is used, mirroring KubeSwift's own rule.
type SwiftGuestGPU struct {
	// resourceClaimTemplateName selects the DRA backend: the launcher pod carries a
	// ResourceClaim minted from this template, and the kube-scheduler plus a DRA
	// driver allocate the device at pod-schedule time. Recommended.
	//
	// Mutually exclusive with resourceClaimName and gpuProfileRef.
	// +optional
	ResourceClaimTemplateName string `json:"resourceClaimTemplateName,omitempty"`

	// resourceClaimName selects the DRA backend using a pre-created, SHARED
	// ResourceClaim. A VFIO device can back only one running VM, so this is only
	// correct when exactly one machine references the claim.
	//
	// Mutually exclusive with resourceClaimTemplateName and gpuProfileRef.
	// +optional
	ResourceClaimName string `json:"resourceClaimName,omitempty"`

	// requestName is the device-request name inside the claim to read the
	// allocation result back from. Defaults to KubeSwift's own default ("gpu").
	// +optional
	RequestName string `json:"requestName,omitempty"`

	// gpuProfileRef selects KubeSwift's NATIVE allocation backend: a
	// SwiftGPUProfile in the guest namespace, with the SwiftGPU controller picking
	// node and devices before the pod exists.
	//
	// Mutually exclusive with the two claim references.
	// +optional
	GPUProfileRef string `json:"gpuProfileRef,omitempty"`

	// tier selects hypervisor and firmware. Only pcie (Cloud Hypervisor) is
	// supported here.
	// +kubebuilder:validation:Enum=pcie
	// +kubebuilder:default=pcie
	// +optional
	Tier string `json:"tier,omitempty"`

	// hugepages sizes the GPU memory hugepage backing ("1Gi", "2Mi", or empty).
	// +kubebuilder:validation:Enum="";"1Gi";"2Mi"
	// +optional
	Hugepages string `json:"hugepages,omitempty"`
}

// KubeSwiftMachineStatus defines the observed state of KubeSwiftMachine.
type KubeSwiftMachineStatus struct {
	// initialization reports the KubeSwiftMachine initialization state.
	// Part of the Cluster API infrastructure-provider contract (v1beta2).
	// +optional
	Initialization InitializationStatus `json:"initialization,omitempty"`

	// addresses lists the addresses assigned to the VM, surfaced to the Machine.
	// +optional
	Addresses []clusterv1.MachineAddress `json:"addresses,omitempty"`

	// failureDomain is the failure domain the VM was actually placed in, surfaced
	// to the Machine.
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=256
	FailureDomain string `json:"failureDomain,omitempty"`

	// conditions represents the observations of the KubeSwiftMachine's state.
	// A condition of type "Ready" is mirrored into the Machine's InfrastructureReady
	// condition. Per the v1beta2 contract, terminal failures are surfaced via
	// conditions (there is no failureReason/failureMessage).
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:storageversion
// +kubebuilder:resource:path=kubeswiftmachines,scope=Namespaced,categories=cluster-api
// +kubebuilder:printcolumn:name="Provisioned",type=boolean,JSONPath=".status.initialization.provisioned",description="VM is provisioned and running"
// +kubebuilder:printcolumn:name="Backend",type=string,JSONPath=".spec.backend.type",description="Machine backend"
// +kubebuilder:printcolumn:name="ProviderID",type=string,JSONPath=".spec.providerID",description="Provider ID"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"

// KubeSwiftMachine is the Schema for the kubeswiftmachines API. It is the
// infrastructure counterpart of a Cluster API Machine, backed by a KubeSwift VM.
type KubeSwiftMachine struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   KubeSwiftMachineSpec   `json:"spec,omitempty"`
	Status KubeSwiftMachineStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// KubeSwiftMachineList contains a list of KubeSwiftMachine.
type KubeSwiftMachineList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []KubeSwiftMachine `json:"items"`
}

func init() {
	objectTypes = append(objectTypes, &KubeSwiftMachine{}, &KubeSwiftMachineList{})
}
