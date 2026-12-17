import { useEffect, useState } from "react";
import { useLocation, useNavigate, useParams } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Check, Copy, RotateCcw, Square } from "lucide-react";
import { executionsApi } from "@/api/endpoints";
import { AgentTimeline } from "@/components/execution/AgentTimeline";
import { PipelineStepper } from "@/components/execution/PipelineStepper";
import { ResultInspector } from "@/components/execution/ResultInspector";
import { useAuth } from "@/components/layout/AuthContext";
import { Button } from "@/components/ui/button";
import { StatusBadge } from "@/components/ui/status-badge";
import { isTerminalStatus, useExecutionSSE } from "@/hooks/useExecutionSSE";
import { cn, formatDuration } from "@/lib/utils";

function CopyValue({ value, display }: { value: string; display?: string }) {
  const [copied, setCopied] = useState(false);

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      // Ignore clipboard errors in restricted contexts.
    }
  };

  return (
    <button
      type="button"
      onClick={() => void handleCopy()}
      title={`Copy ${value}`}
      className="inline-flex cursor-pointer items-center gap-1.5 font-mono text-slate-200 transition-colors hover:text-emerald-300"
    >
      <span className="truncate">{display ?? value}</span>
      {copied ? (
        <Check className="h-3 w-3 shrink-0 text-emerald-400" />
      ) : (
        <Copy className="h-3 w-3 shrink-0 text-slate-500" />
      )}
    </button>
  );
}

