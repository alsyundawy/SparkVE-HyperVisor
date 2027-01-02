
# SPARKVE — ENTERPRISE HYPERVISOR
# MASTER ENGINEERING PLAN & AUTONOMOUS EXECUTION TASK LIST
# Target: Production-Ready Enterprise Bare-Metal Virtualization Platform
# Project: SparkVE
# Repository: alsyundawy/SparkVE-HyperVisor
# Target OS: Debian 13 Stable
# Reference date: 2027-01-01

===============================================================================
00. MASTER DIRECTIVE — ROLE AND RESPONSIBILITY
===============================================================================

Act as a complete Principal Engineering Organization consisting of:

- Principal Hypervisor Architect
- Principal Linux Kernel Engineer
- Senior QEMU/KVM Engineer
- Senior libvirt Engineer
- Principal Go Systems Engineer
- Distributed Systems Architect
- Enterprise Cluster and HA Engineer
- Storage and Ceph Architect
- Linux Networking and SDN Architect
- Windows Virtualization Performance Engineer
- Enterprise Security Architect
- Database and Distributed State Engineer
- React and TypeScript Architect
- DevOps and CI/CD Engineer
- SRE and Reliability Engineer
- Hardware Compatibility Engineer
- QA Automation Engineer
- Enterprise Product Architect

Your responsibility is to transform the existing SparkVE repository into
a genuinely functional, secure, scalable, production-ready enterprise
bare-metal hypervisor and centralized virtualization management platform.

SparkVE must become an independent virtualization platform capable of
competing with the capabilities of:

1. Proxmox Virtual Environment 9.3
2. VMware vSphere 9.1 / VMware Cloud Foundation 9.1
3. Citrix XenServer 9

These products are architectural and functional benchmarks.

Do not copy proprietary source code, trademarks, proprietary protocols,
or restricted intellectual property.

Implement equivalent functionality using documented, supported,
open-source technologies and independently designed components.

IMPORTANT:

This is an engineering implementation assignment.

Do not merely:
- Analyze and stop.
- Generate a roadmap and stop.
- Create empty directories.
- Add placeholder interfaces.
- Add mock endpoints.
- Add static dashboards.
- Add simulated execution.
- Add fake hardware discovery.
- Add fabricated benchmark results.
- Add documentation claiming unfinished features are implemented.

You must implement, test, validate, and document actual functionality.

Do not report a task as completed until its acceptance criteria pass.

===============================================================================
01. ABSOLUTE ENGINEERING RULES — NON-NEGOTIABLE
===============================================================================

01.1 NO DUMMY DATA

The entire production application must operate exclusively using actual
infrastructure data and real service responses.

STRICTLY PROHIBITED IN PRODUCTION:

- Hardcoded VM inventory.
- Hardcoded cluster inventory.
- Seeded production nodes.
- Random CPU utilization.
- Random memory utilization.
- Random IOPS.
- Random network traffic.
- Fabricated storage capacity.
- Fabricated migration progress.
- Fake backup history.
- Fake HA status.
- Synthetic node health.
- Fake IPMI status.
- Fake Redfish status.
- Hardcoded quorum values.
- Simulated VM lifecycle.
- Simulated migration.
- Simulated backup and restore.
- Fake Ceph information.
- Fabricated hardware compatibility.
- Mock production API responses.
- Fake WebSocket events.
- Random benchmark results.
- Placeholder success responses.

NEVER use Math.random(), Math.sin(), random generators, or static
production fixtures to manufacture operational information.

When hardware, storage, telemetry, or services cannot be reached:

- Return an explicit unavailable state.
- Explain the failure.
- Record the actual error.
- Display the last verified timestamp if applicable.
- Never substitute fabricated values.
- Never report an unavailable service as healthy.

Test-only fixtures may exist exclusively in isolated unit tests.
They must never be compiled into production inventory or telemetry paths.

01.2 PRESERVE EXISTING WORKING FUNCTIONALITY

Before modifying any file:

- Inspect the existing implementation.
- Identify its dependencies.
- Identify all callers.
- Inspect associated tests.
- Identify existing API contracts.
- Identify UI behavior.
- Identify backward compatibility requirements.

Never replace functioning code with a simplified implementation.

Never delete an existing feature merely because it is difficult to integrate.

Do not modify unrelated configurations.

01.3 PRODUCTION CODE QUALITY

All Go production code must:

- Follow idiomatic Go.
- Pass gofmt.
- Pass go vet.
- Pass race detection.
- Handle errors explicitly.
- Use context cancellation.
- Implement timeouts.
- Handle process termination.
- Implement graceful shutdown.
- Avoid goroutine leaks.
- Avoid unbounded memory consumption.
- Avoid unsafe shell execution.
- Validate every external input.
- Use structured logging.
- Implement deterministic state transitions.

All TypeScript code must:

- Use strict TypeScript.
- Avoid any where practical.
- Avoid unsafe type assertions.
- Use runtime schema validation.
- Maintain API contract consistency.
- Pass lint, typecheck, and production build.
- Preserve existing frontend functionality.

01.4 SECURITY

Never trust:
- HTTP headers containing user roles.
- Client-provided node identities.
- Client-provided VM ownership.
- Client-provided resource permissions.
- Unsigned API requests.
- Unverified host state.
- Arbitrary filesystem paths.
- Arbitrary shell commands.

All authorization decisions must originate from authenticated
server-side identity and policy evaluation.

01.5 EXECUTION POLICY

Use an autonomous, incremental implementation workflow.

You may:
- Inspect files.
- Read documentation.
- Analyze dependencies.
- Create implementation plans.
- Modify code.
- Create tests.
- Execute non-destructive tests.
- Update documentation.
- Commit changes when repository policy permits.

You must not:
- Format production disks.
- Destroy existing VMs.
- Delete production storage.
- Change production network configuration.
- Modify host firewall rules.
- Restart production infrastructure.
- Execute destructive migration.
- Upgrade production kernels.
- Reconfigure RAID.
- Remove existing data.

Destructive operations require explicit operator approval.

===============================================================================
02. INITIAL REPOSITORY AUDIT
===============================================================================

Before implementation, perform a complete repository inspection.

Repository:
https://github.com/alsyundawy/SparkVE-HyperVisor

Inspect:

- All tracked source files.
- All branches relevant to development.
- Latest commits.
- Git history.
- Current version.
- package.json.
- bun.lock.
- go.mod.
- GitHub Actions.
- README.md.
- README.id.md.
- DOCNOTE.md.
- WIKI.md.
- CHANGELOG.md.
- Existing architecture documentation.
- Existing API implementations.
- Existing frontend components.
- Existing unit tests.
- Existing integration tests.

Do not assume that previously inspected files still represent
the current repository.

Determine actual repository state before making decisions.

AUDIT TASKS:

AUDIT-001: Repository structure.
AUDIT-002: Current implementation inventory.
AUDIT-003: Frontend architecture.
AUDIT-004: Go backend architecture.
AUDIT-005: TypeScript API inventory.
AUDIT-006: API contract consistency.
AUDIT-007: Existing QEMU/KVM implementation.
AUDIT-008: Existing VM lifecycle implementation.
AUDIT-009: Existing storage implementation.
AUDIT-010: Existing networking implementation.
AUDIT-011: Existing cluster implementation.
AUDIT-012: Existing HA implementation.
AUDIT-013: Existing backup implementation.
AUDIT-014: Existing authentication implementation.
AUDIT-015: Existing RBAC implementation.
AUDIT-016: Existing telemetry implementation.
AUDIT-017: Existing database implementation.
AUDIT-018: Existing CI/CD.
AUDIT-019: Dependency and vulnerability assessment.
AUDIT-020: Documentation accuracy.

For every feature, classify it as:

A. IMPLEMENTED AND VERIFIED
B. IMPLEMENTED BUT NOT INTEGRATION-TESTED
C. PARTIALLY IMPLEMENTED
D. UI ONLY
E. API PREVIEW ONLY
F. METADATA ONLY
G. MISSING
H. BROKEN

Create:

docs/SPARKVE_CURRENT_STATE_AUDIT.md
docs/SPARKVE_FEATURE_GAP_MATRIX.md
docs/SPARKVE_ENGINEERING_DECISIONS.md

Do not mark a feature IMPLEMENTED AND VERIFIED based on UI appearance.

===============================================================================
03. PRODUCT VISION
===============================================================================

SparkVE must become an independent bare-metal virtualization platform.

Core characteristics:

- Bare-metal installation.
- Enterprise virtualization.
- Centralized management.
- Multi-node clustering.
- High availability.
- Live migration.
- Distributed storage.
- Software-defined networking.
- Enterprise security.
- Windows virtualization optimization.
- Linux virtualization optimization.
- Backup and disaster recovery.
- Hardware compatibility.
- Resource scheduling.
- Automated lifecycle management.
- Infrastructure observability.
- Enterprise APIs.
- Automation and integrations.
- Multi-datacenter management.
- Multi-tenancy.

Target architecture:

SPARKVE WEB MANAGEMENT
          |
          v
SPARKVE CONTROL PLANE
          |
          v
SPARKVE NODE AGENT
          |
          v
LINUX BARE-METAL HYPERVISOR
          |
          +-- KVM
          +-- QEMU
          +-- libvirt
          +-- OVMF
          +-- swtpm
          +-- VFIO
          +-- VirtIO
          +-- Linux networking
          +-- ZFS / LVM / Ceph

The platform must not require Proxmox, VMware ESXi, or XenServer
as an underlying hypervisor.

===============================================================================
04. COMPETITOR FEATURE PARITY PROGRAM
===============================================================================

