import React, { useEffect, useState } from 'react';
import { Check, CheckCircle2, FolderOpen, Monitor, Moon, Plus, Sun } from 'lucide-react';
import type {
  AgentLimits,
  ConnectionInput,
  ProviderInfo,
  SavedAPI,
  SettingsSection,
} from '../types/workbench';
import type { AccentPalette, ThemePreference } from '../lib/theme';
import { isWailsDesktop, transport } from '../lib/transport';

interface SettingsViewProps {
  section: SettingsSection;
  workDir: string;
  limits?: AgentLimits;
  sensors?: string[];
  themePreference: ThemePreference;
  accent: AccentPalette;
  onSelectTheme: (pref: ThemePreference) => void;
  onSelectAccent: (accent: AccentPalette) => void;
  onChanged: () => void;
}

const ACCENT_OPTIONS: { id: AccentPalette; label: string; swatch: string }[] = [
  { id: 'indigo', label: 'Indigo', swatch: '#5e6ad2' },
  { id: 'vermilion', label: 'Vermilion', swatch: '#ff5c33' },
  { id: 'emerald', label: 'Emerald', swatch: '#10b981' },
  { id: 'mono', label: 'Mono', swatch: '#71717a' },
];

const SHORTCUTS = [
  { keys: '⌘ K', desc: 'Open global command palette' },
  { keys: '⌘ P', desc: 'Quick open file in editor' },
  { keys: '⌘ ⇧ F', desc: 'Search across workspace files' },
  { keys: 'Ctrl + `', desc: 'Toggle bottom PTY terminal drawer' },
  { keys: '⌘ B', desc: 'Toggle sidebar' },
  { keys: '⌘ N', desc: 'New conversation' },
  { keys: 'G  then  H', desc: 'Go to Conversation History' },
  { keys: 'G  then  A', desc: 'Go to Automations' },
  { keys: 'G  then  C', desc: 'Go to Customizations (Agents & Rules)' },
  { keys: 'G  then  T', desc: 'Go to current Conversation' },
  { keys: '@', desc: 'Reference a workspace file in composer' },
  { keys: '*', desc: 'Direct-mention a role (*Code Review, *Software Engineer)' },
  { keys: '/', desc: 'Mobius slash commands (/teams, /reload-roles, /help)' },
  { keys: 'Enter', desc: 'Send prompt or queue follow-up while running' },
  { keys: 'Shift + Enter', desc: 'Insert newline in composer' },
  { keys: 'Esc', desc: 'Close palette, modal, or exit Settings' },
];

