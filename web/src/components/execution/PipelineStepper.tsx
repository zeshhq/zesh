import { Ban, Check, Circle, Loader2, SkipForward, X } from "lucide-react";
import type { ExecutionStepDTO } from "@/api/types";
import { cn, formatDuration } from "@/lib/utils";

const PIPELINE_STAGES = [
  { id: "create_box", label: "Sandbox" },
  { id: "checkout_code", label: "Checkout" },
  { id: "run_agent", label: "Agent" },
  { id: "verify_changes", label: "Verify" },
  { id: "create_pull_request", label: "Pull Request" },
  { id: "cleanup", label: "Cleanup" },
] as const;

export function PipelineStepper({
  steps,
  currentStep,
}: {
  steps: ExecutionStepDTO[];
  currentStep?: string;
}) {
  const byId = new Map(steps.map((s) => [s.step_id, s]));

  return (
    <div className="rounded-xl border border-border-subtle bg-surface p-4">
      <div className="mb-3 font-mono text-[11px] uppercase tracking-wider text-slate-400">
        Pipeline Stages
      </div>
      <div className="grid grid-cols-2 gap-2.5 md:grid-cols-6">
        {PIPELINE_STAGES.map((stage, idx) => {
          const step = byId.get(stage.id);
          const isCancelledErr =
            step?.status === "failed" &&
            (step.error_message ?? "").toLowerCase().includes("context canceled");
          const status = isCancelledErr
            ? "cancelled"
            : (step?.status ?? (currentStep === stage.id ? "running" : "pending"));

          const cardTone =
            status === "completed"
              ? "border-emerald-500/30 bg-emerald-500/5"
              : status === "running"
                ? "border-blue-500/50 bg-blue-500/10"
                : status === "failed"
                  ? "border-rose-500/40 bg-rose-500/10"
                  : status === "cancelled"
                    ? "border-slate-600/60 bg-slate-800/40"
                    : status === "skipped"
                      ? "border-border-subtle bg-canvas opacity-70"
                      : "border-border-subtle bg-canvas opacity-75";

          const titleTone =
            status === "completed"
              ? "text-emerald-400"
              : status === "running"
                ? "font-semibold text-blue-300"
                : status === "failed"
                  ? "text-rose-400"
                  : status === "cancelled"
                    ? "text-slate-300"
                    : "text-slate-400";

          return (
            <div key={stage.id} className={cn("rounded-lg border p-3", cardTone)}>
              <div className="flex items-center justify-between text-xs font-medium">
                <span className={cn("truncate", titleTone)}>
                  {idx + 1}. {stage.label}
                </span>
                {status === "completed" && (
                  <Check className="h-3.5 w-3.5 shrink-0 text-emerald-400" />
                )}
                {status === "running" && (
                  <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-blue-400" />
                )}
                {status === "failed" && (
                  <X className="h-3.5 w-3.5 shrink-0 text-rose-400" />
                )}
                {status === "cancelled" && (
                  <Ban className="h-3.5 w-3.5 shrink-0 text-slate-400" />
                )}
                {status === "skipped" && (
                  <SkipForward className="h-3.5 w-3.5 shrink-0 text-slate-500" />
                )}
                {status === "pending" && (
                  <Circle className="h-3.5 w-3.5 shrink-0 text-slate-600" />
                )}
              </div>
              <div className="mt-1 truncate font-mono text-[11px] text-slate-400">
                {step?.started_at
                  ? `${formatDuration(step.started_at, step.finished_at)} · ${status}`
                  : stage.id === "cleanup"
                    ? "runs last"
                    : status}
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}
