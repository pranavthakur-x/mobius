import React, { useCallback, useEffect, useRef, useState } from 'react';
import { Loader2 } from 'lucide-react';
import type {
  ActiveView,
  ContextBreakdown,
  GitFile,
  RightPaneTab,
  SettingsSection,
  Snapshot,
  TimelineItem,
  WorkbenchEvent,
} from './types/workbench';
import { isWailsDesktop, transport } from './lib/transport';
import { useTheme } from './lib/theme';
import { Sidebar } from './components/Sidebar';
import { Header } from './components/Header';
import { ChatView } from './components/ChatView';
import { SessionsView } from './components/SessionsView';
import { AutomationsView } from './components/AutomationsView';
import { CustomizationsView } from './components/CustomizationsView';
import { ArtifactsView } from './components/ArtifactsView';
import { SettingsView } from './components/SettingsView';
import { WorkspacePane } from './components/WorkspacePane';
import { ResizeHandle } from './components/ResizeHandle';
import { CommandPalette } from './components/CommandPalette';
import { QuickOpenModal } from './components/QuickOpenModal';
import { StartupSplash } from './components/StartupSplash';

function buildReviewChangesPrompt(files: GitFile[]): string {
  const base = 'Review my current uncommitted git changes for bugs, race conditions, and missing tests.';
  if (!files || files.length === 0) return base;
  const shown = files.slice(0, 20).map((f) => `- ${f.path} (${f.status})`);
  const more = files.length > shown.length ? `\n- …and ${files.length - shown.length} more files` : '';
  return `${base}\n\nChanged files (${files.length}):\n${shown.join('\n')}${more}\n\nInspect only the relevant changed files above and deliver your verdict.`;
}

function readStoredWidth(key: string, fallback: number, min: number, max: number): number {
  try {
    const raw = localStorage.getItem(key);
    const num = raw ? parseInt(raw, 10) : NaN;
    if (!Number.isNaN(num)) return Math.max(min, Math.min(max, num));
  } catch {
    // ignore
  }
  return fallback;
}