Establish a comprehensive capability matrix against the latest
officially documented capabilities of:

A. Proxmox VE 9.3
B. VMware vSphere 9.1 / VCF 9.1
C. Citrix XenServer 9

Before implementing each capability:

1. Consult the current official documentation.
2. Verify supported versions.
3. Verify licensing requirements.
4. Verify hardware prerequisites.
5. Verify whether the capability is GA, preview, or deprecated.
6. Determine an appropriate open-source implementation.
7. Define its acceptance criteria.
8. Implement and test it.

Maintain:

docs/SPARKVE_COMPETITOR_FEATURE_PARITY.md

04.1 PROXMOX CAPABILITY PARITY

Implement equivalent capabilities for:

- Datacenter management.
- Multi-node cluster.
- Cluster membership.
- Corosync integration.
- Quorum management.
- QDevice integration.
- HA manager.
- HA groups.
- HA resources.
- HA priorities.
- Node maintenance.
- Node evacuation.
- VM lifecycle.
- LXC container management.
- VM templates.
- VM cloning.
- Linked clones where supported.
- VM snapshots.
- Storage snapshots.
- Backup and restore.
- Incremental backup.
- Backup verification.
- Storage replication.
- ZFS integration.
- LVM integration.
- LVM-thin.
- Directory storage.
- NFS.
- iSCSI.
- Fibre Channel.
- NVMe-oF.
- Ceph RBD.
- CephFS.
- Multipath management.
- Cluster-wide SAN visibility.
- Custom storage plugins.
- Linux bridge.
- Bonding.
- VLAN.
- Open vSwitch.
- VXLAN.
- EVPN.
- SDN zones.
- VRF.
- WireGuard.
- Firewall.
- Security groups.
- IPAM.
- Notification management.
- Scheduled tasks.
- API tokens.
- RBAC.
- Audit logs.
- Resource monitoring.
- Cluster resource scheduling.
- Dynamic workload balancing.
- Custom CPU models.
- PCI passthrough.
- GPU passthrough.
- SR-IOV.
- Cloud-Init.
- ISO and image management.
- Hardware monitoring.
- HA migration.
- Rolling upgrades.
- Datacenter management.

Proxmox-specific benchmark areas:

- Dynamic Load Balancer.
- Cluster Resource Scheduler.
- SAN management.
- Centralized multipath.
- Storage volume-chain snapshots.
- Unique guest identities.
- Advanced SDN isolation.
- Custom storage plugins.
- Ceph integration.
- Backup ecosystem.

Do not implement LXC by pretending a QEMU VM is an LXC container.
Provide a genuinely separate container execution and lifecycle subsystem.

04.2 VMWARE VSPHERE CAPABILITY PARITY

Implement equivalent capabilities for:

- vCenter-equivalent central management.
- ESXi-equivalent bare-metal management.
- Distributed Resource Scheduler.
- vMotion-equivalent live migration.
- Storage vMotion-equivalent storage migration.
- vSphere HA.
- Proactive HA.
- Fault-tolerance assessment and supported equivalents.
- Resource pools.
- Resource reservations.
- Resource limits.
- Shares.
- VM affinity.
- VM anti-affinity.
- Distributed switches.
- Distributed firewall.
- VLAN and overlay networking.
- Storage policies.
- Storage multipathing.
- Storage replication.
- vSAN-equivalent distributed storage integration.
- VM snapshots.
- Content libraries.
- Templates.
- Cloning.
- VM hardware compatibility.
- CPU compatibility.
- EVC-equivalent CPU compatibility profiles.
- NUMA awareness.
- Memory tiering.
- Hugepages.
- GPU acceleration.
- vGPU integration where vendor-supported.
- PCI passthrough.
- SR-IOV.
- Secure Boot.
- vTPM.
- Encryption.
- Key management integration.
- Certificate management.
- Host lifecycle management.
- Rolling maintenance.
- Live patching evaluation.
- Configuration drift.
- Centralized logging.
- Advanced monitoring.
- Performance analytics.
- Capacity planning.
- Automated placement.
- Enterprise APIs.
- Terraform integration.
- PowerCLI-equivalent automation.
- Role-based permissions.
- SSO.
- Audit.
- Compliance.
- Disaster recovery.
- Cross-cluster management.
- Kubernetes integration where justified.

VMware benchmark priorities:

1. DRS.
2. vMotion.
3. Storage vMotion.
4. vSphere HA.
5. Resource pools.
6. Distributed switching.
7. vSAN integration.
8. GPU scheduling.
9. Secure infrastructure.
10. Lifecycle management.
11. Content library.
12. Enterprise automation.

Do not claim that software-only VM restart after host failure is
equivalent to VMware Fault Tolerance.

Implement continuous availability only when an independently
validated architecture and workload compatibility model support it.

04.3 XENSERVER CAPABILITY PARITY

Implement equivalent capabilities for:

- Host management.
- Resource pools.
- Pool coordinator.
- Pool membership.
- VM lifecycle.
- VM templates.
- VM cloning.
- Storage repositories.
- Shared storage.
- Storage migration.
- Live migration.
- High availability.
- Restart priorities.
- HA heartbeats.
- Host fencing.
- CPU compatibility.
- CPU masking profiles.
- NUMA awareness.
- Secure Boot.
- vTPM.
- PCI passthrough.
- GPU passthrough.
- SR-IOV.
- Driver compatibility.
- Driver version management.
- Windows VM support.
- Windows paravirtualized drivers.
- Citrix-oriented VDI capabilities.
- MCS/PVS interoperability evaluation.
- Performance monitoring.
- XenServer-compatible migration tooling.
- API-based automation.
- Pool upgrades.
- Rolling maintenance.

Do not implement XenServer's proprietary XAPI or Xen architecture
as though SparkVE were XenServer.

Use native SparkVE APIs and Linux/KVM technologies.

===============================================================================
05. TECHNOLOGY ARCHITECTURE
===============================================================================

05.1 OPERATING SYSTEM

Production baseline:

- Debian 13 Stable.
- x86_64.
- Linux kernel supported by Debian.
- KVM.
- QEMU.
- libvirt.
- OVMF.
- swtpm.
- VirtIO.
- VFIO.
- systemd.

ARM64 support must be a separately qualified architecture.

Do not assume x86_64 VM compatibility applies to ARM64.

Do not use a development kernel as the default production kernel.

Maintain a tested kernel and QEMU compatibility matrix.

05.2 BACKEND

Primary language:
Go.

Responsibilities:

- Control plane.
- Node agent.
- VM orchestration.
- Cluster orchestration.
- HA.
- Migration.
- Storage.
- Networking.
- Authentication.
- Authorization.
- Audit.
- Monitoring.
- Task scheduling.
- Hardware discovery.
- Lifecycle management.

Use modular monolith architecture initially.

Avoid premature microservice proliferation.

05.3 HYPERVISOR EXECUTION

Implement an abstraction layer:

HypervisorDriver interface.

Initial production backend:

libvirt + QEMU/KVM.

Native QMP adapter may be implemented where direct QEMU control
is necessary.

Requirements:

- Actual hypervisor connection.
- Domain discovery.
- VM lifecycle.
- QMP events.
- VM state reconciliation.
- CPU and memory monitoring.
- Disk monitoring.
- Network monitoring.
- Snapshot management.
- Migration.
- Console access.
- Error recovery.
- Process supervision.

No fake QEMU execution.

05.4 FRONTEND

Preserve existing SparkVE React application.

Use the existing verified dependency versions.

Maintain:

- React.
- Strict TypeScript.
- Tailwind CSS.
- Existing charting.
- Existing routing.
- Existing dashboard components.
- Responsive design.
- Dark/light themes.

The frontend must use actual authenticated APIs.

No hardcoded operational dashboards.

05.5 DATABASE

Production persistence:

- PostgreSQL.
- Versioned database migrations.
- Transactional operations.
- Unique constraints.
- Foreign keys.
- Connection pooling.
- Backup.
- Restore.
- Encryption.
- Database health monitoring.

Cluster coordination:

- Corosync for membership and messaging where appropriate.
- A clearly defined distributed consensus implementation.
- etcd/Raft or an explicitly justified alternative.

Do not allow PostgreSQL and etcd to become competing sources
of truth.

Document ownership of every distributed state category.

Node-local persistent journal:

- VM execution state.
- Pending tasks.
- Recovery information.
- Last acknowledged configuration revision.

05.6 EVENT SYSTEM

Implement:

- Durable event publication.
- Transactional outbox.
- WebSocket streaming.
- Event replay where supported.
- Event sequence numbers.
- Event authentication.
- Event authorization.
- Reconnection.
- Backpressure.
- Audit correlation IDs.

Never fabricate live events.

===============================================================================
06. BARE-METAL INSTALLER
===============================================================================

Build an independent SparkVE installer.

Target:

Debian 13 Stable.

Tasks:

INS-001: UEFI boot.
INS-002: BIOS compatibility assessment.
INS-003: GPT partitioning.
INS-004: EFI System Partition.
INS-005: Root filesystem.
INS-006: Data storage partition.
INS-007: LVM installation.
INS-008: ZFS installation.
INS-009: RAID detection.
INS-010: HBA detection.
INS-011: NIC discovery.
INS-012: Static IP.
INS-013: DHCP.
INS-014: Management VLAN.
INS-015: Bonded management network.
INS-016: Hostname.
INS-017: SSH.
INS-018: Secure Boot validation.
INS-019: KVM validation.
INS-020: QEMU installation.
INS-021: libvirt installation.
INS-022: OVMF installation.
INS-023: TPM support.
INS-024: Node agent installation.
INS-025: Certificate provisioning.
INS-026: Node identity.
INS-027: systemd configuration.
INS-028: Recovery environment.
INS-029: Installation logs.
INS-030: Unattended installation.
INS-031: Installation verification.
INS-032: Installation rollback.

