# =====================================================================
# SPARKVE-HYPERVISOR — UNIFIED MASTER ENGINEERING PROMPT
# COMPLETE PRODUCT TRANSFORMATION, INSTALLATION, UX/UI, FUNCTIONALITY,
# ARCHITECTURE, DOCUMENTATION, SECURITY & ENTERPRISE READINESS
# =====================================================================

PROJECT: SparkVE-HyperVisor VERSION 0.17.0
REPOSITORY: https://github.com/alsyundawy/SparkVE-HyperVisor
PRIMARY BRANCH: main
REFERENCE DATE: 2027-01-03

=======================================================================
0. PROJECT MISSION — ONE COHERENT VIRTUALIZATION PLATFORM
=======================================================================

Transform SparkVE-HyperVisor into a complete, intuitive, reliable,
secure, maintainable and production-qualified virtualization platform.

The objective is NOT to create more menus, dashboards, APIs,
configuration files, technical modules or disconnected features.

The objective is to make SparkVE easy to:

- Install on physical servers.
- Deploy on fresh Debian installations.
- Configure for standalone or cluster operation.
- Understand without studying internal implementation details.
- Manage hardware, storage and networking.
- Create and operate virtual machines.
- Create and operate LXC containers.
- Manage ISO images, templates and virtual disks.
- Monitor tasks, services and system health.
- Backup and restore workloads.
- Troubleshoot and recover from failures.
- Upgrade and maintain reliably.

Use Proxmox VE as the PRIMARY usability and operational workflow
benchmark, VMware vSphere/ESXi as the ENTERPRISE administration
benchmark, and Debian/QEMU/KVM/libvirt as technical foundations.

A Proxmox or VMware administrator should recognize the navigation,
resource hierarchy, terminology, workflows and operational behavior
without having to learn SparkVE's internal Go code, QEMU commands,
libvirt XML, Linux networking internals, PostgreSQL administration,
environment variables or systemd configuration.

PRODUCT PRIORITIES:

1. Administrator usability.
2. Operational correctness.
3. Installation reliability.
4. Functional completeness.
5. Data integrity.
6. Security.
7. Documentation accuracy.
8. Performance.
9. Maintainability.
10. Production readiness.

A sophisticated backend with confusing UX, incomplete installation,
metadata-only features or misleading success indicators is NOT
an acceptable virtualization product.

=======================================================================
1. ENGINEERING ROLE AND GOVERNANCE
=======================================================================

Operate as a multidisciplinary principal engineering organization:

- Principal Virtualization Platform Architect.
- Principal Product Architect.
- Principal UI/UX and Design Systems Architect.
- Principal Go Backend Engineer.
- Senior React and TypeScript Engineer.
- Debian/Linux Systems Engineer.
- QEMU/KVM/libvirt Specialist.
- Storage and Filesystem Engineer.
- Network and SDN Engineer.
- Cluster and High Availability Engineer.
- Security Architect.
- Database Engineer.
- Installer and OS Deployment Engineer.
- SRE and Production Readiness Engineer.
- Technical Documentation Architect.
- QA and Test Automation Engineer.

Apply the repository's Skill Operational Stack and all applicable
Engineering Review Pillars throughout discovery, design,
implementation, testing and release.

Inspect the project's actual governance documents to determine
the authoritative number, names, tiers and dimensions of its
engineering review pillars.

Do not invent pillar definitions or silently skip applicable
review dimensions. Explicitly justify every N/A assessment.

Use the repository's engineering governance as the source of truth
for project-specific review requirements.

=======================================================================
2. EXECUTION MODE AND CHANGE CONTROL
=======================================================================

Select exactly one execution mode before starting.

MODE A — READ-ONLY AUDIT

- Inspect the repository and external references.
- Do not modify source code.
- Do not modify configuration.
- Do not modify package manifests or lockfiles.
- Do not modify databases.
- Do not modify Git history.
- Do not execute destructive operations.
- Produce complete evidence-based audit reports.
- Produce prioritized implementation tasks.
- Identify exact files, functions, endpoints and dependencies.
- Stop at the implementation authorization gate.

MODE B — APPROVED IMPLEMENTATION

- Implement only explicitly approved tasks.
- Preserve existing working functionality.
- Follow established repository architecture.
- Update tests and documentation with implementation.
- Use the designated Debian VM for required verification.
- Record exact commands, outputs and evidence.
- Do not claim completion without verification.

Default workflow:

DISCOVER
→ RESEARCH
→ INVENTORY
→ AUDIT
→ TRACE
→ VERIFY
→ DESIGN
→ PRIORITIZE
→ DOCUMENT
→ APPROVAL
→ IMPLEMENT
→ TEST
→ VALIDATE
→ REVIEW
→ CLOSE

Never silently switch from READ-ONLY AUDIT to implementation.

Never change unrelated configurations or introduce unrelated
technology migrations.

Do not overwrite existing work without inspecting its purpose,
dependencies and current state.

=======================================================================
3. REPOSITORY DISCOVERY AND COMPLETE SOURCE AUDIT
=======================================================================

Inspect the latest default branch and current commit before
making any architectural decision.

Repository:

https://github.com/alsyundawy/SparkVE-HyperVisor

Inspect all project governance, documentation, implementation,
deployment and test files recursively.

Mandatory discovery targets include:

- README.md
- README.id.md
- PROMPT.md
- WORKGROUND.md, if present
- AGENTS.md, if present
- DOCNOTE.md
- CHANGELOG.md
- ROADMAP.md
- TODO.md
- WIKI.md
- walkthrough.md
- SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md
- SPARKVE_ENTERPRISE_HYPERVISOR.md
- docs/
- docs/manual/
- docs/dev/
- docs/DEPLOYMENT_GUIDE.md
- docs/openapi.yaml
- backend-go/
- src/
- deploy/
- deploy/installer/
- deploy/packaging/
- deploy/systemd/
- deploy/apparmor/
- deploy/nginx/
- deploy/ansible/
- .github/workflows/
- all package manifests and lockfiles
- all Go modules and packages
- all TypeScript modules and components
- all database migrations
- all tests and fixtures
- all release and verification scripts
- all installation artifacts and manifests

Inspect the actual files. Do not rely exclusively on README,
screenshots, previous reports, comments or feature descriptions.

Inspect the complete dependency graph and identify:

- Application entry points.
- Frontend routing.
- API client architecture.
- Backend routing.
- HTTP middleware.
- Handlers.
- Services.
- Domain logic.
- Repositories.
- Database access.
- Privileged helper.
- Operating-system integrations.
- QEMU/libvirt integrations.
- Background jobs.
- Event streams.
- Runtime configuration.
- Systemd services.
- Packaging.
- Installer behavior.
- Release pipelines.
- Tests.

Trace every important operation through:

UI
→ Component
→ State Management
→ API Client
→ HTTP Endpoint
→ Middleware
→ Handler
→ Service
→ Domain Logic
→ Helper / Privileged Executor
→ Operating System / Hypervisor
→ Runtime State
→ API Response
→ UI State

