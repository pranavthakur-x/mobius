import React, { useEffect, useState } from 'react';
import {
  ArrowRight,
  FileCode2,
  Gauge,
  GitBranch,
  Lock,
  Maximize2,
  Minimize2,
  Search,
  Terminal,
  X,
} from 'lucide-react';
import type {
  AgentLimits,
  ContextBreakdown,
  GitCommitDetail,
  GitFile,
  RightPaneTab,
  RoleInfo,
  TeamInfo,
} from '../types/workbench';
import { formatNumber } from '../lib/time';
import { ChangesView } from './ChangesView';
import { FileTreePane, type ActiveEditorStatus } from './FileTreePane';
import { XTermPane } from './XTermPane';

interface WorkspacePaneProps {
  open: boolean;
  tab: RightPaneTab;
  widthPx: number;
  expanded: boolean;
  resolvedTheme: 'light' | 'dark';
  workDir: string;
  gitBranch?: string;
  gitDirty: number;
  gitFiles: GitFile[];
  context: ContextBreakdown;
  limits?: AgentLimits;
  teams: TeamInfo[];
  viewRoleId: string;
  onSelectTab: (tab: RightPaneTab) => void;
  onToggleExpand: () => void;
  onClose: () => void;
  onRefreshGit: () => Promise<void>;
  onAuditAllChanges: () => void;
  onReviewFile: (file: string) => void;
  onAskFile: (file: string) => void;
  onAskCommit: (commit: GitCommitDetail) => void;
  onReferenceFile: (file: string) => void;
  onAskSnippet?: (prompt: string) => void;
  onFileSaved?: (file: string) => void;
  onToast?: (msg: string) => void;
  onOpenQuickOpen?: () => void;
  externalOpenFile?: { path: string; line?: number; token: number } | null;
  openSearchToken?: number;
  toggleDrawerToken?: number;
  onManageCustomizations: () => void;
}

