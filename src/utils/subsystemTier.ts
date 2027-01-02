import type { SubsystemStatus, SubsystemTier } from '../types/sparkve';

export interface SubsystemTierMeta {
  label: string;
  pillCls: string;
}

export interface SubsystemBadge {
  tier: SubsystemTier;
  tierLabel: string;
  tierPillCls: string;
  label: string;
  shortLabel: string;
  pillCls: string;
  tone: 'ok' | 'error' | 'warn' | 'neutral' | 'info';
}

const HARDWARE_IDS = new Set(['ipmi', 'tpm', 'uefi', 'iommu']);
const CLUSTER_IDS = new Set(['corosync', 'etcd', 'ceph', 'ceph_cli']);
const OPTIONAL_IDS = new Set(['docker', 'podman', 'vagrant', 'kubernetes', 'swtpm']);
const INTEGRATION_IDS = new Set(['vma', 'govc', 'virt_v2v']);

export const TIER_META: Record<SubsystemTier, SubsystemTierMeta> = {
  core: {
    label: 'Core',
    pillCls: 'border-indigo-200 bg-indigo-50 text-indigo-700 dark:border-indigo-500/35 dark:bg-indigo-950/50 dark:text-indigo-200',
  },
  hardware: {
    label: 'Hardware',
    pillCls: 'border-slate-200 bg-slate-100 text-slate-700 dark:border-slate-700 dark:bg-slate-800/80 dark:text-slate-300',
  },
  cluster: {
    label: 'Cluster',
    pillCls: 'border-amber-200 bg-amber-50 text-amber-800 dark:border-amber-500/35 dark:bg-amber-950/50 dark:text-amber-200',
  },
  optional: {
    label: 'Optional',
    pillCls: 'border-slate-200 bg-slate-100 text-slate-700 dark:border-slate-700 dark:bg-slate-800/80 dark:text-slate-300',
  },
  integration: {
    label: 'Integration',
    pillCls: 'border-cyan-200 bg-cyan-50 text-cyan-800 dark:border-cyan-500/35 dark:bg-cyan-950/50 dark:text-cyan-200',
  },
};

export function resolveSubsystemTier(sub: SubsystemStatus): SubsystemTier {
  if (sub.tier) return sub.tier;
  if (HARDWARE_IDS.has(sub.id)) return 'hardware';
  if (CLUSTER_IDS.has(sub.id)) return 'cluster';
  if (OPTIONAL_IDS.has(sub.id)) return 'optional';
  if (INTEGRATION_IDS.has(sub.id)) return 'integration';
  if (sub.category === 'integration') return 'integration';
  if (sub.category === 'cluster') return 'cluster';
  if (sub.category === 'orchestrator') return 'optional';
  return 'core';
}

const BADGE_CLS: Record<SubsystemBadge['tone'], string> = {
  ok: 'border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-500/35 dark:bg-emerald-950/50 dark:text-emerald-300',
  error: 'border-rose-200 bg-rose-50 text-rose-700 dark:border-rose-500/40 dark:bg-rose-950/50 dark:text-rose-200',
  warn: 'border-amber-200 bg-amber-50 text-amber-800 dark:border-amber-500/35 dark:bg-amber-950/50 dark:text-amber-200',
  neutral: 'border-slate-200 bg-slate-100 text-slate-700 dark:border-slate-700 dark:bg-slate-800/80 dark:text-slate-300',
  info: 'border-sky-200 bg-sky-50 text-sky-700 dark:border-sky-500/35 dark:bg-sky-950/50 dark:text-sky-200',
};

export function getSubsystemBadge(sub: SubsystemStatus): SubsystemBadge {
  const tier = resolveSubsystemTier(sub);
  const meta = TIER_META[tier];

  if (sub.available) {
    const isBuiltin = Boolean(sub.path?.startsWith('builtin:'));
    return {
      tier,
      tierLabel: meta.label,
      tierPillCls: meta.pillCls,
      label: isBuiltin ? 'Built-in' : 'Available',
      shortLabel: isBuiltin ? 'BUILT-IN' : 'OK',
      pillCls: BADGE_CLS.ok,
      tone: 'ok',
    };
  }

  if (sub.id === 'postgresql') {
    return {
      tier,
      tierLabel: meta.label,
      tierPillCls: meta.pillCls,
      label: 'JSON Fallback',
      shortLabel: 'FALLBACK',
      pillCls: BADGE_CLS.info,
      tone: 'info',
    };
  }

  switch (tier) {
    case 'hardware':
      return {
        tier,
        tierLabel: meta.label,
        tierPillCls: meta.pillCls,
        label: 'Hardware N/A',
        shortLabel: 'HW N/A',
        pillCls: BADGE_CLS.neutral,
        tone: 'neutral',
      };
    case 'cluster':
      return {
        tier,
        tierLabel: meta.label,
        tierPillCls: meta.pillCls,
        label: 'Standalone / Offline',
        shortLabel: 'OFFLINE',
        pillCls: BADGE_CLS.warn,
        tone: 'warn',
      };
    case 'optional':
      return {
        tier,
        tierLabel: meta.label,
        tierPillCls: meta.pillCls,
        label: 'Optional · Not Installed',
        shortLabel: 'NOT INSTALLED',
        pillCls: BADGE_CLS.neutral,
        tone: 'neutral',
      };
    case 'integration': {
      const notInstalled = sub.reason.toLowerCase().includes('not installed');
      return {
        tier,
        tierLabel: meta.label,
        tierPillCls: meta.pillCls,
        label: notInstalled ? 'Not Installed' : 'Not Connected',
        shortLabel: notInstalled ? 'NOT INSTALLED' : 'OFFLINE',
        pillCls: notInstalled ? BADGE_CLS.neutral : BADGE_CLS.warn,
        tone: notInstalled ? 'neutral' : 'warn',
      };
    }
    case 'core':
    default:
      return {
        tier,
        tierLabel: meta.label,
        tierPillCls: meta.pillCls,
        label: 'Unavailable',
        shortLabel: 'UNAVAILABLE',
        pillCls: BADGE_CLS.error,
        tone: 'error',
      };
  }
}