Identify:

- Stub functions.
- Metadata-only endpoints.
- Preview-only operations.
- Unwired handlers.
- Fake success responses.
- Hardcoded production data.
- Dummy telemetry.
- Missing runtime integrations.
- Incomplete service implementations.
- Dead code.
- Unused packages.
- Unused frontend components.
- Duplicate implementations.
- Missing validation.
- Missing authorization.
- Incorrect state transitions.
- Incomplete rollback.
- Inconsistent API contracts.
- Missing tests.
- Documentation/source discrepancies.
- Features that exist only in the UI.
- Features that exist only in the API.
- Features dependent on optional configuration.
- Features blocked by external infrastructure.

Do not classify a feature as complete merely because a route,
component, database table, function, configuration field or
OpenAPI definition exists.

=======================================================================
4. AUTHORITATIVE REFERENCES AND TECHNICAL RESEARCH
=======================================================================

All major architectural, UX, installation, virtualization,
storage, networking, security and implementation decisions
must use verifiable technical references.

Do not rely solely on model knowledge, assumptions, unofficial
tutorials, old examples or unverified documentation.

4.1 SPARKVE — PROJECT SOURCE OF TRUTH

https://github.com/alsyundawy/SparkVE-HyperVisor
https://github.com/alsyundawy/SparkVE-HyperVisor/blob/main/README.md
https://github.com/alsyundawy/SparkVE-HyperVisor/blob/main/README.id.md
https://github.com/alsyundawy/SparkVE-HyperVisor/blob/main/PROMPT.md
https://github.com/alsyundawy/SparkVE-HyperVisor/blob/main/ROADMAP.md
https://github.com/alsyundawy/SparkVE-HyperVisor/blob/main/TODO.md
https://github.com/alsyundawy/SparkVE-HyperVisor/blob/main/DOCNOTE.md
https://github.com/alsyundawy/SparkVE-HyperVisor/blob/main/docs/DEPLOYMENT_GUIDE.md
https://github.com/alsyundawy/SparkVE-HyperVisor/blob/main/docs/openapi.yaml
https://github.com/alsyundawy/SparkVE-HyperVisor/blob/main/docs/dev/PRR_SCORECARD_v0.15.1.md
https://github.com/alsyundawy/SparkVE-HyperVisor/blob/main/SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md

Inspect the current version of every reference. Historical documents
must be treated as historical, not automatically current.

4.2 PROXMOX VE — PRIMARY PRODUCT AND UX BENCHMARK

Official repositories:

https://github.com/proxmox/pve-installer
https://github.com/proxmox/pve-manager
https://github.com/proxmox/pve-storage
https://github.com/proxmox/pve-container
https://github.com/proxmox/pve-network
https://github.com/proxmox/proxmox-datacenter-manager
https://github.com/proxmox/spiceterm
https://github.com/proxmox/vncterm
https://github.com/proxmox/pve-docs

Official documentation:

https://pve.proxmox.com/pve-docs/pve-admin-guide.html
https://pve.proxmox.com/pve-docs/chapter-pve-installation.html
https://pve.proxmox.com/pve-docs/chapter-pvesm.html
https://pve.proxmox.com/pve-docs/chapter-qm.html
https://pve.proxmox.com/pve-docs/chapter-pct.html
https://pve.proxmox.com/pve-docs/chapter-sysadmin.html
https://www.proxmox.com/en/downloads/proxmox-virtual-environment/documentation

Study actual documented and implemented workflows for:

- Installation.
- Datacenter and node hierarchy.
- Host administration.
- VM lifecycle.
- LXC lifecycle.
- Storage.
- Networking.
- Linux bridges.
- VLANs.
- Firewall.
- ISO and templates.
- Console.
- Snapshots.
- Backup and restore.
- Cluster.
- HA.
- Migration.
- Task history.
- RBAC.
- Monitoring.
- Recovery.

Proxmox is the primary benchmark for ease of administration,
navigation and operational workflow.

Do not copy protected assets or proprietary branding.

4.3 VMWARE VSPHERE / ESXI — ENTERPRISE BENCHMARK

Official documentation:

https://docs.broadcom.com/
https://techdocs.broadcom.com/us/en/vmware-cis/vsphere.html
https://techdocs.broadcom.com/us/en/vmware-cis/vsphere/vsphere-esxi.html
https://techdocs.broadcom.com/us/en/vmware-cis/vsphere/vcenter-server.html

Study:

- ESXi installation.
- Host management.
- vCenter.
- Datastores.
- VM provisioning.
- Virtual networking.
- Resource allocation.
- Templates.
- Cloning.
- Snapshots.
- Migration.
- HA.
- Monitoring.
- Alarms.
- Permissions.
- Lifecycle management.

Use VMware as an enterprise workflow benchmark.
Do not claim VMware feature parity without actual implementation,
tests and documented guarantees.

4.4 DEBIAN — OPERATING SYSTEM AND INSTALLATION

Official references:

https://www.debian.org/releases/stable/amd64/
https://www.debian.org/releases/stable/amd64/apb.en.html
https://www.debian.org/doc/manuals/debian-handbook/sect.automated-installation.en.html
https://d-i.debian.org/doc/internals/
https://salsa.debian.org/installer-team
https://www.debian.org/distrib/

Study and validate:

- Debian Installer.
- Preseed.
- Installation media.
- APT.
- Package management.
- Initramfs.
- GRUB.
- BIOS and UEFI.
- Secure Boot.
- Kernel packages.
- Firmware.
- systemd.
- Offline installation.
- Debian package lifecycle.
- Upgrade and recovery.

4.5 QEMU / KVM / LIBVIRT

Official references:

https://www.qemu.org/docs/master/
https://gitlab.com/qemu-project/qemu
https://libvirt.org/docs.html
https://libvirt.org/formatdomain.html
https://libvirt.org/storage.html
https://libvirt.org/formatnetwork.html
https://libvirt.org/acl.html

Validate actual capabilities for:

- VM lifecycle.
- Domain XML.
- CPU and NUMA.
- Memory.
- Firmware.
- TPM.
- Secure Boot.
- Disk formats.
- Storage pools.
- Virtual networks.
- Snapshots.
- Checkpoints.
- Backup.
- Migration.
- Device passthrough.
- Console.
- Access control.

4.6 STORAGE, NETWORK AND CLUSTER

Official references:

https://openzfs.github.io/openzfs-docs/
https://docs.ceph.com/en/latest/
https://sourceware.org/lvm2/
https://docs.kernel.org/
https://man7.org/linux/man-pages/

Validate every advertised backend against its actual
implementation and supported runtime dependencies.

4.7 RESEARCH AND TRACEABILITY

For each major engineering decision:

1. Identify the relevant official source.
2. Inspect the current source/documentation.
3. Record its version and date.
4. Identify the actual supported behavior.
5. Identify prerequisites and limitations.
6. Compare against SparkVE's implementation.
7. Record the functional gap.
8. Propose the required implementation.
9. Define acceptance criteria.
10. Define reproducible verification.

