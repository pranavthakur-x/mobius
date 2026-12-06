import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  ChevronDown,
  ChevronRight,
  ChevronsDownUp,
  ChevronsUpDown,
  ExternalLink,
  FileCode2,
  FileJson,
  FileText,
  MessageSquarePlus,
  Search,
  WrapText,
  X,
} from 'lucide-react';
import { computeWordDiff, highlightLineHTML } from '../lib/syntax';

export interface DiffRow {
  kind: 'meta' | 'hunk' | 'add' | 'del' | 'ctx';
  oldNum: string;
  newNum: string;
  text: string;
  hunkRange?: string;
  hunkContext?: string;
  html?: string;
  hunkIdx?: number;
}

export interface SplitRow {
  kind: 'hunk' | 'pair';
  hunkRange?: string;
  hunkContext?: string;
  hunkIdx?: number;
  left?: DiffRow;
  right?: DiffRow;
}

export interface DiffFileSection {
  path: string;
  additions: number;
  deletions: number;
  rows: DiffRow[];
  splitRows: SplitRow[];
}

function smallFileIcon(name: string) {
  const lower = name.toLowerCase();
  if (lower.endsWith('.go')) return <FileCode2 className="w-3.5 h-3.5 text-[#38bdf8] shrink-0" />;
  if (lower.endsWith('.ts') || lower.endsWith('.tsx'))
    return <FileCode2 className="w-3.5 h-3.5 text-[var(--accent)] shrink-0" />;
  if (lower.endsWith('.js') || lower.endsWith('.jsx') || lower.endsWith('.mjs'))
    return <FileCode2 className="w-3.5 h-3.5 text-[var(--amber)] shrink-0" />;
  if (lower.endsWith('.json') || lower.endsWith('.yml') || lower.endsWith('.yaml') || lower.endsWith('.toml'))
    return <FileJson className="w-3.5 h-3.5 text-[var(--amber)] shrink-0" />;
  if (lower.endsWith('.md')) return <FileText className="w-3.5 h-3.5 text-[var(--emerald)] shrink-0" />;
  if (lower.endsWith('.css') || lower.endsWith('.scss'))
    return <FileCode2 className="w-3.5 h-3.5 text-[var(--violet)] shrink-0" />;
  return <FileText className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />;
}

function applyWordDiffs(rows: DiffRow[]) {
  let i = 0;
  while (i < rows.length) {
    if (rows[i].kind === 'del') {
      const delStart = i;
      while (i < rows.length && rows[i].kind === 'del') i++;
      const addStart = i;
      while (i < rows.length && rows[i].kind === 'add') i++;
      const pairCount = Math.min(addStart - delStart, i - addStart);
      for (let k = 0; k < pairCount; k++) {
        const wd = computeWordDiff(rows[delStart + k].text, rows[addStart + k].text);
        if (wd) {
          rows[delStart + k].html = wd.delHtml;
          rows[addStart + k].html = wd.addHtml;
        }
      }
    } else {
      i++;
    }
  }
}

function buildSplitRows(rows: DiffRow[]): SplitRow[] {
  const out: SplitRow[] = [];
  let i = 0;
  while (i < rows.length) {
    const r = rows[i];
    if (r.kind === 'hunk') {
      out.push({
        kind: 'hunk',
        hunkRange: r.hunkRange,
        hunkContext: r.hunkContext,
        hunkIdx: r.hunkIdx,
      });
      i++;
      continue;
    }
    if (r.kind === 'ctx' || r.kind === 'meta') {
      out.push({ kind: 'pair', left: r, right: r });
      i++;
      continue;
    }
    const dels: DiffRow[] = [];
    const adds: DiffRow[] = [];
    while (i < rows.length && rows[i].kind === 'del') dels.push(rows[i++]);
    while (i < rows.length && rows[i].kind === 'add') adds.push(rows[i++]);
    const n = Math.max(dels.length, adds.length);
    for (let k = 0; k < n; k++) {
      out.push({ kind: 'pair', left: dels[k], right: adds[k] });
    }
  }
  return out;
}

