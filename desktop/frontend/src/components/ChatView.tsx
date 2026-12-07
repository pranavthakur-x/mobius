import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertCircle,
  ArrowDown,
  ArrowRight,
  Box,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  ChevronUp,
  Copy,
  FileCode2,
  Gauge,
  Loader2,
  Lock,
  Pencil,
  Plus,
  RotateCcw,
  Search,
  Settings,
  Shield,
  ShieldCheck,
  Square,
  Terminal,
  Wrench,
  X,
  Zap,
} from 'lucide-react';
import type { GitFile, ProviderInfo, RoleInfo, TeamInfo, TimelineItem } from '../types/workbench';
import { transport } from '../lib/transport';
import { MarkdownContent } from './MarkdownContent';
import { MobiusMascot } from './MobiusMascot';

interface ChatViewProps {
  activeModel: string;
  runtimeReady: boolean;
  workDir: string;
  gitDirty: number;
  gitFiles: GitFile[];
  teams: TeamInfo[];
  viewRoleId: string;
  items: TimelineItem[];
  streamingText: string;
  running: boolean;
  pendingDraft?: string;
  onClearPendingDraft: () => void;
  onSelectRoleView: (roleID: string) => void;
  onOpenChangesPane: () => void;
  onReviewChanges: () => void;
  onOpenUsagePane: () => void;
  onOpenSettings: () => void;
  onModelChanged: () => void;
  onSend: (input: string, targetRoleId?: string) => Promise<void>;
  onSteerLive: (directive: string, targetRoleId?: string) => Promise<void>;
  onCancel: () => Promise<void>;
  onOpenArtifact: (ref: string) => void;
}

interface QueuedMessage {
  id: string;
  text: string;
  targetRoleId?: string;
}

interface RoleHandoff {
  roleId: string;
  label: string;
  prompt: string;
}

function getSituationalHandoffs(
  lastReply: TimelineItem | null,
  prevSegment: Segment | undefined,
  allRoles: RoleInfo[]
): RoleHandoff[] {
  if (!lastReply || !lastReply.role_id) return [];

  const hasRole = (id: string) =>
    id !== lastReply.role_id && allRoles.some((r) => r.id === id);

  const toolItems =
    prevSegment?.kind === 'steps'
      ? prevSegment.items.filter((i) => i.kind === 'tool')
      : [];

  const editedPaths: string[] = [];
  for (const it of toolItems) {
    const name = (it.tool_name || '').toLowerCase();
    if (name === 'edit_file' || name === 'write_file') {
      editedPaths.push(formatToolArgs(it.tool_args) || it.text);
    }
  }
  const didEditCode = editedPaths.length > 0;
  const editedUI = editedPaths.some((p) => /\.(tsx|jsx|css|scss|html|vue|svelte)\b/i.test(p));
  const textLower = (lastReply.text || '').toLowerCase();

  const out: RoleHandoff[] = [];
  const push = (roleId: string, label: string, prompt: string) => {
    if (out.length < 2 && hasRole(roleId) && !out.some((x) => x.roleId === roleId)) {
      out.push({ roleId, label, prompt });
    }
  };

  switch (lastReply.role_id) {
    case 'code_review':
    case 'security_auditor': {
      const hasActionable =
        /\b(request changes|\[p0\]|\[p1\]|\[p2\]|\[critical\]|\[high\]|vulnerability|findings|defect|race condition)\b/i.test(
          lastReply.text
        ) && !/\bno (real )?(defects|issues|findings|vulnerabilities) (exist|found)\b/i.test(textLower);
      if (hasActionable) {
        push(
          'software_engineer',
          'Fix with Software Engineer',
          'Fix the review findings above with minimal, tested changes.'
        );
        if (/\bmissing tests?\b|\btest coverage\b/i.test(textLower)) {
          push(
            'test_engineer',
            'Add tests with Test Engineer',
            'Add targeted unit tests covering the edge cases and findings noted in the review above.'
          );
        }
      }
      break;
    }

    case 'accessibility_auditor': {
      const hasActionable =
        /\b(issue|finding|violation|missing|contrast|aria|focus|keyboard|fix)\b/i.test(textLower);
      if (hasActionable) {
        push(
          'frontend_engineer',
          'Fix with Frontend Engineer',
          'Fix the accessibility and UX findings reported above.'
        );
      }
      break;
    }

    case 'product_manager':
      push(
        'architect',
        'Design with Systems Architect',
        'Design the technical architecture and module boundaries for the specification above.'
      );
      push(
        'software_engineer',
        'Implement with Software Engineer',
        'Implement the plan and acceptance criteria defined above with minimal, tested changes.'
      );
      break;

    case 'architect':
    case 'api_architect':
      push(
        'software_engineer',
        'Implement with Software Engineer',
        'Implement the architecture and contracts designed above with tests.'
      );
      if (/\b(ui|frontend|react|component|page|screen)\b/i.test(textLower)) {
        push(
          'frontend_engineer',
          'Build UI with Frontend Engineer',
          'Implement the frontend UI components described in the design above.'
        );
      }
      break;

    case 'incident_debugger':
      push(
        'software_engineer',
        'Fix with Software Engineer',
        'Implement a minimal fix for the root cause diagnosed above and verify it.'
      );
      push(
        'test_engineer',
        'Add regression test',
        'Write a regression test that reproduces and locks down the root cause diagnosed above.'
      );
      break;

    case 'docs_engineer':
      // Documentation edits do not need code review prompts.
      break;

    default:
      // Builder/engineering roles: only suggest review/testing when code was actually modified!
      if (didEditCode) {
        push(
          'code_review',
          'Review with Code Review',
          'Review the changes just made for bugs, race conditions, and missing tests.'
        );
        if (lastReply.role_id === 'frontend_engineer' || editedUI) {
          push(
            'accessibility_auditor',
            'Audit UX & a11y',
            'Audit the UI changes just made for accessibility, keyboard navigation, and UX regressions.'
          );
        } else {
          push(
            'test_engineer',
            'Add tests with Test Engineer',
            'Add or strengthen tests covering the code changes just made.'
          );
        }
      }
      break;
  }

  return out;
}

const ARTIFACT_REF_RE = /artifact:\/\/[^\s)\]"'`]+/g;

type Segment =
  | { kind: 'single'; item: TimelineItem }
  | { kind: 'steps'; id: string; items: TimelineItem[] };

function groupItems(items: TimelineItem[]): Segment[] {
  const out: Segment[] = [];
  let buf: TimelineItem[] = [];
  const flush = () => {
    if (buf.length === 0) return;
    out.push({ kind: 'steps', id: `s_${buf[0].id}`, items: buf });
    buf = [];
  };
  for (const it of items) {
    if (
      it.kind === 'tool' ||
      it.kind === 'thought' ||
      it.kind === 'sensor' ||
      it.kind === 'routing'
    ) {
      buf.push(it);
    } else {
      flush();
      out.push({ kind: 'single', item: it });
    }
  }
  flush();
  return out;
}

function roleColor(roleId?: string): string {
  const id = (roleId || '').toLowerCase();
  if (id.includes('review')) return 'var(--violet)';
  if (id.includes('product')) return 'var(--amber)';
  if (id.includes('engineer') || id.includes('software')) return 'var(--accent)';
  return 'var(--emerald)';
}

function roleSoftBg(roleId?: string): string {
  const id = (roleId || '').toLowerCase();
  if (id.includes('review')) return 'var(--violet-soft)';
  if (id.includes('product')) return 'var(--amber-soft)';
  if (id.includes('engineer') || id.includes('software')) return 'var(--accent-soft)';
  return 'var(--emerald-soft)';
}

