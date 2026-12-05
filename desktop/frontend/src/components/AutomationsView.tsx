import React, { useEffect, useMemo, useState } from 'react';
import {
  ArrowRight,
  Clock,
  Folder,
  Loader2,
  Pencil,
  Play,
  Plus,
  Trash2,
  X,
  Zap,
} from 'lucide-react';
import type { Automation, AutomationInput, ProjectFolder, TeamInfo } from '../types/workbench';
import { transport } from '../lib/transport';
import { formatRelativeTime } from '../lib/time';

interface AutomationsViewProps {
  workDir: string;
  projects: ProjectFolder[];
  teams: TeamInfo[];
  onOpenChat: (chatID: string) => void;
}

const SCHEDULES = [
  { id: 'manual', label: 'Manual trigger' },
  { id: 'every_15m', label: 'Every 15 min' },
  { id: 'hourly', label: 'Hourly' },
  { id: 'daily', label: 'Daily' },
];

const STARTER_TEMPLATES = [
  {
    name: 'PR Code Review & Race Check',
    prompt: 'Review uncommitted git changes for bugs, race conditions, and missing tests.',
    role_id: 'code_review',
    schedule: 'manual',
  },
  {
    name: 'Test & Lint Health Sweep',
    prompt: 'Run the repository test suite and linter, summarize failures, and propose minimal fixes.',
    role_id: 'software_engineer',
    schedule: 'daily',
  },
  {
    name: 'Architecture & Security Audit',
    prompt: 'Audit recent changes for path traversal, secret leaks, and dependency boundary violations.',
    role_id: 'code_review',
    schedule: 'manual',
  },
];

