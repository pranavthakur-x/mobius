import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Braces,
  CaseSensitive,
  Check,
  ChevronDown,
  ChevronRight,
  ChevronsDownUp,
  Copy,
  FileCode2,
  FileJson,
  FilePlus2,
  FileText,
  Folder,
  FolderOpen,
  FolderPlus,
  FolderTree,
  Loader2,
  MessageSquarePlus,
  Pencil,
  RefreshCw,
  Regex,
  Save,
  Search,
  Trash2,
  WrapText,
  X,
} from 'lucide-react';
import type { DirEntry, GitFile, SearchMatch } from '../types/workbench';
import { transport } from '../lib/transport';
import { detectLanguage } from '../lib/syntax';
import { ResizeHandle } from './ResizeHandle';
import {
  CodeEditor,
  extractSymbols,
  type CodeEditorHandle,
  type CursorInfo,
} from './CodeEditor';

export interface ActiveEditorStatus {
  filePath: string;
  language: string;
  line: number;
  col: number;
  totalLines: number;
  dirty: boolean;
  wordWrap: boolean;
}

interface OpenTab {
  path: string;
  savedContent: string;
  content: string;
  loading: boolean;
  error?: string;
}

interface FileTreePaneProps {
  workDir: string;
  resolvedTheme: 'light' | 'dark';
  gitFiles?: GitFile[];
  initialFile?: { path: string; line?: number } | null;
  goToLineToken?: number;
  toggleWrapToken?: number;
  openSearchToken?: number;
  onClearInitialFile?: () => void;
  onReferenceFile: (file: string) => void;
  onAskSelection?: (file: string, startLine: number, endLine: number, snippet: string) => void;
  onStatusChange?: (status: ActiveEditorStatus | null) => void;
  onSaved?: (file: string) => void;
  onToast?: (msg: string) => void;
}

function fileIcon(name: string) {
  const lower = name.toLowerCase();
  if (lower.endsWith('.go')) {
    return <FileCode2 className="w-3.5 h-3.5 text-[#38bdf8] shrink-0" />;
  }
  if (lower.endsWith('.ts') || lower.endsWith('.tsx')) {
    return <FileCode2 className="w-3.5 h-3.5 text-[var(--accent)] shrink-0" />;
  }
  if (lower.endsWith('.js') || lower.endsWith('.jsx') || lower.endsWith('.mjs')) {
    return <FileCode2 className="w-3.5 h-3.5 text-[var(--amber)] shrink-0" />;
  }
  if (
    lower.endsWith('.json') ||
    lower.endsWith('.toml') ||
    lower.endsWith('.yml') ||
    lower.endsWith('.yaml')
  ) {
    return <FileJson className="w-3.5 h-3.5 text-[var(--amber)] shrink-0" />;
  }
  if (lower.endsWith('.md') || lower.endsWith('.txt')) {
    return <FileText className="w-3.5 h-3.5 text-[var(--emerald)] shrink-0" />;
  }
  if (lower.endsWith('.css') || lower.endsWith('.scss')) {
    return <FileCode2 className="w-3.5 h-3.5 text-[var(--violet)] shrink-0" />;
  }
  return <FileText className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />;
}

