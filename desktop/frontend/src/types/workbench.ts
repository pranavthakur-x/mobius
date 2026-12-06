export type ActiveView =
  | 'chat'
  | 'history'
  | 'automations'
  | 'customizations'
  | 'artifacts'
  | 'settings';

export type RightPaneTab = 'changes' | 'files' | 'terminal' | 'usage';

export type SettingsSection = 'models' | 'workspace' | 'appearance' | 'shortcuts';

export interface ChatItem {
  id: string;
  name: string;
  active: boolean;
  running: boolean;
  active_role?: string;
  activity?: string;
  work_dir?: string;
  updated_at?: string;
}

export interface ProjectFolder {
  path: string;
  name: string;
  added_at?: string;
}

export interface AutomationRun {
  id: string;
  chat_id: string;
  started_at: string;
  status: 'dispatched' | 'error' | string;
  error?: string;
}

export interface Automation {
  id: string;
  name: string;
  prompt: string;
  work_dir: string;
  role_id?: string;
  schedule: 'manual' | 'every_15m' | 'hourly' | 'daily' | string;
  enabled: boolean;
  created_at: string;
  last_run_at?: string;
  last_chat_id?: string;
  last_status?: string;
  runs: AutomationRun[];
}

export interface AutomationInput {
  id?: string;
  name: string;
  prompt: string;
  work_dir?: string;
  role_id?: string;
  schedule: string;
  enabled: boolean;
}

export interface TerminalResult {
  command: string;
  work_dir: string;
  output: string;
  exit_code: number;
  duration_ms: number;
  timestamp: string;
}

export interface TerminalSession {
  id: string;
  title: string;
  shell: string;
  work_dir: string;
  created_at: string;
  exited: boolean;
  exit_code: number;
}

export interface DirEntry {
  name: string;
  path: string;
  is_dir: boolean;
  size?: number;
}

export interface AgentLimits {
  max_steps: number;
  max_cost: number;
  timeout_seconds: number;
}

export interface AddModelInput {
  provider_id: string;
  model: string;
  prompt_price?: string;
  completion_price?: string;
}

export interface RoleInfo {
  id: string;
  name: string;
  description?: string;
  department?: string;
  tools: string[];
  read_only: boolean;
  state: 'idle' | 'running' | 'done' | 'error' | string;
  activity?: string;
  system?: string;
}

export interface TeamInfo {
  id: string;
  name: string;
  default_lead?: string;
  directives: string[];
  roles: RoleInfo[];
}

export interface ContextBreakdown {
  capacity: number;
  used: number;
  remaining: number;
  percent: number;
  watermark_pct: number;
  system: number;
  tool_defs: number;
  rules: number;
  conversation: number;
  cost_usd: number;
  cost_inr: number;
  has_price: boolean;
}

export interface TimelineItem {
  id: string;
  chat_id: string;
  role_id?: string;
  speaker: string;
  kind: 'user' | 'assistant' | 'routing' | 'tool' | 'thought' | 'sensor' | 'error' | string;
  text: string;
  tool_name?: string;
  tool_args?: string;
  timestamp?: string;
}

export interface TimelineSnapshot {
  chat_id: string;
  view_role_id: string;
  items: TimelineItem[];
  context: ContextBreakdown;
  running: boolean;
}

export interface ModelInfo {
  id: string;
  url?: string;
  current: boolean;
}

export interface ProviderInfo {
  id: string;
  label: string;
  models: ModelInfo[];
}

export interface SavedAPI {
  id: string;
  label: string;
  current: boolean;
}

export interface ConnectionInput {
  name: string;
  base_url: string;
  api_key: string;
  model: string;
  prompt_price: string;
  completion_price: string;
}

export interface GitFile {
  path: string;
  status: 'M' | 'A' | 'D' | 'R' | '?' | string;
  staged?: boolean;
  unstaged?: boolean;
  additions: number;
  deletions: number;
}

export interface GitCommit {
  hash: string;
  short_hash: string;
  parents: string[];
  author: string;
  date: string;
  subject: string;
  refs?: string[];
  is_head?: boolean;
}

export interface GitCommitDetail {
  hash: string;
  short_hash: string;
  author: string;
  date: string;
  subject: string;
  body?: string;
  refs?: string[];
  files: GitFile[];
  diff: string;
}

export interface SearchMatch {
  file: string;
  line: number;
  col: number;
  match_end: number;
  text: string;
}

export interface ToolOption {
  id: string;
  category: 'read' | 'write' | 'exec' | string;
  description: string;
}

export interface RoleInput {
  id: string;
  name: string;
  description: string;
  department: string;
  system: string;
  tools: string[];
}

export interface TeamInput {
  id: string;
  name: string;
  roles: string[];
  default_lead: string;
}

export interface CustomRule {
  id: string;
  title: string;
  content: string;
  scope: 'global' | 'workspace' | string;
  work_dir?: string;
  enabled: boolean;
  updated_at?: string;
}

export interface RuleInput {
  id?: string;
  title: string;
  content: string;
  scope: 'global' | 'workspace';
  work_dir?: string;
  enabled: boolean;
}

export interface SavedPrompt {
  id: string;
  title: string;
  content: string;
  role_id?: string;
  updated_at?: string;
}

export interface PromptInput {
  id?: string;
  title: string;
  content: string;
  role_id?: string;
}

export interface WorkspaceSensor {
  id: string;
  name: string;
  command: string;
  enabled: boolean;
}

export interface SensorInput {
  id?: string;
  name: string;
  command: string;
  enabled: boolean;
}

export interface CustomizationsState {
  rules: CustomRule[];
  prompts: SavedPrompt[];
  sensors: WorkspaceSensor[];
  limits: AgentLimits;
  available_tools: ToolOption[];
}

export interface Snapshot {
  active_chat_id: string;
  chats: ChatItem[];
  projects: ProjectFolder[];
  teams: TeamInfo[];
  active_model: string;
  work_dir: string;
  git_branch?: string;
  git_dirty: number;
  git_files?: GitFile[];
  runtime_ready: boolean;
  version: string;
  context: ContextBreakdown;
  limits?: AgentLimits;
  sensors?: string[];
}

export interface SendMessageRequest {
  chat_id: string;
  input: string;
  target_role_id?: string;
}

export interface SteerTeamRequest {
  chat_id: string;
  team_id: string;
  directive: string;
}

export interface WorkbenchEvent {
  type:
    | 'timeline_item'
    | 'stream_delta'
    | 'worker_state'
    | 'context_updated'
    | 'workspace_updated'
    | 'terminal_output'
    | 'terminal_exit';
  chat_id?: string;
  role_id?: string;
  term_id?: string;
  data?: string;
  exit_code?: number;
  item?: TimelineItem;
  delta?: string;
  state?: string;
  activity?: string;
  context?: ContextBreakdown;
  timestamp: string;
}
