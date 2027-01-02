import { useCallback, useState, useEffect, useRef, type FormEvent } from 'react';
import {
  Play,
  Square,
  RotateCw,
  ArrowRightLeft,
  Terminal,
  Camera,
  Search,
  X,
  Info,
  History,
  Save,
  FileDown,
  Server,
  PlayCircle,
  StopCircle,
  PauseCircle,
  Copy,
  Trash2,
  Plug,
  PowerOff,
  Download,
} from 'lucide-react';
import { Terminal as XTerm, type IDisposable } from '@xterm/xterm';
import '@xterm/xterm/css/xterm.css';
import { FitAddon } from '@xterm/addon-fit';
import { WebLinksAddon } from '@xterm/addon-web-links';
import type { ClusterNode, NetworkBridge, Role, VMInstance } from '../types/sparkve';
import { filterInstances, formatUptime, hasPermission } from '../utils/sparkve';
import { exportTableToPdf } from '../utils/pdfExport';
import { RibbonKpiCard } from './RibbonKpiCard';
import { StatusText } from './StatusText';
import { ConfirmButton } from './ConfirmButton';
import { handleTabListKeyDown } from '../utils/tabKeyboard';

type ConsoleProtocol = 'serial' | 'vnc' | 'spice';
type SerialWsState = 'DISCONNECTED' | 'CONNECTING' | 'CONNECTED' | 'UNAVAILABLE';
const CONSOLE_TABS: readonly ConsoleProtocol[] = ['serial', 'vnc', 'spice'];

const SERIAL_STATE_CLASSES: Record<SerialWsState, string> = {
  CONNECTED: 'bg-emerald-500/15 text-emerald-300 border-emerald-500/40',
  CONNECTING: 'bg-amber-500/15 text-amber-300 border-amber-500/40',
  DISCONNECTED: 'bg-slate-500/15 text-slate-300 border-slate-600/40',
  UNAVAILABLE: 'bg-rose-500/15 text-rose-300 border-rose-500/40',
};

function stripConsoleControl(input: string): string {
  let out = '';
  for (let i = 0; i < input.length; i++) {
    const code = input.charCodeAt(i);
    if (code >= 0x20 && code !== 0x7f && (code < 0x80 || code > 0x9f)) {
      out += input[i];
    }
  }
  return out;
}

interface InstancesViewProps {
  instances: VMInstance[];
  nodes: ClusterNode[];
  networks: NetworkBridge[];
  role: Role;
  authToken?: string;
  apiFetch?: <T,>(url: string, options?: RequestInit) => Promise<T>;
  onUnauthorized?: () => void;
  onAction: (vmId: string, action: 'start' | 'stop' | 'reboot' | 'pause' | 'snapshot') => Promise<void>;
  onUpdateVM: (vmId: string, payload: Partial<Pick<VMInstance, 'name' | 'vcpus' | 'memoryGb' | 'diskGb' | 'networkBridge' | 'vlan' | 'haEnabled' | 'tpm2Enabled' | 'description'>>) => Promise<void>;
  onRollbackSnapshot: (vmId: string, snapId: string) => Promise<void>;
  onOpenMigrate: (vm: VMInstance) => void;
  onDelete: (vmId: string) => Promise<void>;
}