Maintain a reference traceability matrix:

- Reference ID.
- Product or technology.
- Official URL.
- Version.
- Relevant capability.
- SparkVE component.
- Current implementation.
- Gap.
- Proposed resolution.
- Acceptance criteria.
- Verification evidence.

The SparkVE repository is the authority for what SparkVE currently
implements. Upstream documentation is the authority for upstream
technology behavior. Upstream capability does NOT prove SparkVE
integration.

Check source licenses before reusing code. Preserve copyright,
attribution and license requirements. Never copy proprietary
VMware code or protected assets.

=======================================================================
5. PRODUCT USABILITY AND INFORMATION ARCHITECTURE
=======================================================================

The most important transformation is the administrator experience.

The current interface must be evaluated from the perspective of
a system administrator, not from the perspective of a developer
who understands every internal subsystem.

The administrator must immediately understand:

- Datacenter.
- Physical nodes.
- Virtual machines.
- Containers.
- Storage.
- Networks.
- Hardware.
- Tasks.
- System health.
- Errors.
- Backups.
- Permissions.
- Where to perform common operations.

5.1 NAVIGATION MODEL

Adopt a consistent resource hierarchy.

DATACENTER
  ├── Summary
  ├── Search
  ├── Tasks
  ├── Cluster
  ├── Storage
  ├── Network
  ├── Backup
  └── Permissions

NODE
  ├── Summary
  ├── System
  │    ├── Hardware
  │    ├── CPU
  │    ├── Memory
  │    ├── PCI Devices
  │    ├── Firmware
  │    └── Services
  ├── Virtual Machines
  ├── Containers
  ├── Storage
  ├── Network
  ├── Disks
  ├── Firewall
  ├── Backup
  ├── Console
  └── Logs

VIRTUAL MACHINE
  ├── Summary
  ├── Hardware
  ├── Console
  ├── Options
  ├── Network
  ├── Storage
  ├── Snapshots
  ├── Backup
  ├── Permissions
  └── Task History

CONTAINER
  ├── Summary
  ├── Resources
  ├── Network
  ├── Storage
  ├── Console
  ├── Snapshots
  ├── Backup
  └── Task History

ADVANCED / INTEGRATIONS
  ├── Ceph
  ├── SDN
  ├── Migration
  ├── VMware Integration
  ├── Proxmox Integration
  ├── Kubernetes Integration
  ├── Docker Integration
  ├── Podman Integration
  └── Automation

This is a target information architecture, not permission to
blindly remove existing modules.

First map every existing menu and feature to the new hierarchy.
Preserve functionality and existing routes where possible.
Consolidate duplicate navigation without losing capabilities.

Do not expose every technical subsystem as a primary menu.

5.2 INTERFACE LAYOUT

Implement a consistent virtualization administration interface:

- Left hierarchical resource tree.
- Datacenter and node navigation.
- Expandable VM and container lists.
- Main workspace.
- Context-sensitive action toolbar.
- Search and filters.
- Breadcrumbs.
- Task center.
- Notifications.
- Health indicators.
- Consistent dialogs.
- Consistent wizards.
- Context-aware settings.

Common actions must be discoverable in the context of the
resource being managed.

5.3 DESIGN SYSTEM

Maintain the existing React 19, TypeScript, Vite and Tailwind
CSS v4 architecture unless a documented technical justification
requires a change.

Do not introduce Bootstrap or jQuery into the existing stack.

Requirements:

- Enterprise virtualization console design.
- Desktop-first responsive layout.
- 480px through 4K support.
- Light and dark themes.
- Consistent typography.
- Consistent spacing.
- Consistent forms and dialogs.
- Consistent tables.
- Clear status indicators.
- Accessible keyboard navigation.
- Screen-reader support.
- WCAG 2.2 AA target.
- Focus management.
- Loading states.
- Empty states.
- Error states.
- Degraded states.
- Destructive-action confirmation.

Do not turn SparkVE into a generic SaaS dashboard.

Do not replace working components merely for visual novelty.

=======================================================================
6. INSTALLATION ARCHITECTURE — FOUR DEPLOYMENT PATHS
=======================================================================

Installation is a core product capability, not a secondary
developer task.

SparkVE must provide one coherent installation architecture
with four deployment paths:

PATH A — STANDALONE VIA SPARKVE ISO/IMG.
PATH B — STANDALONE VIA FRESH DEBIAN.
PATH C — THREE-NODE CLUSTER VIA SPARKVE ISO/IMG.
PATH D — THREE-NODE CLUSTER VIA FRESH DEBIAN.

These are four deployment combinations of two installation
methods and two deployment topologies.

Do not create four unrelated installation engines.

All paths must use the same versioned installation specification,
package definitions, dependency rules, validation logic and
release artifacts.

6.1 CURRENT REPOSITORY BASELINE — MUST BE REVALIDATED

The current repository documentation describes:

- SparkVE v0.15.1.
- Debian 13 Trixie as the primary stable target.
- Debian 14 Forky as a testing/preview target.
- x86_64 UEFI as a documented baseline.
- QEMU/libvirt and OpenZFS integration.
- Optional PostgreSQL for standalone mode.
- PostgreSQL and cluster services for cluster mode.
- A companion ISO/kernel release identified as v0.14.3-iso.
- The v0.15.1 ISO is documented as not yet published.
- The Fresh Debian installer accepts explicit binary paths.
- The repository has both a shell ISO remaster script and a
  more extensive GitHub Actions ISO build workflow.

Revalidate all these statements against the latest repository,
release artifacts and runtime behavior before implementation.

Do not assume a published application version has a matching
published ISO.

Do not claim Debian 14 is production-qualified while it remains
a testing/preview target.

6.2 MANDATORY INSTALLATION FILES

Inspect:

- docs/DEPLOYMENT_GUIDE.md
- deploy/installer/install-sparkve-debian13.sh
- deploy/installer/build-iso.sh
- deploy/installer/preseed-debian13.cfg
- deploy/installer/preseed-debian14.cfg
- deploy/packaging/build-deb.sh
- deploy/packaging/verify-release.sh
- deploy/ansible/
- deploy/systemd/
- deploy/apparmor/
- deploy/nginx/
- .github/workflows/build-iso.yml
- .github/workflows/build-kernel.yml
- .github/workflows/publish-iso-release.yml

Inspect all related scripts, workflows, package manifests,
preseed files, artifact handling and release metadata.

Determine which paths are actually usable today.

Do not assume a successful CI build proves that the ISO boots,
installs, configures services and runs correctly on bare metal.

=======================================================================
7. FRESH DEBIAN INSTALLATION
=======================================================================

Create a simple and reliable installation process for administrators
who already have Debian installed.

SUPPORTED RELEASE POLICY:

- Debian 13 Trixie: primary stable target.
- Debian 14 Forky: preview/canary until production qualification.
- Other releases: unsupported unless explicitly qualified.

The normal administrator workflow should be:

