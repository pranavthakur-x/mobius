import React, { useEffect, useMemo, useState } from 'react';
import {
  Clock,
  Cpu,
  FolderPlus,
  GitBranch,
  Layers,
  MessageSquare,
  Moon,
  Plus,
  Search,
  SlidersHorizontal,
  Sun,
  Terminal,
  Users,
  Zap,
} from 'lucide-react';
import type { ActiveView, ChatItem, RightPaneTab, TeamInfo } from '../types/workbench';

interface CommandPaletteProps {
  open: boolean;
  chats: ChatItem[];
  teams: TeamInfo[];
  resolvedTheme: 'light' | 'dark';
  onClose: () => void;
  onSwitchChat: (chatID: string) => void;
  onSelectRoleView: (roleID: string) => void;
  onSelectView: (view: ActiveView) => void;
  onOpenRightPane: (tab: RightPaneTab) => void;
  onNewChat: () => void;
  onAddProject: () => void;
  onOpenSettings: () => void;
  onToggleTheme: () => void;
}

interface PaletteItem {
  id: string;
  label: string;
  section: string;
  icon: React.ReactNode;
  action: () => void;
}

export const CommandPalette: React.FC<CommandPaletteProps> = ({
  open,
  chats,
  teams,
  resolvedTheme,
  onClose,
  onSwitchChat,
  onSelectRoleView,
  onSelectView,
  onOpenRightPane,
  onNewChat,
  onAddProject,
  onOpenSettings,
  onToggleTheme,
}) => {
  const [query, setQuery] = useState('');
  const [selectedIndex, setSelectedIndex] = useState(0);

  const items = useMemo<PaletteItem[]>(() => {
    const q = query.trim().toLowerCase();
    const newestChats = [...chats].reverse();
    const list: PaletteItem[] = [
      {
        id: 'new',
        label: 'New Conversation',
        section: 'Action',
        icon: <Plus className="w-4 h-4 text-[var(--accent)]" />,
        action: onNewChat,
      },
      {
        id: 'theme',
        label: resolvedTheme === 'dark' ? 'Switch to Alabaster Light' : 'Switch to Obsidian Dark',
        section: 'Theme',
        icon:
          resolvedTheme === 'dark' ? (
            <Sun className="w-4 h-4 text-[var(--amber)]" />
          ) : (
            <Moon className="w-4 h-4 text-[var(--violet)]" />
          ),
        action: onToggleTheme,
      },
      {
        id: 'chat',
        label: 'Go to Conversation',
        section: 'View',
        icon: <Layers className="w-4 h-4 text-[var(--text-muted)]" />,
        action: () => onSelectView('chat'),
      },
      {
        id: 'history',
        label: 'Go to Conversation History',
        section: 'View',
        icon: <Clock className="w-4 h-4 text-[var(--text-muted)]" />,
        action: () => onSelectView('history'),
      },
      {
        id: 'automations',
        label: 'Go to Automations',
        section: 'View',
        icon: <Zap className="w-4 h-4 text-[var(--text-muted)]" />,
        action: () => onSelectView('automations'),
      },
      {
        id: 'customizations',
        label: 'Go to Customizations (Agents & Rules)',
        section: 'View',
        icon: <SlidersHorizontal className="w-4 h-4 text-[var(--text-muted)]" />,
        action: () => onSelectView('customizations'),
      },
      {
        id: 'pane-changes',
        label: 'Open Changes Diff Side-Pane',
        section: 'Pane',
        icon: <GitBranch className="w-4 h-4 text-[var(--text-muted)]" />,
        action: () => onOpenRightPane('changes'),
      },
      {
        id: 'pane-terminal',
        label: 'Open Terminal Side-Pane',
        section: 'Pane',
        icon: <Terminal className="w-4 h-4 text-[var(--text-muted)]" />,
        action: () => onOpenRightPane('terminal'),
      },
      {
        id: 'add-project',
        label: 'Add project folder',
        section: 'Project',
        icon: <FolderPlus className="w-4 h-4 text-[var(--text-muted)]" />,
        action: onAddProject,
      },
      {
        id: 'settings',
        label: 'Open Settings',
        section: 'Settings',
        icon: <Cpu className="w-4 h-4 text-[var(--text-muted)]" />,
        action: onOpenSettings,
      },
      ...teams.flatMap((t) =>
        t.roles.map((r) => ({
          id: `role_${r.id}`,
          label: `Scope to ${r.name}`,
          section: 'Agent',
          icon: <Users className="w-4 h-4 text-[var(--text-muted)]" />,
          action: () => {
            onSelectView('chat');
            onSelectRoleView(r.id);
          },
        }))
      ),
      ...newestChats.map((c) => ({
        id: `chat_${c.id}`,
        label: c.name || 'Untitled conversation',
        section: 'Conversation',
        icon: <MessageSquare className="w-4 h-4 text-[var(--text-muted)]" />,
        action: () => {
          onSwitchChat(c.id);
          onSelectView('chat');
        },
      })),
    ];
    if (!q) return list;
    return list.filter(
      (it) => it.label.toLowerCase().includes(q) || it.section.toLowerCase().includes(q)
    );
  }, [
    query,
    chats,
    teams,
    resolvedTheme,
    onNewChat,
    onToggleTheme,
    onOpenSettings,
    onAddProject,
    onSelectView,
    onOpenRightPane,
    onSelectRoleView,
    onSwitchChat,
  ]);

  useEffect(() => {
    setSelectedIndex(0);
  }, [query, open]);

  if (!open) return null;

  const run = (it?: PaletteItem) => {
    if (!it) return;
    setQuery('');
    onClose();
    it.action();
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      className="fixed inset-0 z-50 flex items-start justify-center pt-[14vh] bg-black/45 backdrop-blur-[2px] p-4"
      onClick={onClose}
    >
      <div
        className="w-full max-w-[480px] rounded-xl bg-[var(--bg-surface)] border border-[var(--border-strong)] overflow-hidden animate-in"
        style={{ boxShadow: 'var(--shadow-float)' }}
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center gap-2.5 px-4 py-3 border-b border-[var(--border-subtle)]">
          <Search className="w-4 h-4 text-[var(--text-muted)] shrink-0" />
          <input
            autoFocus
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Escape') onClose();
              else if (e.key === 'ArrowDown') {
                e.preventDefault();
                setSelectedIndex((i) => (items.length ? (i + 1) % items.length : 0));
              } else if (e.key === 'ArrowUp') {
                e.preventDefault();
                setSelectedIndex((i) => (items.length ? (i - 1 + items.length) % items.length : 0));
              } else if (e.key === 'Enter') {
                e.preventDefault();
                run(items[selectedIndex]);
              }
            }}
            placeholder="Type a command or search conversations…"
            className="flex-1 bg-transparent text-[13px] text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none"
          />
          <kbd className="text-[10.5px] font-mono text-[var(--text-muted)] px-1.5 py-0.5 rounded bg-[var(--bg-surface-2)] border border-[var(--border-subtle)]">
            Esc
          </kbd>
        </div>

        <div className="max-h-80 overflow-y-auto p-1.5 space-y-0.5">
          {items.length === 0 ? (
            <div className="py-8 text-center text-[12.5px] text-[var(--text-muted)]">
              No matching commands or conversations
            </div>
          ) : (
            items.map((it, idx) => (
              <button
                key={it.id}
                type="button"
                onMouseEnter={() => setSelectedIndex(idx)}
                onClick={() => run(it)}
                className={`w-full flex items-center justify-between gap-3 px-3 py-2 rounded-lg text-[12.5px] text-left cursor-pointer transition-colors ${
                  idx === selectedIndex
                    ? 'bg-[var(--bg-active)] text-[var(--text-primary)] font-medium'
                    : 'text-[var(--text-secondary)] hover:bg-[var(--bg-hover)]'
                }`}
              >
                <span className="flex items-center gap-2.5 min-w-0">
                  {it.icon}
                  <span className="truncate">{it.label}</span>
                </span>
                <span className="text-[10.5px] font-mono text-[var(--text-muted)] shrink-0">
                  {it.section}
                </span>
              </button>
            ))
          )}
        </div>
      </div>
    </div>
  );
};
