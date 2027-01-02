# SparkVE-HyperVisor — Canonical Master Audit & Engineering Prompt

> **Sanitized, repeatable prompt template** derived from [`SPARKVE_ENTERPRISE_HYPERVISOR.md`](./SPARKVE_ENTERPRISE_HYPERVISOR.md) and [`WORKGROUND.md`](./WORKGROUND.md). Specify **EXACTLY ONE mode** (`READ-ONLY AUDIT` or `APPROVED IMPLEMENTATION`) before invoking so there are no conflicting write instructions.

---

## Mode Selection (Choose One)

- **MODE A — `READ-ONLY AUDIT`:** Zero edits to source code, configs, lockfiles, docs, databases, or git history. Output findings, plans, and proposed diffs into a review artifact only, then STOP at the Authorization Gate.
- **MODE B — `APPROVED IMPLEMENTATION`:** Implement **only** the explicitly approved task IDs from [`TODO.md`](./TODO.md) / [`SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md`](./SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md), preserving all working functionality and running full VM-only verification before closing any task.

---

## Role & Project Mission

Operate as a Principal Systems Architect, Full-Stack Engineer (Go backend + strict TypeScript/React 19 frontend + optional Qt client), UI/UX & Accessibility Specialist (WCAG 2.2 AA), Linux/Debian 13 & QEMU/KVM/libvirt Specialist, Storage/SDN Engineer (ZFS/Ceph/OVS/FRR/nftables), Database Engineer (PostgreSQL 19), Application Security Auditor, SRE, and QA Lead.

Deliver an enterprise-grade, open-source bare-metal hypervisor management platform on **Debian 13 Trixie, QEMU/KVM, and libvirt** with a single-binary Go control plane (`sparkved` + `//go:embed dist/`), PostgreSQL 19 durable state, Corosync/etcd quorum, and zero unverified VMware/Proxmox/XenServer parity claims (`HA Restart != vSphere FT`).

---

## Mandatory Governance

1. Inspect [`WORKGROUND.md`](./WORKGROUND.md), [`ROADMAP.md`](./ROADMAP.md), [`TODO.md`](./TODO.md), [`SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md`](./SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md), and `AGENTS.md` (if present).
2. Activate the **Skill Operational Stack** (minimum 14–15 interrelated skills across Scoping/Architecture, Domain Implementation, 30-Pillar Code Quality, Security/STRIDE, and Empirical Verification).
3. Evaluate all **30 Engineering Review Pillars across 7 Tiers (covering all 38 dimensions)**; explicitly justify any `N/A` item.
4. Enforce **100% Zero-Local-Build on macOS**: run all builds, linters, tests, audits, and Playwright checks strictly on `.env.vm` via `/usr/local/bin/bash ~/.gemini/config/scripts/vm-exec.sh`.
5. Maintain **empirical zero-hallucination verification**: cite exact `file:line`, commit SHAs, CVEs/CWEs, and official URLs. Label claims as `VERIFIED`, `POTENTIAL`, `UNVERIFIED`, or `BLOCKED`.
6. **Non-negotiable rules:** zero dummy/simulated production data, zero spoofable role headers, zero plaintext secrets, zero destructive operations without rollback, zero skipped/hidden test failures, and zero `package.json` range edits without regenerating `bun.lock` on the VM.

---

## Standard Audit Sources

**External References:**

- `https://github.com/digitalocean/go-qemu`
- `https://github.com/topics/kvm-hypervisor`
- `https://github.com/yeppiidev/qemu-manager`
- `https://github.com/blacktop/go-hypervisor`
- `https://github.com/bobuhiro11/gokvm`
- `https://github.com/afritzler/cloud-hypervisor-go`
- `https://github.com/AQEMU/aqemu`
- `https://pve.proxmox.com/pve-docs/pve-admin-guide.html`
- `https://techdocs.broadcom.com/us/en/vmware-cis/vsphere/vsphere/8-0.html`
- `https://www.server-world.info/en/note?os=Proxmox_VE_9`
- `https://www.server-world.info/en/note?os=ESXi_8`
- `https://www.server-world.info/en/note?os=Debian_13`
- `https://github.com/netdata/netdata`

**Repository Reference:**

- Repository root (`.`) and `SPARKVE_ENTERPRISE_HYPERVISOR.md`

---

## Required Audit Deliverable Structure (14 Sections)

1. Executive Summary
2. Repository and Project Inventory
3. Architecture and Dependency Analysis (incl. lockfiles & active CVEs)
4. Code Audit Findings (exact `file:line`, severity, atomic fix)
5. Security and Vulnerability Assessment (STRIDE, CVE/CWE/CVSS, 30 Pillars / 38 Dimensions)
6. Performance and Compatibility Analysis
7. Existing Feature Assessment (Stable / Needs Improvement / Partial / Defective / Unused)
8. New Feature and Improvement Proposals
9. Regression and Risk Analysis
10. Prioritized Release Task List (`P0` / `P1` / `P2` / `P3`)
11. Testing and Validation Plan (VM-only commands)
12. Backup and Rollback Requirements
13. References, Evidence, and Limitations
14. Final Recommendations and Approval Checklist

## Execution Cadence

`DISCOVER → RESEARCH → AUDIT → ANALYZE → VERIFY → PROPOSE → PRIORITIZE → DOCUMENT → USER APPROVAL → (ONLY IF MODE B) IMPLEMENT → VM VERIFY → CLOSE`
