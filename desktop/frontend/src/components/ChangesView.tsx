import React, { useEffect, useMemo, useState } from 'react';
import {
  ArrowRight,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Columns2,
  Copy,
  ExternalLink,
  FileCode2,
  Folder,
  FolderTree,
  GitBranch,
  GitCommitHorizontal,
  List,
  Loader2,
  Minus,
  Plus,
  RefreshCw,
  RotateCcw,
  Rows2,
  Search,
  ShieldCheck,
  X,
} from 'lucide-react';
import type { GitCommitDetail, GitFile } from '../types/workbench';
import { transport } from '../lib/transport';
import { detectLanguage } from '../lib/syntax';
import { ResizeHandle } from './ResizeHandle';
import { GitGraphPane } from './GitGraphPane';
import { CodeDiffView } from './CodeDiffView';

interface ChangesViewProps {
  workDir: string;
  gitBranch?: string;
  gitDirty: number;
  gitFiles: GitFile[];
  onRefresh: () => Promise<void>;
  onAuditAll: () => void;
  onReviewFile: (file: string) => void;
  onAskFile: (file: string) => void;
  onAskCommit: (commit: GitCommitDetail) => void;
  onOpenFile: (file: string, line?: number) => void;
  onAskLine?: (file: string, line: number, code: string) => void;
  onToast?: (msg: string) => void;
}

function statusBadge(status: string): { label: string; color: string; bg: string } {
  switch (status) {
    case '?':
    case 'A':
      return { label: 'A', color: 'var(--emerald)', bg: 'var(--emerald-soft)' };
    case 'D':
      return { label: 'D', color: 'var(--danger)', bg: 'var(--danger-soft)' };
    case 'R':
      return { label: 'R', color: 'var(--violet)', bg: 'var(--violet-soft)' };
    default:
      return { label: 'M', color: 'var(--amber)', bg: 'var(--amber-soft)' };
  }
}