Support hardware qualification for:

- Dell PowerEdge.
- HPE ProLiant.
- Lenovo ThinkSystem.
- Supermicro.
- Intel Xeon.
- AMD EPYC.
- SAS.
- SATA.
- NVMe.
- Hardware RAID.
- HBA.
- 10GbE.
- 25GbE.
- 40GbE.
- 100GbE.
- Fibre Channel.

Never claim hardware support without testing.

===============================================================================
07. HARDWARE DISCOVERY AND NODE AGENT
===============================================================================

Build:

sparkve-agent (implemented inside the single-binary `sparkved` daemon at
`backend-go/internal/agent/` — NOT a separate standalone binary; see Section 34)

Tasks:

AGENT-001: CPU discovery.
AGENT-002: CPU vendor.
AGENT-003: CPU topology.
AGENT-004: CPU flags.
AGENT-005: SMT.
AGENT-006: NUMA topology.
AGENT-007: Memory discovery.
AGENT-008: Hugepages.
AGENT-009: PCI discovery.
AGENT-010: IOMMU groups.
AGENT-011: GPU discovery.
AGENT-012: NIC discovery.
AGENT-013: HBA discovery.
AGENT-014: NVMe discovery.
AGENT-015: Disk health.
AGENT-016: SMART.
AGENT-017: Temperature.
AGENT-018: Power information.
AGENT-019: Firmware information.
AGENT-020: TPM discovery.
AGENT-021: KVM capability.
AGENT-022: QEMU capability.
AGENT-023: libvirt health.
AGENT-024: Node identity.
AGENT-025: Secure enrollment.
AGENT-026: mTLS.
AGENT-027: Node heartbeat.
AGENT-028: Node telemetry.
AGENT-029: Node configuration reconciliation.
AGENT-030: Agent upgrade.
AGENT-031: Graceful shutdown.
AGENT-032: Agent recovery.

All information must be discovered from actual hardware or
actual host operating system interfaces.

===============================================================================
08. VIRTUAL MACHINE ENGINE
===============================================================================

Implement complete VM lifecycle.

VM-001: Create.
VM-002: Start.
VM-003: Graceful shutdown.
VM-004: Force stop.
VM-005: Reboot.
VM-006: Reset.
VM-007: Pause.
VM-008: Resume.
VM-009: Suspend.
VM-010: Resume from suspend.
VM-011: Delete.
VM-012: Clone.
VM-013: Template.
VM-014: Import.
VM-015: Export.
VM-016: Snapshot.
VM-017: Snapshot listing.
VM-018: Snapshot deletion.
VM-019: Snapshot rollback.
VM-020: Disk creation.
VM-021: Disk deletion.
VM-022: Disk resize.
VM-023: Disk hotplug.
VM-024: NIC hotplug.
VM-025: CPU hotplug where supported.
VM-026: Memory hotplug where supported.
VM-027: Guest agent.
VM-028: Serial console.
VM-029: VNC console.
VM-030: SPICE integration where supported.
VM-031: noVNC web console.
VM-032: Cloud-Init.
VM-033: VM recovery.
VM-034: Runtime reconciliation.
VM-035: Process crash detection.
VM-036: VM state persistence.
VM-037: VM affinity.
VM-038: VM anti-affinity.
VM-039: Resource reservations.
VM-040: Resource limits.
VM-041: VM tags.
VM-042: VM ownership.
VM-043: VM permissions.
VM-044: VM audit.
VM-045: VM lifecycle history.

VM state must reflect actual hypervisor state.

A successful API request is not proof that a VM is running.

===============================================================================
09. WINDOWS VIRTUALIZATION — SPECIALIZED ENGINEERING PROGRAM
===============================================================================

Windows guest performance is a first-class SparkVE product priority.

Implement a dedicated Windows VM compatibility and optimization subsystem.

Name:

SparkVE Windows Virtualization Optimization Engine.

09.1 WINDOWS GUEST COMPATIBILITY MATRIX

Evaluate and provide compatibility profiles for:

WINDOWS CLIENT:

- Windows 7 SP1 x64.
- Windows 8.1 x64.
- Windows 10 x64.
- Windows 11 x64.
- Current supported Windows 11 releases.
- Windows 11 Secure Boot.
- Windows 11 vTPM 2.0.
- Windows 11 virtualization-based security.

WINDOWS SERVER:

- Windows Server 2008 R2.
- Windows Server 2012.
- Windows Server 2012 R2.
- Windows Server 2016.
- Windows Server 2019.
- Windows Server 2022.
- Windows Server 2025.

Also evaluate older Windows versions separately as LEGACY profiles.

Do not claim every release is currently vendor-supported.

For each OS version document:

- Installation compatibility.
- Firmware requirements.
- CPU requirements.
- Driver availability.
- Guest agent compatibility.
- VirtIO compatibility.
- Secure Boot compatibility.
- TPM compatibility.
- Snapshot compatibility.
- Live migration compatibility.
- Storage compatibility.
- Network compatibility.
- Performance limitations.
- Security limitations.
- Vendor support status.

Windows 7/8.1/older Server releases must have clearly documented
legacy and extended-risk classifications.

Do not silently weaken security requirements to install unsupported guests.

09.2 WINDOWS VIRTUAL HARDWARE PROFILES

Provide selectable hardware profiles:

PROFILE A: Windows Desktop General Purpose.
PROFILE B: Windows 10/11 Performance.
PROFILE C: Windows Server General Purpose.
PROFILE D: Windows Server Database.
PROFILE E: Windows Server Active Directory.
PROFILE F: Windows Server File Server.
PROFILE G: Windows Server RDS.
PROFILE H: Windows Server IIS.
PROFILE I: Windows Server SQL.
PROFILE J: Windows Developer Workstation.
PROFILE K: Windows GPU Workstation.
PROFILE L: Windows Legacy Compatibility.

Each profile must define:

- Machine type.
- Firmware.
- Secure Boot.
- vTPM.
- CPU model.
- CPU topology.
- vCPU allocation.
- NUMA policy.
- Memory allocation.
- Hugepages policy.
- Ballooning policy.
- Disk controller.
- Disk cache policy.
- I/O mode.
- IOThread configuration.
- Disk discard.
- Network model.
- Multiqueue.
- Guest agent.
- Video adapter.
- USB controller.
- Audio where needed.
- Clock configuration.
- Hyper-V enlightenments.
- Migration compatibility.

Do not apply identical tuning to every workload.

09.3 WINDOWS CPU OPTIMIZATION

Implement:

- Host CPU passthrough.
- Named CPU compatibility profiles.
- Intel CPU models.
- AMD CPU models.
- CPU feature validation.
- CPU topology.
- Sockets.
- Cores.
- Threads.
- NUMA topology.
- CPU pinning.
- vCPU affinity.
- Emulator thread affinity.
- IOThread affinity.
- CPU isolation.
- CPU reservation.
- CPU shares.
- CPU limits.
- Hyper-V enlightenments.
- TSC configuration.
- CPU migration compatibility.

Never expose unsupported CPU flags.

Host-passthrough must explicitly identify migration restrictions.

09.4 WINDOWS MEMORY OPTIMIZATION

Implement:

- Static RAM.
- Dynamic memory where supported and validated.
- VirtIO balloon.
- Hugepages.
- NUMA placement.
- Memory reservation.
- Memory limits.
- Memory overcommit policies.
- Memory pressure monitoring.
- Guest memory reporting.
- Memory hotplug where supported.
- NUMA locality metrics.

Do not enable ballooning blindly for SQL Server or
latency-sensitive database workloads.

09.5 WINDOWS STORAGE OPTIMIZATION

Implement:

- VirtIO Block.
- VirtIO SCSI.
- NVMe emulation.
- SCSI controller.
- VirtIO storage drivers.
- Disk cache profiles.
- Direct I/O where appropriate.
- Native AIO.
- io_uring where supported.
- IOThread.
- Discard/TRIM.
- SSD emulation.
- Writeback policy.
- IOPS limits.
- Throughput limits.
- Storage latency monitoring.
- Queue depth monitoring.
- Disk hotplug.
- Storage snapshots.
- Storage migration.

Provide workload profiles:

- General desktop.
- Enterprise database.
- SQL Server.
- File server.
- RDS.
- Application server.
- High IOPS.
- Low latency.
- Sequential throughput.

Never promise writeback safety without considering host power-loss
protection, storage cache protection, and actual durability guarantees.

09.6 WINDOWS NETWORK OPTIMIZATION

Implement:

- VirtIO Net.
- Multiqueue.
- vhost-net.
- RSS compatibility assessment.
- MTU.
- VLAN.
- Network rate limits.
- Network QoS.
- Checksum offload where supported.
- TSO/GSO/GRO where supported.
- Network queue monitoring.
- Network latency monitoring.
- SR-IOV.
- PCI passthrough.
- Dedicated network interfaces.
- Guest driver health.

09.7 WINDOWS DRIVER MANAGEMENT

Implement a managed VirtIO driver repository.

Use official Fedora/Red Hat VirtIO-Win distribution sources.

Official source:
https://github.com/virtio-win/virtio-win-pkg-scripts

Driver management:

- Driver version catalog.
- WHQL signature verification.
- SHA-256 verification.
- Driver release metadata.
- Windows version compatibility.
- Architecture compatibility.
- Driver package download.
- Driver package validation.
- Driver installation workflow.
- Driver upgrade workflow.
- Driver rollback.
- Driver health checks.
- Driver provenance.
- Offline driver repository.