export const SettingsView: React.FC<SettingsViewProps> = ({
  section,
  workDir,
  limits,
  sensors,
  themePreference,
  accent,
  onSelectTheme,
  onSelectAccent,
  onChanged,
}) => {
  const [providers, setProviders] = useState<ProviderInfo[]>([]);
  const [savedAPIs, setSavedAPIs] = useState<SavedAPI[]>([]);
  const [status, setStatus] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null);
  const [showAddConn, setShowAddConn] = useState(false);
  const [showPricing, setShowPricing] = useState(false);
  const [addingModelFor, setAddingModelFor] = useState<string | null>(null);
  const [newModelId, setNewModelId] = useState('');
  const [dirInput, setDirInput] = useState(workDir);
  const [conn, setConn] = useState<ConnectionInput>({
    name: '',
    base_url: '',
    api_key: '',
    model: '',
    prompt_price: '',
    completion_price: '',
  });

  const isDesktop = isWailsDesktop();

  useEffect(() => {
    setDirInput(workDir);
  }, [workDir]);

  useEffect(() => {
    setStatus(null);
    void transport.listProviders().then(setProviders).catch(() => setProviders([]));
    void transport.listAPIs().then(setSavedAPIs).catch(() => setSavedAPIs([]));
  }, [section]);

  return (
    <div className="flex-1 overflow-y-auto bg-[var(--bg-canvas)] px-10 py-9">
      <div className="max-w-[700px] mx-auto space-y-7 animate-in">
        {status && (
          <div
            className={`px-3.5 py-2 rounded-lg text-[12.5px] font-medium ${
              status.kind === 'error'
                ? 'bg-[var(--danger-soft)] text-[var(--danger)]'
                : 'bg-[var(--emerald-soft)] text-[var(--emerald)]'
            }`}
          >
            {status.text}
          </div>
        )}

        {/* =============================================================
            MODELS & APIS (Unified LLM Config — Zero Filler!)
            ============================================================= */}
        {section === 'models' && (
          <div className="space-y-7">
            <SectionHeading
              title="Models & APIs"
              desc="Select your active model or connect an OpenAI-compatible endpoint (Ollama, OpenRouter, vLLM). Keys are stored in your OS keyring."
            />

            {/* Saved Custom Endpoints */}
            <div className="space-y-2.5">
              <div className="flex items-center justify-between">
                <span className="text-[11px] font-mono uppercase tracking-[0.07em] text-[var(--text-muted)]">
                  Custom Endpoints
                </span>
                <button
                  type="button"
                  onClick={() => setShowAddConn((v) => !v)}
                  className="inline-flex items-center gap-1 px-2.5 py-1 rounded-md bg-[var(--bg-surface-2)] hover:bg-[var(--bg-hover)] border border-[var(--border-subtle)] text-[12px] font-medium text-[var(--text-primary)] transition-colors cursor-pointer"
                >
                  <Plus className="w-3.5 h-3.5" />
                  <span>{showAddConn ? 'Close form' : 'Add endpoint'}</span>
                </button>
              </div>

              {savedAPIs.length > 0 && (
                <div className="rounded-xl bg-[var(--bg-surface)] border border-[var(--border-subtle)] divide-y divide-[var(--border-subtle)] overflow-hidden">
                  {savedAPIs.map((api) => (
                    <button
                      key={api.id}
                      type="button"
                      onClick={async () => {
                        try {
                          await transport.useAPI(api.id);
                          setStatus({ kind: 'ok', text: 'Activated saved endpoint' });
                          onChanged();
                          void transport.listAPIs().then(setSavedAPIs);
                        } catch (err) {
                          setStatus({
                            kind: 'error',
                            text: err instanceof Error ? err.message : 'Unable to activate endpoint',
                          });
                        }
                      }}
                      className={`w-full flex items-center justify-between px-4 py-2.5 text-[12.5px] transition-colors cursor-pointer ${
                        api.current
                          ? 'bg-[var(--bg-active)] text-[var(--text-primary)] font-medium'
                          : 'text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'
                      }`}
                    >
                      <span className="truncate">{api.label}</span>
                      {api.current && <Check className="w-3.5 h-3.5 text-[var(--accent)] shrink-0" />}
                    </button>
                  ))}
                </div>
              )}

              {(showAddConn || (providers.length === 0 && savedAPIs.length === 0)) && (
                <form
                  onSubmit={async (e) => {
                    e.preventDefault();
                    try {
                      await transport.saveConnection(conn);
                      setStatus({ kind: 'ok', text: `Connected ${conn.name}` });
                      setConn({
                        name: '',
                        base_url: '',
                        api_key: '',
                        model: '',
                        prompt_price: '',
                        completion_price: '',
                      });
                      setShowAddConn(false);
                      onChanged();
                      void transport.listProviders().then(setProviders);
                      void transport.listAPIs().then(setSavedAPIs);
                    } catch (err) {
                      setStatus({
                        kind: 'error',
                        text: err instanceof Error ? err.message : 'Failed to save connection',
                      });
                    }
                  }}
                  className="rounded-xl bg-[var(--bg-surface-2)]/60 border border-[var(--border-subtle)] p-4 space-y-3.5 animate-in"
                >
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                    <Field label="Name">
                      <input
                        type="text"
                        required
                        value={conn.name}
                        onChange={(e) => setConn({ ...conn, name: e.target.value })}
                        placeholder="Ollama, OpenRouter, vLLM…"
                        className="w-full px-3 py-1.5 rounded-md bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[12.5px] text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-[var(--accent)]"
                      />
                    </Field>
                    <Field label="Model ID">
                      <input
                        type="text"
                        required
                        value={conn.model}
                        onChange={(e) => setConn({ ...conn, model: e.target.value })}
                        placeholder="qwen2.5-coder:32b"
                        className="w-full px-3 py-1.5 rounded-md bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[12.5px] font-mono text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-[var(--accent)]"
                      />
                    </Field>
                  </div>

                  <Field label="Base URL">
                    <input
                      type="url"
                      required
                      value={conn.base_url}
                      onChange={(e) => setConn({ ...conn, base_url: e.target.value })}
                      placeholder="http://localhost:11434/v1"
                      className="w-full px-3 py-1.5 rounded-md bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[12.5px] font-mono text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-[var(--accent)]"
                    />
                  </Field>

                  <Field label="API Key (optional for local)">
                    <input
                      type="password"
                      value={conn.api_key}
                      onChange={(e) => setConn({ ...conn, api_key: e.target.value })}
                      placeholder="Stored securely in system keyring"
                      className="w-full px-3 py-1.5 rounded-md bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[12.5px] font-mono text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-[var(--accent)]"
                    />
                  </Field>

                  <div className="flex items-center justify-between gap-2 pt-1">
                    <button
                      type="button"
                      onClick={() => setShowPricing((v) => !v)}
                      className="text-[11.5px] text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
                    >
                      {showPricing ? 'Hide pricing' : '+ Token pricing'}
                    </button>
                    <button
                      type="submit"
                      className="px-3.5 py-1.5 rounded-md bg-[var(--accent)] hover:bg-[var(--accent-hover)] text-[var(--accent-fg)] text-[12px] font-medium transition-colors cursor-pointer"
                    >
                      Save &amp; activate
                    </button>
                  </div>

                  {showPricing && (
                    <div className="grid grid-cols-2 gap-3 pt-1">
                      <input
                        type="text"
                        value={conn.prompt_price}
                        onChange={(e) => setConn({ ...conn, prompt_price: e.target.value })}
                        placeholder="Input $/1M"
                        className="px-3 py-1.5 rounded-md bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[12px] text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-[var(--accent)]"
                      />
                      <input
                        type="text"
                        value={conn.completion_price}
                        onChange={(e) => setConn({ ...conn, completion_price: e.target.value })}
                        placeholder="Output $/1M"
                        className="px-3 py-1.5 rounded-md bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[12px] text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-[var(--accent)]"
                      />
                    </div>
                  )}
                </form>
              )}
            </div>

            {/* Environment Provider Models */}
            {providers.length > 0 && (
              <div className="space-y-5 pt-2 border-t border-[var(--border-subtle)]">
                {providers.map((p) => (
                  <div key={p.id} className="space-y-1.5">
                    <div className="flex items-center justify-between px-1">
                      <span className="text-[11px] font-mono uppercase tracking-[0.07em] text-[var(--text-muted)]">
                        {p.label}
                      </span>
                      <button
                        type="button"
                        onClick={() => {
                          setAddingModelFor((cur) => (cur === p.id ? null : p.id));
                          setNewModelId('');
                        }}
                        className="text-[11px] text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
                      >
                        {addingModelFor === p.id ? 'Cancel' : '+ Add model'}
                      </button>
                    </div>

                    {addingModelFor === p.id && (
                      <form
                        onSubmit={async (e) => {
                          e.preventDefault();
                          const trimmed = newModelId.trim();
                          if (!trimmed) return;
                          try {
                            await transport.addProviderModel({ provider_id: p.id, model: trimmed });
                            setStatus({ kind: 'ok', text: `Added and activated ${trimmed}` });
                            setAddingModelFor(null);
                            setNewModelId('');
                            onChanged();
                            void transport.listProviders().then(setProviders);
                          } catch (err) {
                            setStatus({
                              kind: 'error',
                              text: err instanceof Error ? err.message : 'Unable to add model',
                            });
                          }
                        }}
                        className="flex gap-2 pb-1 animate-in"
                      >
                        <input
                          autoFocus
                          type="text"
                          value={newModelId}
                          onChange={(e) => setNewModelId(e.target.value)}
                          placeholder="Model ID (e.g. claude-opus-4, gpt-5…)"
                          className="flex-1 min-w-0 px-3 py-1.5 rounded-md bg-[var(--bg-surface)] border border-[var(--accent)] text-[12px] font-mono text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none"
                        />
                        <button
                          type="submit"
                          disabled={!newModelId.trim()}
                          className="px-3 py-1.5 rounded-md bg-[var(--accent)] hover:bg-[var(--accent-hover)] disabled:opacity-30 text-[var(--accent-fg)] text-[12px] font-medium cursor-pointer"
                        >
                          Add
                        </button>
                      </form>
                    )}

                    <div className="rounded-xl bg-[var(--bg-surface)] border border-[var(--border-subtle)] divide-y divide-[var(--border-subtle)] overflow-hidden">
                      {p.models.map((m) => (
                        <button
                          key={m.id}
                          type="button"
                          onClick={async () => {
                            try {
                              await transport.useModel(p.id, m.id);
                              setStatus({ kind: 'ok', text: `Switched active model to ${m.id}` });
                              onChanged();
                              void transport.listProviders().then(setProviders);
                            } catch (err) {
                              setStatus({
                                kind: 'error',
                                text: err instanceof Error ? err.message : 'Unable to switch model',
                              });
                            }
                          }}
                          className={`w-full flex items-center justify-between px-4 py-2.5 text-[12.5px] transition-colors cursor-pointer ${
                            m.current
                              ? 'bg-[var(--bg-active)] text-[var(--text-primary)] font-medium'
                              : 'text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'
                          }`}
                        >
                          <span className="font-mono truncate">{m.id}</span>
                          {m.current && <Check className="w-3.5 h-3.5 text-[var(--accent)] shrink-0" />}
                        </button>
                      ))}
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        )}

        {/* =============================================================
            WORKSPACE (Repository Path + Guardrails + Active Sensors)
            ============================================================= */}
        {section === 'workspace' && (
          <div className="space-y-7">
            <SectionHeading
              title="Workspace"
              desc="All file tools, git diffs, and post-edit verification sensors operate strictly inside this directory."
            />

            <form
              onSubmit={async (e) => {
                e.preventDefault();
                try {
                  const res = await transport.setWorkDir(dirInput);
                  setStatus({ kind: 'ok', text: `Switched workspace to ${res}` });
                  onChanged();
                } catch (err) {
                  setStatus({
                    kind: 'error',
                    text: err instanceof Error ? err.message : 'Invalid directory',
                  });
                }
              }}
              className="rounded-xl bg-[var(--bg-surface)] border border-[var(--border-subtle)] p-5 space-y-4"
            >
              <Field label="Repository path">
                <div className="flex gap-2">
                  <input
                    type="text"
                    value={dirInput}
                    onChange={(e) => setDirInput(e.target.value)}
                    className="flex-1 min-w-0 px-3 py-2 rounded-md bg-[var(--bg-code)] border border-[var(--border-subtle)] text-[12.5px] font-mono text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)]"
                  />
                  {isDesktop && (
                    <button
                      type="button"
                      onClick={async () => {
                        const picked = await transport.pickWorkDir();
                        if (!picked) return;
                        setDirInput(picked);
                        try {
                          const res = await transport.setWorkDir(picked);
                          setStatus({ kind: 'ok', text: `Switched workspace to ${res}` });
                          onChanged();
                        } catch (err) {
                          setStatus({
                            kind: 'error',
                            text: err instanceof Error ? err.message : 'Invalid directory',
                          });
                        }
                      }}
                      className="inline-flex items-center gap-1.5 px-3 py-2 rounded-md bg-[var(--bg-surface-2)] hover:bg-[var(--bg-hover)] border border-[var(--border-subtle)] text-[12px] font-medium text-[var(--text-primary)] cursor-pointer shrink-0"
                    >
                      <FolderOpen className="w-3.5 h-3.5" />
                      <span>Browse</span>
                    </button>
                  )}
                </div>
              </Field>

              <div className="flex justify-end">
                <button
                  type="submit"
                  className="px-4 py-1.5 rounded-md bg-[var(--accent)] hover:bg-[var(--accent-hover)] text-[var(--accent-fg)] text-[12.5px] font-medium transition-colors cursor-pointer"
                >
                  Switch workspace
                </button>
              </div>
            </form>

            {limits && (
              <div className="space-y-2.5">
                <div className="text-[11px] font-mono uppercase tracking-[0.07em] text-[var(--text-muted)]">
                  Execution Guardrails
                </div>
                <div className="grid grid-cols-2 gap-3">
                  <LimitCard label="Max steps / turn" value={`${limits.max_steps}`} />
                  <LimitCard label="Turn timeout" value={`${limits.timeout_seconds}s`} />
                </div>
              </div>
            )}

            <div className="space-y-2.5">
              <div className="text-[11px] font-mono uppercase tracking-[0.07em] text-[var(--text-muted)]">
                Active Workspace Verification Checks
              </div>
              {sensors && sensors.length > 0 ? (
                <div className="rounded-xl bg-[var(--bg-surface)] border border-[var(--border-subtle)] divide-y divide-[var(--border-subtle)] overflow-hidden">
                  {sensors.map((s) => (
                    <div
                      key={s}
                      className="px-4 py-2.5 flex items-center gap-2.5 text-[12px] font-mono text-[var(--text-primary)]"
                    >
                      <CheckCircle2 className="w-3.5 h-3.5 text-[var(--emerald)] shrink-0" />
                      <span className="truncate">{s}</span>
                    </div>
                  ))}
                </div>
              ) : (
                <div className="px-4 py-3 rounded-xl bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[12.5px] text-[var(--text-muted)]">
                  No Build / Test / Lint commands detected in AGENTS.md.
                </div>
              )}
            </div>
          </div>
        )}

        {/* =============================================================
            APPEARANCE
            ============================================================= */}
        {section === 'appearance' && (
          <div className="space-y-7">
            <SectionHeading
              title="Appearance"
              desc="Choose your surface theme and signature accent color."
            />

            <div className="space-y-3">
              <div className="text-[12.5px] font-medium text-[var(--text-primary)]">Theme</div>
              <div className="grid grid-cols-3 gap-3">
                {(
                  [
                    {
                      id: 'dark',
                      label: 'Obsidian',
                      sub: 'Dark mode',
                      icon: <Moon className="w-3.5 h-3.5" />,
                      floor: '#08090a',
                      sheet: '#0f1012',
                      border: 'rgba(255,255,255,0.1)',
                    },
                    {
                      id: 'light',
                      label: 'Alabaster',
                      sub: 'Light mode',
                      icon: <Sun className="w-3.5 h-3.5" />,
                      floor: '#f4f4f5',
                      sheet: '#ffffff',
                      border: '#e5e5e7',
                    },
                    {
                      id: 'system',
                      label: 'System',
                      sub: 'Match OS',
                      icon: <Monitor className="w-3.5 h-3.5" />,
                      floor: 'linear-gradient(135deg, #f4f4f5 50%, #08090a 50%)',
                      sheet: 'linear-gradient(135deg, #ffffff 50%, #0f1012 50%)',
                      border: '#71717a',
                    },
                  ] as const
                ).map((opt) => {
                  const active = themePreference === opt.id;
                  return (
                    <button
                      key={opt.id}
                      type="button"
                      onClick={() => onSelectTheme(opt.id)}
                      className={`p-3.5 rounded-xl border text-left space-y-3 transition-colors cursor-pointer ${
                        active
                          ? 'bg-[var(--bg-active)] border-[var(--accent)]'
                          : 'bg-[var(--bg-surface)] border-[var(--border-subtle)] hover:border-[var(--border-strong)]'
                      }`}
                    >
                      <div
                        className="h-12 rounded-lg p-1.5 flex gap-1.5 border"
                        style={{ background: opt.floor, borderColor: opt.border }}
                      >
                        <div className="w-4 rounded-sm opacity-30 bg-current" />
                        <div
                          className="flex-1 rounded-md border"
                          style={{ background: opt.sheet, borderColor: opt.border }}
                        />
                      </div>
                      <div>
                        <div className="text-[13px] font-medium flex items-center gap-1.5 text-[var(--text-primary)]">
                          {opt.icon}
                          <span>{opt.label}</span>
                        </div>
                        <div className="text-[11.5px] text-[var(--text-muted)] mt-0.5">
                          {opt.sub}
                        </div>
                      </div>
                    </button>
                  );
                })}
              </div>
            </div>

            <div className="space-y-3 pt-4 border-t border-[var(--border-subtle)]">
              <div className="text-[12.5px] font-medium text-[var(--text-primary)]">
                Accent color
              </div>
              <div className="grid grid-cols-2 sm:grid-cols-4 gap-2.5">
                {ACCENT_OPTIONS.map((opt) => {
                  const active = accent === opt.id;
                  return (
                    <button
                      key={opt.id}
                      type="button"
                      onClick={() => onSelectAccent(opt.id)}
                      className={`px-3.5 py-2.5 rounded-lg border text-left transition-colors cursor-pointer flex items-center justify-between gap-2 ${
                        active
                          ? 'bg-[var(--bg-active)] border-[var(--accent)] text-[var(--text-primary)] font-medium'
                          : 'bg-[var(--bg-surface)] border-[var(--border-subtle)] text-[var(--text-secondary)] hover:border-[var(--border-strong)]'
                      }`}
                    >
                      <span className="flex items-center gap-2 min-w-0">
                        <span
                          className="w-3 h-3 rounded-full shrink-0"
                          style={{ backgroundColor: opt.swatch }}
                        />
                        <span className="text-[12.5px] truncate">{opt.label}</span>
                      </span>
                      {active && <Check className="w-3.5 h-3.5 text-[var(--accent)] shrink-0" />}
                    </button>
                  );
                })}
              </div>
            </div>
          </div>
        )}

        {/* =============================================================
            SHORTCUTS
            ============================================================= */}
        {section === 'shortcuts' && (
          <div className="space-y-6">
            <SectionHeading
              title="Keyboard Shortcuts"
              desc="Navigate views, board tasks, files, and roles directly from your keyboard."
            />

            <div className="rounded-xl bg-[var(--bg-surface)] border border-[var(--border-subtle)] divide-y divide-[var(--border-subtle)] overflow-hidden">
              {SHORTCUTS.map((s) => (
                <div
                  key={s.keys}
                  className="px-4 py-2.5 flex items-center justify-between gap-4 text-[13px]"
                >
                  <span className="text-[var(--text-secondary)]">{s.desc}</span>
                  <kbd className="font-mono text-[11.5px] px-2 py-0.5 rounded bg-[var(--bg-surface-2)] border border-[var(--border-subtle)] text-[var(--text-primary)] shrink-0">
                    {s.keys}
                  </kbd>
                </div>
              ))}
            </div>
          </div>
        )}
      </div>
    </div>
  );
};

const SectionHeading: React.FC<{ title: string; desc: string }> = ({ title, desc }) => (
  <div className="space-y-1 border-b border-[var(--border-subtle)] pb-4">
    <h1 className="font-display text-[20px] font-semibold text-[var(--text-primary)]">{title}</h1>
    <p className="text-[13px] text-[var(--text-secondary)]">{desc}</p>
  </div>
);

const Field: React.FC<{ label: string; children: React.ReactNode }> = ({ label, children }) => (
  <div className="space-y-1.5">
    <label className="block text-[12px] font-medium text-[var(--text-secondary)]">{label}</label>
    {children}
  </div>
);

const LimitCard: React.FC<{ label: string; value: string }> = ({ label, value }) => (
  <div className="rounded-xl bg-[var(--bg-surface)] border border-[var(--border-subtle)] p-3.5">
    <div className="text-[11px] text-[var(--text-muted)]">{label}</div>
    <div className="font-mono text-[16px] font-semibold text-[var(--text-primary)] mt-1 tabular-nums">
      {value}
    </div>
  </div>
);