export function parseDiffSections(raw: string, fallbackPath: string): { sections: DiffFileSection[]; totalHunks: number } {
  if (!raw.trim()) return { sections: [], totalHunks: 0 };

  const sections: DiffFileSection[] = [];
  let current: DiffFileSection | null = null;
  let oldLine = 0;
  let newLine = 0;
  let globalHunkIdx = 0;

  const ensureSection = (path: string) => {
    if (!current) {
      current = { path: path || fallbackPath || 'diff', additions: 0, deletions: 0, rows: [], splitRows: [] };
      sections.push(current);
    }
    return current;
  };

  for (const line of raw.split('\n')) {
    if (line.startsWith('diff --git ')) {
      const m = /^diff --git a\/.+ b\/(.+)$/.exec(line);
      const nextPath = m ? m[1] : fallbackPath || 'diff';
      current = { path: nextPath, additions: 0, deletions: 0, rows: [], splitRows: [] };
      sections.push(current);
      oldLine = 0;
      newLine = 0;
      continue;
    }
    if (
      line.startsWith('index ') ||
      line.startsWith('--- ') ||
      line.startsWith('+++ ') ||
      line.startsWith('new file mode ') ||
      line.startsWith('deleted file mode ') ||
      line.startsWith('old mode ') ||
      line.startsWith('new mode ') ||
      line.startsWith('similarity index ') ||
      line.startsWith('rename from ') ||
      line.startsWith('rename to ')
    ) {
      continue;
    }
    if (line.startsWith('Binary files ')) {
      const sec = ensureSection(fallbackPath);
      sec.rows.push({ kind: 'meta', oldNum: '', newNum: '', text: line });
      continue;
    }
    if (line.startsWith('@@')) {
      const sec = ensureSection(fallbackPath);
      const m = /^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@(.*)$/.exec(line);
      let hunkRange = line;
      let hunkContext = '';
      if (m) {
        oldLine = parseInt(m[1], 10);
        newLine = parseInt(m[3], 10);
        const newCount = m[4] ? parseInt(m[4], 10) : 1;
        const endLine = newLine + Math.max(0, newCount - 1);
        hunkRange = newCount > 1 ? `Lines ${newLine}–${endLine}` : `Line ${newLine}`;
        hunkContext = (m[5] || '').trim();
      }
      sec.rows.push({
        kind: 'hunk',
        oldNum: '…',
        newNum: '…',
        text: line,
        hunkRange,
        hunkContext,
        hunkIdx: globalHunkIdx++,
      });
      continue;
    }

    const sec = ensureSection(fallbackPath);
    if (line.startsWith('+')) {
      const text = line.slice(1);
      sec.additions++;
      sec.rows.push({
        kind: 'add',
        oldNum: '',
        newNum: String(newLine++),
        text,
        html: highlightLineHTML(text, sec.path),
      });
    } else if (line.startsWith('-')) {
      const text = line.slice(1);
      sec.deletions++;
      sec.rows.push({
        kind: 'del',
        oldNum: String(oldLine++),
        newNum: '',
        text,
        html: highlightLineHTML(text, sec.path),
      });
    } else if (line.startsWith('\\')) {
      sec.rows.push({ kind: 'meta', oldNum: '', newNum: '', text: line });
    } else if (sec.rows.length > 0) {
      const text = line.startsWith(' ') ? line.slice(1) : line;
      sec.rows.push({
        kind: 'ctx',
        oldNum: oldLine > 0 ? String(oldLine++) : '',
        newNum: newLine > 0 ? String(newLine++) : '',
        text,
        html: highlightLineHTML(text, sec.path),
      });
    }
  }

  for (const sec of sections) {
    applyWordDiffs(sec.rows);
    sec.splitRows = buildSplitRows(sec.rows);
  }

  return { sections: sections.filter((s) => s.rows.length > 0), totalHunks: globalHunkIdx };
}

/** GitHub / VS Code 5-block visual diffstat bar. */
export const DiffStatBar: React.FC<{ additions: number; deletions: number }> = ({
  additions,
  deletions,
}) => {
  const total = additions + deletions;
  if (total === 0) return null;
  const blocks = 5;
  const addBlocks = total > 0 ? Math.round((additions / total) * blocks) : 0;
  const delBlocks = total > 0 ? Math.min(blocks - addBlocks, deletions > 0 ? Math.max(1, Math.round((deletions / total) * blocks)) : 0) : 0;
  const clampedAdd = additions > 0 && addBlocks === 0 ? 1 : Math.min(blocks - delBlocks, addBlocks);
  const neutralBlocks = Math.max(0, blocks - clampedAdd - delBlocks);

  return (
    <span className="inline-flex items-center gap-[2px] shrink-0" aria-hidden="true">
      {Array.from({ length: clampedAdd }).map((_, i) => (
        <span key={`a${i}`} className="w-[6px] h-[6px] rounded-[1px] bg-[var(--emerald)]" />
      ))}
      {Array.from({ length: delBlocks }).map((_, i) => (
        <span key={`d${i}`} className="w-[6px] h-[6px] rounded-[1px] bg-[var(--danger)]" />
      ))}
      {Array.from({ length: neutralBlocks }).map((_, i) => (
        <span key={`n${i}`} className="w-[6px] h-[6px] rounded-[1px] bg-[var(--border-strong)] opacity-45" />
      ))}
    </span>
  );
};

