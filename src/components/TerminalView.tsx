import { useCallback, useEffect, useRef, useState } from 'react';
import { APP_VERSION_LABEL } from '../utils/version';
import { Terminal, type IDisposable } from '@xterm/xterm';
import '@xterm/xterm/css/xterm.css';
import { FitAddon } from '@xterm/addon-fit';
import { WebLinksAddon } from '@xterm/addon-web-links';
import type { TerminalDiagnosticResult } from '../types/sparkve';
import { RibbonBanner } from './RibbonKpiCard';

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
  CONNECTED:
    'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 border-emerald-500/35',
  CONNECTING:
    'bg-amber-500/15 text-amber-800 dark:text-amber-300 border-amber-500/35',
  DISCONNECTED:
    'bg-slate-500/15 text-slate-700 dark:text-slate-300 border-slate-500/30',
  UNAVAILABLE:
    'bg-rose-500/15 text-rose-700 dark:text-rose-300 border-rose-500/35',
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

  const containerRef = useRef<HTMLDivElement | null>(null);
  const termRef = useRef<Terminal | null>(null);
  const fitRef = useRef<FitAddon | null>(null);
  const wsRef = useRef<WebSocket | null>(null);
  const mountedRef = useRef(true);
  const connectSeqRef = useRef(0);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  useEffect(() => {
    let active = true;
    void apiFetch<TerminalStatusResponse>('/api/terminal/status')
      .then((res) => {
        if (!active) return;
        setStatus(res);
        if (!res.interactivePtyAvailable && res.reason) {
          setPtyNotice(res.reason);
        }
      })
      .catch((err) => {
        if (!active) return;
        setDiagError(err instanceof Error ? err.message : 'Unable to query terminal status.');
      });
    return () => {
      active = false;
    };
  }, [apiFetch]);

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
      fontSize: 13,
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
        throw new Error(
          ticketRes.reason ?? 'Server did not issue an interactive PTY ticket (503).',
        );
      }

      const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
      const wsUrl = `${proto}//${window.location.host}/api/terminal/ws?ticket=${encodeURIComponent(ticket)}`;
      const ws = new WebSocket(wsUrl);
      ws.binaryType = 'arraybuffer';
      wsRef.current = ws;

      ws.onopen = () => {
        if (!mountedRef.current || wsRef.current !== ws || connectSeqRef.current !== seq) return;
        setPtyState('CONNECTED');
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
      };

      ws.onclose = (ev: CloseEvent) => {
        if (!mountedRef.current || wsRef.current !== ws) return;
        wsRef.current = null;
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

  const runDiagnostic = async (commandId: string) => {
    setRunningId(commandId);
    setDiagError('');
    try {
      const res = await apiFetch<TerminalDiagnosticResult>('/api/terminal/run-diagnostic', {
        method: 'POST',
        body: JSON.stringify({ commandId }),
      });
      setHistory((prev) => [...prev, res]);
    } catch (err) {
      setDiagError(err instanceof Error ? err.message : 'Diagnostic failed.');
    } finally {
      setRunningId(null);
    }
  };

  return (
    <div className="space-y-5 min-w-0">
      <RibbonBanner
        title="Terminal & Diagnostic Console"
        subtitle="Sandboxed sparkve PTY over xterm.js 6.0.0 WebSocket (SuperAdmin, non-root service shell) alongside allowlisted read-only host diagnostic probes."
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
        onKeyDown={(e) => {
          if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
            e.preventDefault();
            setActiveTab((prev) => (prev === 'pty' ? 'diagnostics' : 'pty'));
          }
        }}
        className="inline-flex flex-wrap items-center gap-1 p-1 rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] max-w-full"
      >
        <button
          id="tab-pty"
          type="button"
          role="tab"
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

          <div className="rounded-xl border border-slate-800 bg-[#070b12] overflow-hidden shadow-lg min-w-0">
            <div className="px-3 sm:px-4 py-2.5 bg-gradient-to-r from-slate-900 via-[#0f172a] to-slate-900 border-b border-slate-800 flex flex-wrap items-center justify-between gap-2 min-w-0">
              <div className="flex flex-wrap items-center gap-2 min-w-0">
                <span className="inline-flex items-center gap-1.5 text-[11px] font-mono text-cyan-300">
                  <i className="fa-solid fa-bolt text-[10px]" aria-hidden="true" />
                  xterm.js 6.0.0
                </span>
                {dims && (
                  <span className="px-2 py-0.5 rounded bg-slate-800 text-[10px] font-mono text-slate-300 tabular-nums">
                    {dims.cols}×{dims.rows}
                  </span>
                )}
                <span
                  className={`inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full border text-[10px] font-mono font-semibold ${STATUS_BADGE_CLASSES[ptyState]}`}
                >
                  <span className={`w-1.5 h-1.5 rounded-full ${STATUS_DOT_CLASSES[ptyState]}`} aria-hidden="true" />
                  {ptyState}
                </span>
              </div>

              <div className="flex flex-wrap items-center gap-1.5">
                <button
                  type="button"
                  onClick={() => void handleConnect()}
                  disabled={ptyState === 'CONNECTING' || ptyState === 'CONNECTED'}
                  className="inline-flex items-center gap-1.5 px-2.5 py-1 text-xs font-semibold rounded-md bg-gradient-to-r from-emerald-600 to-teal-600 hover:from-emerald-500 hover:to-teal-500 text-white disabled:opacity-45 cursor-pointer"
                >
                  <i className="fa-solid fa-plug text-[11px]" aria-hidden="true" />
                  Connect
                </button>
                <button
                  type="button"
                  onClick={handleDisconnect}
                  disabled={ptyState !== 'CONNECTED' && ptyState !== 'CONNECTING'}
                  className="inline-flex items-center gap-1.5 px-2.5 py-1 text-xs font-medium rounded-md border border-rose-500/50 bg-rose-950/40 text-rose-200 hover:bg-rose-900/50 disabled:opacity-40 cursor-pointer"
                >
                  <i className="fa-solid fa-power-off text-[11px]" aria-hidden="true" />
                  Disconnect
                </button>
                <button
                  type="button"
                  onClick={handleClearPty}
                  className="inline-flex items-center gap-1.5 px-2.5 py-1 text-xs font-medium rounded-md border border-slate-700 bg-slate-800/80 text-slate-200 hover:bg-slate-700 cursor-pointer"
                >
                  <i className="fa-solid fa-trash-can text-[11px]" aria-hidden="true" />
                  Clear
                </button>
                <button
                  type="button"
                  onClick={fitTerminal}
                  className="inline-flex items-center gap-1.5 px-2.5 py-1 text-xs font-medium rounded-md border border-cyan-500/40 bg-cyan-950/40 text-cyan-200 hover:bg-cyan-900/50 cursor-pointer"
                >
                  <i className="fa-solid fa-expand text-[11px]" aria-hidden="true" />
                  Fit
                </button>
              </div>
            </div>

            <div
              ref={containerRef}
              className="sparkve-xterm-host w-full min-w-0 h-[clamp(220px,55dvh,500px)] overflow-hidden bg-[#070b12]"
              aria-label="Sandboxed sparkve PTY terminal viewport"
            />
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