function roleInitials(speaker?: string): string {
  const words = (speaker || 'Mobius').trim().split(/\s+/);
  if (words.length >= 2) return (words[0][0] + words[1][0]).toUpperCase();
  return (words[0] || 'M').slice(0, 2).toUpperCase();
}

function shortRoleName(r: RoleInfo): string {
  if (r.id === 'software_engineer') return 'Engineer';
  if (r.id === 'code_review') return 'Review';
  if (r.id === 'product_manager') return 'Product';
  return r.name;
}

// Extract human-readable summary from raw JSON tool_args instead of dumping raw braces.
function formatToolArgs(raw?: string): string {
  if (!raw) return '';
  const trimmed = raw.trim();
  if (!trimmed.startsWith('{')) return trimmed;
  try {
    const obj = JSON.parse(trimmed) as Record<string, unknown>;
    const priorityKeys = [
      'path',
      'file',
      'file_path',
      'command',
      'cmd',
      'query',
      'pattern',
      'dir',
      'directory',
      'url',
    ];
    for (const k of priorityKeys) {
      const val = obj[k];
      if (typeof val === 'string' && val.trim()) {
        return val.trim();
      }
    }
    const entries = Object.entries(obj)
      .filter(([, v]) => typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean')
      .slice(0, 2)
      .map(([k, v]) => `${k}=${String(v)}`);
    if (entries.length > 0) return entries.join(' · ');
  } catch {
    // fall through
  }
  return trimmed.length > 140 ? `${trimmed.slice(0, 140)}…` : trimmed;
}

function toolIcon(name?: string, sizeClass = 'w-3.5 h-3.5') {
  const n = (name || '').toLowerCase();
  if (n.includes('run') || n.includes('bash') || n.includes('cmd') || n.includes('exec')) {
    return <Terminal className={`${sizeClass} text-[var(--amber)] shrink-0`} />;
  }
  if (n.includes('edit') || n.includes('write') || n.includes('patch')) {
    return <Pencil className={`${sizeClass} text-[var(--accent)] shrink-0`} />;
  }
  if (n.includes('grep') || n.includes('search') || n.includes('find')) {
    return <Search className={`${sizeClass} text-[var(--violet)] shrink-0`} />;
  }
  if (n.includes('view') || n.includes('read') || n.includes('list') || n.includes('file')) {
    return <FileCode2 className={`${sizeClass} text-[var(--emerald)] shrink-0`} />;
  }
  return <Wrench className={`${sizeClass} text-[var(--text-muted)] shrink-0`} />;
}

interface AutocompleteItem {
  insert: string;
  label: string;
  hint: string;
  replaceStart?: number;
}

const SLASH_OPTIONS: AutocompleteItem[] = [
  { insert: '/teams', label: '/teams', hint: 'List active teams and agents' },
  { insert: '/reload-roles', label: '/reload-roles', hint: 'Reload YAML roles from disk' },
  { insert: '/help', label: '/help', hint: 'Show Mobius commands' },
];

function isSensorFailed(text: string): boolean {
  const lower = text.toLowerCase();
  return lower.includes('failed') || lower.includes('fail:') || lower.includes('[automatic sensor check failed]');
}

export const ChatView: React.FC<ChatViewProps> = ({
  activeModel,
  runtimeReady,
  workDir,
  gitDirty,
  gitFiles,
  teams,
  viewRoleId,
  items,
  streamingText,
  running,
  pendingDraft,
  onClearPendingDraft,
  onSelectRoleView,
  onOpenChangesPane,
  onReviewChanges,
  onOpenUsagePane,
  onOpenSettings,
  onModelChanged,
  onSend,
  onSteerLive,
  onCancel,
  onOpenArtifact,
}) => {
  const [draft, setDraft] = useState('');
  const [queue, setQueue] = useState<QueuedMessage[]>([]);
  const [steeringId, setSteeringId] = useState<string | null>(null);
  const prevRunningRef = useRef(running);
  const [targetRoleId, setTargetRoleId] = useState('');
  const [roleMenuOpen, setRoleMenuOpen] = useState(false);
  const [hoveredTeamId, setHoveredTeamId] = useState<string | null>(null);
  const [submenuSide, setSubmenuSide] = useState<'right' | 'left'>('right');
  const hoverCloseTimerRef = useRef<number | null>(null);
  const [modelMenuOpen, setModelMenuOpen] = useState(false);
  const [providers, setProviders] = useState<ProviderInfo[]>([]);
  const [switchingModel, setSwitchingModel] = useState(false);
  const [sending, setSending] = useState(false);
  const [atBottom, setAtBottom] = useState(true);
  const [acIndex, setAcIndex] = useState(0);
  const [acDismissed, setAcDismissed] = useState(false);
  const [fileMatches, setFileMatches] = useState<string[]>([]);
  const [elapsedSec, setElapsedSec] = useState(0);

  const scrollRef = useRef<HTMLDivElement>(null);
  const bottomRef = useRef<HTMLDivElement>(null);
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const roleMenuRef = useRef<HTMLDivElement>(null);
  const modelMenuRef = useRef<HTMLDivElement>(null);

  const gitTotals = useMemo(() => {
    let adds = 0;
    let dels = 0;
    for (const f of gitFiles) {
      adds += f.additions;
      dels += f.deletions;
    }
    return { adds, dels };
  }, [gitFiles]);

  const folderName = workDir.split('/').filter(Boolean).pop() || workDir;
  const visibleTeams = useMemo(() => teams.filter((t) => t.roles.length > 0), [teams]);
  const allRoles: RoleInfo[] = useMemo(() => teams.flatMap((t) => t.roles), [teams]);
  const activeRole = useMemo(
    () => allRoles.find((r) => r.id === viewRoleId),
    [allRoles, viewRoleId]
  );
  const targetRole = useMemo(
    () => allRoles.find((r) => r.id === targetRoleId),
    [allRoles, targetRoleId]
  );
  const runningRoles = useMemo(
    () => allRoles.filter((r) => r.state === 'running'),
    [allRoles]
  );
  const runningRole = runningRoles[0];
  const segments = useMemo(() => groupItems(items), [items]);
  const isEmpty = segments.length === 0 && !streamingText;

  useEffect(() => {
    setTargetRoleId(viewRoleId);
  }, [viewRoleId]);

  useEffect(() => {
    if (!pendingDraft) return;
    setDraft(pendingDraft);
    onClearPendingDraft();
    window.setTimeout(() => {
      const el = textareaRef.current;
      if (el) {
        el.focus();
        el.setSelectionRange(el.value.length, el.value.length);
      }
    }, 30);
  }, [pendingDraft, onClearPendingDraft]);

  useEffect(() => {
    if (!running && !runningRole) {
      setElapsedSec(0);
      return;
    }
    const started = Date.now();
    const id = window.setInterval(() => {
      setElapsedSec(Math.floor((Date.now() - started) / 1000));
    }, 1000);
    return () => window.clearInterval(id);
  }, [running, Boolean(runningRole)]);

  useEffect(() => {
    const onDocClick = (e: MouseEvent) => {
      if (roleMenuRef.current && !roleMenuRef.current.contains(e.target as Node)) {
        setRoleMenuOpen(false);
        setHoveredTeamId(null);
      }
      if (modelMenuRef.current && !modelMenuRef.current.contains(e.target as Node)) {
        setModelMenuOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setRoleMenuOpen(false);
        setHoveredTeamId(null);
        setModelMenuOpen(false);
      }
    };
    document.addEventListener('mousedown', onDocClick);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onDocClick);
      document.removeEventListener('keydown', onKeyDown);
      if (hoverCloseTimerRef.current !== null) {
        window.clearTimeout(hoverCloseTimerRef.current);
      }
    };
  }, []);

  const clearHoverTimer = () => {
    if (hoverCloseTimerRef.current !== null) {
      window.clearTimeout(hoverCloseTimerRef.current);
      hoverCloseTimerRef.current = null;
    }
  };

  const openTeamSubmenu = (teamId: string) => {
    clearHoverTimer();
    setHoveredTeamId(teamId);
  };

  const scheduleClearSubmenu = () => {
    clearHoverTimer();
    hoverCloseTimerRef.current = window.setTimeout(() => {
      setHoveredTeamId(null);
    }, 120);
  };

  const toggleRoleMenu = () => {
    clearHoverTimer();
    setRoleMenuOpen((prev) => {
      const next = !prev;
      if (next) {
        const rect = roleMenuRef.current?.getBoundingClientRect();
        setSubmenuSide(rect && window.innerWidth - rect.right < 276 ? 'left' : 'right');
      }
      setHoveredTeamId(null);
      return next;
    });
  };

  const toggleModelMenu = () => {
    setModelMenuOpen((prev) => {
      const next = !prev;
      if (next) {
        void transport.listProviders().then(setProviders).catch(() => setProviders([]));
      }
      return next;
    });
  };

  useEffect(() => {
    const el = textareaRef.current;
    if (!el) return;
    el.style.height = 'auto';
    el.style.height = `${Math.min(180, Math.max(isEmpty ? 54 : 42, el.scrollHeight))}px`;
  }, [draft, isEmpty]);

  useEffect(() => {
    if (atBottom) {
      bottomRef.current?.scrollIntoView({ behavior: 'smooth' });
    }
  }, [items.length, streamingText, atBottom]);

  // Detect trailing @file mention token (e.g. "Inspect @pkg/agent")
  const atToken = useMemo(() => {
    const match = /(?:^|\s)@([^\s@]*)$/.exec(draft);
    if (!match) return null;
    const query = match[1];
    const start = draft.length - query.length - 1;
    return { query, start };
  }, [draft]);

  useEffect(() => {
    setAcDismissed(false);
  }, [draft]);

  useEffect(() => {
    if (!atToken) {
      setFileMatches([]);
      return;
    }
    let cancelled = false;
    const timer = window.setTimeout(() => {
      void transport
        .listFiles(atToken.query)
        .then((list) => {
          if (!cancelled) setFileMatches(list.slice(0, 8));
        })
        .catch(() => {
          if (!cancelled) setFileMatches([]);
        });
    }, 60);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [atToken?.query]);

  const autocomplete = useMemo<AutocompleteItem[]>(() => {
    if (acDismissed) return [];
    if (atToken && fileMatches.length > 0) {
      return fileMatches.map((filePath) => ({
        insert: `${filePath} `,
        label: `@${filePath}`,
        hint: 'file',
        replaceStart: atToken.start,
      }));
    }
    const trimmed = draft.trimStart();
    if (trimmed.startsWith('/') && !trimmed.includes(' ')) {
      const q = trimmed.toLowerCase();
      return SLASH_OPTIONS.filter(
        (o) => o.label.toLowerCase().startsWith(q) && o.label.toLowerCase() !== q
      );
    }
    if (/^steer\b/i.test(trimmed) && trimmed.split(/\s+/).length <= 2 && !trimmed.endsWith('  ')) {
      const q = trimmed.toLowerCase();
      return teams
        .map((t) => ({
          insert: `steer ${t.id} `,
          label: `steer ${t.id}`,
          hint: `Standing rule for ${t.name}`,
        }))
        .filter((o) => o.label.toLowerCase().startsWith(q) && `${o.label.toLowerCase()} ` !== q);
    }
    if (trimmed.startsWith('*') && !trimmed.includes('\n')) {
      const q = trimmed.slice(1).toLowerCase();
      if (allRoles.some((r) => trimmed.toLowerCase().startsWith(`*${r.name.toLowerCase()} `))) {
        return [];
      }
      return allRoles
        .filter((r) => !q || r.name.toLowerCase().includes(q) || r.id.toLowerCase().includes(q))
        .map((r) => ({
          insert: `*${r.name} `,
          label: `*${r.name}`,
          hint: r.read_only ? 'Read-only' : `${r.tools.length} tools`,
        }));
    }
    return [];
  }, [acDismissed, atToken, fileMatches, draft, allRoles, teams]);

  const applyAutocomplete = (opt: AutocompleteItem) => {
    if (opt.replaceStart !== undefined) {
      setDraft(draft.slice(0, opt.replaceStart) + opt.insert);
    } else {
      setDraft(opt.insert);
    }
    textareaRef.current?.focus();
  };

  useEffect(() => {
    setAcIndex(0);
  }, [autocomplete.length, draft]);

  // Auto-dispatch the next queued message as soon as the active run completes.
  useEffect(() => {
    const wasRunning = prevRunningRef.current;
    prevRunningRef.current = running;
    if (wasRunning && !running && queue.length > 0 && !sending) {
      const [next, ...rest] = queue;
      setQueue(rest);
      setSending(true);
      void onSend(next.text, next.targetRoleId).finally(() => setSending(false));
    }
  }, [running, queue, sending, onSend]);

  const enqueueMessage = (text: string, roleId?: string) => {
    const clean = text.trim();
    if (!clean) return;
    setQueue((prev) => [
      ...prev,
      {
        id: `q_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`,
        text: clean,
        targetRoleId: roleId || undefined,
      },
    ]);
  };

  const steerNow = async (text: string, roleId?: string, queuedItemId?: string) => {
    const clean = text.trim();
    if (!clean || steeringId) return;
    setSteeringId(queuedItemId || '__draft__');
    try {
      await onSteerLive(clean, roleId || undefined);
      if (queuedItemId) {
        setQueue((prev) => prev.filter((q) => q.id !== queuedItemId));
      } else {
        setDraft('');
      }
    } finally {
      setSteeringId(null);
    }
  };

  const submit = async (e?: React.FormEvent, customText?: string, customRole?: string) => {
    e?.preventDefault();
    const text = (customText ?? draft).trim();
    if (!text || sending) return;
    const chosenRole = (customRole !== undefined ? customRole : targetRoleId) || undefined;
    setRoleMenuOpen(false);

    // While a role is working, pause the orchestrator and keep new messages in the queue
    // until the active agent finishes (use Steer to inject directly into the working agent).
    if (running && customText === undefined) {
      enqueueMessage(text, chosenRole);
      setDraft('');
      return;
    }

    setSending(true);
    setAtBottom(true);
    try {
      await onSend(text, chosenRole);
      if (customText === undefined) setDraft('');
    } finally {
      setSending(false);
    }
  };

  const focusWithPrompt = (text: string) => {
    setDraft(text);
    window.setTimeout(() => {
      const el = textareaRef.current;
      if (el) {
        el.focus();
        el.setSelectionRange(el.value.length, el.value.length);
      }
    }, 10);
  };

  const formatTimer = (s: number) => {
    const m = Math.floor(s / 60);
    const rem = s % 60;
    return `${m}:${rem.toString().padStart(2, '0')}`;
  };

  const targetAccent = targetRole ? roleColor(targetRole.id) : undefined;
  const shortModelName = activeModel ? activeModel.split('/').pop() || activeModel : '';

  const composer = (
    <div className="w-full relative space-y-2">
      {/* Live Message Queue Stack with 1-Click "Steer" Button */}
      {queue.length > 0 && (
        <div className="rounded-xl bg-[var(--bg-surface)] border border-[var(--border-subtle)] overflow-hidden animate-in">
          <div className="px-3 py-1.5 border-b border-[var(--border-subtle)] bg-[var(--bg-surface-2)]/45 flex items-center justify-between text-[11px] font-mono text-[var(--text-muted)]">
            <span>
              Queued ({queue.length}) · orchestrator paused until agent finishes, or click Steer
            </span>
            <button
              type="button"
              onClick={() => setQueue([])}
              className="hover:text-[var(--text-primary)] cursor-pointer"
            >
              Clear
            </button>
          </div>
          <div className="divide-y divide-[var(--border-subtle)]/60 max-h-40 overflow-y-auto">
            {queue.map((qItem) => {
              const qRole = qItem.targetRoleId
                ? allRoles.find((r) => r.id === qItem.targetRoleId)
                : undefined;
              const isSteering = steeringId === qItem.id;
              return (
                <div
                  key={qItem.id}
                  className="px-3 py-2 flex items-center justify-between gap-2.5 text-[12.5px]"
                >
                  <div className="min-w-0 flex-1 flex items-center gap-2">
                    {qRole && (
                      <span
                        className="px-1.5 py-0.5 rounded text-[10px] font-mono shrink-0"
                        style={{
                          backgroundColor: roleSoftBg(qRole.id),
                          color: roleColor(qRole.id),
                        }}
                      >
                        {shortRoleName(qRole)}
                      </span>
                    )}
                    <span className="truncate text-[var(--text-primary)]">{qItem.text}</span>
                  </div>

                  <div className="flex items-center gap-1 shrink-0">
                    <button
                      type="button"
                      disabled={isSteering}
                      onClick={() => void steerNow(qItem.text, qItem.targetRoleId, qItem.id)}
                      title="Steer the live running agent with this message immediately"
                      className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-[var(--amber-soft)] hover:bg-[var(--amber)] text-[var(--amber)] hover:text-black text-[11px] font-semibold transition-colors cursor-pointer"
                    >
                      {isSteering ? (
                        <Loader2 className="w-3 h-3 animate-spin" />
                      ) : (
                        <Zap className="w-3 h-3" />
                      )}
                      <span>Steer</span>
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        setDraft(qItem.text);
                        if (qItem.targetRoleId) setTargetRoleId(qItem.targetRoleId);
                        setQueue((prev) => prev.filter((x) => x.id !== qItem.id));
                        textareaRef.current?.focus();
                      }}
                      title="Edit in composer"
                      className="p-1 rounded hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
                    >
                      <Pencil className="w-3 h-3" />
                    </button>
                    <button
                      type="button"
                      onClick={() => setQueue((prev) => prev.filter((x) => x.id !== qItem.id))}
                      title="Remove from queue"
                      className="p-1 rounded hover:bg-[var(--danger-soft)] text-[var(--text-muted)] hover:text-[var(--danger)] cursor-pointer"
                    >
                      <X className="w-3 h-3" />
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      )}

      {autocomplete.length > 0 && (
        <div
          className="absolute bottom-full left-0 right-0 mb-2 rounded-xl bg-[var(--bg-surface)] border border-[var(--border-strong)] overflow-hidden z-30 animate-in"
          style={{ boxShadow: 'var(--shadow-float)' }}
        >
          <div className="p-1.5 space-y-0.5">
            {autocomplete.map((opt, idx) => (
              <button
                key={opt.label}
                type="button"
                onMouseDown={(e) => {
                  e.preventDefault();
                  applyAutocomplete(opt);
                }}
                className={`w-full flex items-center justify-between gap-3 px-3 py-1.5 rounded-lg text-left text-[12.5px] transition-colors cursor-pointer ${
                  idx === acIndex
                    ? 'bg-[var(--bg-active)] text-[var(--text-primary)] font-medium'
                    : 'text-[var(--text-secondary)] hover:bg-[var(--bg-hover)]'
                }`}
              >
                <span className="font-mono text-[var(--text-primary)]">{opt.label}</span>
                <span className="text-[11.5px] text-[var(--text-muted)]">{opt.hint}</span>
              </button>
            ))}
          </div>
        </div>
      )}

      <form
        onSubmit={(e) => void submit(e)}
        className="rounded-xl bg-[var(--bg-surface)] border transition-colors"
        style={{
          borderColor: targetAccent || 'var(--border-strong)',
          boxShadow: 'var(--shadow-card)',
        }}
      >
        {targetRole && (
          <div
            className="px-3.5 py-1.5 border-b border-[var(--border-subtle)] rounded-t-xl flex items-center justify-between gap-2 text-[11.5px] animate-in"
            style={{ backgroundColor: roleSoftBg(targetRole.id) }}
          >
            <span className="inline-flex items-center gap-2 font-medium" style={{ color: targetAccent }}>
              <span className="w-1.5 h-1.5 rounded-full" style={{ backgroundColor: targetAccent }} />
              <span>{targetRole.name}</span>
              {targetRole.read_only && (
                <span className="font-mono text-[10.5px] opacity-75">· read-only</span>
              )}
            </span>
            <button
              type="button"
              onClick={() => {
                setTargetRoleId('');
                if (viewRoleId) onSelectRoleView('');
              }}
              aria-label="Reset to Auto"
              className="p-0.5 rounded opacity-75 hover:opacity-100 transition-opacity cursor-pointer"
              style={{ color: targetAccent }}
            >
              <X className="w-3 h-3" />
            </button>
          </div>
        )}

        <textarea
          ref={textareaRef}
          rows={1}
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (autocomplete.length > 0) {
              if (e.key === 'ArrowDown') {
                e.preventDefault();
                setAcIndex((i) => (i + 1) % autocomplete.length);
                return;
              }
              if (e.key === 'ArrowUp') {
                e.preventDefault();
                setAcIndex((i) => (i - 1 + autocomplete.length) % autocomplete.length);
                return;
              }
              if (e.key === 'Tab' || (e.key === 'Enter' && !e.shiftKey)) {
                e.preventDefault();
                applyAutocomplete(autocomplete[acIndex]);
                return;
              }
              if (e.key === 'Escape') {
                e.preventDefault();
                setAcDismissed(true);
                return;
              }
            }
            if (e.key === 'Enter' && !e.shiftKey) {
              e.preventDefault();
              void submit();
            }
          }}
          placeholder={
            running
              ? 'Queue next message (Enter), or click Steer to guide active agent…'
              : targetRole
                ? `Ask ${targetRole.name}… (@file to reference)`
                : 'Ask anything… (@file, *role, /cmd)'
          }
          className="w-full bg-transparent px-4 pt-3.5 pb-2 text-[14px] text-[var(--text-primary)] placeholder-[var(--text-muted)] resize-none focus:outline-none leading-relaxed"
        />

        {/* Antigravity Composer Footer: + & Model Picker Popover on Left · Agent Mode & Send on Right */}
        <div className="flex items-center justify-between gap-2 px-3 pb-2.5 pt-1">
          <div className="flex items-center gap-1 min-w-0">
            <button
              type="button"
              onClick={() => {
                const next = draft && !draft.endsWith(' ') ? `${draft} @` : `${draft}@`;
                setDraft(next);
                setAcDismissed(false);
                textareaRef.current?.focus();
              }}
              title="Reference a workspace file (@)"
              aria-label="Reference file"
              className="w-7 h-7 rounded-md hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-primary)] flex items-center justify-center transition-colors cursor-pointer shrink-0"
            >
              <Plus className="w-3.5 h-3.5" />
            </button>

            {/* Inline Floating Model Picker Popover (Antigravity Pattern) */}
            <div ref={modelMenuRef} className="relative min-w-0">
              <button
                type="button"
                onClick={toggleModelMenu}
                className="inline-flex items-center gap-1.5 px-2 py-1 rounded-md hover:bg-[var(--bg-hover)] text-[12px] font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)] transition-colors cursor-pointer max-w-[220px]"
              >
                <span className="truncate">
                  {shortModelName || (runtimeReady ? 'Select model' : 'Connect API')}
                </span>
                <ChevronUp className="w-3 h-3 text-[var(--text-muted)] shrink-0" />
              </button>

              {modelMenuOpen && (
                <div
                  className="absolute bottom-full left-0 mb-2 w-72 rounded-xl bg-[var(--bg-surface)] border border-[var(--border-strong)] overflow-hidden z-40 animate-in"
                  style={{ boxShadow: 'var(--shadow-float)' }}
                >
                  <div className="px-3 py-2 border-b border-[var(--border-subtle)] text-[11px] font-medium text-[var(--text-muted)]">
                    Model
                  </div>

                  <div className="max-h-64 overflow-y-auto p-1.5 space-y-2">
                    {providers.length === 0 ? (
                      <div className="px-2.5 py-3 text-[12px] text-[var(--text-muted)]">
                        No models configured yet.
                      </div>
                    ) : (
                      providers.map((p) => (
                        <div key={p.id} className="space-y-0.5">
                          <div className="px-2 py-0.5 text-[10px] font-mono uppercase tracking-[0.06em] text-[var(--text-muted)]">
                            {p.label}
                          </div>
                          {p.models.map((m) => (
                            <button
                              key={`${p.id}-${m.id}`}
                              type="button"
                              disabled={switchingModel}
                              onClick={async () => {
                                setSwitchingModel(true);
                                try {
                                  await transport.useModel(p.id, m.id);
                                  onModelChanged();
                                  setModelMenuOpen(false);
                                } finally {
                                  setSwitchingModel(false);
                                }
                              }}
                              className={`w-full flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-lg text-[12px] transition-colors cursor-pointer ${
                                m.current
                                  ? 'bg-[var(--bg-active)] text-[var(--text-primary)] font-medium'
                                  : 'text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'
                              }`}
                            >
                              <span className="truncate font-mono text-[11.5px]">{m.id}</span>
                              {m.current && (
                                <Check className="w-3.5 h-3.5 text-[var(--accent)] shrink-0" />
                              )}
                            </button>
                          ))}
                        </div>
                      ))
                    )}
                  </div>

                  <div className="border-t border-[var(--border-subtle)] p-1.5 space-y-0.5">
                    <button
                      type="button"
                      onClick={() => {
                        setModelMenuOpen(false);
                        onOpenUsagePane();
                      }}
                      className="w-full flex items-center justify-between px-2.5 py-1.5 rounded-lg text-[12px] text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
                    >
                      <span className="inline-flex items-center gap-2">
                        <Gauge className="w-3.5 h-3.5 text-[var(--text-muted)]" />
                        <span>View Usage</span>
                      </span>
                      <ChevronRight className="w-3.5 h-3.5 text-[var(--text-muted)]" />
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        setModelMenuOpen(false);
                        onOpenSettings();
                      }}
                      className="w-full flex items-center justify-between px-2.5 py-1.5 rounded-lg text-[12px] text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
                    >
                      <span className="inline-flex items-center gap-2">
                        <Settings className="w-3.5 h-3.5 text-[var(--text-muted)]" />
                        <span>Manage Models &amp; APIs</span>
                      </span>
                      <ChevronRight className="w-3.5 h-3.5 text-[var(--text-muted)]" />
                    </button>
                  </div>
                </div>
              )}
            </div>
          </div>

          <div className="flex items-center gap-1.5 shrink-0">
            {/* Agent Routing Mode Picker — Grouped by Team with Hover Side Submenu */}
            <div ref={roleMenuRef} className="relative">
              <button
                type="button"
                onClick={toggleRoleMenu}
                className="inline-flex items-center gap-1.5 px-2 py-1 rounded-md hover:bg-[var(--bg-hover)] text-[12px] font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)] transition-colors cursor-pointer"
              >
                <Shield
                  className="w-3 h-3 shrink-0"
                  style={{ color: roleColor(targetRole?.id) }}
                />
                <span className="max-w-[140px] truncate">
                  {targetRole ? shortRoleName(targetRole) : 'Auto'}
                </span>
                <ChevronUp className="w-3 h-3 text-[var(--text-muted)]" />
              </button>

              {roleMenuOpen && (
                <div
                  onMouseLeave={scheduleClearSubmenu}
                  className="absolute bottom-full right-0 mb-2 w-60 rounded-xl bg-[var(--bg-surface)] border border-[var(--border-strong)] p-1.5 space-y-0.5 z-40 animate-in"
                  style={{ boxShadow: 'var(--shadow-float)' }}
                >
                  <div onMouseEnter={() => { clearHoverTimer(); setHoveredTeamId(null); }}>
                    <AgentOption
                      label="Auto"
                      sub="Orchestrator picks the best agent"
                      color="var(--emerald)"
                      selected={targetRoleId === ''}
                      onClick={() => {
                        setTargetRoleId('');
                        setRoleMenuOpen(false);
                        setHoveredTeamId(null);
                      }}
                    />
                  </div>

                  {visibleTeams.length > 0 && (
                    <>
                      <div className="h-px bg-[var(--border-subtle)] my-1" />
                      <div className="px-2.5 pt-1 pb-0.5 text-[10px] font-semibold uppercase tracking-wider text-[var(--text-muted)]">
                        Teams
                      </div>
                    </>
                  )}

                  {visibleTeams.map((team, idx) => {
                    const isHovered = hoveredTeamId === team.id;
                    const selectedInTeam = team.roles.find((r) => r.id === targetRoleId);
                    const leadColor = roleColor(team.default_lead || team.roles[0]?.id);
                    const alignTop = idx < Math.ceil(visibleTeams.length / 2);

                    return (
                      <div
                        key={team.id}
                        className="relative"
                        onMouseEnter={() => openTeamSubmenu(team.id)}
                      >
                        <button
                          type="button"
                          onClick={() =>
                            setHoveredTeamId((cur) => (cur === team.id ? null : team.id))
                          }
                          className={`w-full flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-lg text-left transition-colors cursor-pointer ${
                            isHovered || selectedInTeam
                              ? 'bg-[var(--bg-active)] text-[var(--text-primary)]'
                              : 'text-[var(--text-primary)] hover:bg-[var(--bg-hover)]'
                          }`}
                        >
                          <div className="flex items-center gap-2.5 min-w-0">
                            <span
                              className="w-2 h-2 rounded-full shrink-0"
                              style={{
                                backgroundColor: selectedInTeam
                                  ? roleColor(selectedInTeam.id)
                                  : leadColor,
                              }}
                            />
                            <div className="min-w-0">
                              <div className="text-[12.5px] font-medium truncate">
                                {team.name}
                              </div>
                              <div className="text-[11px] text-[var(--text-muted)] truncate">
                                {selectedInTeam
                                  ? `${team.roles.length} agents · ${selectedInTeam.name}`
                                  : `${team.roles.length} ${team.roles.length === 1 ? 'agent' : 'agents'}`}
                              </div>
                            </div>
                          </div>
                          {submenuSide === 'left' ? (
                            <ChevronLeft
                              className={`w-3.5 h-3.5 shrink-0 transition-colors ${
                                isHovered
                                  ? 'text-[var(--text-primary)]'
                                  : 'text-[var(--text-muted)]'
                              }`}
                            />
                          ) : (
                            <ChevronRight
                              className={`w-3.5 h-3.5 shrink-0 transition-colors ${
                                isHovered
                                  ? 'text-[var(--text-primary)]'
                                  : 'text-[var(--text-muted)]'
                              }`}
                            />
                          )}
                        </button>

                        {/* Side popup with roles in this team (padding acts as seamless hover bridge) */}
                        {isHovered && (
                          <div
                            onMouseEnter={() => openTeamSubmenu(team.id)}
                            className={`absolute z-50 ${
                              submenuSide === 'right'
                                ? 'left-full pl-1.5'
                                : 'right-full pr-1.5'
                            } ${alignTop ? 'top-[-6px]' : 'bottom-[-6px]'}`}
                          >
                            <div
                              className="w-64 rounded-xl bg-[var(--bg-surface)] border border-[var(--border-strong)] p-1.5 space-y-0.5 animate-in"
                              style={{ boxShadow: 'var(--shadow-float)' }}
                            >
                              <div className="flex items-center justify-between px-2.5 pt-1 pb-1 border-b border-[var(--border-subtle)] mb-1">
                                <span className="text-[10.5px] font-semibold uppercase tracking-wider text-[var(--text-muted)] truncate">
                                  {team.name}
                                </span>
                                <span className="text-[10px] font-mono text-[var(--text-muted)] shrink-0">
                                  {team.roles.length}
                                </span>
                              </div>
                              {team.roles.map((r) => (
                                <AgentOption
                                  key={r.id}
                                  label={r.name}
                                  sub={
                                    r.read_only
                                      ? `Read-only · ${r.tools.length} tools`
                                      : `${r.tools.length} tools`
                                  }
                                  badge={r.id === team.default_lead ? 'Lead' : undefined}
                                  color={roleColor(r.id)}
                                  readOnly={r.read_only}
                                  selected={targetRoleId === r.id}
                                  onClick={() => {
                                    setTargetRoleId(r.id);
                                    setRoleMenuOpen(false);
                                    setHoveredTeamId(null);
                                  }}
                                />
                              ))}
                            </div>
                          </div>
                        )}
                      </div>
                    );
                  })}
                </div>
              )}
            </div>

            {running && (
              <>
                {draft.trim() && (
                  <button
                    type="button"
                    disabled={steeringId !== null}
                    onClick={() => void steerNow(draft, targetRoleId)}
                    title="Send this directly to the currently working agent"
                    className="inline-flex items-center gap-1 h-7 px-2.5 rounded-full bg-[var(--amber-soft)] hover:bg-[var(--amber)] text-[var(--amber)] hover:text-black text-[11.5px] font-semibold transition-colors cursor-pointer"
                  >
                    {steeringId === '__draft__' ? (
                      <Loader2 className="w-3 h-3 animate-spin" />
                    ) : (
                      <Zap className="w-3 h-3" />
                    )}
                    <span>Steer</span>
                  </button>
                )}

                <button
                  type="button"
                  onClick={() => void onCancel()}
                  aria-label="Stop"
                  title="Stop active run"
                  className="inline-flex items-center gap-1 h-7 px-2 rounded-full bg-[var(--danger-soft)] hover:bg-[var(--danger)] text-[var(--danger)] hover:text-white text-[11.5px] font-medium transition-colors cursor-pointer"
                >
                  <Square className="w-2.5 h-2.5 fill-current" />
                  <span>Stop</span>
                </button>
              </>
            )}

            <button
              type="submit"
              disabled={!draft.trim() || sending}
              aria-label={running ? 'Add to queue' : 'Send'}
              title={
                running
                  ? 'Queue message until active agent finishes (Enter)'
                  : 'Send (Enter)'
              }
              className={`${
                running
                  ? 'h-7 px-2.5 rounded-full gap-1 text-[11.5px] font-medium'
                  : 'w-7 h-7 rounded-full'
              } bg-[var(--accent)] hover:bg-[var(--accent-hover)] disabled:opacity-25 text-[var(--accent-fg)] inline-flex items-center justify-center transition-all active:scale-95 cursor-pointer`}
            >
              {sending ? (
                <Loader2 className="w-3.5 h-3.5 animate-spin" />
              ) : running ? (
                <>
                  <Plus className="w-3 h-3" />
                  <span>Queue</span>
                </>
              ) : (
                <ArrowRight className="w-3.5 h-3.5 stroke-[2.25]" />
              )}
            </button>
          </div>
        </div>
      </form>
    </div>
  );

  const lastSegment = segments[segments.length - 1];
  const prevSegment = segments.length >= 2 ? segments[segments.length - 2] : undefined;
  const lastReply =
    !running && lastSegment?.kind === 'single' && lastSegment.item.kind === 'assistant'
      ? lastSegment.item
      : null;
  const handoffs = useMemo(
    () => getSituationalHandoffs(lastReply, prevSegment, allRoles),
    [lastReply, prevSegment, allRoles]
  );

  return (
    <div className="flex-1 flex flex-col min-w-0 min-h-0 w-full bg-[var(--bg-canvas)] relative">
      {/* 04: CONTENT */}
      {isEmpty ? (
        /* ===============================================================
           SERENE NEW THREAD CANVAS — Zero Noise, Zero Dashboard Bloat
           =============================================================== */
        <div className="flex-1 flex flex-col items-center justify-center px-6 pb-16 overflow-y-auto">
          <div className="w-full max-w-[640px] flex flex-col items-center space-y-5 animate-in">
            <div className="flex flex-col items-center space-y-2.5 text-center">
              <MobiusMascot className="w-11 h-11" interactive />
              <h1 className="font-display text-[22px] font-semibold text-[var(--text-primary)]">
                {activeRole ? activeRole.name : folderName}
              </h1>
            </div>

            {composer}

            {/* Single quiet contextual bar — Connect key or Antigravity inline diff summary */}
            {!runtimeReady ? (
              <button
                type="button"
                onClick={onOpenSettings}
                className="inline-flex items-center gap-1.5 text-[12.5px] font-medium text-[var(--accent)] hover:underline cursor-pointer"
              >
                <span>Connect an API key to start</span>
                <ArrowRight className="w-3.5 h-3.5" />
              </button>
            ) : gitDirty > 0 ? (
              <div className="w-full flex items-center justify-between gap-3 px-3.5 py-2 rounded-lg bg-[var(--bg-surface)]/80 border border-[var(--border-subtle)] text-[12px]">
                <button
                  type="button"
                  onClick={onOpenChangesPane}
                  className="inline-flex items-center gap-2 text-[var(--text-secondary)] hover:text-[var(--text-primary)] transition-colors cursor-pointer min-w-0"
                >
                  <span>
                    {gitDirty} {gitDirty === 1 ? 'file' : 'files'} changed
                  </span>
                  <span className="font-mono text-[11.5px] tabular-nums">
                    {gitTotals.adds > 0 && (
                      <span className="text-[var(--emerald)]">+{gitTotals.adds}</span>
                    )}
                    {gitTotals.dels > 0 && (
                      <span className="text-[var(--danger)] ml-1.5">-{gitTotals.dels}</span>
                    )}
                  </span>
                  <ChevronRight className="w-3.5 h-3.5 text-[var(--text-muted)]" />
                </button>

                <button
                  type="button"
                  onClick={onReviewChanges}
                  className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md bg-[var(--bg-surface-2)] hover:bg-[var(--bg-hover)] border border-[var(--border-subtle)] text-[11.5px] font-medium text-[var(--text-primary)] transition-colors cursor-pointer shrink-0"
                >
                  <ShieldCheck className="w-3 h-3 text-[var(--violet)]" />
                  <span>Review</span>
                </button>
              </div>
            ) : null}
          </div>
        </div>
      ) : (
        /* ===============================================================
           ACTIVE CONVERSATION STREAM
           =============================================================== */
        <>
          <div
            ref={scrollRef}
            onScroll={() => {
              const el = scrollRef.current;
              if (!el) return;
              setAtBottom(el.scrollHeight - el.scrollTop - el.clientHeight < 90);
            }}
            className="flex-1 overflow-y-auto px-6 py-7"
          >
            <div className="w-full max-w-[760px] mx-auto space-y-7">
              {segments.map((seg, idx) =>
                seg.kind === 'steps' ? (
                  <StepsDisclosure
                    key={seg.id}
                    items={seg.items}
                    defaultOpen={running && idx === segments.length - 1}
                    onOpenArtifact={onOpenArtifact}
                  />
                ) : (
                  <MessageRow
                    key={seg.item.id}
                    item={seg.item}
                    onReusePrompt={(text) => focusWithPrompt(text)}
                    onOpenArtifact={onOpenArtifact}
                  />
                )
              )}

              {handoffs.length > 0 && (
                <div className="flex flex-wrap items-center gap-2 pt-1 pl-9">
                  {handoffs.map((h) => {
                    const color = roleColor(h.roleId);
                    const soft = roleSoftBg(h.roleId);
                    const isReview =
                      h.roleId === 'code_review' ||
                      h.roleId === 'security_auditor' ||
                      h.roleId === 'accessibility_auditor';
                    return (
                      <button
                        key={h.roleId}
                        type="button"
                        onClick={() => void submit(undefined, h.prompt, h.roleId)}
                        style={{ backgroundColor: soft, color }}
                        className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md text-[12px] font-medium hover:opacity-85 transition-opacity cursor-pointer"
                      >
                        {isReview ? (
                          <ShieldCheck className="w-3.5 h-3.5" />
                        ) : (
                          <Terminal className="w-3.5 h-3.5" />
                        )}
                        <span>{h.label}</span>
                        <ArrowRight className="w-3 h-3" />
                      </button>
                    );
                  })}
                </div>
              )}

              {(running || runningRoles.length > 0) && !streamingText && (
                <div className="inline-flex items-center gap-2 text-[12.5px] text-[var(--text-secondary)] animate-in">
                  <Loader2 className="w-3.5 h-3.5 animate-spin text-[var(--accent)] shrink-0" />
                  <span>
                    {runningRoles.length > 1
                      ? `${runningRoles.map((r) => r.name).join(' · ')} working in parallel…`
                      : runningRole
                        ? `${runningRole.name}${runningRole.activity ? ` · ${runningRole.activity}` : '…'}`
                        : 'Thinking…'}
                  </span>
                  {elapsedSec > 0 && (
                    <span className="font-mono text-[11px] text-[var(--text-muted)] tabular-nums">
                      {formatTimer(elapsedSec)}
                    </span>
                  )}
                </div>
              )}

              {streamingText && (
                <div className="flex items-start gap-3.5 animate-in">
                  <div
                    className="w-6 h-6 rounded-md flex items-center justify-center text-[10px] font-mono font-bold shrink-0 mt-0.5"
                    style={{
                      backgroundColor: roleSoftBg(runningRole?.id || activeRole?.id),
                      color: roleColor(runningRole?.id || activeRole?.id),
                    }}
                  >
                    {roleInitials(runningRole?.name || activeRole?.name || 'Mobius')}
                  </div>
                  <div className="flex-1 min-w-0 space-y-2">
                    <div
                      className="text-[12.5px] font-semibold"
                      style={{ color: roleColor(runningRole?.id || activeRole?.id) }}
                    >
                      {runningRole?.name || activeRole?.name || 'Mobius'}
                    </div>
                    <MarkdownContent text={streamingText} onOpenArtifact={onOpenArtifact} />
                  </div>
                </div>
              )}

              <div ref={bottomRef} className="h-2" />
            </div>
          </div>

          {!atBottom && (
            <button
              type="button"
              onClick={() => {
                setAtBottom(true);
                bottomRef.current?.scrollIntoView({ behavior: 'smooth' });
              }}
              aria-label="Scroll to latest"
              className="absolute bottom-28 left-1/2 -translate-x-1/2 z-20 p-2 rounded-full bg-[var(--bg-surface)] border border-[var(--border-strong)] text-[var(--text-primary)] cursor-pointer"
              style={{ boxShadow: 'var(--shadow-float)' }}
            >
              <ArrowDown className="w-4 h-4" />
            </button>
          )}

          <div className="shrink-0 px-6 pb-4 pt-2 bg-[var(--bg-canvas)]/92 backdrop-blur-md">
            <div className="w-full max-w-[760px] mx-auto space-y-2">
              {gitDirty > 0 && (
                <div className="flex items-center justify-between gap-3 px-3.5 py-1.5 rounded-lg bg-[var(--bg-surface)]/80 border border-[var(--border-subtle)] text-[12px]">
                  <button
                    type="button"
                    onClick={onOpenChangesPane}
                    className="inline-flex items-center gap-2 text-[var(--text-secondary)] hover:text-[var(--text-primary)] transition-colors cursor-pointer min-w-0"
                  >
                    <span>
                      {gitDirty} {gitDirty === 1 ? 'file' : 'files'} changed
                    </span>
                    <span className="font-mono text-[11.5px] tabular-nums">
                      {gitTotals.adds > 0 && (
                        <span className="text-[var(--emerald)]">+{gitTotals.adds}</span>
                      )}
                      {gitTotals.dels > 0 && (
                        <span className="text-[var(--danger)] ml-1.5">-{gitTotals.dels}</span>
                      )}
                    </span>
                    <ChevronRight className="w-3.5 h-3.5 text-[var(--text-muted)]" />
                  </button>

                  <button
                    type="button"
                    onClick={onReviewChanges}
                    className="inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-md bg-[var(--bg-surface-2)] hover:bg-[var(--bg-hover)] border border-[var(--border-subtle)] text-[11.5px] font-medium text-[var(--text-primary)] transition-colors cursor-pointer shrink-0"
                  >
                    <ShieldCheck className="w-3 h-3 text-[var(--violet)]" />
                    <span>Review</span>
                  </button>
                </div>
              )}
              {composer}
            </div>
          </div>
        </>
      )}
    </div>
  );
};

