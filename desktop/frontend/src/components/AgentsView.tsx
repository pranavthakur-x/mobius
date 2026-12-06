import React, { useEffect, useMemo, useState } from 'react';
import {
  ArrowRight,
  Check,
  Copy,
  Eye,
  FolderPlus,
  Loader2,
  Lock,
  Pencil,
  Plus,
  RefreshCw,
  Save,
  ShieldCheck,
  Terminal,
  Trash2,
  UserPlus,
  Users,
} from 'lucide-react';
import type { RoleInfo, TeamInfo, ToolOption } from '../types/workbench';
import { transport } from '../lib/transport';

interface AgentsViewProps {
  teams: TeamInfo[];
  availableTools: ToolOption[];
  onReloadRoles: () => Promise<void>;
  onJumpToRole: (roleID: string) => void;
  onToast?: (msg: string) => void;
}

function roleDotColor(roleId: string): string {
  const id = roleId.toLowerCase();
  if (id.includes('review') || id.includes('sec')) return 'var(--violet)';
  if (id.includes('product') || id.includes('design')) return 'var(--amber)';
  if (id.includes('engineer') || id.includes('software') || id.includes('dev')) return 'var(--accent)';
  return 'var(--emerald)';
}

function slugifyId(text: string): string {
  return text
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9_-]+/g, '_')
    .replace(/^[_-]+|[_-]+$/g, '');
}

const FALLBACK_TOOLS: ToolOption[] = [
  { id: 'view_file', category: 'read', description: 'Read files & inspect line ranges in the workspace' },
  { id: 'list_dir', category: 'read', description: 'Browse directories and project file structure' },
  { id: 'grep_search', category: 'read', description: 'Search code and text patterns across files' },
  { id: 'edit_file', category: 'write', description: 'Apply targeted surgical edits to existing files' },
  { id: 'write_file', category: 'write', description: 'Create new files or overwrite file contents' },
  { id: 'run_command', category: 'exec', description: 'Run shell commands, builds, linters, and tests' },
];

type StudioMode =
  | { kind: 'role'; roleId: string }
  | { kind: 'new-role'; defaultDept: string }
  | { kind: 'team'; teamId?: string };

