import { useEffect, useRef } from "react";
import { AlertCircle, Brain, CheckCircle2, Terminal, Wrench } from "lucide-react";
import type { AgentFeedItem } from "@/api/types";
import { cn } from "@/lib/utils";

export function AgentTimeline({
  feed,
  connected,
  status,
}: {
  feed: AgentFeedItem[];
  connected: boolean;
  status: string;
}) {
  const bottomRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: "smooth", block: "nearest" });
  }, [feed.length]);

  return (
    <div className="overflow-hidden rounded-xl border border-border-subtle bg-surface">
      <div className="flex items-center justify-between border-b border-border-subtle bg-elevated/60 px-4 py-2.5">
        <span className="font-mono text-xs text-slate-300">
          ReAct Reasoning &amp; Sandbox Tool Feed
        </span>
        <span className="font-mono text-[11px] text-slate-400">
          {connected ? "live stream active" : `status: ${status}`}
        </span>
      </div>

      <div className="max-h-[520px] space-y-3 overflow-y-auto p-4 font-mono text-xs">
        {feed.length === 0 ? (
          <div className="rounded-lg border border-dashed border-border-subtle bg-canvas p-6 text-center font-sans text-xs text-slate-400">
            {status === "running" || status === "pending"
              ? "Waiting for agent thoughts and sandbox tool calls..."
              : "Live agent token events are streamed while an execution runs. View persisted step summaries in the Result & Verification Inspector tab."}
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
                      agent.thought
                      {item.iteration !== undefined ? ` · iter ${item.iteration}` : ""}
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
                      agent.tool_call · {item.tool_name}
                    </span>
                    <span className="text-slate-500">{timeLabel}</span>
                  </div>
                  {item.tool_args && (
                    <pre className="overflow-x-auto rounded bg-surface px-2.5 py-1.5 text-[11px] text-amber-200">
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
                      agent.tool_result · {item.tool_name}
                      {item.tool_is_error ? " (error)" : " (ok)"}
                    </span>
                    <span className="text-slate-500">{timeLabel}</span>
                  </div>
                  {item.tool_output && (
                    <pre className="max-h-56 overflow-auto rounded bg-[#060709] p-2.5 text-[11px] text-slate-300">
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
                    {item.type}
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
        <div ref={bottomRef} />
      </div>
    </div>
  );
}
