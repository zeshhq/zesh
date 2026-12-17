import { useMemo, useState } from "react";
import { useNavigate } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  CheckCircle2,
  ExternalLink,
  Github,
  KeyRound,
  Plus,
  RefreshCw,
  Search,
  Sparkles,
  Trash2,
  X,
} from "lucide-react";
import { adminApi, vcsApi } from "@/api/endpoints";
import type { UserRole } from "@/api/types";
import { CredentialForm } from "@/components/credentials/CredentialForm";
import { useAuth } from "@/components/layout/AuthContext";
import { Button } from "@/components/ui/button";
import { cn, formatRelativeTime } from "@/lib/utils";

const PROVIDER_DISPLAY: Record<string, string> = {
  github_app: "GitHub App",
  github_pat: "GitHub PAT",
  gemini: "Google Gemini",
  openai: "OpenAI",
  anthropic: "Anthropic Claude",
};

export function SettingsPage() {
  const { user } = useAuth();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const isOwner = user?.role === "owner";

  const credsQuery = useQuery({
    queryKey: ["admin", "credentials"],
    queryFn: () => adminApi.listCredentials(),
  });
  const vcsStatusQuery = useQuery({
    queryKey: ["vcs", "status"],
    queryFn: () => vcsApi.status(),
    retry: false,
  });
  const usersQuery = useQuery({
    queryKey: ["admin", "users"],
    queryFn: () => adminApi.listUsers(),
  });
  const settingsQuery = useQuery({
    queryKey: ["admin", "settings"],
    queryFn: () => adminApi.getSettings(),
  });

  const [showAdd, setShowAdd] = useState(false);
  const [memberSearch, setMemberSearch] = useState("");
  const [confirmRevokeId, setConfirmRevokeId] = useState<string | null>(null);

  const deleteCredMutation = useMutation({
    mutationFn: (id: string) => adminApi.deleteCredential(id),
    onSuccess: () => {
      setConfirmRevokeId(null);
      void queryClient.invalidateQueries({ queryKey: ["admin", "credentials"] });
      void queryClient.invalidateQueries({ queryKey: ["vcs"] });
    },
  });

  const roleMutation = useMutation({
    mutationFn: ({ id, role }: { id: string; role: UserRole }) =>
      adminApi.updateUserRole(id, role),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["admin", "users"] });
    },
  });

  const credentials = credsQuery.data?.credentials ?? [];
  const users = usersQuery.data?.users ?? [];
  const settings = settingsQuery.data?.settings;
  const vcsStatus = vcsStatusQuery.data;

  const filteredUsers = useMemo(() => {
    const q = memberSearch.trim().toLowerCase();
    if (!q) return users;
    return users.filter(
      (m) =>
        m.github_login.toLowerCase().includes(q) ||
        (m.email ?? "").toLowerCase().includes(q) ||
        m.role.toLowerCase().includes(q),
    );
  }, [users, memberSearch]);

  const configRows = settings
    ? [
        { label: "Environment", value: settings.app_env },
        { label: "Default AI Provider", value: settings.agent_provider },
        { label: "Default AI Model", value: settings.agent_model },
        {
          label: "Max Agent Iterations",
          value: String(settings.agent_max_iterations),
        },
        { label: "Sandbox Image", value: settings.sandbox_runner_image },
        {
          label: "Open PRs as Draft",
          value: settings.workflow_draft_pr ? "Enabled" : "Disabled",
          highlight: settings.workflow_draft_pr,
        },
      ]
    : [];

  return (
    <div className="mx-auto max-w-5xl space-y-6 px-4 py-6 sm:px-6 sm:py-7">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold tracking-tight text-white">
            Organization Settings
          </h1>
          <p className="mt-0.5 text-sm text-slate-400">
            Manage GitHub integration, encrypted provider credentials, team roles, and runtime defaults.
          </p>
        </div>

        <Button
          type="button"
          variant="secondary"
          size="sm"
          onClick={() => navigate("/onboarding")}
        >
          <Sparkles className="h-3.5 w-3.5 text-emerald-400" />
          Open Guided Setup
        </Button>
      </div>

      {/* Live GitHub Integration Health */}
      <div className="rounded-xl border border-border-subtle bg-surface p-5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-3">
            <div className="flex h-9 w-9 items-center justify-center rounded-lg border border-border-subtle bg-canvas text-slate-200">
              <Github className="h-4 w-4" />
            </div>
            <div>
              <div className="flex items-center gap-2">
                <h2 className="text-sm font-semibold text-white">
                  GitHub Integration
                </h2>
                {vcsStatus?.connected ? (
                  <span className="inline-flex items-center gap-1 rounded-full bg-emerald-500/15 px-2 py-0.5 text-[11px] font-medium text-emerald-400">
                    <CheckCircle2 className="h-3 w-3" />
                    Connected
                  </span>
                ) : (
                  <span className="rounded-full bg-amber-500/15 px-2 py-0.5 text-[11px] font-medium text-amber-300">
                    Not connected
                  </span>
                )}
              </div>
              <p className="text-xs text-slate-400">
                {vcsStatus?.connected
                  ? `Signed in as ${vcsStatus.account_login ?? "GitHub"} · ${vcsStatus.repo_count} accessible repositories`
                  : vcsStatus?.error ??
                    "Connect a GitHub App or Personal Access Token to auto-discover repositories."}
              </p>
            </div>
          </div>

          <div className="flex items-center gap-2">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              disabled={vcsStatusQuery.isFetching}
              onClick={() => void vcsStatusQuery.refetch()}
            >
              <RefreshCw
                className={cn(
                  "h-3.5 w-3.5",
                  vcsStatusQuery.isFetching && "animate-spin",
                )}
              />
              Verify
            </Button>
            {vcsStatus?.install_url && (
              <a
                href={vcsStatus.install_url}
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-1 rounded-lg border border-border-subtle bg-elevated px-3 py-1.5 text-xs font-medium text-slate-200 hover:text-white"
              >
                Manage Repos
                <ExternalLink className="h-3 w-3" />
              </a>
            )}
            <Button
              type="button"
              size="sm"
              variant={vcsStatus?.connected ? "secondary" : "primary"}
              onClick={() => navigate("/onboarding")}
            >
              {vcsStatus?.connected ? "Configure" : "Connect GitHub"}
            </Button>
          </div>
        </div>
      </div>

      {/* Credentials */}
      <div className="space-y-4 rounded-xl border border-border-subtle bg-surface p-5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 className="text-sm font-semibold text-white">
              Encrypted Credentials (AES-256-GCM)
            </h2>
            <p className="text-xs text-slate-400">
              Write-only secrets used by workers for LLM inference and GitHub PR delivery.
            </p>
          </div>
          <Button
            type="button"
            variant={showAdd ? "secondary" : "primary"}
            size="sm"
            onClick={() => setShowAdd((v) => !v)}
          >
            {showAdd ? (
              <>
                <X className="h-3.5 w-3.5" />
                Close
              </>
            ) : (
              <>
                <Plus className="h-3.5 w-3.5" />
                Add Credential
              </>
            )}
          </Button>
        </div>

        {showAdd && (
          <CredentialForm
            onSuccess={() => setShowAdd(false)}
            onCancel={() => setShowAdd(false)}
          />
        )}

        <div className="divide-y divide-border-subtle rounded-lg border border-border-subtle bg-canvas">
          {credentials.length === 0 ? (
            <div className="flex items-center gap-2 px-4 py-5 text-xs text-slate-400">
              <KeyRound className="h-4 w-4 text-slate-500" />
              No organization credentials configured yet.
            </div>
          ) : (
            credentials.map((cred) => {
              const confirming = confirmRevokeId === cred.id;
              return (
                <div
                  key={cred.id}
                  className="flex flex-wrap items-center justify-between gap-3 px-4 py-3"
                >
                  <div className="flex items-center gap-3">
                    <span className="rounded bg-blue-500/15 px-2 py-0.5 font-mono text-[11px] text-blue-300">
                      {PROVIDER_DISPLAY[cred.provider] ?? cred.provider}
                    </span>
                    <div>
                      <div className="text-sm font-medium text-slate-200">
                        {cred.name}
                      </div>
                      <div className="font-mono text-xs text-slate-500">
                        updated {formatRelativeTime(cred.updated_at)}
                      </div>
                    </div>
                  </div>
                  {confirming ? (
                    <div className="inline-flex items-center gap-1.5">
                      <button
                        type="button"
                        disabled={deleteCredMutation.isPending}
                        onClick={() => deleteCredMutation.mutate(cred.id)}
                        className="cursor-pointer rounded bg-rose-600 px-2.5 py-1 text-xs font-medium text-white hover:bg-rose-500"
                      >
                        Confirm revoke
                      </button>
                      <button
                        type="button"
                        onClick={() => setConfirmRevokeId(null)}
                        className="cursor-pointer rounded border border-border-subtle px-2 py-1 text-xs text-slate-300 hover:bg-elevated"
                      >
                        Cancel
                      </button>
                    </div>
                  ) : (
                    <button
                      type="button"
                      onClick={() => setConfirmRevokeId(cred.id)}
                      className="inline-flex cursor-pointer items-center gap-1 text-xs text-rose-400 hover:underline"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                      Revoke
                    </button>
                  )}
                </div>
              );
            })
          )}
        </div>
      </div>

      {/* Team & Runtime */}
      <div className="grid grid-cols-1 gap-5 lg:grid-cols-2">
        <div className="space-y-3 rounded-xl border border-border-subtle bg-surface p-5">
          <div className="flex items-center justify-between gap-2">
            <h2 className="text-sm font-semibold text-white">
              Team Members ({users.length})
            </h2>
            {users.length > 4 && (
              <div className="relative">
                <Search className="pointer-events-none absolute top-1/2 left-2 h-3 w-3 -translate-y-1/2 text-slate-500" />
                <input
                  type="text"
                  value={memberSearch}
                  onChange={(e) => setMemberSearch(e.target.value)}
                  placeholder="Search members..."
                  aria-label="Search team members"
                  className="h-7 w-40 rounded-md border border-border-subtle bg-canvas pr-2 pl-7 text-xs text-slate-100 placeholder:text-slate-500 focus:border-emerald-500 focus:outline-none"
                />
              </div>
            )}
          </div>

          {roleMutation.error instanceof Error && (
            <div className="rounded border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">
              {roleMutation.error.message}
            </div>
          )}

          <div className="max-h-72 divide-y divide-border-subtle overflow-y-auto text-xs">
            {filteredUsers.map((member) => {
              const isSelf = member.id === user?.id;
              return (
                <div
                  key={member.id}
                  className="flex items-center justify-between gap-2 py-2.5"
                >
                  <div className="min-w-0">
                    <div className="flex items-center gap-1.5 font-medium text-slate-200">
                      <span className="truncate">{member.github_login}</span>
                      {isSelf && (
                        <span className="rounded bg-emerald-500/15 px-1.5 py-0.5 font-mono text-[10px] text-emerald-300">
                          you
                        </span>
                      )}
                    </div>
                    <div className="truncate font-mono text-[11px] text-slate-500">
                      {member.email ?? member.github_id}
                    </div>
                  </div>
                  <select
                    aria-label={`Role for ${member.github_login}`}
                    disabled={!isOwner || isSelf || roleMutation.isPending}
                    value={member.role}
                    onChange={(e) =>
                      roleMutation.mutate({
                        id: member.id,
                        role: e.target.value as UserRole,
                      })
                    }
                    className="shrink-0 rounded border border-border-subtle bg-canvas px-2 py-1 font-mono text-slate-200 disabled:opacity-50"
                  >
                    <option value="owner">owner</option>
                    <option value="admin">admin</option>
                    <option value="member">member</option>
                    <option value="viewer">viewer</option>
                  </select>
                </div>
              );
            })}
          </div>
          {!isOwner && (
            <p className="text-[11px] text-slate-500">
              Only organization owners can modify member roles.
            </p>
          )}
        </div>

        <div className="space-y-3 rounded-xl border border-border-subtle bg-surface p-5">
          <div>
            <h2 className="text-sm font-semibold text-white">
              Instance Runtime Defaults
            </h2>
            <p className="mt-0.5 text-xs text-slate-400">
              Configured via <code className="text-slate-300">zesh.yaml</code> or environment variables.
            </p>
          </div>
          {settings ? (
            <dl className="divide-y divide-border-subtle/60 text-xs">
              {configRows.map((row) => (
                <div
                  key={row.label}
                  className="flex items-center justify-between gap-4 py-2"
                >
                  <dt className="text-slate-400">{row.label}</dt>
                  <dd
                    className={cn(
                      "truncate font-mono",
                      row.highlight ? "text-emerald-400" : "text-slate-200",
                    )}
                  >
                    {row.value}
                  </dd>
                </div>
              ))}
            </dl>
          ) : (
            <div className="text-xs text-slate-400">Loading settings...</div>
          )}
        </div>
      </div>
    </div>
  );
}
