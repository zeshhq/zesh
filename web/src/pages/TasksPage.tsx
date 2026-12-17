import { useMemo, useState } from "react";
import { useNavigate } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ArrowRight,
  GitPullRequest,
  Plus,
  Search,
  Trash2,
} from "lucide-react";
import { executionsApi, tasksApi } from "@/api/endpoints";
import type { ExecutionDTO, ExecutionStatus, TaskDTO } from "@/api/types";
import { useAuth } from "@/components/layout/AuthContext";
import { SetupChecklistBanner } from "@/components/onboarding/SetupChecklistBanner";
import { Button } from "@/components/ui/button";
import { StatusBadge } from "@/components/ui/status-badge";
import { cn, formatRelativeTime } from "@/lib/utils";

type StatusFilter = "all" | "active" | "completed" | "failed" | "cancelled";

function formatStageLabel(task: TaskDTO, exec?: ExecutionDTO): string {
  if (task.status === "completed") return "Completed";
  if (task.status === "cancelled") return "Cancelled";
  if (task.status === "failed") {
    if (exec?.current_step && exec.current_step !== "cleanup") {
      return `Failed at ${exec.current_step.replaceAll("_", " ")}`;
    }
    return "Failed";
  }
  if (exec?.current_step) {
    return exec.current_step.replaceAll("_", " ");
  }
  return "Queued";
}

