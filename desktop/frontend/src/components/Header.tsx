import React from 'react';
import {
  ArrowLeft,
  ChevronRight,
  PanelLeftOpen,
  PanelRight,
  Search,
} from 'lucide-react';
import type { ActiveView, RoleInfo, SettingsSection, TeamInfo } from '../types/workbench';

interface HeaderProps {
  activeView: ActiveView;
  settingsSection: SettingsSection;
  sidebarOpen: boolean;
  workDir: string;
  chatName: string;
  hasMessages: boolean;
  gitDirty: number;
  teams: TeamInfo[];
  viewRoleId: string;
  rightPaneOpen: boolean;
  onExpandSidebar: () => void;
  onBackToChat: () => void;
  onToggleRightPane: () => void;
  onOpenPalette: () => void;
}

const SETTINGS_LABELS: Record<SettingsSection, string> = {
  models: 'Models & APIs',
  workspace: 'Workspace',
  appearance: 'Appearance',
  shortcuts: 'Shortcuts',
};

/**
 * Antigravity-grade quiet Location Bar (h-10).
 * Left: project / thread breadcrumb. Right: side-pane toggle. Zero clutter.
 */
export const Header: React.FC<HeaderProps> = ({
  activeView,
  settingsSection,
  sidebarOpen,
  workDir,
  chatName,
  hasMessages,
  gitDirty,
  teams,
  viewRoleId,
  rightPaneOpen,
  onExpandSidebar,
  onBackToChat,
  onToggleRightPane,
  onOpenPalette,
}) => {
  const folderName = workDir.split('/').filter(Boolean).pop() || workDir;
  const allRoles: RoleInfo[] = teams.flatMap((t) => t.roles);
  const activeRole = allRoles.find((r) => r.id === viewRoleId);

  const renderBreadcrumb = () => {
    if (activeView === 'settings') {
      return (
        <>
          <span className="text-[var(--text-muted)]">Settings</span>
          <ChevronRight className="w-3 h-3 text-[var(--text-muted)]" />
          <span className="text-[var(--text-primary)] font-medium">
            {SETTINGS_LABELS[settingsSection]}
          </span>
        </>
      );
    }
    if (activeView === 'history') {
      return <span className="text-[var(--text-primary)] font-medium">Conversation History</span>;
    }
    if (activeView === 'automations') {
      return <span className="text-[var(--text-primary)] font-medium">Automations</span>;
    }
    if (activeView === 'customizations') {
      return <span className="text-[var(--text-primary)] font-medium">Customizations</span>;
    }
    if (activeView === 'artifacts') {
      return (
        <button
          type="button"
          onClick={onBackToChat}
          className="inline-flex items-center gap-1.5 text-[var(--text-secondary)] hover:text-[var(--text-primary)] transition-colors cursor-pointer"
        >
          <ArrowLeft className="w-3.5 h-3.5" />
          <span className="font-medium">Back to conversation</span>
        </button>
      );
    }
    if (!hasMessages) {
      return (
        <div className="flex items-center gap-1.5 min-w-0">
          <span className="text-[var(--text-muted)] truncate">{folderName}</span>
          {activeRole && (
            <>
              <span className="text-[var(--text-muted)]/60">/</span>
              <span className="text-[var(--text-secondary)] font-medium truncate">
                {activeRole.name}
              </span>
            </>
          )}
        </div>
      );
    }
    return (
      <div className="flex items-center gap-1.5 min-w-0">
        <span className="text-[var(--text-muted)] shrink-0">{folderName}</span>
        <span className="text-[var(--text-muted)]/60 shrink-0">/</span>
        <span className="text-[var(--text-primary)] font-medium truncate max-w-[440px]">
          {chatName || 'New conversation'}
        </span>
      </div>
    );
  };

  return (
    <header className="wails-drag h-10 shrink-0 px-3.5 flex items-center justify-between gap-3 bg-[var(--bg-canvas)] border-b border-[var(--border-subtle)] select-none">
      <div className="flex items-center gap-1.5 min-w-0 text-[12.5px] wails-nodrag">
        {!sidebarOpen && (
          <button
            type="button"
            onClick={onExpandSidebar}
            title="Show sidebar (⌘B)"
            aria-label="Show sidebar"
            className="p-1 mr-1 rounded-md text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
          >
            <PanelLeftOpen className="w-3.5 h-3.5" />
          </button>
        )}
        {renderBreadcrumb()}
      </div>

      <div className="flex items-center gap-1 wails-nodrag shrink-0">
        {!sidebarOpen && (
          <button
            type="button"
            onClick={onOpenPalette}
            title="Search & commands (⌘K)"
            aria-label="Search"
            className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
          >
            <Search className="w-3.5 h-3.5" />
          </button>
        )}

        {activeView !== 'settings' && (
          <button
            type="button"
            onClick={onToggleRightPane}
            title="Toggle workspace pane (Changes · Files · Terminal · Usage)"
            aria-label="Toggle workspace pane"
            className={`relative inline-flex items-center gap-1.5 p-1.5 rounded-md transition-colors cursor-pointer ${
              rightPaneOpen
                ? 'bg-[var(--bg-active)] text-[var(--text-primary)]'
                : 'text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)]'
            }`}
          >
            <PanelRight className="w-3.5 h-3.5" />
            {gitDirty > 0 && !rightPaneOpen && (
              <span className="w-1.5 h-1.5 rounded-full bg-[var(--amber)] absolute top-1 right-1" />
            )}
          </button>
        )}
      </div>
    </header>
  );
};