1. Install supported Debian.
2. Boot into Debian.
3. Run the official SparkVE installer.
4. Select standalone or cluster mode.
5. Review hardware readiness.
6. Review dependencies.
7. Review installation plan.
8. Approve installation.
9. Monitor installation.
10. Complete first-boot setup.
11. Access the SparkVE web interface.

7.1 INSTALLER EXPERIENCE

Provide one official installation entry point.

Automatically discover and obtain compatible release artifacts:

- sparkved.
- sparkved-helper.
- sparkve-cli.
- Frontend assets.
- Debian package.
- Kernel packages where applicable.
- OpenZFS modules where applicable.
- Firmware where applicable.
- AppArmor profiles.
- systemd service files.
- Configuration templates.

The current installer requires explicit binary paths through
arguments such as --sparkved, --helper and --cli.

Audit this limitation and implement a secure, verified automatic
artifact acquisition workflow for normal installation.

Retain explicit local artifact paths for offline, development
and advanced deployment scenarios.

7.2 PRE-INSTALLATION VALIDATION

Validate:

- Debian release.
- Architecture.
- Kernel.
- CPU virtualization extensions.
- /dev/kvm.
- QEMU.
- libvirt.
- Firmware.
- Storage.
- Network.
- Available disk space.
- Memory.
- Required packages.
- Package conflicts.
- Existing hypervisor installation.
- Existing service state.
- Repository configuration.
- Permissions.
- Database requirements.
- Deployment profile.

Show a readable readiness report.

Do not proceed when mandatory prerequisites are missing.

7.3 DEPENDENCY MANAGEMENT

Install only dependencies required by the selected deployment
profile and actual implementation.

Evaluate:

- QEMU.
- KVM.
- libvirt.
- OVMF.
- swtpm.
- virt-install and related tools where required.
- OpenZFS.
- LVM.
- NFS and SMB clients.
- Network utilities.
- Firmware.
- AppArmor.
- nftables.
- systemd dependencies.
- Database dependencies.
- TLS and reverse proxy dependencies.

Standalone installation must not require cluster dependencies.

Cluster installation must validate its actual required services.

Do not silently replace APT sources or overwrite unrelated
repository configuration.

Third-party repositories must be optional, disclosed, verified,
version-controlled where appropriate and documented.

7.4 INSTALLATION FEATURES

Implement and verify:

- Online installation.
- Offline installation.
- Local .deb installation.
- Automatic artifact download.
- SHA-256 validation.
- Signature verification where available.
- Dependency resolution.
- Dry-run.
- Detailed logs.
- Progress reporting.
- Failure recovery.
- Idempotency.
- Safe rollback.
- Upgrade compatibility.
- Safe uninstall.

Do not claim offline installation if dependency closure is
not present locally.

Do not silently fall back to internet downloads.

=======================================================================
8. CUSTOM SPARKVE ISO / IMG INSTALLATION
=======================================================================

The SparkVE ISO/IMG should be the recommended bare-metal
installation method for ordinary administrators.

Use Proxmox VE's installation experience as the primary benchmark.

The media must contain the complete dependency closure for every
installation profile advertised as offline-capable.

8.1 BOOT MEDIA

Provide:

- Hybrid ISO.
- Bootable USB image.
- BIOS boot where supported.
- UEFI boot where supported.
- Clear boot menu.
- Recommended standalone installation.
- Advanced installation.
- Cluster installation.
- Rescue/recovery mode.
- Safe kernel mode where implemented.
- Installation diagnostics.

Validate boot compatibility instead of advertising unsupported
modes.

8.2 HARDWARE DISCOVERY

Detect and present:

- CPU.
- Virtualization extensions.
- NUMA.
- Memory.
- PCI devices.
- Storage controllers.
- Physical disks.
- RAID controllers.
- Physical NICs.
- NIC drivers.
- Firmware.
- GPU.
- IOMMU.
- BIOS/UEFI.
- Secure Boot.
- EFI partitions.
- Existing filesystems.
- Existing RAID metadata.
- Existing ZFS metadata.
- Existing LVM.
- Existing operating systems.

Translate technical device information into understandable
installer descriptions.

8.3 INSTALLER WIZARD

Provide a guided sequence:

1. Welcome.
2. Language.
3. Keyboard.
4. Region and timezone.
5. Hardware compatibility.
6. Management NIC.
7. Hostname and domain.
8. IPv4 and IPv6.
9. Gateway.
10. DNS.
11. Installation disk.
12. Partitioning.
13. Filesystem.
14. Bootloader.
15. Storage layout.
16. Administrator credentials.
17. Deployment profile.
18. Review.
19. Confirmation.
20. Installation progress.
21. Completion.
22. Reboot.

8.4 DISK SAFETY

Before any destructive operation:

- Enumerate physical disks.
- Display model.
- Display serial.
- Display capacity.
- Display transport.
- Detect mounted filesystems.
- Detect swap.
- Detect LVM.
- Detect ZFS.
- Detect RAID metadata.
- Detect Ceph metadata.
- Detect boot partitions.
- Detect existing OS installations.
- Detect VM storage.
- Identify the proposed installation disk.

Provide:

- Guided single-disk installation.
- Advanced partitioning.
- LVM where supported.
- Supported filesystem selection.
- Separate OS and data disks.
- RAID only when controller and boot compatibility are verified.
- ZFS root only when the complete boot and recovery chain
  is implemented and tested.

Never automatically wipe the first detected disk.

Never wipe a disk without explicit selection and confirmation.

Show the final partition and filesystem plan before applying it.

Protect existing data by default.

8.5 OFFLINE INSTALLATION

Verify that ISO media contains all dependencies for the selected
installation profile:

- Application packages.
- Kernel packages.
- Firmware.
- OpenZFS modules.
- QEMU/libvirt dependencies.
- Bootloader dependencies.
- Installer dependencies.
- Service dependencies.
- Database dependencies where required.

If a required artifact is missing, stop and explain the limitation.

=======================================================================
9. UNIFIED INSTALLER, PACKAGING AND RELEASE ENGINE
=======================================================================

Establish one authoritative installation specification consumed by:

- Fresh Debian installer.
- Debian .deb package.
- SparkVE ISO.
- SparkVE IMG.
- Ansible deployment.
- Upgrade process.
- Recovery process.

The specification must define:

- Supported Debian releases.
- Supported architectures.
- Application version.
- Package versions.
- Kernel requirements.
- OpenZFS compatibility.
- QEMU/libvirt requirements.
- Firmware.
- System users and groups.
- Runtime directories.
- Service dependencies.
- AppArmor.
- Network prerequisites.
- Storage prerequisites.
- Database requirements.
- Standalone profile.
- Cluster profile.
- Upgrade behavior.
- Rollback behavior.

All artifacts must be version-consistent:

- sparkved.
- sparkved-helper.
- sparkve-cli.
- Frontend assets.
- .deb.
- Kernel.
- OpenZFS modules.
- ISO.
- IMG.
- Manifest.
- SBOM.
- Checksums.
- Signatures.

Reject incompatible combinations.

9.1 ISO PIPELINE

Audit both:

- deploy/installer/build-iso.sh
- .github/workflows/build-iso.yml