export const ChangesView: React.FC<ChangesViewProps> = ({
  workDir,
  gitBranch,
  gitDirty,
  gitFiles,
  onRefresh,
  onAuditAll,
  onReviewFile,
  onAskFile,
  onAskCommit,
  onOpenFile,
  onAskLine,
  onToast,
}) => {
  const [mode, setMode] = useState<'working' | 'commits'>('working');
  const [diffLayout, setDiffLayout] = useState<'unified' | 'split'>('unified');
  const [groupByFolder, setGroupByFolder] = useState(true);
  const [statusFilter, setStatusFilter] = useState<'all' | 'staged' | 'M' | 'A' | 'D'>('all');
  const [collapsedGroups, setCollapsedGroups] = useState<Record<string, boolean>>({});
  const [listWidth, setListWidth] = useState(250);
  const [query, setQuery] = useState('');
  const [selectedPath, setSelectedPath] = useState<string>(gitFiles[0]?.path ?? '');
  const [diffText, setDiffText] = useState('');
  const [loadingDiff, setLoadingDiff] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [mutatingPath, setMutatingPath] = useState<string | null>(null);
  const [confirmDiscardPath, setConfirmDiscardPath] = useState<string | null>(null);
  const [refreshToken, setRefreshToken] = useState(0);
  const [copied, setCopied] = useState(false);
  const [contextMenu, setContextMenu] = useState<{
    x: number;
    y: number;
    file: GitFile;
  } | null>(null);

  const repoName = workDir.split('/').filter(Boolean).pop() || workDir;

  // Close context menu on any outside click or Escape.
  useEffect(() => {
    if (!contextMenu) return;
    const close = () => setContextMenu(null);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setContextMenu(null);
    };
    window.addEventListener('click', close);
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('click', close);
      window.removeEventListener('keydown', onKey);
    };
  }, [contextMenu]);

  const counts = useMemo(() => {
    let m = 0;
    let a = 0;
    let d = 0;
    let staged = 0;
    let adds = 0;
    let dels = 0;
    for (const f of gitFiles) {
      adds += f.additions;
      dels += f.deletions;
      if (f.staged) staged++;
      if (f.status === '?' || f.status === 'A') a++;
      else if (f.status === 'D') d++;
      else m++;
    }
    return { m, a, d, staged, adds, dels };
  }, [gitFiles]);

  const visible = useMemo(() => {
    const q = query.trim().toLowerCase();
    return gitFiles.filter((f) => {
      if (statusFilter === 'staged' && !f.staged) return false;
      if (statusFilter === 'A' && f.status !== 'A' && f.status !== '?') return false;
      if (statusFilter === 'D' && f.status !== 'D') return false;
      if (statusFilter === 'M' && f.status !== 'M' && f.status !== 'R') return false;
      if (q && !f.path.toLowerCase().includes(q)) return false;
      return true;
    });
  }, [gitFiles, query, statusFilter]);

  const grouped = useMemo(() => {
    const map = new Map<string, GitFile[]>();
    for (const f of visible) {
      const idx = f.path.lastIndexOf('/');
      const dir = idx >= 0 ? f.path.slice(0, idx) : '.';
      const arr = map.get(dir);
      if (arr) arr.push(f);
      else map.set(dir, [f]);
    }
    return Array.from(map.entries()).sort(([a], [b]) => {
      if (a === '.') return -1;
      if (b === '.') return 1;
      return a.localeCompare(b);
    });
  }, [visible]);

  useEffect(() => {
    setQuery('');
    setStatusFilter('all');
    setCollapsedGroups({});
    setConfirmDiscardPath(null);
    setDiffText('');
    setSelectedPath(gitFiles[0]?.path ?? '');
  }, [workDir]);

  useEffect(() => {
    if (visible.length === 0) {
      setSelectedPath('');
      setDiffText('');
      return;
    }
    if (!visible.some((f) => f.path === selectedPath)) {
      setSelectedPath(visible[0].path);
    }
  }, [visible, selectedPath]);

  const selectedFile = useMemo(
    () => gitFiles.find((f) => f.path === selectedPath),
    [gitFiles, selectedPath]
  );

  const selectedIndex = useMemo(
    () => visible.findIndex((f) => f.path === selectedPath),
    [visible, selectedPath]
  );

  useEffect(() => {
    if (mode !== 'working' || !selectedPath) return;
    let cancelled = false;
    setLoadingDiff(true);
    void transport
      .gitDiff(selectedPath)
      .then((text) => {
        if (!cancelled) setDiffText(text);
      })
      .catch((err) => {
        if (!cancelled) {
          setDiffText(err instanceof Error ? err.message : 'Unable to load diff');
        }
      })
      .finally(() => {
        if (!cancelled) setLoadingDiff(false);
      });
    return () => {
      cancelled = true;
    };
  }, [mode, workDir, selectedPath, gitDirty, selectedFile?.additions, selectedFile?.deletions]);

  const handleRefresh = async () => {
    setRefreshing(true);
    try {
      await onRefresh();
      setRefreshToken((n) => n + 1);
      if (mode === 'working' && selectedPath) {
        setDiffText(await transport.gitDiff(selectedPath));
      }
    } finally {
      setRefreshing(false);
    }
  };

  const handleStage = async (path: string) => {
    setMutatingPath(path || '__all__');
    try {
      await transport.gitStage(path);
      await onRefresh();
      onToast?.(path ? `Staged ${path}` : 'Staged all changes');
    } catch (err) {
      onToast?.(err instanceof Error ? err.message : 'Stage failed');
    } finally {
      setMutatingPath(null);
    }
  };

  const handleUnstage = async (path: string) => {
    setMutatingPath(path || '__all__');
    try {
      await transport.gitUnstage(path);
      await onRefresh();
      onToast?.(path ? `Unstaged ${path}` : 'Unstaged all changes');
    } catch (err) {
      onToast?.(err instanceof Error ? err.message : 'Unstage failed');
    } finally {
      setMutatingPath(null);
    }
  };

  const handleDiscard = async (path: string) => {
    if (confirmDiscardPath !== path) {
      setConfirmDiscardPath(path);
      window.setTimeout(() => {
        setConfirmDiscardPath((cur) => (cur === path ? null : cur));
      }, 3500);
      return;
    }
    setConfirmDiscardPath(null);
    setMutatingPath(path);
    try {
      await transport.gitDiscard(path);
      await onRefresh();
      onToast?.(`Discarded changes in ${path}`);
    } catch (err) {
      onToast?.(err instanceof Error ? err.message : 'Discard failed');
    } finally {
      setMutatingPath(null);
    }
  };

  const copyDiff = async () => {
    if (!diffText) return;
    await navigator.clipboard.writeText(diffText);
    setCopied(true);
    window.setTimeout(() => setCopied(false), 1500);
  };

  const stepFile = (delta: number) => {
    if (visible.length <= 1 || selectedIndex < 0) return;
    const next = (selectedIndex + delta + visible.length) % visible.length;
    setSelectedPath(visible[next].path);
  };

  const lang = selectedPath ? detectLanguage(selectedPath) : null;

  return (
    <div className="flex-1 flex flex-col min-h-0 min-w-0 bg-[var(--bg-canvas)] overflow-hidden">
      {/* Single Clean Git Toolbar */}
      <div className="h-10 shrink-0 px-3 flex items-center justify-between gap-2 border-b border-[var(--border-subtle)] select-none overflow-hidden">
        <div className="flex items-center gap-2 min-w-0 overflow-hidden">
          <div className="inline-flex items-center p-0.5 rounded-md bg-[var(--bg-surface-2)] border border-[var(--border-subtle)] shrink-0">
            <button
              type="button"
              onClick={() => setMode('working')}
              className={`inline-flex items-center gap-1 px-2 py-0.5 rounded text-[11.5px] font-medium transition-colors cursor-pointer ${
                mode === 'working'
                  ? 'bg-[var(--bg-surface)] text-[var(--text-primary)] border border-[var(--border-subtle)]'
                  : 'text-[var(--text-secondary)] hover:text-[var(--text-primary)] border border-transparent'
              }`}
            >
              <span>Working Tree</span>
            </button>
            <button
              type="button"
              onClick={() => setMode('commits')}
              className={`inline-flex items-center gap-1 px-2 py-0.5 rounded text-[11.5px] font-medium transition-colors cursor-pointer ${
                mode === 'commits'
                  ? 'bg-[var(--bg-surface)] text-[var(--text-primary)] border border-[var(--border-subtle)]'
                  : 'text-[var(--text-secondary)] hover:text-[var(--text-primary)] border border-transparent'
              }`}
            >
              <GitCommitHorizontal className="w-3 h-3" />
              <span>Commits</span>
            </button>
          </div>

          <span
            title={`${workDir}${gitBranch ? ` (${gitBranch})` : ''}`}
            className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md bg-[var(--bg-surface-2)] border border-[var(--border-subtle)] font-mono text-[11px] text-[var(--text-primary)] truncate min-w-0"
          >
            <GitBranch className="w-3 h-3 text-[var(--text-muted)] shrink-0" />
            <span className="text-[var(--text-muted)] truncate">{repoName}</span>
            {gitBranch && (
              <>
                <span className="text-[var(--text-muted)]/60">/</span>
                <span className="truncate">{gitBranch}</span>
              </>
            )}
          </span>

          {mode === 'working' && gitFiles.length > 0 && (
            <span className="hidden lg:inline-flex items-center gap-1.5 font-mono text-[11px] tabular-nums shrink-0">
              {counts.adds > 0 && <span className="text-[var(--emerald)]">+{counts.adds}</span>}
              {counts.dels > 0 && <span className="text-[var(--danger)]">-{counts.dels}</span>}
            </span>
          )}
        </div>

        <div className="flex items-center gap-1 shrink-0">
          {mode === 'working' && gitFiles.length > 0 && (
            <>
              <button
                type="button"
                onClick={() => void handleStage('')}
                disabled={mutatingPath !== null}
                title="Stage all changes"
                className="inline-flex items-center gap-1 px-2 py-1 rounded-md hover:bg-[var(--bg-hover)] text-[var(--text-secondary)] hover:text-[var(--text-primary)] text-[11px] font-medium transition-colors cursor-pointer"
              >
                <Plus className="w-3 h-3 text-[var(--emerald)]" />
                <span className="hidden md:inline">Stage all</span>
              </button>
              {counts.staged > 0 && (
                <button
                  type="button"
                  onClick={() => void handleUnstage('')}
                  disabled={mutatingPath !== null}
                  title="Unstage all changes"
                  className="inline-flex items-center gap-1 px-2 py-1 rounded-md hover:bg-[var(--bg-hover)] text-[var(--text-secondary)] hover:text-[var(--text-primary)] text-[11px] font-medium transition-colors cursor-pointer"
                >
                  <Minus className="w-3 h-3 text-[var(--amber)]" />
                  <span className="hidden md:inline">Unstage all</span>
                </button>
              )}
            </>
          )}

          <button
            type="button"
            onClick={() => void handleRefresh()}
            disabled={refreshing}
            title="Refresh git status, diffs & commits"
            aria-label="Refresh git"
            className="p-1.5 rounded-md hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-primary)] transition-colors cursor-pointer"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${refreshing ? 'animate-spin' : ''}`} />
          </button>

          {mode === 'working' && gitFiles.length > 0 && (
            <button
              type="button"
              onClick={onAuditAll}
              className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md bg-[var(--accent)] hover:bg-[var(--accent-hover)] text-[var(--accent-fg)] text-[11.5px] font-medium transition-colors cursor-pointer"
            >
              <ShieldCheck className="w-3 h-3" />
              <span>Review all</span>
            </button>
          )}
        </div>
      </div>

      {/* Mode 1: Interactive Git Commit Graph + Commit Comparison */}
      {mode === 'commits' ? (
        <GitGraphPane
          workDir={workDir}
          refreshToken={refreshToken}
          onAskCommit={onAskCommit}
          onOpenFile={onOpenFile}
          onAskLine={onAskLine}
        />
      ) : gitFiles.length === 0 ? (
        <div className="flex-1 flex flex-col items-center justify-center bg-[var(--bg-canvas)] px-6 text-center space-y-3 animate-in">
          <div className="w-11 h-11 rounded-xl bg-[var(--bg-surface-2)] border border-[var(--border-subtle)] flex items-center justify-center text-[var(--emerald)]">
            <CheckCircle2 className="w-5 h-5" />
          </div>
          <div className="space-y-1">
            <h2 className="text-[14px] font-semibold text-[var(--text-primary)]">
              {repoName} working tree is clean
            </h2>
            <p className="text-[12px] text-[var(--text-secondary)] max-w-xs leading-relaxed">
              Uncommitted edits in <span className="font-mono">{repoName}</span> appear here with syntax-highlighted diffs and one-click staging.
            </p>
          </div>
          <button
            type="button"
            onClick={() => setMode('commits')}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md bg-[var(--bg-surface-2)] hover:bg-[var(--bg-hover)] border border-[var(--border-subtle)] text-[12px] font-medium text-[var(--text-primary)] cursor-pointer"
          >
            <GitCommitHorizontal className="w-3.5 h-3.5" />
            <span>View commit graph</span>
          </button>
        </div>
      ) : (
        /* Mode 2: Interactive VS Code Source Control Tree + Syntax-Highlighted Unified / Split Diff */
        <div className="flex-1 flex min-h-0 min-w-0 overflow-hidden">
          <aside
            style={{ width: `${listWidth}px` }}
            className="shrink-0 min-w-[175px] border-r border-[var(--border-subtle)] bg-[var(--bg-surface-2)]/35 flex flex-col select-none"
          >
            <div className="p-2 space-y-1.5 border-b border-[var(--border-subtle)] shrink-0">
              <div className="flex items-center gap-1">
                <div className="relative flex-1 min-w-0">
                  <Search className="w-3 h-3 text-[var(--text-muted)] absolute left-2 top-1/2 -translate-y-1/2 pointer-events-none" />
                  <input
                    type="text"
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                    placeholder="Filter files…"
                    className="w-full pl-7 pr-5 py-1 rounded-md bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[11.5px] text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-[var(--border-strong)]"
                  />
                  {query && (
                    <button
                      type="button"
                      onClick={() => setQuery('')}
                      aria-label="Clear filter"
                      className="absolute right-1.5 top-1/2 -translate-y-1/2 p-0.5 text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
                    >
                      <X className="w-2.5 h-2.5" />
                    </button>
                  )}
                </div>

                <button
                  type="button"
                  onClick={() => setGroupByFolder((v) => !v)}
                  title={groupByFolder ? 'Switch to flat list' : 'Group by folder'}
                  aria-label="Toggle folder grouping"
                  className={`p-1.5 rounded-md border transition-colors cursor-pointer shrink-0 ${
                    groupByFolder
                      ? 'bg-[var(--bg-active)] border-[var(--border-strong)] text-[var(--text-primary)]'
                      : 'bg-[var(--bg-surface)] border-[var(--border-subtle)] text-[var(--text-muted)] hover:text-[var(--text-primary)]'
                  }`}
                >
                  {groupByFolder ? (
                    <FolderTree className="w-3 h-3" />
                  ) : (
                    <List className="w-3 h-3" />
                  )}
                </button>
              </div>

              <div className="flex items-center gap-1 flex-wrap text-[10.5px] font-mono">
                <StatusChip
                  label="All"
                  count={gitFiles.length}
                  active={statusFilter === 'all'}
                  onClick={() => setStatusFilter('all')}
                />
                {counts.staged > 0 && (
                  <StatusChip
                    label="Staged"
                    count={counts.staged}
                    color="var(--accent)"
                    active={statusFilter === 'staged'}
                    onClick={() => setStatusFilter('staged')}
                  />
                )}
                {counts.m > 0 && (
                  <StatusChip
                    label="M"
                    count={counts.m}
                    color="var(--amber)"
                    active={statusFilter === 'M'}
                    onClick={() => setStatusFilter('M')}
                  />
                )}
                {counts.a > 0 && (
                  <StatusChip
                    label="A"
                    count={counts.a}
                    color="var(--emerald)"
                    active={statusFilter === 'A'}
                    onClick={() => setStatusFilter('A')}
                  />
                )}
                {counts.d > 0 && (
                  <StatusChip
                    label="D"
                    count={counts.d}
                    color="var(--danger)"
                    active={statusFilter === 'D'}
                    onClick={() => setStatusFilter('D')}
                  />
                )}
              </div>
            </div>

            {/* Interactive File List with Hover Stage / Unstage / Discard & Right-Click Menu */}
            <div className="flex-1 overflow-y-auto p-1.5 space-y-1">
              {groupByFolder ? (
                grouped.map(([dir, dirFiles]) => {
                  const collapsed = Boolean(collapsedGroups[dir]);
                  return (
                    <div key={dir} className="space-y-0.5">
                      {dir !== '.' && (
                        <button
                          type="button"
                          onClick={() =>
                            setCollapsedGroups((prev) => ({ ...prev, [dir]: !prev[dir] }))
                          }
                          className="w-full px-1.5 py-1 rounded flex items-center gap-1 text-[11px] font-mono text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
                        >
                          {collapsed ? (
                            <ChevronRight className="w-3 h-3 shrink-0" />
                          ) : (
                            <ChevronDown className="w-3 h-3 shrink-0" />
                          )}
                          <Folder className="w-3 h-3 shrink-0 opacity-75" />
                          <span className="truncate flex-1 text-left">{dir}</span>
                          <span className="text-[10px] opacity-65 tabular-nums shrink-0">
                            {dirFiles.length}
                          </span>
                        </button>
                      )}

                      {!collapsed && (
                        <div className={dir !== '.' ? 'pl-2.5 space-y-0.5' : 'space-y-0.5'}>
                          {dirFiles.map((f) => (
                            <FileChangeRow
                              key={f.path}
                              file={f}
                              showDir={false}
                              active={f.path === selectedPath}
                              confirmDiscard={confirmDiscardPath === f.path}
                              onClick={() => setSelectedPath(f.path)}
                              onStage={() => void handleStage(f.path)}
                              onUnstage={() => void handleUnstage(f.path)}
                              onDiscard={() => void handleDiscard(f.path)}
                              onContextMenu={(e) => {
                                e.preventDefault();
                                setSelectedPath(f.path);
                                setContextMenu({ x: e.clientX, y: e.clientY, file: f });
                              }}
                            />
                          ))}
                        </div>
                      )}
                    </div>
                  );
                })
              ) : (
                visible.map((f) => (
                  <FileChangeRow
                    key={f.path}
                    file={f}
                    showDir
                    active={f.path === selectedPath}
                    confirmDiscard={confirmDiscardPath === f.path}
                    onClick={() => setSelectedPath(f.path)}
                    onStage={() => void handleStage(f.path)}
                    onUnstage={() => void handleUnstage(f.path)}
                    onDiscard={() => void handleDiscard(f.path)}
                    onContextMenu={(e) => {
                      e.preventDefault();
                      setSelectedPath(f.path);
                      setContextMenu({ x: e.clientX, y: e.clientY, file: f });
                    }}
                  />
                ))
              )}
            </div>
          </aside>

          <ResizeHandle
            ariaLabel="Resize changes file list"
            onDelta={(dx) => setListWidth((w) => Math.max(175, Math.min(460, w + dx)))}
            onReset={() => setListWidth(250)}
          />

          {/* Right Syntax-Highlighted Unified / Split Diff Viewer */}
          <div className="flex-1 flex flex-col min-w-0 overflow-hidden bg-[var(--bg-canvas)]">
            <div className="h-9 shrink-0 px-3 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2 bg-[var(--bg-surface-2)]/25 select-none">
              <div className="flex items-center gap-1.5 min-w-0">
                {visible.length > 1 && (
                  <div className="inline-flex items-center rounded bg-[var(--bg-surface)] border border-[var(--border-subtle)] shrink-0">
                    <button
                      type="button"
                      onClick={() => stepFile(-1)}
                      title="Previous file"
                      aria-label="Previous file"
                      className="p-0.5 text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
                    >
                      <ChevronLeft className="w-3.5 h-3.5" />
                    </button>
                    <span className="px-1 text-[10.5px] font-mono text-[var(--text-muted)] tabular-nums">
                      {selectedIndex + 1}/{visible.length}
                    </span>
                    <button
                      type="button"
                      onClick={() => stepFile(1)}
                      title="Next file"
                      aria-label="Next file"
                      className="p-0.5 text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
                    >
                      <ChevronRight className="w-3.5 h-3.5" />
                    </button>
                  </div>
                )}

                <FileCode2 className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />
                <span
                  title={selectedPath}
                  className="text-[11.5px] font-mono font-medium text-[var(--text-primary)] truncate"
                >
                  {selectedPath}
                </span>
                {selectedFile?.staged && (
                  <span className="px-1.5 py-0.5 rounded bg-[var(--accent-soft)] text-[var(--accent)] text-[9.5px] font-mono font-semibold shrink-0">
                    STAGED
                  </span>
                )}
                {lang && (
                  <span className="hidden xl:inline px-1.5 py-0.5 rounded bg-[var(--bg-surface-2)] text-[10px] font-mono text-[var(--text-muted)] shrink-0">
                    {lang.label}
                  </span>
                )}
              </div>

              {selectedPath && (
                <div className="flex items-center gap-1 shrink-0">
                  {selectedFile?.staged ? (
                    <button
                      type="button"
                      onClick={() => void handleUnstage(selectedPath)}
                      disabled={mutatingPath !== null}
                      title="Unstage file"
                      className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-[var(--bg-surface-2)] hover:bg-[var(--bg-hover)] border border-[var(--border-subtle)] text-[11px] font-medium text-[var(--amber)] cursor-pointer"
                    >
                      <Minus className="w-3 h-3" />
                      <span>Unstage</span>
                    </button>
                  ) : (
                    <button
                      type="button"
                      onClick={() => void handleStage(selectedPath)}
                      disabled={mutatingPath !== null}
                      title="Stage file"
                      className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-[var(--bg-surface-2)] hover:bg-[var(--bg-hover)] border border-[var(--border-subtle)] text-[11px] font-medium text-[var(--emerald)] cursor-pointer"
                    >
                      <Plus className="w-3 h-3" />
                      <span>Stage</span>
                    </button>
                  )}

                  <div className="inline-flex items-center p-0.5 rounded-md bg-[var(--bg-surface-2)] border border-[var(--border-subtle)]">
                    <button
                      type="button"
                      onClick={() => setDiffLayout('unified')}
                      title="Unified diff"
                      className={`p-1 rounded transition-colors cursor-pointer ${
                        diffLayout === 'unified'
                          ? 'bg-[var(--bg-surface)] text-[var(--text-primary)]'
                          : 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'
                      }`}
                    >
                      <Rows2 className="w-3 h-3" />
                    </button>
                    <button
                      type="button"
                      onClick={() => setDiffLayout('split')}
                      title="Split side-by-side diff"
                      className={`p-1 rounded transition-colors cursor-pointer ${
                        diffLayout === 'split'
                          ? 'bg-[var(--bg-surface)] text-[var(--text-primary)]'
                          : 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'
                      }`}
                    >
                      <Columns2 className="w-3 h-3" />
                    </button>
                  </div>

                  <button
                    type="button"
                    onClick={() => onOpenFile(selectedPath)}
                    title="Open full file in Files explorer"
                    className="p-1 rounded-md hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-primary)] transition-colors cursor-pointer"
                  >
                    <ExternalLink className="w-3.5 h-3.5" />
                  </button>

                  <button
                    type="button"
                    onClick={() => void copyDiff()}
                    title="Copy unified diff"
                    className="p-1 rounded-md hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-primary)] transition-colors cursor-pointer"
                  >
                    {copied ? (
                      <Check className="w-3.5 h-3.5 text-[var(--emerald)]" />
                    ) : (
                      <Copy className="w-3.5 h-3.5" />
                    )}
                  </button>

                  <button
                    type="button"
                    onClick={() => onAskFile(selectedPath)}
                    className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-[var(--bg-surface-2)] hover:bg-[var(--bg-hover)] border border-[var(--border-subtle)] text-[11px] font-medium text-[var(--text-primary)] transition-colors cursor-pointer"
                  >
                    <span>Ask</span>
                    <ArrowRight className="w-3 h-3" />
                  </button>

                  <button
                    type="button"
                    onClick={() => onReviewFile(selectedPath)}
                    title="Send this file to Code Review"
                    className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md hover:bg-[var(--violet-soft)] text-[var(--violet)] text-[11px] font-medium transition-colors cursor-pointer"
                  >
                    <ShieldCheck className="w-3 h-3" />
                    <span>Audit</span>
                  </button>
                </div>
              )}
            </div>

            <div className="flex-1 overflow-auto bg-[var(--bg-code)]">
              {loadingDiff ? (
                <div className="p-6 flex items-center gap-2 text-[12px] text-[var(--text-muted)]">
                  <Loader2 className="w-4 h-4 animate-spin text-[var(--accent)]" />
                  <span>Loading diff…</span>
                </div>
              ) : (
                <CodeDiffView
                  rawDiff={diffText}
                  filePath={selectedPath}
                  layout={diffLayout}
                  onOpenFile={onOpenFile}
                  onAskLine={onAskLine}
                />
              )}
            </div>
          </div>
        </div>
      )}

      {/* Right-Click Context Menu for Changed Files */}
      {contextMenu && (
        <div
          style={{
            left: Math.min(contextMenu.x, window.innerWidth - 200),
            top: Math.min(contextMenu.y, window.innerHeight - 220),
            boxShadow: 'var(--shadow-float)',
          }}
          className="fixed z-50 w-48 py-1 rounded-lg bg-[var(--bg-surface)] border border-[var(--border-strong)] text-[12px] select-none"
        >
          <button
            type="button"
            onClick={() => onOpenFile(contextMenu.file.path)}
            className="w-full px-3 py-1.5 text-left hover:bg-[var(--bg-hover)] text-[var(--text-primary)] flex items-center gap-2 cursor-pointer"
          >
            <ExternalLink className="w-3.5 h-3.5 text-[var(--text-muted)]" />
            <span>Open in Editor</span>
          </button>
          <button
            type="button"
            onClick={() =>
              contextMenu.file.staged
                ? void handleUnstage(contextMenu.file.path)
                : void handleStage(contextMenu.file.path)
            }
            className="w-full px-3 py-1.5 text-left hover:bg-[var(--bg-hover)] text-[var(--text-primary)] flex items-center gap-2 cursor-pointer"
          >
            {contextMenu.file.staged ? (
              <Minus className="w-3.5 h-3.5 text-[var(--amber)]" />
            ) : (
              <Plus className="w-3.5 h-3.5 text-[var(--emerald)]" />
            )}
            <span>{contextMenu.file.staged ? 'Unstage Changes' : 'Stage Changes'}</span>
          </button>
          <button
            type="button"
            onClick={() => void handleDiscard(contextMenu.file.path)}
            className="w-full px-3 py-1.5 text-left hover:bg-[var(--danger-soft)] text-[var(--danger)] flex items-center gap-2 cursor-pointer"
          >
            <RotateCcw className="w-3.5 h-3.5" />
            <span>
              {confirmDiscardPath === contextMenu.file.path ? 'Click again to discard' : 'Discard Changes'}
            </span>
          </button>
          <div className="my-1 border-t border-[var(--border-subtle)]" />
          <button
            type="button"
            onClick={() => {
              void navigator.clipboard.writeText(contextMenu.file.path);
              onToast?.(`Copied ${contextMenu.file.path}`);
            }}
            className="w-full px-3 py-1.5 text-left hover:bg-[var(--bg-hover)] text-[var(--text-secondary)] flex items-center gap-2 cursor-pointer"
          >
            <Copy className="w-3.5 h-3.5 text-[var(--text-muted)]" />
            <span>Copy Relative Path</span>
          </button>
          <button
            type="button"
            onClick={() => onReviewFile(contextMenu.file.path)}
            className="w-full px-3 py-1.5 text-left hover:bg-[var(--bg-hover)] text-[var(--violet)] flex items-center gap-2 cursor-pointer"
          >
            <ShieldCheck className="w-3.5 h-3.5" />
            <span>Audit with AI</span>
          </button>
        </div>
      )}
    </div>
  );
};

const StatusChip: React.FC<{
  label: string;
  count: number;
  color?: string;
  active: boolean;
  onClick: () => void;
}> = ({ label, count, color, active, onClick }) => (
  <button
    type="button"
    onClick={onClick}
    className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded transition-colors cursor-pointer ${
      active
        ? 'bg-[var(--bg-active)] text-[var(--text-primary)] font-semibold'
        : 'text-[var(--text-muted)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'
    }`}
  >
    <span style={color ? { color } : undefined}>{label}</span>
    <span className="opacity-70 tabular-nums">{count}</span>
  </button>
);