export const WorkspacePane: React.FC<WorkspacePaneProps> = ({
  open,
  tab,
  widthPx,
  expanded,
  resolvedTheme,
  workDir,
  gitBranch,
  gitDirty,
  gitFiles,
  context,
  limits,
  teams,
  viewRoleId,
  onSelectTab,
  onToggleExpand,
  onClose,
  onRefreshGit,
  onAuditAllChanges,
  onReviewFile,
  onAskFile,
  onAskCommit,
  onReferenceFile,
  onAskSnippet,
  onFileSaved,
  onToast,
  onOpenQuickOpen,
  externalOpenFile,
  openSearchToken = 0,
  toggleDrawerToken = 0,
  onManageCustomizations,
}) => {
  const [openFileReq, setOpenFileReq] = useState<{ path: string; line?: number } | null>(null);
  const [editorStatus, setEditorStatus] = useState<ActiveEditorStatus | null>(null);
  const [goToLineToken, setGoToLineToken] = useState(0);
  const [toggleWrapToken, setToggleWrapToken] = useState(0);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [drawerHeight, setDrawerHeight] = useState(230);

  useEffect(() => {
    if (externalOpenFile?.path) {
      setOpenFileReq({ path: externalOpenFile.path, line: externalOpenFile.line });
    }
  }, [externalOpenFile]);

  useEffect(() => {
    if (toggleDrawerToken > 0) {
      setDrawerOpen((v) => !v);
    }
  }, [toggleDrawerToken]);

  const startDrawerResize = (e: React.MouseEvent) => {
    e.preventDefault();
    const startY = e.clientY;
    const startH = drawerHeight;
    document.body.style.cursor = 'row-resize';
    document.body.style.userSelect = 'none';
    const onMove = (ev: MouseEvent) => {
      const dy = startY - ev.clientY;
      setDrawerHeight(Math.max(130, Math.min(window.innerHeight - 240, startH + dy)));
    };
    const onUp = () => {
      document.body.style.cursor = '';
      document.body.style.userSelect = '';
      window.removeEventListener('mousemove', onMove);
      window.removeEventListener('mouseup', onUp);
    };
    window.addEventListener('mousemove', onMove);
    window.addEventListener('mouseup', onUp);
  };

  if (!open) return null;

  const repoName = workDir.split('/').filter(Boolean).pop() || workDir;

  return (
    <aside
      aria-label="Workspace Side Pane"
      style={
        expanded
          ? undefined
          : { width: `${widthPx}px`, maxWidth: 'calc(100% - 280px)' }
      }
      className={`${
        expanded
          ? 'flex-1 min-w-0'
          : 'shrink-0 min-w-[220px] border-l border-[var(--border-subtle)]'
      } h-full bg-[var(--bg-canvas)] flex flex-col overflow-hidden`}
    >
      {/* Antigravity Side-Pane Tab Bar */}
      <div className="h-10 shrink-0 px-2.5 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2 bg-[var(--bg-surface-2)]/30 select-none">
        <div className="flex items-center gap-0.5 overflow-x-auto min-w-0">
          <PaneTab
            active={tab === 'changes'}
            icon={<GitBranch className="w-3.5 h-3.5" />}
            label="Changes"
            badge={gitDirty > 0 ? String(gitDirty) : undefined}
            onClick={() => onSelectTab('changes')}
          />
          <PaneTab
            active={tab === 'files'}
            icon={<FileCode2 className="w-3.5 h-3.5" />}
            label="Files"
            onClick={() => onSelectTab('files')}
          />
          <PaneTab
            active={tab === 'terminal'}
            icon={<Terminal className="w-3.5 h-3.5" />}
            label="Terminal"
            onClick={() => onSelectTab('terminal')}
          />
          <PaneTab
            active={tab === 'usage'}
            icon={<Gauge className="w-3.5 h-3.5" />}
            label="Usage"
            onClick={() => onSelectTab('usage')}
          />
        </div>

        <div className="flex items-center gap-0.5 shrink-0">
          <button
            type="button"
            onClick={onToggleExpand}
            title={expanded ? 'Restore width' : 'Expand pane'}
            aria-label="Toggle pane width"
            className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
          >
            {expanded ? (
              <Minimize2 className="w-3.5 h-3.5" />
            ) : (
              <Maximize2 className="w-3.5 h-3.5" />
            )}
          </button>
          <button
            type="button"
            onClick={onClose}
            title="Close side pane"
            aria-label="Close side pane"
            className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
          >
            <X className="w-3.5 h-3.5" />
          </button>
        </div>
      </div>

      {/* Tab Content + Resizable Bottom Integrated Terminal Drawer (VS Code Ctrl+`) */}
      <div className="flex-1 flex flex-col min-h-0 min-w-0 overflow-hidden">
        <div className="flex-1 flex min-h-0 min-w-0 overflow-hidden">
          {tab === 'changes' && (
            <ChangesView
              workDir={workDir}
              gitBranch={gitBranch}
              gitDirty={gitDirty}
              gitFiles={gitFiles}
              onRefresh={onRefreshGit}
              onAuditAll={onAuditAllChanges}
              onReviewFile={onReviewFile}
              onAskFile={onAskFile}
              onAskCommit={onAskCommit}
              onToast={onToast}
              onOpenFile={(file, line) => {
                setOpenFileReq({ path: file, line });
                onSelectTab('files');
              }}
              onAskLine={(file, line, code) => {
                const trimmed = code.trim();
                const prompt = trimmed
                  ? `Inspect ${file}:${line} (\`${trimmed.slice(0, 120)}\`) — `
                  : `Inspect ${file}:${line} — `;
                if (onAskSnippet) {
                  onAskSnippet(prompt);
                } else {
                  onReferenceFile(`${file}:${line}`);
                }
              }}
            />
          )}

          {tab === 'files' && (
            <FileTreePane
              workDir={workDir}
              resolvedTheme={resolvedTheme}
              gitFiles={gitFiles}
              initialFile={openFileReq}
              goToLineToken={goToLineToken}
              toggleWrapToken={toggleWrapToken}
              openSearchToken={openSearchToken}
              onClearInitialFile={() => setOpenFileReq(null)}
              onReferenceFile={onReferenceFile}
              onAskSelection={(file, startLine, endLine) => {
                const ref =
                  startLine === endLine ? `${file}:${startLine}` : `${file}:L${startLine}-L${endLine}`;
                if (onAskSnippet) {
                  onAskSnippet(`Explain / modify ${ref} — `);
                } else {
                  onReferenceFile(ref);
                }
              }}
              onStatusChange={setEditorStatus}
              onToast={onToast}
              onSaved={(file) => {
                void onRefreshGit();
                onFileSaved?.(file);
              }}
            />
          )}

          {tab === 'terminal' && (
            <XTermPane workDir={workDir} resolvedTheme={resolvedTheme} />
          )}

          {tab === 'usage' && (
            <UsagePane
              context={context}
              limits={limits}
              teams={teams}
              viewRoleId={viewRoleId}
              onManageCustomizations={onManageCustomizations}
            />
          )}
        </div>

        {/* Integrated Resizable Bottom PTY Terminal Drawer (shown when tab !== 'terminal') */}
        {drawerOpen && tab !== 'terminal' && (
          <div
            style={{ height: `${drawerHeight}px` }}
            className="shrink-0 flex flex-col border-t border-[var(--border-strong)] bg-[var(--bg-canvas)] overflow-hidden"
          >
            <div
              role="separator"
              aria-orientation="horizontal"
              aria-label="Resize bottom terminal drawer"
              onMouseDown={startDrawerResize}
              onDoubleClick={() => setDrawerHeight(230)}
              className="h-1.5 -mt-0.5 cursor-row-resize hover:bg-[var(--accent)]/40 transition-colors shrink-0"
            />
            <div className="flex-1 flex min-h-0 overflow-hidden">
              <XTermPane
                workDir={workDir}
                resolvedTheme={resolvedTheme}
                onCloseDrawer={() => setDrawerOpen(false)}
              />
            </div>
          </div>
        )}
      </div>

      {/* Interactive VS Code Compact Bottom Status Bar */}
      <div className="h-[22px] shrink-0 px-2.5 border-t border-[var(--border-subtle)] bg-[var(--bg-surface-2)]/55 flex items-center justify-between gap-3 text-[10.5px] font-mono text-[var(--text-muted)] select-none">
        <div className="flex items-center gap-2.5 min-w-0">
          <button
            type="button"
            onClick={() => onSelectTab('changes')}
            title="Switch to Source Control / Changes"
            className="inline-flex items-center gap-1 text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer truncate"
          >
            <GitBranch className="w-3 h-3 shrink-0" />
            <span className="truncate">{gitBranch || 'no-git'}</span>
            {gitDirty > 0 && (
              <span className="text-[var(--amber)] tabular-nums">*{gitDirty}</span>
            )}
          </button>
          <span className="opacity-40">·</span>
          <span className="truncate">{repoName}</span>
          {onOpenQuickOpen && (
            <>
              <span className="opacity-40 hidden sm:inline">·</span>
              <button
                type="button"
                onClick={onOpenQuickOpen}
                title="Quick Open File (Cmd/Ctrl+P)"
                className="hidden sm:inline-flex items-center gap-1 hover:text-[var(--text-primary)] cursor-pointer"
              >
                <Search className="w-2.5 h-2.5" />
                <span>⌘P</span>
              </button>
            </>
          )}
        </div>

        <div className="flex items-center gap-2.5 shrink-0 tabular-nums">
          {tab === 'files' && editorStatus && (
            <>
              {editorStatus.dirty && (
                <span className="text-[var(--accent)]">● Unsaved</span>
              )}
              <button
                type="button"
                onClick={() => setGoToLineToken((n) => n + 1)}
                title="Go to Line (Cmd/Ctrl+G)"
                className="hover:text-[var(--text-primary)] hover:underline cursor-pointer"
              >
                Ln {editorStatus.line}, Col {editorStatus.col}
              </button>
              <button
                type="button"
                onClick={() => setToggleWrapToken((n) => n + 1)}
                title="Toggle Word Wrap"
                className="hidden sm:inline hover:text-[var(--text-primary)] cursor-pointer"
              >
                Wrap: {editorStatus.wordWrap ? 'On' : 'Off'}
              </button>
              <span className="hidden md:inline">{editorStatus.totalLines} lines</span>
              <span className="hidden lg:inline">UTF-8</span>
              <span className="text-[var(--text-secondary)]">{editorStatus.language}</span>
            </>
          )}
          <button
            type="button"
            onClick={() => {
              if (tab === 'terminal') {
                onSelectTab('files');
              } else {
                setDrawerOpen((v) => !v);
              }
            }}
            title="Toggle bottom PTY terminal drawer (Ctrl+`)"
            className={`inline-flex items-center gap-1 px-1 rounded cursor-pointer ${
              drawerOpen && tab !== 'terminal'
                ? 'bg-[var(--accent-soft)] text-[var(--accent)]'
                : 'hover:text-[var(--text-primary)]'
            }`}
          >
            <Terminal className="w-3 h-3" />
            <span className="hidden sm:inline">Terminal</span>
          </button>
        </div>
      </div>
    </aside>
  );
};

