// Package hypervisor abstracts real KVM/QEMU/libvirt domain lifecycle operations.
package hypervisor

import (
	"context"
	"errors"

	"github.com/sparkve/sparkved/internal/models"
)

// ErrUnavailable is returned whenever real KVM/QEMU/libvirt infrastructure is absent.
var ErrUnavailable = errors.New("hypervisor driver unavailable: KVM/QEMU/libvirt not connected")

// Capabilities describes real probed hypervisor capabilities on a node.
type Capabilities struct {
	KVMAvailable     bool   `json:"kvmAvailable"`
	QEMUPath         string `json:"qemuPath,omitempty"`
	LibvirtConnected bool   `json:"libvirtConnected"`
	OVMFAvailable    bool   `json:"ovmfAvailable"`
	SWTPMAvailable   bool   `json:"swtpmAvailable"`
	Reason           string `json:"reason"`
}

// MigrationRequest defines parameters for offline, pre-copy, or post-copy live migration.
type MigrationRequest struct {
	VMID         string `json:"vmId"`
	TargetNodeID string `json:"targetNodeId"`
	Mode         string `json:"mode"`
	Encrypted    bool   `json:"encrypted"`
	BandwidthMB  int    `json:"bandwidthMb"`
}

// Driver abstracts real hypervisor lifecycle backends (libvirt + QEMU/KVM, native QMP).
// Implementations MUST reflect observed hypervisor state and MUST NEVER simulate execution.
type Driver interface {
	Capabilities(ctx context.Context) (Capabilities, error)
	ListDomains(ctx context.Context) ([]models.VMInstance, error)
	CreateDomain(ctx context.Context, vm models.VMInstance) error
	CreateDomainWithSeed(ctx context.Context, vm models.VMInstance, seedISOPath string) error
	UpdateDomainResources(ctx context.Context, id string, vcpus, memoryGB int) error
	StartDomain(ctx context.Context, id string) error
	ShutdownDomain(ctx context.Context, id string, force bool) error
	RebootDomain(ctx context.Context, id string, force bool) error
	SuspendDomain(ctx context.Context, id string) error
	ResumeDomain(ctx context.Context, id string) error
	DeleteDomain(ctx context.Context, id string) error
	MigrateDomain(ctx context.Context, req MigrationRequest) error
	CreateSnapshot(ctx context.Context, vmID string, snapName string) error
	RollbackSnapshot(ctx context.Context, vmID string, snapName string) error
}

// UnavailableDriver is a fail-closed implementation used when no real hypervisor backend is configured.
type UnavailableDriver struct {
	Reason string
}

func (d *UnavailableDriver) err() error {
	if d.Reason != "" {
		return errors.New("hypervisor driver unavailable: " + d.Reason)
	}
	return ErrUnavailable
}

// Capabilities implements Driver by returning the unavailable error.
func (d *UnavailableDriver) Capabilities(_ context.Context) (Capabilities, error) {
	return Capabilities{Reason: d.Reason}, d.err()
}

// ListDomains implements Driver by returning the unavailable error.
func (d *UnavailableDriver) ListDomains(_ context.Context) ([]models.VMInstance, error) {
	return nil, d.err()
}

// CreateDomain implements Driver by returning the unavailable error.
func (d *UnavailableDriver) CreateDomain(_ context.Context, _ models.VMInstance) error {
	return d.err()
}

// CreateDomainWithSeed implements Driver by returning the unavailable error.
func (d *UnavailableDriver) CreateDomainWithSeed(_ context.Context, _ models.VMInstance, _ string) error {
	return d.err()
}

// UpdateDomainResources implements Driver by returning the unavailable error.
func (d *UnavailableDriver) UpdateDomainResources(_ context.Context, _ string, _, _ int) error {
	return d.err()
}

// StartDomain implements Driver by returning the unavailable error.
func (d *UnavailableDriver) StartDomain(_ context.Context, _ string) error {
	return d.err()
}

// ShutdownDomain implements Driver by returning the unavailable error.
func (d *UnavailableDriver) ShutdownDomain(_ context.Context, _ string, _ bool) error {
	return d.err()
}

// RebootDomain implements Driver by returning the unavailable error.
func (d *UnavailableDriver) RebootDomain(_ context.Context, _ string, _ bool) error {
	return d.err()
}

// SuspendDomain implements Driver by returning the unavailable error.
func (d *UnavailableDriver) SuspendDomain(_ context.Context, _ string) error {
	return d.err()
}

// ResumeDomain implements Driver by returning the unavailable error.
func (d *UnavailableDriver) ResumeDomain(_ context.Context, _ string) error {
	return d.err()
}

// DeleteDomain implements Driver by returning the unavailable error.
func (d *UnavailableDriver) DeleteDomain(_ context.Context, _ string) error {
	return d.err()
}

// MigrateDomain implements Driver by returning the unavailable error.
func (d *UnavailableDriver) MigrateDomain(_ context.Context, _ MigrationRequest) error {
	return d.err()
}

// CreateSnapshot implements Driver by returning the unavailable error.
func (d *UnavailableDriver) CreateSnapshot(_ context.Context, _ string, _ string) error {
	return d.err()
}

// RollbackSnapshot implements Driver by returning the unavailable error.
func (d *UnavailableDriver) RollbackSnapshot(_ context.Context, _ string, _ string) error {
	return d.err()
}
