# SparkVE-HyperVisor — Canonical Engineering Workground

**Purpose:** Operational execution framework, Skill Operational Stack, 30 Engineering Review Pillars (7 Tiers / 38 Dimensions), VM-only verification rules, and backup/rollback protocol for `SparkVE-HyperVisor`.  
**Missing Note:** `AGENTS.md` is not yet committed in this repository; this workground reflects the active global rules plus `SPARKVE_ENTERPRISE_HYPERVISOR.md` and `production-code-review`.

---

## 1. Execution Lifecycle (Mandatory Traceability)

`Requirement → Architecture → Skill Operational Stack → 30 Pillars (38 Dimensions) → Atomic Plan → Implementation → VM Empirical Verification → Documentation Sync → Task Closure`

- Never claim a task `VERIFIED` or `COMPLETED` without fresh exit-code-`0` output from the target Linux VM / bare-metal lab.
- Never silently skip any pillar; mark non-applicable items `N/A` with technical justification.
- Never ship dummy telemetry, fake guest console output, fake progress bars, spoofable role headers (`X-SparkVE-Role`), or unverified parity claims (`HA Restart != vSphere FT`).

---

## 2. Skill Operational Stack (15 Active Domain Skills, 5 Phases)

| Phase | Domain Skills | Focus |
| --- | --- | --- |
| **1. Scoping & Architecture** | `architecture-patterns`, `api-design-principles`, `planning-and-task-breakdown` | Clean boundaries, OpenAPI 3.1 contracts, vertical task slices |
| **2. Domain Implementation** | `typescript-pro`, `postgresql`, `wcag-audit-patterns` | Strict TS/React 19, PG19 DDL/indexes/triggers, WCAG 2.2 AA |
| **3. Quality & 30-Pillar Review** | `production-code-review`, `comprehensive-review-full-review`, `code-review-ai-ai-review`, `codebase-cleanup-tech-debt` | 7-tier review, monolith debt, static hotspot & duplication control |
| **4. Security & Threat Model** | `backend-security-coder`, `frontend-security-coder`, `stride-analysis-patterns` | STRIDE boundaries, OWASP Top 25 (2024–2026), MITRE CWE Top 50, SSRF/CSRF/XSS/Injection |
| **5. Empirical Verification** | `verification-before-completion`, `token-efficiency-zero-hallucination` | 3-point empirical triangulation, zero hallucination, fresh exit-code proofs |

---

## 3. The 30 Engineering Review Pillars — 7 Tiers (38 Dimensions)

| Tier | Pillars |
| --- | --- |
| **TIER 1 — Correctness** | 1. Bug Review · 2. Syntax Review · 3. Runtime Review · 4. Logic Review |
| **TIER 2 — Resource & Concurrency** | 5. Memory Review · 6. Resource Leak Review · 7. Concurrency Review · 8. Thread Safety Review |
| **TIER 3 — Code Hygiene** | 9. Dead Code Review · 10. Duplicate Code Review · 11. Circular Dependency Review |
| **TIER 4 — Security & Trust** | 12. Security CVE/CWE/CVSS Review (OWASP Top 25 2024–2026, MITRE CWE Top 50, Open CRE) · 13. Input Validation Review · 14. Error & Exception Handling Review · 15. Performance Bottleneck Review |
| **TIER 5 — Architecture & Structure** | 16. Architecture Review · 17. Module Review · 18. Interface Review · 19. Integration Review (incl. Cross-Module) · 20. Dependency Review |
| **TIER 6 — Compatibility** | 21. API Compatibility Review · 22. Backward Compatibility Review · 23. Scalability Review |
| **TIER 7 — Quality & Assurance** | 24. Linter Review · 25. Coding Standard Review · 26. Maintainability Review (CISQ/ISO 5055) · 27. Readability Review (Google Eng. Practices) · 28. Unit Test Review · 29. Integration & Regression Test Review · 30. Test Coverage Review |

