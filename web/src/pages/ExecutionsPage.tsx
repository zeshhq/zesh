import { useNavigate } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { ArrowRight, GitPullRequest } from "lucide-react";
import { executionsApi } from "@/api/endpoints";
import { StatusBadge } from "@/components/ui/status-badge";
import { formatDuration, formatRelativeTime } from "@/lib/utils";

export function ExecutionsPage() {
  const navigate = useNavigate();

  const executionsQuery = useQuery({
    queryKey: ["executions", { limit: 50 }],
    queryFn: () => executionsApi.list({ limit: 50 }),
    refetchInterval: 5000,
  });

  const executions = executionsQuery.data?.executions ?? [];

  return (
    <div className="mx-auto max-w-6xl space-y-6 px-6 py-7">
      <div>
        <h1 className="text-xl font-semibold tracking-tight text-white">
          Executions
        </h1>
        <p className="mt-0.5 text-sm text-slate-400">
          Real-time pipeline runs, sandbox checkpoints, and pull request deliveries.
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
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b border-border-subtle bg-elevated/60 text-xs uppercase tracking-wider text-slate-400">
                <tr>
                  <th className="px-4 py-3 font-medium">Execution</th>
                  <th className="px-4 py-3 font-medium">Status</th>
                  <th className="px-4 py-3 font-medium">Current Step</th>
                  <th className="px-4 py-3 font-medium">Duration</th>
                  <th className="px-4 py-3 font-medium">PR</th>
                  <th className="px-4 py-3 font-medium">Created</th>
                  <th className="px-4 py-3 text-right font-medium">Open</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border-subtle">
                {executions.map((exec) => (
                  <tr
                    key={exec.id}
                    onClick={() => navigate(`/executions/${exec.id}`)}
                    className="cursor-pointer transition-colors hover:bg-elevated/50"
                  >
                    <td className="px-4 py-3.5 font-mono text-xs text-slate-200">
                      <div>{exec.id.slice(0, 8)}</div>
                      <div className="text-[11px] text-slate-500">
                        {exec.workflow_id}
                      </div>
                    </td>
                    <td className="px-4 py-3.5">
                      <StatusBadge status={exec.status} />
                    </td>
                    <td className="px-4 py-3.5 font-mono text-xs text-slate-300">
                      {exec.current_step ?? "—"}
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
                        Monitor <ArrowRight className="h-3 w-3" />
                      </span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}
