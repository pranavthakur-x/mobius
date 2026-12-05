import type {
  AddModelInput,
  AgentLimits,
  Automation,
  AutomationInput,
  ChatItem,
  ConnectionInput,
  CustomizationsState,
  CustomRule,
  DirEntry,
  GitCommit,
  GitCommitDetail,
  ProjectFolder,
  PromptInput,
  ProviderInfo,
  RoleInput,
  RuleInput,
  SavedAPI,
  SavedPrompt,
  SearchMatch,
  SendMessageRequest,
  SensorInput,
  Snapshot,
  SteerTeamRequest,
  TeamInput,
  TerminalResult,
  TerminalSession,
  TimelineSnapshot,
  WorkbenchEvent,
  WorkspaceSensor,
} from '../types/workbench';

interface WailsAppBindings {
  Snapshot(): Promise<Snapshot>;
  Timeline(chatID: string, viewRoleID: string): Promise<TimelineSnapshot>;
  SendMessage(req: SendMessageRequest): Promise<void>;
  CancelRun(chatID: string): Promise<void>;
  SteerTeam(req: SteerTeamRequest): Promise<void>;
  NewChat(): Promise<ChatItem>;
  NewChatInProject(projectDir: string): Promise<ChatItem>;
  SwitchChat(chatID: string): Promise<void>;
  DeleteChat(chatID: string): Promise<ChatItem>;
  SetWorkDir(dir: string): Promise<string>;
  AddProject(dir: string): Promise<ProjectFolder>;
  RemoveProject(dir: string): Promise<void>;
  PickWorkDir(): Promise<string>;
  ReloadRoles(chatID: string): Promise<void>;
  SaveRole(inData: RoleInput): Promise<void>;
  DeleteRole(roleID: string): Promise<void>;
  SaveTeam(inData: TeamInput): Promise<void>;
  DeleteTeam(teamID: string): Promise<void>;
  GetCustomizations(): Promise<CustomizationsState>;
  SaveRule(inData: RuleInput): Promise<CustomRule>;
  DeleteRule(id: string): Promise<void>;
  SavePrompt(inData: PromptInput): Promise<SavedPrompt>;
  DeletePrompt(id: string): Promise<void>;
  SaveSensor(inData: SensorInput): Promise<WorkspaceSensor>;
  DeleteSensor(id: string): Promise<void>;
  DetectWorkspaceSensors(): Promise<WorkspaceSensor[]>;
  SaveGuardrails(maxSteps: number, timeoutSeconds: number): Promise<AgentLimits>;
  ReadArtifact(ref: string): Promise<string>;
  GitDiff(file: string): Promise<string>;
  GitLog(limit: number): Promise<GitCommit[]>;
  GitCommitDetail(hash: string, file: string): Promise<GitCommitDetail>;
  GitStage(file: string): Promise<void>;
  GitUnstage(file: string): Promise<void>;
  GitDiscard(file: string): Promise<void>;
  ListFiles(query: string): Promise<string[]>;
  ReadFile(relPath: string): Promise<string>;
  WriteFile(relPath: string, content: string): Promise<void>;
  SearchFiles(query: string, caseSensitive: boolean, useRegex: boolean, limit: number): Promise<SearchMatch[]>;
  ListDir(relPath: string): Promise<DirEntry[]>;
  CreateDir(relPath: string): Promise<void>;
  RenamePath(oldRel: string, newRel: string): Promise<void>;
  DeletePath(relPath: string): Promise<void>;
  RunCommand(command: string): Promise<TerminalResult>;
  ListTerminals(): Promise<TerminalSession[]>;
  CreateTerminal(cols: number, rows: number): Promise<TerminalSession>;
  TerminalBuffer(termID: string): Promise<string>;
  WriteTerminal(termID: string, data: string): Promise<void>;
  ResizeTerminal(termID: string, cols: number, rows: number): Promise<void>;
  CloseTerminal(termID: string): Promise<void>;
  ListAutomations(): Promise<Automation[]>;
  SaveAutomation(inData: AutomationInput): Promise<Automation>;
  DeleteAutomation(id: string): Promise<void>;
  RunAutomation(id: string): Promise<string>;
  ListProviders(): Promise<ProviderInfo[]>;
  UseModel(providerID: string, model: string): Promise<void>;
  AddProviderModel(input: AddModelInput): Promise<void>;
  ListAPIs(): Promise<SavedAPI[]>;
  UseAPI(id: string): Promise<void>;
  SaveConnection(inData: ConnectionInput): Promise<void>;
}