const PaneTab: React.FC<{
  active: boolean;
  icon: React.ReactNode;
  label: string;
  badge?: string;
  onClick: () => void;
}> = ({ active, icon, label, badge, onClick }) => (
  <button
    type="button"
    onClick={onClick}
    className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md text-[12px] font-medium transition-colors cursor-pointer shrink-0 ${
      active
        ? 'bg-[var(--bg-active)] text-[var(--text-primary)]'
        : 'text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)]'
    }`}
  >
    <span className={active ? 'text-[var(--text-primary)]' : 'text-[var(--text-muted)]'}>
      {icon}
    </span>
    <span>{label}</span>
    {badge && (
      <span className="text-[10.5px] font-mono text-[var(--amber)] tabular-nums">{badge}</span>
    )}
  </button>
);

const UsagePane: React.FC<{
  context: ContextBreakdown;
  limits?: AgentLimits;
  teams: TeamInfo[];
  viewRoleId: string;
  onManageCustomizations: () => void;
}> = ({ context, limits, teams, viewRoleId, onManageCustomizations }) => {
  const allRoles: RoleInfo[] = teams.flatMap((t) => t.roles);
  const activeRole = allRoles.find((r) => r.id === viewRoleId);
  const cap = Math.max(1, context.capacity || 128000);
  const used = Math.max(0, context.used);
  const remaining = Math.max(0, context.remaining || cap - used);
  const watermark = context.watermark_pct || 80;
  const pct = Math.min(100, Math.max(0, context.percent));
  const nearLimit = pct >= watermark;

  const activeDirectives = teams.flatMap((t) =>
    t.directives.map((d, i) => ({ key: `${t.id}-${i}`, team: t.name, text: d }))
  );

  // Radial donut ring geometry (r = 44, circumference ≈ 276.46)
  const radius = 44;
  const circ = 2 * Math.PI * radius;
  const segments = [
    { key: 'system', label: 'System prompt', value: context.system, color: 'var(--violet)' },
    { key: 'tools', label: 'Tool definitions', value: context.tool_defs, color: 'var(--emerald)' },
    { key: 'rules', label: 'Project rules', value: context.rules, color: 'var(--amber)' },
    { key: 'chat', label: 'Conversation', value: context.conversation, color: 'var(--accent)' },
  ];

  // Compute cumulative arc offsets (ensure tiny non-zero segments stay crisp & visible)
  let accFrac = 0;
  const arcs = segments.map((seg) => {
    const rawFrac = seg.value / cap;
    const len = rawFrac * circ;
    const offset = accFrac * circ;
    accFrac += rawFrac;
    return { ...seg, rawFrac, len, offset };
  });

  // Watermark tick angle on ring (starts at -90deg top)
  const wmAngleRad = ((watermark / 100) * 360 - 90) * (Math.PI / 180);
  const wmX1 = 56 + (radius - 6) * Math.cos(wmAngleRad);
  const wmY1 = 56 + (radius - 6) * Math.sin(wmAngleRad);
  const wmX2 = 56 + (radius + 6) * Math.cos(wmAngleRad);
  const wmY2 = 56 + (radius + 6) * Math.sin(wmAngleRad);

  return (
    <div className="flex-1 overflow-y-auto p-5 space-y-6">
      <section className="space-y-4">
        <div className="flex items-center justify-between">
          <div>
            <div className="text-[13px] font-semibold text-[var(--text-primary)]">
              Context Window · {activeRole ? activeRole.name : 'Orchestrator'}
            </div>
            <div className="text-[11px] font-mono text-[var(--text-muted)] mt-0.5">
              Auto-compacts at {watermark}% capacity
            </div>
          </div>
          <span
            className={`px-2 py-0.5 rounded-full text-[10.5px] font-mono font-medium ${
              nearLimit
                ? 'bg-[var(--danger-soft)] text-[var(--danger)]'
                : 'bg-[var(--emerald-soft)] text-[var(--emerald)]'
            }`}
          >
            {nearLimit ? 'Near limit' : 'Healthy'}
          </span>
        </div>

        {/* Radial Context Gauge + Key Window Stats */}
        <div className="p-4 rounded-xl bg-[var(--bg-surface)] border border-[var(--border-subtle)] flex items-center gap-5">
          <div className="relative w-[112px] h-[112px] shrink-0">
            <svg viewBox="0 0 112 112" className="w-full h-full">
              {/* Background Track */}
              <circle
                cx="56"
                cy="56"
                r={radius}
                fill="none"
                stroke="var(--bg-surface-2)"
                strokeWidth="9"
              />
              {/* Proportional Category Arcs */}
              <g transform="rotate(-90 56 56)">
                {arcs.map((arc) =>
                  arc.value > 0 ? (
                    <circle
                      key={arc.key}
                      cx="56"
                      cy="56"
                      r={radius}
                      fill="none"
                      stroke={arc.color}
                      strokeWidth="9"
                      strokeDasharray={`${Math.max(arc.len, 2.5)} ${circ}`}
                      strokeDashoffset={-arc.offset}
                      strokeLinecap="butt"
                    />
                  ) : null
                )}
              </g>
              {/* Auto-compact Watermark Tick */}
              <line
                x1={wmX1}
                y1={wmY1}
                x2={wmX2}
                y2={wmY2}
                stroke="var(--danger)"
                strokeWidth="1.5"
                strokeOpacity="0.7"
              />
            </svg>
            <div className="absolute inset-0 flex flex-col items-center justify-center pointer-events-none">
              <span className="text-[17px] font-semibold font-mono text-[var(--text-primary)] tabular-nums leading-none">
                {pct.toFixed(1)}%
              </span>
              <span className="text-[10px] text-[var(--text-muted)] mt-1">used</span>
            </div>
          </div>

          <div className="flex-1 min-w-0 space-y-2 text-[11.5px] font-mono tabular-nums">
            <div className="flex items-center justify-between gap-2">
              <span className="text-[var(--text-muted)]">Used</span>
              <span className="text-[var(--text-primary)] font-semibold">
                {formatNumber(used)} tok
              </span>
            </div>
            <div className="flex items-center justify-between gap-2">
              <span className="text-[var(--text-muted)]">Available</span>
              <span className="text-[var(--emerald)] font-medium">
                {formatNumber(remaining)} tok
              </span>
            </div>
            <div className="flex items-center justify-between gap-2 pt-1.5 border-t border-[var(--border-subtle)]">
              <span className="text-[var(--text-muted)]">Window</span>
              <span className="text-[var(--text-secondary)]">{formatNumber(cap)} tok</span>
            </div>
          </div>
        </div>

        {/* Per-Category Breakdown Bars */}
        <div className="space-y-2.5">
          {segments.map((seg) => {
            const sharePct = (seg.value / cap) * 100;
            const barWidth = seg.value > 0 ? Math.max(2, Math.min(100, sharePct)) : 0;
            return (
              <div key={seg.key} className="space-y-1">
                <div className="flex items-center justify-between text-[11.5px]">
                  <span className="inline-flex items-center gap-2 text-[var(--text-secondary)]">
                    <span
                      className="w-2 h-2 rounded-full shrink-0"
                      style={{ backgroundColor: seg.color }}
                    />
                    <span>{seg.label}</span>
                  </span>
                  <span className="font-mono tabular-nums flex items-center gap-2">
                    <span className="text-[var(--text-primary)] font-medium">
                      {formatNumber(seg.value)}
                    </span>
                    <span className="text-[10.5px] text-[var(--text-muted)] w-10 text-right">
                      {sharePct.toFixed(1)}%
                    </span>
                  </span>
                </div>
                <div className="h-1.5 rounded-full bg-[var(--bg-surface-2)] overflow-hidden">
                  <div
                    className="h-full rounded-full transition-all duration-300"
                    style={{ width: `${barWidth}%`, backgroundColor: seg.color }}
                  />
                </div>
              </div>
            );
          })}
        </div>
      </section>

      {activeRole && (
        <section className="space-y-2.5 pt-4 border-t border-[var(--border-subtle)]">
          <div className="flex items-center justify-between text-[12px]">
            <span className="font-medium text-[var(--text-primary)]">Allowed tools</span>
            {activeRole.read_only && (
              <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-[var(--violet-soft)] text-[10.5px] font-mono text-[var(--violet)]">
                <Lock className="w-2.5 h-2.5" /> read-only
              </span>
            )}
          </div>
          <div className="flex flex-wrap gap-1.5">
            {activeRole.tools.map((t) => (
              <span
                key={t}
                className="px-2 py-0.5 rounded bg-[var(--bg-code)] border border-[var(--border-subtle)] font-mono text-[11px] text-[var(--text-primary)]"
              >
                {t}
              </span>
            ))}
          </div>
        </section>
      )}

      <section className="space-y-2.5 pt-4 border-t border-[var(--border-subtle)]">
        <div className="flex items-center justify-between text-[12px]">
          <span className="font-medium text-[var(--text-primary)]">Standing rules</span>
          <button
            type="button"
            onClick={onManageCustomizations}
            className="inline-flex items-center gap-1 text-[11.5px] text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
          >
            <span>Customizations</span>
            <ArrowRight className="w-3 h-3" />
          </button>
        </div>
        {activeDirectives.length > 0 ? (
          <div className="space-y-1.5">
            {activeDirectives.map((d) => (
              <div
                key={d.key}
                className="px-3 py-2 rounded-lg bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[12px] text-[var(--text-primary)]"
              >
                <span className="font-semibold text-[var(--accent)] mr-1.5">{d.team}:</span>
                {d.text}
              </div>
            ))}
          </div>
        ) : (
          <div className="text-[12px] text-[var(--text-muted)]">No active standing rules.</div>
        )}
      </section>

      {limits && (
        <section className="space-y-2 pt-4 border-t border-[var(--border-subtle)]">
          <div className="text-[12px] font-medium text-[var(--text-primary)]">Guardrails</div>
          <div className="grid grid-cols-2 gap-2 text-[11.5px] font-mono tabular-nums">
            <Metric label="Max steps" value={`${limits.max_steps}`} />
            <Metric label="Timeout" value={`${limits.timeout_seconds}s`} />
          </div>
        </section>
      )}
    </div>
  );
};

const Metric: React.FC<{ label: string; value: string }> = ({ label, value }) => (
  <div className="px-2.5 py-2 rounded-md bg-[var(--bg-surface)] border border-[var(--border-subtle)]">
    <div className="text-[10.5px] text-[var(--text-muted)]">{label}</div>
    <div className="text-[var(--text-primary)] font-medium mt-0.5">{value}</div>
  </div>
);