interface CodeDiffViewProps {
  rawDiff: string;
  filePath: string;
  layout?: 'unified' | 'split';
  showFileHeaders?: boolean;
  onOpenFile?: (path: string, line?: number) => void;
  onAskLine?: (path: string, line: number, code: string) => void;
}

export const CodeDiffView: React.FC<CodeDiffViewProps> = ({
  rawDiff,
  filePath,
  layout = 'unified',
  showFileHeaders = false,
  onOpenFile,
  onAskLine,
}) => {
  const { sections, totalHunks } = useMemo(
    () => parseDiffSections(rawDiff, filePath),
    [rawDiff, filePath]
  );

  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const [wrap, setWrap] = useState(layout === 'split');
  const [findOpen, setFindOpen] = useState(false);
  const [findQuery, setFindQuery] = useState('');
  const [activeHunk, setActiveHunk] = useState(0);
  const containerRef = useRef<HTMLDivElement | null>(null);
  const findInputRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    setCollapsed({});
    setActiveHunk(0);
  }, [rawDiff]);

  useEffect(() => {
    setWrap(layout === 'split');
  }, [layout]);

  const multiFile = showFileHeaders || sections.length > 1;
  const qLower = findQuery.trim().toLowerCase();

  const matchCount = useMemo(() => {
    if (!qLower) return 0;
    let count = 0;
    for (const sec of sections) {
      for (const r of sec.rows) {
        if (r.kind !== 'hunk' && r.text.toLowerCase().includes(qLower)) count++;
      }
    }
    return count;
  }, [sections, qLower]);

  const jumpHunk = (dir: -1 | 1) => {
    if (totalHunks === 0) return;
    const next = (activeHunk + dir + totalHunks) % totalHunks;
    setActiveHunk(next);
    const el = containerRef.current?.querySelector(`[data-hunk-idx="${next}"]`);
    el?.scrollIntoView({ behavior: 'smooth', block: 'center' });
  };

  if (sections.length === 0) {
    return (
      <div className="p-6 text-[12px] text-[var(--text-muted)] font-mono">
        No textual diff available for {filePath || 'this selection'}.
      </div>
    );
  }

  const allCollapsed = multiFile && sections.every((s) => collapsed[s.path]);

  return (
    <div ref={containerRef} className="flex flex-col min-h-full">
      {/* Compact VS Code Diff Utility Bar (Hunk Nav + Find + Wrap + Collapse All) */}
      <div className="sticky top-0 z-20 px-3 py-1 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)]/95 backdrop-blur-sm flex items-center justify-between gap-2 text-[11px] select-none">
        <div className="flex items-center gap-1.5 min-w-0">
          {totalHunks > 0 && (
            <div className="inline-flex items-center rounded border border-[var(--border-subtle)] bg-[var(--bg-surface-2)]">
              <button
                type="button"
                onClick={() => jumpHunk(-1)}
                title="Previous change"
                className="px-1.5 py-0.5 text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
              >
                ↑
              </button>
              <span className="px-1.5 font-mono text-[10.5px] text-[var(--text-secondary)] border-x border-[var(--border-subtle)] tabular-nums">
                {activeHunk + 1}/{totalHunks}
              </span>
              <button
                type="button"
                onClick={() => jumpHunk(1)}
                title="Next change"
                className="px-1.5 py-0.5 text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
              >
                ↓
              </button>
            </div>
          )}

          {multiFile && (
            <button
              type="button"
              onClick={() => {
                if (allCollapsed) {
                  setCollapsed({});
                } else {
                  const next: Record<string, boolean> = {};
                  for (const s of sections) next[s.path] = true;
                  setCollapsed(next);
                }
              }}
              title={allCollapsed ? 'Expand all files' : 'Collapse all files'}
              className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-surface-2)] text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer"
            >
              {allCollapsed ? (
                <ChevronsUpDown className="w-3 h-3" />
              ) : (
                <ChevronsDownUp className="w-3 h-3" />
              )}
              <span>{allCollapsed ? 'Expand all' : 'Collapse all'}</span>
            </button>
          )}
        </div>

        <div className="flex items-center gap-1.5 shrink-0">
          {findOpen ? (
            <div className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded border border-[var(--border-strong)] bg-[var(--bg-canvas)]">
              <Search className="w-3 h-3 text-[var(--text-muted)] shrink-0" />
              <input
                ref={findInputRef}
                type="text"
                value={findQuery}
                onChange={(e) => setFindQuery(e.target.value)}
                placeholder="Find in diff…"
                className="w-32 bg-transparent text-[11px] text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none"
              />
              {qLower && (
                <span className="font-mono text-[10px] text-[var(--text-muted)] tabular-nums">
                  {matchCount}
                </span>
              )}
              <button
                type="button"
                onClick={() => {
                  setFindQuery('');
                  setFindOpen(false);
                }}
                className="text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
              >
                <X className="w-3 h-3" />
              </button>
            </div>
          ) : (
            <button
              type="button"
              onClick={() => {
                setFindOpen(true);
                window.setTimeout(() => findInputRef.current?.focus(), 20);
              }}
              title="Find in diff"
              className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] cursor-pointer"
            >
              <Search className="w-3 h-3" />
              <span className="hidden sm:inline">Find</span>
            </button>
          )}

          <button
            type="button"
            onClick={() => setWrap((w) => !w)}
            title="Toggle word wrap"
            className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded transition-colors cursor-pointer ${
              wrap
                ? 'bg-[var(--bg-active)] text-[var(--text-primary)]'
                : 'text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)]'
            }`}
          >
            <WrapText className="w-3 h-3" />
            <span className="hidden sm:inline">Wrap</span>
          </button>
        </div>
      </div>

      {/* Per-File Diff Sections */}
      <div className={multiFile ? 'p-2.5 space-y-2.5' : ''}>
        {sections.map((sec) => {
          const isCollapsed = Boolean(collapsed[sec.path]);
          const parts = sec.path.split('/');
          const base = parts.pop() || sec.path;
          const dir = parts.join('/');

          return (
            <div
              key={sec.path}
              data-diff-file={sec.path}
              className={
                multiFile
                  ? 'rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-code)] overflow-hidden'
                  : ''
              }
            >
              {/* Sticky Per-File Diff Header Card (shown for multi-file commits) */}
              {multiFile && (
                <div className="px-2.5 py-1.5 bg-[var(--bg-surface-2)]/70 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2 select-none">
                  <button
                    type="button"
                    onClick={() =>
                      setCollapsed((prev) => ({ ...prev, [sec.path]: !prev[sec.path] }))
                    }
                    className="flex items-center gap-1.5 min-w-0 flex-1 text-left cursor-pointer group"
                  >
                    {isCollapsed ? (
                      <ChevronRight className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />
                    ) : (
                      <ChevronDown className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />
                    )}
                    {smallFileIcon(base)}
                    <span className="font-mono text-[11.5px] truncate">
                      {dir && <span className="text-[var(--text-muted)]">{dir}/</span>}
                      <span className="font-semibold text-[var(--text-primary)] group-hover:text-[var(--accent)]">
                        {base}
                      </span>
                    </span>
                  </button>

                  <div className="flex items-center gap-2 shrink-0">
                    <span className="font-mono text-[10.5px] tabular-nums flex items-center gap-1">
                      {sec.additions > 0 && (
                        <span className="text-[var(--emerald)]">+{sec.additions}</span>
                      )}
                      {sec.deletions > 0 && (
                        <span className="text-[var(--danger)]">-{sec.deletions}</span>
                      )}
                    </span>
                    <DiffStatBar additions={sec.additions} deletions={sec.deletions} />

                    {onOpenFile && (
                      <button
                        type="button"
                        onClick={() => onOpenFile(sec.path)}
                        title={`Open ${sec.path} in Editor`}
                        className="p-1 rounded hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
                      >
                        <ExternalLink className="w-3 h-3" />
                      </button>
                    )}
                  </div>
                </div>
              )}

              {/* Diff Body */}
              {!isCollapsed && (
                <div className="overflow-x-auto">
                  {layout === 'split' ? (
                    <div className="py-1 font-mono text-[11.5px] leading-[1.62] min-w-[540px]">
                      {sec.splitRows.map((sr, idx) => {
                        if (sr.kind === 'hunk') {
                          return (
                            <div
                              key={idx}
                              data-hunk-idx={sr.hunkIdx}
                              style={{ backgroundColor: 'var(--diff-hunk-bg)' }}
                              className="flex items-center gap-2.5 px-3 py-1 my-1 border-y border-[var(--border-subtle)] text-[11px] text-[var(--text-muted)] select-none"
                            >
                              <span className="font-medium text-[var(--text-secondary)]">
                                {sr.hunkRange}
                              </span>
                              {sr.hunkContext && (
                                <span className="truncate opacity-80">{sr.hunkContext}</span>
                              )}
                            </div>
                          );
                        }
                        const l = sr.left;
                        const r = sr.right;
                        const lMatch = Boolean(qLower && l?.text.toLowerCase().includes(qLower));
                        const rMatch = Boolean(qLower && r?.text.toLowerCase().includes(qLower));

                        return (
                          <div key={idx} className="grid grid-cols-2 group/row">
                            {/* Left (Old) */}
                            <div
                              className="flex min-w-0 border-r border-[var(--border-subtle)]/70"
                              style={{
                                backgroundColor: lMatch
                                  ? 'var(--amber-soft)'
                                  : l?.kind === 'del'
                                    ? 'var(--diff-del-bg)'
                                    : !l
                                      ? 'var(--bg-surface-2)'
                                      : undefined,
                              }}
                            >
                              <span
                                className="w-10 shrink-0 select-none text-right pr-2.5 text-[var(--text-muted)] opacity-60 tabular-nums"
                                style={{
                                  backgroundColor:
                                    l?.kind === 'del' ? 'var(--diff-del-gutter)' : undefined,
                                }}
                              >
                                {l?.oldNum ?? ''}
                              </span>
                              <span
                                className={`w-4 shrink-0 select-none text-center font-semibold ${
                                  l?.kind === 'del' ? 'text-[var(--danger)]' : 'text-transparent'
                                }`}
                              >
                                {l?.kind === 'del' ? '−' : ' '}
                              </span>
                              <span
                                className={`${wrap ? 'whitespace-pre-wrap break-words' : 'whitespace-pre'} pr-3 flex-1 min-w-0`}
                                dangerouslySetInnerHTML={{ __html: l?.html ?? '' }}
                              />
                            </div>

                            {/* Right (New) */}
                            <div
                              className="flex min-w-0 relative"
                              style={{
                                backgroundColor: rMatch
                                  ? 'var(--amber-soft)'
                                  : r?.kind === 'add'
                                    ? 'var(--diff-add-bg)'
                                    : !r
                                      ? 'var(--bg-surface-2)'
                                      : undefined,
                              }}
                            >
                              <span
                                className="w-10 shrink-0 select-none text-right pr-2.5 text-[var(--text-muted)] opacity-60 tabular-nums"
                                style={{
                                  backgroundColor:
                                    r?.kind === 'add' ? 'var(--diff-add-gutter)' : undefined,
                                }}
                              >
                                {r?.newNum ?? ''}
                              </span>
                              <span
                                className={`w-4 shrink-0 select-none text-center font-semibold ${
                                  r?.kind === 'add' ? 'text-[var(--emerald)]' : 'text-transparent'
                                }`}
                              >
                                {r?.kind === 'add' ? '+' : ' '}
                              </span>
                              <span
                                className={`${wrap ? 'whitespace-pre-wrap break-words' : 'whitespace-pre'} pr-7 flex-1 min-w-0`}
                                dangerouslySetInnerHTML={{ __html: r?.html ?? '' }}
                              />
                              {onAskLine && r && r.newNum && (
                                <button
                                  type="button"
                                  onClick={() => onAskLine(sec.path, parseInt(r.newNum, 10), r.text)}
                                  title={`Ask AI about ${sec.path}:${r.newNum}`}
                                  className="opacity-0 group-hover/row:opacity-100 absolute right-1 top-0.5 p-0.5 rounded bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--accent)] hover:bg-[var(--accent-soft)] transition-opacity cursor-pointer"
                                >
                                  <MessageSquarePlus className="w-3 h-3" />
                                </button>
                              )}
                            </div>
                          </div>
                        );
                      })}
                    </div>
                  ) : (
                    <div
                      className={`py-1 font-mono text-[12px] leading-[1.62] ${wrap ? '' : 'min-w-max'}`}
                    >
                      {sec.rows.map((row, idx) => {
                        if (row.kind === 'hunk') {
                          return (
                            <div
                              key={idx}
                              data-hunk-idx={row.hunkIdx}
                              style={{ backgroundColor: 'var(--diff-hunk-bg)' }}
                              className="flex items-center gap-3 px-3 py-1 my-1 border-y border-[var(--border-subtle)] text-[11px] text-[var(--text-muted)] select-none"
                            >
                              <span className="w-[74px] text-right opacity-55 shrink-0">…</span>
                              <span className="font-medium text-[var(--text-secondary)]">
                                {row.hunkRange}
                              </span>
                              {row.hunkContext && (
                                <span className="truncate opacity-80">{row.hunkContext}</span>
                              )}
                            </div>
                          );
                        }
                        if (row.kind === 'meta') {
                          return (
                            <div
                              key={idx}
                              className="px-4 py-0.5 text-[11px] text-[var(--text-muted)] italic"
                            >
                              {row.text}
                            </div>
                          );
                        }

                        const isAdd = row.kind === 'add';
                        const isDel = row.kind === 'del';
                        const isMatch = Boolean(qLower && row.text.toLowerCase().includes(qLower));
                        const lineNum = parseInt(row.newNum || row.oldNum || '0', 10);

                        return (
                          <div
                            key={idx}
                            style={{
                              backgroundColor: isMatch
                                ? 'var(--amber-soft)'
                                : isAdd
                                  ? 'var(--diff-add-bg)'
                                  : isDel
                                    ? 'var(--diff-del-bg)'
                                    : undefined,
                              boxShadow: isAdd
                                ? 'inset 2px 0 0 var(--emerald)'
                                : isDel
                                  ? 'inset 2px 0 0 var(--danger)'
                                  : undefined,
                            }}
                            className="flex items-stretch hover:brightness-[1.03] group/row relative"
                          >
                            <span
                              style={{
                                backgroundColor: isAdd
                                  ? 'var(--diff-add-gutter)'
                                  : isDel
                                    ? 'var(--diff-del-gutter)'
                                    : undefined,
                              }}
                              className="w-10 shrink-0 select-none text-right pr-2 text-[var(--text-muted)] opacity-60 tabular-nums"
                            >
                              {row.oldNum}
                            </span>
                            <span
                              style={{
                                backgroundColor: isAdd
                                  ? 'var(--diff-add-gutter)'
                                  : isDel
                                    ? 'var(--diff-del-gutter)'
                                    : undefined,
                              }}
                              className="w-10 shrink-0 select-none text-right pr-2.5 text-[var(--text-muted)] opacity-60 tabular-nums"
                            >
                              {row.newNum}
                            </span>
                            <span
                              className={`w-5 shrink-0 select-none text-center font-semibold ${
                                isAdd
                                  ? 'text-[var(--emerald)]'
                                  : isDel
                                    ? 'text-[var(--danger)]'
                                    : 'text-transparent'
                              }`}
                            >
                              {isAdd ? '+' : isDel ? '−' : ' '}
                            </span>
                            <span
                              className={`${wrap ? 'whitespace-pre-wrap break-words' : 'whitespace-pre'} pr-8 flex-1 min-w-0`}
                              dangerouslySetInnerHTML={{ __html: row.html ?? '' }}
                            />
                            {onAskLine && lineNum > 0 && (
                              <button
                                type="button"
                                onClick={() => onAskLine(sec.path, lineNum, row.text)}
                                title={`Ask AI about ${sec.path}:${lineNum}`}
                                className="opacity-0 group-hover/row:opacity-100 absolute right-2 top-0.5 p-0.5 rounded bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--accent)] hover:bg-[var(--accent-soft)] transition-opacity cursor-pointer"
                              >
                                <MessageSquarePlus className="w-3 h-3" />
                              </button>
                            )}
                          </div>
                        );
                      })}
                    </div>
                  )}
                </div>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
};