interface WailsRuntime {
  EventsOn(eventName: string, callback: (data: WorkbenchEvent) => void): () => void;
}

declare global {
  interface Window {
    go?: {
      main?: {
        App?: WailsAppBindings;
      };
    };
    runtime?: WailsRuntime;
  }
}

export function isWailsDesktop(): boolean {
  return Boolean(window.go?.main?.App);
}

function wailsApp(): WailsAppBindings | undefined {
  return window.go?.main?.App;
}

async function apiJSON<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    headers: { 'Content-Type': 'application/json', ...(init?.headers ?? {}) },
    ...init,
  });
  const text = await res.text();
  const data = text ? JSON.parse(text) : undefined;
  if (!res.ok) {
    throw new Error(
      (data as { error?: string } | undefined)?.error ?? `Request failed (${res.status})`
    );
  }
  return data as T;
}

export const transport = {
  async snapshot(): Promise<Snapshot> {
    const app = wailsApp();
    if (app) return app.Snapshot();
    return apiJSON<Snapshot>('/api/snapshot');
  },

  async timeline(chatID: string, viewRoleID: string): Promise<TimelineSnapshot> {
    const app = wailsApp();
    if (app) return app.Timeline(chatID, viewRoleID);
    const params = new URLSearchParams({ chat_id: chatID, role_id: viewRoleID });
    return apiJSON<TimelineSnapshot>(`/api/timeline?${params.toString()}`);
  },

  async sendMessage(req: SendMessageRequest): Promise<void> {
    const app = wailsApp();
    if (app) return app.SendMessage(req);
    await apiJSON('/api/messages', { method: 'POST', body: JSON.stringify(req) });
  },

  async cancelRun(chatID: string): Promise<void> {
    const app = wailsApp();
    if (app) return app.CancelRun(chatID);
    await apiJSON(`/api/chats/${encodeURIComponent(chatID)}/cancel`, { method: 'POST' });
  },

  async steerTeam(req: SteerTeamRequest): Promise<void> {
    const app = wailsApp();
    if (app) return app.SteerTeam(req);
    await apiJSON('/api/steer', { method: 'POST', body: JSON.stringify(req) });
  },

  async newChat(workDir?: string): Promise<ChatItem> {
    const app = wailsApp();
    if (app) {
      if (workDir) return app.NewChatInProject(workDir);
      return app.NewChat();
    }
    return apiJSON<ChatItem>('/api/chats', {
      method: 'POST',
      body: JSON.stringify(workDir ? { work_dir: workDir } : {}),
    });
  },

  async switchChat(chatID: string): Promise<void> {
    const app = wailsApp();
    if (app) return app.SwitchChat(chatID);
    await apiJSON(`/api/chats/${encodeURIComponent(chatID)}/switch`, { method: 'POST' });
  },

  async deleteChat(chatID: string): Promise<ChatItem> {
    const app = wailsApp();
    if (app) return app.DeleteChat(chatID);
    return apiJSON<ChatItem>(`/api/chats/${encodeURIComponent(chatID)}`, { method: 'DELETE' });
  },

  async setWorkDir(path: string): Promise<string> {
    const app = wailsApp();
    if (app) return app.SetWorkDir(path);
    const res = await apiJSON<{ work_dir: string }>('/api/workdir', {
      method: 'POST',
      body: JSON.stringify({ path }),
    });
    return res.work_dir;
  },

  async addProject(path: string): Promise<ProjectFolder> {
    const app = wailsApp();
    if (app) return app.AddProject(path);
    return apiJSON<ProjectFolder>('/api/projects', {
      method: 'POST',
      body: JSON.stringify({ path }),
    });
  },

  async removeProject(path: string): Promise<void> {
    const app = wailsApp();
    if (app) return app.RemoveProject(path);
    await apiJSON('/api/projects', { method: 'DELETE', body: JSON.stringify({ path }) });
  },

  async pickWorkDir(): Promise<string | null> {
    const app = wailsApp();
    if (app) {
      const picked = await app.PickWorkDir();
      return picked || null;
    }
    return null;
  },

  async reloadRoles(chatID: string): Promise<void> {
    const app = wailsApp();
    if (app) return app.ReloadRoles(chatID);
    await apiJSON('/api/roles/reload', {
      method: 'POST',
      body: JSON.stringify({ chat_id: chatID }),
    });
  },

  async saveRole(inData: RoleInput): Promise<void> {
    const app = wailsApp();
    if (app) return app.SaveRole(inData);
    await apiJSON('/api/roles', {
      method: 'POST',
      body: JSON.stringify(inData),
    });
  },

  async deleteRole(roleID: string): Promise<void> {
    const app = wailsApp();
    if (app) return app.DeleteRole(roleID);
    await apiJSON(`/api/roles/${encodeURIComponent(roleID)}`, { method: 'DELETE' });
  },

  async saveTeam(inData: TeamInput): Promise<void> {
    const app = wailsApp();
    if (app) return app.SaveTeam(inData);
    await apiJSON('/api/teams', {
      method: 'POST',
      body: JSON.stringify(inData),
    });
  },

  async deleteTeam(teamID: string): Promise<void> {
    const app = wailsApp();
    if (app) return app.DeleteTeam(teamID);
    await apiJSON(`/api/teams/${encodeURIComponent(teamID)}`, { method: 'DELETE' });
  },

  async getCustomizations(): Promise<CustomizationsState> {
    const app = wailsApp();
    if (app) return app.GetCustomizations();
    return apiJSON<CustomizationsState>('/api/customizations');
  },

  async saveRule(inData: RuleInput): Promise<CustomRule> {
    const app = wailsApp();
    if (app) return app.SaveRule(inData);
    return apiJSON<CustomRule>('/api/rules', {
      method: 'POST',
      body: JSON.stringify(inData),
    });
  },

  async deleteRule(id: string): Promise<void> {
    const app = wailsApp();
    if (app) return app.DeleteRule(id);
    await apiJSON(`/api/rules/${encodeURIComponent(id)}`, { method: 'DELETE' });
  },

  async savePrompt(inData: PromptInput): Promise<SavedPrompt> {
    const app = wailsApp();
    if (app) return app.SavePrompt(inData);
    return apiJSON<SavedPrompt>('/api/prompts', {
      method: 'POST',
      body: JSON.stringify(inData),
    });
  },

  async deletePrompt(id: string): Promise<void> {
    const app = wailsApp();
    if (app) return app.DeletePrompt(id);
    await apiJSON(`/api/prompts/${encodeURIComponent(id)}`, { method: 'DELETE' });
  },

  async saveSensor(inData: SensorInput): Promise<WorkspaceSensor> {
    const app = wailsApp();
    if (app) return app.SaveSensor(inData);
    return apiJSON<WorkspaceSensor>('/api/sensors', {
      method: 'POST',
      body: JSON.stringify(inData),
    });
  },

  async deleteSensor(id: string): Promise<void> {
    const app = wailsApp();
    if (app) return app.DeleteSensor(id);
    await apiJSON(`/api/sensors/${encodeURIComponent(id)}`, { method: 'DELETE' });
  },

  async detectSensors(): Promise<WorkspaceSensor[]> {
    const app = wailsApp();
    if (app) return app.DetectWorkspaceSensors();
    return apiJSON<WorkspaceSensor[]>('/api/sensors/detect', { method: 'POST' });
  },

  async saveGuardrails(maxSteps: number, timeoutSeconds: number): Promise<AgentLimits> {
    const app = wailsApp();
    if (app) return app.SaveGuardrails(maxSteps, timeoutSeconds);
    return apiJSON<AgentLimits>('/api/guardrails', {
      method: 'POST',
      body: JSON.stringify({ max_steps: maxSteps, timeout_seconds: timeoutSeconds }),
    });
  },

  async readArtifact(ref: string): Promise<string> {
    const app = wailsApp();
    if (app) return app.ReadArtifact(ref);
    const res = await apiJSON<{ content: string }>(
      `/api/artifacts/content?ref=${encodeURIComponent(ref)}`
    );
    return res.content;
  },

  async gitDiff(file: string): Promise<string> {
    const app = wailsApp();
    if (app) return app.GitDiff(file);
    const res = await apiJSON<{ diff: string }>(`/api/git/diff?file=${encodeURIComponent(file)}`);
    return res.diff;
  },

  async gitLog(limit = 150): Promise<GitCommit[]> {
    const app = wailsApp();
    if (app) return app.GitLog(limit);
    return apiJSON<GitCommit[]>(`/api/git/log?limit=${limit}`);
  },

  async gitCommitDetail(hash: string, file = ''): Promise<GitCommitDetail> {
    const app = wailsApp();
    if (app) return app.GitCommitDetail(hash, file);
    const params = new URLSearchParams({ hash });
    if (file) params.set('file', file);
    return apiJSON<GitCommitDetail>(`/api/git/commit?${params.toString()}`);
  },

  async gitStage(file = ''): Promise<void> {
    const app = wailsApp();
    if (app) return app.GitStage(file);
    await apiJSON('/api/git/stage', {
      method: 'POST',
      body: JSON.stringify({ file }),
    });
  },

  async gitUnstage(file = ''): Promise<void> {
    const app = wailsApp();
    if (app) return app.GitUnstage(file);
    await apiJSON('/api/git/unstage', {
      method: 'POST',
      body: JSON.stringify({ file }),
    });
  },

  async gitDiscard(file: string): Promise<void> {
    const app = wailsApp();
    if (app) return app.GitDiscard(file);
    await apiJSON('/api/git/discard', {
      method: 'POST',
      body: JSON.stringify({ file }),
    });
  },

  async listFiles(query: string): Promise<string[]> {
    const app = wailsApp();
    if (app) return app.ListFiles(query);
    return apiJSON<string[]>(`/api/files?q=${encodeURIComponent(query)}`);
  },

  async readFile(file: string): Promise<string> {
    const app = wailsApp();
    if (app) return app.ReadFile(file);
    const res = await apiJSON<{ content: string }>(
      `/api/files/content?file=${encodeURIComponent(file)}`
    );
    return res.content;
  },

  async writeFile(path: string, content: string): Promise<void> {
    const app = wailsApp();
    if (app) return app.WriteFile(path, content);
    await apiJSON('/api/files/write', {
      method: 'POST',
      body: JSON.stringify({ path, content }),
    });
  },

  async searchFiles(
    query: string,
    caseSensitive = false,
    useRegex = false,
    limit = 150
  ): Promise<SearchMatch[]> {
    const app = wailsApp();
    if (app) return app.SearchFiles(query, caseSensitive, useRegex, limit);
    const params = new URLSearchParams({
      q: query,
      case: caseSensitive ? '1' : '0',
      regex: useRegex ? '1' : '0',
      limit: String(limit),
    });
    return apiJSON<SearchMatch[]>(`/api/files/search?${params.toString()}`);
  },

  async listDir(path: string): Promise<DirEntry[]> {
    const app = wailsApp();
    if (app) return app.ListDir(path);
    return apiJSON<DirEntry[]>(`/api/fs/dir?path=${encodeURIComponent(path)}`);
  },

  async createDir(path: string): Promise<void> {
    const app = wailsApp();
    if (app) return app.CreateDir(path);
    await apiJSON('/api/fs/mkdir', {
      method: 'POST',
      body: JSON.stringify({ path }),
    });
  },

  async renamePath(oldPath: string, newPath: string): Promise<void> {
    const app = wailsApp();
    if (app) return app.RenamePath(oldPath, newPath);
    await apiJSON('/api/fs/rename', {
      method: 'POST',
      body: JSON.stringify({ old_path: oldPath, new_path: newPath }),
    });
  },

  async deletePath(path: string): Promise<void> {
    const app = wailsApp();
    if (app) return app.DeletePath(path);
    await apiJSON('/api/fs/path', {
      method: 'DELETE',
      body: JSON.stringify({ path }),
    });
  },

  async listTerminals(): Promise<TerminalSession[]> {
    const app = wailsApp();
    if (app) return app.ListTerminals();
    return apiJSON<TerminalSession[]>('/api/terminals');
  },

  async createTerminal(cols: number, rows: number): Promise<TerminalSession> {
    const app = wailsApp();
    if (app) return app.CreateTerminal(cols, rows);
    return apiJSON<TerminalSession>('/api/terminals', {
      method: 'POST',
      body: JSON.stringify({ cols, rows }),
    });
  },

  async terminalBuffer(termID: string): Promise<string> {
    const app = wailsApp();
    if (app) return app.TerminalBuffer(termID);
    const res = await apiJSON<{ data: string }>(
      `/api/terminals/${encodeURIComponent(termID)}/buffer`
    );
    return res.data;
  },

  async writeTerminal(termID: string, data: string): Promise<void> {
    const app = wailsApp();
    if (app) return app.WriteTerminal(termID, data);
    await apiJSON(`/api/terminals/${encodeURIComponent(termID)}/write`, {
      method: 'POST',
      body: JSON.stringify({ data }),
    });
  },

  async resizeTerminal(termID: string, cols: number, rows: number): Promise<void> {
    const app = wailsApp();
    if (app) return app.ResizeTerminal(termID, cols, rows);
    await apiJSON(`/api/terminals/${encodeURIComponent(termID)}/resize`, {
      method: 'POST',
      body: JSON.stringify({ cols, rows }),
    });
  },

  async closeTerminal(termID: string): Promise<void> {
    const app = wailsApp();
    if (app) return app.CloseTerminal(termID);
    await apiJSON(`/api/terminals/${encodeURIComponent(termID)}`, { method: 'DELETE' });
  },

  async runCommand(command: string): Promise<TerminalResult> {
    const app = wailsApp();
    if (app) return app.RunCommand(command);
    return apiJSON<TerminalResult>('/api/terminal/run', {
      method: 'POST',
      body: JSON.stringify({ command }),
    });
  },

  async listAutomations(): Promise<Automation[]> {
    const app = wailsApp();
    if (app) return app.ListAutomations();
    return apiJSON<Automation[]>('/api/automations');
  },

  async saveAutomation(input: AutomationInput): Promise<Automation> {
    const app = wailsApp();
    if (app) return app.SaveAutomation(input);
    return apiJSON<Automation>('/api/automations', {
      method: 'POST',
      body: JSON.stringify(input),
    });
  },

  async deleteAutomation(id: string): Promise<void> {
    const app = wailsApp();
    if (app) return app.DeleteAutomation(id);
    await apiJSON(`/api/automations/${encodeURIComponent(id)}`, { method: 'DELETE' });
  },

  async runAutomation(id: string): Promise<string> {
    const app = wailsApp();
    if (app) return app.RunAutomation(id);
    const res = await apiJSON<{ chat_id: string }>(
      `/api/automations/${encodeURIComponent(id)}/run`,
      { method: 'POST' }
    );
    return res.chat_id;
  },

  async listProviders(): Promise<ProviderInfo[]> {
    const app = wailsApp();
    if (app) return app.ListProviders();
    return apiJSON<ProviderInfo[]>('/api/providers');
  },

  async useModel(providerID: string, model: string): Promise<void> {
    const app = wailsApp();
    if (app) return app.UseModel(providerID, model);
    await apiJSON('/api/models/use', {
      method: 'POST',
      body: JSON.stringify({ provider_id: providerID, model }),
    });
  },

  async addProviderModel(input: AddModelInput): Promise<void> {
    const app = wailsApp();
    if (app) return app.AddProviderModel(input);
    await apiJSON('/api/models/add', { method: 'POST', body: JSON.stringify(input) });
  },

  async listAPIs(): Promise<SavedAPI[]> {
    const app = wailsApp();
    if (app) return app.ListAPIs();
    return apiJSON<SavedAPI[]>('/api/apis');
  },

  async useAPI(id: string): Promise<void> {
    const app = wailsApp();
    if (app) return app.UseAPI(id);
    await apiJSON('/api/apis/use', { method: 'POST', body: JSON.stringify({ id }) });
  },

  async saveConnection(input: ConnectionInput): Promise<void> {
    const app = wailsApp();
    if (app) return app.SaveConnection(input);
    await apiJSON('/api/connections', { method: 'POST', body: JSON.stringify(input) });
  },

  subscribe(onEvent: (ev: WorkbenchEvent) => void): () => void {
    if (window.runtime?.EventsOn) {
      return window.runtime.EventsOn('workbench:event', onEvent);
    }
    const source = new EventSource('/api/events');
    const listener = (msg: MessageEvent<string>) => {
      try {
        onEvent(JSON.parse(msg.data) as WorkbenchEvent);
      } catch {
        // ignore keepalive comments
      }
    };
    source.addEventListener('workbench', listener as EventListener);
    return () => {
      source.removeEventListener('workbench', listener as EventListener);
      source.close();
    };
  },
};