export function InstancesView({
  instances,
  nodes,
  networks,
  role,
  authToken,
  apiFetch,
  onUnauthorized,
  onAction,
  onUpdateVM,
  onRollbackSnapshot,
  onOpenMigrate,
  onDelete,
}: InstancesViewProps) {
  const [query, setQuery] = useState('');
  const [statusFilter, setStatusFilter] = useState('all');
  const [nodeFilter, setNodeFilter] = useState('all');
  const [consoleVmId, setConsoleVmId] = useState<string | null>(null);
  const [consoleTab, setConsoleTab] = useState<ConsoleProtocol>('serial');
  const [detailVmId, setDetailVmId] = useState<string | null>(null);
  const consoleVm = instances.find((v) => v.id === consoleVmId) ?? null;
  const consoleVmRef = useRef<VMInstance | null>(null);
  consoleVmRef.current = consoleVm;
  const activeConsoleVmId = consoleVm?.id ?? null;
  const [detailTab, setDetailTab] = useState<'edit' | 'snapshots' | 'json'>('edit');

  const [editName, setEditName] = useState('');
  const [editVcpus, setEditVcpus] = useState(2);
  const [editMemory, setEditMemory] = useState(4);
  const [editDisk, setEditDisk] = useState(40);
  const [editBridge, setEditBridge] = useState('vmbr0');
  const [editVlan, setEditVlan] = useState(0);
  const [editHa, setEditHa] = useState(false);
  const [editTpm, setEditTpm] = useState(false);
  const [editDesc, setEditDesc] = useState('');
  const [editErr, setEditErr] = useState('');
  const [hotplugStatus, setHotplugStatus] = useState<{ ok: boolean; message: string } | null>(null);
  const [hotplugLoading, setHotplugLoading] = useState(false);
  const [chainStatus, setChainStatus] = useState<{ ok: boolean; message: string } | null>(null);
  const [chainLoading, setChainLoading] = useState(false);
  const [wsRelayStatus, setWsRelayStatus] = useState<{ ok: boolean; message: string } | null>(null);
  const [wsChecking, setWsChecking] = useState(false);
  const [vvLoading, setVvLoading] = useState(false);
  const [vvStatus, setVvStatus] = useState<{ ok: boolean; message: string } | null>(null);
  const [serialState, setSerialState] = useState<SerialWsState>('DISCONNECTED');
  const [serialNotice, setSerialNotice] = useState('');
  const [serialDims, setSerialDims] = useState<{ cols: number; rows: number } | null>(null);

  const serialContainerRef = useRef<HTMLDivElement | null>(null);
  const serialTermRef = useRef<XTerm | null>(null);
  const serialFitRef = useRef<FitAddon | null>(null);
  const serialWsRef = useRef<WebSocket | null>(null);
  const serialConnectSeqRef = useRef(0);
  const mountedRef = useRef(true);

  const dirtyRef = useRef(false);
  const initializedVmIdRef = useRef<string | null>(null);

  const detailVm = instances.find((v) => v.id === detailVmId) ?? null;

  useEffect(() => {
    if (!detailVmId) {
      initializedVmIdRef.current = null;
      dirtyRef.current = false;
      return;
    }
    if (initializedVmIdRef.current === detailVmId) return;
    if (!detailVm) return;
    initializedVmIdRef.current = detailVmId;
    dirtyRef.current = false;
    setEditName(detailVm.name);
    setEditVcpus(detailVm.vcpus);
    setEditMemory(detailVm.memoryGb);
    setEditDisk(detailVm.diskGb);
    setEditBridge(detailVm.networkBridge);
    setEditVlan(detailVm.vlan);
    setEditHa(detailVm.haEnabled);
    setEditTpm(detailVm.tpm2Enabled);
    setEditDesc(detailVm.description);
    setEditErr('');
    setHotplugStatus(null);
    setChainStatus(null);
  }, [detailVmId, detailVm]);

  const handleValidateHotplug = async () => {
    if (!apiFetch || !detailVm) return;
    setHotplugLoading(true);
    setHotplugStatus(null);
    try {
      const res = await apiFetch<{ valid: boolean; executed: boolean }>('/api/instances/hotplug/validate', {
        method: 'POST',
        body: JSON.stringify({
          currentVcpus: detailVm.vcpus,
          maxVcpus: Math.max(detailVm.vcpus, 128),
          targetVcpus: Number(editVcpus),
          currentMemGb: detailVm.memoryGb,
          maxMemGb: Math.max(detailVm.memoryGb, 1024),
          targetMemGb: Number(editMemory),
        }),
      });
      setHotplugStatus({
        ok: res.valid,
        message: `Hotplug bounds valid (executed: ${String(res.executed)}).`,
      });
    } catch (err) {
      setHotplugStatus({
        ok: false,
        message: err instanceof Error ? err.message : 'Hotplug validation failed.',
      });
    } finally {
      setHotplugLoading(false);
    }
  };

  const handleValidateSnapshotChain = async (deleteTarget?: string, mergeChildren?: boolean) => {
    if (!apiFetch || !detailVm) return;
    setChainLoading(true);
    setChainStatus(null);
    try {
      const snaps = detailVm.snapshots ?? [];
      const chainNodes = snaps.map((snap, idx) => ({
        id: snap.id,
        ...(idx > 0 ? { parentId: snaps[idx - 1].id } : {}),
      }));
      const res = await apiFetch<{ valid: boolean }>('/api/instances/snapshots/validate-chain', {
        method: 'POST',
        body: JSON.stringify({
          nodes: chainNodes,
          ...(deleteTarget ? { deleteTarget, mergeChildren: Boolean(mergeChildren) } : {}),
        }),
      });
      setChainStatus({
        ok: res.valid,
        message: deleteTarget
          ? `Safe to delete snapshot "${deleteTarget}" (merge=${String(Boolean(mergeChildren))}).`
          : `Snapshot chain intact (${chainNodes.length} checkpoint(s)).`,
      });
    } catch (err) {
      setChainStatus({
        ok: false,
        message: err instanceof Error ? err.message : 'Snapshot chain validation failed.',
      });
    } finally {
      setChainLoading(false);
    }
  };

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const closeSerialSocket = useCallback((nextState: SerialWsState = 'DISCONNECTED') => {
    const ws = serialWsRef.current;
    serialWsRef.current = null;
    if (ws) {
      ws.onopen = null;
      ws.onmessage = null;
      ws.onerror = null;
      ws.onclose = null;
      if (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING) {
        ws.close(1000, 'Client disconnected');
      }
    }
    if (mountedRef.current) {
      setSerialState(nextState);
    }
  }, []);

  useEffect(() => {
    setWsRelayStatus(null);
    setVvStatus(null);
    setSerialNotice('');
  }, [activeConsoleVmId, consoleTab]);

  // Mount and cleanly dispose guest serial xterm.js viewport when Serial tab is active
  useEffect(() => {
    if (!activeConsoleVmId || consoleTab !== 'serial') return;
    const container = serialContainerRef.current;
    if (!container) return;
    const activeVm = consoleVmRef.current;
    if (!activeVm) return;

    const term = new XTerm({
      cursorBlink: true,
      convertEol: false,
      scrollback: 4000,
      fontSize: 13,
      fontFamily: '"JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, monospace',
      theme: {
        background: '#070b12',
        foreground: '#e2e8f0',
        cursor: '#22d3ee',
        cursorAccent: '#070b12',
        selectionBackground: 'rgba(59, 130, 246, 0.35)',
      },
    });
    const fitAddon = new FitAddon();
    const webLinksAddon = new WebLinksAddon();
    term.loadAddon(fitAddon);
    term.loadAddon(webLinksAddon);
    term.open(container);
    serialTermRef.current = term;
    serialFitRef.current = fitAddon;

    term.writeln(`\x1b[1;36mGuest Serial Console — ${stripConsoleControl(activeVm.name)} (${stripConsoleControl(activeVm.nodeId)})\x1b[0m`);
    term.writeln('\x1b[90mClick "Connect" to request a single-use serial ticket (kind=serial).\x1b[0m');
    term.writeln('\x1b[90mFail-closed WebSocket relay: requires SPARKVE_SERIAL_TARGET (or SPARKVE_CONSOLE_TARGET) on sparkved.\x1b[0m\r\n');

    const sendResize = (cols: number, rows: number) => {
      const ws = serialWsRef.current;
      if (ws && ws.readyState === WebSocket.OPEN && cols > 0 && rows > 0) {
        ws.send(JSON.stringify({ type: 'resize', cols, rows }));
      }
    };

    const dataSub: IDisposable = term.onData((data) => {
      const ws = serialWsRef.current;
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(data);
      }
    });

    const resizeSub: IDisposable = term.onResize(({ cols, rows }) => {
      if (mountedRef.current) setSerialDims({ cols, rows });
      sendResize(cols, rows);
    });

    let rafId = 0;
    const scheduleFit = () => {
      if (rafId) window.cancelAnimationFrame(rafId);
      rafId = window.requestAnimationFrame(() => {
        rafId = 0;
        if (container.clientWidth > 0 && container.clientHeight > 0) {
          try {
            fitAddon.fit();
            if (mountedRef.current) setSerialDims({ cols: term.cols, rows: term.rows });
            sendResize(term.cols, term.rows);
          } catch {
            // Skip fit while hidden
          }
        }
      });
    };

    const observer = new ResizeObserver(scheduleFit);
    observer.observe(container);
    scheduleFit();

    return () => {
      if (rafId) window.cancelAnimationFrame(rafId);
      observer.disconnect();
      dataSub.dispose();
      resizeSub.dispose();
      serialConnectSeqRef.current += 1;
      closeSerialSocket('DISCONNECTED');
      term.dispose();
      serialTermRef.current = null;
      serialFitRef.current = null;
    };
  }, [activeConsoleVmId, consoleTab, closeSerialSocket]);

  const handleConnectSerial = async (vm: VMInstance) => {
    if (!apiFetch) {
      setSerialNotice('API client not attached — cannot request serial console ticket.');
      setSerialState('UNAVAILABLE');
      return;
    }
    const seq = ++serialConnectSeqRef.current;
    closeSerialSocket('DISCONNECTED');
    setSerialState('CONNECTING');
    setSerialNotice('');
    serialTermRef.current?.writeln('\x1b[33m[*] Requesting single-use serial console ticket…\x1b[0m');

    try {
      const tkt = await apiFetch<{ ticket?: string; token?: string; expiresAt?: string }>(
        `/api/instances/${encodeURIComponent(vm.id)}/console-ticket`,
        { method: 'POST', body: JSON.stringify({ kind: 'serial' }) },
      );
      if (!mountedRef.current || serialConnectSeqRef.current !== seq) return;
      const ticket = (typeof tkt.ticket === 'string' && tkt.ticket.trim())
        ? tkt.ticket.trim()
        : (typeof tkt.token === 'string' ? tkt.token.trim() : '');
      if (!ticket) {
        throw new Error('Server did not return a serial console ticket. Check SPARKVE_CONSOLE_TARGET.');
      }

      const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
      const wsUrl = `${proto}//${window.location.host}/api/instances/${encodeURIComponent(vm.id)}/console/ws?ticket=${encodeURIComponent(ticket)}`;
      const ws = new WebSocket(wsUrl, ['binary']);
      ws.binaryType = 'arraybuffer';
      serialWsRef.current = ws;

      ws.onopen = () => {
        if (!mountedRef.current || serialWsRef.current !== ws || serialConnectSeqRef.current !== seq) return;
        setSerialState('CONNECTED');
        setSerialNotice('');
        serialTermRef.current?.writeln('\x1b[32m[+] Guest serial WebSocket connected.\x1b[0m');
        serialTermRef.current?.focus();
        const term = serialTermRef.current;
        if (term && serialFitRef.current) {
          try {
            serialFitRef.current.fit();
            setSerialDims({ cols: term.cols, rows: term.rows });
            ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
          } catch {
            // Ignore resize errors on initial open
          }
        }
      };

      ws.onmessage = (event: MessageEvent<unknown>) => {
        if (!mountedRef.current || serialWsRef.current !== ws) return;
        const term = serialTermRef.current;
        if (!term) return;
        if (typeof event.data === 'string') term.write(event.data);
        else if (event.data instanceof ArrayBuffer) term.write(new Uint8Array(event.data));
      };

      ws.onerror = () => {
        if (!mountedRef.current || serialWsRef.current !== ws) return;
        const msg = 'Serial relay unavailable or rejected WebSocket upgrade. Configure SPARKVE_SERIAL_TARGET (or SPARKVE_CONSOLE_TARGET) on sparkved.';
        setSerialNotice(msg);
        setSerialState('UNAVAILABLE');
        serialTermRef.current?.writeln(`\r\n\x1b[31m[!] ${stripConsoleControl(msg)}\x1b[0m`);
      };

      ws.onclose = (ev: CloseEvent) => {
        if (!mountedRef.current || serialWsRef.current !== ws) return;
        serialWsRef.current = null;
        const safeReason = ev.reason ? ` (${stripConsoleControl(ev.reason)})` : '';
        if (ev.code !== 1000 && ev.code !== 1005) {
          setSerialNotice(`Serial WebSocket closed (code ${ev.code})${safeReason}. Ensure SPARKVE_SERIAL_TARGET (or SPARKVE_CONSOLE_TARGET) is configured.`);
          setSerialState('UNAVAILABLE');
          serialTermRef.current?.writeln(`\r\n\x1b[33m[-] Closed: code ${ev.code}${safeReason}\x1b[0m`);
        } else {
          setSerialState('DISCONNECTED');
          serialTermRef.current?.writeln(`\r\n\x1b[90m[-] Serial session disconnected${safeReason}.\x1b[0m`);
        }
      };
    } catch (err) {
      if (!mountedRef.current || serialConnectSeqRef.current !== seq) return;
      const msg = `${err instanceof Error ? err.message : 'Serial console unavailable'} — configure SPARKVE_SERIAL_TARGET (or SPARKVE_CONSOLE_TARGET) on sparkved.`;
      setSerialNotice(msg);
      setSerialState('UNAVAILABLE');
      serialTermRef.current?.writeln(`\x1b[31m[!] ${stripConsoleControl(msg)}\x1b[0m`);
    }
  };

  const handleCopySerial = async () => {
    const term = serialTermRef.current;
    if (!term) return;
    let text = term.getSelection();
    if (!text) {
      const buf = term.buffer.active;
      const lines: string[] = [];
      for (let i = 0; i < buf.length; i++) {
        const line = buf.getLine(i);
        if (line) lines.push(line.translateToString(true));
      }
      text = lines.join('\n').trimEnd();
    }
    if (!text) {
      setSerialNotice('Serial buffer is empty.');
      return;
    }
    try {
      await navigator.clipboard.writeText(text);
      setSerialNotice(term.hasSelection() ? 'Selected text copied.' : 'Serial buffer copied.');
    } catch {
      setSerialNotice('Clipboard copy unavailable in this browser context.');
    }
  };

  const handleCheckConsoleRelay = async (vm: VMInstance, kind: 'vnc' | 'spice') => {
    if (!apiFetch) return;
    setWsChecking(true);
    setWsRelayStatus(null);
    try {
      const tkt = await apiFetch<{ token?: string; ticket?: string; vmId: string; kind: string; expiresAt: string }>(
        `/api/instances/${encodeURIComponent(vm.id)}/console-ticket`,
        { method: 'POST', body: JSON.stringify({ kind }) },
      );
      const targetEnv = kind === 'vnc' ? 'SPARKVE_VNC_TARGET' : 'SPARKVE_SPICE_TARGET';
      setWsRelayStatus({
        ok: true,
        message: `Ticket issued for GET /api/instances/${encodeURIComponent(vm.id)}/console/ws (kind=${tkt.kind || kind}, expires ${tkt.expiresAt.replace('T', ' ').slice(0, 19)}Z). Live relay requires ${targetEnv} (or SPARKVE_CONSOLE_TARGET).`,
      });
    } catch (err) {
      setWsRelayStatus({
        ok: false,
        message: `${err instanceof Error ? err.message : 'Console ticket unavailable'} (WS relay: GET /api/instances/${vm.id}/console/ws?ticket=<ticket>)`,
      });
    } finally {
      setWsChecking(false);
    }
  };

  const triggerBlobDownload = (blob: Blob, filename: string) => {
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = filename;
    document.body.appendChild(link);
    link.click();
    link.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  };

  const vvAbortRef = useRef<AbortController | null>(null);
  const consoleVmIdRef = useRef<string | null>(null);
  consoleVmIdRef.current = consoleVmId;

  useEffect(() => {
    return () => {
      vvAbortRef.current?.abort();
    };
  }, [consoleVmId, consoleTab]);

  const handleDownloadVirtViewer = async (vm: VMInstance, kind: 'vnc' | 'spice') => {
    vvAbortRef.current?.abort();
    const controller = new AbortController();
    vvAbortRef.current = controller;
    const reqVmId = vm.id;
    const endpoint = `/api/instances/${encodeURIComponent(vm.id)}/console/virt-viewer?kind=${encodeURIComponent(kind)}`;
    const fallbackName = `${vm.name.replaceAll(/[^a-zA-Z0-9._-]/g, '_')}-${kind}.vv`;
    const envGuide =
      kind === 'vnc'
        ? 'SPARKVE_VNC_HOST / SPARKVE_VNC_PORT / SPARKVE_VNC_TARGET (or SPARKVE_CONSOLE_TARGET)'
        : 'SPARKVE_SPICE_HOST / SPARKVE_SPICE_PORT / SPARKVE_SPICE_TARGET (or SPARKVE_CONSOLE_TARGET)';
    setVvLoading(true);
    setVvStatus(null);
    try {
      if (authToken) {
        const res = await fetch(endpoint, {
          method: 'GET',
          headers: { Authorization: `Bearer ${authToken}` },
          signal: controller.signal,
        });
        if (controller.signal.aborted || consoleVmIdRef.current !== reqVmId) return;
        if (res.status === 401) {
          onUnauthorized?.();
          throw new Error('Session expired. Please sign in again.');
        }
        if (!res.ok) {
          const errJson = (await res.json().catch(() => ({}))) as { error?: unknown; detail?: unknown };
          const msg =
            (typeof errJson.error === 'string' && errJson.error) ||
            (typeof errJson.detail === 'string' && errJson.detail) ||
            `HTTP ${res.status} (${kind.toUpperCase()} descriptor unavailable)`;
          throw new Error(msg);
        }
        const blob = await res.blob();
        if (controller.signal.aborted || consoleVmIdRef.current !== reqVmId) return;
        triggerBlobDownload(blob, fallbackName);
        setVvStatus({ ok: true, message: `Downloaded ${fallbackName}. Open with remote-viewer / virt-viewer.` });
        return;
      }
      if (!apiFetch) {
        throw new Error('API client not attached.');
      }
      const body = await apiFetch<{ content?: unknown; filename?: unknown }>(endpoint, { method: 'GET', signal: controller.signal });
      if (controller.signal.aborted || consoleVmIdRef.current !== reqVmId) return;
      if (typeof body.content === 'string' && body.content.length > 0) {
        const fname = typeof body.filename === 'string' && body.filename ? body.filename : fallbackName;
        triggerBlobDownload(new Blob([body.content], { type: 'application/x-virt-viewer;charset=utf-8' }), fname);
        setVvStatus({ ok: true, message: `Downloaded ${fname}. Open with remote-viewer / virt-viewer.` });
      } else {
        setVvStatus({
          ok: false,
          message: `Descriptor endpoint returned non-JSON .vv stream without a direct Bearer token prop. Verify ${envGuide}.`,
        });
      }
    } catch (err) {
      if (err instanceof DOMException && err.name === 'AbortError') return;
      if (controller.signal.aborted || consoleVmIdRef.current !== reqVmId) return;
      setVvStatus({
        ok: false,
        message: `${err instanceof Error ? err.message : `${kind.toUpperCase()} .vv unavailable`} · Operator env: ${envGuide}.`,
      });
    } finally {
      if (!controller.signal.aborted && consoleVmIdRef.current === reqVmId) {
        setVvLoading(false);
      }
    }
  };

  useEffect(() => {
    if (!detailVmId || consoleVmId) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setDetailVmId(null);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [detailVmId, consoleVmId]);

  useEffect(() => {
    if (!consoleVmId) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        serialConnectSeqRef.current += 1;
        closeSerialSocket('DISCONNECTED');
        setConsoleVmId(null);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [consoleVmId, closeSerialSocket]);

  const canOperate = hasPermission(role, 'vm:operate');
  const canMigrate = hasPermission(role, 'vm:migrate');
  const canDelete = hasPermission(role, 'vm:delete');

  const filtered = filterInstances(instances, query, statusFilter, nodeFilter);

  const handleSaveEdit = async (e: FormEvent) => {
    e.preventDefault();
    if (!detailVm) return;
    setEditErr('');
    try {
      await onUpdateVM(detailVm.id, {
        name: editName.trim(),
        vcpus: editVcpus,
        memoryGb: editMemory,
        diskGb: editDisk,
        networkBridge: editBridge,
        vlan: editVlan,
        haEnabled: editHa,
        tpm2Enabled: editTpm,
        description: editDesc.trim(),
      });
      dirtyRef.current = false;
      initializedVmIdRef.current = null;
      setDetailVmId(null);
    } catch (err) {
      setEditErr(err instanceof Error ? err.message : 'Failed to update VM.');
    }
  };

  const runningCount = instances.filter((v) => v.status === 'running').length;
  const stoppedCount = instances.filter((v) => v.status === 'stopped').length;
  const pausedCount = instances.filter((v) => v.status === 'paused').length;

  const handleExportPdf = () => {
    void exportTableToPdf({
      title: 'Virtual Machine Instances',
      subtitle: `${filtered.length} matching workload(s) across ${nodes.length} discovered node(s)`,
      filename: 'sparkve-instances-report.pdf',
      columns: ['VMID', 'Instance', 'Node', 'Status', 'vCPU', 'RAM (GB)', 'Disk (GB)', 'IP Address', 'VLAN', 'Tags'],
      rows: filtered.map((vm) => [
        vm.vmid,
        vm.name,
        vm.nodeId,
        vm.status,
        vm.vcpus,
        vm.memoryGb,
        vm.diskGb,
        vm.ipAddress,
        vm.vlan,
        vm.tags.join(', ') || '—',
      ]),
    });
  };

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-bold text-slate-900 dark:text-slate-100">
            Virtual Machine Instances
          </h1>
          <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
            {instances.length} total workloads · QEMU/KVM q35 · VirtIO · Cloud-Init · vTPM 2.0
          </p>
        </div>
        <button
          type="button"
          onClick={handleExportPdf}
          className="inline-flex items-center gap-1.5 px-3 py-2 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 whitespace-nowrap"
        >
          <FileDown className="w-3.5 h-3.5" aria-hidden="true" />
          Export PDF
        </button>
      </div>

      <section aria-label="Instance summary KPIs" className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
        <RibbonKpiCard label="Total VMs" value={instances.length} subtext="Across discovered nodes" ribbon="TOTAL" tone="blue" icon={<Server className="w-4 h-4" />} />
        <RibbonKpiCard label="Running" value={runningCount} subtext="Active powered-on VMs" ribbon="ACTIVE" tone="emerald" icon={<PlayCircle className="w-4 h-4" />} />
        <RibbonKpiCard label="Stopped" value={stoppedCount} subtext="Powered off instances" ribbon="STOPPED" tone="slate" icon={<StopCircle className="w-4 h-4" />} />
        <RibbonKpiCard label="Paused" value={pausedCount} subtext="Suspended execution state" ribbon="PAUSED" tone="amber" icon={<PauseCircle className="w-4 h-4" />} />
      </section>

      <div className="flex flex-wrap items-center gap-3">
        <div className="relative flex-1 min-w-[220px] max-w-md">
          <Search className="w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" aria-hidden="true" />
          <input
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search name, VMID, IP, OS…"
            aria-label="Search virtual machines"
            className="w-full pl-9 pr-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] text-slate-900 dark:text-slate-100"
          />
        </div>

        <div className="flex items-center gap-1 p-1 rounded-md bg-slate-200/70 dark:bg-[#121922] border border-slate-200 dark:border-slate-800" role="group" aria-label="Filter by status">
          {['all', 'running', 'stopped', 'paused'].map((st) => (
            <button
              key={st}
              type="button"
              aria-pressed={statusFilter === st}
              onClick={() => setStatusFilter(st)}
              className={`px-2.5 py-1 text-xs font-medium rounded transition-colors whitespace-nowrap ${
                statusFilter === st
                  ? 'bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100 shadow-xs'
                  : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100'
              }`}
            >
              {st.charAt(0).toUpperCase() + st.slice(1)}
            </button>
          ))}
        </div>

        <select
          value={nodeFilter}
          onChange={(e) => setNodeFilter(e.target.value)}
          aria-label="Filter by cluster node"
          className="px-3 py-2 text-xs font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] text-slate-900 dark:text-slate-100"
        >
          <option value="all">All nodes</option>
          {nodes.map((n) => (
            <option key={n.id} value={n.id}>{n.id}</option>
          ))}
        </select>
      </div>

      <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg overflow-hidden">
        {filtered.length === 0 ? (
          <div className="px-6 py-12 text-center space-y-2">
            <div className="text-sm font-medium text-slate-900 dark:text-slate-100">No virtual machines match your filters</div>
            <p className="text-xs text-slate-500 dark:text-slate-400">Try clearing the search query or switch node/status filters.</p>
            <button
              type="button"
              onClick={() => {
                setQuery('');
                setStatusFilter('all');
                setNodeFilter('all');
              }}
              className="mt-2 px-3 py-1.5 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200"
            >
              Reset filters
            </button>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[820px] text-sm">
              <thead>
                <tr className="border-b border-slate-200 dark:border-slate-800 text-xs text-slate-500 dark:text-slate-400 bg-slate-50/70 dark:bg-[#0E141C]">
                  <th className="text-left font-medium px-5 py-2.5 whitespace-nowrap">Instance</th>
                  <th className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Node</th>
                  <th className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Status</th>
                  <th className="text-right font-medium px-4 py-2.5 whitespace-nowrap">Specs</th>
                  <th className="text-right font-medium px-4 py-2.5 whitespace-nowrap">CPU / RAM</th>
                  <th className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Network</th>
                  <th className="text-right font-medium px-5 py-2.5 whitespace-nowrap">Controls</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-200 dark:divide-slate-800/80">
                {filtered.map((vm) => (
                  <tr key={vm.id} className="hover:bg-slate-50 dark:hover:bg-slate-800/35">
                    <td className="px-5 py-3 whitespace-nowrap">
                      <button
                        type="button"
                        onClick={() => {
                          setDetailVmId(vm.id);
                          setDetailTab('edit');
                        }}
                        className="text-left group"
                      >
                        <div className="font-medium text-slate-900 dark:text-slate-100 group-hover:text-blue-600 dark:group-hover:text-blue-400">{vm.name}</div>
                        <div className="text-xs font-mono text-slate-500 dark:text-slate-400">
                          {vm.vmid} · {vm.osType} · {vm.diskFormat.toUpperCase()}
                          {vm.tpm2Enabled ? ' · TPM2' : ''}
                          {vm.haEnabled ? ' · HA' : ''}
                        </div>
                      </button>
                    </td>
                    <td className="px-4 py-3 font-mono text-xs text-slate-700 dark:text-slate-300 whitespace-nowrap">
                      {vm.nodeId}
                    </td>
                    <td className="px-4 py-3">
                      <StatusText status={vm.status} />
                      <div className="text-[11px] font-mono text-slate-500 dark:text-slate-400 mt-0.5 tabular-nums">
                        {vm.status === 'running' ? formatUptime(vm.uptimeSeconds) : '—'}
                      </div>
                    </td>
                    <td className="px-4 py-3 text-right font-mono text-xs tabular-nums text-slate-700 dark:text-slate-300 whitespace-nowrap">
                      {vm.vcpus}c · {vm.memoryGb}G · {vm.diskGb}G
                    </td>
                    <td className="px-4 py-3 text-right font-mono text-xs tabular-nums text-slate-900 dark:text-slate-100 whitespace-nowrap">
                      {vm.cpuUsagePct.toFixed(1)}% / {vm.memoryUsedGb.toFixed(1)}G
                    </td>
                    <td className="px-4 py-3 font-mono text-xs text-slate-600 dark:text-slate-400 whitespace-nowrap">
                      <div>{vm.ipAddress}</div>
                      <div className="text-[11px]">{vm.networkBridge} · VLAN {vm.vlan}</div>
                    </td>
                    <td className="px-5 py-3">
                      <div className="flex items-center justify-end gap-1">
                        <button
                          type="button"
                          aria-label={`Details ${vm.name}`}
                          title="Inspect / Edit VM"
                          onClick={() => {
                            setDetailVmId(vm.id);
                            setDetailTab('edit');
                          }}
                          className="p-1.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-600 dark:text-slate-300"
                        >
                          <Info className="w-3.5 h-3.5" />
                        </button>
                        {vm.status !== 'running' ? (
                          <button
                            type="button"
                            disabled={!canOperate}
                            aria-label={`Start ${vm.name}`}
                            title="Start VM"
                            onClick={() => onAction(vm.id, 'start')}
                            className="p-1.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700 text-emerald-600 dark:text-emerald-400 disabled:opacity-35"
                          >
                            <Play className="w-3.5 h-3.5" />
                          </button>
                        ) : (
                          <>
                            <button
                              type="button"
                              disabled={!canOperate}
                              aria-label={`Stop ${vm.name}`}
                              title="Stop VM"
                              onClick={() => onAction(vm.id, 'stop')}
                              className="p-1.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700 text-amber-600 dark:text-amber-400 disabled:opacity-35"
                            >
                              <Square className="w-3.5 h-3.5" />
                            </button>
                            <button
                              type="button"
                              disabled={!canOperate}
                              aria-label={`Reboot ${vm.name}`}
                              title="Reboot VM"
                              onClick={() => onAction(vm.id, 'reboot')}
                              className="p-1.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-600 dark:text-slate-300 disabled:opacity-35"
                            >
                              <RotateCw className="w-3.5 h-3.5" />
                            </button>
                          </>
                        )}
                        <button
                          type="button"
                          disabled={!canOperate}
                          aria-label={`Snapshot ${vm.name}`}
                          title="Take Snapshot"
                          onClick={() => onAction(vm.id, 'snapshot')}
                          className="p-1.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-600 dark:text-slate-300 disabled:opacity-35"
                        >
                          <Camera className="w-3.5 h-3.5" />
                        </button>
                        <button
                          type="button"
                          disabled={!canMigrate}
                          aria-label={`Migrate ${vm.name}`}
                          title="Migrate Node / RBD"
                          onClick={() => onOpenMigrate(vm)}
                          className="p-1.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700 text-blue-600 dark:text-blue-400 disabled:opacity-35"
                        >
                          <ArrowRightLeft className="w-3.5 h-3.5" />
                        </button>
                        <button
                          type="button"
                          aria-label={`Console ${vm.name}`}
                          title="Open Serial / VNC / SPICE Console"
                          onClick={() => {
                            setConsoleVmId(vm.id);
                            setConsoleTab('serial');
                          }}
                          className="p-1.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200"
                        >
                          <Terminal className="w-3.5 h-3.5" />
                        </button>
                        <ConfirmButton
                          disabled={!canDelete}
                          ariaLabel={`Delete ${vm.name}`}
                          title={canDelete ? 'Delete VM' : 'Requires ClusterAdmin or SuperAdmin'}
                          onConfirm={() => onDelete(vm.id)}
                        />
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {consoleVm && (
        <section
          aria-label={`Console for ${consoleVm.name}`}
          className="rounded-lg bg-[#0A0F14] border border-slate-800 text-slate-200 overflow-hidden min-w-0"
        >
          <div className="px-4 py-2.5 bg-[#121922] border-b border-slate-800 flex flex-wrap items-center justify-between gap-2 text-xs min-w-0">
            <div className="font-mono min-w-0 truncate">
              VM Console — <span className="text-slate-100 font-semibold">{consoleVm.name}</span> ({consoleVm.nodeId} · {consoleVm.ipAddress})
            </div>
            <button
              type="button"
              onClick={() => {
                serialConnectSeqRef.current += 1;
                closeSerialSocket('DISCONNECTED');
                setConsoleVmId(null);
              }}
              aria-label="Close console"
              className="p-1 text-slate-400 hover:text-white cursor-pointer"
            >
              <X className="w-4 h-4" />
            </button>
          </div>

          <div
            role="tablist"
            aria-label="Guest console protocols"
            onKeyDown={(e) => handleTabListKeyDown(e, CONSOLE_TABS, consoleTab, setConsoleTab)}
            className="px-3 py-2 bg-[#0E141C] border-b border-slate-800 flex flex-wrap gap-1.5"
          >
            {([
              ['serial', 'Serial (xterm.js WS)'],
              ['vnc', 'VNC (noVNC / .vv)'],
              ['spice', 'SPICE (virt-viewer .vv)'],
            ] as const).map(([proto, label]) => (
              <button
                key={proto}
                id={`vm-console-tab-${proto}`}
                type="button"
                role="tab"
                tabIndex={consoleTab === proto ? 0 : -1}
                aria-controls={`vm-console-panel-${proto}`}
                aria-selected={consoleTab === proto}
                onClick={() => setConsoleTab(proto)}
                className={`px-2.5 py-1 text-xs font-medium rounded-md transition-colors cursor-pointer whitespace-nowrap ${
                  consoleTab === proto
                    ? 'bg-cyan-600 text-white shadow-xs'
                    : 'text-slate-300 bg-slate-800/70 hover:bg-slate-700'
                }`}
              >
                {label}
              </button>
            ))}
          </div>

          {consoleTab === 'serial' ? (
            <div id="vm-console-panel-serial" role="tabpanel" aria-labelledby="vm-console-tab-serial" className="min-w-0">
              <div className="px-3 py-2 bg-[#0B1119] border-b border-slate-800 flex flex-wrap items-center justify-between gap-2 text-[11px]">
                <div className="flex flex-wrap items-center gap-2 min-w-0">
                  <span className={`inline-flex items-center px-2 py-0.5 rounded-full border font-mono font-semibold ${SERIAL_STATE_CLASSES[serialState]}`}>
                    {serialState}
                  </span>
                  {serialDims && (
                    <span className="font-mono text-slate-400 tabular-nums">
                      {serialDims.cols}×{serialDims.rows}
                    </span>
                  )}
                </div>
                <div className="flex flex-wrap items-center gap-1.5">
                  {serialState === 'DISCONNECTED' || serialState === 'UNAVAILABLE' ? (
                    <button
                      type="button"
                      disabled={!canOperate}
                      onClick={() => void handleConnectSerial(consoleVm)}
                      className="inline-flex items-center gap-1 px-2 py-1 rounded bg-emerald-600 hover:bg-emerald-500 text-white font-semibold disabled:opacity-40 cursor-pointer"
                    >
                      <Plug className="w-3 h-3" aria-hidden="true" />
                      {serialState === 'UNAVAILABLE' ? 'Reconnect' : 'Connect'}
                    </button>
                  ) : (
                    <button
                      type="button"
                      onClick={() => {
                        serialConnectSeqRef.current += 1;
                        closeSerialSocket('DISCONNECTED');
                        serialTermRef.current?.writeln('\r\n\x1b[90m[*] Disconnected by operator.\x1b[0m');
                      }}
                      className="inline-flex items-center gap-1 px-2 py-1 rounded border border-rose-500/50 bg-rose-950/40 text-rose-200 hover:bg-rose-900/50 cursor-pointer"
                    >
                      <PowerOff className="w-3 h-3" aria-hidden="true" />
                      Disconnect
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => void handleCopySerial()}
                    className="inline-flex items-center gap-1 px-2 py-1 rounded border border-slate-700 bg-slate-800/80 text-slate-200 hover:bg-slate-700 cursor-pointer"
                  >
                    <Copy className="w-3 h-3" aria-hidden="true" />
                    Copy
                  </button>
                  <button
                    type="button"
                    onClick={() => serialTermRef.current?.clear()}
                    className="inline-flex items-center gap-1 px-2 py-1 rounded border border-slate-700 bg-slate-800/80 text-slate-200 hover:bg-slate-700 cursor-pointer"
                  >
                    <Trash2 className="w-3 h-3" aria-hidden="true" />
                    Clear
                  </button>
                </div>
              </div>

              {serialNotice && (
                <div role="alert" className="px-4 py-2 bg-amber-950/45 border-b border-amber-700/40 text-xs font-mono text-amber-200 break-words">
                  {serialNotice}
                </div>
              )}

              <div
                ref={serialContainerRef}
                className="sparkve-xterm-host w-full min-w-0 h-[clamp(220px,42dvh,380px)] overflow-hidden bg-[#070b12]"
                aria-label={`Serial WebSocket terminal for ${consoleVm.name}`}
              />
            </div>
          ) : (
            <div
              id={`vm-console-panel-${consoleTab}`}
              role="tabpanel"
              aria-labelledby={`vm-console-tab-${consoleTab}`}
              className="p-4 space-y-3 text-xs min-w-0"
            >
              <div className="rounded-lg border border-amber-600/40 bg-amber-950/30 px-3.5 py-2.5 text-amber-200 space-y-1 break-words">
                <div className="font-semibold">
                  {consoleTab === 'vnc' ? 'VNC Display Relay (Fail-Closed)' : 'SPICE Display Descriptor (Fail-Closed)'}
                </div>
                <p className="font-mono text-[11px] leading-relaxed text-amber-100/90">
                  No graphical display is mocked or simulated. Configure{' '}
                  {consoleTab === 'vnc'
                    ? 'SPARKVE_VNC_HOST, SPARKVE_VNC_PORT, and SPARKVE_VNC_TARGET (or SPARKVE_CONSOLE_TARGET)'
                    : 'SPARKVE_SPICE_HOST, SPARKVE_SPICE_PORT, and SPARKVE_SPICE_TARGET (or SPARKVE_CONSOLE_TARGET)'}{' '}
                  on <span className="font-semibold">sparkved</span> attached to KVM/libvirt.
                </p>
              </div>

              <div className="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  disabled={!apiFetch || !canOperate || wsChecking}
                  onClick={() => void handleCheckConsoleRelay(consoleVm, consoleTab)}
                  className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-md border border-blue-500/70 text-blue-200 hover:bg-blue-500/15 disabled:opacity-45 cursor-pointer"
                >
                  <Plug className="w-3.5 h-3.5" aria-hidden="true" />
                  {wsChecking ? 'Checking Relay…' : 'Issue Ticket & Check Relay'}
                </button>
                <button
                  type="button"
                  disabled={(!apiFetch && !authToken) || !canOperate || vvLoading}
                  onClick={() => void handleDownloadVirtViewer(consoleVm, consoleTab)}
                  className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-semibold rounded-md bg-cyan-600 hover:bg-cyan-500 text-white disabled:opacity-45 cursor-pointer"
                >
                  <Download className="w-3.5 h-3.5" aria-hidden="true" />
                  {vvLoading ? 'Requesting .vv…' : 'Download .vv (virt-viewer)'}
                </button>
              </div>

              {wsRelayStatus && (
                <p role="status" className={`font-mono text-[11px] break-words ${wsRelayStatus.ok ? 'text-emerald-300' : 'text-rose-300'}`}>
                  {wsRelayStatus.message}
                </p>
              )}
              {vvStatus && (
                <p role={vvStatus.ok ? 'status' : 'alert'} className={`font-mono text-[11px] break-words ${vvStatus.ok ? 'text-emerald-300' : 'text-rose-300'}`}>
                  {vvStatus.message}
                </p>
              )}

              <p className="font-mono text-[11px] text-slate-400 break-words">
                Endpoints: <span className="text-slate-200">POST /api/instances/{consoleVm.id}/console-ticket</span> ·{' '}
                <span className="text-slate-200">GET /api/instances/{consoleVm.id}/console/virt-viewer?kind={consoleTab}</span>
              </p>
            </div>
          )}
        </section>
      )}

      {detailVm && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/65 p-4"
          role="dialog"
          aria-modal="true"
          aria-labelledby="vm-detail-title"
          onClick={() => setDetailVmId(null)}
        >
          <div
            className="w-full max-w-2xl max-h-[90dvh] flex flex-col rounded-lg bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 shadow-xl overflow-hidden"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="px-6 py-4 flex items-center justify-between border-b border-slate-200 dark:border-slate-800 shrink-0">
              <div className="min-w-0">
                <h2 id="vm-detail-title" className="text-base font-semibold text-slate-900 dark:text-slate-100 truncate">
                  {detailVm.name} <span className="font-mono text-xs text-slate-500 dark:text-slate-400 ml-1">VMID {detailVm.vmid}</span>
                </h2>
                <p className="text-xs font-mono text-slate-500 dark:text-slate-400 mt-0.5">
                  {detailVm.nodeId} · {detailVm.osType} · MAC {detailVm.macAddress}
                </p>
              </div>
              <button
                type="button"
                onClick={() => setDetailVmId(null)}
                aria-label="Close VM details"
                className="p-1.5 rounded text-slate-500 hover:bg-slate-100 dark:hover:bg-slate-800"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <div className="px-6 pt-3 border-b border-slate-200 dark:border-slate-800 flex gap-4 text-xs shrink-0">
              {([
                ['edit', 'Hardware & Config'],
                ['snapshots', `Snapshots (${detailVm.snapshots?.length ?? 0})`],
                ['json', 'Raw JSON'],
              ] as const).map(([tab, label]) => (
                <button
                  key={tab}
                  type="button"
                  onClick={() => setDetailTab(tab)}
                  className={`pb-2.5 font-medium border-b-2 transition-colors ${
                    detailTab === tab
                      ? 'border-blue-600 text-blue-600 dark:text-blue-400'
                      : 'border-transparent text-slate-500 hover:text-slate-900 dark:hover:text-slate-200'
                  }`}
                >
                  {label}
                </button>
              ))}
            </div>

            <div className="p-6 overflow-y-auto flex-1">
              {detailTab === 'edit' && (
                <form onSubmit={handleSaveEdit} className="space-y-4">
                  {editErr && <p className="text-xs text-rose-600 dark:text-rose-400">{editErr}</p>}
                  <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 text-xs font-mono p-3 rounded-md bg-slate-50 dark:bg-[#0E141C] border border-slate-200 dark:border-slate-800">
                    <div>
                      <div className="text-slate-500">Storage</div>
                      <div className="text-slate-900 dark:text-slate-100 mt-0.5">{detailVm.storagePool}</div>
                    </div>
                    <div>
                      <div className="text-slate-500">Disk Format</div>
                      <div className="text-slate-900 dark:text-slate-100 mt-0.5">{detailVm.diskFormat.toUpperCase()}</div>
                    </div>
                    <div>
                      <div className="text-slate-500">Firmware</div>
                      <div className="text-slate-900 dark:text-slate-100 mt-0.5">{detailVm.uefi ? 'OVMF UEFI' : 'SeaBIOS'}</div>
                    </div>
                    <div>
                      <div className="text-slate-500">IP Address</div>
                      <div className="text-slate-900 dark:text-slate-100 mt-0.5">{detailVm.ipAddress}</div>
                    </div>
                  </div>
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                    <div>
                      <label htmlFor="edit-vm-name" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Hostname</label>
                      <input id="edit-vm-name" type="text" value={editName} onChange={(e) => { dirtyRef.current = true; setEditName(e.target.value); }} className="w-full px-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                    </div>
                    <div>
                      <label htmlFor="edit-vm-bridge" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Bridge / VLAN</label>
                      <div className="flex gap-2">
                        <select id="edit-vm-bridge" value={editBridge} onChange={(e) => { dirtyRef.current = true; setEditBridge(e.target.value); }} className="flex-1 px-2.5 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]">
                          {networks.length === 0 ? (
                            <option value={editBridge}>{editBridge || 'No networks configured'}</option>
                          ) : (
                            networks.map((n) => <option key={n.id} value={n.name}>{n.name}</option>)
                          )}
                        </select>
                        <input type="number" min={0} max={4094} aria-label="VLAN ID" value={editVlan} onChange={(e) => { dirtyRef.current = true; setEditVlan(Number(e.target.value)); }} className="w-20 px-2.5 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                      </div>
                    </div>
                  </div>
                  <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                    <div>
                      <label htmlFor="edit-vm-vcpus" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">vCPUs</label>
                      <input id="edit-vm-vcpus" type="number" min={1} max={128} value={editVcpus} onChange={(e) => { dirtyRef.current = true; setEditVcpus(Number(e.target.value)); }} className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                    </div>
                    <div>
                      <label htmlFor="edit-vm-mem" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Memory (GB)</label>
                      <input id="edit-vm-mem" type="number" min={1} max={1024} value={editMemory} onChange={(e) => { dirtyRef.current = true; setEditMemory(Number(e.target.value)); }} className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                    </div>
                    <div>
                      <label htmlFor="edit-vm-disk" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Disk (GB, grow)</label>
                      <input id="edit-vm-disk" type="number" min={detailVm.diskGb} max={16384} value={editDisk} onChange={(e) => { dirtyRef.current = true; setEditDisk(Number(e.target.value)); }} className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                    </div>
                  </div>
                  <div>
                    <label htmlFor="edit-vm-desc" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Description</label>
                    <input id="edit-vm-desc" type="text" value={editDesc} onChange={(e) => { dirtyRef.current = true; setEditDesc(e.target.value); }} className="w-full px-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                  </div>
                  <div className="flex flex-wrap gap-5 text-xs text-slate-700 dark:text-slate-300">
                    <label className="flex items-center gap-2"><input type="checkbox" checked={editHa} onChange={(e) => { dirtyRef.current = true; setEditHa(e.target.checked); }} /> High Availability (HA)</label>
                    <label className="flex items-center gap-2"><input type="checkbox" checked={editTpm} onChange={(e) => { dirtyRef.current = true; setEditTpm(e.target.checked); }} /> vTPM 2.0 emulation</label>
                  </div>
                  {hotplugStatus && (
                    <p role={hotplugStatus.ok ? 'status' : 'alert'} className={`text-xs font-mono ${hotplugStatus.ok ? 'text-emerald-700 dark:text-emerald-300' : 'text-rose-700 dark:text-rose-300'}`}>
                      {hotplugStatus.message}
                    </p>
                  )}
                  <div className="pt-3 border-t border-slate-200 dark:border-slate-800 flex flex-wrap items-center justify-between gap-2">
                    <div>
                      {apiFetch && (
                        <button
                          type="button"
                          disabled={!canOperate || hotplugLoading}
                          onClick={() => void handleValidateHotplug()}
                          className="px-3 py-2 text-xs font-medium rounded-md border border-blue-600 text-blue-700 dark:text-blue-300 hover:bg-blue-50 dark:hover:bg-blue-500/10 disabled:opacity-45 cursor-pointer"
                        >
                          {hotplugLoading ? 'Validating…' : 'Validate Hotplug Bounds'}
                        </button>
                      )}
                    </div>
                    <div className="flex gap-2">
                      <button type="button" onClick={() => setDetailVmId(null)} className="px-3.5 py-2 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700 cursor-pointer">Close</button>
                      <button type="submit" disabled={!canOperate} className="inline-flex items-center gap-1.5 px-3.5 py-2 text-xs font-medium rounded-md bg-blue-600 text-white hover:bg-blue-700 disabled:opacity-45 cursor-pointer">
                        <Save className="w-3.5 h-3.5" aria-hidden="true" />
                        Save Changes
                      </button>
                    </div>
                  </div>
                </form>
              )}

              {detailTab === 'snapshots' && (
                <div className="space-y-3">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <p className="text-xs text-slate-600 dark:text-slate-400">Point-in-time QCOW2 / Ceph-RBD checkpoints for {detailVm.name}.</p>
                    <div className="flex flex-wrap items-center gap-2">
                      {apiFetch && (
                        <button
                          type="button"
                          disabled={chainLoading}
                          onClick={() => void handleValidateSnapshotChain()}
                          className="px-3 py-1.5 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700 hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-45 cursor-pointer"
                        >
                          {chainLoading ? 'Validating…' : 'Validate Chain'}
                        </button>
                      )}
                      <button
                        type="button"
                        disabled={!canOperate}
                        onClick={() => onAction(detailVm.id, 'snapshot')}
                        className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-md bg-blue-600 text-white disabled:opacity-45 cursor-pointer"
                      >
                        <Camera className="w-3.5 h-3.5" aria-hidden="true" />
                        New Snapshot
                      </button>
                    </div>
                  </div>
                  {chainStatus && (
                    <p role={chainStatus.ok ? 'status' : 'alert'} className={`text-xs font-mono ${chainStatus.ok ? 'text-emerald-700 dark:text-emerald-300' : 'text-rose-700 dark:text-rose-300'}`}>
                      {chainStatus.message}
                    </p>
                  )}
                  {(detailVm.snapshots ?? []).length === 0 ? (
                    <div className="py-8 text-center text-xs text-slate-500 dark:text-slate-400 border border-dashed border-slate-300 dark:border-slate-700 rounded-md">
                      No snapshots recorded yet. Take one above.
                    </div>
                  ) : (
                    <ul className="divide-y divide-slate-200 dark:divide-slate-800 border border-slate-200 dark:border-slate-800 rounded-md">
                      {(detailVm.snapshots ?? []).map((snap) => (
                        <li key={snap.id} className="px-4 py-3 flex items-center justify-between gap-3">
                          <div>
                            <div className="font-mono text-xs font-medium text-slate-900 dark:text-slate-100">{snap.name}</div>
                            <div className="text-[11px] font-mono text-slate-500 dark:text-slate-400 mt-0.5 tabular-nums">
                              {snap.createdAt.replace('T', ' ').slice(0, 19)} UTC · {snap.sizeGb.toFixed(1)} GB · {snap.includeRam ? 'RAM + Disk' : 'Disk only'}
                            </div>
                          </div>
                          <button
                            type="button"
                            disabled={!canOperate}
                            onClick={() => onRollbackSnapshot(detailVm.id, snap.id)}
                            className="inline-flex items-center gap-1.5 px-2.5 py-1.5 text-xs font-medium rounded border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 whitespace-nowrap"
                          >
                            <History className="w-3.5 h-3.5" aria-hidden="true" />
                            Rollback
                          </button>
                        </li>
                      ))}
                    </ul>
                  )}
                </div>
              )}

              {detailTab === 'json' && (
                <pre className="p-4 rounded-md bg-slate-950 text-slate-100 font-mono text-xs overflow-x-auto leading-relaxed">
                  {JSON.stringify(detailVm, null, 2)}
                </pre>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
