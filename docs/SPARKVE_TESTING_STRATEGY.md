# SparkVE — Testing Strategy

**Reference Date:** `2027-01-03` · **Version:** `0.15.1`

## 1. Test Pyramid & Environment Reality

| Layer | Tooling | Executable on VM / CI? | Scope |
| --- | --- | --- | --- |
| Pure Logic & Security Unit Tests | `tsx --test` (`src/utils/sparkve.test.ts`, `src/server/core.test.ts`) | **YES** (VM & GitHub Actions) | Auth (`scrypt`, tokens, rate limiter bounds), audit SHA-256 + anchor, `/proc` parsers, RBAC fail-closed, anti-CRLF, SSRF, Windows/guest OS presets |
| Express HTTP Integration Tests | `tsx --test` (`src/server/server.test.ts`) | **YES** (VM & GitHub Actions) | `401` unauth, spoofed `X-SparkVE-Role` ignored, setup lock `409`, corrupt `state.json` `503` lock, JSON error handler |
| Go Unit, Race & CLI Tests | `go test -race -count=1 ./...` (`backend-go/`) | **YES** (VM & GitHub Actions) | `298` `.go` (`123` `*_test.go`, `71` pkg dirs): `sparkved-helper` (`SO_PEERCRED`, `sdnotify`, pure-Go `vma.extract`, `SPARKVE_HELPER_ENABLE_APPLY=1` executors), `9/9` `opsanalytics/*`, Dual-Plane SLA v2, `SPKVBKP2` + `POST /api/backups/swtpm/package`, `POST /api/cluster/locks/force-unlock`, `PriorityLimiter`, `x86-64-v2-AES` cluster CPU tests, `VerifySchemaVersion`, `sparkve-cli` (`29` cmds / `28` excl. `version`) |
| Static Type, Lint & Security | `tsc --noEmit`, `golangci-lint`, `govulncheck`, `gosec`, Trivy, `bun audit`, `MegaLinter v10.2.0`, `CodeQL v4`, keyless Cosign, `build-{iso,kernel}.yml`, `publish-iso-release.yml` | **YES** (VM & automatic GitHub Actions) | Zero local builds on macOS; `6` SHA-pinned workflows + `.github/dependabot.yml` (`bun`); `ci.yml` signs `SHA256SUMS.txt.bundle` (`v3.1.5`); `publish-iso-release.yml` stages draft releases (`v0.14.3-iso`, `22` assets; `0` open CodeQL alerts) |
| Browser E2E & Responsive UI | Playwright headless Chromium (VM-only) | **YES** (VM only) | `v0.15.1` (`30` PNGs, `ROTATE_45_COUNT_OVERVIEW=0`, `SNIPPETS_DRAWER_OPEN=true`, `AUTH_LCP_MS=512`, `OVERFLOW_FAILURES=0` across `18` viewports + horizontal Terminal `852×393`, `LOGIN_DESKTOP_Y_OVERFLOW=0` across `7` desktop heights, `BROWSER_ERRORS=0`) |
| Nested 3-Node Lab | `node1`–`node3.example.com` | `PARTIAL` | Live `libvirt 12.9.0`, `QEMU 11.1.4`, `qemu-img`/RBD, `cloud-localds`, OpenZFS `2.4.5`, Ceph `18.2.7`, Corosync `3/3`, etcd `3/3`, PG `17.12` |
| Fault Injection / BMC Fencing | Physical 3-node bare-metal lab | `EXTERNAL` | Requires physical IPMI/Redfish BMC hardware |
| Windows Guest Benchmarks | `deploy/benchmarks/run-windows-diskspd.ps1` | `EXTERNAL` | Requires licensed Microsoft Windows ISOs + bare-metal KVM |

## 2. Release Gates

A task may only be marked **`VERIFIED`** when its applicable verification commands exit `0` after the final code edit on the VM/CI runner. Compile-only passes are never treated as bare-metal hypervisor qualification.
