import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRound, Plus, Trash2 } from "lucide-react";
import { adminApi } from "@/api/endpoints";
import type { UserRole } from "@/api/types";
import { CredentialForm } from "@/components/credentials/CredentialForm";
import { useAuth } from "@/components/layout/AuthContext";
import { Button } from "@/components/ui/button";
import { formatRelativeTime } from "@/lib/utils";

export function SettingsPage() {
  const { user } = useAuth();
  const queryClient = useQueryClient();
  const isOwner = user?.role === "owner";

  const credsQuery = useQuery({
    queryKey: ["admin", "credentials"],
    queryFn: () => adminApi.listCredentials(),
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

  const deleteCredMutation = useMutation({
    mutationFn: (id: string) => adminApi.deleteCredential(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["admin", "credentials"] });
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

  return (
    <div className="mx-auto max-w-5xl space-y-6 px-6 py-7">
      <div>
        <h1 className="text-xl font-semibold tracking-tight text-white">
          Organization Settings
        </h1>
        <p className="mt-0.5 text-sm text-slate-400">
          Manage encrypted provider credentials, team access roles, and runtime defaults.
        </p>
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
          <Button size="sm" onClick={() => setShowAdd((v) => !v)}>
            <Plus className="h-3.5 w-3.5" />
            {showAdd ? "Close" : "Add Credential"}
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
            credentials.map((cred) => (
              <div
                key={cred.id}
                className="flex items-center justify-between px-4 py-3"
              >
                <div className="flex items-center gap-3">
                  <span className="rounded bg-blue-500/15 px-2 py-0.5 font-mono text-[11px] text-blue-300">
                    {cred.provider}
                  </span>
                  <div>
                    <div className="text-sm font-medium text-slate-200">
                      {cred.name}
                    </div>
                    <div className="font-mono text-xs text-slate-400">
                      updated {formatRelativeTime(cred.updated_at)}
                    </div>
                  </div>
                </div>
                <button
                  type="button"
                  onClick={() => deleteCredMutation.mutate(cred.id)}
                  className="inline-flex cursor-pointer items-center gap-1 text-xs text-rose-400 hover:underline"
                >
                  <Trash2 className="h-3.5 w-3.5" />
                  Revoke
                </button>
              </div>
            ))
          )}
        </div>
      </div>

      {/* Team & Runtime */}
      <div className="grid grid-cols-1 gap-5 lg:grid-cols-2">
        <div className="space-y-3 rounded-xl border border-border-subtle bg-surface p-5">
          <h2 className="text-sm font-semibold text-white">
            Team Members &amp; Roles
          </h2>
          {roleMutation.error instanceof Error && (
            <div className="rounded border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">
              {roleMutation.error.message}
            </div>
          )}
          <div className="divide-y divide-border-subtle text-xs">
            {users.map((member) => (
              <div
                key={member.id}
                className="flex items-center justify-between py-2.5"
              >
                <div>
                  <div className="font-medium text-slate-200">
                    {member.github_login}
                  </div>
                  <div className="font-mono text-slate-500">
                    {member.email ?? member.github_id}
                  </div>
                </div>
                <select
                  aria-label={`Role for ${member.github_login}`}
                  disabled={!isOwner || roleMutation.isPending}
                  value={member.role}
                  onChange={(e) =>
                    roleMutation.mutate({
                      id: member.id,
                      role: e.target.value as UserRole,
                    })
                  }
                  className="rounded border border-border-subtle bg-canvas px-2 py-1 font-mono text-slate-200 disabled:opacity-60"
                >
                  <option value="owner">owner</option>
                  <option value="admin">admin</option>
                  <option value="member">member</option>
                  <option value="viewer">viewer</option>
                </select>
              </div>
            ))}
          </div>
          {!isOwner && (
            <p className="text-[11px] text-slate-500">
              Only organization owners can modify member roles.
            </p>
          )}
        </div>

        <div className="space-y-3 rounded-xl border border-border-subtle bg-surface p-5">
          <h2 className="text-sm font-semibold text-white">
            Instance Configuration
          </h2>
          {settings ? (
            <dl className="space-y-2 font-mono text-xs">
              <div className="flex justify-between border-b border-border-subtle/60 py-1">
                <dt className="text-slate-400">app_env</dt>
                <dd className="text-slate-200">{settings.app_env}</dd>
              </div>
              <div className="flex justify-between border-b border-border-subtle/60 py-1">
                <dt className="text-slate-400">agent_provider</dt>
                <dd className="text-slate-200">{settings.agent_provider}</dd>
              </div>
              <div className="flex justify-between border-b border-border-subtle/60 py-1">
                <dt className="text-slate-400">agent_model</dt>
                <dd className="text-slate-200">{settings.agent_model}</dd>
              </div>
              <div className="flex justify-between border-b border-border-subtle/60 py-1">
                <dt className="text-slate-400">agent_max_iterations</dt>
                <dd className="text-slate-200">
                  {settings.agent_max_iterations}
                </dd>
              </div>
              <div className="flex justify-between border-b border-border-subtle/60 py-1">
                <dt className="text-slate-400">sandbox_runner_image</dt>
                <dd className="text-slate-200">
                  {settings.sandbox_runner_image}
                </dd>
              </div>
              <div className="flex justify-between py-1">
                <dt className="text-slate-400">workflow_draft_pr</dt>
                <dd className="text-emerald-400">
                  {String(settings.workflow_draft_pr)}
                </dd>
              </div>
            </dl>
          ) : (
            <div className="text-xs text-slate-400">Loading settings...</div>
          )}
        </div>
      </div>
    </div>
  );
}
