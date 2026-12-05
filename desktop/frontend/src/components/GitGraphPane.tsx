import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  ArrowRight,
  Check,
  ChevronDown,
  ChevronRight,
  Columns2,
  Copy,
  Files,
  GitBranch,
  GitCommitHorizontal,
  GitMerge,
  Loader2,
  Rows2,
  Search,
  Tag,
  X,
} from 'lucide-react';
import type { GitCommit, GitCommitDetail } from '../types/workbench';
import { transport } from '../lib/transport';
import { formatRelativeTime } from '../lib/time';
import { ResizeHandle } from './ResizeHandle';
import { CodeDiffView, DiffStatBar } from './CodeDiffView';

interface GitGraphPaneProps {
  workDir: string;
  refreshToken: number;
  onAskCommit: (commit: GitCommitDetail) => void;
  onOpenFile?: (path: string, line?: number) => void;
  onAskLine?: (path: string, line: number, code: string) => void;
}

const LANE_COLORS = ['#6366f1', '#10b981', '#f59e0b', '#a855f7', '#38bdf8', '#f43f5e'];
const ROW_H = 50;
const LANE_W = 16;
const PAD_X = 14;

interface GraphEdge {
  fromLane: number;
  toLane: number;
  color: string;
}

interface GraphRow {
  commit: GitCommit;
  lane: number;
  color: string;
  incomingLanes: { lane: number; color: string }[];
  outgoingEdges: GraphEdge[];
  maxLane: number;
}

function formatRefBadge(raw: string): { label: string; isTag: boolean; isRemote: boolean } {
  if (raw.startsWith('tag:')) {
    return { label: raw.replace(/^tag:\s*/, ''), isTag: true, isRemote: false };
  }
  if (raw.startsWith('origin/')) {
    return { label: raw.slice('origin/'.length), isTag: false, isRemote: true };
  }
  return { label: raw, isTag: false, isRemote: false };
}

/**
 * Deterministic Git DAG lane layout (VS Code Git Graph style).
 */
function computeGraphRows(commits: GitCommit[]): GraphRow[] {
  const active: (string | null)[] = [];
  const laneColorIdx: number[] = [];
  let nextColor = 0;

  const allocLane = (hash: string): number => {
    const free = active.indexOf(null);
    if (free >= 0) {
      active[free] = hash;
      laneColorIdx[free] = nextColor++;
      return free;
    }
    const idx = active.length;
    active.push(hash);
    laneColorIdx.push(nextColor++);
    return idx;
  };

  const rows: GraphRow[] = [];

  for (const c of commits) {
    const incomingLanes: { lane: number; color: string }[] = [];
    for (let i = 0; i < active.length; i++) {
      if (active[i] !== null) {
        incomingLanes.push({
          lane: i,
          color: LANE_COLORS[laneColorIdx[i] % LANE_COLORS.length],
        });
      }
    }

    let lane = active.indexOf(c.hash);
    if (lane === -1) {
      lane = allocLane(c.hash);
    }
    const color = LANE_COLORS[laneColorIdx[lane] % LANE_COLORS.length];

    for (let i = 0; i < active.length; i++) {
      if (i !== lane && active[i] === c.hash) {
        active[i] = null;
      }
    }

    const outgoingEdges: GraphEdge[] = [];
    const parents = c.parents ?? [];

    if (parents.length === 0) {
      active[lane] = null;
    } else {
      const firstParent = parents[0];
      const existingFirst = active.findIndex((h, idx) => idx !== lane && h === firstParent);
      if (existingFirst >= 0) {
        active[lane] = null;
        outgoingEdges.push({ fromLane: lane, toLane: existingFirst, color });
      } else {
        active[lane] = firstParent;
        outgoingEdges.push({ fromLane: lane, toLane: lane, color });
      }

      for (let p = 1; p < parents.length; p++) {
        const ph = parents[p];
        let pLane = active.indexOf(ph);
        if (pLane === -1) {
          pLane = allocLane(ph);
        }
        const pColor = LANE_COLORS[laneColorIdx[pLane] % LANE_COLORS.length];
        outgoingEdges.push({ fromLane: lane, toLane: pLane, color: pColor });
      }
    }

    for (let i = 0; i < active.length; i++) {
      if (i !== lane && active[i] !== null) {
        outgoingEdges.push({
          fromLane: i,
          toLane: i,
          color: LANE_COLORS[laneColorIdx[i] % LANE_COLORS.length],
        });
      }
    }

    while (active.length > 0 && active[active.length - 1] === null) {
      active.pop();
      laneColorIdx.pop();
    }

    const maxLane = Math.max(
      lane,
      ...incomingLanes.map((x) => x.lane),
      ...outgoingEdges.map((x) => Math.max(x.fromLane, x.toLane))
    );

    rows.push({
      commit: c,
      lane,
      color,
      incomingLanes,
      outgoingEdges,
      maxLane,
    });
  }

  return rows;
}

