import { z } from 'zod';

export const SNIPPET_STORAGE_KEY = 'sparkve.terminal.snippets.v1';
export const MAX_CUSTOM_SNIPPETS = 200;
export const MAX_TITLE_LENGTH = 80;
export const MAX_COMMAND_LENGTH = 1024;
export const MAX_DESCRIPTION_LENGTH = 240;
export const MAX_IMPORT_BYTES = 256 * 1024;

export const SNIPPET_CATEGORIES = [
  'System & Kernel',
  'KVM / libvirt',
  'OpenZFS & Ceph',
  'Corosync & etcd',
  'Networking & Firewall',
  'Containers & K8s',
  'PostgreSQL & Logs',
] as const;

export type TerminalSnippetCategory = (typeof SNIPPET_CATEGORIES)[number];
export type TerminalSnippetRisk = 'read-only' | 'mutating';

export interface TerminalSnippet {
  id: string;
  title: string;
  command: string;
  category: TerminalSnippetCategory;
  description?: string;
  risk: TerminalSnippetRisk;
  builtIn?: boolean;
}

export interface SnippetDraft {
  title: string;
  command: string;
  category: TerminalSnippetCategory;
  description?: string;
  risk: TerminalSnippetRisk;
}

/**
 * Strips C0/C1 control bytes (0x00-0x08, 0x0b, 0x0c, 0x0e-0x1f, 0x7f-0x9f),
 * Unicode line/paragraph separators (U+2028..U+2029), bidi controls
 * (U+202A..U+202E, U+2066..U+2069), and collapses CR/LF so pasted snippets
 * cannot inject unintended newlines or spoof visual command order.
 */
export function sanitizeSnippetText(input: string, maxLen: number): string {
  let out = '';
  for (let i = 0; i < input.length; i++) {
    const code = input.charCodeAt(i);
    if (code === 0x0a || code === 0x0d) {
      out += ' ';
      continue;
    }
    if (
      code <= 0x08 ||
      code === 0x0b ||
      code === 0x0c ||
      (code >= 0x0e && code <= 0x1f) ||
      (code >= 0x7f && code <= 0x9f) ||
      code === 0x2028 ||
      code === 0x2029 ||
      (code >= 0x202a && code <= 0x202e) ||
      (code >= 0x2066 && code <= 0x2069)
    ) {
      continue;
    }
    out += input[i];
  }
  return out.trim().slice(0, maxLen);
}

const snippetCategorySchema = z.enum(SNIPPET_CATEGORIES);
const snippetRiskSchema = z.enum(['read-only', 'mutating']);

const storedSnippetSchema = z.object({
  id: z.string().trim().min(1).max(80),
  title: z.string().min(1).max(MAX_TITLE_LENGTH * 2),
  command: z.string().min(1).max(MAX_COMMAND_LENGTH * 2),
  category: snippetCategorySchema,
  description: z.string().max(MAX_DESCRIPTION_LENGTH * 2).optional(),
  risk: snippetRiskSchema,
});

const storedSnippetListSchema = z.array(storedSnippetSchema).max(MAX_CUSTOM_SNIPPETS);