const AgentOption: React.FC<{
  label: string;
  sub: string;
  badge?: string;
  color: string;
  readOnly?: boolean;
  selected: boolean;
  onClick: () => void;
}> = ({ label, sub, badge, color, readOnly, selected, onClick }) => (
  <button
    type="button"
    onClick={onClick}
    className={`w-full flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-lg text-left transition-colors cursor-pointer ${
      selected
        ? 'bg-[var(--bg-active)] text-[var(--text-primary)]'
        : 'text-[var(--text-primary)] hover:bg-[var(--bg-hover)]'
    }`}
  >
    <div className="flex items-center gap-2.5 min-w-0">
      <span className="w-2 h-2 rounded-full shrink-0" style={{ backgroundColor: color }} />
      <div className="min-w-0">
        <div className="text-[12.5px] font-medium flex items-center gap-1.5 truncate">
          <span className="truncate">{label}</span>
          {badge && (
            <span className="px-1.5 py-[1px] rounded text-[9.5px] font-medium uppercase tracking-wide bg-[var(--bg-surface-2)] text-[var(--text-muted)] border border-[var(--border-subtle)] shrink-0">
              {badge}
            </span>
          )}
          {readOnly && <Lock className="w-2.5 h-2.5 text-[var(--text-muted)] shrink-0" />}
        </div>
        <div className="text-[11px] text-[var(--text-muted)] truncate">{sub}</div>
      </div>
    </div>
    {selected && <Check className="w-3.5 h-3.5 text-[var(--accent)] shrink-0" />}
  </button>
);