export function TasksPage() {
  const { user } = useAuth();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [mineOnly, setMineOnly] = useState(false);
  const [search, setSearch] = useState("");
  const [statusFilter, setStatusFilter] = useState<StatusFilter>("all");
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null);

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
      setConfirmDeleteId(null);
      void queryClient.invalidateQueries({ queryKey: ["tasks"] });
      void queryClient.invalidateQueries({ queryKey: ["executions"] });
    },
  });

  const tasks = tasksQuery.data?.tasks ?? [];
  const executions = executionsQuery.data?.executions ?? [];

  const latestExecByTask = useMemo(() => {
    const map = new Map<string, ExecutionDTO>();
    for (const ex of executions) {
      if (!map.has(ex.task_id)) {
        map.set(ex.task_id, ex);
      }
    }
    return map;
  }, [executions]);

  const counts = useMemo(() => {
    const active = tasks.filter(
      (t) => t.status === "running" || t.status === "pending",
    ).length;
    const completed = tasks.filter((t) => t.status === "completed").length;
    const failed = tasks.filter((t) => t.status === "failed").length;
    const cancelled = tasks.filter((t) => t.status === "cancelled").length;
    return { total: tasks.length, active, completed, failed, cancelled };
  }, [tasks]);

  const filteredTasks = useMemo(() => {
    const q = search.trim().toLowerCase();
    return tasks.filter((t) => {
      if (statusFilter === "active" && t.status !== "running" && t.status !== "pending") {
        return false;
      }
      if (
        statusFilter !== "all" &&
        statusFilter !== "active" &&
        t.status !== (statusFilter as ExecutionStatus)
      ) {
        return false;
      }
      if (
        q &&
        !t.title.toLowerCase().includes(q) &&
        !t.repo_full_name.toLowerCase().includes(q)
      ) {
        return false;
      }
      return true;
    });
  }, [tasks, search, statusFilter]);

  const canDelete = (task: TaskDTO) =>
    task.status !== "running" &&
    (task.user_id === user?.id ||
      user?.role === "owner" ||
      user?.role === "admin");

  const openTask = async (task: TaskDTO) => {
    const knownExec = latestExecByTask.get(task.id);
    if (knownExec) {
      navigate(`/executions/${knownExec.id}`, { state: { from: "/tasks" } });
      return;
    }
    const detail = await tasksApi.get(task.id);
    if (detail.executions.length > 0) {
      navigate(`/executions/${detail.executions[0].id}`, {
        state: { from: "/tasks" },
      });
    }
  };

  const kpiCards: Array<{
    key: StatusFilter;
    label: string;
    value: number;
    accent: string;
  }> = [
    { key: "all", label: "Total", value: counts.total, accent: "text-white" },
    { key: "active", label: "Active", value: counts.active, accent: "text-blue-400" },
    {
      key: "completed",
      label: "Completed",
      value: counts.completed,
      accent: "text-emerald-400",
    },
    { key: "failed", label: "Failed", value: counts.failed, accent: "text-rose-400" },
    {
      key: "cancelled",
      label: "Cancelled",
      value: counts.cancelled,
      accent: "text-slate-400",
    },
  ];

  return (
    <div className="mx-auto max-w-6xl space-y-5 px-4 py-6 sm:px-6 sm:py-7">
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

        <div className="flex flex-wrap items-center gap-2">
          <div className="relative">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" />
            <input
              type="text"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Filter tasks or repos..."
              aria-label="Filter tasks or repositories"
              className="h-8 w-48 rounded-lg border border-border-subtle bg-surface pr-3 pl-8 text-xs text-slate-100 placeholder:text-slate-500 focus:border-emerald-500 focus:outline-none sm:w-56"
            />
          </div>

          <div className="inline-flex rounded-lg border border-border-subtle bg-surface p-0.5 text-xs">
            <button
              type="button"
              onClick={() => setMineOnly(false)}
              className={cn(
                "cursor-pointer rounded-md px-2.5 py-1 font-medium transition-colors",
                !mineOnly
                  ? "bg-elevated text-white"
                  : "text-slate-400 hover:text-slate-200",
              )}
            >
              All
            </button>
            <button
              type="button"
              onClick={() => setMineOnly(true)}
              className={cn(
                "cursor-pointer rounded-md px-2.5 py-1 font-medium transition-colors",
                mineOnly
                  ? "bg-elevated text-white"
                  : "text-slate-400 hover:text-slate-200",
              )}
            >
              Mine
            </button>
          </div>
        </div>
      </div>

      {/* Interactive KPI Filter Strip */}
      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-5">
        {kpiCards.map((card) => {
          const active = statusFilter === card.key;
          return (
            <button
              key={card.key}
              type="button"
              onClick={() => setStatusFilter(card.key)}
              className={cn(
                "cursor-pointer rounded-xl border p-3.5 text-left transition-colors",
                active
                  ? "border-emerald-500/50 bg-emerald-500/5"
                  : "border-border-subtle bg-surface hover:border-slate-700",
              )}
            >
              <div className="text-xs text-slate-400">{card.label}</div>
              <div className={cn("mt-1 font-mono text-2xl font-semibold", card.accent)}>
                {card.value}
              </div>
            </button>
          );
        })}
      </div>

      {/* Tasks List */}
      <div className="overflow-hidden rounded-xl border border-border-subtle bg-surface">
        {tasksQuery.isLoading ? (
          <div className="p-8 text-center text-sm text-slate-400">
            Loading tasks...
          </div>
        ) : filteredTasks.length === 0 ? (
          <div className="space-y-3 p-10 text-center">
            <p className="text-sm text-slate-300">
              {tasks.length === 0
                ? "No tasks created yet."
                : "No tasks match the current filter."}
            </p>
            {tasks.length === 0 && user?.role !== "viewer" && (
              <Button size="sm" onClick={() => navigate("/tasks/new")}>
                <Plus className="h-3.5 w-3.5" />
                Create your first task
              </Button>
            )}
          </div>
        ) : (
          <>
            {/* Desktop Table */}
            <div className="hidden overflow-x-auto md:block">
              <table className="w-full text-left text-sm">
                <thead className="border-b border-border-subtle bg-elevated/60 text-xs uppercase tracking-wider text-slate-400">
                  <tr>
                    <th className="px-4 py-3 font-medium">Task</th>
                    <th className="px-4 py-3 font-medium">Repository</th>
                    <th className="px-4 py-3 font-medium">Status</th>
                    <th className="px-4 py-3 font-medium">Outcome / PR</th>
                    <th className="px-4 py-3 font-medium">Updated</th>
                    <th className="px-4 py-3 text-right font-medium">Actions</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border-subtle">
                  {filteredTasks.map((task) => {
                    const exec = latestExecByTask.get(task.id);
                    const confirming = confirmDeleteId === task.id;
                    return (
                      <tr
                        key={task.id}
                        onClick={() => void openTask(task)}
                        className="cursor-pointer transition-colors hover:bg-elevated/50"
                      >
                        <td className="max-w-xs px-4 py-3.5">
                          <div className="truncate font-medium text-slate-100">
                            {task.title}
                          </div>
                          <div className="mt-0.5 font-mono text-[11px] text-slate-500">
                            {exec ? exec.id.slice(0, 8) : task.id.slice(0, 8)}
                          </div>
                        </td>
                        <td className="px-4 py-3.5 font-mono text-xs text-slate-300">
                          {task.repo_full_name}
                        </td>
                        <td className="px-4 py-3.5">
                          <StatusBadge status={task.status} />
                        </td>
                        <td
                          className="px-4 py-3.5 text-xs text-slate-300"
                          onClick={(e) => {
                            if (exec?.pr_url) e.stopPropagation();
                          }}
                        >
                          {exec?.pr_url ? (
                            <a
                              href={exec.pr_url}
                              target="_blank"
                              rel="noreferrer"
                              className="inline-flex items-center gap-1 font-mono text-emerald-400 hover:underline"
                            >
                              <GitPullRequest className="h-3.5 w-3.5" />
                              View PR
                            </a>
                          ) : (
                            <span className="text-slate-400">
                              {formatStageLabel(task, exec)}
                            </span>
                          )}
                        </td>
                        <td className="px-4 py-3.5 text-xs text-slate-400">
                          {formatRelativeTime(task.updated_at)}
                        </td>
                        <td
                          className="px-4 py-3.5 text-right"
                          onClick={(e) => e.stopPropagation()}
                        >
                          {confirming ? (
                            <div className="inline-flex items-center gap-1.5">
                              <button
                                type="button"
                                disabled={deleteMutation.isPending}
                                onClick={() => deleteMutation.mutate(task.id)}
                                className="cursor-pointer rounded bg-rose-600 px-2 py-1 text-[11px] font-medium text-white hover:bg-rose-500"
                              >
                                Delete
                              </button>
                              <button
                                type="button"
                                onClick={() => setConfirmDeleteId(null)}
                                className="cursor-pointer rounded border border-border-subtle px-2 py-1 text-[11px] text-slate-300 hover:bg-elevated"
                              >
                                Cancel
                              </button>
                            </div>
                          ) : (
                            <div className="inline-flex items-center gap-3">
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
                                  onClick={() => setConfirmDeleteId(task.id)}
                                  className="cursor-pointer rounded p-1 text-slate-500 transition-colors hover:bg-rose-500/10 hover:text-rose-400"
                                >
                                  <Trash2 className="h-3.5 w-3.5" />
                                </button>
                              )}
                            </div>
                          )}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>

            {/* Mobile Card List */}
            <div className="divide-y divide-border-subtle md:hidden">
              {filteredTasks.map((task) => {
                const exec = latestExecByTask.get(task.id);
                return (
                  <div
                    key={task.id}
                    onClick={() => void openTask(task)}
                    className="cursor-pointer space-y-2 p-4 transition-colors hover:bg-elevated/40"
                  >
                    <div className="flex items-start justify-between gap-2">
                      <div className="min-w-0 font-medium text-slate-100">
                        {task.title}
                      </div>
                      <StatusBadge status={task.status} />
                    </div>
                    <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-slate-400">
                      <span className="font-mono text-slate-300">
                        {task.repo_full_name}
                      </span>
                      <span>{formatRelativeTime(task.updated_at)}</span>
                    </div>
                    <div
                      className="flex items-center justify-between pt-1 text-xs"
                      onClick={(e) => e.stopPropagation()}
                    >
                      {exec?.pr_url ? (
                        <a
                          href={exec.pr_url}
                          target="_blank"
                          rel="noreferrer"
                          className="inline-flex items-center gap-1 font-mono text-emerald-400 hover:underline"
                        >
                          <GitPullRequest className="h-3.5 w-3.5" />
                          View PR
                        </a>
                      ) : (
                        <span className="text-slate-500">
                          {formatStageLabel(task, exec)}
                        </span>
                      )}
                      <button
                        type="button"
                        onClick={() => void openTask(task)}
                        className="inline-flex cursor-pointer items-center gap-1 font-medium text-emerald-400"
                      >
                        {task.status === "running" ? "Watch" : "Inspect"}
                        <ArrowRight className="h-3 w-3" />
                      </button>
                    </div>
                  </div>
                );
              })}
            </div>
          </>
        )}
      </div>
    </div>
  );
}