export const AutomationsView: React.FC<AutomationsViewProps> = ({
  workDir,
  projects,
  teams,
  onOpenChat,
}) => {
  const [automations, setAutomations] = useState<Automation[]>([]);
  const [loading, setLoading] = useState(true);
  const [runningId, setRunningId] = useState<string | null>(null);
  const [editing, setEditing] = useState<AutomationInput | null>(null);
  const [error, setError] = useState<string | null>(null);

  const allRoles = useMemo(() => teams.flatMap((t) => t.roles), [teams]);
  const folderOptions = useMemo(() => {
    const list = [...projects];
    if (workDir && !list.some((p) => p.path === workDir)) {
      list.unshift({ path: workDir, name: workDir.split('/').filter(Boolean).pop() || workDir });
    }
    return list;
  }, [projects, workDir]);

  const load = async () => {
    try {
      setAutomations(await transport.listAutomations());
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void load();
  }, []);

  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!editing || !editing.name.trim() || !editing.prompt.trim()) return;
    setError(null);
    try {
      await transport.saveAutomation(editing);
      setEditing(null);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to save automation');
    }
  };

  const runNow = async (auto: Automation) => {
    if (runningId) return;
    setRunningId(auto.id);
    setError(null);
    try {
      const chatID = await transport.runAutomation(auto.id);
      await load();
      if (chatID) onOpenChat(chatID);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to run automation');
    } finally {
      setRunningId(null);
    }
  };

  const toggleEnabled = async (auto: Automation) => {
    await transport.saveAutomation({
      id: auto.id,
      name: auto.name,
      prompt: auto.prompt,
      work_dir: auto.work_dir,
      role_id: auto.role_id,
      schedule: auto.schedule,
      enabled: !auto.enabled,
    });
    await load();
  };

  const remove = async (id: string) => {
    await transport.deleteAutomation(id);
    await load();
  };

  const scheduleLabel = (s: string) => SCHEDULES.find((x) => x.id === s)?.label || s;
  const folderName = (dir: string) => dir.split('/').filter(Boolean).pop() || dir;
  const roleLabel = (roleId?: string) => {
    if (!roleId) return 'Auto';
    return allRoles.find((r) => r.id === roleId)?.name || roleId;
  };

  return (
    <div className="flex-1 flex flex-col min-h-0 bg-[var(--bg-canvas)] overflow-hidden">
      {/* View Bar */}
      <div className="h-10 shrink-0 px-4 flex items-center justify-between gap-3 border-b border-[var(--border-subtle)] select-none">
        <span className="text-[12px] text-[var(--text-muted)]">
          Reusable &amp; scheduled multi-agent workflows across your project folders
        </span>
        <button
          type="button"
          onClick={() =>
            setEditing({
              name: '',
              prompt: '',
              work_dir: workDir,
              role_id: '',
              schedule: 'manual',
              enabled: true,
            })
          }
          className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md bg-[var(--accent)] hover:bg-[var(--accent-hover)] text-[var(--accent-fg)] text-[12px] font-medium transition-colors cursor-pointer shrink-0"
        >
          <Plus className="w-3.5 h-3.5" />
          <span>New automation</span>
        </button>
      </div>

      <div className="flex-1 overflow-y-auto px-8 py-7">
        <div className="max-w-[780px] mx-auto space-y-6">
          {error && (
            <div className="px-3.5 py-2 rounded-lg bg-[var(--danger-soft)] text-[var(--danger)] text-[12.5px]">
              {error}
            </div>
          )}

          {/* Create / Edit Form */}
          {editing && (
            <form
              onSubmit={save}
              className="rounded-xl bg-[var(--bg-surface)] border border-[var(--accent)] p-5 space-y-4 animate-in"
              style={{ boxShadow: 'var(--shadow-card)' }}
            >
              <div className="flex items-center justify-between">
                <span className="text-[13.5px] font-semibold text-[var(--text-primary)]">
                  {editing.id ? 'Edit automation' : 'New automation'}
                </span>
                <button
                  type="button"
                  onClick={() => setEditing(null)}
                  className="p-1 rounded text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
                >
                  <X className="w-3.5 h-3.5" />
                </button>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div className="space-y-1">
                  <label className="text-[11.5px] text-[var(--text-secondary)]">Name</label>
                  <input
                    autoFocus
                    type="text"
                    required
                    value={editing.name}
                    onChange={(e) => setEditing({ ...editing, name: e.target.value })}
                    placeholder="e.g. Nightly Race & Test Sweep"
                    className="w-full px-3 py-1.5 rounded-md bg-[var(--bg-code)] border border-[var(--border-subtle)] text-[12.5px] text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)]"
                  />
                </div>
                <div className="space-y-1">
                  <label className="text-[11.5px] text-[var(--text-secondary)]">Project folder</label>
                  <select
                    value={editing.work_dir || workDir}
                    onChange={(e) => setEditing({ ...editing, work_dir: e.target.value })}
                    className="w-full px-3 py-1.5 rounded-md bg-[var(--bg-code)] border border-[var(--border-subtle)] text-[12.5px] text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)]"
                  >
                    {folderOptions.map((p) => (
                      <option key={p.path} value={p.path}>
                        {p.name}
                      </option>
                    ))}
                  </select>
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div className="space-y-1">
                  <label className="text-[11.5px] text-[var(--text-secondary)]">Schedule</label>
                  <select
                    value={editing.schedule}
                    onChange={(e) => setEditing({ ...editing, schedule: e.target.value })}
                    className="w-full px-3 py-1.5 rounded-md bg-[var(--bg-code)] border border-[var(--border-subtle)] text-[12.5px] text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)]"
                  >
                    {SCHEDULES.map((s) => (
                      <option key={s.id} value={s.id}>
                        {s.label}
                      </option>
                    ))}
                  </select>
                </div>
                <div className="space-y-1">
                  <label className="text-[11.5px] text-[var(--text-secondary)]">Target agent</label>
                  <select
                    value={editing.role_id || ''}
                    onChange={(e) => setEditing({ ...editing, role_id: e.target.value })}
                    className="w-full px-3 py-1.5 rounded-md bg-[var(--bg-code)] border border-[var(--border-subtle)] text-[12.5px] text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)]"
                  >
                    <option value="">Auto (Orchestrator)</option>
                    {allRoles.map((r) => (
                      <option key={r.id} value={r.id}>
                        {r.name}
                      </option>
                    ))}
                  </select>
                </div>
              </div>

              <div className="space-y-1">
                <label className="text-[11.5px] text-[var(--text-secondary)]">Prompt</label>
                <textarea
                  required
                  rows={3}
                  value={editing.prompt}
                  onChange={(e) => setEditing({ ...editing, prompt: e.target.value })}
                  placeholder="Describe the workflow Mobius should execute…"
                  className="w-full px-3 py-2 rounded-md bg-[var(--bg-code)] border border-[var(--border-subtle)] text-[12.5px] text-[var(--text-primary)] resize-none focus:outline-none focus:border-[var(--accent)]"
                />
              </div>

              <div className="flex items-center justify-end gap-2">
                <button
                  type="button"
                  onClick={() => setEditing(null)}
                  className="px-3 py-1.5 rounded-md text-[12px] text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  className="px-4 py-1.5 rounded-md bg-[var(--accent)] hover:bg-[var(--accent-hover)] text-[var(--accent-fg)] text-[12px] font-medium cursor-pointer"
                >
                  Save automation
                </button>
              </div>
            </form>
          )}

          {/* List or Clean Empty State */}
          {loading ? (
            <div className="py-12 flex items-center justify-center gap-2 text-[12.5px] text-[var(--text-muted)]">
              <Loader2 className="w-4 h-4 animate-spin text-[var(--accent)]" />
              <span>Loading automations…</span>
            </div>
          ) : automations.length === 0 && !editing ? (
            <div className="py-10 space-y-6 animate-in">
              <div className="text-center space-y-2">
                <div className="w-11 h-11 mx-auto rounded-xl bg-[var(--bg-surface-2)] border border-[var(--border-subtle)] flex items-center justify-center text-[var(--text-muted)]">
                  <Zap className="w-5 h-5" />
                </div>
                <h2 className="text-[15px] font-semibold text-[var(--text-primary)]">
                  No automations yet
                </h2>
                <p className="text-[12.5px] text-[var(--text-secondary)] max-w-sm mx-auto">
                  Turn recurring reviews, test sweeps, or audits into one-click or scheduled Mobius runs.
                </p>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                {STARTER_TEMPLATES.map((tpl) => (
                  <button
                    key={tpl.name}
                    type="button"
                    onClick={() =>
                      setEditing({
                        name: tpl.name,
                        prompt: tpl.prompt,
                        work_dir: workDir,
                        role_id: tpl.role_id,
                        schedule: tpl.schedule,
                        enabled: true,
                      })
                    }
                    className="p-4 rounded-xl bg-[var(--bg-surface)] hover:bg-[var(--bg-hover)] border border-[var(--border-subtle)] hover:border-[var(--border-strong)] text-left space-y-1.5 transition-colors cursor-pointer"
                  >
                    <div className="text-[12.5px] font-medium text-[var(--text-primary)]">
                      {tpl.name}
                    </div>
                    <div className="text-[11.5px] text-[var(--text-muted)] line-clamp-2 leading-relaxed">
                      {tpl.prompt}
                    </div>
                  </button>
                ))}
              </div>
            </div>
          ) : (
            <div className="space-y-3">
              {automations.map((auto) => (
                <div
                  key={auto.id}
                  className="rounded-xl bg-[var(--bg-surface)] border border-[var(--border-subtle)] p-4 space-y-3"
                  style={{ boxShadow: 'var(--shadow-card)' }}
                >
                  <div className="flex items-start justify-between gap-3">
                    <div className="space-y-1 min-w-0">
                      <div className="flex items-center gap-2 flex-wrap">
                        <span className="text-[13.5px] font-semibold text-[var(--text-primary)]">
                          {auto.name}
                        </span>
                        <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-[var(--bg-surface-2)] text-[11px] font-mono text-[var(--text-secondary)]">
                          <Clock className="w-3 h-3 text-[var(--text-muted)]" />
                          {scheduleLabel(auto.schedule)}
                        </span>
                        <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-[var(--bg-surface-2)] text-[11px] font-mono text-[var(--text-muted)]">
                          <Folder className="w-3 h-3" />
                          {folderName(auto.work_dir)}
                        </span>
                        <span className="text-[11px] font-mono text-[var(--text-muted)]">
                          · {roleLabel(auto.role_id)}
                        </span>
                      </div>
                      <p className="text-[12.5px] text-[var(--text-secondary)] leading-relaxed">
                        {auto.prompt}
                      </p>
                    </div>

                    <div className="flex items-center gap-1.5 shrink-0">
                      {auto.schedule !== 'manual' && (
                        <button
                          type="button"
                          onClick={() => void toggleEnabled(auto)}
                          className={`px-2 py-1 rounded-md text-[11px] font-medium cursor-pointer border ${
                            auto.enabled
                              ? 'bg-[var(--emerald-soft)] text-[var(--emerald)] border-transparent'
                              : 'bg-[var(--bg-surface-2)] text-[var(--text-muted)] border-[var(--border-subtle)]'
                          }`}
                        >
                          {auto.enabled ? 'Active' : 'Paused'}
                        </button>
                      )}
                      <button
                        type="button"
                        disabled={runningId === auto.id}
                        onClick={() => void runNow(auto)}
                        className="inline-flex items-center gap-1 px-2.5 py-1 rounded-md bg-[var(--accent)] hover:bg-[var(--accent-hover)] disabled:opacity-40 text-[var(--accent-fg)] text-[11.5px] font-medium cursor-pointer"
                      >
                        {runningId === auto.id ? (
                          <Loader2 className="w-3 h-3 animate-spin" />
                        ) : (
                          <Play className="w-3 h-3 fill-current" />
                        )}
                        <span>Run</span>
                      </button>
                      <button
                        type="button"
                        onClick={() =>
                          setEditing({
                            id: auto.id,
                            name: auto.name,
                            prompt: auto.prompt,
                            work_dir: auto.work_dir,
                            role_id: auto.role_id,
                            schedule: auto.schedule,
                            enabled: auto.enabled,
                          })
                        }
                        aria-label="Edit automation"
                        className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] cursor-pointer"
                      >
                        <Pencil className="w-3.5 h-3.5" />
                      </button>
                      <button
                        type="button"
                        onClick={() => void remove(auto.id)}
                        aria-label="Delete automation"
                        className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-[var(--danger)] hover:bg-[var(--danger-soft)] cursor-pointer"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  </div>

                  {auto.runs.length > 0 && (
                    <div className="pt-2.5 border-t border-[var(--border-subtle)] flex items-center gap-2 flex-wrap text-[11px] font-mono">
                      <span className="text-[var(--text-muted)]">Recent runs:</span>
                      {auto.runs.slice(0, 4).map((r) => (
                        <button
                          key={r.id}
                          type="button"
                          disabled={!r.chat_id}
                          onClick={() => r.chat_id && onOpenChat(r.chat_id)}
                          className={`inline-flex items-center gap-1 px-2 py-0.5 rounded transition-colors ${
                            r.status === 'error'
                              ? 'bg-[var(--danger-soft)] text-[var(--danger)]'
                              : 'bg-[var(--bg-surface-2)] text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer'
                          }`}
                        >
                          <span>{formatRelativeTime(r.started_at, true) || 'now'}</span>
                          {r.chat_id && <ArrowRight className="w-2.5 h-2.5" />}
                        </button>
                      ))}
                    </div>
                  )}
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
