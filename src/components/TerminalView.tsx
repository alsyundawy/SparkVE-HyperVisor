import { useCallback, useEffect, useMemo, useRef, useState, type ChangeEvent, type FormEvent } from 'react';
import { APP_VERSION_LABEL } from '../utils/version';
import { Terminal, type IDisposable } from '@xterm/xterm';
import '@xterm/xterm/css/xterm.css';
import { FitAddon } from '@xterm/addon-fit';
import { WebLinksAddon } from '@xterm/addon-web-links';
import type { TerminalDiagnosticResult } from '../types/sparkve';
import {
  SNIPPET_CATEGORIES,
  addCustomSnippet,
  deleteCustomSnippet,
  exportSnippetsJson,
  getAllSnippets,
  importSnippetsJson,
  loadCustomSnippets,
  resetCustomSnippets,
  updateCustomSnippet,
  type SnippetDraft,
  type TerminalSnippet,
  type TerminalSnippetCategory,
  type TerminalSnippetRisk,
} from '../utils/terminalSnippets';
import { RibbonBanner } from './RibbonKpiCard';
import { handleTabListKeyDown } from '../utils/tabKeyboard';

const MIN_FONT_SIZE = 11;
const MAX_FONT_SIZE = 18;
const DEFAULT_FONT_SIZE = 13;
const TERMINAL_TABS: readonly TerminalTab[] = ['pty', 'diagnostics'];

function stripControlSequences(input: string): string {
  // Remove ANSI/OSC/C0/C1 control bytes before printing server messages inside xterm.
  let out = '';
  for (let i = 0; i < input.length; i++) {
    const code = input.charCodeAt(i);
    if (code >= 0x20 && code !== 0x7f && (code < 0x80 || code > 0x9f)) {
      out += input[i];
    }
  }
  return out;
}

function sanitizeTranscript(input: string): string {
  // Strip C0/C1 control bytes while keeping LF (\n) for readable .txt downloads.
  let out = '';
  for (let i = 0; i < input.length; i++) {
    const code = input.charCodeAt(i);
    if (code === 0x0a) {
      out += '\n';
      continue;
    }
    if (code === 0x09 || (code >= 0x20 && code !== 0x7f && (code < 0x80 || code > 0x9f))) {
      out += input[i];
    }
  }
  return out;
}

function sanitizeClipboardPaste(input: string): string {
  let out = '';
  for (let i = 0; i < input.length; i++) {
    const code = input.charCodeAt(i);
    if (code === 0x0d || code === 0x0a) {
      out += '\r';
      continue;
    }
    if (code === 0x09 || (code >= 0x20 && code !== 0x7f && (code < 0x80 || code > 0x9f))) {
      out += input[i];
    }
  }
  return out;
}

function readTerminalBufferText(term: Terminal, selectionOnly: boolean): string {
  if (selectionOnly) {
    const sel = term.getSelection();
    if (sel) return sel;
  }
  const buf = term.buffer.active;
  const lines: string[] = [];
  for (let i = 0; i < buf.length; i++) {
    const line = buf.getLine(i);
    if (line) lines.push(line.translateToString(true));
  }
  return lines.join('\n').trimEnd();
}

function formatElapsed(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds));
  const hrs = Math.floor(s / 3600);
  const mins = Math.floor((s % 3600) / 60);
  const secs = s % 60;
  if (hrs > 0) {
    return `${String(hrs).padStart(2, '0')}:${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}`;
  }
  return `${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}`;
}

interface TerminalViewProps {
  apiFetch: <T,>(url: string, options?: RequestInit) => Promise<T>;
}

interface DiagnosticCommand {
  id: string;
  label: string;
}

interface TerminalStatusResponse {
  interactivePtyAvailable: boolean;
  reason?: string;
  allowlistedDiagnostics: DiagnosticCommand[];
}

interface TicketResponse {
  ticket?: string;
  expiresAt?: string;
  reason?: string;
}

type PtyConnectionState = 'DISCONNECTED' | 'CONNECTING' | 'CONNECTED' | 'UNAVAILABLE';
type TerminalTab = 'pty' | 'diagnostics';

const STATUS_BADGE_CLASSES: Record<PtyConnectionState, string> = {
  CONNECTED: 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 border-emerald-500/35',
  CONNECTING: 'bg-amber-500/15 text-amber-800 dark:text-amber-300 border-amber-500/35',
  DISCONNECTED: 'bg-slate-500/15 text-slate-700 dark:text-slate-300 border-slate-500/30',
  UNAVAILABLE: 'bg-rose-500/15 text-rose-700 dark:text-rose-300 border-rose-500/35',
};

const STATUS_DOT_CLASSES: Record<PtyConnectionState, string> = {
  CONNECTED: 'bg-emerald-500',
  CONNECTING: 'bg-amber-500 motion-safe:animate-pulse',
  DISCONNECTED: 'bg-slate-400',
  UNAVAILABLE: 'bg-rose-500',
};

function describeTicketError(err: unknown): string {
  const message = err instanceof Error ? err.message : 'Unable to establish interactive PTY session.';
  if (message.includes('403') || message.toLowerCase().includes('forbidden') || message.toLowerCase().includes('superadmin')) {
    return `Access denied (403): Sandboxed sparkve PTY console requires SuperAdmin role. ${message}`;
  }
  if (message.includes('503') || message.toLowerCase().includes('unavailable')) {
    return `PTY unavailable (503): ${message}`;
  }
  return message;
}