// Curated built-in Linux & hypervisor snippets adapted from SparkleSFTP style conventions.
// All targets use generic placeholders or loopback; zero real hostnames, CIDRs, or secrets.
export const BUILT_IN_SNIPPETS: readonly TerminalSnippet[] = [
  // System & Kernel (6)
  {
    id: 'builtin-sys-disk',
    title: 'Disk Space & Filesystem Types',
    command: 'df -hT',
    category: 'System & Kernel',
    description: 'Human-readable capacity and filesystem type per mount.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-sys-memory',
    title: 'Memory, Swap & VMStat Sample',
    command: 'free -h && vmstat 1 3',
    category: 'System & Kernel',
    description: 'RAM/swap utilization plus 3-second kernel scheduler sample.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-sys-cpu-top',
    title: 'Load & Top CPU Consumers',
    command: 'uptime && ps aux --sort=-%cpu | head -n 11',
    category: 'System & Kernel',
    description: 'Load average and top 10 processes ranked by CPU share.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-sys-mem-top',
    title: 'Top Memory Consumers',
    command: 'ps aux --sort=-%mem | head -n 11',
    category: 'System & Kernel',
    description: 'Top 10 processes ranked by resident memory consumption.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-sys-os-kernel',
    title: 'OS, Kernel & CPU Virtualization',
    command: "cat /etc/os-release && uname -r && lscpu | grep -E 'Model name|CPU\\(s\\)|Virtualization'",
    category: 'System & Kernel',
    description: 'Verify Debian release, running kernel, and VT-x/AMD-V flags.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-sys-hugepages',
    title: 'HugePages & Open File Limits',
    command: "grep -E 'HugePages_|AnonHugePages' /proc/meminfo && cat /proc/sys/fs/file-nr",
    category: 'System & Kernel',
    description: 'Check kernel hugepage allocation and system file descriptors.',
    risk: 'read-only',
    builtIn: true,
  },

  // KVM / libvirt (6)
  {
    id: 'builtin-kvm-check',
    title: 'KVM Hardware Acceleration Check',
    command: "ls -la /dev/kvm && grep -cE '(vmx|svm)' /proc/cpuinfo",
    category: 'KVM / libvirt',
    description: 'Confirm /dev/kvm device access and hardware virt extensions.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-kvm-list',
    title: 'List All Libvirt Domains',
    command: 'virsh list --all',
    category: 'KVM / libvirt',
    description: 'Show running, paused, and shut-off guest domains.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-kvm-dominfo',
    title: 'Domain Info & vCPU Pinning',
    command: 'virsh dominfo <vm-name> && virsh vcpuinfo <vm-name>',
    category: 'KVM / libvirt',
    description: 'Inspect guest state, memory, autostart, and vCPU affinity.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-kvm-pools',
    title: 'Libvirt Storage Pools & Networks',
    command: 'virsh pool-list --all && virsh net-list --all',
    category: 'KVM / libvirt',
    description: 'List defined libvirt storage pools and virtual networks.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-kvm-qcow2',
    title: 'Inspect QCOW2 Backing Chain',
    command: 'qemu-img info --backing-chain /var/lib/sparkve/images/<disk>.qcow2',
    category: 'KVM / libvirt',
    description: 'Show virtual size, allocation, format, and backing chain.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-kvm-shutdown',
    title: 'Graceful Domain ACPI Shutdown',
    command: 'virsh shutdown <vm-name>',
    category: 'KVM / libvirt',
    description: 'Sends an ACPI shutdown signal to the specified guest domain.',
    risk: 'mutating',
    builtIn: true,
  },

  // OpenZFS & Ceph (6)
  {
    id: 'builtin-zfs-status',
    title: 'ZFS Pool Status & Capacity',
    command: 'zpool status -x && zpool list',
    category: 'OpenZFS & Ceph',
    description: 'Quick pool health summary and raw capacity metrics.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-zfs-datasets',
    title: 'ZFS Datasets & Recent Snapshots',
    command: 'zfs list -o name,used,avail,refer,compressratio && zfs list -t snapshot | tail -n 20',
    category: 'OpenZFS & Ceph',
    description: 'List dataset compression ratios and latest 20 snapshots.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-ceph-health',
    title: 'Ceph Cluster Health Detail',
    command: 'ceph -s && ceph health detail',
    category: 'OpenZFS & Ceph',
    description: 'Show monitor quorum, PG states, and active health warnings.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-ceph-osd',
    title: 'Ceph OSD Tree & Pool Usage',
    command: 'ceph osd tree && ceph df',
    category: 'OpenZFS & Ceph',
    description: 'Display CRUSH OSD hierarchy and per-pool utilization.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-ceph-rbd',
    title: 'List Ceph RBD Images in Pool',
    command: 'rbd ls -l <pool>',
    category: 'OpenZFS & Ceph',
    description: 'List block device images, sizes, and lock states.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-zfs-scrub',
    title: 'Start ZFS Pool Scrub',
    command: 'zpool scrub <pool>',
    category: 'OpenZFS & Ceph',
    description: 'Triggers an online checksum verification scrub on the pool.',
    risk: 'mutating',
    builtIn: true,
  },

  // Corosync & etcd (6)
  {
    id: 'builtin-coro-quorum',
    title: 'Corosync Quorum Status',
    command: 'corosync-quorumtool -s',
    category: 'Corosync & etcd',
    description: 'Show cluster quorum votes, membership, and ring ID.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-coro-cfg',
    title: 'Corosync Ring & Link Health',
    command: 'corosync-cfgtool -s',
    category: 'Corosync & etcd',
    description: 'Verify knet transport links between cluster peers.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-etcd-health',
    title: 'etcd Endpoint Health Check',
    command: 'etcdctl endpoint health --cluster',
    category: 'Corosync & etcd',
    description: 'Verify liveness and latency of every etcd cluster member.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-etcd-members',
    title: 'etcd Member List & Status Table',
    command: 'etcdctl member list -w table && etcdctl endpoint status --cluster -w table',
    category: 'Corosync & etcd',
    description: 'Inspect leader election, DB size, and Raft revisions.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-etcd-defrag',
    title: 'Defragment Local etcd Backend',
    command: 'etcdctl defrag',
    category: 'Corosync & etcd',
    description: 'Reclaims free bbolt database pages (causes brief pause).',
    risk: 'mutating',
    builtIn: true,
  },
  {
    id: 'builtin-coro-reload',
    title: 'Reload Corosync Configuration',
    command: 'corosync-cfgtool -R',
    category: 'Corosync & etcd',
    description: 'Reloads corosync.conf across active cluster members.',
    risk: 'mutating',
    builtIn: true,
  },

  // Networking & Firewall (6)
  {
    id: 'builtin-net-ifaces',
    title: 'Interfaces & Bridge Links',
    command: 'ip -br a && bridge link show',
    category: 'Networking & Firewall',
    description: 'Brief interface addressing and bridge port attachments.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-net-routes',
    title: 'Routing Table & Socket Summary',
    command: 'ip r && ss -s',
    category: 'Networking & Firewall',
    description: 'Kernel routing table plus TCP/UDP socket counts.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-net-ports',
    title: 'Listening TCP/UDP Ports',
    command: 'ss -tulpn',
    category: 'Networking & Firewall',
    description: 'List all listening sockets with owning process info.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-fw-list',
    title: 'Inspect nftables Ruleset',
    command: 'nft list ruleset',
    category: 'Networking & Firewall',
    description: 'Display active kernel nftables tables, chains, and rules.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-fw-check',
    title: 'Validate nftables Config Syntax',
    command: 'nft -c -f /etc/nftables.conf',
    category: 'Networking & Firewall',
    description: 'Dry-run syntax check without modifying live firewall state.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-fw-reload',
    title: 'Reload nftables Service',
    command: 'systemctl reload nftables',
    category: 'Networking & Firewall',
    description: 'Applies updated /etc/nftables.conf rules to the host.',
    risk: 'mutating',
    builtIn: true,
  },

  // Containers & K8s (6)
  {
    id: 'builtin-docker-ps',
    title: 'Docker Containers Overview',
    command: "docker ps -a --format 'table {{.Names}}\\t{{.Image}}\\t{{.Status}}\\t{{.Ports}}'",
    category: 'Containers & K8s',
    description: 'Tabular view of running and stopped Docker containers.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-docker-stats',
    title: 'Docker Live Resource Snapshot',
    command: "docker stats --no-stream --format 'table {{.Name}}\\t{{.CPUPerc}}\\t{{.MemUsage}}'",
    category: 'Containers & K8s',
    description: 'One-shot CPU and memory usage per running container.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-podman-ps',
    title: 'Podman Containers List',
    command: "podman ps -a --format 'table {{.Names}}\\t{{.Status}}\\t{{.Ports}}'",
    category: 'Containers & K8s',
    description: 'List rootless and system Podman containers.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-k8s-bad-pods',
    title: 'K8s Non-Running Pods',
    command: 'kubectl get pods -A --field-selector status.phase!=Running,status.phase!=Succeeded',
    category: 'Containers & K8s',
    description: 'Find Pending, Failed, or Unknown pods across namespaces.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-k8s-nodes',
    title: 'K8s Nodes & Recent Events',
    command: "kubectl get nodes -o wide && kubectl get events -A --sort-by='.metadata.creationTimestamp' | tail -n 15",
    category: 'Containers & K8s',
    description: 'Inspect cluster node readiness and latest 15 events.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-docker-prune',
    title: 'Prune Dangling Docker Images',
    command: 'docker image prune -f',
    category: 'Containers & K8s',
    description: 'Deletes untagged dangling image layers from local storage.',
    risk: 'mutating',
    builtIn: true,
  },

  // PostgreSQL & Logs (6)
  {
    id: 'builtin-pg-conns',
    title: 'Postgres Active Connections',
    command: 'psql -c "SELECT state, count(*) FROM pg_stat_activity GROUP BY state;"',
    category: 'PostgreSQL & Logs',
    description: 'Group active PostgreSQL backend sessions by state.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-pg-sizes',
    title: 'Postgres Database Sizes',
    command: 'psql -c "SELECT datname, pg_size_pretty(pg_database_size(datname)) FROM pg_database ORDER BY 2 DESC;"',
    category: 'PostgreSQL & Logs',
    description: 'Display disk footprint of each PostgreSQL database.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-log-sparkved',
    title: 'SparkVE Daemon Status & Journal',
    command: 'systemctl status sparkved --no-pager && journalctl -u sparkved -n 40 --no-pager',
    category: 'PostgreSQL & Logs',
    description: 'Service health and last 40 journal entries for sparkved.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-log-dmesg',
    title: 'Recent Kernel Errors (dmesg)',
    command: 'dmesg -T --level=err,warn | tail -n 30',
    category: 'PostgreSQL & Logs',
    description: 'Last 30 timestamped kernel warning and error lines.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-log-failed',
    title: 'Failed Systemd Units',
    command: 'systemctl --failed --no-pager',
    category: 'PostgreSQL & Logs',
    description: 'List systemd services currently in a failed state.',
    risk: 'read-only',
    builtIn: true,
  },
  {
    id: 'builtin-svc-restart-sparkved',
    title: 'Restart sparkved Service',
    command: 'systemctl restart sparkved',
    category: 'PostgreSQL & Logs',
    description: 'Restarts the control-plane daemon (interrupts active PTY/WS sessions).',
    risk: 'mutating',
    builtIn: true,
  },
];

