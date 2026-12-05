import React, { useCallback, useEffect, useState } from 'react';
import {
  ArrowRight,
  BookOpen,
  CheckCircle2,
  FileText,
  Globe,
  Folder,
  Pencil,
  Plus,
  Save,
  Shield,
  Sparkles,
  Trash2,
  Users,
  Wand2,
  X,
} from 'lucide-react';
import type {
  AgentLimits,
  CustomizationsState,
  CustomRule,
  SavedPrompt,
  TeamInfo,
  WorkspaceSensor,
} from '../types/workbench';
import { transport } from '../lib/transport';
import { AgentsView } from './AgentsView';

interface CustomizationsViewProps {
  workDir: string;
  teams: TeamInfo[];
  limits?: AgentLimits;
  onReloadRoles: () => Promise<void>;
  onJumpToRole: (roleID: string) => void;
  onUsePrompt: (content: string, roleID?: string) => void;
  onToast?: (msg: string) => void;
}

export const CustomizationsView: React.FC<CustomizationsViewProps> = ({
  workDir,
  teams,
  limits,
  onReloadRoles,
  onJumpToRole,
  onUsePrompt,
  onToast,
}) => {
  const [tab, setTab] = useState<'roles' | 'rules' | 'prompts' | 'sensors'>('roles');
  const [state, setState] = useState<CustomizationsState>({
    rules: [],
    prompts: [],
    sensors: [],
    limits: limits || { max_steps: 50, max_cost: 0, timeout_seconds: 300 },
    available_tools: [],
  });

  // Sensor form state
  const [editingSensorId, setEditingSensorId] = useState<string | null>(null);
  const [sensorFormOpen, setSensorFormOpen] = useState(false);
  const [sensorName, setSensorName] = useState('');
  const [sensorCmd, setSensorCmd] = useState('');
  const [detecting, setDetecting] = useState(false);

  // Editable guardrails state
  const [maxStepsInput, setMaxStepsInput] = useState(String(limits?.max_steps ?? 50));
  const [timeoutInput, setTimeoutInput] = useState(String(limits?.timeout_seconds ?? 300));
  const [savingLimits, setSavingLimits] = useState(false);

  // Rule form state
  const [editingRuleId, setEditingRuleId] = useState<string | null>(null);
  const [ruleFormOpen, setRuleFormOpen] = useState(false);
  const [ruleTitle, setRuleTitle] = useState('');
  const [ruleContent, setRuleContent] = useState('');
  const [ruleScope, setRuleScope] = useState<'workspace' | 'global'>('workspace');

  // Prompt form state
  const [editingPromptId, setEditingPromptId] = useState<string | null>(null);
  const [promptFormOpen, setPromptFormOpen] = useState(false);
  const [promptTitle, setPromptTitle] = useState('');
  const [promptContent, setPromptContent] = useState('');
  const [promptRoleId, setPromptRoleId] = useState('');

  const allRoles = teams.flatMap((t) => t.roles);

  const loadState = useCallback(async () => {
    try {
      const next = await transport.getCustomizations();
      setState(next);
      if (next.limits) {
        setMaxStepsInput(String(next.limits.max_steps || 50));
        setTimeoutInput(String(next.limits.timeout_seconds || 300));
      }
    } catch {
      // ignore
    }
  }, []);

  useEffect(() => {
    void loadState();
  }, [loadState, workDir]);

  const openNewRule = () => {
    setEditingRuleId(null);
    setRuleTitle('');
    setRuleContent('');
    setRuleScope('workspace');
    setRuleFormOpen(true);
  };

  const openEditRule = (r: CustomRule) => {
    setEditingRuleId(r.id);
    setRuleTitle(r.title);
    setRuleContent(r.content);
    setRuleScope(r.scope === 'global' ? 'global' : 'workspace');
    setRuleFormOpen(true);
  };

  const submitRule = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!ruleTitle.trim() || !ruleContent.trim()) return;
    try {
      const existing = state.rules.find((r) => r.id === editingRuleId);
      await transport.saveRule({
        id: editingRuleId || undefined,
        title: ruleTitle.trim(),
        content: ruleContent.trim(),
        scope: ruleScope,
        work_dir: ruleScope === 'workspace' ? workDir : '',
        enabled: existing ? existing.enabled : true,
      });
      setRuleFormOpen(false);
      await loadState();
      onToast?.(editingRuleId ? 'Updated rule' : 'Added rule');
    } catch (err) {
      onToast?.(err instanceof Error ? err.message : 'Failed to save rule');
    }
  };

  const toggleRule = async (r: CustomRule) => {
    try {
      await transport.saveRule({
        id: r.id,
        title: r.title,
        content: r.content,
        scope: r.scope === 'global' ? 'global' : 'workspace',
        work_dir: r.work_dir,
        enabled: !r.enabled,
      });
      await loadState();
    } catch {
      // ignore
    }
  };

  const removeRule = async (id: string) => {
    await transport.deleteRule(id);
    await loadState();
    onToast?.('Deleted rule');
  };

  const openNewPrompt = () => {
    setEditingPromptId(null);
    setPromptTitle('');
    setPromptContent('');
    setPromptRoleId('');
    setPromptFormOpen(true);
  };

  const openEditPrompt = (p: SavedPrompt) => {
    setEditingPromptId(p.id);
    setPromptTitle(p.title);
    setPromptContent(p.content);
    setPromptRoleId(p.role_id || '');
    setPromptFormOpen(true);
  };

  const submitPrompt = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!promptTitle.trim() || !promptContent.trim()) return;
    try {
      await transport.savePrompt({
        id: editingPromptId || undefined,
        title: promptTitle.trim(),
        content: promptContent.trim(),
        role_id: promptRoleId,
      });
      setPromptFormOpen(false);
      await loadState();
      onToast?.(editingPromptId ? 'Updated prompt' : 'Saved prompt');
    } catch (err) {
      onToast?.(err instanceof Error ? err.message : 'Failed to save prompt');
    }
  };

  const removePrompt = async (id: string) => {
    await transport.deletePrompt(id);
    await loadState();
    onToast?.('Deleted prompt');
  };

  const openNewSensor = () => {
    setEditingSensorId(null);
    setSensorName('');
    setSensorCmd('');
    setSensorFormOpen(true);
  };

  const openEditSensor = (s: WorkspaceSensor) => {
    setEditingSensorId(s.id);
    setSensorName(s.name);
    setSensorCmd(s.command);
    setSensorFormOpen(true);
  };

  const submitSensor = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!sensorName.trim() || !sensorCmd.trim()) return;
    try {
      const existing = state.sensors.find((x) => x.id === editingSensorId);
      await transport.saveSensor({
        id: editingSensorId || undefined,
        name: sensorName.trim(),
        command: sensorCmd.trim(),
        enabled: existing ? existing.enabled : true,
      });
      setSensorFormOpen(false);
      await loadState();
      onToast?.(editingSensorId ? 'Updated verification check' : 'Added verification check');
    } catch (err) {
      onToast?.(err instanceof Error ? err.message : 'Failed to save check');
    }
  };

  const toggleSensor = async (s: WorkspaceSensor) => {
    try {
      await transport.saveSensor({
        id: s.id,
        name: s.name,
        command: s.command,
        enabled: !s.enabled,
      });
      await loadState();
    } catch {
      // ignore
    }
  };

  const removeSensor = async (id: string) => {
    await transport.deleteSensor(id);
    await loadState();
    onToast?.('Removed verification check');
  };

  const runDetectSensors = async () => {
    setDetecting(true);
    try {
      const list = await transport.detectSensors();
      await loadState();
      onToast?.(
        list.length > 0
          ? `Detected ${list.length} verification ${list.length === 1 ? 'check' : 'checks'}`
          : 'No standard build/test files found — add a custom check'
      );
    } catch (err) {
      onToast?.(err instanceof Error ? err.message : 'Auto-detect failed');
    } finally {
      setDetecting(false);
    }
  };

  const submitGuardrails = async (e: React.FormEvent) => {
    e.preventDefault();
    const steps = parseInt(maxStepsInput, 10);
    const timeout = parseInt(timeoutInput, 10);
    if (Number.isNaN(steps) || Number.isNaN(timeout)) return;
    setSavingLimits(true);
    try {
      await transport.saveGuardrails(steps, timeout);
      await loadState();
      onToast?.('Saved execution guardrails');
    } catch (err) {
      onToast?.(err instanceof Error ? err.message : 'Invalid guardrail values');
    } finally {
      setSavingLimits(false);
    }
  };

  const workspaceName = workDir.split('/').filter(Boolean).pop() || workDir;

  return (
    <div className="flex-1 flex flex-col min-h-0 bg-[var(--bg-canvas)] overflow-hidden">
      {/* Clean 4-Tab Customizations Bar */}
      <div className="h-10 shrink-0 px-4 flex items-center gap-1 border-b border-[var(--border-subtle)] select-none overflow-x-auto">
        <TabBtn
          active={tab === 'roles'}
          icon={<Users className="w-3.5 h-3.5" />}
          label="Roles & Teams"
          count={allRoles.length}
          onClick={() => setTab('roles')}
        />
        <TabBtn
          active={tab === 'rules'}
          icon={<BookOpen className="w-3.5 h-3.5" />}
          label="Rules"
          count={state.rules.length}
          onClick={() => setTab('rules')}
        />
        <TabBtn
          active={tab === 'prompts'}
          icon={<Sparkles className="w-3.5 h-3.5" />}
          label="Prompts"
          count={state.prompts.length}
          onClick={() => setTab('prompts')}
        />
        <TabBtn
          active={tab === 'sensors'}
          icon={<Shield className="w-3.5 h-3.5" />}
          label="Checks"
          count={state.sensors.filter((s) => s.enabled).length}
          onClick={() => setTab('sensors')}
        />
      </div>

      {tab === 'roles' && (
        <AgentsView
          teams={teams}
          availableTools={state.available_tools}
          onReloadRoles={onReloadRoles}
          onJumpToRole={onJumpToRole}
          onToast={onToast}
        />
      )}

      {tab === 'rules' && (
        <div className="flex-1 overflow-y-auto px-8 py-7">
          <div className="max-w-[740px] mx-auto space-y-5 animate-in">
            <div className="flex items-center justify-between gap-4">
              <div>
                <h2 className="font-display text-[19px] font-semibold text-[var(--text-primary)]">
                  Rules
                </h2>
                <p className="text-[12.5px] text-[var(--text-secondary)] mt-0.5">
                  Enabled rules are automatically injected into agent turns alongside <span className="font-mono">AGENTS.md</span>.
                </p>
              </div>
              <button
                type="button"
                onClick={openNewRule}
                className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-[var(--accent)] hover:bg-[var(--accent-hover)] text-[var(--accent-fg)] text-[12px] font-semibold transition-colors cursor-pointer shrink-0"
              >
                <Plus className="w-3.5 h-3.5" />
                <span>Add rule</span>
              </button>
            </div>

            {ruleFormOpen && (
              <form
                onSubmit={submitRule}
                className="p-4 rounded-xl bg-[var(--bg-surface)] border border-[var(--border-strong)] space-y-3 animate-in"
              >
                <div className="flex items-center justify-between">
                  <span className="text-[12.5px] font-semibold text-[var(--text-primary)]">
                    {editingRuleId ? 'Edit rule' : 'New rule'}
                  </span>
                  <button
                    type="button"
                    onClick={() => setRuleFormOpen(false)}
                    className="p-1 rounded hover:bg-[var(--bg-hover)] text-[var(--text-muted)] cursor-pointer"
                  >
                    <X className="w-3.5 h-3.5" />
                  </button>
                </div>

                <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                  <input
                    type="text"
                    value={ruleTitle}
                    onChange={(e) => setRuleTitle(e.target.value)}
                    placeholder="Rule title (e.g. Strict error handling)"
                    autoFocus
                    className="sm:col-span-2 px-3 py-2 rounded-lg bg-[var(--bg-canvas)] border border-[var(--border-subtle)] text-[12.5px] text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)]"
                  />
                  <select
                    value={ruleScope}
                    onChange={(e) => setRuleScope(e.target.value === 'global' ? 'global' : 'workspace')}
                    className="px-3 py-2 rounded-lg bg-[var(--bg-canvas)] border border-[var(--border-subtle)] text-[12px] text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)]"
                  >
                    <option value="workspace">This workspace</option>
                    <option value="global">Global (all projects)</option>
                  </select>
                </div>

                <textarea
                  value={ruleContent}
                  onChange={(e) => setRuleContent(e.target.value)}
                  rows={4}
                  placeholder="Write the rule instructions the agents must follow…"
                  className="w-full p-3 rounded-lg bg-[var(--bg-canvas)] border border-[var(--border-subtle)] text-[12.5px] font-mono text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)] resize-y"
                />

                <div className="flex justify-end gap-2">
                  <button
                    type="button"
                    onClick={() => setRuleFormOpen(false)}
                    className="px-3 py-1.5 rounded-lg text-[12px] text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] cursor-pointer"
                  >
                    Cancel
                  </button>
                  <button
                    type="submit"
                    disabled={!ruleTitle.trim() || !ruleContent.trim()}
                    className="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-lg bg-[var(--accent)] hover:bg-[var(--accent-hover)] disabled:opacity-40 text-[var(--accent-fg)] text-[12px] font-semibold cursor-pointer"
                  >
                    <Save className="w-3.5 h-3.5" />
                    <span>Save rule</span>
                  </button>
                </div>
              </form>
            )}

            {state.rules.length === 0 && !ruleFormOpen ? (
              <div className="p-8 rounded-xl border border-dashed border-[var(--border-strong)] text-center space-y-2">
                <BookOpen className="w-6 h-6 text-[var(--text-muted)] mx-auto opacity-60" />
                <div className="text-[13px] font-medium text-[var(--text-primary)]">No custom rules yet</div>
                <p className="text-[12px] text-[var(--text-muted)] max-w-sm mx-auto">
                  Add coding standards, architectural rules, or testing policies that apply automatically across runs.
                </p>
              </div>
            ) : (
              <div className="space-y-2.5">
                {state.rules.map((r) => (
                  <div
                    key={r.id}
                    className={`p-4 rounded-xl border transition-colors ${
                      r.enabled
                        ? 'bg-[var(--bg-surface)] border-[var(--border-subtle)]'
                        : 'bg-[var(--bg-surface-2)]/30 border-[var(--border-subtle)] opacity-65'
                    }`}
                  >
                    <div className="flex items-start justify-between gap-3">
                      <div className="min-w-0 space-y-1">
                        <div className="flex items-center gap-2 flex-wrap">
                          <span className="text-[13px] font-semibold text-[var(--text-primary)]">
                            {r.title}
                          </span>
                          <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-[var(--bg-surface-2)] text-[10px] font-mono text-[var(--text-muted)]">
                            {r.scope === 'global' ? (
                              <>
                                <Globe className="w-2.5 h-2.5" /> global
                              </>
                            ) : (
                              <>
                                <Folder className="w-2.5 h-2.5" />{' '}
                                {(r.work_dir || workDir).split('/').filter(Boolean).pop()}
                              </>
                            )}
                          </span>
                        </div>
                        <p className="text-[12px] font-mono text-[var(--text-secondary)] whitespace-pre-wrap leading-relaxed">
                          {r.content}
                        </p>
                      </div>

                      <div className="flex items-center gap-1 shrink-0">
                        <button
                          type="button"
                          onClick={() => void toggleRule(r)}
                          className={`px-2 py-0.5 rounded-full text-[10.5px] font-mono font-medium cursor-pointer transition-colors ${
                            r.enabled
                              ? 'bg-[var(--emerald-soft)] text-[var(--emerald)]'
                              : 'bg-[var(--bg-surface-2)] text-[var(--text-muted)]'
                          }`}
                        >
                          {r.enabled ? 'On' : 'Off'}
                        </button>
                        <button
                          type="button"
                          onClick={() => openEditRule(r)}
                          title="Edit rule"
                          className="p-1.5 rounded-md hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
                        >
                          <Pencil className="w-3.5 h-3.5" />
                        </button>
                        <button
                          type="button"
                          onClick={() => void removeRule(r.id)}
                          title="Delete rule"
                          className="p-1.5 rounded-md hover:bg-[var(--danger-soft)] text-[var(--text-muted)] hover:text-[var(--danger)] cursor-pointer"
                        >
                          <Trash2 className="w-3.5 h-3.5" />
                        </button>
                      </div>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>
      )}

      {tab === 'prompts' && (
        <div className="flex-1 overflow-y-auto px-8 py-7">
          <div className="max-w-[740px] mx-auto space-y-5 animate-in">
            <div className="flex items-center justify-between gap-4">
              <div>
                <h2 className="font-display text-[19px] font-semibold text-[var(--text-primary)]">
                  Saved Prompts
                </h2>
                <p className="text-[12.5px] text-[var(--text-secondary)] mt-0.5">
                  Build reusable prompt templates and launch them into any conversation with one click.
                </p>
              </div>
              <button
                type="button"
                onClick={openNewPrompt}
                className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-[var(--accent)] hover:bg-[var(--accent-hover)] text-[var(--accent-fg)] text-[12px] font-semibold transition-colors cursor-pointer shrink-0"
              >
                <Plus className="w-3.5 h-3.5" />
                <span>Add prompt</span>
              </button>
            </div>

            {promptFormOpen && (
              <form
                onSubmit={submitPrompt}
                className="p-4 rounded-xl bg-[var(--bg-surface)] border border-[var(--border-strong)] space-y-3 animate-in"
              >
                <div className="flex items-center justify-between">
                  <span className="text-[12.5px] font-semibold text-[var(--text-primary)]">
                    {editingPromptId ? 'Edit prompt' : 'New prompt'}
                  </span>
                  <button
                    type="button"
                    onClick={() => setPromptFormOpen(false)}
                    className="p-1 rounded hover:bg-[var(--bg-hover)] text-[var(--text-muted)] cursor-pointer"
                  >
                    <X className="w-3.5 h-3.5" />
                  </button>
                </div>

                <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                  <input
                    type="text"
                    value={promptTitle}
                    onChange={(e) => setPromptTitle(e.target.value)}
                    placeholder="Prompt title (e.g. Race Condition Audit)"
                    autoFocus
                    className="sm:col-span-2 px-3 py-2 rounded-lg bg-[var(--bg-canvas)] border border-[var(--border-subtle)] text-[12.5px] text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)]"
                  />
                  <select
                    value={promptRoleId}
                    onChange={(e) => setPromptRoleId(e.target.value)}
                    className="px-3 py-2 rounded-lg bg-[var(--bg-canvas)] border border-[var(--border-subtle)] text-[12px] text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)]"
                  >
                    <option value="">Any role (Auto)</option>
                    {allRoles.map((r) => (
                      <option key={r.id} value={r.id}>
                        {r.name}
                      </option>
                    ))}
                  </select>
                </div>

                <textarea
                  value={promptContent}
                  onChange={(e) => setPromptContent(e.target.value)}
                  rows={5}
                  placeholder="Write your reusable prompt template…"
                  className="w-full p-3 rounded-lg bg-[var(--bg-canvas)] border border-[var(--border-subtle)] text-[12.5px] font-mono text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)] resize-y"
                />

                <div className="flex justify-end gap-2">
                  <button
                    type="button"
                    onClick={() => setPromptFormOpen(false)}
                    className="px-3 py-1.5 rounded-lg text-[12px] text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] cursor-pointer"
                  >
                    Cancel
                  </button>
                  <button
                    type="submit"
                    disabled={!promptTitle.trim() || !promptContent.trim()}
                    className="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-lg bg-[var(--accent)] hover:bg-[var(--accent-hover)] disabled:opacity-40 text-[var(--accent-fg)] text-[12px] font-semibold cursor-pointer"
                  >
                    <Save className="w-3.5 h-3.5" />
                    <span>Save prompt</span>
                  </button>
                </div>
              </form>
            )}

            {state.prompts.length === 0 && !promptFormOpen ? (
              <div className="p-8 rounded-xl border border-dashed border-[var(--border-strong)] text-center space-y-2">
                <FileText className="w-6 h-6 text-[var(--text-muted)] mx-auto opacity-60" />
                <div className="text-[13px] font-medium text-[var(--text-primary)]">No saved prompts yet</div>
                <p className="text-[12px] text-[var(--text-muted)] max-w-sm mx-auto">
                  Save frequently used review, refactor, or debugging prompts and assign them to specific roles.
                </p>
              </div>
            ) : (
              <div className="space-y-2.5">
                {state.prompts.map((p) => {
                  const role = allRoles.find((r) => r.id === p.role_id);
                  return (
                    <div
                      key={p.id}
                      className="p-4 rounded-xl bg-[var(--bg-surface)] border border-[var(--border-subtle)] space-y-2"
                    >
                      <div className="flex items-start justify-between gap-3">
                        <div className="min-w-0 space-y-1">
                          <div className="flex items-center gap-2 flex-wrap">
                            <span className="text-[13px] font-semibold text-[var(--text-primary)]">
                              {p.title}
                            </span>
                            {role && (
                              <span className="px-1.5 py-0.5 rounded bg-[var(--accent-soft)] text-[var(--accent)] text-[10px] font-mono">
                                *{role.name}
                              </span>
                            )}
                          </div>
                          <p className="text-[12px] font-mono text-[var(--text-secondary)] whitespace-pre-wrap leading-relaxed">
                            {p.content}
                          </p>
                        </div>

                        <div className="flex items-center gap-1 shrink-0">
                          <button
                            type="button"
                            onClick={() => onUsePrompt(p.content, p.role_id)}
                            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-md bg-[var(--bg-surface-2)] hover:bg-[var(--bg-hover)] border border-[var(--border-subtle)] text-[11.5px] font-medium text-[var(--text-primary)] cursor-pointer"
                          >
                            <span>Use</span>
                            <ArrowRight className="w-3 h-3" />
                          </button>
                          <button
                            type="button"
                            onClick={() => openEditPrompt(p)}
                            title="Edit prompt"
                            className="p-1.5 rounded-md hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
                          >
                            <Pencil className="w-3.5 h-3.5" />
                          </button>
                          <button
                            type="button"
                            onClick={() => void removePrompt(p.id)}
                            title="Delete prompt"
                            className="p-1.5 rounded-md hover:bg-[var(--danger-soft)] text-[var(--text-muted)] hover:text-[var(--danger)] cursor-pointer"
                          >
                            <Trash2 className="w-3.5 h-3.5" />
                          </button>
                        </div>
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      )}

      {tab === 'sensors' && (
        <div className="flex-1 overflow-y-auto px-8 py-7">
          <div className="max-w-[740px] mx-auto space-y-7 animate-in">
            {/* Universal Per-Workspace Verification Checks */}
            <section className="space-y-4">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div>
                  <h2 className="font-display text-[19px] font-semibold text-[var(--text-primary)]">
                    Verification Checks · <span className="font-mono text-[16px]">{workspaceName}</span>
                  </h2>
                  <p className="text-[12.5px] text-[var(--text-secondary)] mt-0.5">
                    Post-edit build, test, or lint commands run automatically for <span className="font-mono">{workspaceName}</span> whenever an agent edits code. Works with Go, Node, TypeScript, Python, Rust, or any custom command.
                  </p>
                </div>

                <div className="flex items-center gap-1.5 shrink-0">
                  <button
                    type="button"
                    onClick={() => void runDetectSensors()}
                    disabled={detecting}
                    title="Auto-detect build, test & lint commands from project files"
                    className="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg bg-[var(--bg-surface)] hover:bg-[var(--bg-hover)] border border-[var(--border-subtle)] text-[12px] font-medium text-[var(--text-primary)] transition-colors cursor-pointer"
                  >
                    <Wand2 className="w-3.5 h-3.5 text-[var(--accent)]" />
                    <span>{detecting ? 'Detecting…' : 'Auto-detect'}</span>
                  </button>
                  <button
                    type="button"
                    onClick={openNewSensor}
                    className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-[var(--accent)] hover:bg-[var(--accent-hover)] text-[var(--accent-fg)] text-[12px] font-semibold transition-colors cursor-pointer"
                  >
                    <Plus className="w-3.5 h-3.5" />
                    <span>Add check</span>
                  </button>
                </div>
              </div>

              {sensorFormOpen && (
                <form
                  onSubmit={submitSensor}
                  className="p-4 rounded-xl bg-[var(--bg-surface)] border border-[var(--border-strong)] space-y-3 animate-in"
                >
                  <div className="flex items-center justify-between">
                    <span className="text-[12.5px] font-semibold text-[var(--text-primary)]">
                      {editingSensorId ? 'Edit verification check' : `New check for ${workspaceName}`}
                    </span>
                    <button
                      type="button"
                      onClick={() => setSensorFormOpen(false)}
                      className="p-1 rounded hover:bg-[var(--bg-hover)] text-[var(--text-muted)] cursor-pointer"
                    >
                      <X className="w-3.5 h-3.5" />
                    </button>
                  </div>

                  <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                    <input
                      type="text"
                      value={sensorName}
                      onChange={(e) => setSensorName(e.target.value)}
                      placeholder="Name (e.g. Test, Typecheck)"
                      autoFocus
                      className="px-3 py-2 rounded-lg bg-[var(--bg-canvas)] border border-[var(--border-subtle)] text-[12.5px] text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)]"
                    />
                    <input
                      type="text"
                      value={sensorCmd}
                      onChange={(e) => setSensorCmd(e.target.value)}
                      placeholder="Command (e.g. pytest -q, npm test, cargo check)"
                      className="sm:col-span-2 px-3 py-2 rounded-lg bg-[var(--bg-canvas)] border border-[var(--border-subtle)] text-[12.5px] font-mono text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)]"
                    />
                  </div>

                  <div className="flex justify-end gap-2">
                    <button
                      type="button"
                      onClick={() => setSensorFormOpen(false)}
                      className="px-3 py-1.5 rounded-lg text-[12px] text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] cursor-pointer"
                    >
                      Cancel
                    </button>
                    <button
                      type="submit"
                      disabled={!sensorName.trim() || !sensorCmd.trim()}
                      className="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-lg bg-[var(--accent)] hover:bg-[var(--accent-hover)] disabled:opacity-40 text-[var(--accent-fg)] text-[12px] font-semibold cursor-pointer"
                    >
                      <Save className="w-3.5 h-3.5" />
                      <span>Save check</span>
                    </button>
                  </div>
                </form>
              )}

              {state.sensors.length > 0 ? (
                <div className="rounded-xl bg-[var(--bg-surface)] border border-[var(--border-subtle)] divide-y divide-[var(--border-subtle)] overflow-hidden">
                  {state.sensors.map((s) => (
                    <div
                      key={s.id}
                      className={`px-4 py-3 flex items-center justify-between gap-3 transition-opacity ${
                        s.enabled ? '' : 'opacity-55'
                      }`}
                    >
                      <div className="flex items-center gap-2.5 min-w-0">
                        <CheckCircle2
                          className={`w-4 h-4 shrink-0 ${
                            s.enabled ? 'text-[var(--emerald)]' : 'text-[var(--text-muted)]'
                          }`}
                        />
                        <span className="text-[12px] font-semibold text-[var(--text-primary)] shrink-0">
                          {s.name}
                        </span>
                        <span className="text-[12px] font-mono text-[var(--text-secondary)] truncate">
                          {s.command}
                        </span>
                      </div>

                      <div className="flex items-center gap-1 shrink-0">
                        <button
                          type="button"
                          onClick={() => void toggleSensor(s)}
                          className={`px-2 py-0.5 rounded-full text-[10.5px] font-mono font-medium cursor-pointer transition-colors ${
                            s.enabled
                              ? 'bg-[var(--emerald-soft)] text-[var(--emerald)]'
                              : 'bg-[var(--bg-surface-2)] text-[var(--text-muted)]'
                          }`}
                        >
                          {s.enabled ? 'On' : 'Off'}
                        </button>
                        <button
                          type="button"
                          onClick={() => openEditSensor(s)}
                          title="Edit check"
                          className="p-1.5 rounded-md hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
                        >
                          <Pencil className="w-3.5 h-3.5" />
                        </button>
                        <button
                          type="button"
                          onClick={() => void removeSensor(s.id)}
                          title="Delete check"
                          className="p-1.5 rounded-md hover:bg-[var(--danger-soft)] text-[var(--text-muted)] hover:text-[var(--danger)] cursor-pointer"
                        >
                          <Trash2 className="w-3.5 h-3.5" />
                        </button>
                      </div>
                    </div>
                  ))}
                </div>
              ) : (
                !sensorFormOpen && (
                  <div className="p-6 rounded-xl border border-dashed border-[var(--border-strong)] text-center space-y-2">
                    <Shield className="w-5 h-5 text-[var(--text-muted)] mx-auto opacity-60" />
                    <div className="text-[13px] font-medium text-[var(--text-primary)]">
                      No verification checks configured for {workspaceName}
                    </div>
                    <p className="text-[12px] text-[var(--text-muted)] max-w-sm mx-auto">
                      Click <span className="font-medium text-[var(--text-secondary)]">Auto-detect</span> to scan project files, or add any custom build/test command.
                    </p>
                  </div>
                )
              )}
            </section>

            {/* Editable Global Execution Guardrails */}
            <section className="space-y-3 pt-5 border-t border-[var(--border-subtle)]">
              <div>
                <div className="text-[13px] font-semibold text-[var(--text-primary)]">
                  Execution Guardrails
                </div>
                <p className="text-[12px] text-[var(--text-secondary)] mt-0.5">
                  Applies across all workspaces and projects.
                </p>
              </div>
              <form
                onSubmit={submitGuardrails}
                className="p-4 rounded-xl bg-[var(--bg-surface)] border border-[var(--border-subtle)] flex flex-wrap items-end gap-4"
              >
                <label className="space-y-1.5 flex-1 min-w-[150px]">
                  <span className="text-[11.5px] font-medium text-[var(--text-secondary)]">
                    Max steps / turn
                  </span>
                  <input
                    type="number"
                    min={1}
                    max={300}
                    value={maxStepsInput}
                    onChange={(e) => setMaxStepsInput(e.target.value)}
                    className="w-full px-3 py-2 rounded-lg bg-[var(--bg-canvas)] border border-[var(--border-subtle)] font-mono text-[13px] text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)]"
                  />
                </label>

                <label className="space-y-1.5 flex-1 min-w-[150px]">
                  <span className="text-[11.5px] font-medium text-[var(--text-secondary)]">
                    Turn timeout (seconds)
                  </span>
                  <input
                    type="number"
                    min={10}
                    max={3600}
                    value={timeoutInput}
                    onChange={(e) => setTimeoutInput(e.target.value)}
                    className="w-full px-3 py-2 rounded-lg bg-[var(--bg-canvas)] border border-[var(--border-subtle)] font-mono text-[13px] text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)]"
                  />
                </label>

                <button
                  type="submit"
                  disabled={savingLimits}
                  className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg bg-[var(--accent)] hover:bg-[var(--accent-hover)] disabled:opacity-40 text-[var(--accent-fg)] text-[12px] font-semibold transition-colors cursor-pointer"
                >
                  <Save className="w-3.5 h-3.5" />
                  <span>{savingLimits ? 'Saving…' : 'Save limits'}</span>
                </button>
              </form>
            </section>
          </div>
        </div>
      )}
    </div>
  );
};

const TabBtn: React.FC<{
  active: boolean;
  icon: React.ReactNode;
  label: string;
  count?: number;
  onClick: () => void;
}> = ({ active, icon, label, count, onClick }) => (
  <button
    type="button"
    onClick={onClick}
    className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md text-[12px] font-medium transition-colors cursor-pointer shrink-0 ${
      active
        ? 'bg-[var(--bg-active)] text-[var(--text-primary)]'
        : 'text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)]'
    }`}
  >
    {icon}
    <span>{label}</span>
    {typeof count === 'number' && count > 0 && (
      <span className="text-[10.5px] font-mono text-[var(--text-muted)] tabular-nums">{count}</span>
    )}
  </button>
);