export function TerminalView({ apiFetch }: TerminalViewProps) {
  const [activeTab, setActiveTab] = useState<TerminalTab>('pty');
  const [status, setStatus] = useState<TerminalStatusResponse | null>(null);
  const [history, setHistory] = useState<TerminalDiagnosticResult[]>([]);
  const [runningId, setRunningId] = useState<string | null>(null);
  const [diagError, setDiagError] = useState('');

  const [ptyState, setPtyState] = useState<PtyConnectionState>('DISCONNECTED');
  const [ptyNotice, setPtyNotice] = useState('');
  const [dims, setDims] = useState<{ cols: number; rows: number } | null>(null);
  const [fontSize, setFontSize] = useState(DEFAULT_FONT_SIZE);
  const [isFullscreen, setIsFullscreen] = useState(false);
  const [connectedAtMs, setConnectedAtMs] = useState<number | null>(null);
  const [elapsedSec, setElapsedSec] = useState(0);
  const [actionToast, setActionToast] = useState('');

  // Snippets library state
  const [snippetsOpen, setSnippetsOpen] = useState(false);
  const [customSnippets, setCustomSnippets] = useState<TerminalSnippet[]>(() => loadCustomSnippets());
  const [snippetQuery, setSnippetQuery] = useState('');
  const [snippetCategory, setSnippetCategory] = useState<'All' | TerminalSnippetCategory>('All');
  const [confirmRunId, setConfirmRunId] = useState<string | null>(null);
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null);
  const [confirmReset, setConfirmReset] = useState(false);
  const [snippetNotice, setSnippetNotice] = useState<{ ok: boolean; message: string } | null>(null);
  const [editorOpen, setEditorOpen] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [draftTitle, setDraftTitle] = useState('');
  const [draftCommand, setDraftCommand] = useState('');
  const [draftCategory, setDraftCategory] = useState<TerminalSnippetCategory>('System & Kernel');
  const [draftDescription, setDraftDescription] = useState('');
  const [draftRisk, setDraftRisk] = useState<TerminalSnippetRisk>('read-only');

  const containerRef = useRef<HTMLDivElement | null>(null);
  const termRef = useRef<Terminal | null>(null);
  const fitRef = useRef<FitAddon | null>(null);
  const wsRef = useRef<WebSocket | null>(null);
  const mountedRef = useRef(true);
  const connectSeqRef = useRef(0);
  const fontSizeRef = useRef(fontSize);
  const importInputRef = useRef<HTMLInputElement | null>(null);
  const toastTimerRef = useRef<number | null>(null);
  const fullscreenTriggerRef = useRef<HTMLButtonElement | null>(null);
  const fullscreenDialogRef = useRef<HTMLDivElement | null>(null);
  const wasFullscreenRef = useRef(false);

  const showToast = useCallback((message: string) => {
    setActionToast(message);
    if (toastTimerRef.current !== null) window.clearTimeout(toastTimerRef.current);
    toastTimerRef.current = window.setTimeout(() => {
      if (mountedRef.current) setActionToast('');
    }, 3000);
  }, []);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      if (toastTimerRef.current !== null) window.clearTimeout(toastTimerRef.current);
    };
  }, []);

  useEffect(() => {
    const ctrl = new AbortController();
    void apiFetch<TerminalStatusResponse>('/api/terminal/status', { signal: ctrl.signal })
      .then((res) => {
        if (ctrl.signal.aborted) return;
        setStatus(res);
        if (!res.interactivePtyAvailable && res.reason) {
          setPtyNotice(res.reason);
        }
      })
      .catch((err) => {
        if (ctrl.signal.aborted) return;
        setDiagError(err instanceof Error ? err.message : 'Unable to query terminal status.');
      });
    return () => {
      ctrl.abort();
    };
  }, [apiFetch]);

  // Live elapsed session timer while connected
  useEffect(() => {
    if (ptyState !== 'CONNECTED' || connectedAtMs === null) {
      setElapsedSec(0);
      return;
    }
    const tick = () => {
      setElapsedSec(Math.floor((Date.now() - connectedAtMs) / 1000));
    };
    tick();
    const timer = window.setInterval(tick, 1000);
    return () => window.clearInterval(timer);
  }, [ptyState, connectedAtMs]);

  const sendResize = useCallback((cols: number, rows: number) => {
    const ws = wsRef.current;
    if (ws && ws.readyState === WebSocket.OPEN && cols > 0 && rows > 0) {
      ws.send(JSON.stringify({ type: 'resize', cols, rows }));
    }
  }, []);

  const fitTerminal = useCallback(() => {
    const container = containerRef.current;
    const fitAddon = fitRef.current;
    const term = termRef.current;
    if (!container || !fitAddon || !term) return;
    if (container.clientWidth === 0 || container.clientHeight === 0) return;
    try {
      fitAddon.fit();
      setDims({ cols: term.cols, rows: term.rows });
      sendResize(term.cols, term.rows);
    } catch {
      // Ignore layout fit errors while container is hidden
    }
  }, [sendResize]);

  // Escape exits fullscreen cleanly; move focus into dialog on open and restore trigger focus on close
  useEffect(() => {
    if (isFullscreen) {
      wasFullscreenRef.current = true;
      fullscreenTriggerRef.current?.focus();
      const onKey = (e: KeyboardEvent) => {
        if (e.key === 'Escape') {
          setIsFullscreen(false);
          return;
        }
        if (e.key === 'Tab' && fullscreenDialogRef.current) {
          const focusable = [...fullscreenDialogRef.current.querySelectorAll<HTMLElement>(
            'button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
          )];
          if (focusable.length === 0) return;
          const first = focusable[0];
          const last = focusable[focusable.length - 1];
          if (e.shiftKey && document.activeElement === first) {
            e.preventDefault();
            last.focus();
          } else if (!e.shiftKey && document.activeElement === last) {
            e.preventDefault();
            first.focus();
          }
        }
      };
      window.addEventListener('keydown', onKey);
      return () => window.removeEventListener('keydown', onKey);
    }
    if (wasFullscreenRef.current) {
      wasFullscreenRef.current = false;
      fullscreenTriggerRef.current?.focus();
    }
  }, [isFullscreen]);

  // Refit terminal when fullscreen or snippet drawer layout changes
  useEffect(() => {
    if (activeTab !== 'pty') return;
    const id = window.requestAnimationFrame(() => fitTerminal());
    return () => window.cancelAnimationFrame(id);
  }, [isFullscreen, snippetsOpen, activeTab, fitTerminal]);

  // Sync font size dynamically with live xterm instance and across tab switches
  useEffect(() => {
    fontSizeRef.current = fontSize;
    const term = termRef.current;
    if (!term) return;
    term.options.fontSize = fontSize;
    fitTerminal();
  }, [fontSize, activeTab, fitTerminal]);

  const closeSocket = useCallback((nextState: PtyConnectionState = 'DISCONNECTED') => {
    const ws = wsRef.current;
    wsRef.current = null;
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
      setPtyState(nextState);
      setConnectedAtMs(null);
    }
  }, []);

  // Initialize and cleanly dispose xterm.js 6.0.0 when PTY tab is active
  useEffect(() => {
    if (activeTab !== 'pty') return;
    const container = containerRef.current;
    if (!container) return;

    const term = new Terminal({
      cursorBlink: true,
      convertEol: false,
      scrollback: 5000,
      fontSize: fontSizeRef.current,
      fontFamily: '"JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, monospace',
      theme: {
        background: '#070b12',
        foreground: '#e2e8f0',
        cursor: '#22d3ee',
        cursorAccent: '#070b12',
        selectionBackground: 'rgba(59, 130, 246, 0.35)',
        black: '#0f172a',
        red: '#fb7185',
        green: '#34d399',
        yellow: '#fbbf24',
        blue: '#60a5fa',
        magenta: '#c084fc',
        cyan: '#22d3ee',
        white: '#e2e8f0',
        brightBlack: '#64748b',
        brightRed: '#fda4af',
        brightGreen: '#6ee7b7',
        brightYellow: '#fde68a',
        brightBlue: '#93c5fd',
        brightMagenta: '#d8b4fe',
        brightCyan: '#67e8f9',
        brightWhite: '#f8fafc',
      },
    });

    const fitAddon = new FitAddon();
    const webLinksAddon = new WebLinksAddon();
    term.loadAddon(fitAddon);
    term.loadAddon(webLinksAddon);
    term.open(container);

    termRef.current = term;
    fitRef.current = fitAddon;

    term.writeln(`\x1b[1;36mSparkVE-HyperVisor ${APP_VERSION_LABEL} — Sandboxed sparkve PTY\x1b[0m`);
    term.writeln('\x1b[90mClick "Connect" to request a single-use ticket (POST /api/terminal/ticket).\x1b[0m');
    term.writeln('\x1b[90mSuperAdmin only · Unprivileged sparkve service PTY (not a root host shell).\x1b[0m\r\n');

    const dataSub: IDisposable = term.onData((data) => {
      const ws = wsRef.current;
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(data);
      }
    });

    const resizeSub: IDisposable = term.onResize(({ cols, rows }) => {
      if (mountedRef.current) setDims({ cols, rows });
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
          } catch {
            // Skip fit when container is detached
          }
        }
      });
    };

    const observer = new ResizeObserver(() => {
      scheduleFit();
    });
    observer.observe(container);
    scheduleFit();

    return () => {
      connectSeqRef.current += 1;
      if (rafId) window.cancelAnimationFrame(rafId);
      observer.disconnect();
      dataSub.dispose();
      resizeSub.dispose();
      closeSocket('DISCONNECTED');
      term.dispose();
      termRef.current = null;
      fitRef.current = null;
    };
  }, [activeTab, closeSocket, sendResize]);

  const handleConnect = async () => {
    const term = termRef.current;
    const seq = ++connectSeqRef.current;
    closeSocket('DISCONNECTED');
    setPtyState('CONNECTING');
    setPtyNotice('');

    if (term) {
      term.writeln('\x1b[33m[*] Requesting single-use PTY ticket…\x1b[0m');
    }

    try {
      const ticketRes = await apiFetch<TicketResponse>('/api/terminal/ticket', {
        method: 'POST',
      });
      if (!mountedRef.current || connectSeqRef.current !== seq) return;
      const ticket = typeof ticketRes.ticket === 'string' ? ticketRes.ticket.trim() : '';
      if (!ticket) {
        throw new Error(ticketRes.reason ?? 'Server did not issue an interactive PTY ticket (503).');
      }

      const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
      const wsUrl = `${proto}//${window.location.host}/api/terminal/ws?ticket=${encodeURIComponent(ticket)}`;
      const ws = new WebSocket(wsUrl);
      ws.binaryType = 'arraybuffer';
      wsRef.current = ws;

      ws.onopen = () => {
        if (!mountedRef.current || wsRef.current !== ws || connectSeqRef.current !== seq) return;
        setPtyState('CONNECTED');
        setConnectedAtMs(Date.now());
        setPtyNotice('');
        termRef.current?.writeln('\x1b[32m[+] WebSocket PTY connected.\x1b[0m');
        termRef.current?.focus();
        fitTerminal();
      };

      ws.onmessage = (event: MessageEvent<unknown>) => {
        if (!mountedRef.current || wsRef.current !== ws) return;
        const activeTerm = termRef.current;
        if (!activeTerm) return;
        if (typeof event.data === 'string') {
          activeTerm.write(event.data);
        } else if (event.data instanceof ArrayBuffer) {
          activeTerm.write(new Uint8Array(event.data));
        }
      };

      ws.onerror = () => {
        if (!mountedRef.current || wsRef.current !== ws) return;
        const msg = 'PTY WebSocket error: backend rejected upgrade or dropped connection.';
        setPtyNotice(msg);
        termRef.current?.writeln(`\r\n\x1b[31m[!] ${stripControlSequences(msg)}\x1b[0m`);
        setPtyState('UNAVAILABLE');
        setConnectedAtMs(null);
      };

      ws.onclose = (ev: CloseEvent) => {
        if (!mountedRef.current || wsRef.current !== ws) return;
        wsRef.current = null;
        setConnectedAtMs(null);
        const safeReason = ev.reason ? ` (${stripControlSequences(ev.reason)})` : '';
        if (ev.code !== 1000 && ev.code !== 1005) {
          setPtyNotice(`PTY connection closed (code ${ev.code})${safeReason}.`);
          termRef.current?.writeln(`\r\n\x1b[33m[-] Session closed: code ${ev.code}${safeReason}\x1b[0m`);
          setPtyState('UNAVAILABLE');
        } else {
          termRef.current?.writeln(`\r\n\x1b[90m[-] Session disconnected${safeReason}.\x1b[0m`);
          setPtyState('DISCONNECTED');
        }
      };
    } catch (err) {
      if (!mountedRef.current || connectSeqRef.current !== seq) return;
      const msg = describeTicketError(err);
      setPtyNotice(msg);
      setPtyState('UNAVAILABLE');
      setConnectedAtMs(null);
      termRef.current?.writeln(`\x1b[31m[!] ${stripControlSequences(msg)}\x1b[0m`);
    }
  };

  const handleDisconnect = () => {
    connectSeqRef.current += 1;
    closeSocket('DISCONNECTED');
    termRef.current?.writeln('\r\n\x1b[90m[*] Disconnected by operator.\x1b[0m');
  };

  const handleClearPty = () => {
    termRef.current?.clear();
  };

  const handleCopyTerminal = async () => {
    const term = termRef.current;
    if (!term) return;
    const text = readTerminalBufferText(term, true);
    if (!text) {
      showToast('Terminal buffer is empty.');
      return;
    }
    try {
      if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
        await navigator.clipboard.writeText(text);
        showToast(term.hasSelection() ? 'Selection copied.' : 'Terminal buffer copied.');
      } else {
        showToast('Clipboard API unavailable in this browser context.');
      }
    } catch {
      showToast('Clipboard copy blocked by browser permissions.');
    }
  };

  const handlePasteClipboard = async () => {
    const ws = wsRef.current;
    if (!ws || ws.readyState !== WebSocket.OPEN) {
      showToast('Connect PTY session before pasting.');
      return;
    }
    try {
      if (!navigator.clipboard || typeof navigator.clipboard.readText !== 'function') {
        showToast('Clipboard paste unavailable — use Ctrl+Shift+V / Cmd+V.');
        return;
      }
      const raw = await navigator.clipboard.readText();
      const safe = sanitizeClipboardPaste(raw);
      if (!safe) {
        showToast('Clipboard is empty.');
        return;
      }
      ws.send(safe);
      termRef.current?.focus();
      showToast('Pasted from clipboard.');
    } catch {
      showToast('Clipboard read denied — use Ctrl+Shift+V / Cmd+V directly.');
    }
  };

  const handleDownloadTranscript = () => {
    const term = termRef.current;
    if (!term) return;
    const raw = readTerminalBufferText(term, false);
    const sanitized = sanitizeTranscript(raw);
    const blob = new Blob([`${sanitized}\n`], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const stamp = new Date().toISOString().replaceAll(':', '-').slice(0, 19);
    const link = document.createElement('a');
    link.href = url;
    link.download = `sparkve-terminal-transcript-${stamp}.txt`;
    document.body.appendChild(link);
    link.click();
    link.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
    showToast('Transcript downloaded.');
  };

  const sendSnippetToPty = useCallback(
    (snippet: TerminalSnippet, execute: boolean) => {
      const ws = wsRef.current;
      if (!ws || ws.readyState !== WebSocket.OPEN) {
        setSnippetNotice({
          ok: false,
          message: 'Connect an active PTY session before inserting or running snippets.',
        });
        return;
      }
      ws.send(execute ? `${snippet.command}\r` : snippet.command);
      termRef.current?.focus();
      setConfirmRunId(null);
      setSnippetNotice({
        ok: true,
        message: execute
          ? `Executed snippet "${snippet.title}".`
          : `Inserted "${snippet.title}" (press Enter to run).`,
      });
    },
    [],
  );

  const allSnippets = useMemo(() => getAllSnippets(customSnippets), [customSnippets]);
  const filteredSnippets = useMemo(() => {
    const q = snippetQuery.trim().toLowerCase();
    return allSnippets.filter((s) => {
      if (snippetCategory !== 'All' && s.category !== snippetCategory) return false;
      if (!q) return true;
      return (
        s.title.toLowerCase().includes(q) ||
        s.command.toLowerCase().includes(q) ||
        s.category.toLowerCase().includes(q) ||
        (s.description?.toLowerCase().includes(q) ?? false)
      );
    });
  }, [allSnippets, snippetQuery, snippetCategory]);

  const openNewSnippetForm = () => {
    setEditingId(null);
    setDraftTitle('');
    setDraftCommand('');
    setDraftCategory('System & Kernel');
    setDraftDescription('');
    setDraftRisk('read-only');
    setEditorOpen(true);
    setSnippetNotice(null);
  };

  const openEditSnippetForm = (snippet: TerminalSnippet) => {
    setEditingId(snippet.id);
    setDraftTitle(snippet.title);
    setDraftCommand(snippet.command);
    setDraftCategory(snippet.category);
    setDraftDescription(snippet.description ?? '');
    setDraftRisk(snippet.risk);
    setEditorOpen(true);
    setSnippetNotice(null);
  };

  const handleSaveSnippet = (e: FormEvent) => {
    e.preventDefault();
    const draft: SnippetDraft = {
      title: draftTitle,
      command: draftCommand,
      category: draftCategory,
      description: draftDescription,
      risk: draftRisk,
    };
    const res = editingId
      ? updateCustomSnippet(customSnippets, editingId, draft)
      : addCustomSnippet(customSnippets, draft);
    if (!res.ok) {
      setSnippetNotice({ ok: false, message: res.error });
      return;
    }
    setCustomSnippets(res.snippets);
    setEditorOpen(false);
    setEditingId(null);
    setSnippetNotice({
      ok: true,
      message: editingId ? 'Updated custom snippet.' : 'Saved new custom snippet.',
    });
  };

  const handleDeleteSnippet = (id: string) => {
    setCustomSnippets(deleteCustomSnippet(customSnippets, id));
    setConfirmDeleteId(null);
    setSnippetNotice({ ok: true, message: 'Deleted custom snippet.' });
  };

  const handleExportSnippets = () => {
    const includeBuiltIn = customSnippets.length === 0;
    const json = exportSnippetsJson(customSnippets, includeBuiltIn);
    const blob = new Blob([json], { type: 'application/json;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = 'sparkve-terminal-snippets.json';
    document.body.appendChild(link);
    link.click();
    link.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
    setSnippetNotice({
      ok: true,
      message: includeBuiltIn
        ? 'Exported built-in snippets catalog to JSON.'
        : `Exported ${customSnippets.length} custom snippet(s) to JSON.`,
    });
  };

  const handleImportSnippets = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    if (file.size > 256 * 1024) {
      setSnippetNotice({ ok: false, message: 'Import file exceeds 256 KB limit.' });
      return;
    }
    try {
      const text = await file.text();
      const res = importSnippetsJson(customSnippets, text);
      if (!res.ok) {
        setSnippetNotice({ ok: false, message: res.error });
        return;
      }
      setCustomSnippets(res.snippets);
      setSnippetNotice({
        ok: true,
        message: `Imported ${res.addedCount} snippet(s)${res.skippedCount > 0 ? ` (${res.skippedCount} skipped)` : ''}.`,
      });
    } catch {
      setSnippetNotice({ ok: false, message: 'Unable to read import file.' });
    }
  };

  const handleResetDefaults = () => {
    setCustomSnippets(resetCustomSnippets());
    setConfirmReset(false);
    setEditorOpen(false);
    setEditingId(null);
    setSnippetNotice({ ok: true, message: 'Custom snippets cleared; restored built-in defaults.' });
  };

  const runDiagnostic = async (commandId: string) => {
    setRunningId(commandId);
    setDiagError('');
    try {
      const res = await apiFetch<TerminalDiagnosticResult>('/api/terminal/run-diagnostic', {
        method: 'POST',
        body: JSON.stringify({ commandId }),
      });
      if (!mountedRef.current) return;
      setHistory((prev) => [...prev, res]);
    } catch (err) {
      if (!mountedRef.current) return;
      setDiagError(err instanceof Error ? err.message : 'Diagnostic failed.');
    } finally {
      if (mountedRef.current) setRunningId(null);
    }
  };

  return (
    <div className="space-y-5 min-w-0">
      <RibbonBanner
        title="Terminal & Diagnostic Console"
        subtitle="Sandboxed sparkve PTY over xterm.js 6.0.0 WebSocket (SuperAdmin, non-root service shell) with curated hypervisor snippets and allowlisted read-only host diagnostic probes."
        ribbon={activeTab === 'pty' ? 'PTY WS' : 'READ-ONLY'}
        tone={activeTab === 'pty' ? 'cyan' : 'slate'}
        icon={<i className="fa-solid fa-terminal text-base" aria-hidden="true" />}
        actions={
          activeTab === 'pty' ? (
            <span
              className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full border text-[11px] font-mono font-semibold ${STATUS_BADGE_CLASSES[ptyState]}`}
            >
              <span className={`w-2 h-2 rounded-full ${STATUS_DOT_CLASSES[ptyState]}`} aria-hidden="true" />
              {ptyState}
            </span>
          ) : (
            <button
              type="button"
              onClick={() => setHistory([])}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 whitespace-nowrap shrink-0 cursor-pointer"
            >
              <i className="fa-solid fa-trash-can text-xs" aria-hidden="true" />
              Clear Output
            </button>
          )
        }
      />

      <div
        role="tablist"
        aria-label="Console modes"
        onKeyDown={(e) => handleTabListKeyDown(e, TERMINAL_TABS, activeTab, setActiveTab)}
        className="inline-flex flex-wrap items-center gap-1 p-1 rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] max-w-full"
      >
        <button
          id="tab-pty"
          type="button"
          role="tab"
          tabIndex={activeTab === 'pty' ? 0 : -1}
          aria-controls="panel-pty"
          aria-selected={activeTab === 'pty'}
          onClick={() => setActiveTab('pty')}
          className={`inline-flex items-center gap-2 px-3 py-1.5 text-xs font-semibold rounded-lg transition-all cursor-pointer min-w-0 ${
            activeTab === 'pty'
              ? 'bg-gradient-to-r from-indigo-600 via-blue-600 to-cyan-600 text-white shadow-xs'
              : 'text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800'
          }`}
        >
          <i className="fa-solid fa-terminal text-xs shrink-0" aria-hidden="true" />
          <span className="break-words text-left">Sandboxed sparkve PTY (SuperAdmin)</span>
        </button>
        <button
          id="tab-diagnostics"
          type="button"
          role="tab"
          tabIndex={activeTab === 'diagnostics' ? 0 : -1}
          aria-controls="panel-diagnostics"
          aria-selected={activeTab === 'diagnostics'}
          onClick={() => setActiveTab('diagnostics')}
          className={`inline-flex items-center gap-2 px-3 py-1.5 text-xs font-semibold rounded-lg transition-all cursor-pointer min-w-0 ${
            activeTab === 'diagnostics'
              ? 'bg-gradient-to-r from-slate-700 to-slate-600 text-white shadow-xs'
              : 'text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800'
          }`}
        >
          <i className="fa-solid fa-shield-halved text-xs shrink-0" aria-hidden="true" />
          <span className="break-words text-left">Read-Only Diagnostic Probes</span>
        </button>
      </div>

      {activeTab === 'pty' ? (
        <section id="panel-pty" role="tabpanel" aria-labelledby="tab-pty" className="space-y-3 min-w-0">
          {ptyNotice && (
            <div
              role="alert"
              className="flex items-start gap-2.5 px-4 py-3 rounded-xl border border-amber-300/80 dark:border-amber-600/40 bg-amber-50/80 dark:bg-amber-950/30 text-xs text-amber-900 dark:text-amber-200 break-words"
            >
              <i className="fa-solid fa-triangle-exclamation mt-0.5 shrink-0" aria-hidden="true" />
              <div className="min-w-0 break-words">{ptyNotice}</div>
            </div>
          )}

          {status && !status.interactivePtyAvailable && !ptyNotice && (
            <div className="flex items-start gap-2.5 px-4 py-3 rounded-xl border border-slate-200 dark:border-slate-700 bg-slate-100/80 dark:bg-slate-900/60 text-xs text-slate-700 dark:text-slate-300 break-words">
              <i className="fa-solid fa-lock text-amber-600 dark:text-amber-400 mt-0.5 shrink-0" aria-hidden="true" />
              <div className="min-w-0 break-words">
                Host reported <span className="font-mono">interactivePtyAvailable: false</span>. Clicking Connect still verifies{' '}
                <span className="font-mono">POST /api/terminal/ticket</span> directly; no shell is ever simulated.
              </div>
            </div>
          )}

          <div
            ref={fullscreenDialogRef}
            role={isFullscreen ? 'dialog' : undefined}
            aria-modal={isFullscreen ? true : undefined}
            aria-label={isFullscreen ? 'Fullscreen terminal console' : undefined}
            className={
              isFullscreen
                ? 'fixed inset-0 z-50 bg-[#05080d] p-2 sm:p-3 flex flex-col min-w-0'
                : `grid gap-3 min-w-0 ${snippetsOpen ? 'grid-cols-1 xl:grid-cols-[minmax(0,1fr)_360px]' : 'grid-cols-1'}`
            }
          >
            <div
              className={`rounded-xl border border-slate-800 bg-[#070b12] overflow-hidden shadow-lg min-w-0 flex flex-col ${isFullscreen ? 'flex-1' : ''}`}
            >
              <div className="px-2.5 sm:px-3.5 py-2 bg-gradient-to-r from-slate-900 via-[#0f172a] to-slate-900 border-b border-slate-800 flex flex-wrap items-center justify-between gap-2 min-w-0">
                <div className="flex flex-wrap items-center gap-1.5 min-w-0">
                  <span className="inline-flex items-center gap-1.5 text-[11px] font-mono text-cyan-300 whitespace-nowrap">
                    <img src="/sparkve-emblem-dark.png" alt="" width={512} height={220} draggable={false} className="h-3.5 w-auto shrink-0 object-contain select-none" />
                    xterm.js 6.0.0
                  </span>
                  {dims && (
                    <span className="px-1.5 py-0.5 rounded bg-slate-800 text-[10px] font-mono text-slate-300 tabular-nums whitespace-nowrap">
                      {dims.cols}×{dims.rows}
                    </span>
                  )}
                  {ptyState === 'CONNECTED' && (
                    <span
                      aria-label="Session elapsed time"
                      className="px-1.5 py-0.5 rounded bg-emerald-950/70 border border-emerald-500/35 text-[10px] font-mono text-emerald-300 tabular-nums whitespace-nowrap"
                    >
                      <i className="fa-regular fa-clock mr-1 text-[9px]" aria-hidden="true" />
                      {formatElapsed(elapsedSec)}
                    </span>
                  )}
                  <span
                    className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-full border text-[10px] font-mono font-semibold whitespace-nowrap ${STATUS_BADGE_CLASSES[ptyState]}`}
                  >
                    <span className={`w-1.5 h-1.5 rounded-full ${STATUS_DOT_CLASSES[ptyState]}`} aria-hidden="true" />
                    {ptyState}
                  </span>
                  {actionToast && (
                    <span role="status" className="text-[10px] font-mono text-cyan-200 break-words">
                      {actionToast}
                    </span>
                  )}
                </div>

                <div className="flex flex-wrap items-center gap-1 min-w-0">
                  {ptyState === 'DISCONNECTED' || ptyState === 'UNAVAILABLE' ? (
                    <button
                      type="button"
                      onClick={() => void handleConnect()}
                      className="inline-flex items-center gap-1 px-2 py-1 text-[11px] font-semibold rounded-md bg-gradient-to-r from-emerald-600 to-teal-600 hover:from-emerald-500 hover:to-teal-500 text-white cursor-pointer whitespace-nowrap"
                    >
                      <i className={`fa-solid ${ptyState === 'UNAVAILABLE' ? 'fa-rotate-right' : 'fa-plug'} text-[10px]`} aria-hidden="true" />
                      {ptyState === 'UNAVAILABLE' ? 'Reconnect' : 'Connect'}
                    </button>
                  ) : (
                    <button
                      type="button"
                      onClick={handleDisconnect}
                      className="inline-flex items-center gap-1 px-2 py-1 text-[11px] font-medium rounded-md border border-rose-500/50 bg-rose-950/40 text-rose-200 hover:bg-rose-900/50 cursor-pointer whitespace-nowrap"
                    >
                      <i className="fa-solid fa-power-off text-[10px]" aria-hidden="true" />
                      Disconnect
                    </button>
                  )}

                  <div className="inline-flex items-center rounded-md border border-slate-700 bg-slate-800/80 overflow-hidden" role="group" aria-label="Terminal font size">
                    <button
                      type="button"
                      onClick={() => setFontSize((s) => Math.max(MIN_FONT_SIZE, s - 1))}
                      disabled={fontSize <= MIN_FONT_SIZE}
                      aria-label="Decrease font size"
                      className="px-1.5 py-1 text-[11px] font-mono text-slate-200 hover:bg-slate-700 disabled:opacity-35 cursor-pointer"
                    >
                      A-
                    </button>
                    <span className="px-1 text-[10px] font-mono text-slate-300 tabular-nums border-x border-slate-700">
                      {fontSize}
                    </span>
                    <button
                      type="button"
                      onClick={() => setFontSize((s) => Math.min(MAX_FONT_SIZE, s + 1))}
                      disabled={fontSize >= MAX_FONT_SIZE}
                      aria-label="Increase font size"
                      className="px-1.5 py-1 text-[11px] font-mono text-slate-200 hover:bg-slate-700 disabled:opacity-35 cursor-pointer"
                    >
                      A+
                    </button>
                  </div>

                  <button
                    type="button"
                    onClick={() => void handleCopyTerminal()}
                    title="Copy selection or full terminal buffer"
                    aria-label="Copy selection or all"
                    className="inline-flex items-center gap-1 px-2 py-1 text-[11px] font-medium rounded-md border border-slate-700 bg-slate-800/80 text-slate-200 hover:bg-slate-700 cursor-pointer whitespace-nowrap"
                  >
                    <i className="fa-regular fa-copy text-[10px]" aria-hidden="true" />
                    <span className="hidden sm:inline">Copy</span>
                  </button>
                  <button
                    type="button"
                    onClick={() => void handlePasteClipboard()}
                    title="Paste from clipboard"
                    aria-label="Paste from clipboard"
                    className="inline-flex items-center gap-1 px-2 py-1 text-[11px] font-medium rounded-md border border-slate-700 bg-slate-800/80 text-slate-200 hover:bg-slate-700 cursor-pointer whitespace-nowrap"
                  >
                    <i className="fa-regular fa-clipboard text-[10px]" aria-hidden="true" />
                    <span className="hidden sm:inline">Paste</span>
                  </button>
                  <button
                    type="button"
                    onClick={handleDownloadTranscript}
                    title="Download sanitized .txt transcript"
                    aria-label="Download transcript"
                    className="inline-flex items-center gap-1 px-2 py-1 text-[11px] font-medium rounded-md border border-slate-700 bg-slate-800/80 text-slate-200 hover:bg-slate-700 cursor-pointer whitespace-nowrap"
                  >
                    <i className="fa-solid fa-download text-[10px]" aria-hidden="true" />
                    <span className="hidden md:inline">Log</span>
                  </button>
                  <button
                    type="button"
                    onClick={handleClearPty}
                    aria-label="Clear terminal"
                    className="inline-flex items-center gap-1 px-2 py-1 text-[11px] font-medium rounded-md border border-slate-700 bg-slate-800/80 text-slate-200 hover:bg-slate-700 cursor-pointer whitespace-nowrap"
                  >
                    <i className="fa-solid fa-trash-can text-[10px]" aria-hidden="true" />
                  </button>
                  <button
                    type="button"
                    onClick={fitTerminal}
                    aria-label="Fit terminal dimensions"
                    title="Fit to container"
                    className="inline-flex items-center gap-1 px-2 py-1 text-[11px] font-medium rounded-md border border-cyan-500/40 bg-cyan-950/40 text-cyan-200 hover:bg-cyan-900/50 cursor-pointer whitespace-nowrap"
                  >
                    <i className="fa-solid fa-up-right-and-down-left-from-center text-[10px]" aria-hidden="true" />
                  </button>
                  <button
                    ref={fullscreenTriggerRef}
                    type="button"
                    onClick={() => setIsFullscreen((prev) => !prev)}
                    aria-label={isFullscreen ? 'Exit fullscreen' : 'Toggle fullscreen'}
                    title={isFullscreen ? 'Exit fullscreen (Esc)' : 'Fullscreen'}
                    className="inline-flex items-center gap-1 px-2 py-1 text-[11px] font-medium rounded-md border border-indigo-500/40 bg-indigo-950/40 text-indigo-200 hover:bg-indigo-900/50 cursor-pointer whitespace-nowrap"
                  >
                    <i className={`fa-solid ${isFullscreen ? 'fa-compress' : 'fa-expand'} text-[10px]`} aria-hidden="true" />
                  </button>
                  {!isFullscreen && (
                    <button
                      type="button"
                      onClick={() => setSnippetsOpen((prev) => !prev)}
                      aria-expanded={snippetsOpen}
                      className={`inline-flex items-center gap-1 px-2 py-1 text-[11px] font-semibold rounded-md border cursor-pointer whitespace-nowrap ${
                        snippetsOpen
                          ? 'border-cyan-400/70 bg-cyan-500/20 text-cyan-100'
                          : 'border-slate-700 bg-slate-800/80 text-slate-200 hover:bg-slate-700'
                      }`}
                    >
                      <i className="fa-solid fa-book-bookmark text-[10px]" aria-hidden="true" />
                      Snippets ({allSnippets.length})
                    </button>
                  )}
                </div>
              </div>

              <div
                ref={containerRef}
                className={`sparkve-xterm-host w-full min-w-0 overflow-hidden bg-[#070b12] ${
                  isFullscreen ? 'flex-1 min-h-0' : 'h-[clamp(240px,55dvh,540px)]'
                }`}
                aria-label="Sandboxed sparkve PTY terminal viewport"
              />
            </div>

            {!isFullscreen && snippetsOpen && (
              <aside
                aria-label="Terminal command snippets library"
                className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] flex flex-col min-w-0 max-h-[600px] overflow-hidden shadow-sm"
              >
                <div className="px-3.5 py-2.5 border-b border-slate-200 dark:border-slate-800 flex flex-wrap items-center justify-between gap-2 min-w-0">
                  <div className="min-w-0">
                    <h2 className="text-xs font-bold text-slate-900 dark:text-slate-100">
                      Command Snippets ({filteredSnippets.length}/{allSnippets.length})
                    </h2>
                    <p className="text-[10px] text-slate-500 dark:text-slate-400">
                      Custom entries stored in browser localStorage
                    </p>
                  </div>
                  <div className="flex flex-wrap items-center gap-1">
                    <button
                      type="button"
                      onClick={openNewSnippetForm}
                      className="inline-flex items-center gap-1 px-2 py-1 text-[11px] font-semibold rounded-md bg-blue-600 text-white hover:bg-blue-700 cursor-pointer whitespace-nowrap"
                    >
                      <i className="fa-solid fa-plus text-[10px]" aria-hidden="true" />
                      New
                    </button>
                    <button
                      type="button"
                      onClick={handleExportSnippets}
                      title="Export JSON"
                      aria-label="Export snippets JSON"
                      className="px-2 py-1 text-[11px] rounded-md border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 cursor-pointer"
                    >
                      <i className="fa-solid fa-file-export text-[10px]" aria-hidden="true" />
                    </button>
                    <button
                      type="button"
                      onClick={() => importInputRef.current?.click()}
                      title="Import JSON"
                      aria-label="Import snippets JSON"
                      className="px-2 py-1 text-[11px] rounded-md border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 cursor-pointer"
                    >
                      <i className="fa-solid fa-file-import text-[10px]" aria-hidden="true" />
                    </button>
                    <input
                      ref={importInputRef}
                      type="file"
                      accept="application/json,.json"
                      onChange={(e) => void handleImportSnippets(e)}
                      className="hidden"
                      aria-hidden="true"
                    />
                  </div>
                </div>

                <div className="p-3 space-y-2 border-b border-slate-200 dark:border-slate-800 min-w-0">
                  <input
                    type="search"
                    value={snippetQuery}
                    onChange={(e) => setSnippetQuery(e.target.value)}
                    placeholder="Search title, command, category…"
                    aria-label="Search terminal snippets"
                    className="w-full min-w-0 px-2.5 py-1.5 text-xs rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                  />
                  <div className="flex flex-wrap gap-1">
                    {(['All', ...SNIPPET_CATEGORIES] as const).map((cat) => (
                      <button
                        key={cat}
                        type="button"
                        onClick={() => setSnippetCategory(cat)}
                        className={`min-h-6 px-2.5 py-1 text-[10px] font-medium rounded-full border cursor-pointer whitespace-nowrap ${
                          snippetCategory === cat
                            ? 'border-cyan-500 bg-cyan-500/15 text-cyan-700 dark:text-cyan-300'
                            : 'border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-400 hover:bg-slate-100 dark:hover:bg-slate-800'
                        }`}
                      >
                        {cat}
                      </button>
                    ))}
                  </div>
                  <div className="flex items-center justify-between gap-2 text-[10px]">
                    <span className="text-slate-500 dark:text-slate-400">
                      {customSnippets.length} custom
                    </span>
                    {confirmReset ? (
                      <span className="inline-flex items-center gap-1">
                        <button
                          type="button"
                          onClick={handleResetDefaults}
                          className="px-1.5 py-0.5 rounded bg-rose-600 text-white font-semibold cursor-pointer"
                        >
                          Confirm Reset
                        </button>
                        <button
                          type="button"
                          onClick={() => setConfirmReset(false)}
                          className="px-1.5 py-0.5 rounded border border-slate-300 dark:border-slate-700 cursor-pointer"
                        >
                          Cancel
                        </button>
                      </span>
                    ) : (
                      <button
                        type="button"
                        disabled={customSnippets.length === 0}
                        onClick={() => setConfirmReset(true)}
                        className="min-h-6 px-1.5 py-1 text-slate-500 dark:text-slate-400 hover:text-rose-600 dark:hover:text-rose-400 disabled:opacity-35 cursor-pointer"
                      >
                        Reset Defaults
                      </button>
                    )}
                  </div>
                  {snippetNotice && (
                    <p
                      role={snippetNotice.ok ? 'status' : 'alert'}
                      className={`text-[11px] break-words ${
                        snippetNotice.ok
                          ? 'text-emerald-700 dark:text-emerald-300'
                          : 'text-rose-700 dark:text-rose-300'
                      }`}
                    >
                      {snippetNotice.message}
                    </p>
                  )}
                </div>

                {editorOpen && (
                  <form
                    onSubmit={handleSaveSnippet}
                    className="p-3 border-b border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-[#0B1016] space-y-2 min-w-0"
                  >
                    <div className="text-[11px] font-semibold text-slate-900 dark:text-slate-100">
                      {editingId ? 'Edit Custom Snippet' : 'New Custom Snippet'}
                    </div>
                    <input
                      type="text"
                      required
                      maxLength={80}
                      value={draftTitle}
                      onChange={(e) => setDraftTitle(e.target.value)}
                      placeholder="Snippet title"
                      aria-label="Snippet title"
                      className="w-full min-w-0 px-2.5 py-1.5 text-xs rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922]"
                    />
                    <input
                      type="text"
                      required
                      maxLength={1024}
                      value={draftCommand}
                      onChange={(e) => setDraftCommand(e.target.value)}
                      placeholder="Command (single line)"
                      aria-label="Snippet command"
                      className="w-full min-w-0 px-2.5 py-1.5 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922]"
                    />
                    <div className="grid grid-cols-2 gap-1.5 min-w-0">
                      <select
                        value={draftCategory}
                        onChange={(e) => setDraftCategory(e.target.value as TerminalSnippetCategory)}
                        aria-label="Snippet category"
                        className="w-full min-w-0 px-2 py-1 text-[11px] rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922]"
                      >
                        {SNIPPET_CATEGORIES.map((cat) => (
                          <option key={cat} value={cat}>
                            {cat}
                          </option>
                        ))}
                      </select>
                      <select
                        value={draftRisk}
                        onChange={(e) => setDraftRisk(e.target.value as TerminalSnippetRisk)}
                        aria-label="Snippet risk level"
                        className="w-full min-w-0 px-2 py-1 text-[11px] rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922]"
                      >
                        <option value="read-only">read-only</option>
                        <option value="mutating">mutating</option>
                      </select>
                    </div>
                    <input
                      type="text"
                      maxLength={240}
                      value={draftDescription}
                      onChange={(e) => setDraftDescription(e.target.value)}
                      placeholder="Optional description"
                      aria-label="Snippet description"
                      className="w-full min-w-0 px-2.5 py-1 text-[11px] rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922]"
                    />
                    <div className="flex items-center justify-end gap-1.5">
                      <button
                        type="button"
                        onClick={() => {
                          setEditorOpen(false);
                          setEditingId(null);
                        }}
                        className="px-2.5 py-1 text-[11px] rounded border border-slate-300 dark:border-slate-700 cursor-pointer"
                      >
                        Cancel
                      </button>
                      <button
                        type="submit"
                        className="px-2.5 py-1 text-[11px] font-semibold rounded bg-blue-600 text-white hover:bg-blue-700 cursor-pointer"
                      >
                        {editingId ? 'Update' : 'Save'}
                      </button>
                    </div>
                  </form>
                )}

                <div className="flex-1 overflow-y-auto divide-y divide-slate-200 dark:divide-slate-800/80 min-w-0">
                  {filteredSnippets.length === 0 ? (
                    <div className="px-4 py-8 text-center text-xs text-slate-500 dark:text-slate-400">
                      No snippets match your search.
                    </div>
                  ) : (
                    filteredSnippets.map((snippet) => (
                      <div key={snippet.id} className="p-3 space-y-1.5 min-w-0">
                        <div className="flex flex-wrap items-center justify-between gap-1.5 min-w-0">
                          <span className="text-xs font-semibold text-slate-900 dark:text-slate-100 break-words min-w-0">
                            {snippet.title}
                          </span>
                          <div className="flex items-center gap-1 shrink-0">
                            {!snippet.builtIn && (
                              <span className="px-1.5 py-0.5 rounded text-[9px] font-mono bg-indigo-500/15 text-indigo-700 dark:text-indigo-300 border border-indigo-500/25">
                                custom
                              </span>
                            )}
                            <span
                              className={`px-1.5 py-0.5 rounded text-[9px] font-mono font-semibold border ${
                                snippet.risk === 'mutating'
                                  ? 'bg-amber-500/15 text-amber-800 dark:text-amber-300 border-amber-500/35'
                                  : 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 border-emerald-500/30'
                              }`}
                            >
                              {snippet.risk}
                            </span>
                          </div>
                        </div>

                        <code className="block px-2 py-1 rounded bg-slate-100 dark:bg-[#070b12] text-[10px] font-mono text-slate-800 dark:text-cyan-200 break-all">
                          {snippet.command}
                        </code>

                        {snippet.description && (
                          <p className="text-[10px] text-slate-500 dark:text-slate-400 break-words">
                            {snippet.description}
                          </p>
                        )}

                        <div className="flex flex-wrap items-center justify-between gap-1.5 pt-0.5">
                          <div className="flex flex-wrap items-center gap-1">
                            <button
                              type="button"
                              aria-label={`Insert snippet ${snippet.title}`}
                              onClick={() => sendSnippetToPty(snippet, false)}
                              className="min-h-6 px-2 py-0.5 text-[10px] font-medium rounded border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 cursor-pointer"
                            >
                              Insert
                            </button>
                            {confirmRunId === snippet.id ? (
                              <>
                                <button
                                  type="button"
                                  aria-label={`Confirm run snippet ${snippet.title}`}
                                  onClick={() => sendSnippetToPty(snippet, true)}
                                  className="px-2 py-0.5 text-[10px] font-semibold rounded bg-amber-600 text-white hover:bg-amber-700 cursor-pointer"
                                >
                                  Confirm Run
                                </button>
                                <button
                                  type="button"
                                  onClick={() => setConfirmRunId(null)}
                                  className="px-2 py-0.5 text-[10px] rounded border border-slate-300 dark:border-slate-700 cursor-pointer"
                                >
                                  Cancel
                                </button>
                              </>
                            ) : (
                              <button
                                type="button"
                                aria-label={`Run snippet ${snippet.title}`}
                                onClick={() => {
                                  if (snippet.risk === 'mutating') {
                                    setConfirmRunId(snippet.id);
                                  } else {
                                    sendSnippetToPty(snippet, true);
                                  }
                                }}
                                className={`min-h-6 px-2 py-0.5 text-[10px] font-semibold rounded cursor-pointer ${
                                  snippet.risk === 'mutating'
                                    ? 'bg-amber-500/20 text-amber-800 dark:text-amber-300 border border-amber-500/40 hover:bg-amber-500/30'
                                    : 'bg-emerald-600 text-white hover:bg-emerald-700'
                                }`}
                              >
                                Run
                              </button>
                            )}
                          </div>

                          {!snippet.builtIn && (
                            <div className="flex items-center gap-1">
                              <button
                                type="button"
                                onClick={() => openEditSnippetForm(snippet)}
                                aria-label={`Edit snippet ${snippet.title}`}
                                className="min-h-6 px-1.5 py-0.5 text-[10px] rounded text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800 cursor-pointer"
                              >
                                Edit
                              </button>
                              {confirmDeleteId === snippet.id ? (
                                <>
                                  <button
                                    type="button"
                                    onClick={() => handleDeleteSnippet(snippet.id)}
                                    className="px-1.5 py-0.5 text-[10px] font-semibold rounded bg-rose-600 text-white cursor-pointer"
                                  >
                                    Delete?
                                  </button>
                                  <button
                                    type="button"
                                    onClick={() => setConfirmDeleteId(null)}
                                    className="px-1.5 py-0.5 text-[10px] rounded border border-slate-300 dark:border-slate-700 cursor-pointer"
                                  >
                                    No
                                  </button>
                                </>
                              ) : (
                                <button
                                  type="button"
                                  onClick={() => setConfirmDeleteId(snippet.id)}
                                  aria-label={`Delete snippet ${snippet.title}`}
                                  className="min-h-6 px-1.5 py-0.5 text-[10px] rounded text-rose-600 dark:text-rose-400 hover:bg-rose-50 dark:hover:bg-rose-950/40 cursor-pointer"
                                >
                                  Delete
                                </button>
                              )}
                            </div>
                          )}
                        </div>
                      </div>
                    ))
                  )}
                </div>
              </aside>
            )}
          </div>

          <p className="text-[11px] text-slate-600 dark:text-slate-400 break-words">
            Tickets are fetched on demand via <span className="font-mono">POST /api/terminal/ticket</span> and upgraded over{' '}
            <span className="font-mono">ws(s)://…/api/terminal/ws?ticket=…</span>. Window resize sends{' '}
            <span className="font-mono">{'{"type":"resize","cols","rows"}'}</span>. Web links are activated via{' '}
            <span className="font-mono">@xterm/addon-web-links</span>.
          </p>
        </section>
      ) : (
        <div id="panel-diagnostics" role="tabpanel" aria-labelledby="tab-diagnostics" className="space-y-4 min-w-0">
          <div className="flex items-start gap-3 px-4 py-3 rounded-xl border border-indigo-200 dark:border-indigo-500/30 bg-indigo-50/60 dark:bg-indigo-950/25 text-xs text-slate-700 dark:text-slate-300 break-words">
            <i className="fa-solid fa-lock text-amber-600 dark:text-amber-400 mt-0.5 shrink-0" aria-hidden="true" />
            <div className="min-w-0 break-words">
              <span className="font-semibold">Safe Read-Only Mode:</span>{' '}
              {status?.reason ??
                'Runs only allowlisted collector/OS inspection commands without spawning an arbitrary shell.'}
            </div>
          </div>

          <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-4 sm:p-5 space-y-3 min-w-0">
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
              Allowlisted Read-Only Probes
            </h2>
            <div className="flex flex-wrap gap-2">
              {(status?.allowlistedDiagnostics ?? []).map((cmd) => (
                <button
                  key={cmd.id}
                  type="button"
                  disabled={runningId !== null}
                  onClick={() => void runDiagnostic(cmd.id)}
                  className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 bg-slate-50 dark:bg-[#0B1016] hover:border-cyan-500 hover:text-cyan-700 dark:hover:text-cyan-300 disabled:opacity-45 whitespace-nowrap cursor-pointer"
                >
                  <i className="fa-solid fa-play text-[10px] text-emerald-500" aria-hidden="true" />
                  {cmd.label}
                </button>
              ))}
            </div>
            {diagError && (
              <div
                role="alert"
                className="text-xs text-rose-600 dark:text-rose-400 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded-lg px-3 py-2 break-words"
              >
                {diagError}
              </div>
            )}
          </section>

          <section className="rounded-xl border border-slate-800 bg-[#0A0E14] text-slate-100 p-4 font-mono text-xs min-h-[300px] max-h-[500px] overflow-y-auto space-y-4 min-w-0">
            {history.length === 0 ? (
              <div className="text-slate-500 break-words">
                sparkve-diag@readonly:~$ # Select an allowlisted read-only diagnostic probe above to inspect live host data.
              </div>
            ) : (
              history.map((entry, idx) => (
                <div key={`${entry.commandId}-${idx}`} className="space-y-1 min-w-0">
                  <div className="text-emerald-400 break-words">
                    sparkve-diag@readonly:~$ {entry.commandId}{' '}
                    <span className="text-slate-500">
                      ({entry.label} · {new Date(entry.checkedAt).toLocaleTimeString()})
                    </span>
                  </div>
                  <pre className="whitespace-pre-wrap break-words text-slate-200 leading-relaxed pl-2 border-l border-slate-800">
                    {entry.output}
                  </pre>
                </div>
              ))
            )}
          </section>
        </div>
      )}
    </div>
  );
}
