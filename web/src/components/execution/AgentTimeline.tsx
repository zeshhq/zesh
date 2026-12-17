import { useEffect, useRef } from "react";
import {
  AlertCircle,
  Brain,
  CheckCircle2,
  Loader2,
  Terminal,
  Wrench,
} from "lucide-react";
import type { AgentFeedItem } from "@/api/types";
import { cn } from "@/lib/utils";

const STAGE_ACTIVITY: Record<string, string> = {
  create_box: "Provisioning isolated Docker sandbox...",
  checkout_code: "Cloning repository and preparing working branch...",
  run_agent: "Agent is reasoning and inspecting the codebase...",
  verify_changes: "Running verification checks inside sandbox...",
  create_pull_request: "Pushing branch and opening draft pull request...",
  cleanup: "Cleaning up sandbox resources...",
};

export function AgentTimeline({
  feed,
  connected,
  status,
  currentStep,
}: {
  feed: AgentFeedItem[];
  connected: boolean;
  status: string;
  currentStep?: string;
}) {
  const bottomRef = useRef<HTMLDivElement | null>(null);
  const isActive = status === "running" || status === "pending";

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: "smooth", block: "nearest" });
  }, [feed.length]);

  const activityLabel =
    (currentStep && STAGE_ACTIVITY[currentStep]) ||
    (status === "pending"
      ? "Queued — starting execution worker..."
      : "Agent is working...");

  return (
    <div className="overflow-hidden rounded-xl border border-border-subtle bg-surface">
      <div className="flex items-center justify-between border-b border-border-subtle bg-elevated/60 px-4 py-2.5">
        <span className="font-mono text-xs text-slate-300">
          Agent Reasoning &amp; Tool Activity
        </span>
        <span className="inline-flex items-center gap-1.5 font-mono text-[11px] text-slate-400">
          {connected && isActive && (
            <span className="h-1.5 w-1.5 rounded-full bg-emerald-400 animate-live" />
          )}
          {connected && isActive
            ? "live stream"
            : feed.length > 0
              ? `${feed.length} events`
              : status}
        </span>
      </div>

      <div className="max-h-[540px] space-y-3 overflow-y-auto p-4 font-mono text-xs">
        {feed.length === 0 && !isActive ? (
          <div className="rounded-lg border border-dashed border-border-subtle bg-canvas p-6 text-center font-sans text-xs text-slate-400">
            {status === "cancelled"
              ? "Execution was cancelled before the agent emitted any tool activity."
              : "No agent reasoning events were recorded for this run."}
          </div>
        ) : (
          feed.map((item) => {
            const timeLabel = new Date(item.timestamp).toLocaleTimeString([], {
              hour: "2-digit",
              minute: "2-digit",
              second: "2-digit",
            });

            if (item.type === "agent.thought") {
              return (
                <div
                  key={item.id}
                  className="space-y-1.5 rounded-lg border border-border-subtle bg-canvas p-3"
                >
                  <div className="flex items-center justify-between text-[11px]">
                    <span className="inline-flex items-center gap-1.5 font-semibold text-purple-400">
                      <Brain className="h-3.5 w-3.5" />
                      Thinking
                      {item.iteration !== undefined ? ` · Step ${item.iteration}` : ""}
                    </span>
                    <span className="text-slate-500">{timeLabel}</span>
                  </div>
                  <p className="whitespace-pre-wrap font-sans text-xs leading-relaxed text-slate-200">
                    {item.thought}
                  </p>
                </div>
              );
            }

            if (item.type === "agent.tool_call") {
              return (
                <div
                  key={item.id}
                  className="space-y-1.5 rounded-lg border border-border-subtle bg-canvas p-3"
                >
                  <div className="flex items-center justify-between text-[11px]">
                    <span className="inline-flex items-center gap-1.5 font-semibold text-blue-400">
                      <Wrench className="h-3.5 w-3.5" />
                      Tool · {item.tool_name}
                    </span>
                    <span className="text-slate-500">{timeLabel}</span>
                  </div>
                  {item.tool_args && (
                    <pre className="max-h-36 overflow-auto rounded bg-surface px-2.5 py-1.5 text-[11px] text-amber-200">
                      {item.tool_args}
                    </pre>
                  )}
                </div>
              );
            }

            if (item.type === "agent.tool_result") {
              return (
                <div
                  key={item.id}
                  className={cn(
                    "space-y-1.5 rounded-lg border bg-canvas p-3",
                    item.tool_is_error
                      ? "border-rose-500/30"
                      : "border-border-subtle",
                  )}
                >
                  <div className="flex items-center justify-between text-[11px]">
                    <span
                      className={cn(
                        "inline-flex items-center gap-1.5 font-semibold",
                        item.tool_is_error ? "text-rose-400" : "text-emerald-400",
                      )}
                    >
                      <Terminal className="h-3.5 w-3.5" />
                      {item.tool_name}
                      {item.tool_is_error ? " · error" : " · ok"}
                    </span>
                    <span className="text-slate-500">{timeLabel}</span>
                  </div>
                  {item.tool_output && (
                    <pre className="max-h-52 overflow-auto rounded bg-[#060709] p-2.5 text-[11px] text-slate-300">
                      {item.tool_output}
                    </pre>
                  )}
                </div>
              );
            }

            return (
              <div
                key={item.id}
                className={cn(
                  "space-y-1.5 rounded-lg border bg-canvas p-3",
                  item.type === "agent.failed"
                    ? "border-rose-500/30"
                    : "border-emerald-500/30",
                )}
              >
                <div className="flex items-center justify-between text-[11px]">
                  <span
                    className={cn(
                      "inline-flex items-center gap-1.5 font-semibold",
                      item.type === "agent.failed"
                        ? "text-rose-400"
                        : "text-emerald-400",
                    )}
                  >
                    {item.type === "agent.failed" ? (
                      <AlertCircle className="h-3.5 w-3.5" />
                    ) : (
                      <CheckCircle2 className="h-3.5 w-3.5" />
                    )}
                    {item.type === "agent.failed" ? "Agent Error" : "Agent Completed"}
                  </span>
                  <span className="text-slate-500">{timeLabel}</span>
                </div>
                <p className="whitespace-pre-wrap font-sans text-xs text-slate-200">
                  {item.final_answer ?? item.error ?? ""}
                </p>
              </div>
            );
          })
        )}

        {isActive && (
          <div className="flex items-center gap-2.5 rounded-lg border border-blue-500/25 bg-blue-500/5 px-3.5 py-2.5 font-sans text-xs text-blue-200">
            <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-blue-400" />
            <span>{activityLabel}</span>
          </div>
        )}

        <div ref={bottomRef} />
      </div>
    </div>
  );
}