export function ExecutionDetailPage() {
  const { id } = useParams<{ id: string }>();
  const navigate = useNavigate();
  const location = useLocation();
  const queryClient = useQueryClient();
  const { user } = useAuth();

  const fromPath =
    (location.state as { from?: string } | null)?.from === "/executions"
      ? "/executions"
      : "/tasks";
  const backLabel = fromPath === "/executions" ? "Executions" : "Tasks";

  const [activeTab, setActiveTab] = useState<"stream" | "result">("result");
  const [tabInitialized, setTabInitialized] = useState(false);
  const [cancelling, setCancelling] = useState(false);
  const [, setClockTick] = useState(0);

  const execQuery = useQuery({
    queryKey: ["execution", id],
    queryFn: () => executionsApi.get(id!),
    enabled: Boolean(id),
  });

  const live = useExecutionSSE(
    id,
    execQuery.data?.execution ?? null,
    execQuery.data?.steps ?? [],
    () => {
      void queryClient.invalidateQueries({ queryKey: ["execution", id] });
      void queryClient.invalidateQueries({ queryKey: ["tasks"] });
      void queryClient.invalidateQueries({ queryKey: ["executions"] });
    },
  );

  useEffect(() => {
    setTabInitialized(false);
    setCancelling(false);
  }, [id]);

  useEffect(() => {
    if (!live.execution || tabInitialized) return;
    setActiveTab(isTerminalStatus(live.execution.status) ? "result" : "stream");
    setTabInitialized(true);
  }, [live.execution, tabInitialized]);

  useEffect(() => {
    if (!live.execution || isTerminalStatus(live.execution.status)) {
      setCancelling(false);
      return;
    }
    const timer = window.setInterval(() => setClockTick((t) => t + 1), 1000);
    return () => window.clearInterval(timer);
  }, [live.execution?.status]);

  const cancelMutation = useMutation({
    mutationFn: () => executionsApi.cancel(id!),
    onMutate: () => {
      setCancelling(true);
    },
    onError: () => {
      setCancelling(false);
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["execution", id] });
    },
  });

  const retryMutation = useMutation({
    mutationFn: () => executionsApi.retry(id!),
    onSuccess: (res) => {
      void queryClient.invalidateQueries({ queryKey: ["executions"] });
      navigate(`/executions/${res.execution_id}`, { state: { from: fromPath } });
    },
  });

  if (execQuery.isLoading) {
    return (
      <div className="mx-auto max-w-6xl px-6 py-10 text-sm text-slate-400">
        Loading execution...
      </div>
    );
  }

  if (execQuery.isError || !live.execution) {
    return (
      <div className="mx-auto max-w-6xl space-y-4 px-6 py-10">
        <p className="text-sm text-rose-400">
          {execQuery.error instanceof Error
            ? execQuery.error.message
            : "Execution not found."}
        </p>
        <Button
          type="button"
          variant="secondary"
          size="sm"
          onClick={() => navigate(fromPath)}
        >
          Back to {backLabel}
        </Button>
      </div>
    );
  }

  const execution = live.execution;
  const task = execQuery.data?.task ?? null;
  const artifacts = execQuery.data?.artifacts ?? [];
  const terminal = isTerminalStatus(execution.status);
  const canMutate = user?.role !== "viewer";
  const branch = execution.result_summary?.branch;

  return (
    <div className="mx-auto max-w-6xl space-y-5 px-4 py-6 sm:px-6 sm:py-7">
      {/* Header */}
      <div className="flex flex-wrap items-start justify-between gap-4 border-b border-border-subtle pb-5">
        <div className="space-y-1.5">
          <div className="flex flex-wrap items-center gap-2.5">
            <Button
              type="button"
              variant="secondary"
              size="sm"
              onClick={() => navigate(fromPath)}
            >
              <ArrowLeft className="h-3.5 w-3.5" />
              {backLabel}
            </Button>
            <StatusBadge status={execution.status} />
            {task && (
              <span className="font-mono text-xs text-slate-400">
                {task.repo_full_name}
                {branch && (
                  <>
                    {" · branch "}
                    <span className="text-slate-200">{branch}</span>
                  </>
                )}
              </span>
            )}
          </div>
          <h1 className="text-xl font-semibold tracking-tight text-white">
            {task?.title ?? `Execution ${execution.id.slice(0, 8)}`}
          </h1>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {!terminal && (
            <span
              className={cn(
                "inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1.5 font-mono text-xs",
                live.connected
                  ? "border-emerald-500/25 bg-emerald-500/10 text-emerald-300"
                  : "border-amber-500/25 bg-amber-500/10 text-amber-300",
              )}
            >
              <span
                className={cn(
                  "h-1.5 w-1.5 rounded-full",
                  live.connected ? "bg-emerald-400 animate-live" : "bg-amber-400",
                )}
              />
              {live.connected ? "SSE Connected" : "Connecting..."}
            </span>
          )}

          {canMutate && !terminal && (
            <Button
              type="button"
              variant="danger"
              size="sm"
              disabled={cancelMutation.isPending || cancelling}
              onClick={() => cancelMutation.mutate()}
            >
              <Square className="h-3.5 w-3.5" />
              {cancelMutation.isPending || cancelling
                ? "Stopping..."
                : "Cancel Run"}
            </Button>
          )}

          {canMutate && terminal && (
            <Button
              type="button"
              variant="secondary"
              size="sm"
              disabled={retryMutation.isPending}
              onClick={() => retryMutation.mutate()}
            >
              <RotateCcw className="h-3.5 w-3.5" />
              {retryMutation.isPending ? "Retrying..." : "Retry"}
            </Button>
          )}
        </div>
      </div>

      {live.streamError && (
        <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3.5 py-2 text-xs text-amber-300">
          {live.streamError}
        </div>
      )}

      {/* 6-Stage Stepper */}
      <PipelineStepper steps={live.steps} currentStep={execution.current_step} />

      {/* Tabs */}
      <div className="flex items-center gap-1 border-b border-border-subtle">
        <button
          type="button"
          onClick={() => setActiveTab("result")}
          className={cn(
            "cursor-pointer border-b-2 px-4 py-2.5 text-sm font-medium transition-colors",
            activeTab === "result"
              ? "border-emerald-400 text-white"
              : "border-transparent text-slate-400 hover:text-slate-200",
          )}
        >
          Result &amp; Verification
        </button>
        <button
          type="button"
          onClick={() => setActiveTab("stream")}
          className={cn(
            "cursor-pointer border-b-2 px-4 py-2.5 text-sm font-medium transition-colors",
            activeTab === "stream"
              ? "border-emerald-400 text-white"
              : "border-transparent text-slate-400 hover:text-slate-200",
          )}
        >
          Live Agent Stream
        </button>
      </div>

      {activeTab === "stream" ? (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-3">
          <div className="lg:col-span-2">
            <AgentTimeline
              feed={live.feed}
              connected={live.connected}
              status={execution.status}
              currentStep={execution.current_step}
            />
          </div>

          <div className="space-y-4">
            <div className="space-y-3 rounded-xl border border-border-subtle bg-surface p-4">
              <h2 className="font-mono text-xs uppercase tracking-wider text-slate-400">
                Execution Context
              </h2>
              <dl className="space-y-2.5 text-xs">
                <div className="flex items-center justify-between gap-3">
                  <dt className="shrink-0 text-slate-400">Execution ID</dt>
                  <dd className="min-w-0">
                    <CopyValue
                      value={execution.id}
                      display={`${execution.id.slice(0, 12)}…`}
                    />
                  </dd>
                </div>
                <div className="flex items-center justify-between gap-3">
                  <dt className="shrink-0 text-slate-400">Sandbox</dt>
                  <dd className="min-w-0">
                    {execution.sandbox_id ? (
                      <CopyValue
                        value={execution.sandbox_id}
                        display={`${execution.sandbox_id.slice(0, 12)}…`}
                      />
                    ) : (
                      <span className="font-mono text-slate-500">—</span>
                    )}
                  </dd>
                </div>
                <div className="flex items-center justify-between gap-3">
                  <dt className="shrink-0 text-slate-400">Workflow</dt>
                  <dd className="font-mono text-slate-200">
                    {execution.workflow_id}
                  </dd>
                </div>
                <div className="flex items-center justify-between gap-3">
                  <dt className="shrink-0 text-slate-400">Duration</dt>
                  <dd className="font-mono text-slate-200">
                    {formatDuration(execution.started_at, execution.finished_at)}
                  </dd>
                </div>
              </dl>
            </div>

            {task && (
              <div className="space-y-2 rounded-xl border border-border-subtle bg-surface p-4">
                <h2 className="font-mono text-xs uppercase tracking-wider text-slate-400">
                  Task Prompt
                </h2>
                <p className="whitespace-pre-wrap text-xs leading-relaxed text-slate-300">
                  {task.prompt}
                </p>
              </div>
            )}
          </div>
        </div>
      ) : (
        <ResultInspector
          execution={execution}
          steps={live.steps}
          artifacts={artifacts}
        />
      )}
    </div>
  );
}
