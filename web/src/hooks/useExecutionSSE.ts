import { useEffect, useRef, useState } from "react";
import type {
  AgentFeedItem,
  ExecutionDTO,
  ExecutionStatus,
  ExecutionStepDTO,
  SSEEventPayload,
} from "@/api/types";

export const TERMINAL_STATUSES = new Set<ExecutionStatus>([
  "completed",
  "failed",
  "cancelled",
]);

export function isTerminalStatus(status?: string): boolean {
  return Boolean(status && TERMINAL_STATUSES.has(status as ExecutionStatus));
}

export interface LiveExecutionState {
  execution: ExecutionDTO | null;
  steps: ExecutionStepDTO[];
  feed: AgentFeedItem[];
  connected: boolean;
  streamError: string | null;
}

const KNOWN_SSE_EVENTS = [
  "execution.snapshot",
  "execution.started",
  "execution.completed",
  "execution.failed",
  "execution.cancelled",
  "step.started",
  "step.completed",
  "step.failed",
  "step.skipped",
  "agent.thought",
  "agent.tool_call",
  "agent.tool_result",
  "agent.completed",
  "agent.failed",
] as const;

export function applySSEEvent(
  prev: LiveExecutionState,
  ev: SSEEventPayload,
): LiveExecutionState {
  if (ev.type === "execution.snapshot" && ev.data) {
    const snapExec = (ev.data.execution as ExecutionDTO | undefined) ?? prev.execution;
    const snapSteps = (ev.data.steps as ExecutionStepDTO[] | undefined) ?? prev.steps;
    return {
      ...prev,
      execution: snapExec,
      steps: snapSteps,
      connected: snapExec ? !isTerminalStatus(snapExec.status) : prev.connected,
      streamError: null,
    };
  }

  let nextExec = prev.execution;
  let nextSteps = prev.steps;
  let nextFeed = prev.feed;

  if (ev.type === "execution.started" && nextExec) {
    nextExec = {
      ...nextExec,
      status: "running",
      started_at: nextExec.started_at ?? ev.timestamp,
    };
  }

  if (
    ev.type === "execution.completed" ||
    ev.type === "execution.failed" ||
    ev.type === "execution.cancelled"
  ) {
    const status = (ev.status ?? ev.type.split(".")[1]) as ExecutionStatus;
    if (nextExec) {
      const summary = ev.data as ExecutionDTO["result_summary"] | undefined;
      nextExec = {
        ...nextExec,
        status,
        finished_at: ev.timestamp,
        result_summary: summary ?? nextExec.result_summary,
        pr_url: summary?.pr_url ?? nextExec.pr_url,
        error_message: summary?.error ?? (ev.data?.reason as string | undefined) ?? nextExec.error_message,
      };
    }
  }

  if (ev.type.startsWith("step.") && ev.step_id) {
    const stepStatus = (ev.status ?? ev.type.split(".")[1]) as ExecutionStatus;
    const exists = nextSteps.some((s) => s.step_id === ev.step_id);
    if (exists) {
      nextSteps = nextSteps.map((s) => {
        if (s.step_id !== ev.step_id) return s;
        return {
          ...s,
          status: stepStatus,
          started_at: ev.type === "step.started" ? ev.timestamp : s.started_at,
          finished_at: ev.type !== "step.started" ? ev.timestamp : s.finished_at,
          output: ev.type !== "step.started" && ev.data ? ev.data : s.output,
          error_message:
            ev.type === "step.failed" && typeof ev.data?.error === "string"
              ? ev.data.error
              : s.error_message,
        };
      });
    } else {
      nextSteps = [
        ...nextSteps,
        {
          id: `${ev.execution_id}-${ev.step_id}`,
          execution_id: ev.execution_id,
          step_order: nextSteps.length + 1,
          step_id: ev.step_id,
          status: stepStatus,
          output: ev.data,
          started_at: ev.timestamp,
          created_at: ev.timestamp,
          updated_at: ev.timestamp,
        },
      ];
    }

    if (nextExec && ev.type === "step.started") {
      nextExec = { ...nextExec, current_step: ev.step_id };
    }
  }

  if (ev.type.startsWith("agent.")) {
    const d = (ev.data ?? {}) as Record<string, unknown>;
    const item: AgentFeedItem = {
      id: ev.id ?? `${ev.type}-${ev.timestamp}-${prev.feed.length}`,
      type: ev.type,
      timestamp: ev.timestamp,
      step_id: ev.step_id,
      iteration: typeof d.iteration === "number" ? d.iteration : undefined,
      thought: typeof d.thought === "string" ? d.thought : undefined,
      tool_name: typeof d.tool_name === "string" ? d.tool_name : undefined,
      tool_args: typeof d.tool_args === "string" ? d.tool_args : undefined,
      tool_output: typeof d.tool_output === "string" ? d.tool_output : undefined,
      tool_is_error: typeof d.tool_is_error === "boolean" ? d.tool_is_error : undefined,
      final_answer: typeof d.final_answer === "string" ? d.final_answer : undefined,
      error: typeof d.error === "string" ? d.error : undefined,
    };
    if (!nextFeed.some((existing) => existing.id === item.id)) {
      nextFeed = [...nextFeed, item];
    }
  }

  return {
    ...prev,
    execution: nextExec,
    steps: nextSteps,
    feed: nextFeed,
    connected: !isTerminalStatus(nextExec?.status),
  };
}

export function useExecutionSSE(
  executionId: string | undefined,
  initialExecution: ExecutionDTO | null,
  initialSteps: ExecutionStepDTO[],
  onTerminal?: () => void,
) {
  const [state, setState] = useState<LiveExecutionState>({
    execution: initialExecution,
    steps: initialSteps,
    feed: [],
    connected: false,
    streamError: null,
  });

  const onTerminalRef = useRef(onTerminal);
  onTerminalRef.current = onTerminal;

  useEffect(() => {
    setState((prev) => ({
      ...prev,
      execution: initialExecution ?? prev.execution,
      steps: initialSteps.length > 0 ? initialSteps : prev.steps,
    }));
  }, [initialExecution, initialSteps]);

  useEffect(() => {
    if (!executionId) return;
    if (initialExecution && isTerminalStatus(initialExecution.status)) {
      setState((prev) => ({ ...prev, connected: false }));
      return;
    }

    const source = new EventSource(`/api/v1/executions/${executionId}/events`, {
      withCredentials: true,
    });

    source.onopen = () => {
      setState((prev) => ({ ...prev, connected: true, streamError: null }));
    };

    const handleEvent = (raw: MessageEvent<string>) => {
      try {
        const parsed = JSON.parse(raw.data) as SSEEventPayload;
        setState((prev) => applySSEEvent(prev, parsed));
        if (
          parsed.type === "execution.completed" ||
          parsed.type === "execution.failed" ||
          parsed.type === "execution.cancelled"
        ) {
          source.close();
          onTerminalRef.current?.();
        }
      } catch {
        // Ignore malformed keepalive or partial frames.
      }
    };

    for (const evName of KNOWN_SSE_EVENTS) {
      source.addEventListener(evName, handleEvent as EventListener);
    }

    source.onerror = () => {
      setState((prev) => {
        if (prev.execution && isTerminalStatus(prev.execution.status)) {
          source.close();
          return { ...prev, connected: false };
        }
        return {
          ...prev,
          connected: false,
          streamError: "Stream disconnected; reconnecting automatically...",
        };
      });
    };

    return () => {
      source.close();
    };
  }, [executionId, initialExecution?.status]);

  return state;
}