export const App: React.FC = () => {
  const { preference, resolved, setPreference, toggle } = useTheme();

  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);
  const [splashDone, setSplashDone] = useState(false);
  const [activeView, setActiveView] = useState<ActiveView>('chat');
  const [lastAppView, setLastAppView] = useState<ActiveView>('chat');
  const [settingsSection, setSettingsSection] = useState<SettingsSection>('models');
  const [historyProjectDir, setHistoryProjectDir] = useState('');
  const [viewRoleId, setViewRoleId] = useState('');
  const [items, setItems] = useState<TimelineItem[]>([]);
  const [scopedContext, setScopedContext] = useState<ContextBreakdown | null>(null);
  const [running, setRunning] = useState(false);
  const [streamingText, setStreamingText] = useState('');

  const [sidebarOpen, setSidebarOpen] = useState(true);
  const [sidebarWidth, setSidebarWidth] = useState(() =>
    readStoredWidth('mobius-sidebar-w', 236, 180, 380)
  );
  const [rightPaneOpen, setRightPaneOpen] = useState(false);
  const [rightPaneTab, setRightPaneTab] = useState<RightPaneTab>('changes');
  const [rightPaneWidth, setRightPaneWidth] = useState(() =>
    readStoredWidth('mobius-rightpane-w', 540, 260, 1100)
  );
  const [rightPaneExpanded, setRightPaneExpanded] = useState(false);

  useEffect(() => {
    try {
      localStorage.setItem('mobius-sidebar-w', String(sidebarWidth));
    } catch {
      // ignore
    }
  }, [sidebarWidth]);

  useEffect(() => {
    try {
      localStorage.setItem('mobius-rightpane-w', String(rightPaneWidth));
    } catch {
      // ignore
    }
  }, [rightPaneWidth]);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [quickOpen, setQuickOpen] = useState(false);
  const [addProjectOpen, setAddProjectOpen] = useState(false);
  const [addProjectPath, setAddProjectPath] = useState('');
  const [addingProject, setAddingProject] = useState(false);
  const [externalOpenFile, setExternalOpenFile] = useState<{
    path: string;
    line?: number;
    token: number;
  } | null>(null);
  const [openSearchToken, setOpenSearchToken] = useState(0);
  const [toggleDrawerToken, setToggleDrawerToken] = useState(0);
  const [selectedArtifactRef, setSelectedArtifactRef] = useState<string | null>(null);
  const [pendingDraft, setPendingDraft] = useState<string | undefined>(undefined);
  const [toast, setToast] = useState<string | null>(null);

  const showToast = useCallback((msg: string) => {
    setToast(msg);
    window.setTimeout(() => setToast((cur) => (cur === msg ? null : cur)), 2800);
  }, []);

  const openView = useCallback((next: ActiveView) => {
    setActiveView((cur) => {
      if (next === 'settings' && cur !== 'settings') {
        setLastAppView(cur);
      }
      return next;
    });
  }, []);

  const openRightPane = useCallback((tab: RightPaneTab) => {
    setRightPaneTab(tab);
    setRightPaneOpen(true);
    if (window.innerWidth < 1024) {
      setSidebarOpen(false);
    }
  }, []);

  const openSettings = useCallback(
    (sec: SettingsSection = 'models') => {
      setSettingsSection(sec);
      setSidebarOpen(true);
      openView('settings');
    },
    [openView]
  );

  const exitSettings = useCallback(() => {
    setActiveView(lastAppView === 'settings' ? 'chat' : lastAppView);
  }, [lastAppView]);

  const refreshTimeline = useCallback(async (chatID: string, roleID: string) => {
    try {
      const tl = await transport.timeline(chatID, roleID);
      setItems(tl.items);
      setScopedContext(tl.context);
      setRunning(tl.running);
      setStreamingText('');
    } catch {
      // ignore transient errors
    }
  }, []);

  const refreshAll = useCallback(
    async (roleOverride?: string) => {
      try {
        const snap = await transport.snapshot();
        setSnapshot(snap);
        const role = roleOverride !== undefined ? roleOverride : viewRoleId;
        await refreshTimeline(snap.active_chat_id, role);
      } catch (err) {
        showToast(err instanceof Error ? err.message : 'Unable to connect to Mobius');
      }
    },
    [refreshTimeline, showToast, viewRoleId]
  );

  const activeChatIdRef = useRef('');
  const viewRoleIdRef = useRef('');
  const gChordTimerRef = useRef<number | null>(null);
  const gChordArmedRef = useRef(false);

  useEffect(() => {
    activeChatIdRef.current = snapshot?.active_chat_id || '';
  }, [snapshot?.active_chat_id]);

  useEffect(() => {
    viewRoleIdRef.current = viewRoleId;
  }, [viewRoleId]);

  useEffect(() => {
    void refreshAll('');
  }, []);

  useEffect(() => {
    if (!snapshot) return;
    void refreshTimeline(snapshot.active_chat_id, viewRoleId);
  }, [snapshot?.active_chat_id, viewRoleId, refreshTimeline]);

  // Subscribe ONCE on mount using refs so worker_state updates never cause SSE reconnect storms.
  useEffect(() => {
    const unsub = transport.subscribe((ev: WorkbenchEvent) => {
      const curChatId = activeChatIdRef.current;
      const curRoleId = viewRoleIdRef.current;

      if (ev.type === 'timeline_item' && ev.item) {
        const item = ev.item;
        if (curChatId && ev.chat_id && ev.chat_id !== curChatId) return;
        if (curRoleId === '' || item.role_id === curRoleId) {
          setStreamingText('');
          setItems((prev) => (prev.some((p) => p.id === item.id) ? prev : [...prev, item]));
        }
      } else if (ev.type === 'stream_delta' && ev.delta) {
        if (curChatId && ev.chat_id && ev.chat_id !== curChatId) return;
        if (curRoleId === '' || ev.role_id === curRoleId) {
          setStreamingText((cur) => cur + ev.delta);
        }
      } else if (ev.type === 'worker_state' && ev.role_id) {
        setSnapshot((prev) => {
          if (!prev) return prev;
          return {
            ...prev,
            teams: prev.teams.map((t) => ({
              ...t,
              roles: t.roles.map((r) =>
                r.id === ev.role_id
                  ? { ...r, state: ev.state || r.state, activity: ev.activity ?? r.activity }
                  : r
              ),
            })),
          };
        });
      } else if (ev.type === 'context_updated' && ev.context) {
        if (!curRoleId || ev.role_id === curRoleId) {
          setScopedContext(ev.context);
        }
      } else if (ev.type === 'workspace_updated') {
        void transport.snapshot().then((snap) => {
          setSnapshot(snap);
          const active = snap.chats.find((c) => c.id === snap.active_chat_id);
          setRunning(Boolean(active?.running));
        });
      }
    });
    return unsub;
  }, []);

  const handleNewChat = useCallback(
    async (projectDir?: string) => {
      try {
        await transport.newChat(projectDir);
        setViewRoleId('');
        setActiveView('chat');
        await refreshAll('');
      } catch (err) {
        showToast(err instanceof Error ? err.message : 'Unable to create conversation');
      }
    },
    [refreshAll, showToast]
  );

  useEffect(() => {
    const isTypingTarget = (target: EventTarget | null) => {
      if (!(target instanceof HTMLElement)) return false;
      const tag = target.tagName.toLowerCase();
      return tag === 'input' || tag === 'textarea' || tag === 'select' || target.isContentEditable;
    };

    const disarmG = () => {
      gChordArmedRef.current = false;
      if (gChordTimerRef.current !== null) {
        window.clearTimeout(gChordTimerRef.current);
        gChordTimerRef.current = null;
      }
    };

    const onKey = (e: KeyboardEvent) => {
      const mod = e.metaKey || e.ctrlKey;
      const lower = e.key.toLowerCase();
      if (mod && lower === 'k') {
        e.preventDefault();
        disarmG();
        setPaletteOpen((v) => !v);
        return;
      }
      if (mod && !e.shiftKey && lower === 'p') {
        e.preventDefault();
        disarmG();
        setQuickOpen((v) => !v);
        return;
      }
      if (mod && e.shiftKey && lower === 'f') {
        e.preventDefault();
        disarmG();
        openRightPane('files');
        setOpenSearchToken((n) => n + 1);
        return;
      }
      if ((e.ctrlKey || e.metaKey) && e.key === '`') {
        e.preventDefault();
        disarmG();
        if (!rightPaneOpen) {
          openRightPane('files');
        }
        setToggleDrawerToken((n) => n + 1);
        return;
      }
      if (mod && lower === 'b') {
        e.preventDefault();
        disarmG();
        setSidebarOpen((v) => !v);
        return;
      }
      if (mod && lower === 'n') {
        e.preventDefault();
        disarmG();
        void handleNewChat();
        return;
      }
      if (e.key === 'Escape') {
        disarmG();
        if (quickOpen) {
          setQuickOpen(false);
        } else if (paletteOpen) {
          setPaletteOpen(false);
        } else if (activeView === 'settings') {
          exitSettings();
        }
        return;
      }

      if (mod || e.altKey || paletteOpen || quickOpen || isTypingTarget(e.target)) {
        disarmG();
        return;
      }

      if (gChordArmedRef.current) {
        disarmG();
        if (lower === 'h' || lower === 's') {
          e.preventDefault();
          openView('history');
        } else if (lower === 'a') {
          e.preventDefault();
          openView('automations');
        } else if (lower === 'c') {
          e.preventDefault();
          openView('customizations');
        } else if (lower === 't') {
          e.preventDefault();
          openView('chat');
        }
        return;
      }

      if (lower === 'g') {
        gChordArmedRef.current = true;
        gChordTimerRef.current = window.setTimeout(disarmG, 750);
      }
    };

    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('keydown', onKey);
      disarmG();
    };
  }, [handleNewChat, paletteOpen, quickOpen, rightPaneOpen, activeView, exitSettings, openView, openRightPane]);

  const handleSend = async (input: string, targetRoleId?: string) => {
    if (!snapshot) return;
    if (!snapshot.runtime_ready) {
      openSettings('models');
      showToast('Connect a model or API key first');
      return;
    }
    setRunning(true);
    try {
      await transport.sendMessage({
        chat_id: snapshot.active_chat_id,
        input,
        target_role_id: targetRoleId,
      });
    } catch (err) {
      setRunning(false);
      showToast(err instanceof Error ? err.message : 'Failed to send message');
    }
  };

  const handleCancel = async (chatID?: string) => {
    const target = chatID || snapshot?.active_chat_id;
    if (!target) return;
    try {
      await transport.cancelRun(target);
      if (target === snapshot?.active_chat_id) setRunning(false);
      await refreshAll();
    } catch {
      // ignore
    }
  };

  const handleSwitchChat = async (chatID: string) => {
    try {
      await transport.switchChat(chatID);
      setViewRoleId('');
      setActiveView('chat');
      await refreshAll('');
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'Unable to switch conversation');
    }
  };

  const handleDeleteChat = async (chatID: string) => {
    try {
      await transport.deleteChat(chatID);
      setViewRoleId('');
      await refreshAll('');
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'Unable to delete conversation');
    }
  };

  const handleSwitchProject = async (dir: string) => {
    try {
      const resolvedDir = await transport.setWorkDir(dir);
      setViewRoleId('');
      await refreshAll('');
      const name = resolvedDir.split('/').filter(Boolean).pop() || resolvedDir;
      showToast(`Workspace: ${name}`);
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'Unable to switch workspace');
    }
  };

  const handleRemoveProject = async (dir: string) => {
    try {
      await transport.removeProject(dir);
      await refreshAll();
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'Unable to remove project');
    }
  };

  const submitProjectPath = async (rawPath: string) => {
    const clean = rawPath.trim();
    if (!clean || addingProject) return;
    setAddingProject(true);
    try {
      const pf = await transport.addProject(clean);
      await transport.setWorkDir(pf.path);
      setAddProjectOpen(false);
      setAddProjectPath('');
      await refreshAll();
      showToast(`Added project: ${pf.name}`);
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'Unable to add project folder');
    } finally {
      setAddingProject(false);
    }
  };

  const handleAddProject = async () => {
    if (isWailsDesktop()) {
      try {
        const picked = await transport.pickWorkDir();
        if (!picked) {
          // User cancelled the native folder chooser — stay on the current view.
          return;
        }
        await submitProjectPath(picked);
        return;
      } catch {
        // Fall through to inline folder modal if native dialog fails.
      }
    }
    setAddProjectPath(snapshot?.work_dir || '');
    setAddProjectOpen(true);
  };

  const handleSteerLive = async (directive: string, targetRoleId?: string) => {
    if (!snapshot) return;
    // Always steer the currently working agent's team first so steering reaches the active worker.
    const runningTeam = snapshot.teams.find((t) => t.roles.some((r) => r.state === 'running'));
    const runningRole = runningTeam?.roles.find((r) => r.state === 'running');
    const team =
      runningTeam ||
      (targetRoleId &&
        snapshot.teams.find((t) => t.roles.some((r) => r.id === targetRoleId))) ||
      snapshot.teams[0];
    if (!team) {
      await handleSend(directive, targetRoleId);
      return;
    }
    try {
      await transport.steerTeam({
        chat_id: snapshot.active_chat_id,
        team_id: team.id,
        directive,
      });
      showToast(runningRole ? `Steered ${runningRole.name}` : `Steered ${team.name} team`);
      await refreshAll();
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'Unable to steer active agent');
    }
  };

  const handleReloadRoles = async () => {
    if (!snapshot) return;
    await transport.reloadRoles(snapshot.active_chat_id);
    await refreshAll();
    showToast('Reloaded YAML roles');
  };

  const activeChat = snapshot?.chats.find((c) => c.id === snapshot.active_chat_id);
  const contextToShow = scopedContext ?? snapshot?.context;
  const hasMessages = items.length > 0 || Boolean(streamingText);

  return (
    <div className="h-screen w-screen flex bg-[var(--bg-app)] text-[var(--text-primary)] overflow-hidden">
      {!splashDone && (
        <StartupSplash
          ready={Boolean(snapshot)}
          resolvedTheme={resolved}
          onDone={() => setSplashDone(true)}
        />
      )}
      {!snapshot ? (
        <div className="flex-1 flex items-center justify-center bg-[var(--bg-app)] text-[var(--text-muted)] gap-2 text-sm">
          <Loader2 className="w-4 h-4 animate-spin text-[var(--accent)]" />
          <span className="font-mono text-[12px]">Booting Mobius…</span>
        </div>
      ) : (
        <>
      {sidebarOpen && (
        <>
          <Sidebar
            widthPx={sidebarWidth}
            activeView={activeView}
            settingsSection={settingsSection}
            activeChatId={snapshot.active_chat_id}
            workDir={snapshot.work_dir}
            projects={snapshot.projects ?? []}
            chats={snapshot.chats}
            resolvedTheme={resolved}
            onCollapseSidebar={() => setSidebarOpen(false)}
            onSelectView={(v) => {
              if (v === 'history') setHistoryProjectDir('');
              openView(v);
            }}
            onSelectSettingsSection={setSettingsSection}
            onExitSettings={exitSettings}
            onSwitchChat={(id) => void handleSwitchChat(id)}
            onDeleteChat={(id) => void handleDeleteChat(id)}
            onNewChat={(dir) => void handleNewChat(dir)}
            onSwitchProject={(dir) => void handleSwitchProject(dir)}
            onRemoveProject={(dir) => void handleRemoveProject(dir)}
            onAddProject={() => void handleAddProject()}
            onOpenProjectHistory={(dir) => {
              setHistoryProjectDir(dir);
              openView('history');
            }}
            onOpenPalette={() => setPaletteOpen(true)}
            onToggleTheme={toggle}
          />
          <ResizeHandle
            ariaLabel="Resize sidebar"
            onDelta={(dx) => setSidebarWidth((w) => Math.max(180, Math.min(380, w + dx)))}
            onReset={() => setSidebarWidth(236)}
          />
        </>
      )}

      {/* INSET CONCENTRIC WORKBENCH SHEET */}
      <div
        className={`flex-1 flex flex-col min-w-0 my-1.5 mr-1.5 ${
          sidebarOpen ? 'ml-0' : 'ml-1.5'
        } rounded-xl bg-[var(--bg-canvas)] overflow-hidden`}
        style={{ boxShadow: 'var(--shadow-sheet)' }}
      >
        <Header
          activeView={activeView}
          settingsSection={settingsSection}
          sidebarOpen={sidebarOpen}
          workDir={snapshot.work_dir}
          chatName={activeChat?.name || 'New conversation'}
          hasMessages={hasMessages}
          gitDirty={snapshot.git_dirty}
          teams={snapshot.teams}
          viewRoleId={viewRoleId}
          rightPaneOpen={rightPaneOpen}
          onExpandSidebar={() => setSidebarOpen(true)}
          onBackToChat={() => setActiveView('chat')}
          onToggleRightPane={() =>
            setRightPaneOpen((v) => {
              const next = !v;
              if (next && window.innerWidth < 1024) setSidebarOpen(false);
              return next;
            })
          }
          onOpenPalette={() => setPaletteOpen(true)}
        />

        <div className="flex-1 flex min-h-0 overflow-hidden">
          <main
            className={`flex-1 flex min-w-0 min-h-0 overflow-hidden ${
              activeView !== 'settings' && rightPaneOpen && rightPaneExpanded ? 'hidden' : ''
            }`}
          >
            {activeView === 'chat' && (
              <ChatView
                activeModel={snapshot.active_model}
                runtimeReady={snapshot.runtime_ready}
                workDir={snapshot.work_dir}
                gitDirty={snapshot.git_dirty}
                gitFiles={snapshot.git_files ?? []}
                teams={snapshot.teams}
                viewRoleId={viewRoleId}
                items={items}
                streamingText={streamingText}
                running={running}
                pendingDraft={pendingDraft}
                onClearPendingDraft={() => setPendingDraft(undefined)}
                onSelectRoleView={setViewRoleId}
                onOpenChangesPane={() => openRightPane('changes')}
                onReviewChanges={() =>
                  void handleSend(
                    buildReviewChangesPrompt(snapshot.git_files ?? []),
                    'code_review'
                  )
                }
                onOpenUsagePane={() => openRightPane('usage')}
                onOpenSettings={() => openSettings('models')}
                onModelChanged={() => {
                  void refreshAll();
                  showToast('Switched active model');
                }}
                onSend={handleSend}
                onSteerLive={handleSteerLive}
                onCancel={() => handleCancel()}
                onOpenArtifact={(ref) => {
                  setSelectedArtifactRef(ref);
                  openView('artifacts');
                }}
              />
            )}

            {activeView === 'history' && (
              <SessionsView
                chats={snapshot.chats}
                projects={snapshot.projects ?? []}
                initialProjectDir={historyProjectDir}
                activeChatId={snapshot.active_chat_id}
                onSwitchChat={(id) => void handleSwitchChat(id)}
                onDeleteChat={(id) => void handleDeleteChat(id)}
                onNewChat={() => void handleNewChat()}
              />
            )}

            {activeView === 'automations' && (
              <AutomationsView
                workDir={snapshot.work_dir}
                projects={snapshot.projects ?? []}
                teams={snapshot.teams}
                onOpenChat={(id) => void handleSwitchChat(id)}
              />
            )}

            {activeView === 'customizations' && (
              <CustomizationsView
                workDir={snapshot.work_dir}
                teams={snapshot.teams}
                limits={snapshot.limits}
                onReloadRoles={handleReloadRoles}
                onJumpToRole={(roleID) => {
                  setViewRoleId(roleID);
                  setActiveView('chat');
                }}
                onUsePrompt={(content, roleID) => {
                  if (roleID) setViewRoleId(roleID);
                  setPendingDraft(content);
                  setActiveView('chat');
                }}
                onToast={showToast}
              />
            )}

            {activeView === 'artifacts' && (
              <ArtifactsView
                initialRef={selectedArtifactRef}
                onAskAboutArtifact={(ref) => {
                  setPendingDraft(`Inspect ${ref} and summarize the key findings. `);
                  setActiveView('chat');
                }}
              />
            )}

            {activeView === 'settings' && (
              <SettingsView
                section={settingsSection}
                workDir={snapshot.work_dir}
                limits={snapshot.limits}
                sensors={snapshot.sensors}
                themePreference={preference}
                onSelectTheme={setPreference}
                onChanged={() => void refreshAll()}
              />
            )}
          </main>

          {activeView !== 'settings' && rightPaneOpen && !rightPaneExpanded && (
            <ResizeHandle
              ariaLabel="Resize workspace side pane"
              onDelta={(dx) =>
                setRightPaneWidth((w) => Math.max(260, Math.min(window.innerWidth - 360, w - dx)))
              }
              onReset={() => setRightPaneWidth(540)}
            />
          )}

          {activeView !== 'settings' && (
            <WorkspacePane
              open={rightPaneOpen}
              tab={rightPaneTab}
              widthPx={rightPaneWidth}
              expanded={rightPaneExpanded}
              resolvedTheme={resolved}
              workDir={snapshot.work_dir}
              gitBranch={snapshot.git_branch}
              gitDirty={snapshot.git_dirty}
              gitFiles={snapshot.git_files ?? []}
              context={contextToShow ?? snapshot.context}
              limits={snapshot.limits}
              teams={snapshot.teams}
              viewRoleId={viewRoleId}
              onSelectTab={setRightPaneTab}
              onToggleExpand={() => setRightPaneExpanded((v) => !v)}
              onClose={() => setRightPaneOpen(false)}
              onRefreshGit={() => refreshAll()}
              onAuditAllChanges={() => {
                setRightPaneExpanded(false);
                setActiveView('chat');
                void handleSend(
                  buildReviewChangesPrompt(snapshot.git_files ?? []),
                  'code_review'
                );
              }}
              onReviewFile={(file) => {
                setRightPaneExpanded(false);
                setViewRoleId('code_review');
                setPendingDraft(`Review my changes in ${file} for bugs, races, and edge cases. `);
                setActiveView('chat');
              }}
              onAskFile={(file) => {
                setRightPaneExpanded(false);
                setPendingDraft(`Explain and inspect ${file} `);
                setActiveView('chat');
              }}
              onAskCommit={(commit) => {
                setRightPaneExpanded(false);
                setPendingDraft(
                  `Inspect commit ${commit.short_hash} ("${commit.subject}") and explain its changes and impact. `
                );
                setActiveView('chat');
              }}
              onReferenceFile={(file) => {
                setRightPaneExpanded(false);
                setPendingDraft(`${file} `);
                setActiveView('chat');
              }}
              onAskSnippet={(prompt) => {
                setRightPaneExpanded(false);
                setPendingDraft(prompt);
                setActiveView('chat');
              }}
              onFileSaved={(file) => showToast(`Saved ${file}`)}
              onToast={showToast}
              onOpenQuickOpen={() => setQuickOpen(true)}
              externalOpenFile={externalOpenFile}
              openSearchToken={openSearchToken}
              toggleDrawerToken={toggleDrawerToken}
              onManageCustomizations={() => {
                setRightPaneExpanded(false);
                openView('customizations');
              }}
            />
          )}
        </div>
      </div>

      <CommandPalette
        open={paletteOpen}
        chats={snapshot.chats}
        teams={snapshot.teams}
        resolvedTheme={resolved}
        onClose={() => setPaletteOpen(false)}
        onSwitchChat={(id) => void handleSwitchChat(id)}
        onSelectRoleView={setViewRoleId}
        onSelectView={openView}
        onOpenRightPane={openRightPane}
        onNewChat={() => void handleNewChat()}
        onAddProject={() => void handleAddProject()}
        onOpenSettings={() => openSettings('models')}
        onToggleTheme={toggle}
      />

      <QuickOpenModal
        open={quickOpen}
        workDir={snapshot.work_dir}
        onClose={() => setQuickOpen(false)}
        onSelectFile={(relPath) => {
          openRightPane('files');
          setExternalOpenFile({ path: relPath, token: Date.now() });
        }}
      />

      {addProjectOpen && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/55 backdrop-blur-xs p-4"
          onClick={() => !addingProject && setAddProjectOpen(false)}
        >
          <form
            onClick={(e) => e.stopPropagation()}
            onSubmit={(e) => {
              e.preventDefault();
              void submitProjectPath(addProjectPath);
            }}
            className="w-full max-w-md rounded-xl bg-[var(--bg-surface)] border border-[var(--border-strong)] p-4 space-y-3.5 animate-in"
            style={{ boxShadow: 'var(--shadow-float)' }}
          >
            <div className="space-y-1">
              <h2 className="text-[14px] font-semibold text-[var(--text-strong)]">
                Add Project Folder
              </h2>
              <p className="text-[12px] text-[var(--text-secondary)]">
                Enter an absolute folder path to add it to your Projects list.
              </p>
            </div>
            <input
              type="text"
              autoFocus
              value={addProjectPath}
              onChange={(e) => setAddProjectPath(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Escape' && !addingProject) setAddProjectOpen(false);
              }}
              placeholder="/path/to/your/project"
              className="w-full px-3 py-2 rounded-lg bg-[var(--bg-canvas)] border border-[var(--border-strong)] text-[13px] font-mono text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-[var(--accent)]"
            />
            <div className="flex items-center justify-end gap-2">
              <button
                type="button"
                disabled={addingProject}
                onClick={() => setAddProjectOpen(false)}
                className="px-3 py-1.5 rounded-lg text-[12px] font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={!addProjectPath.trim() || addingProject}
                className="px-3.5 py-1.5 rounded-lg bg-[var(--accent)] hover:bg-[var(--accent-hover)] disabled:opacity-40 text-[var(--accent-fg)] text-[12px] font-semibold transition-colors cursor-pointer"
              >
                {addingProject ? 'Adding…' : 'Add Folder'}
              </button>
            </div>
          </form>
        </div>
      )}

      {toast && (
        <div
          role="status"
          className="fixed bottom-5 right-5 z-50 px-3.5 py-2 rounded-lg bg-[var(--bg-surface)] border border-[var(--border-strong)] text-[12px] font-medium text-[var(--text-primary)] animate-in"
          style={{ boxShadow: 'var(--shadow-float)' }}
        >
          {toast}
        </div>
      )}
        </>
      )}
    </div>
  );
};

export default App;