*Use **Read-Only Mode** during discovery/audits (no file writes, no state-changing commands). Only modify project files after explicit operator approval.*

---

## 4. Host Safety & VM-Only Verification Mandate (`100% Zero-Local-Build`)

- **macOS Host Shell:** Always invoke `/usr/local/bin/bash -l` (GNU Bash 5.3+). Never spawn `/bin/zsh`, `/bin/sh`, or Apple `/bin/bash` (v3.2).
- **Strictly Prohibited on macOS:** `tsc`, `vite build`, `esbuild`, `eslint`, `oxlint`, `stylelint`, `npm run build/test/lint`, `bun install/audit`, `cargo`, `go build/test/vet`, `cmake`, `ninja`, `clang`/`gcc`, `trunk`, `sonar-scanner`, `gradle`, `playwright`/`puppeteer`, background linter daemons.
- **Permitted Locally on macOS:** `read_file`, `edit_file`, `write_file`, `rg`, `git`, `rsync`, `ssh`, `shasum`, and `vm-exec.sh` delegation.
- **Canonical VM Commands** *(requires untracked `.env.vm` provisioned by operator)*:

```bash
/usr/local/bin/bash ~/.gemini/config/scripts/vm-exec.sh doctor
/usr/local/bin/bash ~/.gemini/config/scripts/vm-exec.sh lint --all
/usr/local/bin/bash ~/.gemini/config/scripts/vm-exec.sh run -- \
  'bun install --frozen-lockfile && bun audit && npm run lint && npm test && npm run build'
/usr/local/bin/bash ~/.gemini/config/scripts/vm-exec.sh run -- \
  'cd backend-go && test -z "$(gofmt -l .)" && go vet ./... && go test -race -v ./... && go build -trimpath -ldflags="-s -w" -o sparkved ./cmd/sparkved'
```

- **Bounded Concurrency on VM:** `nice -n 10`, `trunk check --ci -j 1`, `CARGO_BUILD_JOBS=2`, `CMAKE_BUILD_PARALLEL_LEVEL=2`, `MAKEFLAGS="-j2"`, `RAYON_NUM_THREADS=2`, `NODE_OPTIONS=--max-old-space-size=1024`, `PWTEST_WORKERS=1`.

---

## 5. Backup, Rollback & Security Handling Rules

- Never commit `.env.vm`, `.sparkve-data/`, `.sparkve-vma-backups/`, SSH keys, API tokens, or raw Ceph/VMware/Proxmox secrets (`secretRef` `env:`/`vault:` only).
- Tag a rollback commit before starting each track (`pre-trackN-backup`), snapshot `state.json` (`0o600` + SHA-256), and pair every SQL migration with an idempotent `*.down.sql`.
- Network/firewall apply operations on bare-metal hosts must snapshot config and auto-revert via watchdog timer if connectivity fails.
- After patching QEMU for **`CVE-2026-137688`** (`vhost-net` UAF), schedule rolling **cold VM power-cycles** (not guest reboots) so processes load the patched binary.
- Never alter `package.json` dependency ranges without regenerating `bun.lock` on the VM in the same change set so `bun install --frozen-lockfile` CI stays intact.

## 6. Document Index

| File | Role |
| --- | --- |
| [`ROADMAP.md`](./ROADMAP.md) & [`docs/SPARKVE_RELEASE_ROADMAP.md`](./docs/SPARKVE_RELEASE_ROADMAP.md) | Evidence-gated release milestones (`0.0` → `1.0`) |
| [`SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md`](./SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md) | Authoritative full audit, findings (`F-01`–`F-10` + CodeQL `#1`–`#12`), and task backlog |
| [`TODO.md`](./TODO.md) | Concise P0–P3 operational checklist |
| [`PROMPT.md`](./PROMPT.md) | Repeatable, sanitized master engineering prompt |
| [`SPARKVE_ENTERPRISE_HYPERVISOR.md`](./SPARKVE_ENTERPRISE_HYPERVISOR.md) | 34-section enterprise virtualization directive |
