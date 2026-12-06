import React, { useMemo, useState } from 'react';
import {
  ArrowLeft,
  ChevronDown,
  ChevronRight,
  Clock,
  Cpu,
  Folder,
  FolderOpen,
  FolderPlus,
  Keyboard,
  Loader2,
  Moon,
  Palette,
  PanelLeftClose,
  Plus,
  Search,
  Settings,
  SlidersHorizontal,
  Sun,
  Trash2,
  X,
  Zap,
} from 'lucide-react';
import type { ActiveView, ChatItem, ProjectFolder, SettingsSection } from '../types/workbench';
import { formatRelativeTime } from '../lib/time';
import { MobiusMascot } from './MobiusMascot';

interface SidebarProps {
  widthPx: number;
  activeView: ActiveView;
  settingsSection: SettingsSection;
  activeChatId: string;
  workDir: string;
  projects: ProjectFolder[];
  chats: ChatItem[];
  resolvedTheme: 'light' | 'dark';
  onCollapseSidebar: () => void;
  onSelectView: (view: ActiveView) => void;
  onSelectSettingsSection: (sec: SettingsSection) => void;
  onExitSettings: () => void;
  onSwitchChat: (chatID: string) => void;
  onDeleteChat: (chatID: string) => void;
  onNewChat: (projectDir?: string) => void;
  onSwitchProject: (projectDir: string) => void;
  onRemoveProject: (projectDir: string) => void;
  onAddProject: () => void;
  onOpenProjectHistory: (projectDir: string) => void;
  onOpenPalette: () => void;
  onToggleTheme: () => void;
}

function isUntitled(name: string): boolean {
  const n = name.trim().toLowerCase();
  return !n || n === 'new chat' || n === 'untitled session';
}