export const FileTreePane: React.FC<FileTreePaneProps> = ({
  workDir,
  resolvedTheme,
  gitFiles = [],
  initialFile,
  goToLineToken = 0,
  toggleWrapToken = 0,
  openSearchToken = 0,
  onClearInitialFile,
  onReferenceFile,
  onAskSelection,
  onStatusChange,
  onSaved,
  onToast,
}) => {
  const [treeWidth, setTreeWidth] = useState(235);
  const [sidebarMode, setSidebarMode] = useState<'explorer' | 'search'>('explorer');

  // Inline Create / Rename / Context Menu state
  const [inlinePrompt, setInlinePrompt] = useState<{
    kind: 'new-file' | 'new-folder' | 'rename';
    parentDir: string;
    targetPath?: string;
    value: string;
  } | null>(null);
  const [treeMenu, setTreeMenu] = useState<{
    x: number;
    y: number;
    entry: DirEntry;
  } | null>(null);
  const [confirmDeletePath, setConfirmDeletePath] = useState<string | null>(null);

  // Explorer state
  const [query, setQuery] = useState('');
  const [quickFiles, setQuickFiles] = useState<string[]>([]);
  const [dirMap, setDirMap] = useState<Record<string, DirEntry[]>>({});
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const [loadingDirs, setLoadingDirs] = useState<Record<string, boolean>>({});

  // Workspace Grep Search state
  const [grepQuery, setGrepQuery] = useState('');
  const [grepCase, setGrepCase] = useState(false);
  const [grepRegex, setGrepRegex] = useState(false);
  const [grepLoading, setGrepLoading] = useState(false);
  const [grepError, setGrepError] = useState('');
  const [grepResults, setGrepResults] = useState<SearchMatch[]>([]);
  const [collapsedSearchFiles, setCollapsedSearchFiles] = useState<Record<string, boolean>>({});

  // Multi-tab Editor state
  const [tabs, setTabs] = useState<OpenTab[]>([]);
  const [activePath, setActivePath] = useState('');
  const [wordWrap, setWordWrap] = useState(false);
  const [saving, setSaving] = useState(false);
  const [justSaved, setJustSaved] = useState(false);
  const [copied, setCopied] = useState(false);
  const [outlineOpen, setOutlineOpen] = useState(false);
  const [cursor, setCursor] = useState<CursorInfo>({
    line: 1,
    col: 1,
    selectedLines: 0,
    selStartLine: 1,
    selEndLine: 1,
    selectedText: '',
  });
  const [jumpRequest, setJumpRequest] = useState<{ line: number; token: number } | null>(null);
  const editorRef = useRef<CodeEditorHandle | null>(null);

  const workDirRef = useRef(workDir);
  useEffect(() => {
    workDirRef.current = workDir;
  }, [workDir]);

  const gitStatusMap = useMemo(() => {
    const fileStatus = new Map<string, string>();
    const dirtyDirs = new Set<string>();
    for (const f of gitFiles) {
      fileStatus.set(f.path, f.status);
      const parts = f.path.split('/');
      for (let i = 1; i < parts.length; i++) {
        dirtyDirs.add(parts.slice(0, i).join('/'));
      }
    }
    return { fileStatus, dirtyDirs };
  }, [gitFiles]);

  const loadDir = useCallback(async (relPath: string, expectedDir = workDirRef.current) => {
    setLoadingDirs((prev) => ({ ...prev, [relPath]: true }));
    try {
      const entries = await transport.listDir(relPath);
      if (workDirRef.current !== expectedDir) return;
      setDirMap((prev) => ({ ...prev, [relPath]: entries }));
    } catch {
      if (workDirRef.current !== expectedDir) return;
      setDirMap((prev) => ({ ...prev, [relPath]: [] }));
    } finally {
      if (workDirRef.current === expectedDir) {
        setLoadingDirs((prev) => ({ ...prev, [relPath]: false }));
      }
    }
  }, []);

  // Reset tree & open tabs when switching project workspace.
  useEffect(() => {
    workDirRef.current = workDir;
    setDirMap({});
    setExpanded({});
    setTabs([]);
    setActivePath('');
    setGrepResults([]);
    void loadDir('', workDir);
  }, [workDir, loadDir]);

  const openFileTab = useCallback(
    (relPath: string, jumpLine?: number) => {
      if (!relPath) return;
      setActivePath(relPath);
      setOutlineOpen(false);
      if (jumpLine && jumpLine > 0) {
        setJumpRequest({ line: jumpLine, token: Date.now() });
      }

      // Expand ancestor directories so the file is visible in Explorer.
      const parts = relPath.split('/');
      for (let i = 1; i < parts.length; i++) {
        const ancestor = parts.slice(0, i).join('/');
        setExpanded((prev) => (prev[ancestor] ? prev : { ...prev, [ancestor]: true }));
        void loadDir(ancestor, workDirRef.current);
      }

      setTabs((prev) => {
        if (prev.some((t) => t.path === relPath)) return prev;
        return [...prev, { path: relPath, savedContent: '', content: '', loading: true }];
      });

      // Only fetch if not already loaded in tabs.
      const expectedDir = workDirRef.current;
      void transport
        .readFile(relPath)
        .then((text) => {
          if (workDirRef.current !== expectedDir) return;
          setTabs((prev) =>
            prev.map((t) => {
              if (t.path !== relPath) return t;
              // Preserve unsaved edits if tab was already loaded & dirty.
              if (!t.loading && t.content !== t.savedContent) return t;
              return { ...t, savedContent: text, content: text, loading: false, error: undefined };
            })
          );
        })
        .catch((err) => {
          if (workDirRef.current !== expectedDir) return;
          setTabs((prev) =>
            prev.map((t) =>
              t.path === relPath
                ? {
                    ...t,
                    loading: false,
                    error: err instanceof Error ? err.message : 'Unable to read file',
                  }
                : t
            )
          );
        });
    },
    [loadDir]
  );

  // Jump from Changes ("Open full file") or Commit Diff Card.
  useEffect(() => {
    if (!initialFile?.path) return;
    openFileTab(initialFile.path, initialFile.line);
    onClearInitialFile?.();
  }, [initialFile, openFileTab, onClearInitialFile]);

  // Explorer filename filter
  useEffect(() => {
    const q = query.trim();
    if (!q) {
      setQuickFiles([]);
      return;
    }
    let cancelled = false;
    const timer = window.setTimeout(() => {
      void transport
        .listFiles(q)
        .then((list) => {
          if (!cancelled) setQuickFiles(list);
        })
        .catch(() => {
          if (!cancelled) setQuickFiles([]);
        });
    }, 60);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [query, workDir]);

  // Workspace Grep Search (debounced)
  useEffect(() => {
    if (sidebarMode !== 'search') return;
    const q = grepQuery.trim();
    if (q.length < 2) {
      setGrepResults([]);
      setGrepError('');
      setGrepLoading(false);
      return;
    }
    let cancelled = false;
    setGrepLoading(true);
    setGrepError('');
    const timer = window.setTimeout(() => {
      void transport
        .searchFiles(q, grepCase, grepRegex, 180)
        .then((res) => {
          if (!cancelled) setGrepResults(res);
        })
        .catch((err) => {
          if (!cancelled) {
            setGrepResults([]);
            setGrepError(err instanceof Error ? err.message : 'Search failed');
          }
        })
        .finally(() => {
          if (!cancelled) setGrepLoading(false);
        });
    }, 150);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [grepQuery, grepCase, grepRegex, sidebarMode, workDir]);

  const activeTab = useMemo(
    () => tabs.find((t) => t.path === activePath) ?? null,
    [tabs, activePath]
  );
  const isDirty = Boolean(activeTab && !activeTab.loading && activeTab.content !== activeTab.savedContent);
  const lang = activeTab ? detectLanguage(activeTab.path) : null;
  const totalLines = useMemo(
    () => (activeTab ? activeTab.content.split('\n').length : 0),
    [activeTab]
  );
  const symbols = useMemo(
    () => (activeTab && !activeTab.loading ? extractSymbols(activeTab.content, activeTab.path) : []),
    [activeTab]
  );

  // Publish live editor status up to WorkspacePane's VS Code bottom status bar.
  useEffect(() => {
    if (!activeTab) {
      onStatusChange?.(null);
      return;
    }
    onStatusChange?.({
      filePath: activeTab.path,
      language: lang?.label ?? 'Plain Text',
      line: cursor.line,
      col: cursor.col,
      totalLines,
      dirty: isDirty,
      wordWrap,
    });
  }, [activeTab, lang, cursor.line, cursor.col, totalLines, isDirty, wordWrap, onStatusChange]);

  const handleSave = useCallback(async () => {
    if (!activeTab || activeTab.loading) return;
    setSaving(true);
    try {
      await transport.writeFile(activeTab.path, activeTab.content);
      setTabs((prev) =>
        prev.map((t) => (t.path === activeTab.path ? { ...t, savedContent: t.content } : t))
      );
      setJustSaved(true);
      window.setTimeout(() => setJustSaved(false), 1400);
      onSaved?.(activeTab.path);
    } catch {
      // handled silently / stays dirty
    } finally {
      setSaving(false);
    }
  }, [activeTab, onSaved]);

  const closeTab = (path: string, e?: React.MouseEvent) => {
    e?.stopPropagation();
    setTabs((prev) => {
      const idx = prev.findIndex((t) => t.path === path);
      const next = prev.filter((t) => t.path !== path);
      if (activePath === path) {
        const fallback = next[Math.min(idx, next.length - 1)]?.path ?? '';
        setActivePath(fallback);
      }
      return next;
    });
  };

  const toggleFolder = (path: string) => {
    const nextOpen = !expanded[path];
    setExpanded((prev) => ({ ...prev, [path]: nextOpen }));
    if (nextOpen && !dirMap[path]) {
      void loadDir(path);
    }
  };

  const refreshAllOpen = useCallback(() => {
    void loadDir('');
    for (const [path, isOpen] of Object.entries(expanded)) {
      if (isOpen) void loadDir(path);
    }
  }, [expanded, loadDir]);

  // Close Explorer right-click menu on outside click or Escape.
  useEffect(() => {
    if (!treeMenu) return;
    const close = () => {
      setTreeMenu(null);
      setConfirmDeletePath(null);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') close();
    };
    window.addEventListener('click', close);
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('click', close);
      window.removeEventListener('keydown', onKey);
    };
  }, [treeMenu]);

  // Wire Status Bar interactive triggers & keyboard shortcuts.
  useEffect(() => {
    if (goToLineToken > 0) editorRef.current?.openGoToLine();
  }, [goToLineToken]);

  useEffect(() => {
    if (toggleWrapToken > 0) setWordWrap((w) => !w);
  }, [toggleWrapToken]);

  useEffect(() => {
    if (openSearchToken > 0) setSidebarMode('search');
  }, [openSearchToken]);

  const submitInlinePrompt = async () => {
    if (!inlinePrompt) return;
    const val = inlinePrompt.value.trim().replace(/^\/+/, '');
    if (!val) {
      setInlinePrompt(null);
      return;
    }
    try {
      if (inlinePrompt.kind === 'new-file') {
        const full = inlinePrompt.parentDir ? `${inlinePrompt.parentDir}/${val}` : val;
        await transport.writeFile(full, '');
        setInlinePrompt(null);
        refreshAllOpen();
        openFileTab(full);
        onToast?.(`Created ${full}`);
      } else if (inlinePrompt.kind === 'new-folder') {
        const full = inlinePrompt.parentDir ? `${inlinePrompt.parentDir}/${val}` : val;
        await transport.createDir(full);
        setInlinePrompt(null);
        setExpanded((prev) => ({ ...prev, [full]: true }));
        refreshAllOpen();
        onToast?.(`Created folder ${full}`);
      } else if (inlinePrompt.kind === 'rename' && inlinePrompt.targetPath) {
        const oldPath = inlinePrompt.targetPath;
        const newPath = inlinePrompt.parentDir ? `${inlinePrompt.parentDir}/${val}` : val;
        if (oldPath !== newPath) {
          await transport.renamePath(oldPath, newPath);
          setTabs((prev) =>
            prev.map((t) => (t.path === oldPath ? { ...t, path: newPath } : t))
          );
          if (activePath === oldPath) setActivePath(newPath);
          refreshAllOpen();
          onToast?.(`Renamed to ${newPath}`);
        }
        setInlinePrompt(null);
      }
    } catch (err) {
      onToast?.(err instanceof Error ? err.message : 'File operation failed');
    }
  };

  const handleDeleteEntry = async (entry: DirEntry) => {
    if (confirmDeletePath !== entry.path) {
      setConfirmDeletePath(entry.path);
      return;
    }
    setTreeMenu(null);
    setConfirmDeletePath(null);
    try {
      await transport.deletePath(entry.path);
      closeTab(entry.path);
      refreshAllOpen();
      onToast?.(`Deleted ${entry.path}`);
    } catch (err) {
      onToast?.(err instanceof Error ? err.message : 'Delete failed');
    }
  };

  const groupedGrep = useMemo(() => {
    const map = new Map<string, SearchMatch[]>();
    for (const m of grepResults) {
      const list = map.get(m.file) ?? [];
      list.push(m);
      map.set(m.file, list);
    }
    return Array.from(map.entries());
  }, [grepResults]);

  const rootName = workDir.split('/').filter(Boolean).pop() || workDir;

  const renderNodes = (parentPath: string, depth: number): React.ReactNode => {
    const entries = dirMap[parentPath];
    if (!entries) return null;
    return entries.map((entry) => {
      if (entry.is_dir) {
        const isOpen = Boolean(expanded[entry.path]);
        const isLoading = Boolean(loadingDirs[entry.path]);
        return (
          <div key={entry.path}>
            <button
              type="button"
              onClick={() => toggleFolder(entry.path)}
              onContextMenu={(e) => {
                e.preventDefault();
                setTreeMenu({ x: e.clientX, y: e.clientY, entry });
              }}
              style={{ paddingLeft: `${8 + depth * 14}px` }}
              className="w-full pr-2 py-1 rounded text-left flex items-center gap-1.5 text-[12px] text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)] transition-colors cursor-pointer"
            >
              {isLoading ? (
                <Loader2 className="w-3 h-3 animate-spin text-[var(--text-muted)] shrink-0" />
              ) : isOpen ? (
                <ChevronDown className="w-3 h-3 text-[var(--text-muted)] shrink-0" />
              ) : (
                <ChevronRight className="w-3 h-3 text-[var(--text-muted)] shrink-0" />
              )}
              {isOpen ? (
                <FolderOpen className="w-3.5 h-3.5 text-[var(--accent)] shrink-0" />
              ) : (
                <Folder className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />
              )}
              <span className="truncate font-medium flex-1">{entry.name}</span>
              {gitStatusMap.dirtyDirs.has(entry.path) && (
                <span className="w-1.5 h-1.5 rounded-full bg-[var(--amber)] shrink-0" />
              )}
            </button>
            {isOpen && (
              <div className="relative">
                <div
                  style={{ left: `${14 + depth * 14}px` }}
                  className="absolute top-0 bottom-0 w-px bg-[var(--border-subtle)]/70 pointer-events-none"
                />
                {renderNodes(entry.path, depth + 1)}
              </div>
            )}
          </div>
        );
      }

      const active = activePath === entry.path;
      const gitSt = gitStatusMap.fileStatus.get(entry.path);
      const gitColor =
        gitSt === 'A' || gitSt === '?'
          ? 'var(--emerald)'
          : gitSt === 'D'
            ? 'var(--danger)'
            : 'var(--amber)';
      return (
        <button
          key={entry.path}
          type="button"
          onClick={() => openFileTab(entry.path)}
          onContextMenu={(e) => {
            e.preventDefault();
            setTreeMenu({ x: e.clientX, y: e.clientY, entry });
          }}
          style={{ paddingLeft: `${22 + depth * 14}px` }}
          className={`w-full pr-2 py-1 rounded text-left flex items-center gap-1.5 text-[12px] transition-colors cursor-pointer ${
            active
              ? 'bg-[var(--bg-active)] text-[var(--text-primary)] font-medium'
              : 'text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'
          }`}
        >
          {fileIcon(entry.name)}
          <span className="truncate flex-1" style={gitSt ? { color: gitColor } : undefined}>
            {entry.name}
          </span>
          {gitSt && (
            <span
              className="text-[10px] font-mono font-semibold shrink-0"
              style={{ color: gitColor }}
            >
              {gitSt === '?' ? 'A' : gitSt}
            </span>
          )}
        </button>
      );
    });
  };

  return (
    <div className="flex-1 flex min-h-0 min-w-0 overflow-hidden">
      {/* Left VS Code Explorer / Search Sidebar */}
      <div
        style={{ width: `${treeWidth}px` }}
        className="shrink-0 border-r border-[var(--border-subtle)] bg-[var(--bg-surface-2)]/30 flex flex-col min-w-[160px]"
      >
        {/* Explorer | Search Mode Header */}
        <div className="h-9 px-2 border-b border-[var(--border-subtle)] flex items-center justify-between gap-1 select-none shrink-0">
          <div className="inline-flex items-center p-0.5 rounded-md bg-[var(--bg-surface-2)] border border-[var(--border-subtle)]">
            <button
              type="button"
              onClick={() => setSidebarMode('explorer')}
              className={`inline-flex items-center gap-1 px-2 py-0.5 rounded text-[11px] font-medium transition-colors cursor-pointer ${
                sidebarMode === 'explorer'
                  ? 'bg-[var(--bg-surface)] text-[var(--text-primary)]'
                  : 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'
              }`}
            >
              <FolderTree className="w-3 h-3" />
              <span>Explorer</span>
            </button>
            <button
              type="button"
              onClick={() => setSidebarMode('search')}
              className={`inline-flex items-center gap-1 px-2 py-0.5 rounded text-[11px] font-medium transition-colors cursor-pointer ${
                sidebarMode === 'search'
                  ? 'bg-[var(--bg-surface)] text-[var(--text-primary)]'
                  : 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'
              }`}
            >
              <Search className="w-3 h-3" />
              <span>Search</span>
            </button>
          </div>

          {sidebarMode === 'explorer' && (
            <div className="flex items-center gap-0.5 shrink-0">
              <button
                type="button"
                onClick={() =>
                  setInlinePrompt({ kind: 'new-file', parentDir: '', value: '' })
                }
                title="New File"
                className="p-1 rounded hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
              >
                <FilePlus2 className="w-3.5 h-3.5" />
              </button>
              <button
                type="button"
                onClick={() =>
                  setInlinePrompt({ kind: 'new-folder', parentDir: '', value: '' })
                }
                title="New Folder"
                className="p-1 rounded hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
              >
                <FolderPlus className="w-3.5 h-3.5" />
              </button>
              <button
                type="button"
                onClick={() => setExpanded({})}
                title="Collapse all folders"
                className="p-1 rounded hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
              >
                <ChevronsDownUp className="w-3 h-3" />
              </button>
              <button
                type="button"
                onClick={refreshAllOpen}
                title="Refresh explorer"
                className="p-1 rounded hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
              >
                <RefreshCw className="w-3 h-3" />
              </button>
            </div>
          )}
        </div>

        {sidebarMode === 'explorer' && inlinePrompt && (
          <div className="px-2 py-1.5 border-b border-[var(--border-subtle)] bg-[var(--accent-soft)]/50 space-y-1 shrink-0">
            <div className="text-[10px] font-mono text-[var(--accent)] flex items-center justify-between">
              <span>
                {inlinePrompt.kind === 'new-file'
                  ? `New file${inlinePrompt.parentDir ? ` in ${inlinePrompt.parentDir}/` : ''}`
                  : inlinePrompt.kind === 'new-folder'
                    ? `New folder${inlinePrompt.parentDir ? ` in ${inlinePrompt.parentDir}/` : ''}`
                    : `Rename ${inlinePrompt.targetPath}`}
              </span>
              <button
                type="button"
                onClick={() => setInlinePrompt(null)}
                className="hover:text-[var(--text-primary)] cursor-pointer"
              >
                <X className="w-3 h-3" />
              </button>
            </div>
            <input
              type="text"
              autoFocus
              value={inlinePrompt.value}
              onChange={(e) =>
                setInlinePrompt((p) => (p ? { ...p, value: e.target.value } : null))
              }
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault();
                  void submitInlinePrompt();
                } else if (e.key === 'Escape') {
                  e.preventDefault();
                  setInlinePrompt(null);
                }
              }}
              placeholder={inlinePrompt.kind === 'new-folder' ? 'folder-name' : 'path/to/file.go'}
              className="w-full px-2 py-1 rounded bg-[var(--bg-canvas)] border border-[var(--accent)] text-[11.5px] font-mono text-[var(--text-primary)] focus:outline-none"
            />
          </div>
        )}

        {sidebarMode === 'explorer' ? (
          <>
            <div className="p-2 border-b border-[var(--border-subtle)] shrink-0">
              <div className="relative">
                <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-2 top-1/2 -translate-y-1/2 pointer-events-none" />
                <input
                  type="text"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder={`Quick open in ${rootName}…`}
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
            </div>

            <div className="flex-1 overflow-y-auto p-1.5 select-none">
              {query.trim() ? (
                quickFiles.length === 0 ? (
                  <div className="px-2 py-4 text-[11.5px] text-[var(--text-muted)] text-center">
                    No matching files
                  </div>
                ) : (
                  <div className="space-y-0.5">
                    {quickFiles.map((path) => {
                      const parts = path.split('/');
                      const base = parts.pop() || path;
                      const dir = parts.join('/');
                      return (
                        <button
                          key={path}
                          type="button"
                          onClick={() => openFileTab(path)}
                          className={`w-full px-2 py-1.5 rounded text-left transition-colors cursor-pointer ${
                            activePath === path
                              ? 'bg-[var(--bg-active)] text-[var(--text-primary)]'
                              : 'text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'
                          }`}
                        >
                          <div className="flex items-center gap-1.5 text-[12px] font-medium truncate">
                            {fileIcon(base)}
                            <span className="truncate">{base}</span>
                          </div>
                          {dir && (
                            <div className="text-[10px] font-mono text-[var(--text-muted)] truncate pl-5">
                              {dir}
                            </div>
                          )}
                        </button>
                      );
                    })}
                  </div>
                )
              ) : (
                renderNodes('', 0)
              )}
            </div>
          </>
        ) : (
          /* VS Code Workspace Grep Search Panel */
          <>
            <div className="p-2 border-b border-[var(--border-subtle)] space-y-1.5 shrink-0">
              <div className="relative flex items-center">
                <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-2 pointer-events-none" />
                <input
                  type="text"
                  value={grepQuery}
                  onChange={(e) => setGrepQuery(e.target.value)}
                  placeholder="Search across workspace…"
                  autoFocus
                  className="w-full pl-7 pr-14 py-1 rounded-md bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[11.5px] text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-[var(--border-strong)]"
                />
                <div className="absolute right-1 flex items-center gap-0.5">
                  <button
                    type="button"
                    onClick={() => setGrepCase((v) => !v)}
                    title="Match Case"
                    className={`p-0.5 rounded cursor-pointer ${
                      grepCase
                        ? 'bg-[var(--accent-soft)] text-[var(--accent)]'
                        : 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'
                    }`}
                  >
                    <CaseSensitive className="w-3.5 h-3.5" />
                  </button>
                  <button
                    type="button"
                    onClick={() => setGrepRegex((v) => !v)}
                    title="Use Regular Expression"
                    className={`p-0.5 rounded cursor-pointer ${
                      grepRegex
                        ? 'bg-[var(--accent-soft)] text-[var(--accent)]'
                        : 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'
                    }`}
                  >
                    <Regex className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>

              {grepQuery.trim().length >= 2 && (
                <div className="flex items-center justify-between text-[10.5px] text-[var(--text-muted)] px-0.5">
                  <span>
                    {grepLoading
                      ? 'Searching…'
                      : grepError
                        ? grepError
                        : `${grepResults.length} results in ${groupedGrep.length} files`}
                  </span>
                </div>
              )}
            </div>

            <div className="flex-1 overflow-y-auto p-1.5 space-y-1 select-none">
              {grepQuery.trim().length < 2 ? (
                <div className="px-2 py-6 text-[11.5px] text-[var(--text-muted)] text-center leading-relaxed">
                  Type 2+ characters to grep across <span className="font-mono">{rootName}</span>
                </div>
              ) : grepLoading && grepResults.length === 0 ? (
                <div className="p-4 flex items-center justify-center gap-1.5 text-[11.5px] text-[var(--text-muted)]">
                  <Loader2 className="w-3.5 h-3.5 animate-spin text-[var(--accent)]" />
                  <span>Searching…</span>
                </div>
              ) : groupedGrep.length === 0 ? (
                <div className="px-2 py-6 text-[11.5px] text-[var(--text-muted)] text-center">
                  No matches found
                </div>
              ) : (
                groupedGrep.map(([file, list]) => {
                  const isClosed = Boolean(collapsedSearchFiles[file]);
                  const base = file.split('/').pop() || file;
                  return (
                    <div key={file}>
                      <button
                        type="button"
                        onClick={() =>
                          setCollapsedSearchFiles((prev) => ({ ...prev, [file]: !prev[file] }))
                        }
                        className="w-full px-1.5 py-1 rounded flex items-center gap-1.5 text-[11.5px] text-[var(--text-primary)] hover:bg-[var(--bg-hover)] cursor-pointer"
                      >
                        {isClosed ? (
                          <ChevronRight className="w-3 h-3 text-[var(--text-muted)] shrink-0" />
                        ) : (
                          <ChevronDown className="w-3 h-3 text-[var(--text-muted)] shrink-0" />
                        )}
                        {fileIcon(base)}
                        <span className="font-mono font-medium truncate flex-1 text-left" title={file}>
                          {base}
                        </span>
                        <span className="px-1.5 rounded-full bg-[var(--bg-surface-2)] font-mono text-[10px] text-[var(--text-muted)] tabular-nums">
                          {list.length}
                        </span>
                      </button>

                      {!isClosed && (
                        <div className="pl-4 space-y-0.5 mt-0.5">
                          {list.map((m, idx) => {
                            const hasSpan = m.match_end > m.col && m.match_end <= m.text.length;
                            const before = hasSpan ? m.text.slice(0, m.col).trimStart() : m.text.trim();
                            const hit = hasSpan ? m.text.slice(m.col, m.match_end) : '';
                            const after = hasSpan ? m.text.slice(m.match_end) : '';
                            return (
                              <button
                                key={`${m.file}:${m.line}:${idx}`}
                                type="button"
                                onClick={() => openFileTab(m.file, m.line)}
                                className="w-full px-1.5 py-0.5 rounded text-left font-mono text-[11px] text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)] flex items-baseline gap-1.5 cursor-pointer"
                              >
                                <span className="text-[10px] text-[var(--text-muted)] tabular-nums shrink-0 w-7 text-right">
                                  {m.line}
                                </span>
                                <span className="truncate">
                                  {before}
                                  {hit && (
                                    <mark className="bg-[var(--amber-soft)] text-[var(--text-primary)] rounded px-0.5">
                                      {hit}
                                    </mark>
                                  )}
                                  {after}
                                </span>
                              </button>
                            );
                          })}
                        </div>
                      )}
                    </div>
                  );
                })
              )}
            </div>
          </>
        )}
      </div>

      <ResizeHandle
        ariaLabel="Resize explorer sidebar"
        onDelta={(dx) => setTreeWidth((w) => Math.max(160, Math.min(440, w + dx)))}
        onReset={() => setTreeWidth(235)}
      />

      {/* Right VS Code Multi-Tab CodeMirror Editor */}
      <div className="flex-1 flex flex-col min-w-0 bg-[var(--bg-code)] overflow-hidden">
        {/* Open Editor Tabs Bar */}
        {tabs.length > 0 && (
          <div className="h-9 border-b border-[var(--border-subtle)] bg-[var(--bg-surface-2)]/40 flex items-center justify-between gap-1 shrink-0 select-none">
            <div className="flex items-stretch h-full overflow-x-auto min-w-0">
              {tabs.map((tab) => {
                const active = tab.path === activePath;
                const dirty = !tab.loading && tab.content !== tab.savedContent;
                const name = tab.path.split('/').pop() || tab.path;
                return (
                  <div
                    key={tab.path}
                    role="tab"
                    aria-selected={active}
                    title={tab.path}
                    onClick={() => setActivePath(tab.path)}
                    onMouseDown={(e) => {
                      if (e.button === 1) {
                        e.preventDefault();
                        closeTab(tab.path);
                      }
                    }}
                    className={`group flex items-center gap-1.5 px-2.5 h-full border-r border-[var(--border-subtle)] text-[11.5px] font-mono cursor-pointer shrink-0 transition-colors ${
                      active
                        ? 'bg-[var(--bg-code)] text-[var(--text-primary)] border-t-2 border-t-[var(--accent)]'
                        : 'text-[var(--text-muted)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)] border-t-2 border-t-transparent'
                    }`}
                  >
                    {fileIcon(name)}
                    <span className="max-w-[140px] truncate">{name}</span>
                    {dirty ? (
                      <span
                        title="Unsaved changes (Cmd/Ctrl+S)"
                        className="w-2 h-2 rounded-full bg-[var(--accent)] shrink-0 group-hover:hidden"
                      />
                    ) : null}
                    <button
                      type="button"
                      onClick={(e) => closeTab(tab.path, e)}
                      aria-label={`Close ${name}`}
                      className={`p-0.5 rounded hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer ${
                        dirty ? 'hidden group-hover:inline-flex' : 'opacity-60 group-hover:opacity-100'
                      }`}
                    >
                      <X className="w-3 h-3" />
                    </button>
                  </div>
                );
              })}
            </div>

            {/* Editor Action Buttons */}
            {activeTab && (
              <div className="flex items-center gap-1 px-2 shrink-0">
                <button
                  type="button"
                  onClick={() => void handleSave()}
                  disabled={!isDirty || saving}
                  title="Save file (Cmd/Ctrl+S)"
                  className={`inline-flex items-center gap-1 px-2 py-0.5 rounded text-[11px] font-medium transition-colors ${
                    isDirty
                      ? 'bg-[var(--accent)] hover:bg-[var(--accent-hover)] text-[var(--accent-fg)] cursor-pointer'
                      : justSaved
                        ? 'bg-[var(--emerald-soft)] text-[var(--emerald)]'
                        : 'text-[var(--text-muted)] opacity-50 cursor-default'
                  }`}
                >
                  {justSaved ? <Check className="w-3 h-3" /> : <Save className="w-3 h-3" />}
                  <span>{saving ? 'Saving…' : justSaved ? 'Saved' : 'Save'}</span>
                </button>

                <button
                  type="button"
                  onClick={() => editorRef.current?.openFind()}
                  title="Find & Replace (Cmd/Ctrl+F)"
                  className="p-1 rounded hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
                >
                  <Search className="w-3.5 h-3.5" />
                </button>

                <button
                  type="button"
                  onClick={() => setWordWrap((w) => !w)}
                  title="Toggle word wrap"
                  className={`p-1 rounded cursor-pointer ${
                    wordWrap
                      ? 'bg-[var(--bg-active)] text-[var(--text-primary)]'
                      : 'text-[var(--text-muted)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'
                  }`}
                >
                  <WrapText className="w-3.5 h-3.5" />
                </button>

                <button
                  type="button"
                  onClick={async () => {
                    await navigator.clipboard.writeText(activeTab.content);
                    setCopied(true);
                    window.setTimeout(() => setCopied(false), 1400);
                  }}
                  title="Copy file contents"
                  className="p-1 rounded hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
                >
                  {copied ? (
                    <Check className="w-3.5 h-3.5 text-[var(--emerald)]" />
                  ) : (
                    <Copy className="w-3.5 h-3.5" />
                  )}
                </button>

                <button
                  type="button"
                  onClick={() => {
                    if (cursor.selectedLines > 0 && onAskSelection) {
                      onAskSelection(
                        activeTab.path,
                        cursor.selStartLine,
                        cursor.selEndLine,
                        cursor.selectedText
                      );
                    } else {
                      onReferenceFile(activeTab.path);
                    }
                  }}
                  title={
                    cursor.selectedLines > 0
                      ? `Ask AI about lines ${cursor.selStartLine}–${cursor.selEndLine}`
                      : `Reference @${activeTab.path} in chat`
                  }
                  className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-[var(--accent-soft)] text-[var(--accent)] text-[11px] font-medium hover:brightness-110 cursor-pointer"
                >
                  <MessageSquarePlus className="w-3 h-3" />
                  <span>
                    {cursor.selectedLines > 0
                      ? `Ask L${cursor.selStartLine}–${cursor.selEndLine}`
                      : '@Ask'}
                  </span>
                </button>
              </div>
            )}
          </div>
        )}

        {/* VS Code Breadcrumbs + Symbol Outline Dropdown */}
        {activeTab && (
          <div className="relative h-7 px-3 border-b border-[var(--border-subtle)] bg-[var(--bg-code)] flex items-center justify-between gap-2 text-[11px] font-mono text-[var(--text-muted)] shrink-0 select-none">
            <div className="flex items-center gap-1 min-w-0 overflow-hidden">
              {activeTab.path.split('/').map((seg, idx, arr) => {
                const isLast = idx === arr.length - 1;
                return (
                  <React.Fragment key={`${seg}-${idx}`}>
                    {idx > 0 && <ChevronRight className="w-3 h-3 opacity-50 shrink-0" />}
                    <span
                      className={
                        isLast ? 'text-[var(--text-primary)] font-medium truncate' : 'truncate'
                      }
                    >
                      {seg}
                    </span>
                  </React.Fragment>
                );
              })}
            </div>

            {symbols.length > 0 && (
              <div className="relative shrink-0">
                <button
                  type="button"
                  onClick={() => setOutlineOpen((v) => !v)}
                  className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded hover:bg-[var(--bg-hover)] text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer"
                >
                  <Braces className="w-3 h-3 text-[var(--accent)]" />
                  <span>Outline ({symbols.length})</span>
                  <ChevronDown className="w-3 h-3 opacity-70" />
                </button>

                {outlineOpen && (
                  <div
                    className="absolute right-0 top-7 z-30 w-64 max-h-72 overflow-y-auto rounded-lg bg-[var(--bg-surface)] border border-[var(--border-strong)] py-1"
                    style={{ boxShadow: 'var(--shadow-float)' }}
                  >
                    {symbols.map((sym, i) => (
                      <button
                        key={`${sym.name}-${sym.line}-${i}`}
                        type="button"
                        onClick={() => {
                          setOutlineOpen(false);
                          editorRef.current?.jumpToLine(sym.line);
                        }}
                        className="w-full px-2.5 py-1 text-left flex items-center justify-between gap-2 text-[11.5px] font-mono hover:bg-[var(--bg-hover)] cursor-pointer"
                      >
                        <span className="flex items-center gap-1.5 truncate">
                          <span
                            className={`text-[9.5px] px-1 rounded ${
                              sym.kind === 'func'
                                ? 'bg-[var(--violet-soft)] text-[var(--violet)]'
                                : sym.kind === 'type' || sym.kind === 'class'
                                  ? 'bg-[var(--emerald-soft)] text-[var(--emerald)]'
                                  : 'bg-[var(--amber-soft)] text-[var(--amber)]'
                            }`}
                          >
                            {sym.kind}
                          </span>
                          <span className="truncate text-[var(--text-primary)]">{sym.name}</span>
                        </span>
                        <span className="text-[10px] text-[var(--text-muted)] tabular-nums shrink-0">
                          :{sym.line}
                        </span>
                      </button>
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>
        )}

        {/* Editor Canvas */}
        <div className="flex-1 min-h-0 overflow-hidden">
          {!activeTab ? (
            <div className="h-full flex flex-col items-center justify-center gap-2 text-center px-6">
              <FileCode2 className="w-7 h-7 text-[var(--text-muted)] opacity-50" />
              <div className="text-[13px] font-medium text-[var(--text-primary)]">
                Open a file to view or edit
              </div>
              <div className="text-[11.5px] text-[var(--text-muted)] max-w-xs leading-relaxed">
                Browse folders in <span className="font-mono">Explorer</span> or grep across the repo in{' '}
                <span className="font-mono">Search</span>. Press{' '}
                <kbd className="px-1 py-0.5 rounded bg-[var(--bg-surface-2)] border border-[var(--border-subtle)] font-mono text-[10px]">
                  ⌘S
                </kbd>{' '}
                to save and{' '}
                <kbd className="px-1 py-0.5 rounded bg-[var(--bg-surface-2)] border border-[var(--border-subtle)] font-mono text-[10px]">
                  ⌘F
                </kbd>{' '}
                to find & replace.
              </div>
            </div>
          ) : activeTab.loading ? (
            <div className="p-6 flex items-center gap-2 text-[12px] text-[var(--text-muted)]">
              <Loader2 className="w-3.5 h-3.5 animate-spin text-[var(--accent)]" />
              <span>Opening {activeTab.path}…</span>
            </div>
          ) : activeTab.error ? (
            <div className="p-6 text-[12px] text-[var(--danger)] font-mono">{activeTab.error}</div>
          ) : (
            <CodeEditor
              filePath={activeTab.path}
              value={activeTab.content}
              resolvedTheme={resolvedTheme}
              wordWrap={wordWrap}
              jumpRequest={jumpRequest}
              editorRef={editorRef}
              onChange={(nextVal) =>
                setTabs((prev) =>
                  prev.map((t) => (t.path === activeTab.path ? { ...t, content: nextVal } : t))
                )
              }
              onSave={() => void handleSave()}
              onCursorChange={setCursor}
            />
          )}
        </div>
      </div>

      {/* VS Code Explorer Right-Click Context Menu */}
      {treeMenu && (
        <div
          style={{
            left: Math.min(treeMenu.x, window.innerWidth - 200),
            top: Math.min(treeMenu.y, window.innerHeight - 230),
            boxShadow: 'var(--shadow-float)',
          }}
          onClick={(e) => e.stopPropagation()}
          className="fixed z-50 w-48 py-1 rounded-lg bg-[var(--bg-surface)] border border-[var(--border-strong)] text-[12px] select-none"
        >
          {treeMenu.entry.is_dir ? (
            <>
              <button
                type="button"
                onClick={() => {
                  const dir = treeMenu.entry.path;
                  setTreeMenu(null);
                  setExpanded((prev) => ({ ...prev, [dir]: true }));
                  setInlinePrompt({ kind: 'new-file', parentDir: dir, value: '' });
                }}
                className="w-full px-3 py-1.5 text-left hover:bg-[var(--bg-hover)] text-[var(--text-primary)] flex items-center gap-2 cursor-pointer"
              >
                <FilePlus2 className="w-3.5 h-3.5 text-[var(--text-muted)]" />
                <span>New File here…</span>
              </button>
              <button
                type="button"
                onClick={() => {
                  const dir = treeMenu.entry.path;
                  setTreeMenu(null);
                  setExpanded((prev) => ({ ...prev, [dir]: true }));
                  setInlinePrompt({ kind: 'new-folder', parentDir: dir, value: '' });
                }}
                className="w-full px-3 py-1.5 text-left hover:bg-[var(--bg-hover)] text-[var(--text-primary)] flex items-center gap-2 cursor-pointer"
              >
                <FolderPlus className="w-3.5 h-3.5 text-[var(--text-muted)]" />
                <span>New Folder here…</span>
              </button>
            </>
          ) : (
            <button
              type="button"
              onClick={() => {
                const p = treeMenu.entry.path;
                setTreeMenu(null);
                onReferenceFile(p);
              }}
              className="w-full px-3 py-1.5 text-left hover:bg-[var(--bg-hover)] text-[var(--accent)] flex items-center gap-2 cursor-pointer"
            >
              <MessageSquarePlus className="w-3.5 h-3.5" />
              <span>Ask AI about file</span>
            </button>
          )}
          <button
            type="button"
            onClick={() => {
              const e = treeMenu.entry;
              const idx = e.path.lastIndexOf('/');
              const parentDir = idx >= 0 ? e.path.slice(0, idx) : '';
              setTreeMenu(null);
              setInlinePrompt({
                kind: 'rename',
                parentDir,
                targetPath: e.path,
                value: e.name,
              });
            }}
            className="w-full px-3 py-1.5 text-left hover:bg-[var(--bg-hover)] text-[var(--text-primary)] flex items-center gap-2 cursor-pointer"
          >
            <Pencil className="w-3.5 h-3.5 text-[var(--text-muted)]" />
            <span>Rename…</span>
          </button>
          <button
            type="button"
            onClick={() => {
              const p = treeMenu.entry.path;
              setTreeMenu(null);
              void navigator.clipboard.writeText(p);
              onToast?.(`Copied ${p}`);
            }}
            className="w-full px-3 py-1.5 text-left hover:bg-[var(--bg-hover)] text-[var(--text-secondary)] flex items-center gap-2 cursor-pointer"
          >
            <Copy className="w-3.5 h-3.5 text-[var(--text-muted)]" />
            <span>Copy Relative Path</span>
          </button>
          <div className="my-1 border-t border-[var(--border-subtle)]" />
          <button
            type="button"
            onClick={() => void handleDeleteEntry(treeMenu.entry)}
            className="w-full px-3 py-1.5 text-left hover:bg-[var(--danger-soft)] text-[var(--danger)] flex items-center gap-2 cursor-pointer"
          >
            <Trash2 className="w-3.5 h-3.5" />
            <span>
              {confirmDeletePath === treeMenu.entry.path ? 'Click again to delete' : 'Delete'}
            </span>
          </button>
        </div>
      )}
    </div>
  );
};
