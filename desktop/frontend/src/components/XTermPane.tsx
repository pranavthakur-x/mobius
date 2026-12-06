import React, { useCallback, useEffect, useRef, useState } from 'react';
import { Terminal as XTerm } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import { Plus, Terminal as TermIcon, Trash2, X } from 'lucide-react';
import type { TerminalSession, WorkbenchEvent } from '../types/workbench';
import { transport } from '../lib/transport';

interface XTermPaneProps {
  workDir: string;
  resolvedTheme: 'light' | 'dark';
  onCloseDrawer?: () => void;
}

const DARK_THEME = {
  background: '#060608',
  foreground: '#c9c9d0',
  cursor: '#7fa6ff',
  cursorAccent: '#060608',
  selectionBackground: 'rgba(127, 166, 255, 0.26)',
  black: '#111113',
  red: '#f07575',
  green: '#4ade80',
  yellow: '#f3ba54',
  blue: '#7fa6ff',
  magenta: '#b197fc',
  cyan: '#7fd4f5',
  white: '#c9c9d0',
  brightBlack: '#60606a',
  brightRed: '#f59292',
  brightGreen: '#7ee2a8',
  brightYellow: '#f7cf7c',
  brightBlue: '#9ec0ff',
  brightMagenta: '#c8b3ff',
  brightCyan: '#9fe2fa',
  brightWhite: '#e4e4e7',
};

const LIGHT_THEME = {
  background: '#fafafa',
  foreground: '#18181b',
  cursor: '#5e6ad2',
  cursorAccent: '#ffffff',
  selectionBackground: 'rgba(94, 106, 210, 0.22)',
  black: '#18181b',
  red: '#dc2626',
  green: '#059669',
  yellow: '#d97706',
  blue: '#4f46e5',
  magenta: '#7c3aed',
  cyan: '#0284c7',
  white: '#e4e4e7',
  brightBlack: '#71717a',
  brightRed: '#ef4444',
  brightGreen: '#10b981',
  brightYellow: '#f59e0b',
  brightBlue: '#6366f1',
  brightMagenta: '#9333ea',
  brightCyan: '#0ea5e9',
  brightWhite: '#18181b',
};

/**
 * VS Code-grade interactive multi-tab PTY terminal powered by xterm.js + Go creack/pty.
 * Supports unlimited concurrent terminals, full ANSI/clear/vim/htop/Ctrl+C/Tab completion,
 * and automatic PTY resize syncing.
 */
