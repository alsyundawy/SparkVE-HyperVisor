// Package hypervisor abstracts real KVM/QEMU/libvirt domain lifecycle operations.
package hypervisor

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/agent"
	"github.com/sparkve/sparkved/internal/models"
)

const (
	defaultVMDir  = "/sparkve-zfs/vms"
	defaultISODir = "/sparkve-zfs/isos"
)

var (
	vcpuElemRe       = regexp.MustCompile(`(?i)<vcpu([^>]*)>\s*[0-9]+\s*</vcpu>`)
	memoryElemRe     = regexp.MustCompile(`(?i)<memory([^>]*)>\s*[0-9]+\s*</memory>`)
	currentMemElemRe = regexp.MustCompile(`(?i)<currentMemory([^>]*)>\s*[0-9]+\s*</currentMemory>`)
)

// ResolveVMDir returns the configured absolute directory for local VM disk files.
func ResolveVMDir() (string, error) {
	dir := strings.TrimSpace(os.Getenv("SPARKVE_VM_DIR"))
	if dir == "" {
		dir = defaultVMDir
	}
	return filepath.Abs(dir)
}

// ResolveISODir returns the configured absolute directory for ISO and Cloud-Init seed images.
func ResolveISODir() (string, error) {
	dir := strings.TrimSpace(os.Getenv("SPARKVE_ISO_DIR"))
	if dir == "" {
		dir = defaultISODir
	}
	return filepath.Abs(dir)
}

// ProvisionDomainDisk allocates a real sparse qcow2/raw disk via qemu-img or a Ceph-RBD v2 volume.
// Never overwrites existing disks; returns a cleanup callback to undo allocation on define failure.
func ProvisionDomainDisk(ctx context.Context, vm models.VMInstance) (cleanup func(), err error) {
	if !safeDomainNameRe.MatchString(vm.Name) || strings.Contains(vm.Name, "..") {
		return nil, fmt.Errorf("invalid domain name")
	}
	if vm.DiskGB < 1 || vm.DiskGB > 65536 {
		return nil, fmt.Errorf("diskGb must be between 1 and 65536")
	}
	diskFmt := strings.ToLower(strings.TrimSpace(vm.DiskFormat))
	if diskFmt == "" {
		diskFmt = "qcow2"
	}

	if diskFmt == "rbd" {
		pool := strings.TrimSpace(vm.StoragePool)
		if pool == "" {
			pool = "sparkve-rbd"
		}
		if err := agent.CreateRBDImage(ctx, pool, vm.Name, vm.DiskGB); err != nil {
			return nil, err
		}
		return func() {
			cleanCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = agent.DeleteRBDImage(cleanCtx, pool, vm.Name)
		}, nil
	}

	if diskFmt != "qcow2" && diskFmt != "raw" {
		return nil, fmt.Errorf("unsupported disk format %q", diskFmt)
	}
	if _, lookErr := exec.LookPath("qemu-img"); lookErr != nil {
		return nil, fmt.Errorf("qemu-img binary not installed")
	}
	vmDir, dirErr := ResolveVMDir()
	if dirErr != nil {
		return nil, fmt.Errorf("unable to resolve VM disk directory")
	}
	root, openErr := os.OpenRoot(vmDir)
	if openErr != nil {
		return nil, fmt.Errorf("VM disk directory unavailable: %s", vmDir)
	}
	defer func() { _ = root.Close() }()

	filename := vm.Name + "." + diskFmt
	if _, statErr := root.Stat(filename); statErr == nil {
		return nil, fmt.Errorf("disk file %q already exists", filename)
	}
	diskPath := filepath.Join(vmDir, filename)
	sizeArg := strconv.Itoa(vm.DiskGB) + "G"

	cCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	// #nosec G204 -- constant binary, zero shell; diskFmt is allowlisted (qcow2|raw), filename matches safeDomainNameRe, sizeArg is bounded integer+G.
	if out, cmdErr := exec.CommandContext(cCtx, "qemu-img", "create", "-f", diskFmt, diskPath, sizeArg).CombinedOutput(); cmdErr != nil {
		return nil, fmt.Errorf("qemu-img create failed: %s", strings.TrimSpace(string(out)))
	}
	return func() {
		if r, e := os.OpenRoot(vmDir); e == nil {
			_ = r.Remove(filename)
			_ = r.Close()
		}
	}, nil
}