export const Sidebar: React.FC<SidebarProps> = ({
  widthPx,
  activeView,
  settingsSection,
  activeChatId,
  workDir,
  projects,
  chats,
  resolvedTheme,
  onCollapseSidebar,
  onSelectView,
  onSelectSettingsSection,
  onExitSettings,
  onSwitchChat,
  onDeleteChat,
  onNewChat,
  onSwitchProject,
  onRemoveProject,
  onAddProject,
  onOpenProjectHistory,
  onOpenPalette,
  onToggleTheme,
}) => {
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null);
  const [collapsedFolders, setCollapsedFolders] = useState<Record<string, boolean>>({});
  const [expandedLimits, setExpandedLimits] = useState<Record<string, boolean>>({});

  // Ensure active workDir is always represented in the Projects folder tree.
  const folderList = useMemo<ProjectFolder[]>(() => {
    const out = [...projects];
    if (workDir && !out.some((p) => p.path === workDir)) {
      out.unshift({ path: workDir, name: workDir.split('/').filter(Boolean).pop() || workDir });
    }
    return out;
  }, [projects, workDir]);

  // Group real named (or running) conversations STRICTLY under their own project folder.
  // NEVER fall back to current `workDir`, so switching workspaces never teleports chats.
  const chatsByProject = useMemo(() => {
    const map = new Map<string, ChatItem[]>();
    for (const p of folderList) {
      map.set(p.path, []);
    }
    const ordered = [...chats]
      .reverse()
      .filter((c) => !isUntitled(c.name) || c.running);
    for (const c of ordered) {
      if (!c.work_dir) continue;
      const bucket = map.get(c.work_dir);
      if (bucket) {
        bucket.push(c);
      }
    }
    return map;
  }, [chats, folderList]);

  const toggleFolder = (path: string) => {
    setCollapsedFolders((prev) => ({ ...prev, [path]: !prev[path] }));
  };

  /* =====================================================================
     FULL-PAGE SETTINGS SIDEBAR (< Back to app)
     ===================================================================== */
  if (activeView === 'settings') {
    return (
      <aside
        style={{ width: `${widthPx}px` }}
        className="shrink-0 h-full flex flex-col bg-[var(--bg-app)] select-none animate-in"
      >
        <div className="wails-drag h-11 px-3 flex items-center">
          <button
            type="button"
            onClick={onExitSettings}
            className="wails-nodrag inline-flex items-center gap-2 px-2 py-1 rounded-md text-[13px] font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
          >
            <ArrowLeft className="w-3.5 h-3.5" />
            <span>Back to app</span>
          </button>
        </div>

        <div className="flex-1 overflow-y-auto px-2.5 py-2 space-y-5">
          <div className="space-y-0.5">
            <div className="px-2 py-1 text-[11px] font-medium text-[var(--text-muted)]">
              Settings
            </div>
            <SideRow
              icon={<Cpu className="w-3.5 h-3.5" />}
              label="Models & APIs"
              active={settingsSection === 'models'}
              onClick={() => onSelectSettingsSection('models')}
            />
            <SideRow
              icon={<FolderOpen className="w-3.5 h-3.5" />}
              label="Workspace"
              active={settingsSection === 'workspace'}
              onClick={() => onSelectSettingsSection('workspace')}
            />
            <SideRow
              icon={<Palette className="w-3.5 h-3.5" />}
              label="Appearance"
              active={settingsSection === 'appearance'}
              onClick={() => onSelectSettingsSection('appearance')}
            />
            <SideRow
              icon={<Keyboard className="w-3.5 h-3.5" />}
              label="Shortcuts"
              active={settingsSection === 'shortcuts'}
              onClick={() => onSelectSettingsSection('shortcuts')}
            />
          </div>
        </div>
      </aside>
    );
  }

  /* =====================================================================
     ANTIGRAVITY-GRADE CLEAN SIDEBAR (Workflow Folders + Zero Clutter)
     ===================================================================== */
  return (
    <aside
      style={{ width: `${widthPx}px` }}
      className="shrink-0 h-full flex flex-col bg-[var(--bg-app)] select-none"
    >
      {/* Top Utility Row: Brand + Collapse + Add Project + Search */}
      <div className="wails-drag h-10 px-3 flex items-center justify-between gap-1 shrink-0">
        <button
          type="button"
          onClick={() => onSelectView('chat')}
          className="wails-nodrag inline-flex items-center gap-2 px-1 py-1 rounded-md hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
          title="Mobius"
        >
          <MobiusMascot className="w-[20px] h-[20px] shrink-0" />
          <span className="text-[13px] font-semibold text-[var(--text-primary)] tracking-[-0.01em]">
            mobius
          </span>
        </button>

        <div className="wails-nodrag flex items-center gap-0.5 shrink-0">
          <button
            type="button"
            onClick={onCollapseSidebar}
            title="Hide sidebar (⌘B)"
            aria-label="Hide sidebar"
            className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
          >
            <PanelLeftClose className="w-3.5 h-3.5" />
          </button>
          <button
            type="button"
            onClick={onAddProject}
            title="Add project folder"
            aria-label="Add project folder"
            className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
          >
            <FolderPlus className="w-3.5 h-3.5" />
          </button>
          <button
            type="button"
            onClick={onOpenPalette}
            title="Search & commands (⌘K)"
            aria-label="Search"
            className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
          >
            <Search className="w-3.5 h-3.5" />
          </button>
        </div>
      </div>

      {/* Primary Action + Core Navigation */}
      <div className="px-2.5 pt-1 pb-2 space-y-2 shrink-0">
        <button
          type="button"
          onClick={() => onNewChat(workDir)}
          className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg bg-[var(--bg-surface)] hover:bg-[var(--bg-hover)] border border-[var(--border-subtle)] text-[12.5px] font-medium text-[var(--text-primary)] transition-colors cursor-pointer"
          style={{ boxShadow: 'var(--shadow-card)' }}
        >
          <Plus className="w-3.5 h-3.5 text-[var(--text-secondary)]" />
          <span>New Conversation</span>
        </button>

        <div className="space-y-0.5">
          <SideRow
            icon={<Clock className="w-3.5 h-3.5" />}
            label="Conversation History"
            active={activeView === 'history'}
            onClick={() => onSelectView('history')}
          />
          <SideRow
            icon={<Zap className="w-3.5 h-3.5" />}
            label="Automations"
            active={activeView === 'automations'}
            onClick={() => onSelectView('automations')}
          />
          <SideRow
            icon={<SlidersHorizontal className="w-3.5 h-3.5" />}
            label="Customizations"
            active={activeView === 'customizations'}
            onClick={() => onSelectView('customizations')}
          />
        </div>
      </div>

      {/* Projects: Folder-Grouped Conversations */}
      <div className="flex-1 overflow-y-auto px-2.5 py-2 space-y-3 border-t border-[var(--border-subtle)]/60">
        <div className="px-1.5 flex items-center justify-between">
          <span className="text-[11px] font-medium text-[var(--text-muted)]">Projects</span>
          <button
            type="button"
            onClick={onAddProject}
            title="Add project folder"
            aria-label="Add project"
            className="p-0.5 rounded text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
          >
            <Plus className="w-3 h-3" />
          </button>
        </div>

        <div className="space-y-3">
          {folderList.map((proj) => {
            const folderChats = chatsByProject.get(proj.path) ?? [];
            const collapsed = Boolean(collapsedFolders[proj.path]);
            const showAll = Boolean(expandedLimits[proj.path]);
            const visibleChats = showAll ? folderChats : folderChats.slice(0, 5);
            const isCurrentFolder = proj.path === workDir;

            return (
              <div key={proj.path} className="space-y-0.5">
                {/* Project Folder Header: click folder to switch workspace (git/files/terminal), chevron to fold */}
                <div
                  className={`group flex items-center justify-between gap-1 px-1 py-1 rounded-md transition-colors ${
                    isCurrentFolder
                      ? 'bg-[var(--bg-hover)]/80'
                      : 'hover:bg-[var(--bg-hover)]'
                  }`}
                >
                  <button
                    type="button"
                    onClick={() => toggleFolder(proj.path)}
                    aria-label={collapsed ? `Expand ${proj.name}` : `Collapse ${proj.name}`}
                    className="p-0.5 rounded text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer shrink-0"
                  >
                    {collapsed ? (
                      <ChevronRight className="w-3 h-3" />
                    ) : (
                      <ChevronDown className="w-3 h-3" />
                    )}
                  </button>

                  <button
                    type="button"
                    onClick={() => {
                      if (!isCurrentFolder) {
                        onSwitchProject(proj.path);
                      }
                      if (collapsed) {
                        setCollapsedFolders((prev) => ({ ...prev, [proj.path]: false }));
                      }
                    }}
                    title={`Switch workspace to ${proj.path}`}
                    className="flex-1 flex items-center gap-1.5 min-w-0 text-left cursor-pointer"
                  >
                    {collapsed ? (
                      <Folder
                        className={`w-3.5 h-3.5 shrink-0 ${
                          isCurrentFolder ? 'text-[var(--accent)]' : 'text-[var(--text-muted)]'
                        }`}
                      />
                    ) : (
                      <FolderOpen
                        className={`w-3.5 h-3.5 shrink-0 ${
                          isCurrentFolder ? 'text-[var(--accent)]' : 'text-[var(--text-muted)]'
                        }`}
                      />
                    )}
                    <span
                      className={`text-[12px] truncate ${
                        isCurrentFolder
                          ? 'text-[var(--text-primary)] font-semibold'
                          : 'text-[var(--text-secondary)]'
                      }`}
                    >
                      {proj.name}
                    </span>
                  </button>

                  <div className="opacity-0 group-hover:opacity-100 flex items-center gap-0.5 transition-opacity shrink-0">
                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation();
                        onNewChat(proj.path);
                      }}
                      title={`New conversation in ${proj.name}`}
                      aria-label={`New conversation in ${proj.name}`}
                      className="p-0.5 rounded text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
                    >
                      <Plus className="w-3 h-3" />
                    </button>
                    {!isCurrentFolder && folderList.length > 1 && (
                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation();
                          onRemoveProject(proj.path);
                        }}
                        title={`Remove ${proj.name} from sidebar`}
                        aria-label={`Remove ${proj.name}`}
                        className="p-0.5 rounded text-[var(--text-muted)] hover:text-[var(--danger)] cursor-pointer"
                      >
                        <X className="w-3 h-3" />
                      </button>
                    )}
                  </div>
                </div>

                {/* Folder Conversations */}
                {!collapsed && (
                  <div className="pl-2 space-y-0.5">
                    {visibleChats.length === 0 ? (
                      <div className="px-2 py-1 text-[11.5px] text-[var(--text-muted)]/75">
                        No conversations yet
                      </div>
                    ) : (
                      <>
                        {visibleChats.map((chat) => {
                          const isActive = activeView === 'chat' && chat.id === activeChatId;
                          const confirming = confirmDeleteId === chat.id;
                          const relTime = formatRelativeTime(chat.updated_at, true);

                          return (
                            <div
                              key={chat.id}
                              onClick={() => {
                                setConfirmDeleteId(null);
                                onSwitchChat(chat.id);
                              }}
                              className={`group flex items-center gap-1.5 px-2 py-1.5 rounded-md text-[12.5px] cursor-pointer transition-colors ${
                                isActive
                                  ? 'bg-[var(--bg-active)] text-[var(--text-primary)] font-medium'
                                  : 'text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'
                              }`}
                            >
                              {chat.running && (
                                <Loader2 className="w-3 h-3 text-[var(--accent)] animate-spin shrink-0" />
                              )}
                              <span className="truncate flex-1">{chat.name}</span>

                              {confirming ? (
                                <button
                                  type="button"
                                  onClick={(e) => {
                                    e.stopPropagation();
                                    setConfirmDeleteId(null);
                                    onDeleteChat(chat.id);
                                  }}
                                  onMouseLeave={() => setConfirmDeleteId(null)}
                                  className="px-1.5 py-0.5 rounded bg-[var(--danger-soft)] text-[var(--danger)] text-[10px] font-semibold cursor-pointer shrink-0"
                                >
                                  Delete
                                </button>
                              ) : (
                                <>
                                  {relTime && (
                                    <span className="group-hover:hidden text-[11px] font-mono text-[var(--text-muted)]/80 tabular-nums shrink-0">
                                      {relTime}
                                    </span>
                                  )}
                                  <button
                                    type="button"
                                    onClick={(e) => {
                                      e.stopPropagation();
                                      setConfirmDeleteId(chat.id);
                                    }}
                                    aria-label="Delete conversation"
                                    className="hidden group-hover:flex p-0.5 rounded text-[var(--text-muted)] hover:text-[var(--danger)] cursor-pointer shrink-0"
                                  >
                                    <Trash2 className="w-3 h-3" />
                                  </button>
                                </>
                              )}
                            </div>
                          );
                        })}

                        {folderChats.length > 5 && !showAll && (
                          <button
                            type="button"
                            onClick={() => onOpenProjectHistory(proj.path)}
                            onDoubleClick={() =>
                              setExpandedLimits((prev) => ({ ...prev, [proj.path]: true }))
                            }
                            className="w-full text-left px-2 py-1 rounded-md text-[11.5px] text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
                          >
                            See all ({folderChats.length})
                          </button>
                        )}
                      </>
                    )}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      </div>

      {/* Quiet Footer */}
      <div className="px-2.5 py-2 flex items-center gap-1 border-t border-[var(--border-subtle)]/60 shrink-0">
        <button
          type="button"
          onClick={() => {
            onSelectSettingsSection('models');
            onSelectView('settings');
          }}
          className="flex-1 flex items-center gap-2 px-2 py-1.5 rounded-md text-[12.5px] text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
        >
          <Settings className="w-3.5 h-3.5 text-[var(--text-muted)]" />
          <span>Settings</span>
        </button>

        <button
          type="button"
          onClick={onToggleTheme}
          title={resolvedTheme === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'}
          aria-label="Toggle theme"
          className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
        >
          {resolvedTheme === 'dark' ? (
            <Sun className="w-3.5 h-3.5" />
          ) : (
            <Moon className="w-3.5 h-3.5" />
          )}
        </button>
      </div>
    </aside>
  );
};

const SideRow: React.FC<{
  icon: React.ReactNode;
  label: string;
  active?: boolean;
  onClick: () => void;
}> = ({ icon, label, active, onClick }) => (
  <button
    type="button"
    onClick={onClick}
    className={`w-full flex items-center gap-2 px-2 py-1.5 rounded-md text-[12.5px] transition-colors cursor-pointer ${
      active
        ? 'bg-[var(--bg-active)] text-[var(--text-primary)] font-medium'
        : 'text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'
    }`}
  >
    <span className={active ? 'text-[var(--text-primary)]' : 'text-[var(--text-muted)]'}>
      {icon}
    </span>
    <span className="truncate">{label}</span>
  </button>
);
