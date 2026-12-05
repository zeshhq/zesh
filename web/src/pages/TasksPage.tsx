import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowRight, Plus, Trash2 } from "lucide-react";
import { executionsApi, tasksApi } from "@/api/endpoints";
import type { TaskDTO } from "@/api/types";
import { useAuth } from "@/components/layout/AuthContext";
import { SetupChecklistBanner } from "@/components/onboarding/SetupChecklistBanner";
import { Button } from "@/components/ui/button";
import { StatusBadge } from "@/components/ui/status-badge";
import { cn, formatRelativeTime } from "@/lib/utils";

export function TasksPage() {
  const { user } = useAuth();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [mineOnly, setMineOnly] = useState(false);

  const tasksQuery = useQuery({
    queryKey: ["tasks", { mine: mineOnly }],
    queryFn: () => tasksApi.list({ mine: mineOnly, limit: 50 }),
    refetchInterval: 8000,
  });

  const executionsQuery = useQuery({
    queryKey: ["executions", { limit: 50 }],
    queryFn: () => executionsApi.list({ limit: 50 }),
    refetchInterval: 8000,
  });

  const deleteMutation = useMutation({
    mutationFn: (id: string) => tasksApi.delete(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["tasks"] });
    },
  });

  const tasks = tasksQuery.data?.tasks ?? [];
  const executions = executionsQuery.data?.executions ?? [];

  const latestExecByTask = new Map<string, (typeof executions)[number]>();
  for (const ex of executions) {
    if (!latestExecByTask.has(ex.task_id)) {
      latestExecByTask.set(ex.task_id, ex);
    }
  }

  const runningCount = tasks.filter(
    (t) => t.status === "running" || t.status === "pending",
  ).length;
  const completedCount = tasks.filter((t) => t.status === "completed").length;
  const failedCount = tasks.filter((t) => t.status === "failed").length;

  const canDelete = (task: TaskDTO) =>
    task.status !== "running" &&
    (task.user_id === user?.id ||
      user?.role === "owner" ||
      user?.role === "admin");

  const openTask = async (task: TaskDTO) => {
    const knownExec = latestExecByTask.get(task.id);
    if (knownExec) {
      navigate(`/executions/${knownExec.id}`);
      return;
    }
    const detail = await tasksApi.get(task.id);
    if (detail.executions.length > 0) {
      navigate(`/executions/${detail.executions[0].id}`);
    }
  };

  return (
    <div className="mx-auto max-w-6xl space-y-6 px-6 py-7">
      <SetupChecklistBanner />

      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold tracking-tight text-white">
            Engineering Tasks
          </h1>
          <p className="mt-0.5 text-sm text-slate-400">
            Delegate repository changes to autonomous sandboxed executions.
          </p>
        </div>

        <div className="flex items-center gap-2">
          <div className="inline-flex rounded-lg border border-border-subtle bg-surface p-0.5 text-xs">
            <button
              type="button"
              onClick={() => setMineOnly(false)}
              className={cn(
                "cursor-pointer rounded-md px-3 py-1.5 font-medium transition-colors",
                !mineOnly
                  ? "bg-elevated text-white"
                  : "text-slate-400 hover:text-slate-200",
              )}
            >
              All Tasks
            </button>
            <button
              type="button"
              onClick={() => setMineOnly(true)}
              className={cn(
                "cursor-pointer rounded-md px-3 py-1.5 font-medium transition-colors",
                mineOnly
                  ? "bg-elevated text-white"
                  : "text-slate-400 hover:text-slate-200",
              )}
            >
              Created by Me
            </button>
          </div>

          {user?.role !== "viewer" && (
            <Link to="/tasks/new">
              <Button>
                <Plus className="h-4 w-4" />
                New Task
              </Button>
            </Link>
          )}
        </div>
      </div>

      {/* KPI Strip */}
      <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
        <div className="rounded-lg border border-border-subtle bg-surface p-4">
          <div className="text-xs text-slate-400">Total Tasks</div>
          <div className="mt-1 font-mono text-2xl font-semibold text-white">
            {tasks.length}
          </div>
        </div>
        <div className="rounded-lg border border-border-subtle bg-surface p-4">
          <div className="text-xs text-slate-400">Active / Queued</div>
          <div className="mt-1 font-mono text-2xl font-semibold text-blue-400">
            {runningCount}
          </div>
        </div>
        <div className="rounded-lg border border-border-subtle bg-surface p-4">
          <div className="text-xs text-slate-400">Completed</div>
          <div className="mt-1 font-mono text-2xl font-semibold text-emerald-400">
            {completedCount}
          </div>
        </div>
        <div className="rounded-lg border border-border-subtle bg-surface p-4">
          <div className="text-xs text-slate-400">Failed</div>
          <div className="mt-1 font-mono text-2xl font-semibold text-rose-400">
            {failedCount}
          </div>
        </div>
      </div>

      {/* Tasks Table */}
      <div className="overflow-hidden rounded-xl border border-border-subtle bg-surface">
        {tasksQuery.isLoading ? (
          <div className="p-8 text-center text-sm text-slate-400">
            Loading tasks...
          </div>
        ) : tasks.length === 0 ? (
          <div className="space-y-3 p-10 text-center">
            <p className="text-sm text-slate-300">No tasks found yet.</p>
            {user?.role !== "viewer" && (
              <Link to="/tasks/new" className="inline-block">
                <Button size="sm">Create your first task</Button>
              </Link>
            )}
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b border-border-subtle bg-elevated/60 text-xs uppercase tracking-wider text-slate-400">
                <tr>
                  <th className="px-4 py-3 font-medium">Task</th>
                  <th className="px-4 py-3 font-medium">Repository</th>
                  <th className="px-4 py-3 font-medium">Status</th>
                  <th className="px-4 py-3 font-medium">Stage / PR</th>
                  <th className="px-4 py-3 font-medium">Updated</th>
                  <th className="px-4 py-3 text-right font-medium">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border-subtle">
                {tasks.map((task) => {
                  const exec = latestExecByTask.get(task.id);
                  return (
                    <tr
                      key={task.id}
                      onClick={() => void openTask(task)}
                      className="cursor-pointer transition-colors hover:bg-elevated/50"
                    >
                      <td className="px-4 py-3.5">
                        <div className="font-medium text-slate-100">
                          {task.title}
                        </div>
                        <div className="mt-0.5 font-mono text-xs text-slate-400">
                          {exec
                            ? `${exec.id.slice(0, 8)} · ${exec.workflow_id}`
                            : task.id.slice(0, 8)}
                        </div>
                      </td>
                      <td className="px-4 py-3.5 font-mono text-xs text-slate-300">
                        {task.repo_full_name}
                      </td>
                      <td className="px-4 py-3.5">
                        <StatusBadge status={task.status} />
                      </td>
                      <td className="px-4 py-3.5 font-mono text-xs text-slate-300">
                        {exec?.pr_url ? (
                          <span className="text-emerald-400">PR ready</span>
                        ) : (
                          (exec?.current_step ?? "queued")
                        )}
                      </td>
                      <td className="px-4 py-3.5 text-xs text-slate-400">
                        {formatRelativeTime(task.updated_at)}
                      </td>
                      <td
                        className="px-4 py-3.5 text-right"
                        onClick={(e) => e.stopPropagation()}
                      >
                        <div className="inline-flex items-center gap-2">
                          <button
                            type="button"
                            onClick={() => void openTask(task)}
                            className="inline-flex cursor-pointer items-center gap-1 text-xs font-medium text-emerald-400 hover:underline"
                          >
                            {task.status === "running" ? "Watch" : "Inspect"}
                            <ArrowRight className="h-3 w-3" />
                          </button>
                          {canDelete(task) && (
                            <button
                              type="button"
                              aria-label={`Delete ${task.title}`}
                              onClick={() => deleteMutation.mutate(task.id)}
                              className="cursor-pointer rounded p-1 text-slate-500 transition-colors hover:bg-rose-500/10 hover:text-rose-400"
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </button>
                          )}
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}