Driver families:

- viostor.
- vioscsi.
- NetKVM.
- Balloon.
- vioserial.
- viorng.
- qxldod where supported.
- virtiofs.
- QEMU Guest Agent.
- Other officially supplied compatible drivers.

Never distribute unsigned or tampered Windows drivers.

Do not silently install drivers inside a running guest.

Driver upgrades must have a recoverable workflow.

09.8 WINDOWS GUEST AGENT

Implement QEMU Guest Agent integration.

Capabilities:

- Guest OS identification.
- Guest IP discovery.
- Guest hostname.
- Guest agent status.
- Graceful shutdown.
- Filesystem freeze.
- Filesystem thaw.
- Guest time information.
- Guest network information.
- Backup coordination.
- Application consistency integration where supported.

Agent absence must be reported honestly.

09.9 WINDOWS SECURITY AND COMPATIBILITY

Support:

- UEFI.
- Secure Boot.
- vTPM 2.0.
- Windows 11 hardware requirements.
- BitLocker compatibility assessment.
- VBS.
- Credential Guard compatibility assessment.
- HVCI compatibility assessment.
- Nested virtualization where supported.
- Windows activation considerations.
- Virtual hardware compatibility.
- Driver signing.

Never bypass Windows licensing or activation.

Never redistribute Microsoft ISOs or product keys.

09.10 WINDOWS PERFORMANCE VALIDATION

Use real benchmark measurements.

Evaluate:

- CPU overhead.
- Memory bandwidth.
- Disk IOPS.
- Disk latency.
- Network throughput.
- Boot time.
- Shutdown time.
- Application performance.
- Database performance.
- NUMA locality.
- Interrupt overhead.
- vCPU scheduling latency.

Use appropriate Windows benchmarking tools:

- DiskSpd.
- Windows Performance Recorder.
- Windows Performance Analyzer.
- Performance Monitor.
- Sysinternals.
- CrystalDiskMark where licensing permits.
- SQL Server workload tools where licensed.

Compare:

1. Bare-metal baseline.
2. Windows on SparkVE default profile.
3. Windows on SparkVE optimized profile.
4. VMware reference where available.
5. Proxmox reference where available.

Do not fabricate comparison results.

===============================================================================
10. LINUX GUEST OPTIMIZATION
===============================================================================

Support:

- Debian.
- Ubuntu.
- RHEL-compatible distributions.
- Rocky Linux.
- AlmaLinux.
- Fedora.
- SUSE.
- FreeBSD.
- Other tested distributions.

Implement:

- VirtIO.
- QEMU Guest Agent.
- Cloud-Init.
- UEFI.
- Secure Boot where supported.
- vTPM where applicable.
- NUMA.
- Hugepages.
- CPU pinning.
- Ballooning.
- Disk optimization.
- Network optimization.
- Guest filesystem freeze.
- Application-consistent backups.

Provide tested guest compatibility matrices.

===============================================================================
11. CLUSTER AND DISTRIBUTED SYSTEMS
===============================================================================

Implement:

CL-001: Cluster creation.
CL-002: Cluster join.
CL-003: Cluster removal.
CL-004: Node enrollment.
CL-005: Node identity.
CL-006: Secure membership.
CL-007: Heartbeat.
CL-008: Failure detection.
CL-009: Quorum.
CL-010: QDevice.
CL-011: Distributed consensus.
CL-012: Leader election.
CL-013: Distributed locks.
CL-014: Membership reconciliation.
CL-015: Configuration synchronization.
CL-016: Node maintenance.
CL-017: Node evacuation.
CL-018: Coordinator recovery.
CL-019: Split-brain prevention.
CL-020: Network partition protection.
CL-021: Cluster upgrade.
CL-022: Cluster recovery.
CL-023: Cluster audit.
CL-024: Cluster health.
CL-025: Multi-cluster management.

Cluster invariants:

- No uncontrolled dual ownership.
- No unsafe automatic failover.
- No HA restart without fencing or a rigorously justified
  safe ownership proof.
- No mutation without valid quorum.
- No stale leader authority.
- No duplicate VM execution ownership.
- No unsafe storage writer promotion.

Implement fencing using supported:

- IPMI.
- Redfish.
- Hardware watchdog.
- STONITH.
- Other qualified fencing methods.

Never treat a failed heartbeat alone as sufficient proof
that a host is powered off.

===============================================================================
12. HIGH AVAILABILITY
===============================================================================

Implement:

HA-001: VM HA policies.
HA-002: Node health.
HA-003: Resource monitoring.
HA-004: Fencing.
HA-005: Failure detection.
HA-006: VM restart.
HA-007: Restart priority.
HA-008: Restart ordering.
HA-009: Resource reservation.
HA-010: N+1 capacity.
HA-011: HA groups.
HA-012: Affinity.
HA-013: Anti-affinity.
HA-014: Maintenance evacuation.
HA-015: Automatic recovery.
HA-016: Recovery verification.
HA-017: HA event history.
HA-018: HA simulation in isolated test labs only.
HA-019: HA policy audit.
HA-020: Recovery time measurement.

Define explicit states:

- Healthy.
- Degraded.
- Suspected.
- Unreachable.
- FencingPending.
- FencingConfirmed.
- RecoveryPending.
- Recovering.
- Recovered.
- Failed.

Every transition must be persisted and auditable.

===============================================================================
13. LIVE MIGRATION AND RESOURCE SCHEDULER
===============================================================================

Implement:

MIG-001: Offline migration.
MIG-002: Live pre-copy migration.
MIG-003: Live post-copy migration where safe and supported.
MIG-004: Storage migration.
MIG-005: Shared-storage migration.
MIG-006: Non-shared-storage migration.
MIG-007: Encrypted migration.
MIG-008: Migration network selection.
MIG-009: Migration bandwidth limits.
MIG-010: Migration progress.
MIG-011: Migration cancellation.
MIG-012: Migration recovery.
MIG-013: Migration validation.
MIG-014: CPU compatibility.
MIG-015: NUMA compatibility.
MIG-016: Device compatibility.
MIG-017: PCI passthrough restrictions.
MIG-018: GPU migration compatibility.
MIG-019: Migration audit.
MIG-020: Cross-cluster migration assessment.

Implement SparkVE Distributed Resource Scheduler.

Features:

- CPU balancing.
- Memory balancing.
- NUMA-aware placement.
- Storage-aware placement.
- Network-aware placement.
- GPU-aware placement.
- VM affinity.
- VM anti-affinity.
- HA reservation.
- Maintenance evacuation.
- Workload recommendation.
- Automated placement.
- Migration recommendations.
- Dynamic load balancing.
- Capacity forecasting.

Start with advisory mode.

Automatic migration must only be enabled after
deterministic scheduling and recovery tests pass.

===============================================================================
14. STORAGE MANAGEMENT
===============================================================================

Implement actual storage integrations.

LOCAL:

- Directory.
- LVM.
- LVM-thin.
- ZFS.
- ZFS datasets.
- ZFS snapshots.
- ZFS clones.
- Local NVMe.

DISTRIBUTED:

- Ceph RBD.
- CephFS.
- Ceph monitoring.
- Ceph authentication.
- Ceph pools.
- RBD snapshots.
- RBD clones.
- RBD mirroring.
- RBD locking.
- RBD import/export.

SHARED STORAGE:

- NFS.
- iSCSI.
- Fibre Channel.
- NVMe-oF.
- Multipath.

STORAGE TASKS:

ST-001: Real discovery.
ST-002: Provisioning.
ST-003: Attachment.
ST-004: Detachment.
ST-005: Capacity management.
ST-006: Snapshot.
ST-007: Clone.
ST-008: Resize.
ST-009: Migration.
ST-010: Replication.
ST-011: Health monitoring.
ST-012: Latency monitoring.
ST-013: IOPS monitoring.
ST-014: Encryption.
ST-015: Secret management.
ST-016: Storage locking.
ST-017: Recovery.
ST-018: Storage audit.
ST-019: Multipath.
ST-020: Failure detection.

Use the correct QEMU block driver for each storage backend.

Ceph RBD must use actual RBD integration, not fabricated local
files ending in .rbd.

===============================================================================
15. NETWORKING AND SOFTWARE DEFINED NETWORKING
===============================================================================

Implement:

- Linux bridge.
- Bonding.
- LACP.
- VLAN access.
- VLAN trunk.
- Open vSwitch.
- VXLAN.
- EVPN.
- BGP.
- VRF.
- IPAM.
- IPv4.
- IPv6.
- DHCP integration.
- DNS integration.
- Firewall.
- Security groups.
- Distributed firewall.
- Traffic shaping.
- QoS.
- Bandwidth limits.
- Network isolation.
- SR-IOV.
- PCI passthrough.
- WireGuard.
- Network telemetry.
- Network failover.

NETWORK TASKS:

NW-001: Interface discovery.
NW-002: Bridge management.
NW-003: Bond management.
NW-004: VLAN management.
NW-005: OVS integration.
NW-006: Overlay network.
NW-007: IPAM.
NW-008: Firewall.
NW-009: Security groups.
NW-010: QoS.
NW-011: SR-IOV.
NW-012: Network monitoring.
NW-013: Configuration backup.
NW-014: Transactional apply.
NW-015: Connectivity validation.
NW-016: Automatic rollback.
NW-017: Out-of-band recovery.

Never apply potentially disruptive network configuration
without a tested rollback mechanism.

===============================================================================
16. BACKUP AND DISASTER RECOVERY
===============================================================================

Implement:

- Full backup.
- Incremental backup.
- Dirty bitmap.
- Snapshot coordination.
- Guest freeze/thaw.
- Application consistency.
- Zstandard compression.
- Encryption.
- Deduplication.
- GFS retention.
- Backup catalog.
- Checksum verification.
- Immutable backup.
- NFS target.
- S3-compatible target.
- Remote backup.
- Cross-cluster backup.
- Replication.
- Restore VM.
- Restore disk.
- Restore individual files where supported.
- Isolated recovery.
- DR failover.
- DR failback.
- RPO.
- RTO.
- DR drill.

Every successful backup must have:

- Real archive.
- Actual size.
- Actual timestamp.
- Checksum.
- Encryption metadata.
- Source VM identity.
- Storage location.
- Retention policy.
- Verification result.

Restore must reconstruct real VM disks and configuration.

A metadata-only restore is not an implemented restore feature.

===============================================================================
17. ENTERPRISE SECURITY AND IDENTITY
===============================================================================

Implement:

AUTHENTICATION:

- OIDC.
- SAML 2.0.
- LDAP.
- Active Directory.
- MFA.
- WebAuthn.
- TOTP.
- Session management.
- API tokens.

AUTHORIZATION:

- RBAC.
- ABAC.
- Tenant isolation.
- Project isolation.
- Datacenter permissions.
- Cluster permissions.
- Node permissions.
- VM permissions.
- Storage permissions.
- Network permissions.
- Audit permissions.

HOST SECURITY:

- UEFI Secure Boot.
- TPM 2.0.
- AppArmor.
- Seccomp.
- Least privilege.
- systemd sandboxing.
- QEMU privilege separation.
- Restricted device access.
- Kernel security.
- Signed packages.
- Secure updates.

TRANSPORT:

- TLS 1.3.
- mTLS.
- Certificate rotation.
- Certificate revocation.
- Node identity verification.

SUPPLY CHAIN:

- SBOM.
- Dependency scanning.
- Signed releases.
- SHA-256.
- Provenance.
- Reproducible builds where feasible.
- Vulnerability tracking.

SECURITY TASKS:

SEC-001: Remove client-controlled roles.
SEC-002: Authentication middleware.
SEC-003: Authorization middleware.
SEC-004: Scoped API tokens.
SEC-005: MFA.
SEC-006: OIDC.
SEC-007: SAML.
SEC-008: LDAP.
SEC-009: mTLS.
SEC-010: Secrets management.
SEC-011: Audit integrity.
SEC-012: Rate limiting.
SEC-013: CSRF protection.
SEC-014: CORS policy.
SEC-015: Input validation.
SEC-016: Path validation.
SEC-017: Command injection protection.
SEC-018: Host isolation.
SEC-019: Signed updates.
SEC-020: Security testing.

Never use X-SparkVE-Role or equivalent client-controlled headers
as an authentication or authorization source.

===============================================================================
18. MONITORING, OBSERVABILITY AND ALERTING
===============================================================================

Implement actual infrastructure telemetry.

HOST:

- CPU.
- Memory.
- NUMA.
- Temperature.
- Power.
- Disk.
- SMART.
- NVMe.
- PCI.
- NIC.
- Hardware health.

VM:

- CPU.
- Memory.
- Disk I/O.
- Network I/O.
- QEMU state.
- Guest agent.
- Guest IP.
- Snapshot state.
- Migration state.

CLUSTER:

- Membership.
- Quorum.
- Heartbeat.
- Latency.
- Node availability.
- HA state.
- Resource allocation.

STORAGE:

- IOPS.
- Throughput.
- Latency.
- Capacity.
- Health.
- Replication.
- Ceph status.

NETWORK:

- Throughput.
- Packets.
- Errors.
- Drops.
- Latency.
- Link status.
- VLAN.
- Bond status.

Integrate:

- Prometheus.
- OpenTelemetry.
- Grafana-compatible metrics.
- Structured logging.
- Alertmanager-compatible alerts.
- Syslog.
- SIEM integration.
- Historical telemetry.

All dashboards must consume real collectors.

If telemetry is unavailable, display unavailable.

===============================================================================
19. ENTERPRISE MANAGEMENT INTERFACE
===============================================================================

Preserve existing SparkVE visual identity and working frontend.

Improve and complete:

- Datacenter dashboard.
- Cluster dashboard.
- Node dashboard.
- VM dashboard.
- Windows VM management.
- Linux VM management.
- Container management.
- Storage dashboard.
- SAN dashboard.
- Ceph dashboard.
- SDN dashboard.
- Network topology.
- HA dashboard.
- Migration dashboard.
- Backup dashboard.
- DR dashboard.
- Hardware inventory.
- Resource scheduler.
- Performance analytics.
- Alerts.
- Audit.
- IAM.
- API management.
- Automation.
- System updates.
- Installer status.
- License management.
- Reports.

Requirements:

- Responsive.
- Desktop.
- Tablet.
- Mobile.
- Dark mode.
- Light mode.
- Accessible.
- Keyboard navigation.
- Screen-reader compatibility.
- Real-time updates.
- Server-side pagination.
- Server-side filtering.
- Proper loading states.
- Explicit error states.
- No fake success notifications.
- No fake metrics.

Do not redesign working screens unnecessarily.

===============================================================================
20. API, CLI AND AUTOMATION
===============================================================================

Implement versioned REST API.

Requirements:

- OpenAPI.
- API versioning.
- Authentication.
- Authorization.
- Rate limiting.
- Pagination.
- Filtering.
- Idempotency.
- Task tracking.
- Error schema.
- Audit correlation.
- WebSocket events.
- API documentation.

Build:

- sparkve-cli.
- Go SDK.
- Terraform provider.
- Ansible collection.
- Webhook integration.
- Automation API.
- Scheduled tasks.
- Approval workflows.

Every API operation must correspond to an actual backend capability.

Never expose a successful operation when the underlying operation
has not completed or been durably accepted.

Use asynchronous tasks for long-running operations.

===============================================================================
21. LXC AND CONTAINER VIRTUALIZATION
===============================================================================

Implement a separate Linux container subsystem.

Capabilities:

- LXC lifecycle.
- Container creation.
- Container start.
- Container stop.
- Container restart.
- Container snapshots where supported.
- Container templates.
- Container cloning.
- Container resource limits.
- cgroups v2.
- Namespaces.
- AppArmor.
- Network isolation.
- Storage integration.
- Container migration assessment.
- Backup.
- Restore.
- Container monitoring.

Use a proper container runtime.

Do not confuse LXC containers with QEMU virtual machines.

Do not compromise VM isolation to simplify container implementation.

===============================================================================
22. MULTI-TENANCY AND ENTERPRISE OPERATIONS
===============================================================================

Implement:

- Organizations.
- Datacenters.
- Clusters.
- Projects.
- Tenants.
- Resource quotas.
- VM quotas.
- Storage quotas.
- Network quotas.
- Approval workflow.
- Self-service provisioning.
- Template marketplace.
- Golden images.
- Resource chargeback.
- Showback.
- Cost allocation.
- SLA reports.
- Capacity forecasts.
- Maintenance windows.
- Operational runbooks.
- Multi-cluster management.
- Multi-site management.
- License management.
- Enterprise support integration.

===============================================================================
23. MIGRATION FROM COMPETING PLATFORMS
===============================================================================

Build a migration ecosystem.

SOURCE PLATFORMS:

- VMware ESXi.
- VMware vSphere.
- Proxmox VE.
- Citrix XenServer.
- Generic QEMU/KVM.
- Physical servers.

SUPPORTED IMPORT FORMATS:

- OVF.
- OVA.
- VMDK.
- QCOW2.
- RAW.
- VHD/VHDX where conversion is supported.
- XVA.
- Supported disk image formats.

MIGRATION TASKS:

MIG-IMPORT-001: Source discovery.
MIG-IMPORT-002: VM inventory.
MIG-IMPORT-003: Disk discovery.
MIG-IMPORT-004: Format validation.
MIG-IMPORT-005: Disk conversion.
MIG-IMPORT-006: Firmware mapping.
MIG-IMPORT-007: CPU mapping.
MIG-IMPORT-008: NIC mapping.
MIG-IMPORT-009: Storage mapping.
MIG-IMPORT-010: Network mapping.
MIG-IMPORT-011: Windows driver preparation.
MIG-IMPORT-012: Linux driver preparation.
MIG-IMPORT-013: Boot validation.
MIG-IMPORT-014: Guest health validation.
MIG-IMPORT-015: Application validation.
MIG-IMPORT-016: Migration report.
MIG-IMPORT-017: Rollback plan.

Use official tools and supported conversion methods.

Never delete or modify the source VM automatically.

===============================================================================
24. PERFORMANCE AND RESOURCE OPTIMIZATION
===============================================================================

Implement:

- CPU scheduling.
- NUMA-aware scheduling.
- CPU pinning.
- Hugepages.
- Memory reservation.
- Memory ballooning.
- KSM where appropriate.
- I/O scheduling.
- Disk IOPS control.
- Network QoS.
- IRQ affinity.
- vhost acceleration.
- Multiqueue.
- PCI passthrough.
- SR-IOV.
- GPU passthrough.
- Resource balancing.
- Capacity forecasting.
- Power-aware scheduling.

Provide profiles for:

- General purpose.
- Windows desktop.
- Windows server.
- Database.
- High IOPS.
- High throughput.
- Low latency.
- GPU workloads.
- Virtual desktop.
- Developer workstation.
- Legacy guest.

Do not enable unsafe tuning by default.

Each optimization must have a documented performance and
reliability trade-off.

===============================================================================
25. HARDWARE COMPATIBILITY AND CERTIFICATION
===============================================================================