function makeCustomId(): string {
  const rand =
    typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
      ? crypto.randomUUID().slice(0, 8)
      : Math.random().toString(36).slice(2, 10);
  return `custom-${Date.now().toString(36)}-${rand}`;
}

function normalizeDraft(draft: SnippetDraft): { ok: true; value: SnippetDraft } | { ok: false; error: string } {
  const title = sanitizeSnippetText(draft.title, MAX_TITLE_LENGTH);
  const command = sanitizeSnippetText(draft.command, MAX_COMMAND_LENGTH);
  const descriptionRaw = draft.description ? sanitizeSnippetText(draft.description, MAX_DESCRIPTION_LENGTH) : '';
  if (title.length < 2) {
    return { ok: false, error: 'Title must be at least 2 characters.' };
  }
  if (command.length < 1) {
    return { ok: false, error: 'Command cannot be empty.' };
  }
  if (!SNIPPET_CATEGORIES.includes(draft.category)) {
    return { ok: false, error: 'Select a valid snippet category.' };
  }
  if (draft.risk !== 'read-only' && draft.risk !== 'mutating') {
    return { ok: false, error: 'Risk must be read-only or mutating.' };
  }
  return {
    ok: true,
    value: {
      title,
      command,
      category: draft.category,
      risk: draft.risk,
      ...(descriptionRaw ? { description: descriptionRaw } : {}),
    },
  };
}