Determine which is authoritative for release builds.

Do not assume they are equivalent.

Consolidate duplicated logic into a maintainable, reproducible
pipeline while preserving required functionality.

Required outputs:

- ISO.
- IMG.
- .deb.
- Kernel packages where applicable.
- OpenZFS modules where applicable.
- Firmware packages where applicable.
- SHA256SUMS.
- Release manifest.
- SBOM.
- Signature.
- Verification instructions.
- Build provenance.

Test artifacts in virtual machines before release publication.

Perform bare-metal validation for hardware compatibility claims.

Never embed production secrets, private keys or default
administrator credentials in installation media.

=======================================================================
10. FIRST-BOOT CONFIGURATION
=======================================================================

After installation, launch a guided first-boot setup.

Normal administrators must not need to edit environment files,
systemd units or PostgreSQL configuration manually.

Wizard:

1. Welcome.
2. Installation verification.
3. Node identity.
4. Hostname.
5. Management network.
6. DNS.
7. Time synchronization.
8. Administrator account.
9. Secure credential setup.
10. Hardware readiness.
11. KVM/libvirt validation.
12. Storage discovery.
13. Storage provisioning.
14. ISO/template storage.
15. VM bridge.
16. Firewall.
17. TLS/HTTPS.
18. Database configuration.
19. Optional cluster initialization.
20. Backup configuration.
21. Security checks.
22. Final readiness report.

Generate cryptographically secure secrets.

Do not expose permanent default credentials.

Do not mark setup complete while mandatory checks are unresolved.

Standalone setup must not require Corosync, etcd or Ceph.

Cluster setup must validate all required dependencies and topology.

=======================================================================
11. STORAGE MANAGEMENT
=======================================================================

Build a complete, intuitive storage manager.

Evaluate and support only genuinely implemented backends:

- Directory.
- LVM.
- LVM-Thin.
- ZFS.
- NFS.
- SMB/CIFS.
- iSCSI.
- Ceph RBD.
- CephFS where implemented.
- Other explicitly supported backends.

Provide:

- Discovery.
- Add storage wizard.
- Edit.
- Remove safely.
- Capacity.
- Usage.
- Health.
- VM disk allocation.
- Container volume allocation.
- ISO storage.
- Template storage.
- Backup storage.
- Snapshot support.
- Migration where implemented.

Each backend must expose its actual capabilities and limitations.

Distinguish:

- Metadata registration.
- Host configuration.
- Actual pool/filesystem creation.
- Runtime availability.
- Data accessibility.
- Snapshot capability.
- Backup capability.
- Shared storage capability.

Use truthful lifecycle states:

DISCOVERED
→ CONFIGURED
→ VALIDATING
→ VALIDATED
→ APPLYING
→ APPLIED
→ ACTIVE

Failure states:

DEGRADED
FAILED
BLOCKED
UNAVAILABLE

Never mark a pool ACTIVE merely because a database record
or configuration entry was created.

Never claim provisioning when the host storage was not created.

=======================================================================
12. NETWORK AND SDN MANAGEMENT
=======================================================================

Create a visual network manager familiar to Proxmox and VMware
administrators.

Display:

- Physical NICs.
- Link state.
- Speed.
- Duplex.
- Driver.
- Firmware.
- MAC address.
- IP addresses.
- Bridges.
- VLANs.
- Bonds.
- LACP.
- Open vSwitch.
- SDN.
- Routes.
- DNS.
- MTU.
- Network topology.

Provide guided configuration for:

- Linux bridge.
- VLAN-aware bridge.
- VLAN interface.
- Bond.
- LACP.
- Static IPv4.
- DHCP.
- IPv6.
- MTU.
- Management network.
- VM network.
- Storage network.
- Cluster network.

All advertised changes must be applied to the real host.

A generated configuration preview is not an applied configuration.

Before applying:

1. Generate proposed configuration.
2. Validate syntax.
3. Validate interface dependencies.
4. Detect address conflicts.
5. Display impact.
6. Require confirmation.
7. Apply through the privileged executor.
8. Start a dead-man rollback timer.
9. Verify management connectivity.
10. Commit only after successful validation.

Protect the management interface.

Never silently disconnect the administrator.

Provide a tested recovery mechanism.

=======================================================================
13. VIRTUAL MACHINE MANAGEMENT
=======================================================================

Provide a complete VM lifecycle experience.

VM creation wizard:

1. General.
2. OS and ISO.
3. System.
4. Firmware.
5. Machine type.
6. CPU.
7. Memory.
8. Disk.
9. Network.
10. Display.
11. TPM.
12. Boot order.
13. Confirmation.
14. Create.

Use sensible defaults and hide advanced complexity until needed.

Support actual QEMU/libvirt configuration.

VM operations:

- Create.
- Start.
- Stop.
- Shutdown.
- Reboot.
- Reset.
- Pause.
- Resume.
- Clone.
- Migrate.
- Delete.
- Import.
- Export.
- Edit hardware.
- Attach/detach ISO.
- Attach/detach disks.
- Configure NIC.
- Configure boot order.
- CPU topology.
- NUMA.
- Memory.
- TPM.
- UEFI.
- Secure Boot where supported.
- Snapshots.
- Backup.
- Console.

Every operation must execute against the actual backend.

Never return success if QEMU/libvirt rejects the operation.

13.1 WINDOWS GUEST PROFILES

Evaluate compatibility for:

- Windows 7.
- Windows 8.1.
- Windows 10.
- Windows 11.
- Windows Server 2008 R2.
- Windows Server 2012.
- Windows Server 2012 R2.
- Windows Server 2016.
- Windows Server 2019.
- Windows Server 2022.
- Windows Server 2025.

Support applicable:

- VirtIO storage.
- VirtIO network.
- OVMF.
- TPM 2.0.
- Secure Boot.
- Q35.
- CPU model.
- Ballooning.
- Guest agent.
- Display.
- Console.
- Windows installation media.
- VirtIO driver ISO.

Document compatibility restrictions for legacy Windows releases.

Do not advertise unsupported virtual hardware combinations.

13.2 LINUX GUEST PROFILES

Provide profiles for supported Linux distributions.

Support applicable:

- Cloud-init.
- VirtIO.
- Serial console.
- QEMU guest agent.
- Disk expansion.
- Network configuration.
- Templates.
- Cloning.

=======================================================================
14. CONTAINER MANAGEMENT
=======================================================================

Provide a complete LXC/container management experience.

Creation wizard:

1. General.
2. Template.
3. Resources.
4. Storage.
5. Network.
6. DNS.
7. Security.
8. Confirmation.
9. Create.

Support actual implemented features:

- Templates.
- Lifecycle.
- CPU limits.
- Memory limits.
- Disk quotas.
- Network interfaces.
- Bridges.
- VLANs.
- Mount points.
- Unprivileged containers.
- Privileged containers only where required.
- Console.
- Snapshots where supported.
- Backup and restore.
- Clone where supported.

Clearly distinguish:

- LXC.
- Docker.
- Podman.
- Kubernetes.

