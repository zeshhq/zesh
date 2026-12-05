import type { ExecutionStatus } from "@/api/types";
import { cn } from "@/lib/utils";

const statusStyles: Record<ExecutionStatus, string> = {
  pending: "border-amber-500/30 bg-amber-500/10 text-amber-300",
  running: "border-blue-500/30 bg-blue-500/10 text-blue-400",
  completed: "border-emerald-500/30 bg-emerald-500/10 text-emerald-400",
  failed: "border-rose-500/30 bg-rose-500/10 text-rose-400",
  cancelled: "border-slate-600/50 bg-slate-800/70 text-slate-300",
  skipped: "border-slate-700 bg-canvas text-slate-400",
};

const dotStyles: Record<ExecutionStatus, string> = {
  pending: "bg-amber-400",
  running: "bg-blue-400 animate-live",
  completed: "bg-emerald-400",
  failed: "bg-rose-400",
  cancelled: "bg-slate-400",
  skipped: "bg-slate-500",
};

export function StatusBadge({
  status,
  className,
}: {
  status: string;
  className?: string;
}) {
  const normalized = (status in statusStyles ? status : "pending") as ExecutionStatus;
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs font-medium capitalize",
        statusStyles[normalized],
        className,
      )}
    >
      <span className={cn("h-1.5 w-1.5 rounded-full", dotStyles[normalized])} />
      {status}
    </span>
  );
}