const FileChangeRow: React.FC<{
  file: GitFile;
  showDir: boolean;
  active: boolean;
  confirmDiscard: boolean;
  onClick: () => void;
  onStage: () => void;
  onUnstage: () => void;
  onDiscard: () => void;
  onContextMenu: (e: React.MouseEvent) => void;
}> = ({
  file,
  showDir,
  active,
  confirmDiscard,
  onClick,
  onStage,
  onUnstage,
  onDiscard,
  onContextMenu,
}) => {
  const lastSlash = file.path.lastIndexOf('/');
  const dir = lastSlash >= 0 ? file.path.slice(0, lastSlash + 1) : '';
  const name = lastSlash >= 0 ? file.path.slice(lastSlash + 1) : file.path;
  const badge = statusBadge(file.status);

  return (
    <div
      role="button"
      tabIndex={0}
      title={file.path}
      onClick={onClick}
      onContextMenu={onContextMenu}
      onKeyDown={(e) => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault();
          onClick();
        }
      }}
      className={`group w-full text-left px-2 py-1.5 rounded-md transition-colors cursor-pointer flex items-center justify-between gap-1.5 ${
        active
          ? 'bg-[var(--bg-active)] text-[var(--text-primary)]'
          : 'text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'
      }`}
    >
      <div className="flex items-center gap-1.5 min-w-0">
        <span
          className="w-4 h-4 rounded text-[10px] font-mono font-semibold flex items-center justify-center shrink-0"
          style={{ color: badge.color, backgroundColor: badge.bg }}
        >
          {badge.label}
        </span>
        <div className="min-w-0">
          <div className="text-[12px] font-mono font-medium truncate text-[var(--text-primary)] flex items-center gap-1">
            <span className="truncate">{name}</span>
            {file.staged && (
              <span
                title="Staged"
                className="w-1.5 h-1.5 rounded-full bg-[var(--accent)] shrink-0"
              />
            )}
          </div>
          {showDir && dir && (
            <div className="text-[10px] font-mono text-[var(--text-muted)] truncate">{dir}</div>
          )}
        </div>
      </div>

      {/* Hover Quick Actions (Stage / Unstage / Discard) replace diff stats cleanly on hover */}
      <div className="flex items-center gap-0.5 shrink-0">
        <span className="font-mono text-[10.5px] tabular-nums flex items-center gap-1 group-hover:hidden">
          {file.additions > 0 && <span className="text-[var(--emerald)]">+{file.additions}</span>}
          {file.deletions > 0 && <span className="text-[var(--danger)]">-{file.deletions}</span>}
        </span>

        <div className="hidden group-hover:flex items-center gap-0.5">
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              onDiscard();
            }}
            title={confirmDiscard ? 'Click again to confirm discard' : 'Discard changes'}
            className={`p-0.5 rounded cursor-pointer ${
              confirmDiscard
                ? 'bg-[var(--danger)] text-white px-1 text-[9.5px] font-mono'
                : 'hover:bg-[var(--danger-soft)] text-[var(--text-muted)] hover:text-[var(--danger)]'
            }`}
          >
            {confirmDiscard ? 'Sure?' : <RotateCcw className="w-3 h-3" />}
          </button>
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              if (file.staged) onUnstage();
              else onStage();
            }}
            title={file.staged ? 'Unstage file' : 'Stage file'}
            className="p-0.5 rounded hover:bg-[var(--bg-surface)] text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
          >
            {file.staged ? (
              <Minus className="w-3 h-3 text-[var(--amber)]" />
            ) : (
              <Plus className="w-3 h-3 text-[var(--emerald)]" />
            )}
          </button>
        </div>
      </div>
    </div>
  );
};
