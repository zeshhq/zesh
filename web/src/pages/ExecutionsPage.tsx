import { useNavigate } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { ArrowRight, GitPullRequest } from "lucide-react";
import { executionsApi } from "@/api/endpoints";
import type { ExecutionDTO } from "@/api/types";
import { StatusBadge } from "@/components/ui/status-badge";
import { formatDuration, formatRelativeTime } from "@/lib/utils";

function formatExecutionStage(exec: ExecutionDTO): string {
  if (exec.status === "completed") return "Completed";
  if (exec.status === "cancelled") return "Cancelled";
  if (exec.status === "failed") {
    if (exec.current_step && exec.current_step !== "cleanup") {
      return `Failed at ${exec.current_step.replaceAll("_", " ")}`;
    }
    return "Failed";
  }
  return exec.current_step ? exec.current_step.replaceAll("_", " ") : "Queued";
}

export function ExecutionsPage() {
  const navigate = useNavigate();

  const executionsQuery = useQuery({
    queryKey: ["executions", { limit: 50 }],
    queryFn: () => executionsApi.list({ limit: 50 }),
    refetchInterval: 5000,
  });

  const executions = executionsQuery.data?.executions ?? [];

  return (
    <div className="mx-auto max-w-6xl space-y-6 px-4 py-6 sm:px-6 sm:py-7">
      <div>
        <h1 className="text-xl font-semibold tracking-tight text-white">
          Executions
        </h1>
        <p className="mt-0.5 text-sm text-slate-400">
          Pipeline run history, sandbox checkpoints, and pull request deliveries.
        </p>
      </div>

      <div className="overflow-hidden rounded-xl border border-border-subtle bg-surface">
        {executionsQuery.isLoading ? (
          <div className="p-8 text-center text-sm text-slate-400">
            Loading executions...
          </div>
        ) : executions.length === 0 ? (
          <div className="p-10 text-center text-sm text-slate-400">
            No executions recorded yet. Create a task to trigger a run.
          </div>
        ) : (
          <>
            <div className="hidden overflow-x-auto md:block">
              <table className="w-full text-left text-sm">
                <thead className="border-b border-border-subtle bg-elevated/60 text-xs uppercase tracking-wider text-slate-400">
                  <tr>
                    <th className="px-4 py-3 font-medium">Task / Run</th>
                    <th className="px-4 py-3 font-medium">Repository</th>
                    <th className="px-4 py-3 font-medium">Status</th>
                    <th className="px-4 py-3 font-medium">Stage</th>
                    <th className="px-4 py-3 font-medium">Duration</th>
                    <th className="px-4 py-3 font-medium">PR</th>
                    <th className="px-4 py-3 font-medium">Created</th>
                    <th className="px-4 py-3 text-right font-medium">Actions</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border-subtle">
                  {executions.map((exec) => {
                    const isLive =
                      exec.status === "running" || exec.status === "pending";
                    return (
                      <tr
                        key={exec.id}
                        onClick={() =>
                          navigate(`/executions/${exec.id}`, {
                            state: { from: "/executions" },
                          })
                        }
                        className="cursor-pointer transition-colors hover:bg-elevated/50"
                      >
                        <td className="max-w-xs px-4 py-3.5">
                          <div className="truncate font-medium text-slate-100">
                            {exec.task_title ?? `Execution ${exec.id.slice(0, 8)}`}
                          </div>
                          <div className="mt-0.5 font-mono text-[11px] text-slate-500">
                            {exec.id.slice(0, 8)}
                          </div>
                        </td>
                        <td className="px-4 py-3.5 font-mono text-xs text-slate-300">
                          {exec.repo_full_name ?? "—"}
                        </td>
                        <td className="px-4 py-3.5">
                          <StatusBadge status={exec.status} />
                        </td>
                        <td className="px-4 py-3.5 text-xs text-slate-400">
                          {formatExecutionStage(exec)}
                        </td>
                        <td className="px-4 py-3.5 font-mono text-xs text-slate-400">
                          {formatDuration(exec.started_at, exec.finished_at)}
                        </td>
                        <td
                          className="px-4 py-3.5 font-mono text-xs"
                          onClick={(e) => e.stopPropagation()}
                        >
                          {exec.pr_url ? (
                            <a
                              href={exec.pr_url}
                              target="_blank"
                              rel="noreferrer"
                              className="inline-flex items-center gap-1 text-emerald-400 hover:underline"
                            >
                              <GitPullRequest className="h-3.5 w-3.5" />
                              View PR
                            </a>
                          ) : (
                            <span className="text-slate-500">—</span>
                          )}
                        </td>
                        <td className="px-4 py-3.5 text-xs text-slate-400">
                          {formatRelativeTime(exec.created_at)}
                        </td>
                        <td className="px-4 py-3.5 text-right">
                          <span className="inline-flex items-center gap-1 text-xs font-medium text-emerald-400">
                            {isLive ? "Watch" : "Inspect"}{" "}
                            <ArrowRight className="h-3 w-3" />
                          </span>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>

            <div className="divide-y divide-border-subtle md:hidden">
              {executions.map((exec) => (
                <div
                  key={exec.id}
                  onClick={() =>
                    navigate(`/executions/${exec.id}`, {
                      state: { from: "/executions" },
                    })
                  }
                  className="cursor-pointer space-y-1.5 p-4 hover:bg-elevated/40"
                >
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0 font-medium text-slate-100">
                      {exec.task_title ?? `Execution ${exec.id.slice(0, 8)}`}
                    </div>
                    <StatusBadge status={exec.status} />
                  </div>
                  <div className="flex items-center justify-between text-xs text-slate-400">
                    <span className="font-mono text-slate-300">
                      {exec.repo_full_name ?? exec.id.slice(0, 8)}
                    </span>
                    <span className="font-mono">
                      {formatDuration(exec.started_at, exec.finished_at)}
                    </span>
                  </div>
                </div>
              ))}
            </div>
          </>
        )}
      </div>
    </div>
  );
}