// BuildCloudInitISO writes validated user-data & meta-data into a private 0700 temp directory
// and builds a NoCloud seed ISO confined inside SPARKVE_ISO_DIR using cloud-localds or genisoimage.
func BuildCloudInitISO(ctx context.Context, vmName, userData, hostname string) (isoPath string, cleanup func(), err error) {
	if !safeDomainNameRe.MatchString(vmName) || strings.Contains(vmName, "..") {
		return "", nil, fmt.Errorf("invalid domain name")
	}
	host := strings.TrimSpace(hostname)
	if host == "" {
		host = vmName
	}
	if !safeDomainNameRe.MatchString(host) || strings.Contains(host, "..") {
		return "", nil, fmt.Errorf("invalid guest hostname")
	}
	if len(userData) < 10 || len(userData) > 65536 {
		return "", nil, fmt.Errorf("cloud-init user-data size out of bounds")
	}

	isoDir, dirErr := ResolveISODir()
	if dirErr != nil {
		return "", nil, fmt.Errorf("unable to resolve ISO directory")
	}
	root, openErr := os.OpenRoot(isoDir)
	if openErr != nil {
		return "", nil, fmt.Errorf("ISO directory unavailable: %s", isoDir)
	}
	defer func() { _ = root.Close() }()

	seedName := vmName + "-seed.iso"
	if _, statErr := root.Stat(seedName); statErr == nil {
		return "", nil, fmt.Errorf("cloud-init seed ISO %q already exists", seedName)
	}
	outPath := filepath.Join(isoDir, seedName)

	tmpDir, tmpErr := os.MkdirTemp("", "sparkve-ci-*")
	if tmpErr != nil {
		return "", nil, fmt.Errorf("unable to allocate temp directory for cloud-init")
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	userPath := filepath.Join(tmpDir, "user-data")
	metaPath := filepath.Join(tmpDir, "meta-data")
	metaContent := fmt.Sprintf("instance-id: %s\nlocal-hostname: %s\n", vmName, host)
	if writeErr := os.WriteFile(userPath, []byte(userData), 0o600); writeErr != nil {
		return "", nil, fmt.Errorf("failed writing user-data")
	}
	if writeErr := os.WriteFile(metaPath, []byte(metaContent), 0o600); writeErr != nil {
		return "", nil, fmt.Errorf("failed writing meta-data")
	}

	cCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if _, err := exec.LookPath("cloud-localds"); err == nil {
		// #nosec G204 -- constant binary, zero shell; paths constructed from validated domain name and private os.MkdirTemp.
		if out, cmdErr := exec.CommandContext(cCtx, "cloud-localds", outPath, userPath, metaPath).CombinedOutput(); cmdErr != nil {
			return "", nil, fmt.Errorf("cloud-localds failed: %s", strings.TrimSpace(string(out)))
		}
	} else if _, err := exec.LookPath("genisoimage"); err == nil {
		// #nosec G204 -- constant binary, zero shell; paths constructed from validated domain name and private os.MkdirTemp.
		if out, cmdErr := exec.CommandContext(cCtx, "genisoimage", "-output", outPath, "-volid", "cidata", "-joliet", "-rock", userPath, metaPath).CombinedOutput(); cmdErr != nil {
			return "", nil, fmt.Errorf("genisoimage failed: %s", strings.TrimSpace(string(out)))
		}
	} else {
		return "", nil, fmt.Errorf("neither cloud-localds nor genisoimage is installed")
	}

	return outPath, func() {
		if r, e := os.OpenRoot(isoDir); e == nil {
			_ = r.Remove(seedName)
			_ = r.Close()
		}
	}, nil
}

// UpdateDomainXMLResources updates vCPU and memory elements in existing libvirt domain XML safely.
func UpdateDomainXMLResources(rawXML string, vcpus, memoryGB int) (string, error) {
	if !strings.Contains(rawXML, "<domain") {
		return "", fmt.Errorf("invalid libvirt domain XML")
	}
	if vcpus < 1 || vcpus > 256 || memoryGB < 1 || memoryGB > 2048 {
		return "", fmt.Errorf("resource allocation out of safe bounds")
	}
	memMiB := strconv.Itoa(memoryGB * 1024)
	updated := rawXML
	if !vcpuElemRe.MatchString(updated) {
		return "", fmt.Errorf("domain XML missing <vcpu> element")
	}
	updated = vcpuElemRe.ReplaceAllString(updated, fmt.Sprintf("<vcpu$1>%d</vcpu>", vcpus))
	if !memoryElemRe.MatchString(updated) {
		return "", fmt.Errorf("domain XML missing <memory> element")
	}
	updated = memoryElemRe.ReplaceAllString(updated, fmt.Sprintf("<memory unit='MiB'>%s</memory>", memMiB))
	if currentMemElemRe.MatchString(updated) {
		updated = currentMemElemRe.ReplaceAllString(updated, fmt.Sprintf("<currentMemory unit='MiB'>%s</currentMemory>", memMiB))
	}
	return updated, nil
}