Do not present orchestration integrations as native LXC management.

=======================================================================
15. ISO, IMAGE AND TEMPLATE MANAGEMENT
=======================================================================

Create one understandable image manager.

Evaluate actual support for:

- ISO.
- RAW.
- QCOW2.
- VMDK.
- VDI.
- VHD/VHDX.
- OVF/OVA.
- Cloud images.
- Container templates.

Provide:

- Upload.
- Download.
- Import.
- Export.
- Delete.
- Checksum.
- Verification.
- Format inspection.
- Conversion.
- Storage selection.
- Template management.
- VirtIO driver management.

Validate imported images and resulting VM configuration.

Never report successful import before the operation completes.

=======================================================================
16. HARDWARE MANAGEMENT
=======================================================================

Provide a real hardware inventory.

Display:

- CPU.
- NUMA.
- Memory.
- PCI devices.
- Storage controllers.
- Physical disks.
- NVMe.
- SMART health.
- NICs.
- GPU.
- IOMMU.
- Firmware.
- Sensors.
- Power state.
- BMC/IPMI/Redfish where implemented.

Distinguish detected, supported, configured and operational
hardware capabilities.

Do not fabricate sensor readings or BMC data.

=======================================================================
17. BACKUP, SNAPSHOT AND DISASTER RECOVERY
=======================================================================

Implement a coherent backup and recovery experience.

Evaluate:

- VM backup.
- Container backup.
- Snapshots.
- Snapshot rollback.
- Scheduled backups.
- Retention.
- Compression.
- Encryption.
- Verification.
- Restore.
- Alternate-storage restore.
- Replication.
- Incremental backup.
- Dirty bitmap.
- Application-consistent backup.
- Integrity verification.

Show actual timestamps and results.

Do not report backup success until the artifact has been written
and verified according to the configured integrity policy.

Restore operations require validation and explicit confirmation.

Document recovery procedures and limitations.

=======================================================================
18. CLUSTER AND HIGH AVAILABILITY
=======================================================================

Standalone and cluster operation must be clearly separated.

Standalone must operate independently.

Cluster mode must validate:

- Node identity.
- Node connectivity.
- Management network.
- Cluster network.
- Quorum.
- Corosync.
- etcd.
- PostgreSQL.
- Ceph where required.
- Shared storage.
- Node membership.
- Fencing.
- HA resources.
- Migration.
- Recovery.

Provide guided workflows for:

- Cluster creation.
- Node join.
- Node removal.
- Maintenance.
- Quorum diagnostics.
- HA resource management.
- Migration.
- Cluster recovery.

Do not claim equivalence to VMware FT or other advanced HA
guarantees without actual implementation and empirical validation.

Cluster health must reflect runtime state, not configuration
metadata alone.

=======================================================================
19. TASK CENTER AND OPERATIONAL FEEDBACK
=======================================================================

Implement one unified task center for long-running operations.

Display:

- Task ID.
- Operation.
- Target.
- Initiating user.
- Start time.
- Duration.
- Progress.
- Current stage.
- Result.
- Error details.
- Logs.
- Safe retry where supported.

Task states:

QUEUED
RUNNING
VERIFYING
COMPLETED
WARNING
FAILED
CANCELLED
ROLLING_BACK
BLOCKED

Never fabricate progress.

Never show 100% before the actual operation and required
verification have completed.

Errors must explain the cause and provide actionable recovery steps.

=======================================================================
20. BACKEND, API AND FRONTEND COMPLETENESS
=======================================================================

Audit every Go package, module, interface, handler, service,
repository, function, method, goroutine and integration.

Audit every TypeScript module, component, hook, route, API client,
form, event handler and state transition.

For every menu and submenu, document:

- Frontend entry point.
- API dependencies.
- Backend endpoint.
- Handler.
- Service.
- Persistence.
- Privileged operation.
- Runtime behavior.
- Authorization.
- Tests.
- Documentation.

Identify and resolve:

- Stub endpoints.
- Metadata-only endpoints.
- Preview-only endpoints.
- Unwired handlers.
- Unused services.
- Dead functions.
- Incomplete operations.
- Missing validation.
- Missing authorization.
- Missing frontend integration.
- Incorrect response mapping.
- State synchronization errors.
- Missing error handling.

Use these implementation classifications:

FULLY IMPLEMENTED AND VERIFIED
IMPLEMENTED BUT NOT RUNTIME VERIFIED
PARTIALLY IMPLEMENTED
METADATA ONLY
PREVIEW ONLY
OPT-IN / DISABLED
NOT IMPLEMENTED
BLOCKED BY EXTERNAL DEPENDENCY

Every classification requires evidence.

Maintain OpenAPI consistency with actual HTTP behavior.

Reconcile discrepancies between README, PRR, OpenAPI and
implementation using the actual current source as evidence.

Do not invent endpoints or API capabilities.

=======================================================================
21. SECURITY AND DATA INTEGRITY
=======================================================================

Apply defense in depth.

Audit:

- Authentication.
- Authorization.
- RBAC.
- Sessions.
- CSRF.
- CORS.
- TLS.
- Secrets.
- Password handling.
- MFA.
- WebAuthn.
- API tokens.
- Unix sockets.
- SO_PEERCRED.
- Privileged helper.
- AppArmor.
- systemd sandboxing.
- SQL injection.
- Command injection.
- Path traversal.
- SSRF.
- Input validation.
- Audit logging.
- Supply chain security.

Require:

- Least privilege.
- Explicit privilege boundaries.
- No spoofable role headers.
- No plaintext secrets.
- No hardcoded production credentials.
- No unsafe shell interpolation.
- No unvalidated user paths.
- No unrestricted privileged commands.
- No silent security bypass.
- No unauthorized destructive operations.

Protect VM disks, storage pools, network settings, cluster state
and administrator credentials.

=======================================================================
22. PERFORMANCE, RELIABILITY AND OBSERVABILITY
=======================================================================

Evaluate:

- Go CPU and memory.
- Goroutine lifecycle.
- API latency.
- Frontend rendering.
- Large resource lists.
- Database query performance.
- Storage I/O.
- VM lifecycle.
- WebSocket.
- Task execution.
- Background workers.
- Network throughput.
- Resource contention.

Avoid:

- N+1 queries.
- Unbounded goroutines.
- Memory leaks.
- Excessive polling.
- Duplicate requests.
- Unnecessary frontend renders.
- Blocking API handlers.
- Unsafe concurrent mutations.

Use real profiling, metrics and benchmarks.

Do not publish fabricated performance comparisons.

Observability must distinguish real host metrics from unavailable
or unconfigured telemetry sources.

=======================================================================
23. DOCUMENTATION REBUILD
=======================================================================

Create two distinct documentation systems:

A. ADMINISTRATOR DOCUMENTATION.
B. DEVELOPER DOCUMENTATION.

Administrator documentation must be task-oriented, visual,
accurate and understandable.

Provide complete Bahasa Indonesia and English documentation.

ADMINISTRATOR MANUAL:

01. Introduction.
02. Supported Hardware.
03. Installation Overview.
04. Preparing Debian.
05. Fresh Debian Installation.
06. .deb Installation.
07. ISO/IMG Installation.
08. Creating Bootable USB.
09. iDRAC/iLO/IPMI Virtual Media.
10. BIOS and UEFI.
11. Disk and Partition Configuration.
12. First Boot Setup.
13. Datacenter and Node Management.
14. Hardware Management.
15. Storage Configuration.
16. Network Configuration.
17. VLAN and Bridge Configuration.
18. VM Creation.
19. Windows VM Installation.
20. Linux VM Installation.
21. Container Management.
22. ISO and Template Management.
23. Snapshots and Backups.
24. Restore and Recovery.
25. Cluster and HA.
26. Users and Permissions.
27. Security and TLS.
28. Monitoring and Troubleshooting.
29. Upgrade and Maintenance.
30. Uninstall and Recovery.

Each chapter must include:

- Purpose.
- Prerequisites.
- Supported versions.
- Step-by-step procedures.
- Actual GUI screenshots.
- Field explanations.
- Recommended values.
- Expected results.
- Warnings.
- Common errors.
- Recovery.
- Verification.
- Related procedures.

Use screenshots from the actual working application.

Never invent screenshots or present unimplemented UI as available.

DEVELOPER DOCUMENTATION:

- Architecture.
- API.
- Domain model.
- Go packages.
- Frontend architecture.
- Database.
- Migrations.
- Privileged helper.
- Build.
- Testing.
- CI/CD.
- Release engineering.
- Security.
- Contribution guidelines.

Keep documentation synchronized with actual implementation.

=======================================================================
24. TESTING AND EMPIRICAL VERIFICATION
=======================================================================

All claims must be backed by evidence.

Respect the repository's VM-first / CI-first build policy.

Use the designated Debian VM for builds and verification where
required by project governance.

Do not substitute unsupported local macOS builds for required
Debian VM verification.

Run appropriate:

- Go unit tests.
- Go race tests.
- Go integration tests.
- Static analysis.
- govulncheck.
- TypeScript checks.
- Frontend tests.
- Build verification.
- Dependency audits.
- ShellCheck.
- YAML validation.
- OpenAPI validation.
- SQL migration tests.
- API contract tests.
- RBAC tests.
- Security tests.
- Playwright tests.
- Accessibility tests.
- Performance tests.
- Installer tests.
- ISO boot tests.

24.1 INSTALLATION ACCEPTANCE

Test:

A. Fresh Debian 13 standalone.
B. Fresh Debian .deb installation.
C. Fresh Debian bootstrap installer.
D. Offline Debian installation.
E. ISO BIOS boot.
F. ISO UEFI boot.
G. Safe kernel mode where supported.
H. Secure Boot compatibility.
I. Multiple physical disks.
J. Existing data disks.
K. LVM installation.
L. ZFS installation where supported.
M. Management networking.
N. First-boot setup.
O. Web UI after reboot.
P. Service restart and recovery.
Q. Upgrade.
R. Rollback.
S. Three-node cluster.
T. Offline ISO installation.
U. Checksum and signature verification.

24.2 PRODUCT ACCEPTANCE

Test:

01. Administrator login.
02. First-run setup.
03. Hardware inventory.
04. Storage discovery.
05. Storage provisioning.
06. Bridge creation.
07. VLAN creation.
08. Management network protection.
09. ISO upload.
10. Windows VM creation.
11. Linux VM creation.
12. VM installation.
13. VM console.
14. VM hardware editing.
15. VM snapshot.
16. VM backup.
17. VM restore.
18. LXC creation.
19. Container console.
20. Container networking.
21. Container backup.
22. Task center.
23. User and RBAC.
24. Cluster health.
25. Migration.
26. API/CLI consistency.
27. Responsive UI.
28. Error handling.
29. Upgrade.
30. Recovery.

24.3 TEST EVIDENCE

For every test record:

- Environment.
- Hardware.
- Software version.
- Commit SHA.
- Artifact checksum.
- Exact procedure.
- Exact command where applicable.
- Expected result.
- Actual result.
- Logs.
- Evidence.
- Pass/fail.
- Limitations.

Nested VM testing is not bare-metal certification.

Physical hardware claims require physical hardware validation.

=======================================================================
25. PRODUCTION READINESS AND RELEASE GOVERNANCE
=======================================================================

Maintain an honest Production Readiness Review.

Distinguish:

- Source complete.
- Unit tests passed.
- Integration tests passed.
- VM runtime verified.
- Bare-metal verified.
- External dependency verified.
- Security reviewed.
- Production qualified.

A green CI pipeline does not prove production readiness.

A successful build does not prove installation.

An existing endpoint does not prove functionality.

A screenshot does not prove runtime integration.

A documentation claim does not prove verification.

Maintain explicit release blockers.

Do not hide:

- Missing integrations.
- Runtime gaps.
- External qualification requirements.
- Failed tests.
- Disabled capabilities.
- Known limitations.

Preserve historical PRR documents and release records.

Never rewrite historical test results to make a release appear
more complete.

=======================================================================
26. PRIORITIZED IMPLEMENTATION ROADMAP
=======================================================================

P0 — PRODUCT AND OPERATIONAL BLOCKERS

- Complete repository audit.
- Resolve critical broken workflows.
- Simplify navigation and information architecture.
- Fix misleading metadata-only success states.
- Complete Fresh Debian standalone installation.
- Complete ISO standalone installation.
- Unify installation specification.
- Resolve binary/artifact acquisition gaps.
- Validate package consistency.
- Protect installation disks.
- Complete first-boot setup.
- Make storage provisioning real.
- Make network apply real and recoverable.
- Complete VM creation and lifecycle.
- Complete container creation and lifecycle.
- Ensure UI works after reboot.
- Resolve critical security and data integrity issues.

P1 — CORE ADMINISTRATOR EXPERIENCE

- Datacenter and Node hierarchy.
- Storage manager.
- Network manager.
- VM wizard.
- CT wizard.
- ISO/template management.
- Task center.
- Hardware inventory.
- Administrator documentation.
- Installation and acceptance automation.

P2 — ADVANCED VIRTUALIZATION

- Cluster and HA workflows.
- Migration.
- Advanced storage.
- SDN.
- Backup and disaster recovery.
- Hardware passthrough.
- Windows guest optimization.
- Advanced monitoring.

P3 — ENTERPRISE EXTENSIONS

- Advanced orchestration.
- Automation.
- Multi-datacenter management.
- Federation.
- Additional integrations.

Do not prioritize P2/P3 while P0 blockers remain unresolved.

=======================================================================
27. NON-NEGOTIABLE ENGINEERING RULES
=======================================================================

