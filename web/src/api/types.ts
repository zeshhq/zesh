export type UserRole = "owner" | "admin" | "member" | "viewer";

export type ExecutionStatus =
  | "pending"
  | "running"
  | "completed"
  | "failed"
  | "cancelled"
  | "skipped";

export interface UserDTO {
  id: string;
  github_id: string;
  github_login: string;
  email?: string;
  role: UserRole;
  created_at: string;
  updated_at?: string;
}

export interface AuthProvidersResponse {
  github_oauth_configured: boolean;
  dev_auth_enabled: boolean;
}

export interface TaskDTO {
  id: string;
  user_id: string;
  title: string;
  prompt: string;
  repo_full_name: string;
  status: ExecutionStatus;
  github_issue_url?: string;
  created_at: string;
  updated_at: string;
}

export interface ExecutionResultSummary {
  status?: string;
  branch?: string;
  sandbox_id?: string;
  agent_iterations?: number;
  agent_status?: string;
  final_answer?: string;
  pr_number?: number;
  pr_url?: string;
  error?: string;
}

export interface ExecutionDTO {
  id: string;
  task_id: string;
  task_title?: string;
  repo_full_name?: string;
  workflow_id: string;
  status: ExecutionStatus;
  current_step?: string;
  pr_url?: string;
  sandbox_id?: string;
  result_summary?: ExecutionResultSummary;
  error_message?: string;
  started_at?: string;
  finished_at?: string;
  created_at: string;
  updated_at: string;
}

export interface ExecutionStepDTO {
  id: string;
  execution_id: string;
  step_order: number;
  step_id: string;
  status: ExecutionStatus;
  output?: Record<string, unknown>;
  error_message?: string;
  started_at?: string;
  finished_at?: string;
  created_at: string;
  updated_at: string;
}

export interface ArtifactDTO {
  id: string;
  execution_id: string;
  step_id?: string;
  type: string;
  name: string;
  path: string;
  size_bytes: number;
  mime_type?: string;
  created_at: string;
}

export interface CredentialSummaryDTO {
  id: string;
  name: string;
  provider: "github_app" | "github_pat" | "gemini" | "openai" | string;
  key_id?: string;
  metadata?: Record<string, unknown>;
  created_at: string;
  updated_at: string;
}

export interface InstanceSettingsDTO {
  app_env: string;
  agent_provider: string;
  agent_model: string;
  agent_max_iterations: number;
  sandbox_runner_image: string;
  workflow_verify_command: string;
  workflow_draft_pr: boolean;
  agent_api_key_configured: boolean;
  github_oauth_configured: boolean;
  dev_auth_enabled: boolean;
}

export interface SSEEventPayload {
  id?: string;
  execution_id: string;
  type: string;
  step_id?: string;
  status?: ExecutionStatus;
  timestamp: string;
  data?: Record<string, unknown>;
}

export interface AgentFeedItem {
  id: string;
  type: string;
  timestamp: string;
  iteration?: number;
  thought?: string;
  tool_name?: string;
  tool_args?: string;
  tool_output?: string;
  tool_is_error?: boolean;
  final_answer?: string;
  error?: string;
  step_id?: string;
}

export interface CreateTaskPayload {
  title: string;
  prompt: string;
  repo_full_name: string;
  workflow_id?: string;
  github_issue_url?: string;
}

export interface DevLoginPayload {
  github_login?: string;
  email?: string;
  role?: UserRole;
}

export interface CreateCredentialPayload {
  name: string;
  provider: "gemini" | "openai" | "anthropic" | "github_pat" | "github_app";
  key_id?: string;
  secret?: string;
  app_id?: number;
  installation_id?: number;
  private_key_pem?: string;
}

export interface VCSConnectionStatusDTO {
  connected: boolean;
  method?: string;
  account_login?: string;
  account_type?: string;
  avatar_url?: string;
  app_slug?: string;
  install_url?: string;
  repo_count: number;
  error?: string;
}

export interface VCSRepositoryDTO {
  full_name: string;
  name: string;
  owner: string;
  description?: string;
  private: boolean;
  default_branch: string;
  language?: string;
  html_url: string;
  open_issues: number;
  pushed_at?: string;
}

export interface VCSBranchDTO {
  name: string;
  protected: boolean;
  is_default: boolean;
}

export interface VCSIssueDTO {
  number: number;
  title: string;
  body?: string;
  html_url: string;
  state: string;
  author?: string;
  labels?: string[];
}

export interface GitHubManifestConfigDTO {
  action_url: string;
  manifest: string;
}