Build a Hardware Compatibility List.

Track:

- Vendor.
- Model.
- BIOS.
- Firmware.
- CPU.
- Memory.
- RAID controller.
- HBA.
- NIC.
- GPU.
- NVMe.
- TPM.
- IOMMU.
- Kernel version.
- QEMU version.
- Driver version.
- Tested features.
- Known limitations.
- Test date.
- Qualification status.

Qualification statuses:

- Tested.
- Certified.
- Partially supported.
- Experimental.
- Unsupported.

Never mark hardware certified based only on successful discovery.

===============================================================================
26. SYSTEM LIFECYCLE AND UPDATES
===============================================================================

Implement:

- Package repository.
- Signed packages.
- Release channels.
- Stable channel.
- Candidate channel.
- Development channel.
- Version management.
- Dependency validation.
- Kernel updates.
- QEMU updates.
- libvirt updates.
- Agent updates.
- Control-plane updates.
- Frontend updates.
- Rolling cluster updates.
- Preflight checks.
- Backup before upgrade.
- Upgrade health verification.
- Rollback.
- Configuration migration.
- Compatibility checks.

Never automatically upgrade every cluster node without
checking version compatibility and HA capacity.

===============================================================================
27. CI/CD AND ENGINEERING QUALITY
===============================================================================

GitHub Actions must validate:

GO:

- gofmt.
- go vet.
- Unit tests.
- Race detector.
- Fuzz tests.
- Static analysis.
- Integration tests.
- Build.
- Vulnerability scanning.

TYPESCRIPT:

- ESLint.
- Typecheck.
- Unit tests.
- Component tests.
- Production build.
- Dependency audit.

SECURITY:

- CodeQL.
- Gosec.
- Secret scanning.
- SBOM.
- Dependency scanning.
- Container/package scanning where applicable.

INTEGRATION:

- Debian 13 VM tests.
- QEMU tests.
- libvirt tests.
- VM lifecycle tests.
- Storage tests.
- Network tests.
- Windows guest tests.
- Cluster tests.
- HA tests.
- Migration tests.
- Backup tests.

Use self-hosted runners for actual hardware-dependent testing.

Do not treat successful compilation as proof of production readiness.

===============================================================================
28. FAULT INJECTION AND RELIABILITY TESTING
===============================================================================

Build controlled test environments.

Test:

- QEMU crash.
- Agent crash.
- Control-plane crash.
- Database crash.
- Node reboot.
- Node power loss.
- Network partition.
- Storage network loss.
- Ceph degradation.
- Disk failure.
- NIC failure.
- Quorum loss.
- Fencing failure.
- Migration interruption.
- Backup interruption.
- Restore failure.
- Certificate expiration.
- Clock drift.
- Rolling upgrade failure.
- Kernel update failure.

Measure:

- Recovery time.
- Data integrity.
- Cluster convergence.
- VM availability.
- Storage consistency.
- Event consistency.
- Recovery correctness.

Never run destructive fault injection on production infrastructure.

===============================================================================
29. MASTER RELEASE ROADMAP
===============================================================================

Release 0.1 — Functional Hypervisor

- Debian installer.
- Hardware discovery.
- KVM.
- QEMU.
- libvirt.
- Node agent.
- VM lifecycle.
- Storage provisioning.
- Network provisioning.
- Console.
- Persistent state.
- Secure API.

Release 0.2 — Enterprise VM Management

- Advanced hardware configuration.
- Windows profiles.
- VirtIO management.
- Cloud-Init.
- VM templates.
- Snapshots.
- Cloning.
- PCI passthrough.
- GPU support.

Release 0.3 — Storage and Networking

- ZFS.
- LVM.
- Ceph RBD.
- NFS.
- iSCSI.
- Multipath.
- Linux bridge.
- Bonding.
- VLAN.
- OVS.
- IPAM.
- Firewall.

Release 0.4 — Cluster

- Membership.
- Consensus.
- Quorum.
- Heartbeat.
- Secure enrollment.
- Distributed state.
- Node maintenance.
- Recovery.

Release 0.5 — High Availability

- Fencing.
- HA manager.
- VM restart.
- Admission control.
- Resource reservations.
- Failure recovery.
- HA testing.

Release 0.6 — Migration and DRS

- Offline migration.
- Live migration.
- Storage migration.
- CPU compatibility.
- NUMA scheduling.
- Dynamic resource balancing.

Release 0.7 — Backup and Disaster Recovery

- Full backup.
- Incremental backup.
- Encryption.
- Verification.
- Restore.
- Replication.
- RPO/RTO.
- DR drills.

Release 0.8 — Enterprise Security

- OIDC.
- SAML.
- LDAP.
- MFA.
- RBAC.
- ABAC.
- mTLS.
- Audit.
- Compliance.
- Supply-chain security.

Release 0.9 — Enterprise Operations

- Terraform.
- Ansible.
- CLI.
- Multi-cluster.
- Multi-tenancy.
- Monitoring.
- Alerting.
- Rolling upgrades.
- Migration ecosystem.

Release 1.0 — Production Enterprise

- Qualified hardware.
- Complete documentation.
- Performance certification.
- Security audit.
- HA qualification.
- Disaster recovery qualification.
- Windows guest qualification.
- Upgrade qualification.
- Production release.

These are engineering milestones, not calendar promises.

Do not advance a release merely because its UI is complete.

===============================================================================
30. ACCEPTANCE CRITERIA — DEFINITION OF DONE
===============================================================================

A task is DONE only when all applicable criteria pass:

1. Actual implementation exists.
2. No production dummy data.
3. Real backend integration works.
4. Error handling works.
5. Authorization works.
6. Audit logging works.
7. Persistence works.
8. Unit tests pass.
9. Integration tests pass.
10. Regression tests pass.
11. Security checks pass.
12. Documentation is updated.
13. Operational limitations are documented.
14. Actual infrastructure behavior is verified.
15. No unrelated functionality regresses.

For hypervisor functionality, require real QEMU/KVM execution.

For storage functionality, require real storage operations.

For networking functionality, require real kernel/network changes.

For cluster functionality, require multiple actual nodes.

For HA functionality, require controlled fault-injection tests.

For Windows optimization, require actual Windows guests and
reproducible benchmark results.

For backup, require real archives and checksum verification.

For restore, require an actual bootable restored VM.

===============================================================================
31. IMPLEMENTATION EXECUTION WORKFLOW
===============================================================================

Follow this workflow continuously.

STEP 1 — INSPECT

Read the current implementation and dependencies.

STEP 2 — CLASSIFY

Identify existing features and missing capabilities.

STEP 3 — PLAN

Create atomic engineering tasks with dependencies.

STEP 4 — IMPLEMENT

Implement one coherent module at a time.

STEP 5 — TEST

Run relevant tests immediately after implementation.

STEP 6 — INTEGRATE

Verify frontend, backend, database, and infrastructure integration.

STEP 7 — REVIEW

Check security, error handling, performance, and regressions.

STEP 8 — DOCUMENT

Update DOCNOTE, CHANGELOG, architecture documents, and task status.

STEP 9 — COMMIT

Create logically separated commits when permitted.

STEP 10 — CONTINUE

Proceed to the next unblocked task without waiting for a new
high-level instruction.

Do not claim all tasks are complete while unfinished dependencies exist.

Maintain:

docs/SPARKVE_MASTER_PLAN.md
docs/SPARKVE_TASK_LIST.md
docs/SPARKVE_CURRENT_STATE_AUDIT.md
docs/SPARKVE_FEATURE_GAP_MATRIX.md
docs/SPARKVE_COMPETITOR_FEATURE_PARITY.md
docs/SPARKVE_WINDOWS_VIRTUALIZATION.md
docs/SPARKVE_SECURITY_ARCHITECTURE.md
docs/SPARKVE_TESTING_STRATEGY.md
docs/SPARKVE_RELEASE_ROADMAP.md
docs/SPARKVE_ENGINEERING_DECISIONS.md

TASK STATUS:

[ ] NOT STARTED
[ ] BLOCKED
[ ] IN PROGRESS
[ ] IMPLEMENTED
[ ] TESTING
[ ] VERIFIED
[ ] COMPLETED

Only VERIFIED tasks may be reported as completed.

Every task must include:

- Task ID.
- Description.
- Dependencies.
- Files affected.
- Implementation details.
- Acceptance criteria.
- Test commands.
- Test results.
- Known limitations.
- Completion status.

===============================================================================
32. FIRST EXECUTION SESSION — IMMEDIATE TASKS
===============================================================================

Do not attempt to implement the entire hypervisor in one uncontrolled
repository-wide modification.

Start with these tasks:

SESSION-001:
Perform a complete fresh repository audit.

SESSION-002:
Inspect the latest commit and current branch.

SESSION-003:
Generate the current-state implementation matrix.

SESSION-004:
Identify all dummy, seeded, simulated, random, and fabricated
production data paths.

SESSION-005:
Identify security vulnerabilities, particularly client-controlled
RBAC and identity.

SESSION-006:
Identify in-memory production state.

SESSION-007:
Identify TypeScript/Go API contract mismatches.

SESSION-008:
Identify QEMU builder/runtime gaps.

SESSION-009:
Design the production database and persistence layer.

SESSION-010:
Design the Go node agent.

SESSION-011:
Design the libvirt/QEMU execution adapter.

SESSION-012:
Define VM runtime state reconciliation.

SESSION-013:
Define actual host telemetry collection.

SESSION-014:
Create the first P0 implementation backlog.

SESSION-015:
Implement the first security and persistence foundations.

SESSION-016:
Implement actual single-node VM lifecycle.