export const XTermPane: React.FC<XTermPaneProps> = ({
  workDir,
  resolvedTheme,
  onCloseDrawer,
}) => {
  const [sessions, setSessions] = useState<TerminalSession[]>([]);
  const [activeId, setActiveId] = useState<string>('');
  const [error, setError] = useState<string | null>(null);

  const containerRef = useRef<HTMLDivElement>(null);
  const termRef = useRef<XTerm | null>(null);
  const fitRef = useRef<FitAddon | null>(null);
  const activeIdRef = useRef<string>('');
  const bootedRef = useRef(false);

  useEffect(() => {
    activeIdRef.current = activeId;
  }, [activeId]);

  const syncSize = useCallback((termID: string) => {
    const fit = fitRef.current;
    const term = termRef.current;
    if (!fit || !term || !termID) return;
    try {
      fit.fit();
      void transport.resizeTerminal(termID, term.cols, term.rows).catch(() => {});
    } catch {
      // ignore transient zero-size layout passes
    }
  }, []);

  const spawnTerminal = useCallback(async () => {
    setError(null);
    const cols = termRef.current?.cols || 80;
    const rows = termRef.current?.rows || 24;
    try {
      const created = await transport.createTerminal(cols, rows);
      setSessions((prev) => [...prev, created]);
      setActiveId(created.id);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to start terminal');
    }
  }, []);

  const closeTerminal = async (id: string) => {
    await transport.closeTerminal(id).catch(() => {});
    setSessions((prev) => {
      const next = prev.filter((s) => s.id !== id);
      if (activeIdRef.current === id) {
        setActiveId(next[next.length - 1]?.id || '');
      }
      return next;
    });
  };

  // Mount xterm.js instance once.
  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;

    const term = new XTerm({
      fontFamily: "'JetBrains Mono Variable', 'JetBrains Mono', ui-monospace, monospace",
      fontSize: 12.5,
      lineHeight: 1.38,
      cursorBlink: true,
      cursorStyle: 'bar',
      scrollback: 5000,
      allowProposedApi: false,
      theme: resolvedTheme === 'dark' ? DARK_THEME : LIGHT_THEME,
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(el);
    termRef.current = term;
    fitRef.current = fit;

    const dataDisposable = term.onData((data) => {
      const id = activeIdRef.current;
      if (id) {
        void transport.writeTerminal(id, data).catch(() => {});
      }
    });

    const observer = new ResizeObserver(() => {
      const id = activeIdRef.current;
      try {
        fit.fit();
        if (id) {
          void transport.resizeTerminal(id, term.cols, term.rows).catch(() => {});
        }
      } catch {
        // ignore hidden container
      }
    });
    observer.observe(el);

    // Subscribe to live PTY output & exit events.
    const unsub = transport.subscribe((ev: WorkbenchEvent) => {
      if (ev.type === 'terminal_output' && ev.term_id && ev.data) {
        if (ev.term_id === activeIdRef.current) {
          term.write(ev.data);
        }
      } else if (ev.type === 'terminal_exit' && ev.term_id) {
        const code = ev.exit_code ?? 0;
        setSessions((prev) =>
          prev.map((s) => (s.id === ev.term_id ? { ...s, exited: true, exit_code: code } : s))
        );
        if (ev.term_id === activeIdRef.current) {
          term.write(`\r\n\x1b[90m[process exited with code ${code}]\x1b[0m\r\n`);
        }
      }
    });

    return () => {
      unsub();
      observer.disconnect();
      dataDisposable.dispose();
      term.dispose();
      termRef.current = null;
      fitRef.current = null;
    };
  }, []);

  // Keep xterm theme synced with Obsidian Dark / Alabaster Light.
  useEffect(() => {
    if (termRef.current) {
      termRef.current.options.theme = resolvedTheme === 'dark' ? DARK_THEME : LIGHT_THEME;
    }
  }, [resolvedTheme]);

  // Load existing terminals or auto-spawn the first PTY shell cleanly.
  useEffect(() => {
    if (bootedRef.current) return;
    bootedRef.current = true;
    void transport
      .listTerminals()
      .then(async (existing) => {
        if (existing.length > 0) {
          setSessions(existing);
          setActiveId(existing[existing.length - 1].id);
        } else {
          await spawnTerminal();
        }
      })
      .catch(() => {
        void spawnTerminal();
      });
  }, [spawnTerminal]);

  // Restore scrollback buffer & sync PTY dimensions whenever switching active terminal tab.
  useEffect(() => {
    const term = termRef.current;
    if (!term) return;
    term.reset();
    if (!activeId) return;

    let cancelled = false;
    void transport.terminalBuffer(activeId).then((buf) => {
      if (cancelled || activeIdRef.current !== activeId) return;
      if (buf) term.write(buf);
      syncSize(activeId);
      term.focus();
    });
    return () => {
      cancelled = true;
    };
  }, [activeId, syncSize]);

  return (
    <div className="flex-1 flex flex-col min-h-0 min-w-0 overflow-hidden bg-[var(--bg-code)]">
      {/* Multi-Terminal VS Code Tab Bar */}
      <div className="h-9 shrink-0 px-2 border-b border-[var(--border-subtle)] bg-[var(--bg-surface-2)]/40 flex items-center justify-between gap-2 select-none">
        <div className="flex items-center gap-1 overflow-x-auto min-w-0">
          {sessions.map((s) => {
            const active = s.id === activeId;
            const folder = s.work_dir.split('/').filter(Boolean).pop();
            return (
              <div
                key={s.id}
                onClick={() => setActiveId(s.id)}
                title={s.work_dir}
                className={`group inline-flex items-center gap-1.5 pl-2.5 pr-1.5 py-1 rounded-md text-[11.5px] font-mono transition-colors cursor-pointer shrink-0 ${
                  active
                    ? 'bg-[var(--bg-active)] text-[var(--text-primary)] font-medium'
                    : 'text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'
                }`}
              >
                <TermIcon className="w-3 h-3 text-[var(--emerald)] shrink-0" />
                <span>{s.title}</span>
                {folder && (
                  <span className="text-[10px] text-[var(--text-muted)]">· {folder}</span>
                )}
                {s.exited && (
                  <span className="text-[10px] text-[var(--text-muted)]">(exit {s.exit_code})</span>
                )}
                <button
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation();
                    void closeTerminal(s.id);
                  }}
                  aria-label={`Close ${s.title}`}
                  className="p-0.5 rounded opacity-60 hover:opacity-100 hover:bg-[var(--danger-soft)] hover:text-[var(--danger)] transition-all cursor-pointer"
                >
                  <X className="w-2.5 h-2.5" />
                </button>
              </div>
            );
          })}

          <button
            type="button"
            onClick={() => void spawnTerminal()}
            title={`New terminal in ${workDir}`}
            aria-label="New terminal"
            className="inline-flex items-center gap-1 px-2 py-1 rounded-md text-[11.5px] text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer shrink-0"
          >
            <Plus className="w-3.5 h-3.5" />
          </button>
        </div>

        <div className="flex items-center gap-1 shrink-0">
          {activeId && (
            <button
              type="button"
              onClick={() => {
                termRef.current?.clear();
                termRef.current?.focus();
              }}
              title="Clear terminal screen"
              className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded hover:bg-[var(--bg-hover)] text-[11px] text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
            >
              <Trash2 className="w-3 h-3" />
              <span>Clear</span>
            </button>
          )}
          {onCloseDrawer && (
            <button
              type="button"
              onClick={onCloseDrawer}
              title="Hide bottom terminal drawer (Ctrl+`)"
              aria-label="Hide bottom terminal drawer"
              className="p-1 rounded hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
            >
              <X className="w-3.5 h-3.5" />
            </button>
          )}
        </div>
      </div>

      {error && (
        <div className="px-3 py-1.5 bg-[var(--danger-soft)] text-[var(--danger)] text-[12px]">
          {error}
        </div>
      )}

      {/* Live xterm.js Canvas (always mounted so XTerm initializes reliably on first paint) */}
      <div className="flex-1 relative min-h-0 overflow-hidden p-2">
        <div
          ref={containerRef}
          onClick={() => termRef.current?.focus()}
          className={sessions.length === 0 ? 'hidden' : 'w-full h-full'}
        />
        {sessions.length === 0 && (
          <div className="absolute inset-0 flex flex-col items-center justify-center gap-3 text-center">
            <div className="text-[12.5px] text-[var(--text-muted)]">No open terminals</div>
            <button
              type="button"
              onClick={() => void spawnTerminal()}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md bg-[var(--accent)] hover:bg-[var(--accent-hover)] text-[var(--accent-fg)] text-[12px] font-medium cursor-pointer"
            >
              <Plus className="w-3.5 h-3.5" />
              <span>New terminal</span>
            </button>
          </div>
        )}
      </div>
    </div>
  );
};
