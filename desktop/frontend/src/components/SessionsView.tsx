import React, { useMemo, useState } from 'react';
import { Folder, Inbox, Loader2, Plus, Search, Trash2, X } from 'lucide-react';
import type { ChatItem, ProjectFolder } from '../types/workbench';
import { formatRelativeTime } from '../lib/time';

interface SessionsViewProps {
  chats: ChatItem[];
  projects: ProjectFolder[];
  initialProjectDir?: string;
  activeChatId: string;
  onSwitchChat: (chatID: string) => void;
  onDeleteChat: (chatID: string) => void;
  onNewChat: () => void;
}

function shortSessionCode(id: string): string {
  const clean = id.replace(/[^a-zA-Z0-9]/g, '');
  if (clean.length <= 6) return clean.toUpperCase();
  return `S-${clean.slice(-4).toUpperCase()}`;
}

export const SessionsView: React.FC<SessionsViewProps> = ({
  chats,
  projects,
  initialProjectDir = '',
  activeChatId,
  onSwitchChat,
  onDeleteChat,
  onNewChat,
}) => {
  const [filterMode, setFilterMode] = useState<'all' | 'running'>('all');
  const [projectDir, setProjectDir] = useState(initialProjectDir);
  const [query, setQuery] = useState('');
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null);

  const ordered = useMemo(() => [...chats].reverse(), [chats]);
  const runningCount = useMemo(() => chats.filter((c) => c.running).length, [chats]);

  const visible = useMemo(() => {
    const q = query.trim().toLowerCase();
    return ordered.filter((c) => {
      if (projectDir && c.work_dir && c.work_dir !== projectDir) return false;
      if (filterMode === 'running' && !c.running) return false;
      if (q && !c.name.toLowerCase().includes(q) && !c.id.toLowerCase().includes(q)) return false;
      return true;
    });
  }, [ordered, projectDir, filterMode, query]);

  return (
    <div className="flex-1 flex flex-col min-h-0 bg-[var(--bg-canvas)] overflow-hidden">
      {/* 03: VIEW BAR — Filter Pills + Project Selector + Search + New Action */}
      <div className="h-10 shrink-0 px-4 flex items-center justify-between gap-3 border-b border-[var(--border-subtle)] select-none">
        <div className="flex items-center gap-2.5">
          <div className="flex items-center gap-1">
            <FilterPill
              label="All"
              count={chats.length}
              active={filterMode === 'all'}
              onClick={() => setFilterMode('all')}
            />
            <FilterPill
              label="Active"
              count={runningCount}
              active={filterMode === 'running'}
              onClick={() => setFilterMode('running')}
            />
          </div>

          {projects.length > 1 && (
            <div className="inline-flex items-center gap-1.5 px-2 py-1 rounded-md bg-[var(--bg-surface-2)] border border-[var(--border-subtle)] text-[11.5px] text-[var(--text-secondary)]">
              <Folder className="w-3 h-3 text-[var(--text-muted)]" />
              <select
                value={projectDir}
                onChange={(e) => setProjectDir(e.target.value)}
                className="bg-transparent focus:outline-none text-[var(--text-primary)] cursor-pointer"
              >
                <option value="">All projects</option>
                {projects.map((p) => (
                  <option key={p.path} value={p.path}>
                    {p.name}
                  </option>
                ))}
              </select>
            </div>
          )}
        </div>

        <div className="flex items-center gap-2">
          <div className="relative w-48 sm:w-56">
            <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
            <input
              type="text"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Filter sessions…"
              className="w-full pl-8 pr-6 py-1 rounded-md bg-[var(--bg-surface-2)] border border-[var(--border-subtle)] text-[12px] text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-[var(--border-strong)]"
            />
            {query && (
              <button
                type="button"
                onClick={() => setQuery('')}
                aria-label="Clear filter"
                className="absolute right-1.5 top-1/2 -translate-y-1/2 p-0.5 text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
              >
                <X className="w-3 h-3" />
              </button>
            )}
          </div>

          <button
            type="button"
            onClick={onNewChat}
            className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md bg-[var(--accent)] hover:bg-[var(--accent-hover)] text-[var(--accent-fg)] text-[12px] font-medium transition-colors cursor-pointer shrink-0"
          >
            <Plus className="w-3.5 h-3.5" />
            <span>New session</span>
          </button>
        </div>
      </div>

      {/* 04: CONTENT — Dense Linear-Style Scannable Session Rows */}
      <div className="flex-1 overflow-y-auto">
        {visible.length === 0 ? (
          <div className="h-full flex flex-col items-center justify-center px-6 text-center space-y-3 animate-in">
            <div className="w-11 h-11 rounded-xl bg-[var(--bg-surface-2)] border border-[var(--border-subtle)] flex items-center justify-center text-[var(--text-muted)]">
              <Inbox className="w-5 h-5" />
            </div>
            <div className="space-y-1">
              <h2 className="text-[14px] font-semibold text-[var(--text-primary)]">
                {filterMode === 'running' ? 'No active runs' : 'No matching sessions'}
              </h2>
              <p className="text-[12.5px] text-[var(--text-secondary)] max-w-xs leading-relaxed">
                {filterMode === 'running'
                  ? 'Running agent sessions will appear here in real time while executing.'
                  : 'Try a different filter or start a fresh session with your Mobius crew.'}
              </p>
            </div>
            <button
              type="button"
              onClick={filterMode === 'running' ? () => setFilterMode('all') : onNewChat}
              className="px-3 py-1.5 rounded-md bg-[var(--accent)] hover:bg-[var(--accent-hover)] text-[var(--accent-fg)] text-[12px] font-medium transition-colors cursor-pointer"
            >
              {filterMode === 'running' ? 'Show all sessions' : 'New session'}
            </button>
          </div>
        ) : (
          <div className="divide-y divide-[var(--border-subtle)]">
            {visible.map((chat) => {
              const isCurrent = chat.id === activeChatId;
              const confirming = confirmDeleteId === chat.id;
              return (
                <div
                  key={chat.id}
                  onClick={() => {
                    setConfirmDeleteId(null);
                    onSwitchChat(chat.id);
                  }}
                  className="group h-10 px-4 flex items-center justify-between gap-4 hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
                >
                  <div className="flex items-center gap-3 min-w-0">
                    {chat.running ? (
                      <Loader2 className="w-3.5 h-3.5 text-[var(--accent)] animate-spin shrink-0" />
                    ) : (
                      <span
                        className="w-2 h-2 rounded-full shrink-0"
                        style={{
                          backgroundColor: isCurrent ? 'var(--accent)' : 'var(--border-strong)',
                        }}
                      />
                    )}

                    <span className="text-[11px] font-mono text-[var(--text-muted)] w-14 shrink-0 tabular-nums">
                      {shortSessionCode(chat.id)}
                    </span>

                    <span
                      className={`text-[13px] truncate ${
                        isCurrent
                          ? 'text-[var(--text-primary)] font-medium'
                          : 'text-[var(--text-primary)]/90'
                      }`}
                    >
                      {chat.name || 'Untitled session'}
                    </span>

                    {isCurrent && (
                      <span className="px-1.5 py-0.5 rounded bg-[var(--accent-soft)] text-[var(--accent)] text-[10.5px] font-medium shrink-0">
                        Current
                      </span>
                    )}
                    {chat.running && (
                      <span className="px-1.5 py-0.5 rounded bg-[var(--emerald-soft)] text-[var(--emerald)] text-[10.5px] font-mono shrink-0">
                        running
                      </span>
                    )}
                  </div>

                  <div className="flex items-center gap-2.5 shrink-0">
                    {chat.work_dir && (
                      <span className="hidden sm:inline text-[11px] font-mono text-[var(--text-muted)]">
                        {chat.work_dir.split('/').filter(Boolean).pop()}
                      </span>
                    )}
                    {chat.updated_at && (
                      <span className="text-[11px] font-mono text-[var(--text-muted)] tabular-nums">
                        {formatRelativeTime(chat.updated_at, true)}
                      </span>
                    )}
                    {chats.length > 1 &&
                      (confirming ? (
                        <button
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation();
                            setConfirmDeleteId(null);
                            onDeleteChat(chat.id);
                          }}
                          onMouseLeave={() => setConfirmDeleteId(null)}
                          className="px-2 py-0.5 rounded bg-[var(--danger-soft)] text-[var(--danger)] text-[11px] font-semibold cursor-pointer"
                        >
                          Confirm delete
                        </button>
                      ) : (
                        <button
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation();
                            setConfirmDeleteId(chat.id);
                          }}
                          aria-label="Delete session"
                          className="opacity-0 group-hover:opacity-100 p-1 rounded text-[var(--text-muted)] hover:text-[var(--danger)] hover:bg-[var(--danger-soft)] transition-all cursor-pointer"
                        >
                          <Trash2 className="w-3.5 h-3.5" />
                        </button>
                      ))}
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
};

const FilterPill: React.FC<{
  label: string;
  count: number;
  active: boolean;
  onClick: () => void;
}> = ({ label, count, active, onClick }) => (
  <button
    type="button"
    onClick={onClick}
    className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md text-[12px] font-medium transition-colors cursor-pointer ${
      active
        ? 'bg-[var(--bg-active)] text-[var(--text-primary)]'
        : 'text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)]'
    }`}
  >
    <span>{label}</span>
    <span className="text-[11px] font-mono text-[var(--text-muted)] tabular-nums">{count}</span>
  </button>
);