export function loadCustomSnippets(): TerminalSnippet[] {
  if (typeof window === 'undefined' || !window.localStorage) return [];
  try {
    const raw = window.localStorage.getItem(SNIPPET_STORAGE_KEY);
    if (!raw || raw.length > MAX_IMPORT_BYTES) return [];
    const parsedJson: unknown = JSON.parse(raw);
    const result = storedSnippetListSchema.safeParse(parsedJson);
    if (!result.success) return [];
    const seen = new Set<string>();
    const out: TerminalSnippet[] = [];
    for (const item of result.data) {
      const normalized = normalizeDraft(item);
      if (!normalized.ok) continue;
      const safeId = sanitizeSnippetText(item.id, 80);
      if (!safeId || safeId.startsWith('builtin-') || seen.has(safeId)) continue;
      seen.add(safeId);
      out.push({ id: safeId, ...normalized.value, builtIn: false });
    }
    return out;
  } catch {
    return [];
  }
}

export function saveCustomSnippets(snippets: TerminalSnippet[]): void {
  if (typeof window === 'undefined' || !window.localStorage) return;
  try {
    const serialized = JSON.stringify(
      snippets.slice(0, MAX_CUSTOM_SNIPPETS).map(({ id, title, command, category, description, risk }) => ({
        id,
        title,
        command,
        category,
        ...(description ? { description } : {}),
        risk,
      })),
    );
    window.localStorage.setItem(SNIPPET_STORAGE_KEY, serialized);
  } catch {
    // Ignore storage quota errors in restricted browser contexts.
  }
}

export function getAllSnippets(custom: TerminalSnippet[]): TerminalSnippet[] {
  return [...BUILT_IN_SNIPPETS, ...custom];
}

export function addCustomSnippet(
  current: TerminalSnippet[],
  draft: SnippetDraft,
): { ok: true; snippets: TerminalSnippet[]; created: TerminalSnippet } | { ok: false; error: string } {
  if (current.length >= MAX_CUSTOM_SNIPPETS) {
    return { ok: false, error: `Maximum of ${MAX_CUSTOM_SNIPPETS} custom snippets reached.` };
  }
  const normalized = normalizeDraft(draft);
  if (!normalized.ok) return normalized;
  const created: TerminalSnippet = { id: makeCustomId(), ...normalized.value, builtIn: false };
  const next = [created, ...current];
  saveCustomSnippets(next);
  return { ok: true, snippets: next, created };
}