const StepsDisclosure: React.FC<{
  items: TimelineItem[];
  defaultOpen?: boolean;
  onOpenArtifact: (ref: string) => void;
}> = ({ items, defaultOpen = false, onOpenArtifact }) => {
  const [open, setOpen] = useState(defaultOpen);
  const tools = items.filter((i) => i.kind === 'tool');
  const sensors = items.filter((i) => i.kind === 'sensor');
  const routing = items.find((i) => i.kind === 'routing');
  const artifacts = Array.from(new Set(items.flatMap((i) => i.text.match(ARTIFACT_REF_RE) ?? [])));

  useEffect(() => {
    if (defaultOpen) setOpen(true);
  }, [defaultOpen]);

  const summary =
    tools.length > 0
      ? `${items[items.length - 1]?.speaker || 'Mobius'} · ${tools.length} ${tools.length === 1 ? 'step' : 'steps'}`
      : routing?.text || `${items.length} updates`;

  return (
    <div className="pl-8 space-y-2">
      <div className="rounded-lg bg-[var(--bg-surface-2)]/70 border border-[var(--border-subtle)] overflow-hidden">
        <button
          type="button"
          onClick={() => setOpen((v) => !v)}
          className="w-full flex items-center justify-between gap-3 px-3 py-1.5 text-[12px] text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
        >
          <span className="inline-flex items-center gap-2 min-w-0">
            {open ? (
              <ChevronDown className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />
            ) : (
              <ChevronRight className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />
            )}
            <span className="truncate font-mono text-[11.5px]">{summary}</span>
          </span>

          {sensors.length > 0 &&
            (() => {
              const failed = sensors.some((s) => isSensorFailed(s.text));
              return (
                <span
                  className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10.5px] font-mono shrink-0 ${
                    failed
                      ? 'bg-[var(--danger-soft)] text-[var(--danger)]'
                      : 'bg-[var(--emerald-soft)] text-[var(--emerald)]'
                  }`}
                >
                  {failed ? (
                    <>
                      <AlertCircle className="w-3 h-3" />
                      <span>check failed</span>
                    </>
                  ) : (
                    <>
                      <CheckCircle2 className="w-3 h-3" />
                      <span>verified</span>
                    </>
                  )}
                </span>
              );
            })()}
        </button>

        {open && (
          <div className="border-t border-[var(--border-subtle)] px-3 py-2 space-y-1.5 text-[12px] bg-[var(--bg-code)] animate-in">
            {items.map((it) => (
              <div key={it.id} className="flex items-start gap-2 font-mono">
                {it.kind === 'tool' ? (
                  <>
                    <span className="mt-0.5">{toolIcon(it.tool_name, 'w-3 h-3')}</span>
                    <div className="min-w-0 break-all">
                      <span className="font-medium text-[var(--text-primary)]">{it.tool_name}</span>{' '}
                      <span className="text-[var(--text-muted)]">
                        {it.tool_args
                          ? formatToolArgs(it.tool_args)
                          : (it.text.split('\n')[0] || '').slice(0, 140)}
                      </span>
                    </div>
                  </>
                ) : it.kind === 'sensor' ? (
                  isSensorFailed(it.text) ? (
                    <>
                      <AlertCircle className="w-3 h-3 text-[var(--danger)] shrink-0 mt-0.5" />
                      <div className="text-[var(--danger)] whitespace-pre-wrap">{it.text}</div>
                    </>
                  ) : (
                    <>
                      <CheckCircle2 className="w-3 h-3 text-[var(--emerald)] shrink-0 mt-0.5" />
                      <div className="text-[var(--emerald)]">{it.text}</div>
                    </>
                  )
                ) : (
                  <div className="text-[var(--text-secondary)]">{it.text}</div>
                )}
              </div>
            ))}
          </div>
        )}
      </div>

      {artifacts.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {artifacts.map((ref) => (
            <button
              key={ref}
              type="button"
              onClick={() => onOpenArtifact(ref)}
              className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md bg-[var(--accent-soft)] border border-[var(--accent-border)] text-[var(--accent)] text-[11.5px] font-mono font-medium hover:opacity-85 transition-opacity cursor-pointer"
            >
              <Box className="w-3 h-3" />
              <span>{ref}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
};

const MessageRow: React.FC<{
  item: TimelineItem;
  onReusePrompt: (text: string) => void;
  onOpenArtifact: (ref: string) => void;
}> = ({ item, onReusePrompt, onOpenArtifact }) => {
  const [copied, setCopied] = useState(false);

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(item.text);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      // ignore
    }
  };

  if (item.kind === 'error') {
    return (
      <div className="flex items-start gap-2.5 px-4 py-3 rounded-lg bg-[var(--danger-soft)] border border-[var(--danger)]/30 text-[13px] text-[var(--danger)]">
        <AlertCircle className="w-4 h-4 shrink-0 mt-0.5" />
        <div className="whitespace-pre-wrap break-words">{item.text}</div>
      </div>
    );
  }

  if (item.kind === 'user') {
    return (
      <div className="group relative rounded-xl px-4.5 py-3.5 bg-[var(--bg-surface)] border border-[var(--border-strong)]/70">
        <div className="text-[14.5px] leading-[1.68] text-[var(--text-strong)] whitespace-pre-wrap break-words pr-16">
          {item.text}
        </div>
        <div className="opacity-0 group-hover:opacity-100 focus-within:opacity-100 absolute top-2.5 right-2.5 flex items-center gap-0.5 transition-opacity bg-[var(--bg-surface)] rounded-md">
          <button
            type="button"
            onClick={() => onReusePrompt(item.text)}
            title="Reuse in composer"
            aria-label="Reuse prompt"
            className="p-1 rounded text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] cursor-pointer"
          >
            <RotateCcw className="w-3 h-3" />
          </button>
          <button
            type="button"
            onClick={() => void copy()}
            title="Copy"
            aria-label="Copy prompt"
            className="p-1 rounded text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] cursor-pointer"
          >
            {copied ? (
              <Check className="w-3 h-3 text-[var(--emerald)]" />
            ) : (
              <Copy className="w-3 h-3" />
            )}
          </button>
        </div>
      </div>
    );
  }

  const color = roleColor(item.role_id || item.speaker);
  const soft = roleSoftBg(item.role_id || item.speaker);

  return (
    <div className="group flex items-start gap-3.5">
      <div
        className="w-6 h-6 rounded-md flex items-center justify-center text-[10px] font-mono font-bold shrink-0 mt-0.5"
        style={{ backgroundColor: soft, color }}
      >
        {roleInitials(item.speaker || 'Mobius')}
      </div>

      <div className="flex-1 min-w-0 space-y-2">
        <div className="flex items-center justify-between gap-2">
          <span className="text-[12.5px] font-semibold capitalize" style={{ color }}>
            {item.speaker || 'Mobius'}
          </span>

          <button
            type="button"
            onClick={() => void copy()}
            className="opacity-0 group-hover:opacity-100 focus:opacity-100 inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[11px] text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] transition-all cursor-pointer"
          >
            {copied ? (
              <>
                <Check className="w-3 h-3 text-[var(--emerald)]" />
                <span className="text-[var(--emerald)]">Copied</span>
              </>
            ) : (
              <>
                <Copy className="w-3 h-3" />
                <span>Copy</span>
              </>
            )}
          </button>
        </div>

        <MarkdownContent text={item.text} onOpenArtifact={onOpenArtifact} />
      </div>
    </div>
  );
};