export const AgentsView: React.FC<AgentsViewProps> = ({
  teams,
  availableTools,
  onReloadRoles,
  onJumpToRole,
  onToast,
}) => {
  const toolCatalog = availableTools.length > 0 ? availableTools : FALLBACK_TOOLS;
  const allRoles = useMemo(() => teams.flatMap((t) => t.roles), [teams]);

  const [mode, setMode] = useState<StudioMode>(() =>
    allRoles[0] ? { kind: 'role', roleId: allRoles[0].id } : { kind: 'new-role', defaultDept: 'engineering' }
  );
  const [reloading, setReloading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [copiedPrompt, setCopiedPrompt] = useState(false);

  // Role form fields
  const [rId, setRId] = useState('');
  const [rName, setRName] = useState('');
  const [rDesc, setRDesc] = useState('');
  const [rDept, setRDept] = useState('engineering');
  const [rSystem, setRSystem] = useState('');
  const [rTools, setRTools] = useState<string[]>(['view_file', 'list_dir', 'grep_search']);

  // Team form fields
  const [tId, setTId] = useState('');
  const [tName, setTName] = useState('');
  const [tRoles, setTRoles] = useState<string[]>([]);
  const [tLead, setTLead] = useState('');

  const selectedEntry = useMemo(() => {
    if (mode.kind !== 'role') return null;
    for (const team of teams) {
      const role = team.roles.find((r) => r.id === mode.roleId);
      if (role) return { team, role };
    }
    return null;
  }, [teams, mode]);

  const selectedTeam = useMemo(() => {
    if (mode.kind !== 'team' || !mode.teamId) return null;
    return teams.find((t) => t.id === mode.teamId) ?? null;
  }, [teams, mode]);

  // Keep form synced with selected role / new role / team mode.
  useEffect(() => {
    setErrorMsg('');
    setConfirmDelete(false);
    if (mode.kind === 'role') {
      if (selectedEntry) {
        setRId(selectedEntry.role.id);
        setRName(selectedEntry.role.name);
        setRDesc(selectedEntry.role.description || '');
        setRDept(selectedEntry.team.id);
        setRSystem(selectedEntry.role.system || '');
        setRTools(selectedEntry.role.tools || []);
      } else if (allRoles.length > 0) {
        setMode({ kind: 'role', roleId: allRoles[0].id });
      }
    } else if (mode.kind === 'new-role') {
      setRId('');
      setRName('');
      setRDesc('');
      setRDept(mode.defaultDept || teams[0]?.id || 'engineering');
      setRSystem(
        'You are a specialized teammate in Mobius. Inspect the codebase before making changes, follow repository conventions, and verify your work.'
      );
      setRTools(['view_file', 'list_dir', 'grep_search']);
    } else if (mode.kind === 'team') {
      if (selectedTeam) {
        setTId(selectedTeam.id);
        setTName(selectedTeam.name);
        setTRoles(selectedTeam.roles.map((r) => r.id));
        setTLead(selectedTeam.default_lead || selectedTeam.roles[0]?.id || '');
      } else {
        setTId('');
        setTName('');
        setTRoles(allRoles[0] ? [allRoles[0].id] : []);
        setTLead(allRoles[0]?.id ?? '');
      }
    }
  }, [mode, selectedEntry, selectedTeam, allRoles, teams]);

  const toggleTool = (toolId: string) => {
    setRTools((prev) =>
      prev.includes(toolId) ? prev.filter((x) => x !== toolId) : [...prev, toolId]
    );
  };

  const applyToolPreset = (preset: 'read' | 'write' | 'full') => {
    if (preset === 'read') {
      setRTools(toolCatalog.filter((t) => t.category === 'read').map((t) => t.id));
    } else if (preset === 'write') {
      setRTools(toolCatalog.filter((t) => t.category !== 'exec').map((t) => t.id));
    } else {
      setRTools(toolCatalog.map((t) => t.id));
    }
  };

  const handleSaveRole = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrorMsg('');
    const finalId = mode.kind === 'new-role' ? slugifyId(rId || rName) : rId;
    if (!finalId) {
      setErrorMsg('Role name / ID is required');
      return;
    }
    if (!rName.trim()) {
      setErrorMsg('Role name is required');
      return;
    }
    if (rTools.length === 0) {
      setErrorMsg('Grant at least one tool to this role');
      return;
    }
    setSaving(true);
    try {
      await transport.saveRole({
        id: finalId,
        name: rName.trim(),
        description: rDesc.trim(),
        department: rDept.trim() || 'engineering',
        system: rSystem.trim(),
        tools: rTools,
      });
      await onReloadRoles();
      setMode({ kind: 'role', roleId: finalId });
      onToast?.(mode.kind === 'new-role' ? `Created role ${rName.trim()}` : `Saved role ${rName.trim()}`);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Failed to save role');
    } finally {
      setSaving(false);
    }
  };

  const handleDeleteRole = async () => {
    if (!selectedEntry) return;
    if (!confirmDelete) {
      setConfirmDelete(true);
      return;
    }
    setSaving(true);
    try {
      await transport.deleteRole(selectedEntry.role.id);
      await onReloadRoles();
      setConfirmDelete(false);
      onToast?.(`Deleted role ${selectedEntry.role.name}`);
      const nextRole = allRoles.find((r) => r.id !== selectedEntry.role.id);
      if (nextRole) setMode({ kind: 'role', roleId: nextRole.id });
      else setMode({ kind: 'new-role', defaultDept: 'engineering' });
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Failed to delete role');
    } finally {
      setSaving(false);
    }
  };

  const handleSaveTeam = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrorMsg('');
    const finalId = selectedTeam ? selectedTeam.id : slugifyId(tId || tName);
    if (!finalId || !tName.trim()) {
      setErrorMsg('Team name is required');
      return;
    }
    if (tRoles.length === 0) {
      setErrorMsg('Assign at least one role to this team');
      return;
    }
    setSaving(true);
    try {
      await transport.saveTeam({
        id: finalId,
        name: tName.trim(),
        roles: tRoles,
        default_lead: tRoles.includes(tLead) ? tLead : tRoles[0],
      });
      await onReloadRoles();
      setMode({ kind: 'team', teamId: finalId });
      onToast?.(selectedTeam ? `Updated team ${tName.trim()}` : `Created team ${tName.trim()}`);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Failed to save team');
    } finally {
      setSaving(false);
    }
  };

  const handleDeleteTeam = async () => {
    if (!selectedTeam) return;
    if (!confirmDelete) {
      setConfirmDelete(true);
      return;
    }
    setSaving(true);
    try {
      await transport.deleteTeam(selectedTeam.id);
      await onReloadRoles();
      setConfirmDelete(false);
      onToast?.(`Deleted team ${selectedTeam.name}`);
      if (allRoles[0]) setMode({ kind: 'role', roleId: allRoles[0].id });
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Failed to delete team');
    } finally {
      setSaving(false);
    }
  };

  const isReadOnlyRole = !rTools.some((t) => t === 'edit_file' || t === 'write_file' || t === 'run_command');

  return (
    <div className="flex-1 flex min-h-0 bg-[var(--bg-canvas)] overflow-hidden">
      {/* Left Master Sidebar: Teams + Roles + Create Buttons */}
      <aside className="w-[265px] shrink-0 border-r border-[var(--border-subtle)] bg-[var(--bg-surface-2)]/40 flex flex-col select-none">
        <div className="px-3 py-2.5 border-b border-[var(--border-subtle)] flex items-center justify-between gap-1.5">
          <div className="flex items-center gap-1">
            <button
              type="button"
              onClick={() =>
                setMode({
                  kind: 'new-role',
                  defaultDept: selectedEntry?.team.id || teams[0]?.id || 'engineering',
                })
              }
              className="inline-flex items-center gap-1 px-2 py-1 rounded-md bg-[var(--accent)] hover:bg-[var(--accent-hover)] text-[var(--accent-fg)] text-[11.5px] font-medium transition-colors cursor-pointer"
            >
              <UserPlus className="w-3 h-3" />
              <span>New Role</span>
            </button>
            <button
              type="button"
              onClick={() => setMode({ kind: 'team' })}
              className="inline-flex items-center gap-1 px-2 py-1 rounded-md bg-[var(--bg-surface)] hover:bg-[var(--bg-hover)] border border-[var(--border-subtle)] text-[11.5px] font-medium text-[var(--text-primary)] transition-colors cursor-pointer"
            >
              <FolderPlus className="w-3 h-3" />
              <span>New Team</span>
            </button>
          </div>

          <button
            type="button"
            onClick={async () => {
              setReloading(true);
              try {
                await onReloadRoles();
              } finally {
                setReloading(false);
              }
            }}
            disabled={reloading}
            title="Reload YAML roles & teams from disk"
            className="p-1.5 rounded-md hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-primary)] transition-colors cursor-pointer"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${reloading ? 'animate-spin' : ''}`} />
          </button>
        </div>

        <div className="flex-1 overflow-y-auto p-2.5 space-y-4">
          {teams.map((team) => {
            const teamEditing = mode.kind === 'team' && mode.teamId === team.id;
            return (
              <div key={team.id} className="space-y-1">
                <div
                  className={`group px-2 py-1 rounded-md flex items-center justify-between gap-1 text-[10.5px] font-mono uppercase tracking-[0.07em] transition-colors ${
                    teamEditing
                      ? 'bg-[var(--bg-active)] text-[var(--text-primary)]'
                      : 'text-[var(--text-muted)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'
                  }`}
                >
                  <button
                    type="button"
                    onClick={() => setMode({ kind: 'team', teamId: team.id })}
                    className="flex items-center gap-1.5 min-w-0 flex-1 text-left cursor-pointer"
                    title={`Edit ${team.name} team`}
                  >
                    <Users className="w-3 h-3 shrink-0 opacity-75" />
                    <span className="truncate font-semibold">{team.name}</span>
                    <span className="opacity-60">({team.roles.length})</span>
                  </button>
                  <button
                    type="button"
                    onClick={() => setMode({ kind: 'new-role', defaultDept: team.id })}
                    title={`Add role to ${team.name}`}
                    className="opacity-0 group-hover:opacity-100 p-0.5 rounded hover:bg-[var(--bg-surface)] text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
                  >
                    <Plus className="w-3 h-3" />
                  </button>
                </div>

                <div className="space-y-0.5">
                  {team.roles.map((role: RoleInfo) => {
                    const active = mode.kind === 'role' && mode.roleId === role.id;
                    return (
                      <button
                        key={role.id}
                        type="button"
                        onClick={() => setMode({ kind: 'role', roleId: role.id })}
                        className={`w-full text-left px-2.5 py-2 rounded-lg transition-colors cursor-pointer flex items-center justify-between gap-2 ${
                          active
                            ? 'bg-[var(--bg-active)] text-[var(--text-primary)] font-medium'
                            : 'text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'
                        }`}
                      >
                        <span className="flex items-center gap-2 min-w-0">
                          {role.state === 'running' ? (
                            <Loader2 className="w-3.5 h-3.5 text-[var(--accent)] animate-spin shrink-0" />
                          ) : (
                            <span
                              className="w-2 h-2 rounded-full shrink-0"
                              style={{ backgroundColor: roleDotColor(role.id) }}
                            />
                          )}
                          <span className="truncate text-[12.5px]">{role.name}</span>
                        </span>

                        <span className="text-[10.5px] font-mono text-[var(--text-muted)] shrink-0 flex items-center gap-1">
                          {role.read_only && <Lock className="w-2.5 h-2.5 text-[var(--violet)]" />}
                          <span>{role.tools.length}</span>
                        </span>
                      </button>
                    );
                  })}
                </div>
              </div>
            );
          })}
        </div>
      </aside>

      {/* Right Interactive Role / Team Studio */}
      <div className="flex-1 overflow-y-auto px-8 py-7">
        {mode.kind === 'team' ? (
          <form onSubmit={handleSaveTeam} className="max-w-[680px] mx-auto space-y-6 animate-in">
            <div className="flex items-start justify-between gap-4">
              <div>
                <h2 className="font-display text-[20px] font-semibold text-[var(--text-primary)]">
                  {selectedTeam ? `Edit Team · ${selectedTeam.name}` : 'Create New Team'}
                </h2>
                <p className="text-[12.5px] text-[var(--text-secondary)] mt-0.5">
                  Group specialized roles into a department YAML under{' '}
                  <span className="font-mono">roles/departments/</span>.
                </p>
              </div>
            </div>

            {errorMsg && (
              <div className="px-3.5 py-2 rounded-lg bg-[var(--danger-soft)] text-[var(--danger)] text-[12px]">
                {errorMsg}
              </div>
            )}

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
              <label className="space-y-1.5">
                <span className="text-[11.5px] font-medium text-[var(--text-secondary)]">Team Name</span>
                <input
                  type="text"
                  value={tName}
                  onChange={(e) => {
                    setTName(e.target.value);
                    if (!selectedTeam) setTId(slugifyId(e.target.value));
                  }}
                  placeholder="e.g. Security, QA, Data"
                  className="w-full px-3 py-2 rounded-lg bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[13px] text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)]"
                />
              </label>

              <label className="space-y-1.5">
                <span className="text-[11.5px] font-medium text-[var(--text-secondary)]">Team ID</span>
                <input
                  type="text"
                  value={tId}
                  disabled={Boolean(selectedTeam)}
                  onChange={(e) => setTId(slugifyId(e.target.value))}
                  placeholder="security"
                  className="w-full px-3 py-2 rounded-lg bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[12.5px] font-mono text-[var(--text-primary)] disabled:opacity-60 focus:outline-none focus:border-[var(--accent)]"
                />
              </label>
            </div>

            <div className="space-y-2">
              <div className="text-[11.5px] font-medium text-[var(--text-secondary)]">
                Member Roles ({tRoles.length} selected)
              </div>
              {allRoles.length === 0 ? (
                <div className="text-[12px] text-[var(--text-muted)]">
                  Create a role first, then assign it to this team.
                </div>
              ) : (
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                  {allRoles.map((r) => {
                    const checked = tRoles.includes(r.id);
                    return (
                      <button
                        key={r.id}
                        type="button"
                        onClick={() => {
                          setTRoles((prev) =>
                            prev.includes(r.id) ? prev.filter((x) => x !== r.id) : [...prev, r.id]
                          );
                        }}
                        className={`p-3 rounded-lg border text-left transition-colors cursor-pointer flex items-start gap-2.5 ${
                          checked
                            ? 'bg-[var(--accent-soft)]/50 border-[var(--accent)]/60 text-[var(--text-primary)]'
                            : 'bg-[var(--bg-surface)] border-[var(--border-subtle)] text-[var(--text-secondary)] hover:border-[var(--border-strong)]'
                        }`}
                      >
                        <span
                          className={`mt-0.5 w-4 h-4 rounded border flex items-center justify-center shrink-0 ${
                            checked
                              ? 'bg-[var(--accent)] border-[var(--accent)] text-[var(--accent-fg)]'
                              : 'border-[var(--border-strong)]'
                          }`}
                        >
                          {checked && <Check className="w-3 h-3" />}
                        </span>
                        <div className="min-w-0">
                          <div className="text-[12.5px] font-medium truncate">{r.name}</div>
                          <div className="text-[10.5px] font-mono text-[var(--text-muted)] truncate">
                            {r.id} · {r.tools.length} tools
                          </div>
                        </div>
                      </button>
                    );
                  })}
                </div>
              )}
            </div>

            {tRoles.length > 0 && (
              <label className="block space-y-1.5">
                <span className="text-[11.5px] font-medium text-[var(--text-secondary)]">
                  Default Team Lead
                </span>
                <select
                  value={tRoles.includes(tLead) ? tLead : tRoles[0]}
                  onChange={(e) => setTLead(e.target.value)}
                  className="w-full max-w-xs px-3 py-2 rounded-lg bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[12.5px] text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)]"
                >
                  {tRoles.map((rid) => {
                    const role = allRoles.find((r) => r.id === rid);
                    return (
                      <option key={rid} value={rid}>
                        {role?.name || rid}
                      </option>
                    );
                  })}
                </select>
              </label>
            )}

            <div className="flex items-center justify-between pt-3 border-t border-[var(--border-subtle)]">
              {selectedTeam ? (
                <button
                  type="button"
                  onClick={() => void handleDeleteTeam()}
                  disabled={saving}
                  className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-[12px] font-medium text-[var(--danger)] hover:bg-[var(--danger-soft)] transition-colors cursor-pointer"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                  <span>{confirmDelete ? 'Click again to delete team' : 'Delete team'}</span>
                </button>
              ) : (
                <div />
              )}

              <button
                type="submit"
                disabled={saving}
                className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg bg-[var(--accent)] hover:bg-[var(--accent-hover)] disabled:opacity-40 text-[var(--accent-fg)] text-[12.5px] font-semibold transition-colors cursor-pointer"
              >
                <Save className="w-3.5 h-3.5" />
                <span>{saving ? 'Saving…' : selectedTeam ? 'Save team' : 'Create team'}</span>
              </button>
            </div>
          </form>
        ) : (
          /* Interactive Role Creator & Editor (Name, Team, Tools Allowlist, System Prompt) */
          <form onSubmit={handleSaveRole} className="max-w-[740px] mx-auto space-y-6 animate-in">
            <div className="flex flex-wrap items-start justify-between gap-4">
              <div className="space-y-1">
                <div className="flex items-center gap-2.5">
                  <span
                    className="w-2.5 h-2.5 rounded-full shrink-0"
                    style={{ backgroundColor: roleDotColor(rId || rName) }}
                  />
                  <h2 className="font-display text-[22px] font-semibold tracking-[-0.02em] text-[var(--text-primary)]">
                    {mode.kind === 'new-role' ? 'Create New Role' : rName || selectedEntry?.role.name}
                  </h2>
                  <span
                    className="inline-flex items-center gap-1 px-2 py-0.5 rounded text-[11px] font-mono"
                    style={{
                      backgroundColor: isReadOnlyRole ? 'var(--violet-soft)' : 'var(--emerald-soft)',
                      color: isReadOnlyRole ? 'var(--violet)' : 'var(--emerald)',
                    }}
                  >
                    {isReadOnlyRole ? (
                      <>
                        <Lock className="w-2.5 h-2.5" /> read-only
                      </>
                    ) : (
                      <>
                        <ShieldCheck className="w-3 h-3" /> {rTools.length} tools enabled
                      </>
                    )}
                  </span>
                </div>
                <div className="text-[11.5px] font-mono text-[var(--text-muted)]">
                  roles/{slugifyId(rId || rName) || 'new_role'}.yml
                </div>
              </div>

              {mode.kind === 'role' && selectedEntry && (
                <button
                  type="button"
                  onClick={() => onJumpToRole(selectedEntry.role.id)}
                  className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-[var(--bg-surface-2)] hover:bg-[var(--bg-hover)] border border-[var(--border-subtle)] text-[12px] font-medium text-[var(--text-primary)] transition-colors cursor-pointer shrink-0"
                >
                  <span>Chat with {selectedEntry.role.name}</span>
                  <ArrowRight className="w-3.5 h-3.5" />
                </button>
              )}
            </div>

            {errorMsg && (
              <div className="px-3.5 py-2 rounded-lg bg-[var(--danger-soft)] text-[var(--danger)] text-[12px]">
                {errorMsg}
              </div>
            )}

            <div className="grid grid-cols-1 sm:grid-cols-3 gap-3.5">
              <label className="space-y-1.5">
                <span className="text-[11.5px] font-medium text-[var(--text-secondary)]">Role Name</span>
                <input
                  type="text"
                  value={rName}
                  onChange={(e) => {
                    setRName(e.target.value);
                    if (mode.kind === 'new-role') setRId(slugifyId(e.target.value));
                  }}
                  placeholder="e.g. Security Auditor"
                  className="w-full px-3 py-2 rounded-lg bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[12.5px] text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)]"
                />
              </label>

              <label className="space-y-1.5">
                <span className="text-[11.5px] font-medium text-[var(--text-secondary)]">Role ID</span>
                <input
                  type="text"
                  value={rId}
                  disabled={mode.kind === 'role'}
                  onChange={(e) => setRId(slugifyId(e.target.value))}
                  placeholder="security_auditor"
                  className="w-full px-3 py-2 rounded-lg bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[12px] font-mono text-[var(--text-primary)] disabled:opacity-60 focus:outline-none focus:border-[var(--accent)]"
                />
              </label>

              <label className="space-y-1.5">
                <span className="text-[11.5px] font-medium text-[var(--text-secondary)]">Team</span>
                <select
                  value={rDept}
                  onChange={(e) => setRDept(e.target.value)}
                  className="w-full px-3 py-2 rounded-lg bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[12.5px] text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)]"
                >
                  {teams.map((t) => (
                    <option key={t.id} value={t.id}>
                      {t.name}
                    </option>
                  ))}
                  {!teams.some((t) => t.id === rDept) && rDept && (
                    <option value={rDept}>{rDept}</option>
                  )}
                </select>
              </label>
            </div>

            <label className="block space-y-1.5">
              <span className="text-[11.5px] font-medium text-[var(--text-secondary)]">Description</span>
              <input
                type="text"
                value={rDesc}
                onChange={(e) => setRDesc(e.target.value)}
                placeholder="What this role specializes in (helps the Orchestrator route tasks)"
                className="w-full px-3 py-2 rounded-lg bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[12.5px] text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)]"
              />
            </label>

            {/* Interactive Tool Access Matrix */}
            <section className="space-y-2.5">
              <div className="flex items-center justify-between gap-2 flex-wrap">
                <span className="text-[11px] font-mono uppercase tracking-[0.07em] text-[var(--text-muted)]">
                  Tool Access · Enforced Per-Role Security Boundary
                </span>
                <div className="flex items-center gap-1 text-[11px]">
                  <button
                    type="button"
                    onClick={() => applyToolPreset('read')}
                    className="px-2 py-0.5 rounded bg-[var(--bg-surface-2)] hover:bg-[var(--bg-hover)] text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer"
                  >
                    Read-only
                  </button>
                  <button
                    type="button"
                    onClick={() => applyToolPreset('write')}
                    className="px-2 py-0.5 rounded bg-[var(--bg-surface-2)] hover:bg-[var(--bg-hover)] text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer"
                  >
                    Read + Write
                  </button>
                  <button
                    type="button"
                    onClick={() => applyToolPreset('full')}
                    className="px-2 py-0.5 rounded bg-[var(--bg-surface-2)] hover:bg-[var(--bg-hover)] text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer"
                  >
                    Full access
                  </button>
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                {toolCatalog.map((tool) => {
                  const enabled = rTools.includes(tool.id);
                  const catIcon =
                    tool.category === 'exec' ? (
                      <Terminal className="w-3.5 h-3.5 text-[var(--amber)] shrink-0" />
                    ) : tool.category === 'write' ? (
                      <Pencil className="w-3.5 h-3.5 text-[var(--accent)] shrink-0" />
                    ) : (
                      <Eye className="w-3.5 h-3.5 text-[var(--emerald)] shrink-0" />
                    );
                  return (
                    <button
                      key={tool.id}
                      type="button"
                      onClick={() => toggleTool(tool.id)}
                      className={`p-3 rounded-lg border text-left transition-colors cursor-pointer flex items-start gap-2.5 ${
                        enabled
                          ? 'bg-[var(--bg-surface)] border-[var(--accent)]/60 text-[var(--text-primary)]'
                          : 'bg-[var(--bg-surface-2)]/30 border-[var(--border-subtle)] text-[var(--text-muted)] hover:border-[var(--border-strong)]'
                      }`}
                    >
                      <span
                        className={`mt-0.5 w-4 h-4 rounded border flex items-center justify-center shrink-0 ${
                          enabled
                            ? 'bg-[var(--accent)] border-[var(--accent)] text-[var(--accent-fg)]'
                            : 'border-[var(--border-strong)] bg-[var(--bg-canvas)]'
                        }`}
                      >
                        {enabled && <Check className="w-3 h-3" />}
                      </span>
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-1.5">
                          {catIcon}
                          <span className="font-mono text-[12px] font-semibold text-[var(--text-primary)]">
                            {tool.id}
                          </span>
                        </div>
                        <div className="text-[11px] text-[var(--text-muted)] mt-0.5 leading-snug">
                          {tool.description}
                        </div>
                      </div>
                    </button>
                  );
                })}
              </div>
            </section>

            {/* Editable System Prompt */}
            <section className="space-y-2">
              <div className="flex items-center justify-between">
                <span className="text-[11px] font-mono uppercase tracking-[0.07em] text-[var(--text-muted)]">
                  System Prompt
                </span>
                <button
                  type="button"
                  onClick={async () => {
                    await navigator.clipboard.writeText(rSystem);
                    setCopiedPrompt(true);
                    window.setTimeout(() => setCopiedPrompt(false), 1400);
                  }}
                  className="inline-flex items-center gap-1 px-2 py-0.5 rounded text-[11px] text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] cursor-pointer"
                >
                  {copiedPrompt ? (
                    <>
                      <Check className="w-3 h-3 text-[var(--emerald)]" />
                      <span className="text-[var(--emerald)]">Copied</span>
                    </>
                  ) : (
                    <>
                      <Copy className="w-3 h-3" />
                      <span>Copy</span>
                    </>
                  )}
                </button>
              </div>
              <textarea
                value={rSystem}
                onChange={(e) => setRSystem(e.target.value)}
                rows={10}
                placeholder="Define persona, method, constraints, and output format for this role…"
                className="w-full p-3.5 rounded-xl bg-[var(--bg-code)] border border-[var(--border-subtle)] text-[12px] leading-[1.65] font-mono text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-[var(--accent)] resize-y"
              />
            </section>

            {/* Save / Delete Footer */}
            <div className="flex items-center justify-between pt-3 border-t border-[var(--border-subtle)]">
              {mode.kind === 'role' && selectedEntry ? (
                <button
                  type="button"
                  onClick={() => void handleDeleteRole()}
                  disabled={saving}
                  className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-[12px] font-medium text-[var(--danger)] hover:bg-[var(--danger-soft)] transition-colors cursor-pointer"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                  <span>{confirmDelete ? 'Click again to delete role' : 'Delete role'}</span>
                </button>
              ) : (
                <div />
              )}

              <button
                type="submit"
                disabled={saving}
                className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg bg-[var(--accent)] hover:bg-[var(--accent-hover)] disabled:opacity-40 text-[var(--accent-fg)] text-[12.5px] font-semibold transition-colors cursor-pointer"
              >
                <Save className="w-3.5 h-3.5" />
                <span>
                  {saving ? 'Saving…' : mode.kind === 'new-role' ? 'Create role' : 'Save changes'}
                </span>
              </button>
            </div>
          </form>
        )}
      </div>
    </div>
  );
};