export function updateCustomSnippet(
  current: TerminalSnippet[],
  id: string,
  draft: SnippetDraft,
): { ok: true; snippets: TerminalSnippet[]; updated: TerminalSnippet } | { ok: false; error: string } {
  const idx = current.findIndex((item) => item.id === id && !item.builtIn);
  if (idx === -1) {
    return { ok: false, error: 'Custom snippet not found.' };
  }
  const normalized = normalizeDraft(draft);
  if (!normalized.ok) return normalized;
  const updated: TerminalSnippet = { id, ...normalized.value, builtIn: false };
  const next = current.map((item, i) => (i === idx ? updated : item));
  saveCustomSnippets(next);
  return { ok: true, snippets: next, updated };
}

export function deleteCustomSnippet(current: TerminalSnippet[], id: string): TerminalSnippet[] {
  const next = current.filter((item) => item.id !== id);
  saveCustomSnippets(next);
  return next;
}

export function resetCustomSnippets(): TerminalSnippet[] {
  if (typeof window !== 'undefined' && window.localStorage) {
    try {
      window.localStorage.removeItem(SNIPPET_STORAGE_KEY);
    } catch {
      // Ignore storage access errors.
    }
  }
  return [];
}

export function exportSnippetsJson(custom: TerminalSnippet[], includeBuiltIn = false): string {
  const payload = includeBuiltIn ? getAllSnippets(custom) : custom;
  return JSON.stringify(
    {
      schema: 'sparkve.terminal.snippets.v1',
      exportedAt: new Date().toISOString(),
      snippets: payload.map(({ title, command, category, description, risk }) => ({
        title,
        command,
        category,
        ...(description ? { description } : {}),
        risk,
      })),
    },
    null,
    2,
  );
}

const importItemSchema = z.object({
  title: z.string().min(1).max(MAX_TITLE_LENGTH * 2),
  command: z.string().min(1).max(MAX_COMMAND_LENGTH * 2),
  category: snippetCategorySchema,
  description: z.string().max(MAX_DESCRIPTION_LENGTH * 2).optional(),
  risk: snippetRiskSchema.default('mutating'),
});

const importEnvelopeSchema = z.union([
  z.array(importItemSchema).max(MAX_CUSTOM_SNIPPETS),
  z.object({
    schema: z.string().optional(),
    snippets: z.array(importItemSchema).max(MAX_CUSTOM_SNIPPETS),
  }),
]);

export function importSnippetsJson(
  current: TerminalSnippet[],
  rawJson: string,
): { ok: true; snippets: TerminalSnippet[]; addedCount: number; skippedCount: number } | { ok: false; error: string } {
  if (rawJson.length === 0) {
    return { ok: false, error: 'Import file is empty.' };
  }
  if (rawJson.length > MAX_IMPORT_BYTES) {
    return { ok: false, error: 'Import file exceeds 256 KB limit.' };
  }
  let parsedJson: unknown;
  try {
    parsedJson = JSON.parse(rawJson);
  } catch {
    return { ok: false, error: 'Invalid JSON format.' };
  }
  const validated = importEnvelopeSchema.safeParse(parsedJson);
  if (!validated.success) {
    return { ok: false, error: 'JSON does not match SparkVE snippet schema.' };
  }
  const incoming = Array.isArray(validated.data) ? validated.data : validated.data.snippets;
  const existingKeys = new Set(
    getAllSnippets(current).map((s) => `${s.category}::${s.title.toLowerCase()}::${s.command}`),
  );
  const next = [...current];
  let addedCount = 0;
  let skippedCount = 0;

  for (const rawItem of incoming) {
    if (next.length >= MAX_CUSTOM_SNIPPETS) {
      skippedCount += 1;
      continue;
    }
    const normalized = normalizeDraft(rawItem);
    if (!normalized.ok) {
      skippedCount += 1;
      continue;
    }
    const dedupeKey = `${normalized.value.category}::${normalized.value.title.toLowerCase()}::${normalized.value.command}`;
    if (existingKeys.has(dedupeKey)) {
      skippedCount += 1;
      continue;
    }
    existingKeys.add(dedupeKey);
    next.unshift({ id: makeCustomId(), ...normalized.value, builtIn: false });
    addedCount += 1;
  }

  saveCustomSnippets(next);
  return { ok: true, snippets: next, addedCount, skippedCount };
}