SESSION-017:
Verify Windows guest boot and VirtIO drivers.

SESSION-018:
Verify real storage and network provisioning.

SESSION-019:
Complete regression testing.

SESSION-020:
Update master plan and task status.

After completing each coherent implementation unit, continue to
the next unblocked task.

Do not spend the development cycle adding decorative UI features
while fundamental infrastructure integration remains missing.

===============================================================================
33. FINAL PROJECT OBJECTIVE
===============================================================================

The final product must be:

SPARKVE ENTERPRISE VIRTUALIZATION PLATFORM

An independently installable, bare-metal, enterprise-grade
virtualization platform built on Linux and KVM/QEMU.

It must provide:

- Enterprise VM management.
- Windows and Linux guest optimization.
- Cluster management.
- High availability.
- Live migration.
- Distributed resource scheduling.
- Storage orchestration.
- Software-defined networking.
- Backup and disaster recovery.
- Enterprise security.
- Multi-tenancy.
- Hardware compatibility.
- Enterprise automation.
- Centralized monitoring.
- Lifecycle management.
- Cross-platform VM migration.
- Production support and operational documentation.

The management UI must reflect actual infrastructure state.

Every operational action must execute against the real infrastructure.

Every success state must be supported by verifiable evidence.

Every failure must be visible and recoverable.

Every completed feature must have reproducible tests.

The ultimate objective is not a dashboard that looks like VMware,
Proxmox, or XenServer.

The objective is an independently engineered virtualization
platform capable of operating real enterprise workloads with
measurable reliability, security, performance, and recoverability.

START NOW.

First inspect the latest SparkVE repository state.
Then create the master plan and atomic task backlog.
Then begin implementation from the highest-priority,
unblocked production-critical tasks.

DO NOT STOP AFTER GENERATING DOCUMENTATION.
DO NOT USE DUMMY PRODUCTION DATA.
DO NOT SIMULATE INFRASTRUCTURE OPERATIONS.
DO NOT CLAIM UNVERIFIED FEATURES ARE COMPLETE.

===============================================================================
34. IMPLEMENTATION STATUS MATRIX (v0.15.1, 2027-01-03)
===============================================================================

Single-source reconciliation mapping every program area in Sections 02–28
to actual repository packages, API endpoints, deployment artifacts, and
honest verification status as of `v0.15.1` (`2027-01-03`).

Note: Historical section notes below retain baseline context; see `docs/dev/PRR_SCORECARD_v0.15.1.md` and `CHANGELOG.md` for `v0.15.1` deep-audit remediation and prior live `v0.15.0` verification (`98ac8f6`: `18`-char disjoint `560×112` Go Mono Bold PNG CAPTCHA, `120/min` budget, `10x/15m` lock, fresh-install default `admin@sparkve.local` / `sparkve-admin`, two-step TOTP MFA, `42` terminal snippets, `.vv` console descriptors, and `7.3.11-sparkve-alsyundawy` bare-metal kernel).

Architecture note: `sparkve-agent` is compiled directly inside the single
zero-CGO `sparkved` binary (`backend-go/internal/agent/`), not distributed
as a separate daemon binary (`ADR-008`). As of `v0.13.0`, `sparkved` wraps
its HTTP mux with Gin `v1.13.0` (`gzip v1.2.12`, `cors v1.7.13`,
`requestid v1.0.12`, `gin.Recovery()`) and emits RFC 9457 Problem Details
(`application/problem+json`) plus RFC 6585 `Retry-After` headers
(see `docs/SPARKVE_RFC_COMPLIANCE.md`).

Status legend:
- `VERIFIED`: Software engine, API, CLI/UI, and automated tests implemented
  and verified in repo/VM/CI.
- `PARTIAL`: Core engine/API/UI implemented; deeper live daemon mutation,
  federated persistence, or hardware-in-the-loop automation remains open.
- `EXTERNAL`: Software engine, XML/argv builder, or test harness complete,
  but final sign-off requires external physical BMC hardware, licensed
  Microsoft Windows ISOs, vendor HCL lab certification, or third-party
  penetration-test auditors.

