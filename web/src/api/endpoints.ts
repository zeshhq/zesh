import { apiRequest } from "./client";
import type {
  ArtifactDTO,
  AuthProvidersResponse,
  CreateCredentialPayload,
  CreateTaskPayload,
  CredentialSummaryDTO,
  DevLoginPayload,
  ExecutionDTO,
  ExecutionStepDTO,
  GitHubManifestConfigDTO,
  InstanceSettingsDTO,
  TaskDTO,
  UserDTO,
  UserRole,
  VCSBranchDTO,
  VCSConnectionStatusDTO,
  VCSIssueDTO,
  VCSRepositoryDTO,
} from "./types";

export const authApi = {
  providers: () => apiRequest<AuthProvidersResponse>("/api/v1/auth/providers"),
  me: () => apiRequest<{ user: UserDTO }>("/api/v1/auth/me"),
  devLogin: (payload: DevLoginPayload) =>
    apiRequest<{ user: UserDTO }>("/api/v1/auth/dev/login", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  logout: () =>
    apiRequest<{ status: string }>("/api/v1/auth/logout", {
      method: "POST",
    }),
};

export const tasksApi = {
  list: (params?: { mine?: boolean; limit?: number; offset?: number }) => {
    const q = new URLSearchParams();
    if (params?.mine) q.set("mine", "true");
    if (params?.limit) q.set("limit", String(params.limit));
    if (params?.offset) q.set("offset", String(params.offset));
    const qs = q.toString();
    return apiRequest<{ tasks: TaskDTO[]; limit: number; offset: number }>(
      `/api/v1/tasks${qs ? `?${qs}` : ""}`,
    );
  },
  get: (id: string) =>
    apiRequest<{ task: TaskDTO; executions: ExecutionDTO[] }>(`/api/v1/tasks/${id}`),
  create: (payload: CreateTaskPayload) =>
    apiRequest<{
      task_id: string;
      execution_id: string;
      task: TaskDTO;
      execution: ExecutionDTO;
    }>("/api/v1/tasks", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  delete: (id: string) =>
    apiRequest<void>(`/api/v1/tasks/${id}`, {
      method: "DELETE",
    }),
};

export const executionsApi = {
  list: (params?: { limit?: number; offset?: number }) => {
    const q = new URLSearchParams();
    if (params?.limit) q.set("limit", String(params.limit));
    if (params?.offset) q.set("offset", String(params.offset));
    const qs = q.toString();
    return apiRequest<{ executions: ExecutionDTO[]; limit: number; offset: number }>(
      `/api/v1/executions${qs ? `?${qs}` : ""}`,
    );
  },
  get: (id: string) =>
    apiRequest<{
      execution: ExecutionDTO;
      task: TaskDTO | null;
      steps: ExecutionStepDTO[];
      artifacts: ArtifactDTO[];
    }>(`/api/v1/executions/${id}`),
  cancel: (id: string) =>
    apiRequest<{ status?: string; execution_id?: string; execution?: ExecutionDTO }>(
      `/api/v1/executions/${id}/cancel`,
      { method: "POST" },
    ),
  retry: (id: string) =>
    apiRequest<{ execution_id: string; execution: ExecutionDTO }>(
      `/api/v1/executions/${id}/retry`,
      { method: "POST" },
    ),
};

export const adminApi = {
  listCredentials: () =>
    apiRequest<{ credentials: CredentialSummaryDTO[] }>("/api/v1/credentials"),
  createCredential: (payload: CreateCredentialPayload) =>
    apiRequest<{ credential: CredentialSummaryDTO }>("/api/v1/credentials", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  deleteCredential: (id: string) =>
    apiRequest<void>(`/api/v1/credentials/${id}`, { method: "DELETE" }),
  listUsers: () => apiRequest<{ users: UserDTO[] }>("/api/v1/users"),
  updateUserRole: (id: string, role: UserRole) =>
    apiRequest<{ user: UserDTO }>(`/api/v1/users/${id}/role`, {
      method: "PATCH",
      body: JSON.stringify({ role }),
    }),
  getSettings: () => apiRequest<{ settings: InstanceSettingsDTO }>("/api/v1/settings"),
};

export const healthApi = {
  ready: () => apiRequest<{ status: string }>("/ready"),
};

export const vcsApi = {
  status: () => apiRequest<VCSConnectionStatusDTO>("/api/v1/vcs/status"),
  repositories: (q?: string) => {
    const params = q ? `?q=${encodeURIComponent(q)}` : "";
    return apiRequest<{ connected: boolean; repositories: VCSRepositoryDTO[] }>(
      `/api/v1/vcs/repositories${params}`,
    );
  },
  branches: (repoFullName: string) => {
    const [owner, repo] = repoFullName.split("/");
    return apiRequest<{ branches: VCSBranchDTO[] }>(
      `/api/v1/vcs/repositories/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/branches`,
    );
  },
  issues: (repoFullName: string, q?: string) => {
    const [owner, repo] = repoFullName.split("/");
    const params = q ? `?q=${encodeURIComponent(q)}` : "";
    return apiRequest<{ issues: VCSIssueDTO[] }>(
      `/api/v1/vcs/repositories/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/issues${params}`,
    );
  },
  manifestConfig: (org?: string) => {
    const params = org ? `?org=${encodeURIComponent(org)}` : "";
    return apiRequest<GitHubManifestConfigDTO>(
      `/api/v1/vcs/github/manifest-config${params}`,
    );
  },
};
