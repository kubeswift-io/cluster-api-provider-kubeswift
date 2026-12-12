// Package backend abstracts the KubeSwift resource that backs a KubeSwiftMachine.
//
// A KubeSwiftMachine's spec.backend selects a backend (today only SwiftGuest;
// SwiftSandbox/SwiftSandboxPool are not node backends, ephemeral rootfs + no
// cloud-init). Each backend creates, reconciles, and deletes its KubeSwift resource
// through the Kubernetes API — never by importing KubeSwift's Go packages, so the
// provider carries no Go dependency on KubeSwift (see
// docs/design/capi-kubeswift-architecture.md §4) — and maps the
// resource's state back onto the one Cluster API contract surface (providerID,
// initialization.provisioned, addresses).
package backend

import (
	"context"

	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"

	infrav1 "github.com/kubeswift-io/cluster-api-provider-kubeswift/api/v1alpha1"
)

// Request carries everything a Backend needs to reconcile the resource backing a
// machine.
type Request struct {
	// Machine is the KubeSwiftMachine being reconciled.
	Machine *infrav1.KubeSwiftMachine
	// Cluster is the owning Cluster API Cluster.
	Cluster *clusterv1.Cluster
	// CAPIMachine is the owning Cluster API Machine.
	CAPIMachine *clusterv1.Machine
	// BootstrapDataSecretName names the Machine's bootstrap data secret (in
	// GuestNamespace), whose BootstrapDataSecretKey holds the cloud-init produced by
	// the bootstrap provider. The backend references the secret rather than copying
	// its content, so the join credentials it carries stay in a Secret.
	BootstrapDataSecretName string
	// GuestNamespace is the namespace in which the backing KubeSwift resource is
	// created.
	GuestNamespace string
	// ProviderID is the provider ID the controller has assigned to this machine
	// (scheme "kubeswift://<namespace>/<name>"). The backend injects it into the
	// node via the bootstrap data so the Node registers with a matching ID.
	ProviderID string
	// ControlPlaneExposure, when non-nil, asks the backend to expose the backing VM's
	// API-server port through KubeSwift's in-pod DNAT and to stamp the VM with the label
	// the KubeSwiftCluster's endpoint Service selects. The machine controller sets it
	// only for control-plane machines when the cluster uses Service-backed endpoint
	// provisioning (endpoint.mode=Service).
	ControlPlaneExposure *ControlPlaneExposure
}

// ControlPlaneExposure tells a backend how to make a control-plane VM's API server
// reachable through the KubeSwiftCluster's endpoint Service.
type ControlPlaneExposure struct {
	// PoolLabel is the value of the KubeSwift pool-selector label stamped on the VM; the
	// KubeSwiftCluster's Service selects the launcher pods carrying it. (This is the only
	// guest-settable label KubeSwift propagates to the launcher pod.)
	PoolLabel string
	// Port is the API-server port exposed via in-pod DNAT (pod:Port -> vm:Port).
	Port int32
}

// Result reports the outcome of a Backend reconcile.
type Result struct {
	// Provisioned is true once the backing resource is running and usable as a node.
	Provisioned bool
	// Addresses are the backing resource's node addresses.
	Addresses []clusterv1.MachineAddress
	// Requeue asks the caller to requeue, e.g. while waiting for the VM's IP.
	Requeue bool
	// WaitingReason and WaitingMessage, when set on an unprovisioned result, say why
	// the backing resource is not usable yet. Unset, the caller reports a generic
	// provisioning reason.
	WaitingReason  string
	WaitingMessage string
}

// BootstrapDataSecretKey is the key of a Cluster API bootstrap data secret that
// holds the cloud-init.
const BootstrapDataSecretKey = "value"

// Backend reconciles the KubeSwift resource that backs a KubeSwiftMachine.
type Backend interface {
	// Type is the machine-backend discriminator this backend implements.
	Type() infrav1.MachineBackendType

	// Reconcile ensures the backing resource exists for the machine and reports its
	// provisioning state and addresses.
	Reconcile(ctx context.Context, req Request) (Result, error)

	// Delete tears down the backing resource. It returns done=false to signal the
	// caller to requeue until deletion completes.
	Delete(ctx context.Context, req Request) (done bool, err error)
}