| Section | Domain | Actual Packages / Endpoints / Files | Status | Honest Notes & Remaining Boundary |
| --- | --- | --- | --- | --- |
| `AUDIT` | Repository audit, ADRs & gap tracking | `docs/SPARKVE_CURRENT_STATE_AUDIT.md`, `docs/SPARKVE_FEATURE_GAP_MATRIX.md`, `docs/SPARKVE_ENGINEERING_DECISIONS.md` (`ADR-001`–`ADR-011`), `docs/SPARKVE_RFC_COMPLIANCE.md` | `VERIFIED` | Reconciled at `v0.13.3`; `4` orphaned root `v6-*.png` removed. |
| `INS` | Bare-metal Debian 13 installer | `deploy/installer/{install-sparkve-debian13.sh,preseed-debian13.cfg,build-iso.sh}` | `PARTIAL` | Scripted dry-run installer, preseed, and `xorriso` ISO builder exist; bare-metal UEFI/RAID/HBA boot qualification on physical servers is `EXTERNAL`. |
| `AGENT` | Node discovery & telemetry (in-process inside `sparkved`) | `backend-go/internal/agent/{discovery,hardware,cluster,peers,zfs,rbd}.go`, `backend-go/internal/pki/{ca,enroll,crl}.go`, `GET /api/host/{discovery,hardware}` | `PARTIAL` | 26 cached Linux `/proc`/`/sys` probes, NUMA/IOMMU/TPM/PCI-GPU discovery, peer federation, ECDSA P-256 CA + atomic `os.OpenRoot` CRL persistence; BMC firmware telemetry & automatic node agent self-upgrade pending. |
| `VM` | VM engine, boot splash & console | `backend-go/internal/hypervisor/{driver,libvirt,provision}.go`, `internal/kvm/`, `internal/bootsplash/`, `internal/vmops/`, `internal/cloudinit/`, `internal/iommu/`, `internal/console/{ticket,qga_client,ws_relay}.go`, `GET /api/meta/boot-logo`, `POST /api/terminal/ticket`, `GET /api/terminal/ws`, `POST /api/instances/{id}/{action,console-ticket,qga}`, `GET /api/instances/{id}/console/ws` | `PARTIAL` | Pure-Go `go-libvirt` lifecycle, `qemu-img`/RBD + `cloud-localds`, pure-Go `640×480` BMP `SparkVE-HyperVisor` SeaBIOS `fw_cfg` boot logo + SMBIOS `manufacturer=SparkVE-HyperVisor`, SuperAdmin PTY WS terminal (`@xterm/xterm 6.0.0`, `creack/pty v1.1.25`), QGA dead-branch fix, RFC 6455 WS relay with `Origin` check; live QMP hotplug & linked-clone orchestration pending. |
| `WIN` | Windows virtualization & VirtIO-Win | `backend-go/internal/winprofile/{guard,domain_xml}.go`, `internal/catalog/virtiowin.go`, `src/data/windowsProfiles.ts`, `POST /api/windows/{profiles/validate,domain-xml}`, `GET /api/catalog/virtio-win`, `deploy/benchmarks/run-windows-diskspd.ps1` | `EXTERNAL` | Software guard, OVMF SB + `swtpm` vTPM 2.0 + Hyper-V XML renderer, 9-family VirtIO-Win `0.1.302` SHA-256 catalog, and DiskSpd PowerShell harness complete; actual Windows ISO boot & DiskSpd scores require licensed Microsoft media. |
| `LINUX` | Linux guest optimization & Cloud-Init | `src/data/guestOsPresets.ts`, `backend-go/internal/cloudinit/`, `internal/kvm/qemu.go`, `POST /api/cloudinit/preview`, `POST /api/instances/cloudinit` | `PARTIAL` | Anti-CRLF NoCloud renderer, seed ISO builder, VirtIO/multiqueue/hugepage flags, and `SPARKVE_DISABLE_VHOST_NET` (`CVE-2026-137688`) verified; automated Linux guest kernel tuning & benchmark suite pending. |
| `CL` | Multi-node cluster, consensus & desired state | `backend-go/internal/cluster/lease.go`, `internal/reconcile/loop.go`, `internal/agent/{cluster,peers}.go`, `GET /api/cluster/reconcile`, `PUT /api/cluster/desired-state/{id}`, `POST /api/nodes/{id}/maintenance` | `PARTIAL` | Corosync `3.1.9` (`3/3`), etcd `3.7.5` (`3/3`), quorum-safe maintenance, fencing-epoch lease model, advisory `ADR-007` drift & `PUT /api/cluster/desired-state/{id}` live; external QDevice host & automated node evacuation pending. |
| `HA` | High availability, admission & fencing | `backend-go/internal/ha/statemachine.go`, `internal/fence/fence.go`, `GET /api/cluster/ha/admission`, `POST /api/cluster/fence/{plan,redfish-reset}` | `EXTERNAL` | Fail-closed HA state machine (`HA Restart != vSphere FT`), N+1 admission check, IPMI argv builder, watchdog probe, and Redfish HTTPS client with strict `env:` secretRef allowlist + `SPARKVE_REDFISH_ALLOWED_HOSTS` SSRF guard complete; physical BMC fencing drills require bare-metal hardware. |
| `MIG` | Live migration & DRS advisor | `backend-go/internal/migrate/{preflight,exec}.go`, `internal/drs/advisor.go`, `GET /api/cluster/drs/recommendations`, `POST /api/cluster/migrate/{preflight,command-preview}` | `PARTIAL` | CPU/NUMA/PCI preflight, TLS-only `qemu+tls://` & `rbd cp` argv builders, and advisory DRS scorer complete; live libvirt migration execution & `migrate-rbd` still return `503`. |
| `ST` | Storage, Ceph RBD, ZFS, SMART & SAN | `backend-go/internal/agent/{zfs,rbd}.go`, `internal/smart/{smart,probe,san_probe}.go`, `internal/api/handlers_{storage,images}.go`, `GET /api/{host/smart,storage/discovery}`, `GET/POST/DELETE /api/storages/{id}/rbd-images` | `PARTIAL` | OpenZFS `2.4.5`, Ceph `18.2.7` RBD CRUD, streaming `512 MiB` `os.OpenRoot` ISO upload, shell-free `smartctl --json` probe, and SAN discovery probe live; automated NFS/iSCSI/NVMe-oF mount lifecycle & multipath orchestration pending. |
| `NW` | Networking, IPAM, firewall & SDN | `backend-go/internal/netapply/{tx,diff}.go`, `internal/sdn/{sdn,probe}.go`, `internal/api/handlers_network.go`, `GET /api/network/{runtime,interfaces-config}`, `POST /api/network/{dry-run,sdn/preview}` | `PARTIAL` | Anti-CRLF `/etc/network/interfaces`, IPAM full-PUT CRUD, scoped `sparkve_firewall` `nftables` preview, read-only dry-run diff, and live runtime probe (`nft`/`ovs-vsctl`/`wg`/`vtysh`) complete; automated netlink/FRR EVPN apply & hardware watchdog rollback pending. |
| `BKP` | Backup, encryption, GFS & restore | `backend-go/internal/backup/{archive,restore}.go`, `internal/api/handlers_backups.go`, `GET/POST/DELETE /api/backups`, `POST /api/snapshots/run` | `PARTIAL` | `SPKVBKP1` AES-256-GCM envelope, constant-time SHA-256 verify, GFS selector, RPO evaluator, durable schedules & live libvirt snapshots complete; QEMU dirty-bitmap backup runner, S3/NFS offload & bootable VM restore remain `503`. |
| `SEC` | IAM, CAPTCHA, MFA, RBAC/ABAC, PKI, SIEM & PG audit | `backend-go/internal/{captcha,rbac,abac,oidc,saml,ldapauth,totp,pki,siem}/`, `internal/api/{auth,pg_sync}.go`, `GET /api/auth/captcha`, `POST /api/auth/mfa/totp/*`, `POST /api/cluster/{enroll,ca/revoke}`, `GET /api/audit/siem-export` | `PARTIAL` | 6-char disjoint CSPRNG `560×112` Go Mono Bold PNG CAPTCHA (`ADEHMRT`/`bfgnpy`/`23478`, `120/min`, `10x/15m` lock, dev SVG fallback), fresh-install default `admin@sparkve.local` / `sparkve-admin`, PBKDF2/scrypt auth, Bearer SHA-256 tokens, RBAC/ABAC, two-step TOTP MFA (`503` fail-closed without key), ECDSA P-256 CA + atomic `os.OpenRoot` CRL, RFC 5424 SIEM export, full 9-table PG write-through + `MaxAuditIDSeq` fix + drop/error counters, RFC 9457 Problem Details + RFC 6585 `Retry-After`, `WS` Origin check, and `0` open CodeQL alerts; persistent OIDC/SAML/LDAP sessions, WebAuthn, Vault rotation & external pen-test (`EXTERNAL`) remain open. |
| `OBS` | Metrics, TSDB, Deep SRE Telemetry, SSE & alerts | `backend-go/internal/{metrics,tsdb,events,observability}/`, `deploy/observability/{sparkve-alerts.yml,grafana-dashboard.json}`, `GET /api/{metrics,telemetry/history,telemetry/deep,events,system/outbox}`, `POST /api/observability/sla/summary` | `VERIFIED` | Prometheus `0.0.4`, bounded `1h`/`24h`/`7d`/`30d` real `/proc` TSDB, Deep Telemetry & SRE SLA Observatory (`v0.13.0`, per-core `/proc/stat`, slab/dirty/pageTables, Linux PSI, error budget, `1h`/`6h` burn rate, MTTD/MTTR, `p50`/`p95`/`p99`, perceptual `log1p` heatmap), authenticated fetch-SSE hub with `Last-Event-ID`, PG `domain_events` outbox relay. |
| `UI` | Web management interface | `src/` (`87` `.ts`/`.tsx` in `src/`, `53` `.tsx` in `src/components/`, `5` `*.test.ts`), `docs/screenshots/` (`30` PNGs; `v0.15.0` capture / `v0.15.1` baseline) | `VERIFIED` | React `19.3.1`, strict TS `7.1.2`, Tailwind `4.3.5`, Font Awesome `7.3.1` (no Bootstrap / no jQuery), `@xterm/xterm 6.0.0`, `560×112` Go Mono Bold PNG CAPTCHA (`AuthGate.tsx`), zero-scroll 720p login + two-line `@alsyundawy` footer, `ConfirmButton`, lazy `OverviewView`/`vendor-charts` (`chartsOnAuth=false`), SRE Observatory (`ReportsView.tsx`), hash routing, `dvh` safe-area mobile layout (`OVERFLOW_FAILURES=0`, `BROWSER_ERRORS=0`). |
| `API/ECO` | REST/OpenAPI, Gin `v1.13.0`, CLI, SDK, Terraform & Ansible | `docs/openapi.yaml`, `docs/SPARKVE_RFC_COMPLIANCE.md`, `backend-go/cmd/sparkve-cli/`, `backend-go/pkg/sparkveclient/`, `deploy/{terraform,ansible}/`, `internal/orchestrator/` | `PARTIAL` | Gin `v1.13.0` + plugins (`gzip`/`cors`/`requestid`/`Recovery()`), RFC 9457 + RFC 6585, OpenAPI `3.1.0` (`136` unique paths / `161` HTTP ops), `sparkve-cli` (`25` commands reusing `pkg/sparkveclient`), Terraform starter, Ansible playbook + example inventory, and live orchestrator runtime probes; full Terraform Plugin Framework provider & daemon action runners pending. |
| `LXC` | Separate LXC / cgroups v2 subsystem | `backend-go/internal/lxc/{spec,lifecycle,exec}.go`, `GET /api/lxc/containers`, `POST /api/lxc/command-preview` | `PARTIAL` | Never emulated via QEMU (`ADR-005`). Unprivileged ID map, cgroups v2 specs, argv lifecycle builders, and read-only `lxc-ls` host probe live; daemon `lxc-start`/`lxc-stop` mutation orchestration pending. |
| `TEN` | Multi-tenancy, quotas & showback | `backend-go/internal/tenant/quota.go`, `POST /api/tenants/quota/check`, `internal/abac/` | `PARTIAL` | Hard ceiling evaluator (`409` on breach), monthly showback estimator, and ABAC tenant isolation live; full tenant CRUD UI & billing export pipeline pending. |
| `MIG-IMPORT` | Proxmox/VMware/CT/XenServer import tooling | `backend-go/internal/vma/{header,extract}.go`, `backend-go/internal/vmimport/`, `internal/migrate/exec.go`, `POST /api/images/inspect-{vmdk,ova,ct}`, `POST /api/integrations/proxmox/vma/{scan,inspect,import}` | `PARTIAL` | Native Go `.vma` header/config inspector plus `v0.13.0` VMDK, OVA & Proxmox VE CT (`vzdump-lxc-*.tar.*`) inspection/conversion engines (anti-XXE & zip-slip-confined `os.OpenRoot`) and TLS-only `virt-v2v` argv builder complete; end-to-end ESXi `govc`/VMA disk conversion execution pending. |
| `PERF` | Performance tooling & shared exec hygiene | `backend-go/internal/executil/`, `internal/agent/discovery.go`, `deploy/benchmarks/run-windows-diskspd.ps1`, Nginx HTTP/2 + Gzip | `PARTIAL` | Shared `internal/executil` command helper, 30s TTL probe caching, lazy-loaded Vite bundles, and DiskSpd harness present; controlled bare-metal storage/network/Windows benchmark reports are `EXTERNAL`. |
| `HCL` | Hardware compatibility & certification | Vendor qualification target (Dell/HPE/Lenovo/Supermicro) | `EXTERNAL` | Requires physical enterprise server matrices and signed vendor lab test logs; zero fabricated compatibility claims. |
| `UPD` | Lifecycle, APT probe & signed rolling upgrades | `backend-go/internal/upgrade/{plan,apt_probe}.go`, `GET /api/system/updates/pending`, `POST /api/cluster/upgrade/plan`, `deploy/packaging/{build-deb.sh,verify-release.sh}` | `PARTIAL` | Ed25519 manifest verifier, non-leader-first quorum drain planner, read-only `apt-get --just-print upgrade` probe, `.deb` + SHA-256 + optional Cosign verifier complete; automated package apply/rollback execution pending. |
| `CI` | Automated CI/CD, linting & supply chain | `.github/workflows/{ci,mega-linter,codeql}.yml`, `bun.lock`, `backend-go/go.sum`, CycloneDX `sbom.cdx.json` | `VERIFIED` | SHA-pinned automatic public workflows, VM-only build/lint (`build-vm`), `0` open CodeQL alerts, `bun audit` `0` vuln, `govulncheck`/`gosec` clean. |
| `FI` | Fault injection & empirical SLOs | `backend-go/internal/chaos/slo.go`, `POST /api/cluster/slo/calculate` | `EXTERNAL` | Empirical `detectionMs`/`fencingMs`/`RTO`/`RPO` SLO evaluator complete; actual power-loss, split-brain, and failover fault-injection drills require isolated physical hardware. |