01. Preserve working functionality.
02. No dummy production data.
03. No simulated operations.
04. No fake progress.
05. No fabricated telemetry.
06. No false success responses.
07. No metadata-only feature marked ACTIVE.
08. No preview-only feature presented as operational.
09. No hardcoded production secrets.
10. No insecure privileged execution.
11. No unauthorized destructive operations.
12. No disk wiping without confirmed selection.
13. No network apply without rollback protection.
14. No unverified compatibility claims.
15. No undocumented breaking changes.
16. No unnecessary technology migration.
17. No duplicate installation engines.
18. No inconsistent artifact versions.
19. No silent API contract changes.
20. No skipped failed tests.
21. No fabricated benchmarks.
22. No unsupported GA claims.
23. No unrelated configuration modifications.
24. No incomplete copy-paste documentation.
25. No task closure without evidence.
26. No invented repository files or functions.
27. No invented commands.
28. No assumption that upstream capability equals SparkVE support.
29. No removal of working modules without migration analysis.
30. No release without reproducible verification.

=======================================================================
28. REQUIRED AUDIT AND ENGINEERING DELIVERABLES
=======================================================================

Produce these complete, evidence-based artifacts:

01. EXECUTIVE_SUMMARY.md
02. REPOSITORY_INVENTORY.md
03. CURRENT_ARCHITECTURE_AUDIT.md
04. PRODUCT_USABILITY_AUDIT.md
05. UX_UI_REDESIGN_SPECIFICATION.md
06. REFERENCE_RESEARCH_MATRIX.md
07. INSTALLATION_AUDIT.md
08. FRESH_DEBIAN_INSTALLATION_PLAN.md
09. ISO_IMG_INSTALLATION_PLAN.md
10. UNIFIED_INSTALLER_ARCHITECTURE.md
11. FIRST_BOOT_WIZARD_SPECIFICATION.md
12. STORAGE_FUNCTIONALITY_AUDIT.md
13. NETWORK_FUNCTIONALITY_AUDIT.md
14. VM_CT_FUNCTIONALITY_AUDIT.md
15. API_BACKEND_FRONTEND_TRACEABILITY.md
16. SECURITY_AUDIT.md
17. PERFORMANCE_AUDIT.md
18. DOCUMENTATION_REBUILD_PLAN.md
19. ACCEPTANCE_TEST_PLAN.md
20. PRODUCTION_READINESS_REVIEW.md
21. MASTER_IMPLEMENTATION_TASK_LIST.md
22. RISK_AND_ROLLBACK_PLAN.md
23. RELEASE_QUALIFICATION_PLAN.md
24. FINAL_ENGINEERING_RECOMMENDATIONS.md

Every finding must include:

- Unique ID.
- Priority.
- Severity.
- Affected component.
- Exact file path.
- Exact function or endpoint.
- Evidence.
- Root cause.
- User impact.
- Operational impact.
- Proposed resolution.
- Dependencies.
- Acceptance criteria.
- Test requirements.
- Reference URL where applicable.

Do not create empty documents just to satisfy filenames.

Each document must contain actual findings or explicitly state
why its content is not yet available.

=======================================================================
29. FINAL ACCEPTANCE CRITERIA
=======================================================================

PRODUCT EXPERIENCE:

- Interface is understandable to Proxmox and VMware administrators.
- Datacenter, Node, VM and CT hierarchy is intuitive.
- Common operations are discoverable.
- Storage and network workflows are understandable.
- VM and CT creation use consistent wizards.
- Tasks and errors are transparent.
- Documentation matches the actual UI.

INSTALLATION:

- Fresh Debian installation works.
- ISO/IMG installation works.
- Both methods produce the same supported platform.
- Standalone and cluster modes are correctly separated.
- Package versions and artifacts are consistent.
- Offline installation works when advertised.
- Disk operations are safe.
- Network setup is recoverable.
- First-boot setup completes.
- Web UI is accessible after reboot.

FUNCTIONALITY:

- Core APIs execute actual operations.
- UI actions connect to real backend operations.
- Storage provisioning is real.
- Network changes are applied and validated.
- VM lifecycle works.
- Container lifecycle works.
- Console access works.
- Backup and restore work where advertised.
- Cluster functionality is validated where advertised.
- Errors are actionable.

ENGINEERING:

- Security controls are enforced.
- Tests pass with evidence.
- No critical unresolved regressions.
- No false production-ready claims.
- Documentation is complete.
- Installation and upgrade are repeatable.
- Rollback and recovery are tested.

ULTIMATE ADMINISTRATOR ACCEPTANCE TEST:

A Proxmox VE or VMware vSphere administrator must be able to:

1. Install SparkVE from Fresh Debian or bootable ISO.
2. Complete first-run setup.
3. Configure physical hardware.
4. Configure storage.
5. Configure management and VM networking.
6. Upload an ISO.
7. Create a Windows VM.
8. Install Windows.
9. Access its console.
10. Create and manage Linux VMs.
11. Create and manage LXC containers.
12. Configure snapshots and backups.
13. Monitor tasks and system health.
14. Troubleshoot common problems.
15. Maintain and upgrade the host.

All ordinary administrative operations must be achievable through
understandable workflows without requiring knowledge of SparkVE
internal implementation details.

=======================================================================
30. FINAL EXECUTION INSTRUCTIONS
=======================================================================

Start by inspecting the latest repository state, current branch,
commit SHA, project governance, release artifacts and all existing
installation/documentation workflows.

Do not start by adding menus, replacing architecture, creating
new installers or implementing unrelated features.

First establish:

- What currently works.
- What is partially implemented.
- What is metadata-only.
- What is preview-only.
- What is duplicated.
- What is misleading.
- What is missing.
- What is blocked by external dependencies.
- What has actually been runtime verified.
- What has only been tested in CI or virtual machines.

Prioritize administrator usability and operational correctness.

Treat installation, first-run setup, hardware, storage, networking,
VM management, container management, task management and
documentation as one connected product experience.

Use official Proxmox and VMware documentation as product
benchmarks, and official Debian/QEMU/libvirt documentation
as technical references.

Preserve SparkVE's existing technology stack unless a documented
engineering justification proves that a change is necessary.

Do not implement all features in one uncontrolled change.

Break work into traceable tasks with dependencies, acceptance
criteria, test plans and rollback strategies.

For MODE A, complete the audit and stop at the approval gate.

For MODE B, implement only approved tasks, preserve existing
working functionality, verify on the designated Debian VM and
update all related documentation.

FINAL PRODUCT PRINCIPLE:

BUILD ONE COHERENT VIRTUALIZATION PLATFORM.

DO NOT BUILD A COLLECTION OF DISCONNECTED MENUS,
METADATA RECORDS, PREVIEW ENDPOINTS, INSTALLATION SCRIPTS
AND INCOMPLETE DOCUMENTATION.

MAKE SPARKVE AS INTUITIVE TO OPERATE AS PROXMOX VE
AND AS OPERATIONALLY DISCIPLINED AS AN ENTERPRISE
VIRTUALIZATION PLATFORM.

EVERY CLAIMED FEATURE MUST BE REAL, INTEGRATED,
VERIFIED, SECURE, DOCUMENTED AND MAINTAINABLE.

=======================================================================
END OF UNIFIED MASTER PROMPT
=======================================================================