export const GitGraphPane: React.FC<GitGraphPaneProps> = ({
  workDir,
  refreshToken,
  onAskCommit,
  onOpenFile,
  onAskLine,
}) => {
  const [commits, setCommits] = useState<GitCommit[]>([]);
  const [loading, setLoading] = useState(true);
  const [query, setQuery] = useState('');
  const [selectedHash, setSelectedHash] = useState('');
  const [selectedFile, setSelectedFile] = useState('');
  const [refFilter, setRefFilter] = useState('');
  const [refMenuOpen, setRefMenuOpen] = useState(false);
  const [refSearch, setRefSearch] = useState('');
  const refMenuRef = useRef<HTMLDivElement | null>(null);
  const [filesDrawerOpen, setFilesDrawerOpen] = useState(false);
  const [diffLayout, setDiffLayout] = useState<'unified' | 'split'>('unified');
  const [detail, setDetail] = useState<GitCommitDetail | null>(null);
  const [loadingDetail, setLoadingDetail] = useState(false);
  const [listWidth, setListWidth] = useState(330);
  const [copiedHash, setCopiedHash] = useState(false);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setSelectedHash('');
    setRefFilter('');
    setSelectedFile('');
    setDetail(null);

    void transport
      .gitLog(200)
      .then((list) => {
        if (cancelled) return;
        setCommits(list);
        if (list.length > 0) {
          setSelectedHash(list[0].hash);
        }
      })
      .catch(() => {
        if (!cancelled) setCommits([]);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });

    return () => {
      cancelled = true;
    };
  }, [workDir, refreshToken]);

  useEffect(() => {
    if (!selectedHash) {
      setDetail(null);
      return;
    }
    let cancelled = false;
    setLoadingDetail(true);

    void transport
      .gitCommitDetail(selectedHash, selectedFile)
      .then((d) => {
        if (!cancelled) setDetail(d);
      })
      .catch(() => {
        if (!cancelled) setDetail(null);
      })
      .finally(() => {
        if (!cancelled) setLoadingDetail(false);
      });
    return () => {
      cancelled = true;
    };
  }, [selectedHash, selectedFile, workDir]);

  const rows = useMemo(() => computeGraphRows(commits), [commits]);

  // Close branch/tag select dropdown on outside click or Escape.
  useEffect(() => {
    if (!refMenuOpen) return;
    const onDown = (e: MouseEvent) => {
      if (refMenuRef.current && !refMenuRef.current.contains(e.target as Node)) {
        setRefMenuOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setRefMenuOpen(false);
    };
    window.addEventListener('mousedown', onDown);
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('mousedown', onDown);
      window.removeEventListener('keydown', onKey);
    };
  }, [refMenuOpen]);

  const allRefs = useMemo(() => {
    const seen = new Set<string>();
    const branches: string[] = [];
    const tags: string[] = [];
    const remotes: string[] = [];
    for (const c of commits) {
      for (const r of c.refs ?? []) {
        if (r === 'HEAD' || seen.has(r)) continue;
        seen.add(r);
        if (r.startsWith('tag:')) tags.push(r);
        else if (r.startsWith('origin/')) remotes.push(r);
        else branches.push(r);
      }
    }
    return { branches, tags, remotes, total: branches.length + tags.length + remotes.length };
  }, [commits]);

  // Walk commit parents from the selected ref tip so selecting a branch shows its full reachable history.
  const reachableForRef = useMemo(() => {
    if (!refFilter) return null;
    const byHash = new Map<string, GitCommit>();
    const stack: string[] = [];
    for (const c of commits) {
      byHash.set(c.hash, c);
      if ((c.refs ?? []).includes(refFilter)) {
        stack.push(c.hash);
      }
    }
    const visited = new Set<string>();
    while (stack.length > 0) {
      const cur = stack.pop()!;
      if (visited.has(cur)) continue;
      visited.add(cur);
      const node = byHash.get(cur);
      if (node) {
        for (const p of node.parents ?? []) {
          if (!visited.has(p)) stack.push(p);
        }
      }
    }
    return visited;
  }, [commits, refFilter]);

  const visibleRows = useMemo(() => {
    const q = query.trim().toLowerCase();
    return rows.filter((r) => {
      if (reachableForRef && !reachableForRef.has(r.commit.hash)) {
        return false;
      }
      if (!q) return true;
      return (
        r.commit.subject.toLowerCase().includes(q) ||
        r.commit.short_hash.toLowerCase().includes(q) ||
        r.commit.author.toLowerCase().includes(q) ||
        (r.commit.refs ?? []).some((ref) => ref.toLowerCase().includes(q))
      );
    });
  }, [rows, query, reachableForRef]);

  const graphWidth = useMemo(() => {
    const maxL = visibleRows.reduce((m, r) => Math.max(m, r.maxLane), 0);
    return Math.min(116, Math.max(30, PAD_X * 2 + (maxL + 1) * LANE_W));
  }, [visibleRows]);

  const totals = useMemo(() => {
    if (!detail) return { adds: 0, dels: 0 };
    return detail.files.reduce(
      (acc, f) => ({ adds: acc.adds + f.additions, dels: acc.dels + f.deletions }),
      { adds: 0, dels: 0 }
    );
  }, [detail]);

  const handleListKeyDown = (e: React.KeyboardEvent) => {
    if (visibleRows.length === 0) return;
    const idx = visibleRows.findIndex((r) => r.commit.hash === selectedHash);
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      const next = visibleRows[Math.min(visibleRows.length - 1, idx + 1)];
      if (next) {
        setSelectedHash(next.commit.hash);
        setSelectedFile('');
      }
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      const prev = visibleRows[Math.max(0, idx - 1)];
      if (prev) {
        setSelectedHash(prev.commit.hash);
        setSelectedFile('');
      }
    }
  };

  if (loading) {
    return (
      <div className="flex-1 flex items-center justify-center gap-2 text-[12.5px] text-[var(--text-muted)]">
        <Loader2 className="w-4 h-4 animate-spin text-[var(--accent)]" />
        <span>Loading git commit graph…</span>
      </div>
    );
  }

  if (commits.length === 0) {
    return (
      <div className="flex-1 flex flex-col items-center justify-center px-6 text-center space-y-2">
        <GitCommitHorizontal className="w-6 h-6 text-[var(--text-muted)]" />
        <div className="text-[13.5px] font-medium text-[var(--text-primary)]">
          No git commits in this workspace
        </div>
        <div className="text-[12px] text-[var(--text-muted)] max-w-xs">
          Switch to a git repository in Projects or initialize git to inspect its commit tree.
        </div>
      </div>
    );
  }

  return (
    <div className="flex-1 flex min-h-0 min-w-0 overflow-hidden">
      {/* Left Interactive VS Code Git Graph Rail */}
      <div
        style={{ width: `${listWidth}px` }}
        className="shrink-0 min-w-[230px] border-r border-[var(--border-subtle)] bg-[var(--bg-surface-2)]/25 flex flex-col"
      >
        <div className="p-2 border-b border-[var(--border-subtle)] space-y-1.5 shrink-0">
          <div className="relative">
            <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-2 top-1/2 -translate-y-1/2 pointer-events-none" />
            <input
              type="text"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={`Search ${commits.length} commits, refs, authors…`}
              className="w-full pl-7 pr-6 py-1 rounded-md bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[11.5px] text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-[var(--border-strong)]"
            />
            {query && (
              <button
                type="button"
                onClick={() => setQuery('')}
                className="absolute right-1.5 top-1/2 -translate-y-1/2 p-0.5 text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
              >
                <X className="w-3 h-3" />
              </button>
            )}
          </div>

          {allRefs.total > 0 && (
            <div ref={refMenuRef} className="relative">
              <button
                type="button"
                onClick={() => {
                  setRefMenuOpen((v) => !v);
                  setRefSearch('');
                }}
                aria-haspopup="listbox"
                aria-expanded={refMenuOpen}
                className={`w-full px-2.5 py-1 rounded-md border text-[11.5px] font-mono flex items-center justify-between gap-2 transition-colors cursor-pointer ${
                  refFilter
                    ? 'bg-[var(--accent-soft)] border-[var(--accent)]/40 text-[var(--accent)] font-medium'
                    : 'bg-[var(--bg-surface)] border-[var(--border-subtle)] text-[var(--text-secondary)] hover:border-[var(--border-strong)] hover:text-[var(--text-primary)]'
                }`}
              >
                <span className="flex items-center gap-1.5 min-w-0 truncate">
                  {refFilter && refFilter.startsWith('tag:') ? (
                    <Tag className="w-3 h-3 shrink-0" />
                  ) : (
                    <GitBranch className="w-3 h-3 shrink-0 opacity-80" />
                  )}
                  <span className="truncate">
                    {refFilter
                      ? formatRefBadge(refFilter).label
                      : `All branches & tags (${allRefs.total})`}
                  </span>
                </span>
                <span className="flex items-center gap-1 shrink-0">
                  {refFilter && (
                    <span
                      role="button"
                      tabIndex={0}
                      title="Clear branch filter"
                      onClick={(e) => {
                        e.stopPropagation();
                        setRefFilter('');
                      }}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter' || e.key === ' ') {
                          e.stopPropagation();
                          setRefFilter('');
                        }
                      }}
                      className="p-0.5 rounded hover:bg-[var(--bg-surface)]/70"
                    >
                      <X className="w-3 h-3" />
                    </span>
                  )}
                  <ChevronDown className="w-3.5 h-3.5 opacity-70" />
                </span>
              </button>

              {refMenuOpen && (
                <div
                  role="listbox"
                  className="absolute left-0 right-0 top-[calc(100%+4px)] z-40 rounded-lg bg-[var(--bg-surface)] border border-[var(--border-strong)] overflow-hidden animate-in"
                  style={{ boxShadow: 'var(--shadow-float)' }}
                >
                  {allRefs.total > 6 && (
                    <div className="p-1.5 border-b border-[var(--border-subtle)]">
                      <div className="relative">
                        <Search className="w-3 h-3 text-[var(--text-muted)] absolute left-2 top-1/2 -translate-y-1/2 pointer-events-none" />
                        <input
                          type="text"
                          value={refSearch}
                          onChange={(e) => setRefSearch(e.target.value)}
                          placeholder="Filter branches & tags…"
                          autoFocus
                          className="w-full pl-6 pr-2 py-1 rounded bg-[var(--bg-surface-2)] border border-[var(--border-subtle)] text-[11px] font-mono text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-[var(--border-strong)]"
                        />
                      </div>
                    </div>
                  )}

                  <div className="max-h-60 overflow-y-auto py-1">
                    <button
                      type="button"
                      onClick={() => {
                        setRefFilter('');
                        setRefMenuOpen(false);
                      }}
                      className={`w-full px-2.5 py-1.5 text-left text-[11.5px] font-mono flex items-center justify-between gap-2 cursor-pointer ${
                        refFilter === ''
                          ? 'bg-[var(--bg-active)] text-[var(--text-primary)] font-medium'
                          : 'text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'
                      }`}
                    >
                      <span className="flex items-center gap-1.5 truncate">
                        <GitBranch className="w-3 h-3 text-[var(--text-muted)] shrink-0" />
                        <span>All branches & tags</span>
                      </span>
                      {refFilter === '' && <Check className="w-3 h-3 text-[var(--accent)] shrink-0" />}
                    </button>

                    {(
                      [
                        { title: 'Branches', items: allRefs.branches, isTag: false },
                        { title: 'Tags', items: allRefs.tags, isTag: true },
                        { title: 'Remotes', items: allRefs.remotes, isTag: false },
                      ] as const
                    ).map((group) => {
                      const qRef = refSearch.trim().toLowerCase();
                      const filtered = qRef
                        ? group.items.filter((r) => r.toLowerCase().includes(qRef))
                        : group.items;
                      if (filtered.length === 0) return null;
                      return (
                        <div key={group.title} className="mt-1">
                          <div className="px-2.5 py-1 text-[9.5px] uppercase tracking-[0.06em] font-semibold text-[var(--text-muted)] select-none">
                            {group.title}
                          </div>
                          {filtered.map((ref) => {
                            const { label } = formatRefBadge(ref);
                            const active = refFilter === ref;
                            return (
                              <button
                                key={ref}
                                type="button"
                                title={ref}
                                onClick={() => {
                                  setRefFilter(ref);
                                  setRefMenuOpen(false);
                                  const tip = commits.find((c) => (c.refs ?? []).includes(ref));
                                  if (tip) {
                                    setSelectedHash(tip.hash);
                                    setSelectedFile('');
                                  }
                                }}
                                className={`w-full px-2.5 py-1.5 text-left text-[11.5px] font-mono flex items-center justify-between gap-2 cursor-pointer ${
                                  active
                                    ? 'bg-[var(--bg-active)] text-[var(--text-primary)] font-medium'
                                    : 'text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'
                                }`}
                              >
                                <span className="flex items-center gap-1.5 min-w-0 truncate">
                                  {group.isTag ? (
                                    <Tag className="w-3 h-3 text-[var(--amber)] shrink-0" />
                                  ) : (
                                    <GitBranch className="w-3 h-3 text-[var(--emerald)] shrink-0" />
                                  )}
                                  <span className="truncate">{label}</span>
                                </span>
                                {active && <Check className="w-3 h-3 text-[var(--accent)] shrink-0" />}
                              </button>
                            );
                          })}
                        </div>
                      );
                    })}
                  </div>
                </div>
              )}
            </div>
          )}
        </div>

        <div
          className="flex-1 overflow-y-auto select-none focus:outline-none"
          tabIndex={0}
          onKeyDown={handleListKeyDown}
        >
          {visibleRows.map((row) => {
            const active = row.commit.hash === selectedHash;
            const isMerge = (row.commit.parents?.length ?? 0) > 1;
            const cy = ROW_H / 2;
            const cx = PAD_X + row.lane * LANE_W;

            return (
              <button
                key={row.commit.hash}
                type="button"
                onClick={() => {
                  setSelectedHash(row.commit.hash);
                  setSelectedFile('');
                }}
                style={{ height: `${ROW_H}px` }}
                className={`w-full pr-3 flex items-center gap-2 text-left transition-colors cursor-pointer border-b border-[var(--border-subtle)]/30 ${
                  active
                    ? 'bg-[var(--bg-active)] text-[var(--text-primary)]'
                    : 'text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'
                }`}
              >
                {/* SVG DAG Lane Cell */}
                <svg
                  width={graphWidth}
                  height={ROW_H}
                  className="shrink-0 overflow-visible"
                  aria-hidden="true"
                >
                  {row.incomingLanes.map((inc) => {
                    const x = PAD_X + inc.lane * LANE_W;
                    return (
                      <line
                        key={`in-${inc.lane}`}
                        x1={x}
                        y1={0}
                        x2={x}
                        y2={cy}
                        stroke={inc.color}
                        strokeWidth={2}
                        strokeOpacity={0.85}
                      />
                    );
                  })}

                  {row.outgoingEdges.map((ed, idx) => {
                    const x1 = PAD_X + ed.fromLane * LANE_W;
                    const x2 = PAD_X + ed.toLane * LANE_W;
                    if (x1 === x2) {
                      return (
                        <line
                          key={`out-${idx}`}
                          x1={x1}
                          y1={cy}
                          x2={x2}
                          y2={ROW_H}
                          stroke={ed.color}
                          strokeWidth={2}
                          strokeOpacity={0.85}
                        />
                      );
                    }
                    return (
                      <path
                        key={`curve-${idx}`}
                        d={`M ${x1} ${cy} C ${x1} ${ROW_H - 4}, ${x2} ${cy + 4}, ${x2} ${ROW_H}`}
                        fill="none"
                        stroke={ed.color}
                        strokeWidth={2}
                        strokeOpacity={0.85}
                      />
                    );
                  })}

                  {row.commit.is_head && (
                    <circle
                      cx={cx}
                      cy={cy}
                      r={6.5}
                      fill={row.color}
                      fillOpacity={0.18}
                      stroke={row.color}
                      strokeWidth={1.5}
                    />
                  )}
                  <circle
                    cx={cx}
                    cy={cy}
                    r={row.commit.is_head ? 3.8 : isMerge ? 3.6 : 3.2}
                    fill={isMerge ? 'var(--bg-canvas)' : row.color}
                    stroke={isMerge ? row.color : 'var(--bg-canvas)'}
                    strokeWidth={isMerge ? 2 : 1.3}
                  />
                </svg>

                {/* Crisp 2-Line VS Code Commit Metadata */}
                <div className="flex-1 min-w-0 flex flex-col justify-center gap-0.5">
                  <div className="flex items-center gap-1.5 min-w-0">
                    <span
                      title={row.commit.subject}
                      className={`text-[12px] truncate flex-1 ${
                        active ? 'font-semibold text-[var(--text-primary)]' : 'font-medium'
                      }`}
                    >
                      {row.commit.subject}
                    </span>
                  </div>

                  <div className="flex items-center gap-1.5 min-w-0 text-[10.5px] text-[var(--text-muted)]">
                    <span className="font-mono text-[10px] text-[var(--text-secondary)] shrink-0">
                      {row.commit.short_hash}
                    </span>

                    {row.commit.refs && row.commit.refs.length > 0 && (
                      <span className="inline-flex items-center gap-1 shrink-0 max-w-[130px]">
                        {row.commit.refs.slice(0, 2).map((rawRef) => {
                          const { label, isTag, isRemote } = formatRefBadge(rawRef);
                          return (
                            <span
                              key={rawRef}
                              title={rawRef}
                              className={`inline-flex items-center gap-0.5 px-1.5 py-[1px] rounded text-[9.5px] font-mono font-medium truncate max-w-[105px] ${
                                row.commit.is_head
                                  ? 'bg-[var(--accent-soft)] text-[var(--accent)]'
                                  : isTag
                                    ? 'bg-[var(--amber-soft)] text-[var(--amber)]'
                                    : isRemote
                                      ? 'bg-[var(--bg-surface)] text-[var(--text-muted)] border border-[var(--border-subtle)]'
                                      : 'bg-[var(--emerald-soft)] text-[var(--emerald)]'
                              }`}
                            >
                              {isTag ? (
                                <Tag className="w-2.5 h-2.5 shrink-0" />
                              ) : (
                                <GitBranch className="w-2.5 h-2.5 shrink-0" />
                              )}
                              <span className="truncate">{label}</span>
                            </span>
                          );
                        })}
                      </span>
                    )}

                    {isMerge && (
                      <GitMerge className="w-3 h-3 text-[var(--violet)] shrink-0" />
                    )}

                    <span className="truncate flex-1">{row.commit.author}</span>

                    <span className="font-mono text-[10px] shrink-0 tabular-nums">
                      {formatRelativeTime(row.commit.date, true)}
                    </span>
                  </div>
                </div>
              </button>
            );
          })}
        </div>
      </div>

      <ResizeHandle
        ariaLabel="Resize commit graph list"
        onDelta={(dx) => setListWidth((w) => Math.max(230, Math.min(540, w + dx)))}
        onReset={() => setListWidth(330)}
      />

      {/* Right Commit Inspector + Multi-File Collapsible Diff Cards */}
      <div className="flex-1 flex flex-col min-w-0 overflow-hidden bg-[var(--bg-canvas)]">
        {loadingDetail && !detail ? (
          <div className="p-6 flex items-center gap-2 text-[12px] text-[var(--text-muted)]">
            <Loader2 className="w-4 h-4 animate-spin text-[var(--accent)]" />
            <span>Loading commit…</span>
          </div>
        ) : detail ? (
          <>
            {/* Compact Commit Metadata Header */}
            <div className="px-4 py-2.5 border-b border-[var(--border-subtle)] bg-[var(--bg-surface-2)]/25 space-y-2 shrink-0">
              <div className="flex items-start justify-between gap-3">
                <div className="min-w-0 space-y-1">
                  <div className="text-[13px] font-semibold text-[var(--text-primary)] leading-snug">
                    {detail.subject}
                  </div>
                  <div className="flex items-center gap-2 flex-wrap text-[11px] font-mono text-[var(--text-muted)]">
                    <button
                      type="button"
                      onClick={async () => {
                        await navigator.clipboard.writeText(detail.hash);
                        setCopiedHash(true);
                        window.setTimeout(() => setCopiedHash(false), 1400);
                      }}
                      title="Copy full commit hash"
                      className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-primary)] hover:border-[var(--border-strong)] cursor-pointer"
                    >
                      <span>{detail.short_hash}</span>
                      {copiedHash ? (
                        <Check className="w-2.5 h-2.5 text-[var(--emerald)]" />
                      ) : (
                        <Copy className="w-2.5 h-2.5 text-[var(--text-muted)]" />
                      )}
                    </button>
                    <span>{detail.author}</span>
                    {detail.date && (
                      <>
                        <span>·</span>
                        <span>{formatRelativeTime(detail.date)}</span>
                      </>
                    )}
                    {detail.files.length > 0 && (
                      <>
                        <span>·</span>
                        <span className="inline-flex items-center gap-1.5">
                          <span className="text-[var(--text-secondary)]">
                            {detail.files.length} {detail.files.length === 1 ? 'file' : 'files'}
                          </span>
                          {totals.adds > 0 && (
                            <span className="text-[var(--emerald)]">+{totals.adds}</span>
                          )}
                          {totals.dels > 0 && (
                            <span className="text-[var(--danger)]">-{totals.dels}</span>
                          )}
                        </span>
                      </>
                    )}
                  </div>
                </div>

                <div className="flex items-center gap-1.5 shrink-0">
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
                    onClick={() => onAskCommit(detail)}
                    className="inline-flex items-center gap-1 px-2.5 py-1 rounded-md bg-[var(--bg-surface-2)] hover:bg-[var(--bg-hover)] border border-[var(--border-subtle)] text-[11.5px] font-medium text-[var(--text-primary)] transition-colors cursor-pointer shrink-0"
                  >
                    <span>Ask</span>
                    <ArrowRight className="w-3 h-3" />
                  </button>
                </div>
              </div>

              {detail.body && (
                <p className="text-[12px] text-[var(--text-secondary)] whitespace-pre-wrap leading-relaxed">
                  {detail.body}
                </p>
              )}

              {/* Clean Collapsible Changed-Files Drawer Bar (No Messy Chip Wall) */}
              {detail.files.length > 0 && (
                <div className="pt-0.5 space-y-1.5">
                  <div className="flex items-center justify-between gap-2">
                    <button
                      type="button"
                      onClick={() => setFilesDrawerOpen((v) => !v)}
                      className="inline-flex items-center gap-1.5 text-[11px] font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer select-none"
                    >
                      {filesDrawerOpen ? (
                        <ChevronDown className="w-3.5 h-3.5 text-[var(--text-muted)]" />
                      ) : (
                        <ChevronRight className="w-3.5 h-3.5 text-[var(--text-muted)]" />
                      )}
                      <Files className="w-3.5 h-3.5 text-[var(--text-muted)]" />
                      <span>
                        {selectedFile
                          ? `Filtered: ${selectedFile}`
                          : `Changed files (${detail.files.length})`}
                      </span>
                    </button>

                    {selectedFile && (
                      <button
                        type="button"
                        onClick={() => setSelectedFile('')}
                        className="text-[11px] font-mono text-[var(--accent)] hover:underline cursor-pointer"
                      >
                        Show all {detail.files.length} files
                      </button>
                    )}
                  </div>

                  {filesDrawerOpen && (
                    <div className="max-h-40 overflow-y-auto rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] divide-y divide-[var(--border-subtle)]/50">
                      <button
                        type="button"
                        onClick={() => {
                          setSelectedFile('');
                          setFilesDrawerOpen(false);
                        }}
                        className={`w-full px-2.5 py-1.5 text-left text-[11.5px] font-mono flex items-center justify-between cursor-pointer ${
                          selectedFile === ''
                            ? 'bg-[var(--bg-active)] text-[var(--text-primary)] font-medium'
                            : 'text-[var(--text-secondary)] hover:bg-[var(--bg-hover)]'
                        }`}
                      >
                        <span>All changed files ({detail.files.length})</span>
                        <DiffStatBar additions={totals.adds} deletions={totals.dels} />
                      </button>
                      {detail.files.map((f) => {
                        const parts = f.path.split('/');
                        const base = parts.pop() || f.path;
                        const dir = parts.join('/');
                        const active = selectedFile === f.path;
                        return (
                          <button
                            key={f.path}
                            type="button"
                            onClick={() => {
                              setSelectedFile(f.path);
                              setFilesDrawerOpen(false);
                            }}
                            className={`w-full px-2.5 py-1.5 text-left text-[11.5px] font-mono flex items-center justify-between gap-2 cursor-pointer ${
                              active
                                ? 'bg-[var(--bg-active)] text-[var(--text-primary)] font-medium'
                                : 'text-[var(--text-secondary)] hover:bg-[var(--bg-hover)]'
                            }`}
                          >
                            <span className="truncate min-w-0">
                              {dir && <span className="text-[var(--text-muted)]">{dir}/</span>}
                              <span>{base}</span>
                            </span>
                            <span className="inline-flex items-center gap-2 shrink-0 tabular-nums text-[10.5px]">
                              {f.additions > 0 && (
                                <span className="text-[var(--emerald)]">+{f.additions}</span>
                              )}
                              {f.deletions > 0 && (
                                <span className="text-[var(--danger)]">-{f.deletions}</span>
                              )}
                              <DiffStatBar additions={f.additions} deletions={f.deletions} />
                            </span>
                          </button>
                        );
                      })}
                    </div>
                  )}
                </div>
              )}
            </div>

            {/* Multi-File Collapsible Syntax-Highlighted Diff */}
            <div className="flex-1 overflow-auto bg-[var(--bg-code)]">
              {loadingDetail ? (
                <div className="p-5 flex items-center gap-2 text-[12px] text-[var(--text-muted)]">
                  <Loader2 className="w-3.5 h-3.5 animate-spin text-[var(--accent)]" />
                  <span>Loading diff…</span>
                </div>
              ) : (
                <CodeDiffView
                  rawDiff={detail.diff}
                  filePath={selectedFile || detail.files[0]?.path || ''}
                  layout={diffLayout}
                  showFileHeaders={selectedFile === '' && detail.files.length > 0}
                  onOpenFile={onOpenFile}
                  onAskLine={onAskLine}
                />
              )}
            </div>
          </>
        ) : (
          <div className="h-full flex items-center justify-center text-[12px] text-[var(--text-muted)]">
            Select a commit to inspect its changes
          </div>
        )}
      </div>
    </div>
  );
};
